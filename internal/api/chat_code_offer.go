package api

// chat_code_offer.go — v0.10.2540 (operatör onayı 2026-12-04): bağımsız
// sohbette "Kodu da inceleyeyim mi?" teklifi.
//
// Bugüne dek kod okuma yalnız composer'ın "Kod" hapıyla açılıyordu; hata /
// yavaşlık sorusunda kodun yardımcı olabileceğini kullanıcıya söyleyen yol
// yoktu. Teklif SUNUCUNUN KURALIYLA çıkar (model çağrısı yok, modelin
// metninden türetme yok) ve kabulü Kod hapıyla EŞDEĞER onaydır:
//
//  1. KARAR (decideCodeOffer, SAF, tablo-testli): ayar açık + v2 + bağımsız
//     sohbet (panel takibi değil, değerlendirme değil) + hap kapalı + konuşma
//     kod-kilitli değil ve önceden onaylanmamış + bekleyen başka soru yok +
//     konuşma hatırlanabiliyor (kullanıcı + Redis) + konuşmada daha önce
//     teklif edilmemiş +
//     sinyal (turda hata / yavaşlık / davranış okuyan bir araç çağrıldı —
//     codeOfferSignalTools) + turda TEK servis
//     (ekran servisi ∪ araç sonuçlarının servisleri; kapsam kuralı
//     chat_resolved_code_scope.go scopeServicesFrom) + kod turu MÜMKÜN
//     (decideCodeTurn'ün AYNI girdileri, hap açıkmış gibi) + servisin deposu
//     ağsız çözülüyor (sourceRepoFor: katalog pini fail-closed → ad
//     konvansiyonu). Pahalı iki girdi yalnız öteki her koşul geçince okunur.
//  2. TEL: cevap AYNEN gider; ardından `question` olayı (data-question,
//     kind code_offer, subject = servis; seçenekler yes / no). Önyüz başlığı
//     ve düğmeleri TR / EN katalogdan çizer. Bekleyen soru Redis bağlamına
//     yazılır (chatPendingAsk) ve konuşma "teklif edildi" diye işaretlenir.
//  3. CEVAP (chatCodeOfferReply, her kademeden ÖNCE): kart tıkı
//     (context.clarifyOption) ya da yazıyla "evet" / "olur incele" → önceki
//     soru context.code ile yeniden yürür: istek decideCodeTurn'den GEÇER
//     (yeni gevşek yol yok — token / kimliksiz çağıran, DevOps, toolset,
//     yerel profil kapıları aynen; yerel profil yoksa dürüst kapalı step).
//     Onay konuşmaya yazılır (CodeOffer.OptIn): sonraki turlar da hap açık
//     gibi koşar; kullanıcının kalıcı hap tercihi DEĞİŞMEZ. "Hayır" → kısa
//     LLM'siz cevap. Başka bir metin → bekleyen soru düşer, tur yeni soru.
//  4. AÇIK İSTEK: "kodu incele", "koda da bak", "review the code" … (SAF kalıp
//     listesi, isExplicitCodeAsk) teklif değil o turun ONAYIDIR: tur hap açık
//     gibi koşar, aynı kapılardan geçer (chat_code_ask.go). Kullanıcının kalıcı
//     hap tercihi ve konuşmanın onayı değişmez.

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	pendingKindCodeOffer = "code_offer"
	codeOfferYes         = "yes"
	codeOfferNo          = "no"
	// codeOfferDeclinedTR — "Hayır" cevabının LLM'siz metni.
	codeOfferDeclinedTR = "Tamam, kodu okumadan devam ediyorum."
)

// codeOfferMark — konuşmanın teklif durumu (Redis bağlamı; CodeSticky gibi
// çalışma kümesi DEĞİL: clear_context ve durum TTL'i silmez).
type codeOfferMark struct {
	// Offered — bu konuşmada teklif bir kez çıktı (kabul, ret ya da yok sayma
	// fark etmez; kural tekrar teklif etmez).
	Offered bool `json:"offered,omitempty"`
	// OptIn — kullanıcı teklifi kabul etti: konuşmanın sonraki turları
	// context.code ile koşar (kapılar her turda yeniden uygulanır).
	OptIn bool `json:"optIn,omitempty"`
}

