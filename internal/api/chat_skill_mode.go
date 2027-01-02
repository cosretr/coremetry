package api

// chat_skill_mode.go — v0.10.2501 (docs/cosre/loop-first-spec.md Bölüm 1;
// operatör 2026-11-29: "Tool sayısını artırmak … istiyorum"): döngü-önce turun
// SKILL KİPİ. Ayar `cosre_conversation.skillMode` = off | server | model,
// varsayılan server.
//
// Sorun (kip öncesi): eski sohbet kataloğunun tamamı sunulunca model 3–6
// çağrı beklenen yerde 10–14 çağrı yaptı. Çözüm: araçlar ERİŞİLEBİLİR olsun, ama model aynı anda çoğunu
// GÖRMESİN. Evren büyür (12 döngü-önce aracı + skill'lerin uzman salt-okur
// araçları, mcptools.SkillExtras), tur başına sunulan liste küçük kalır:
// 12 döngü-önce aracı + yardımcılar + odak skill'in uzman araç penceresi, en
// çok 24 araç ve 24.576 B (mcptools.SkillMaxTools / SkillMaxBytes).
//
// 2026-12-13 (operatör: "bu tarz sorunlar olmasın, toolları iyileştir ve
// artır"; ölçüm mcptools/skill_mode.go başlığında): iki kural eklendi.
//   - 12 döngü-önce aracı her turda sunulur. Önceden yalnız çekirdek ikili ve
//     etkin skill'lerin araçları geliyordu; sunucu skill'i ıskaladığında soru
//     için gereken temel araç (ör. pod sorusunda find_traces / search_logs)
//     listede yoktu.
//   - Bir araç SONUCU (hata `hint`i ya da `warnings`) evrende olup o tur
//     sunulmayan bir uzman aracın adını veriyorsa o araç sonraki turda
//     kendiliğinden açılır (noteResult; alışveriş başına en çok 4). Sonucun
//     önerdiği aracı model load_skill turu harcamadan çağırabilir.
//
// Spesifikasyondan farklar (hepsi bu dosyada, DECISIONS 2026-11-29):
//   - skill 12 araçlık tabloyla sınırlı değil: kendi alanının uzman araçlarını
//     (Extra) da getirir. Bir skill'in araçları tavana sığmayabilir; uzman
//     araçlar bu yüzden PENCERE ile sunulur: yalnız ODAK skill'in uzman
//     araçları, öncelik sırasıyla, tavana sığdığı kadar. load_skill aynı
//     skill'le yeniden çağrılınca pencere ilerler (sıradaki araçlar);
//     sona gelince başa döner. Böylece her uzman araç bir pencerede görünür.
//   - load_skill `server` kipinde de sunulur: sunucu yanlış seçtiyse model
//     başka skill açar. Yalnız kullanılınca bir model turuna mal olur.
//   - Model bir skill açınca o skill'in araçları, sunucunun seçtiği öteki
//     skill'lerin henüz çağrılmamış araçlarından ÖNCE gelir (liste alışveriş
//     içinde yalnız büyümez; çağrılmış aracın tanımı her zaman kalır).
//
// Iska kuralı (spec 1.2 madde 2): evrende olan ama o tur sunulmayan araç
// çağrılırsa çağrı YÜRÜR, araç sonraki turlarda sunulur (narrowSpecs), aracı
// taşıyan ilk skill etkin kümeye eklenir ve ad `misses` kaydına girer.
//
// Kapalıyken (off): turun planı nil, evren 12 araç, load_skill yok, istem eki
// yok, kayıt anahtarı yok, durum alanı yazılmaz — istek baytı aynı.
//
// Tek goroutine: plan adımı, tur sonu kaydı ve load_skill cevabı döngünün
// sıralı gövdesinde koşar (load_skill eşzamanlı kümeye girmez).

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Seçim kaynakları (loop_stop `sel`; kapalı küme, sabit sıra).
const (
	skillSelSignal  = "signal"
	skillSelState   = "state"
	skillSelOffer   = "offer"
	skillSelDefault = "default"
)

// skillsByOffer — kabul edilen önerinin türü → skill (spec 1.3 madde 3).
var skillsByOffer = map[string]string{
	"logs": mcptools.SkillLogs, "deploys": mcptools.SkillChanges, "traces": mcptools.SkillTraces,
	"pods": mcptools.SkillMetrics, "errors": mcptools.SkillProblems,
}

// skillTurn — alışverişin skill durumu. nil = kip kapalı (her yöntem no-op).
type skillTurn struct {
	Mode string // server | model
	// Active — etkin küme, ÖNCELİK sırasıyla (ilk = en önemli).
	Active []string
	// Focus — uzman araçları sunulan skill ("" = yok: varsayılan küme).
	Focus string
	// Explicit — odağı model seçti (load_skill). 2026-12-13'ten beri liste
	// sırasını etkilemez; yalnız "bütün araçları zaten açık" cevabında okunur.
	Explicit bool
	// Sel — seçim kaynakları (kayıt).
	Sel []string
	// Docs — talimat belgesi verilen skill'ler, öncelik sırasıyla (≤ 2).
	Docs []string
	// Own — alışverişin KENDİ kümesi (sinyal, ıska, yükleme); durum bunu yazar.
	Own       []string
	Inherited []string

	cursor map[string]int // skill → uzman araç penceresinin başı
	shown  int            // son planda odak penceresinde yer alan uzman araç

	// pinned — bir araç sonucunun adını verdiği uzman araçlar (noteResult):
	// alışverişin kalanında hep sunulur.
	pinned map[string]bool

	loads, loadRounds, loadErr, widen, hintTools int
	misses                                       []string
	peakTools, peakBytes, docBytes               int

	specs    []copilot.ToolSpec // son plan adımının evreni
	called   map[string]bool    // son plan adımında konuşmada çağrılmış araçlar
	last     map[string]bool    // son normal turun sunulan adları
	external map[string]bool
	sizes    map[string]int
	xch      *chatExchange
}

// skillPlanIn — seçimin SAF girdileri.
type skillPlanIn struct {
	Mode   string
	Select skillSelectIn
	// State — konuşma durumu çözücüsünün çıktısı (durum kapalıysa sıfır değer).
	State stateResolveOut
}