// codeOfferQuestionTR — SAF: kartın düz metin karşılığı (arşiv ve kartı
// çizemeyen istemci; önyüz başlığı katalogdan çizer).
func codeOfferQuestionTR(svc string) string {
	return "Kodu da inceleyeyim mi? " + svc + " deposunu okurum; bu konuşma yerel modelde kalır."
}

// codeOfferQuestion — SAF: data-question gövdesi.
func codeOfferQuestion(svc string) questionPayload {
	return questionPayload{Kind: pendingKindCodeOffer, Text: codeOfferQuestionTR(svc), Subject: svc, AllowFree: true,
		Options: []questionOption{{ID: codeOfferYes, Label: "Evet, incele"}, {ID: codeOfferNo, Label: "Hayır"}}}
}

// codeOfferSignalTools — hata / yavaşlık / davranış okuyan araçlar: turda
// biri çağrıldıysa (guided ön-getirmesi ya da model) soru kodun cevap
// verebileceği türdendir. Kapalı küme; sayım / envanter / metrik listesi
// araçları sinyal DEĞİL.
var codeOfferSignalTools = map[string]bool{
	// trace / istek davranışı
	"get_trace": true, "search_traces": true, "query_traces": true, "trace_stats": true, "find_trace_by_span": true,
	"pivot_from_trace": true, "get_exemplar_traces": true, mcptools.FindTracesName: true, mcptools.ExplainTraceName: true,
	mcptools.TracesSearchName: true, "find_trace_by_request_id": true,
	// hata / problem / exception
	"list_problems": true, "get_problem": true, "get_problem_root_cause": true, "list_anomalies": true,
	"list_exception_groups": true, "get_exception_samples": true, "similar_problems": true,
	mcptools.LFProblemsName: true, mcptools.LFTopErrorsName: true,
	// servis / operasyon sağlığı, hata logu
	"get_service_health": true, "get_operation_health": true, mcptools.EndpointMetricsName: true,
	mcptools.ExplainLogSpikeName: true, mcptools.GetLogAnomaliesName: true, "log_patterns": true,
}

// codeOfferInputs — kararın SAF girdileri.
type codeOfferInputs struct {
	SettingOn   bool
	V2          bool
	Panel       bool // panel takibi (açıklama / özne) — kendi kod yolu var
	Eval        bool
	Pill        bool // hap zaten açık (context.code)
	Locked      bool // konuşma kod-kilitli (yapışkan ya da istemci ipucu)
	OptIn       bool // teklif bu konuşmada zaten kabul edildi
	CanRemember bool // bekleyen soru bir sonraki tura taşınabilir
	Pending     bool // turda / konuşmada başka bekleyen soru var
	Offered     bool // bu konuşmada teklif daha önce çıktı
	Signal      bool // turda codeOfferSignalTools'tan bir araç çağrıldı
	Services    []string
	// CodePossible — decideCodeTurn(hap açıkmış gibi).On; RepoResolvable —
	// servisin deposu ağsız çözüldü. İkisi pahalı: çağıran yalnız öteki
	// koşullar geçince okur.
	CodePossible   bool
	RepoResolvable bool
}

// decideCodeOffer — SAF: teklif çıkar mı; değilse ilk başarısız koşulun adı.
func decideCodeOffer(in codeOfferInputs) (bool, string) {
	switch {
	case !in.SettingOn:
		return false, "setting_off"
	case !in.V2:
		return false, "v1"
	case in.Panel:
		return false, "panel"
	case in.Eval:
		return false, "eval"
	case in.Pill:
		return false, "pill_on"
	case in.Locked:
		return false, "code_locked"
	case in.OptIn:
		return false, "opted_in"
	case !in.CanRemember:
		return false, "no_memory"
	case in.Pending:
		return false, "pending_ask"
	case in.Offered:
		return false, "already_offered"
	case !in.Signal:
		return false, "no_signal"
	case len(in.Services) != 1:
		return false, "service_count"
	case !in.CodePossible:
		return false, "code_turn_closed"
	case !in.RepoResolvable:
		return false, "repo_unresolved"
	}
	return true, ""
}