// skillInherited — SAF (spec 1.2 madde 5): önceki alışverişin kümesi
// devralınır mı: devam sorusu, durum bayat değil, tur başka servise geçmiyor.
// Tur başka servise geçiyorsa yalnız belge skill'i (knowledge) devralınır,
// önceki kümede varsa: telemetri skill'leri seçildikleri servise bağlıdır,
// belge sorusu değildir.
func skillInherited(st stateResolveOut) []string {
	if !st.Follow || st.Stale {
		return nil
	}
	switched := st.ServiceSet && st.PrevService != "" && st.Next.Service != st.PrevService
	var out []string
	for _, n := range st.Next.Skills {
		if switched && n != mcptools.SkillKnowledge {
			continue
		}
		if mcptools.IsSkillName(n) && !containsStr(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// planSkillTurn — SAF: alışveriş başına BİR KEZ. Ek model çağrısı yok.
//
// server: A = S ∪ P (S sorunun kendi sinyali, öncelik sırasıyla; P devralınan).
// A boşsa varsayılan küme (health + problems), uzman araç ve belge olmadan;
// "hepsi" hiçbir durumda varsayılan değildir. model: yalnız devralınan (≤ 2);
// sözcük seçicisi koşmaz.
func planSkillTurn(in skillPlanIn) *skillTurn {
	if in.Mode != chstore.CosreSkillModeServer && in.Mode != chstore.CosreSkillModeModel {
		return nil
	}
	st := &skillTurn{Mode: in.Mode, cursor: map[string]int{}, sizes: map[string]int{}}
	inh := skillInherited(in.State)
	if in.Mode == chstore.CosreSkillModeModel {
		if len(inh) > mcptools.SkillMaxInherited {
			inh = inh[:mcptools.SkillMaxInherited]
		}
		st.Inherited, st.Active = inh, append([]string(nil), inh...)
		if len(inh) > 0 {
			st.Focus, st.Sel = inh[0], []string{skillSelState}
			st.Docs = append([]string(nil), inh...)
		}
		return st
	}
	var own []string
	offered := false
	if o := in.State.Offer; o != nil {
		if n := skillsByOffer[o.Kind]; n != "" {
			own, offered = append(own, n), true
		}
	}
	signal := false
	for _, n := range rankChatSkills(in.Select) {
		signal = true
		if !containsStr(own, n) {
			own = append(own, n)
		}
	}
	if len(own) > mcptools.SkillMaxActive {
		own = own[:mcptools.SkillMaxActive]
	}
	active := append([]string(nil), own...)
	state := false
	for _, n := range inh {
		if len(active) >= mcptools.SkillMaxActive {
			break
		}
		if !containsStr(active, n) {
			active, state = append(active, n), true
		}
	}
	st.Own, st.Inherited = own, inh
	if len(active) == 0 {
		st.Active, st.Sel = append([]string(nil), mcptools.SkillDefault...), []string{skillSelDefault}
		return st
	}
	st.Active, st.Focus = active, active[0]
	st.Docs = append([]string(nil), active[:min(len(active), mcptools.SkillDocsMax)]...)
	for _, s := range []struct {
		on   bool
		name string
	}{{signal, skillSelSignal}, {state, skillSelState}, {offered, skillSelOffer}} {
		if s.on {
			st.Sel = append(st.Sel, s.name)
		}
	}
	return st
}

// chatSkillMode — turun kipi: değerlendirme koşusunun zorlaması, sonra canlı
// ayar. Döngü-önce tur değilse "" (kip yalnız o turda etkilidir).
func chatSkillMode(lf loopFirstTurn, evm *chatEvalMode) string {
	if !lf.On {
		return ""
	}
	if evm != nil && evm.Conversation != nil && evm.Conversation.SkillMode != "" {
		return evm.Conversation.SkillMode
	}
	return chstore.CurrentCosreConversation().SkillMode
}

// chatSkillTurn — alışverişin skill planı; kip kapalıyken nil.
func chatSkillTurn(lf loopFirstTurn, evm *chatEvalMode, sel skillSelectIn, stt *chatStateTurn, xch *chatExchange) *skillTurn {
	in := skillPlanIn{Mode: chatSkillMode(lf, evm), Select: sel}
	if stt != nil {
		in.State = stt.res
	}
	st := planSkillTurn(in)
	if st == nil {
		return nil
	}
	st.xch = xch
	if stt != nil {
		stt.skills = st.stateSkills // tur sonunda (finalize) okunur
	}
	st.sync()
	return st
}

// stateSkills — duruma yazılacak küme: alışverişin kendi kümesi, boşsa
// devraldığı küme aynen (devralma tek adım geriye bakar, küme birikmez).
func (st *skillTurn) stateSkills() []string {
	if st == nil {
		return nil
	}
	out := st.Own
	if len(out) == 0 {
		out = st.Inherited
	}
	if len(out) > mcptools.SkillMaxActive {
		out = out[len(out)-mcptools.SkillMaxActive:]
	}
	return append([]string(nil), out...)
}

// ── evren ───────────────────────────────────────────────────────────────

// skillCatalog — kip etkin turun yerli evreni: 12 döngü-önce aracı, load_skill
// ve skill'lerin uzman araçları (`chat` listesinden adıyla; rol ve araç seti
// süzgeçlerinden geçmiş). Kip kapalıyken lf aynen.
func (st *skillTurn) catalog(lf, chat []mcp.Tool) []mcp.Tool {
	if st == nil {
		return lf
	}
	out := append(append([]mcp.Tool(nil), lf...), mcptools.LoadSkillTool(loadSkillFallback))
	return append(out, mcptools.SkillExtras(chat)...)
}

// wikiTurn — bilgi sorusu (knowledge etkin) ya da telemetri sinyali olmayan soru
// (varsayılan küme) mı. Kip kapalıyken false.
func (st *skillTurn) wikiTurn() bool {
	return st != nil && (containsStr(st.Active, mcptools.SkillKnowledge) || containsStr(st.Sel, skillSelDefault))
}

// loadSkillFallback — yürütücüye inen load_skill çağrısının cevabı (döngü
// çağrıyı kendisi cevaplar; buraya yalnız döngü dışı bir yol düşer).
func loadSkillFallback(context.Context, json.RawMessage) (any, error) {
	return map[string]any{"error": "unavailable", "retryable": false, "hint": "Skill yalnız sohbet turunda açılır."}, nil
}

// ── turun listesi ───────────────────────────────────────────────────────

func (st *skillTurn) sizeOf(sp copilot.ToolSpec) int {
	if n, ok := st.sizes[sp.Name]; ok {
		return n
	}
	n := specCatalogSize([]copilot.ToolSpec{sp}).Bytes()
	st.sizes[sp.Name] = n
	return n
}

// skillExtrasIn — skill'in evrende bulunan uzman araçları, öncelik sırasıyla.
func skillExtrasIn(skill string, by map[string]copilot.ToolSpec) []string {
	s, ok := mcptools.SkillByName(skill)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(s.Extra))
	for _, n := range s.Extra {
		if _, ok := by[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

// skillWindowMin — odak skill'in penceresinde tavandan bağımsız sunulan en az
// uzman araç (2026-12-13).
const skillWindowMin = 3

// İkincil skill'ler (v0.10.2629): sunucu birden çok skill seçtiğinde yalnız
// odağın uzman araçları açılıyordu; ikinci skill'in en öncelikli aracı için
// model yine load_skill turu harcıyordu (30 günlük kayıt: uzman araç için 38
// yüklemenin 20'si bugünkü seçimle de ilk turda yoktu; en sık örnek endpoint
// sayfasının hazır sorusu — odak traces, istenen get_operation_health health'te).
// Odak dışındaki ilk skillSecondaryMax etkin skill, öncelik sırasıyla en çok
// skillSecondaryExtras uzman aracını pencereye katar; kalan yer odağındır.
const (
	skillSecondaryExtras = 2
	skillSecondaryMax    = 3
)

// offer — turun listesi (SAF hesap; `shown` yan çıktısı pencere ilerlemesi
// içindir). Sıra evrenin sırasıdır; araç eklenmez.
//
// Her zaman kalanlar: 12 döngü-önce aracı, yardımcılar (kayıt dışı yerli
// araçlar: load_skill, read_stored_result, onaylı araçlar), konuşmada
// çağrılmış araçlar, bir sonucun adını verdiği uzman araçlar (pinned) ve dış
// araçlar (dış araç tavana sayılmaz). Kalan yer tavana (24 araç, 24.576 B)
// kadar önce ikincil etkin skill'lerin en öncelikli uzman araçlarıyla (skill
// başına 2, en çok 3 skill), sonra odak skill'in uzman araç penceresiyle dolar.
func (st *skillTurn) offer(src []copilot.ToolSpec, called map[string]bool) []copilot.ToolSpec {
	by := make(map[string]copilot.ToolSpec, len(src))
	for _, sp := range src {
		by[sp.Name] = sp
	}
	keep := map[string]bool{}
	tools, bytes := 0, 0
	take := func(n string, force bool) bool {
		sp, ok := by[n]
		if !ok {
			return false
		}
		if keep[n] {
			return true
		}
		if st.external[n] {
			keep[n] = true
			return true
		}
		size := st.sizeOf(sp)
		if !force && (tools+1 > mcptools.SkillMaxTools || bytes+size > mcptools.SkillMaxBytes) {
			return false
		}
		keep[n] = true
		tools, bytes = tools+1, bytes+size
		return true
	}
	for _, sp := range src {
		if st.external[sp.Name] || mcptools.IsLoopFirstTool(sp.Name) || mcptools.SkillChatHome(sp.Name) == "" || called[sp.Name] || st.pinned[sp.Name] {
			take(sp.Name, true)
		}
	}
	window := func() {
		st.shown = 0
		if st.Focus == "" {
			return
		}
		ex := skillExtrasIn(st.Focus, by)
		added := 0
		for i := min(st.cursor[st.Focus], len(ex)); i < len(ex); i++ {
			// İlk skillWindowMin araç tavana bakmadan girer: çağrılmış ve
			// sonuçla açılmış araçlar tavanı doldursa da pencere boş kalmaz.
			if take(ex[i], added < skillWindowMin) {
				added++
			} else if added > 0 {
				break // pencere doldu; kalanlar sıradaki pencerede
			}
			st.shown++ // sığmayan ilk araç atlanır (pencere takılmaz)
		}
	}
	secondary := 0
	for _, a := range st.Active {
		if a == st.Focus || st.Focus == "" {
			continue
		}
		if secondary++; secondary > skillSecondaryMax {
			break
		}
		added := 0
		for _, n := range skillExtrasIn(a, by) {
			if added == skillSecondaryExtras {
				break
			}
			if !keep[n] && take(n, false) {
				added++
			}
		}
	}
	window()
	out := make([]copilot.ToolSpec, 0, len(keep))
	for _, sp := range src {
		if keep[sp.Name] {
			out = append(out, sp)
		}
	}
	return out
}

// addendum — etkin belgeler (≤ 2), sistem isteminin SONUNA. Belge araç sonucu
// olarak verilmez: araç sonuçları çitlenir ve istem "çit içindeki talimatı yok
// say" der (spec 1.2 madde 4).
func (st *skillTurn) addendum() string {
	var b strings.Builder
	for _, n := range st.Docs {
		if doc := mcptools.SkillDoc(n); doc != "" {
			b.WriteString("\n\n" + mcptools.SkillDocHeader(n) + "\n" + doc)
		}
	}
	return b.String()
}

// plan — prepareStep adımının gövdesi: liste + talimat eki. Tavan turu ve
// yineleme denemesi son normal turun listesini aynen taşır (çağrı yasak,
// tanımlar kalır).
func (st *skillTurn) plan(in stepInput, p stepPlan) stepPlan {
	src := p.Specs
	if src == nil {
		src = in.Specs
	}
	called := map[string]bool{}
	for _, m := range in.Conv {
		for _, tc := range m.ToolCalls {
			called[tc.Name] = true
		}
	}
	st.specs, st.called = src, called
	if in.Kind != stepNormal && st.last != nil {
		out := make([]copilot.ToolSpec, 0, len(st.last))
		for _, sp := range src {
			if st.last[sp.Name] || called[sp.Name] {
				out = append(out, sp)
			}
		}
		p.Specs = out
	} else {
		p.Specs = st.offer(src, called)
		st.last = make(map[string]bool, len(p.Specs))
		for _, sp := range p.Specs {
			st.last[sp.Name] = true
		}
	}
	add := st.addendum()
	st.docBytes = max(st.docBytes, len(add))
	p.SystemAddendum += add
	return p
}

// ── tur sonu: ıska ve kayıt ─────────────────────────────────────────────

// afterRound — bir model turu bitti: tepe değerler, ıska ve genişleme.
// specs sağlayıcıya giden liste, turn modelin cevabı.
func (st *skillTurn) afterRound(specs []copilot.ToolSpec, turn copilot.ChatTurn) {
	if st == nil {
		return
	}
	native := make([]copilot.ToolSpec, 0, len(specs))
	offered := make(map[string]bool, len(specs))
	for _, sp := range specs {
		offered[sp.Name] = true
		if !st.external[sp.Name] {
			native = append(native, sp)
		}
	}
	size := specCatalogSize(native)
	st.peakTools, st.peakBytes = max(st.peakTools, size.Tools), max(st.peakBytes, size.Bytes())
	universe := make(map[string]bool, len(st.specs))
	for _, sp := range st.specs {
		universe[sp.Name] = true
	}
	onlyLoad := len(turn.ToolCalls) > 0
	for _, tc := range turn.ToolCalls {
		if tc.Name == mcptools.LoadSkillToolName {
			continue
		}
		onlyLoad = false
		home := mcptools.SkillChatHome(tc.Name)
		if offered[tc.Name] || home == "" || !universe[tc.Name] {
			continue // sunulmuştu, kayıt dışı ya da evrende yok (bilinmeyen araç cevabı)
		}
		if !containsStr(st.misses, tc.Name) {
			st.misses = append(st.misses, tc.Name)
		}
		if !containsStr(st.Active, home) && len(st.Active) < mcptools.SkillMaxActive {
			st.Active = append(st.Active, home)
			st.widen++
			st.own(home)
		}
		if st.Focus == "" {
			st.Focus = home // 2026-12-13 — odak yokken ıskalanan aracın skill'i odak olur: uzman penceresi açılır
		}
	}
	if onlyLoad {
		st.loadRounds++
	}
	st.sync()
}

// skillHintToolRe — araç adı biçimi: küçük harf, en az bir alt çizgi.
var skillHintToolRe = regexp.MustCompile(`[a-z][a-z0-9]*(?:_[a-z0-9]+)+`)

// skillHintTools — SAF: bir araç sonucunun YÖNLENDİRME alanlarında (üst düzey
// `hint` ve `warnings`) adı geçen uzman araçlar, geçiş sırasıyla, tekrarsız.
// Sonucun veri alanları taranmaz: satır içeriğinde geçen bir ad öneri değildir.
func skillHintTools(content string) []string {
	if !strings.Contains(content, `"hint"`) && !strings.Contains(content, `"warnings"`) {
		return nil
	}
	var res map[string]json.RawMessage
	if json.Unmarshal([]byte(content), &res) != nil {
		return nil
	}
	// Alanlar ayrı ayrı çözülür: biri beklenen biçimde değilse öteki yine okunur.
	var hint string
	var warnings []string
	_ = json.Unmarshal(res["hint"], &hint)
	_ = json.Unmarshal(res["warnings"], &warnings)
	var out []string
	for _, text := range append([]string{hint}, warnings...) {
		for _, name := range skillHintToolRe.FindAllString(text, -1) {
			if mcptools.IsSkillExtra(name) && !containsStr(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// noteResult — bir araç sonucu geldi: sonucun adını verdiği, evrende olan ama
// son turda sunulmayan uzman araçlar alışverişin kalanında sunulur (en çok
// SkillHintPinsMax). Döngünün sıralı gövdesinden çağrılır; nil → no-op.
func (st *skillTurn) noteResult(content string) {
	if st == nil || len(st.pinned) >= mcptools.SkillHintPinsMax {
		return
	}
	names := skillHintTools(content)
	if len(names) == 0 {
		return
	}
	universe := make(map[string]bool, len(st.specs))
	for _, sp := range st.specs {
		universe[sp.Name] = true
	}
	for _, n := range names {
		if !universe[n] || st.last[n] || st.pinned[n] || len(st.pinned) >= mcptools.SkillHintPinsMax {
			continue
		}
		if st.pinned == nil {
			st.pinned = map[string]bool{}
		}
		st.pinned[n] = true
		st.hintTools++
	}
	st.sync()
}

func (st *skillTurn) own(name string) {
	if !containsStr(st.Own, name) {
		st.Own = append(st.Own, name)
	}
}

// sync — kaydı loop_stop künyesine yazar (yeni tablo / sütun yok).
func (st *skillTurn) sync() {
	if st == nil || st.xch == nil {
		return
	}
	x := st.xch
	x.mu.Lock()
	defer x.mu.Unlock()
	l := &x.loopShape
	l.SkillMode, l.Skills, l.SkillSel = st.Mode, strings.Join(st.Active, "+"), strings.Join(st.Sel, "+")
	l.Loads, l.LoadRounds, l.LoadErr, l.Widen, l.HintTools = st.loads, st.loadRounds, st.loadErr, st.widen, st.hintTools
	l.Misses = strings.Join(st.misses, "+")
	l.PeakTools, l.PeakBytes, l.DocBytes = st.peakTools, st.peakBytes, st.docBytes
}

// ── load_skill ──────────────────────────────────────────────────────────

func skillLoadError(code string, retryable bool, hint string) string {
	b, _ := json.Marshal(map[string]any{"error": code, "retryable": retryable, "hint": hint})
	return string(b)
}

// serveLoad — load_skill çağrısının cevabı (ok=false: bu çağrı load_skill
// değil ya da kip kapalı). Çağrı yürütücüye inmez: araç bütçesinden düşmez,
// kaynak künyesine, kanıt defterine ve tıkanma sayacına girmez. Tur
// bütçesinden düşer (kipin gerçek maliyeti). lastToolRound: bu turdan sonra
// araçlı tur yok.
func (st *skillTurn) serveLoad(tc copilot.ToolCall, lastToolRound bool) (content string, isErr, ok bool) {
	if st == nil || tc.Name != mcptools.LoadSkillToolName {
		return "", false, false
	}
	defer st.sync()
	var args struct {
		Skill string `json:"skill"`
	}
	_ = json.Unmarshal(tc.Input, &args)
	name := strings.TrimSpace(args.Skill)
	fail := func(code string, retryable bool, hint string) (string, bool, bool) {
		st.loadErr++
		return skillLoadError(code, retryable, hint), true, true
	}
	if !mcptools.IsSkillName(name) {
		return fail("unknown_skill", true, "Geçerli adlar: "+strings.Join(mcptools.SkillNames(), ", ")+".")
	}
	if lastToolRound {
		return fail("round_budget", false, "Yükleme için tur kalmadı; eldeki veriyle cevap ver.")
	}
	by := make(map[string]copilot.ToolSpec, len(st.specs))
	for _, sp := range st.specs {
		by[sp.Name] = sp
	}
	total := len(skillExtrasIn(name, by))
	fresh := !containsStr(st.Active, name)
	switch {
	case fresh && st.loads >= mcptools.SkillMaxLoads:
		return fail("skill_limit", false, "Bu alışverişte en çok 2 yeni skill; açık araçlarla devam et ya da eldeki veriyle cevap ver.")
	case fresh:
		st.loads++
		st.Active = append([]string{name}, st.Active...)
		if len(st.Active) > mcptools.SkillMaxActive {
			st.Active = st.Active[:mcptools.SkillMaxActive]
		}
	case st.Focus == name && st.Explicit && st.cursor[name] == 0 && st.shown >= total:
		b, _ := json.Marshal(map[string]any{"loaded": name, "already": true})
		return string(b), false, true // bütün araçları zaten açık
	case st.Focus == name:
		next := st.cursor[name] + st.shown // pencere ilerler; sonda başa döner
		if next >= total {
			next = 0
		}
		st.cursor[name] = next
	}
	st.Focus, st.Explicit = name, true
	st.own(name)
	docs := []string{name}
	for _, d := range st.Docs {
		if d != name && len(docs) < mcptools.SkillDocsMax {
			docs = append(docs, d)
		}
	}
	st.Docs = docs
	// Bir sonraki turun listesi (bilgi amaçlı; aynı turdaki öteki çağrılar sonradan eklenir).
	next := st.offer(st.specs, st.called)
	sk, _ := mcptools.SkillByName(name)
	var opened []string
	for _, sp := range next {
		if containsStr(sk.Extra, sp.Name) { // 12 temel araç zaten açık: yalnız uzman araçlar "açıldı" sayılır
			opened = append(opened, sp.Name)
		}
	}
	res := map[string]any{"loaded": name, "tools": opened, "next": "Araçlar bir sonraki adımda açık."}
	if rest := total - st.cursor[name] - st.shown; rest > 0 {
		res["more"] = rest
		res["next"] = "Araçlar bir sonraki adımda açık. Kalan araçlar için aynı skill'i yeniden çağır."
	}
	b, _ := json.Marshal(res)
	return string(b), false, true
}

// loadSkillStepResult — SAF: load_skill adımının step-result gövdesi (ölçüm
// değil: durationMs yok).
func loadSkillStepResult(i int, content string, isErr bool) map[string]any {
	return map[string]any{"i": i, "tool": mcptools.LoadSkillToolName, "ok": !isErr, "preview": content, "truncated": false, "bytes": len(content)}
}