// codeAskObjects / codeAskVerbs — açık kod isteğinin TR sözcükleri.
var (
	codeAskObjects = map[string]bool{
		"kodu": true, "kodunu": true, "koda": true, "koduna": true, "kodları": true, "kodlarını": true, "kodlarına": true,
		"repoyu": true, "reposunu": true, "repoya": true, "reposuna": true, "depoyu": true, "deposunu": true, "depoya": true, "deposuna": true,
	}
	codeAskVerbs = []string{"incele", "bak", "oku", "göz", "goz", "kontrol", "gözden", "gozden"}
	// codeAskNegVerbs — olumsuz / ad hâli ("koda bakma", "kodu okumayın").
	// ve edilgen ("kodu okunuyor mu": istek değil soru).
	codeAskNegVerbs = []string{"bakma", "inceleme", "okuma", "bakmay", "incelemey", "okumay", "bakıl", "incelen", "okun", "kontrolü", "kontrolu"}
	// codeAskVoidNext — fiilden sonra gelip isteği bozan sözcükler: "kontrol
	// etme", "kontrol ediliyor mu", "gözden geçirmeden".
	codeAskVoidNext = []string{"etme", "edil", "yapma", "yapıl", "geçirme", "geçiril"}
	// codeAskEN — İngilizce kalıp (fiil + isteğe bağlı belirleyici + nesne).
	codeAskEN = regexp.MustCompile(`\b(review|check|read|inspect|look at|look into|go through)\s+(the\s+|its\s+|this\s+|that\s+)?(source\s+)?(code|codebase|repo|repository)\b`)
)

// codeAskENNeg — İngilizce ret, aynı cümlecikte isteğin önünde; "why don't
// you check the code" rettir değil istektir.
var (
	codeAskENNeg     = regexp.MustCompile(`\b(don['’]?t|do not|doesn['’]?t|never|without|no need|not|avoid|stop|skip)\b`)
	codeAskENPolite  = regexp.MustCompile(`\bwhy (don['’]?t|do not|not)\b`)
	codeAskClauseEnd = regexp.MustCompile(`[.?!;,:]+(?:\s|$)|\n`)
	codeAskCamel     = regexp.MustCompile(`\p{Ll}\p{Lu}`)
	codeAskTicketID  = regexp.MustCompile(`^\pL+-\d+$`)
)

// codeAskCodeID — "bqrz001", "500": kaynak kod değil, kod adı.
var codeAskCodeID = regexp.MustCompile(`^[a-z]{0,6}\d{2,}$`)

// codeAskNotSource — SAF: "hata koduna bak", "ORA-00942 koduna bak",
// "fonksiyon kodunu kontrol et" kaynak kod isteği değildir.
func codeAskNotSource(prev string) bool {
	return codeAskCodeID.MatchString(prev) || strings.HasPrefix(prev, "ora-") ||
		tokenHasPrefix([]string{prev}, "hata", "fonksiyon", "kanal", "durum", "statü", "status", "error", "http", "işlem", "dönüş", "cevap", "yanıt")
}

// codeAskOwnerStems / codeAskLeadWords — "kodu" / "kodunu" sözcüğünün önünde
// gelebilenler: kodun sahibi yazılım ya da ada bağlanmayan sözcük. Bunların
// dışındaki ad ("şube", "ürün", "para birimi") iş kodudur; eşleşme onay
// sayıldığı için tanınmayan ad kabul edilmez (kullanıcı hapı açabilir).
var (
	codeAskOwnerStems = []string{"servis", "service", "uygulama", "proje", "modül", "sınıf", "metod", "metot", "class", "repo", "depo", "backend", "frontend", "java", "kaynak"}
	codeAskLeadWords  = []string{"lütfen", "bir", "de", "da", "şimdi", "önce", "sonra", "ayrıca", "için", "bu", "şu", "o", "bunun", "onun", "şunun", "ve", "hemen", "git", "gidip", "ilgili",
		"tüm", "bütün", "kendi", "sen", "bana", "gerekirse", "direkt", "doğrudan", "artık", "tekrar", "yeniden", "hadi", "evet", "tamam", "olur", "istersen"}
	codeAskSuffixes = []string{"in", "ın", "un", "ün", "nin", "nın", "nun", "nün"} // kesme işaretinden ayrılan ek
)

// codeAskOwnerOK — SAF: toks[i] nesnesinin öncesi kaynak kodu mu gösteriyor.
// Yalın yönelme ("koda", "repoya") ad tamlaması kuramaz, öncesine bakılmaz.
func codeAskOwnerOK(toks []string, i int, clause string) bool {
	if hasTok(toks[i:i+1], "koda", "repoya", "depoya", "repoyu", "depoyu", "kaynak") || i == 0 {
		return true
	}
	p := i - 1
	if p > 0 && hasTok(toks[p:p+1], codeAskSuffixes...) {
		p--
	}
	prev := toks[p : p+1]
	if hasTok(prev, codeAskLeadWords...) || tokenHasPrefix(prev, codeAskOwnerStems...) {
		return true
	}
	if codeAskTicketID.MatchString(prev[0]) {
		return false
	}
	if namesIdentifier(prev[0]) {
		return true
	}
	for _, w := range strings.FieldsFunc(clause, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if codeAskCamel.MatchString(w) && normalizeGuidedMsg(w) == prev[0] { // "LoanService kodunu"
			return true
		}
	}
	return false
}

// isExplicitCodeAsk — SAF, tablo-testli: kullanıcı açıkça kod okumayı mı
// istiyor ("kodu incele", "koda bak", "repoyu incele", "review the code").
// Cümlecik cümlecik bakılır; açık ret ("don't read the code") istek değildir.
func isExplicitCodeAsk(q string) bool {
	for _, clause := range codeAskClauseEnd.Split(strings.TrimSpace(q), -1) {
		if codeAskClause(clause) {
			return true
		}
	}
	return false
}

// codeAskClause — SAF: nesne sözcüğünden sonraki en çok iki sözcükte ("da",
// "de", "bir" geçilir) fiil kökü aranır; olumsuz / ad hâli eşleşmez.
func codeAskClause(clause string) bool {
	norm := normalizeGuidedMsg(clause)
	if at := codeAskEN.FindStringIndex(norm); at != nil {
		return !codeAskENNeg.MatchString(codeAskENPolite.ReplaceAllString(norm[:at[0]], " "))
	}
	toks := guidedTokens(norm)
	for i, t := range toks {
		obj := codeAskObjects[t] || (t == "kaynak" && i+1 < len(toks) && strings.HasPrefix(toks[i+1], "kod"))
		if !obj || i > 0 && codeAskNotSource(toks[i-1]) || !codeAskOwnerOK(toks, i, clause) {
			continue
		}
		start := i + 1
		if t == "kaynak" {
			start = i + 2
		}
		for j := start; j < len(toks) && j <= start+2; j++ {
			w := toks[j]
			if w == "da" || w == "de" || w == "bir" || w == "biraz" {
				continue
			}
			if tokenHasPrefix([]string{w}, codeAskNegVerbs...) {
				return false
			}
			if tokenHasPrefix([]string{w}, codeAskVerbs...) {
				return j+1 >= len(toks) || !tokenHasPrefix(toks[j+1:j+2], codeAskVoidNext...)
			}
			break
		}
	}
	return false
}

// codeOfferReplyClass — SAF: kartın seçeneği (birebir) ya da serbest metin
// (synthReplyClass'ın onay / ret sözcükleri + kısa İngilizce).
func codeOfferReplyClass(option, reply string, v2 bool) string {
	if v2 && (option == codeOfferYes || option == codeOfferNo) {
		return option
	}
	norm := strings.Trim(normalizeGuidedMsg(strings.TrimSpace(reply)), " .!,?")
	switch norm {
	case "yes", "yes please", "sure", "go ahead", "please do", "evet, incele", "evet incele":
		return codeOfferYes
	case "no thanks", "nope", "hayır, gerek yok":
		return codeOfferNo
	}
	switch synthReplyClass(reply) {
	case synthReplyYes:
		return codeOfferYes
	case synthReplyNo:
		return codeOfferNo
	}
	return clarifyReplyDropped
}

// codeOfferReply — cevap turunun sonucu.
type codeOfferReply struct {
	handled  bool // LLM'siz cevap yayınlandı (ret); çağıran "done" yayınlayıp döner
	accepted bool // önceki soru kod turu olarak yeniden yürür
}

// chatCodeOfferReply — bekleyen soru code_offer ise bu turun metnini (ya da
// kart seçeneğini) cevap olarak yorumlar. Bekleyen soru başka türdense
// DOKUNMAZ (chatClarifyReplyTier onu okur).
func (s *Server) chatCodeOfferReply(ctx context.Context, emit func(string, any), req *chatRequest, cst *chatContextState) codeOfferReply {
	if cst == nil || cst.ctx.Pending == nil || cst.ctx.Pending.Kind != pendingKindCodeOffer {
		return codeOfferReply{}
	}
	p, ok := cst.takePending(time.Now())
	if !ok {
		return codeOfferReply{}
	}
	class := codeOfferReplyClass(req.Context.ClarifyOption, lastUserText(req.Messages), cosreV2Marked(ctx))
	args, _ := json.Marshal(map[string]string{"kind": p.Kind, "reply": class})
	if class == clarifyReplyDropped {
		if x := chatExchangeFrom(ctx); x != nil {
			x.noteStep(map[string]any{"tool": clarifyReplyTool, "args": string(args), "i": -1}, time.Now())
		}
		return codeOfferReply{}
	}
	what := "kod incelemesi atlandı"
	if class == codeOfferYes {
		what = "özgün soru kod turu olarak yeniden cevaplanıyor (" + p.Entity + ")"
	}
	n := emitGuidedStep(emit, clarifyReplyTool, string(args))
	emitGuidedStepResult(emit, n, clarifyReplyTool, "bekleyen soru (code_offer): "+clipRunes(p.Question, 200)+"\ncevap: "+class+" — "+what, nil)
	if class == codeOfferNo {
		chatExchangeFrom(ctx).noteRoute("code_offer_declined")
		emit("answer", map[string]any{"text": codeOfferDeclinedTR, "sources": []any{}, "links": []guidedAnswerLink{}, "allowedLinks": []string{}})
		return codeOfferReply{handled: true}
	}
	chatExchangeFrom(ctx).noteRoute("code_offer_accepted")
	req.Messages = replaceLastUserText(req.Messages, p.Question)
	cst.markCodeOffer(func(m *codeOfferMark) { m.OptIn = true })
	return codeOfferReply{accepted: true}
}

// markCodeOffer — konuşmanın teklif işaretini günceller (flush Redis'e taşır).
func (st *chatContextState) markCodeOffer(f func(*codeOfferMark)) {
	if st == nil {
		return
	}
	m := codeOfferMark{}
	if st.ctx.CodeOffer != nil {
		m = *st.ctx.CodeOffer
	}
	f(&m)
	st.ctx.CodeOffer, st.dirty = &m, true
}

// codeOfferOptIn — konuşma teklifi kabul etmiş mi (ayar açıkken).
func codeOfferOptIn(st *chatContextState) bool {
	return st != nil && st.ctx.CodeOffer != nil && st.ctx.CodeOffer.OptIn &&
		chstore.CurrentCosreConversation().CodeOffer == chstore.CosreCodeOfferOn
}

// codeOfferScopeKey — teklifin servis toplayıcısı (kod turu kapsamından
// AYRI anahtar: readSourceCode onu görmez; yalnız teklif kararı okur).
type codeOfferScopeKey struct{}

func codeOfferScopeFrom(ctx context.Context) *resolvedCodeScope {
	rs, _ := ctx.Value(codeOfferScopeKey{}).(*resolvedCodeScope)
	return rs
}

// wrapCodeOfferScope — döngünün kapsam besleyicisi araçlarını teklifin
// toplayıcısına bağlar (toplayıcı yoksa dokunmaz).
func wrapCodeOfferScope(ctx context.Context, byName map[string]mcp.ToolHandler) {
	rs := codeOfferScopeFrom(ctx)
	if rs == nil {
		return
	}
	for n, h := range byName {
		byName[n] = rs.wrap(n, h)
	}
}

// codeOfferTurn — turun teklif bağlamı: servis toplayıcısı + tek atış.
type codeOfferTurn struct {
	scope *resolvedCodeScope
	once  sync.Once
}

// codeOfferBase — SAF olmayan ucuz girdiler (tur başında bilinenler).
func (s *Server) codeOfferBase(ctx context.Context, req *chatRequest, cst *chatContextState, eval, codeSticky bool) codeOfferInputs {
	in := codeOfferInputs{
		SettingOn:   chstore.CurrentCosreConversation().CodeOffer == chstore.CosreCodeOfferOn,
		V2:          cosreV2Marked(ctx),
		Panel:       codeTurnPanelContext(*req),
		Eval:        eval,
		Pill:        req.Context.Code,
		Locked:      codeSticky || req.Context.CodeLocked,
		CanRemember: s.canRemember(cst),
	}
	if cst != nil {
		in.Pending = cst.ctx.Pending != nil
		if m := cst.ctx.CodeOffer; m != nil {
			in.Offered, in.OptIn = m.Offered, m.OptIn
		}
	}
	return in
}

// codeOfferFinish — pahalı iki girdiyi (kod turu mümkün mü, depo çözülüyor
// mu) yalnız öteki her koşul geçince okur ve kararı verir.
func (s *Server) codeOfferFinish(ctx context.Context, req *chatRequest, c *auth.Claims, in codeOfferInputs) (bool, string) {
	opt := in
	opt.CodePossible, opt.RepoResolvable = true, true
	if ok, why := decideCodeOffer(opt); !ok {
		return false, why
	}
	probe := *req
	probe.Context.Code = true
	in.CodePossible = s.chatCodeTurn(ctx, probe, c, false).On
	if in.CodePossible && s.devops != nil && s.devops.Configured() {
		_, miss, _ := s.sourceRepoFor(ctx, in.Services[0])
		in.RepoResolvable = miss == ""
	}
	return decideCodeOffer(in)
}

// emitCodeOffer — kartı yayınlar, bekleyen soruyu ve işareti yazar.
func emitCodeOffer(emit func(string, any), cst *chatContextState, svc, question string) {
	emit(chatQuestionEventKind, codeOfferQuestion(svc))
	cst.setPending(&chatPendingAsk{Kind: pendingKindCodeOffer, Question: clipRunes(strings.TrimSpace(question), chatPendingQuestionMax),
		Entity: svc, AskedAt: time.Now().UnixNano()})
	cst.markCodeOffer(func(m *codeOfferMark) { m.Offered = true })
}

// beginCodeOfferTurn — cevabın ardından kural tabanlı teklif. Ucuz koşullardan
// biri tutmazsa emit ve ctx AYNEN döner (bayt aynı akış).
func (s *Server) beginCodeOfferTurn(ctx context.Context, emit func(string, any), req *chatRequest, c *auth.Claims, cst *chatContextState, xch *chatExchange, eval, codeSticky bool) (func(string, any), context.Context) {
	in := s.codeOfferBase(ctx, req, cst, eval, codeSticky)
	pre := in
	pre.Signal, pre.Services, pre.CodePossible, pre.RepoResolvable = true, []string{"_"}, true, true
	pre.Pending = false // bekleyen soru bu turda okunabilir; cevap anında yeniden bakılır
	if ok, _ := decideCodeOffer(pre); !ok {
		return emit, ctx
	}
	t := &codeOfferTurn{scope: &resolvedCodeScope{set: map[string]bool{}}}
	ctx = context.WithValue(ctx, codeOfferScopeKey{}, t.scope)
	return func(kind string, payload any) {
		emit(kind, payload)
		if kind != "answer" {
			return
		}
		t.once.Do(func() {
			in := s.codeOfferBase(ctx, req, cst, eval, codeSticky)
			in.Signal = codeOfferSignal(xch.toolNames())
			in.Services = codeOfferServices(req.Context.Service, t.scope)
			if ok, _ := s.codeOfferFinish(ctx, req, c, in); ok {
				emitCodeOffer(emit, cst, in.Services[0], lastUserText(req.Messages))
			}
		})
	}, ctx
}

// codeOfferSignal — SAF: turun araçlarından biri sinyal kümesinde mi.
func codeOfferSignal(tools []string) bool {
	for _, t := range tools {
		if codeOfferSignalTools[t] {
			return true
		}
	}
	return false
}

// codeOfferServices — SAF olmayan (kapsam kilidi): ekran servisi ∪ araç
// sonuçlarının servisleri (tekil, sıralı).
func codeOfferServices(screen string, scope *resolvedCodeScope) []string {
	set := map[string]bool{}
	if sv := strings.TrimSpace(screen); sv != "" {
		set[sv] = true
	}
	if scope != nil {
		scope.mu.Lock()
		for k := range scope.set {
			set[k] = true
		}
		scope.mu.Unlock()
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// toolNames — turda çağrılan araçların adları (sıra korunur).
func (x *chatExchange) toolNames() []string {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([]string, 0, len(x.tools))
	for _, t := range x.tools {
		out = append(out, t.Name)
	}
	return out
}
