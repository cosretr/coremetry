package cosrelearn

// loop_stop.go — CoSRE ölçüm: serbest araç döngüsünün tur başına KÜNYESİ.
// Sohbet turu bitince sunucu tek bir loop_stop sistem sinyali yazar
// (cosre_signals; yeni tablo / kolon YOK):
//
//	stop=<neden> rounds=<n> calls=<n> tools=<n> schema_bytes=<n> overflow=<retried|failed>
//
// stop      döngünün durma nedeni (api/chat_stop.go kapalı kümesi; bilinmeyen
//           değer "other"a katlanır — kardinalite sınırlı)
// rounds    harcanan model turu · calls modelin istediği araç çağrısı
// tools     modele gönderilen araç kataloğu boyu · schema_bytes o kataloğun
//           JSON baytı (ad + açıklama + giriş şeması; küçük modelin bağlamını
//           yiyen "schema soup" ölçüsü)
// overflow  bağlam taştı: retried = geçmiş küçültülüp yeniden denendi
//           (KIRPILMIŞ bağlamla cevap), failed = yine sığmadı
// free      v0.10.2480: bütçeden DÜŞMEYEN çağrı (kayıttan / aynı tur önbelleği);
//           calls artık yalnız harcanan hak. 0 ise yazılmaz.
// tier      v0.10.2480 (H): karmaşıklık kademesi simple|medium|complex;
//           cue_fallback=1 → sınıflandırıcı kararı yoktu, deterministik işaret.
// stuck     v0.10.2493 (yakınsama audit'i C4): modele tıkanma ipucu verildi;
//           same_result ve/veya empty_streak, "+" ile (kapalı küme). Yoksa
//           yazılmaz. v0.10.2494: error_signal_unread (hata sinyali okunmadan
//           ipucu, K14 a) aynı listede.
// skills    v0.10.2501: döngü-önce turun skill kipinin (api/chat_skill_mode.go)
//           son etkin skill'leri "+" ile (kapalı küme); misses o tur
//           sunulmadan çağrılan araçlar (en çok loopMissesMax ad). Yalnız kip
//           etkin turda. v0.10.2494–2535 arası C9 gölge kaydı (skillShadow)
//           aynı anahtarlara ek olarak would_tools, would_bytes ve route
//           yazıyordu; v0.10.2535'da kalktı (operatör kararı 7), eski
//           satırlardaki bu üç anahtar okunmaz.
// struct_rounds text_rounds nocall_rounds length_rounds
//           v0.10.2495 (loop-first audit dilim 1): model turlarının araç
//           çağrısı kaynağı — yapılandırılmış tool_calls / metinden ayrıştırılan
//           (provider/toolcall_text.go) / çağrısız — ve finish_reason=length
//           ile kesilen tur sayısı. Dördü birlikte, en az bir tur sayıldıysa
//           yazılır.
// fast_thinking
//           v0.10.2499: basit sınıflanan turda düşünme kararı — 1 = model
//           turları düşünme kapalı gitti, 0 = profilin anahtarı yok (istek
//           değişmedi). Ayar kapalıyken ya da tur basit değilken yazılmaz.
// arg_checked arg_bad arg_bad_tools
//           v0.10.2553: araç argümanı şema doğrulaması (ai.toolArgValidation
//           chat=warn|enforce; agent/tools/schema_scope.go) — doğrulanan çağrı,
//           şema uyarısı alan çağrı ve uyarı alan araç adları ("+" ile, en
//           çok loopArgBadToolsMax). Sayaçlar sabit boylu (loop_first ile
//           fast_thinking arasında), ad listesi listelerin arasında misses'ten önce. Kip off
//           ya da doğrulanan çağrı yoksa hiçbiri yazılmaz.
//
// SIRA (v0.10.2532, chat-improvement dilim 1): ayrıntı 512 B'ta kırpılır
// (api/cosre_quality.go). Sabit boylu alanlar önce — stop rounds calls tools
// schema_bytes overflow free tier cue_fallback struct/text/nocall/length_rounds
// loop_first fast_thinking fills, sonra kip sayaçları (skill_mode loads
// load_rounds load_err widen peak_tools peak_bytes doc_bytes) — değişken boylu
// listeler EN SONDA (v0.10.2553: arg_checked arg_bad loop_first ile fast_thinking arasında):
// stuck arg_bad_tools skills sel misses. Kırpılırsa yalnız liste kuyruğu düşer. Okuyucular
// anahtar=değer okur (sıra bağımsız); S4'ün extract / position ifadeleri aynı
// değerleri verir. Panel: GET /api/ai/loop-health (api/ai_loop_health.go).
//
// Başarısız tur dedektörü bu sinyalden gerekçe okur (failed_turns.go,
// loopStopFail tablosu): round_cap (tur / çağrı / token tavanı),
// context_overflow; v0.10.2533: truncated, empty_turn, deadline. Etiket DEĞİL —
// inceleme kuyruğu; ağırlığı yok (Weight'te değil), gece puanına girmez.

import (
	"strconv"
	"strings"
)

// SigLoopStop — tur başına döngü künyesi (sistem sinyali).
const SigLoopStop = "loop_stop"

// Döngü durma nedenleri (api/chat_stop.go + chat_stop_event.go aynası).
var loopStopKnown = map[string]bool{
	"stop": true, "round_cap": true, "call_cap": true, "token_budget": true,
	"cancelled": true, "deadline": true, "error": true, "approval_pending": true,
	"truncated": true, "empty": true, // v0.10.2495 — toolTransport v2 (api/chat_tool_transport.go)
}

// loopStopFail — durma nedeni → başarısız tur gerekçesi (kapalı tablo).
// stop (cevap), cancelled (kullanıcı ayrıldı; v0.10.1280 "aborted" arıza
// değil), error (etkileşim satırından okunur), approval_pending gerekçe
// doğurmaz. v0.10.2533: truncated / empty / deadline kuyruğa terfi eder.
var loopStopFail = map[string]string{
	"round_cap": FailRoundCap, "call_cap": FailRoundCap, "token_budget": FailRoundCap,
	"truncated": FailTruncated, "empty": FailEmptyTurn, "deadline": FailDeadline,
}

// Bağlam taşması durumları.
const (
	OverflowRetried = "retried"
	OverflowFailed  = "failed"
)

// LoopShape — turun döngü künyesi.
type LoopShape struct {
	Stop        string
	Rounds      int
	Calls       int
	Tools       int
	SchemaBytes int
	Overflow    string // "" | retried | failed
	Free        int    // v0.10.2480 — bütçeden düşmeyen çağrı
	Tier        string // v0.10.2480 — simple | medium | complex | ""
	CueFallback bool   // v0.10.2480 — kademe deterministik işaretten
	// Stuck — v0.10.2493: tıkanma ipucu nedenleri, "+" ile (same_result |
	// empty_streak); metin, LoopShape karşılaştırılabilir kalsın.
	Stuck string
	// Skills / Misses — skill kipinin etkin kümesi ve ıskaları (aşağıda,
	// SkillMode); Skills boşsa ikisi de yazılmaz.
	Skills string
	Misses string
	// v0.10.2495 — model turu sayaçları (araç çağrısı kaynağı + kesilme).
	StructRounds int
	TextRounds   int
	NocallRounds int
	LengthRounds int
	// LoopFirst — v0.10.2497 (loop-first audit dilim 3): tur döngü-önce kipinde
	// koştu. Yalnız doğruyken `loop_first=1` yazılır.
	LoopFirst bool
	// v0.10.2501 — döngü-önce turun skill kipi (api/chat_skill_mode.go;
	// loop-first-spec 1.6). SkillMode boşsa hiçbiri yazılmaz. Skills (son
	// etkin küme) ve Misses (sunulmadan çağrılan araçlar) alanları bu kaydı
	// taşır.
	SkillMode  string // server | model
	SkillSel   string // signal+state+offer+default (server kipinin seçim kaynağı)
	Loads      int    // load_skill ile açılan yeni skill
	LoadRounds int    // çağrıları yalnız load_skill olan model turu (ek tur maliyeti)
	LoadErr    int    // hatayla dönen load_skill
	Widen      int    // ıska ile etkin kümeye eklenen skill
	HintTools  int    // bir araç sonucu adını verdiği için açılan uzman araç (2026-12-13)
	PeakTools  int    // bir turda sunulan en çok araç
	PeakBytes  int    // bir turda sunulan en büyük katalog (bayt)
	DocBytes   int    // isteme eklenen en büyük talimat eki (bayt)
	// FastThinking — v0.10.2499: basit tur kararı (cosre_conversation.
	// fastThinking açık + tur basit sınıflandı). "1" = model turları düşünme
	// kapalı gitti, "0" = profilin düşünme anahtarı yok, istek değişmedi;
	// "" = karar yok (ayar kapalı ya da tur basit değil) → anahtar yazılmaz.
	FastThinking string
	// v0.10.2553 — araç argümanı şema doğrulaması (warn kipi ölçümü):
	// ArgChecked doğrulanan çağrı, ArgBad şema uyarısı alan çağrı,
	// ArgBadTools uyarı alan araç adları "+" ile. ArgChecked 0 ise üçü de
	// yazılmaz.
	ArgChecked  int
	ArgBad      int
	ArgBadTools string
	// Fills — sunucunun kapsamdan doldurduğu argüman türleri, "+" ile
	// (pod | service | env | window; api/chat_slots.go, cosre_conversation.argFill).
	// Boşsa yazılmaz; fast_thinking'ten sonra `fills=…`.
	Fills string
	// Araç dizisi örnekleri (tool-sequence-examples-spec dilim 1; ayar
	// cosre_conversation.toolExamples shadow | on): getirim koştuysa ExRan,
	// Ex bulunan örnek sayısı (≤ 2), ExSim en iyi örneğin benzerliği (yüzde,
	// 0–100), ExFirst en iyi örneğin ilk aracı. Getirim koşmadıysa (off,
	// döngü-önce değil) hiçbiri yazılmaz — künye bayt aynı. Sıra: fills'ten
	// sonra `ex=N` ve yalnız N > 0 iken `exsim=… exfirst=…`.
	ExRan   bool
	Ex      int
	ExSim   int
	ExFirst string
}

// loopFillsKnown — fills değerlerinin kapalı kümesi (yazım sırası).
var loopFillsKnown = []string{"pod", "service", "env", "window"}

// writeLoopFills — SAF: bilinen doldurma türleri, sabit sırayla; boşsa hiç.
func writeLoopFills(b *strings.Builder, raw string) {
	got := strings.Split(raw, "+")
	var out []string
	for _, k := range loopFillsKnown {
		for _, g := range got {
			if g == k {
				out = append(out, k)
				break
			}
		}
	}
	if len(out) > 0 {
		b.WriteString(" fills=" + strings.Join(out, "+"))
	}
}

// writeLoopToolExamples — SAF: örnek getiriminin künyesi (bkz. LoopShape.ExRan).
func writeLoopToolExamples(b *strings.Builder, l LoopShape) {
	if !l.ExRan {
		return
	}
	n := min(max(l.Ex, 0), 9)
	b.WriteString(" ex=" + strconv.Itoa(n))
	if n == 0 {
		return
	}
	b.WriteString(" exsim=" + strconv.Itoa(min(max(l.ExSim, 0), 100)))
	if loopToolName(l.ExFirst) {
		b.WriteString(" exfirst=" + l.ExFirst)
	}
}

// loopSkillsKnown — skills değerlerinin kapalı kümesi (mcptools.Skills aynası; api testi pinler).
var loopSkillsKnown = map[string]bool{"health": true, "traces": true, "logs": true, "metrics": true,
	"changes": true, "topology": true, "problems": true, "knowledge": true}

// loopMissesMax — misses'e yazılan en çok ad.
const loopMissesMax = 6

// loopArgBadToolsMax — arg_bad_tools'a yazılan en çok ad (v0.10.2553).
const loopArgBadToolsMax = 4

// loopToolName — araç adı biçimi ([a-z0-9_], ≤64); başka biçim yazılmaz.
func loopToolName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// LoopSkillsKnown — kapalı kümenin kopyası (api aynalık testi için).
func LoopSkillsKnown() map[string]bool {
	out := make(map[string]bool, len(loopSkillsKnown))
	for k := range loopSkillsKnown {
		out[k] = true
	}
	return out
}

// loopStuckKnown — stuck değerlerinin kapalı kümesi (agent/tools aynası).
var loopStuckKnown = map[string]bool{"same_result": true, "empty_streak": true, "error_signal_unread": true} // v0.10.2494 — K14 a

// loopTiers — tier değerinin kapalı kümesi (kardinalite sınırlı).
var loopTiers = map[string]bool{"simple": true, "medium": true, "complex": true}

// LoopStopDetail — SAF: künye → sinyal ayrıntısı (sabit anahtar sırası).
func LoopStopDetail(l LoopShape) string {
	stop := l.Stop
	if stop == "" {
		stop = "none"
	} else if !loopStopKnown[stop] {
		stop = "other"
	}
	var b strings.Builder
	b.WriteString("stop=" + stop)
	for _, kv := range []struct {
		k string
		v int
	}{{"rounds", l.Rounds}, {"calls", l.Calls}, {"tools", l.Tools}, {"schema_bytes", l.SchemaBytes}} {
		b.WriteString(" " + kv.k + "=" + strconv.Itoa(max(kv.v, 0)))
	}
	if l.Overflow == OverflowRetried || l.Overflow == OverflowFailed {
		b.WriteString(" overflow=" + l.Overflow)
	}
	if l.Free > 0 {
		b.WriteString(" free=" + strconv.Itoa(l.Free))
	}
	if loopTiers[l.Tier] {
		b.WriteString(" tier=" + l.Tier)
		if l.CueFallback {
			b.WriteString(" cue_fallback=1")
		}
	}
	// v0.10.2532 (chat-improvement dilim 1) — SIRA: sabit boylu sayaçlar ve
	// kapalı küme bayrakları ÖNCE, değişken boylu listeler (stuck, skills,
	// sel, misses) EN SONDA. Ayrıntı 512 B'ta kırpılır (api/cosre_quality.go
	// cosreSignalDetailMax); kırpılırsa yalnız liste kuyruğu (çoğunlukla
	// misses) düşer. Ayrıştırıcı anahtar=değer okur: eski sırayla yazılmış
	// kayıt aynı değerleri verir (TestParseLoopStopDetailOldOrder).
	if l.StructRounds > 0 || l.TextRounds > 0 || l.NocallRounds > 0 || l.LengthRounds > 0 {
		for _, kv := range []struct {
			k string
			v int
		}{{"struct_rounds", l.StructRounds}, {"text_rounds", l.TextRounds}, {"nocall_rounds", l.NocallRounds}, {"length_rounds", l.LengthRounds}} {
			b.WriteString(" " + kv.k + "=" + strconv.Itoa(max(kv.v, 0)))
		}
	}
	if l.LoopFirst {
		b.WriteString(" loop_first=1")
	}
	if l.ArgChecked > 0 { // v0.10.2553 — sabit boylu (~26 B)
		b.WriteString(" arg_checked=" + strconv.Itoa(l.ArgChecked) + " arg_bad=" + strconv.Itoa(max(l.ArgBad, 0)))
	}
	if l.FastThinking == "1" || l.FastThinking == "0" { // v0.10.2499
		b.WriteString(" fast_thinking=" + l.FastThinking)
	}
	writeLoopFills(&b, l.Fills)
	writeLoopToolExamples(&b, l)
	skills := loopJoinKnown(l.Skills, func(s string) bool { return loopSkillsKnown[s] }, len(loopSkillsKnown))
	mode := loopSkillModes[l.SkillMode]
	if mode {
		writeLoopSkillModeCounters(&b, l) // v0.10.2501 — yalnız kip etkin turda
	}
	if st := loopJoinKnown(l.Stuck, func(s string) bool { return loopStuckKnown[s] }, len(loopStuckKnown)); len(st) > 0 {
		b.WriteString(" stuck=" + strings.Join(st, "+"))
	}
	if l.ArgChecked > 0 && l.ArgBad > 0 { // v0.10.2553 — liste; misses'ten önce
		if bt := loopJoinKnown(l.ArgBadTools, loopToolName, loopArgBadToolsMax); len(bt) > 0 {
			b.WriteString(" arg_bad_tools=" + strings.Join(bt, "+"))
		}
	}
	if !mode && len(skills) == 0 { // seçim yok, kip yok → liste yok (bayt aynı)
		return b.String()
	}
	if len(skills) > 0 {
		b.WriteString(" skills=" + strings.Join(skills, "+"))
	}
	if mode {
		if sel := loopJoinKnown(l.SkillSel, func(s string) bool { return loopSkillSel[s] }, len(loopSkillSel)); len(sel) > 0 {
			b.WriteString(" sel=" + strings.Join(sel, "+"))
		}
	}
	if ms := loopJoinKnown(l.Misses, loopToolName, loopMissesMax); len(ms) > 0 {
		b.WriteString(" misses=" + strings.Join(ms, "+")) // hep EN SON (kırpılırsa düşen tek alan)
	}
	return b.String()
}

// ParseLoopStopDetail — SAF: ayrıntı → künye (bozuk alan yok sayılır).
func ParseLoopStopDetail(d string) LoopShape {
	var l LoopShape
	for _, f := range strings.Fields(d) {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			continue
		}
		n, _ := strconv.Atoi(v)
		switch k {
		case "stop":
			l.Stop = v
		case "rounds":
			l.Rounds = n
		case "calls":
			l.Calls = n
		case "tools":
			l.Tools = n
		case "schema_bytes":
			l.SchemaBytes = n
		case "overflow":
			l.Overflow = v
		case "free":
			l.Free = n
		case "tier":
			l.Tier = v
		case "cue_fallback":
			l.CueFallback = n == 1
		case "stuck":
			l.Stuck = v
		case "skills":
			l.Skills = v
		case "misses":
			l.Misses = v
		case "struct_rounds":
			l.StructRounds = n
		case "text_rounds":
			l.TextRounds = n
		case "nocall_rounds":
			l.NocallRounds = n
		case "length_rounds":
			l.LengthRounds = n
		case "loop_first":
			l.LoopFirst = n == 1
		case "skill_mode":
			if loopSkillModes[v] {
				l.SkillMode = v
			}
		case "sel":
			l.SkillSel = v
		case "loads":
			l.Loads = n
		case "load_rounds":
			l.LoadRounds = n
		case "load_err":
			l.LoadErr = n
		case "widen":
			l.Widen = n
		case "hint_tools":
			l.HintTools = n
		case "peak_tools":
			l.PeakTools = n
		case "peak_bytes":
			l.PeakBytes = n
		case "doc_bytes":
			l.DocBytes = n
		case "fills":
			l.Fills = v
		case "arg_checked":
			l.ArgChecked = n
		case "arg_bad":
			l.ArgBad = n
		case "arg_bad_tools":
			l.ArgBadTools = v
		case "ex":
			l.ExRan, l.Ex = true, n
		case "exsim":
			l.ExSim = n
		case "exfirst":
			if loopToolName(v) {
				l.ExFirst = v
			}
		case "fast_thinking":
			if v == "1" || v == "0" {
				l.FastThinking = v
			}
		}
	}
	return l
}

// LoopStopReasons — SAF: loop_stop ayrıntısı → başarısız tur gerekçeleri.
func LoopStopReasons(d string) []string {
	l := ParseLoopStopDetail(d)
	var out []string
	if k := loopStopFail[l.Stop]; k != "" {
		out = append(out, k)
	}
	if l.Overflow == OverflowRetried || l.Overflow == OverflowFailed {
		out = append(out, FailCtxOverflow)
	}
	return out
}

// ContextOverflowText — SAF: hata metni bağlam taşması mı (ham sağlayıcı
// metni ya da sohbetin TR mesajı chatOverflowMessageTR).
func ContextOverflowText(msg string) bool {
	m := strings.ToLower(msg)
	for _, kw := range []string{"bağlam penceresine sığmadı", "context length", "context_length", "context window",
		"maximum context", "context_length_exceeded", "prompt is too long"} {
		if strings.Contains(m, kw) {
			return true
		}
	}
	return false
}

// loopSkillModes — skill_mode değerinin kapalı kümesi (off yazılmaz).
var loopSkillModes = map[string]bool{"server": true, "model": true}

// loopSkillSel — sel değerlerinin kapalı kümesi.
var loopSkillSel = map[string]bool{"signal": true, "state": true, "offer": true, "default": true}

// loopJoinKnown — SAF: "+" listesinden geçerli değerler, yazım sırasıyla, en çok limit.
func loopJoinKnown(raw string, ok func(string) bool, limit int) []string {
	var out []string
	for _, s := range strings.Split(raw, "+") {
		if ok(s) && len(out) < limit {
			out = append(out, s)
		}
	}
	return out
}

// writeLoopSkillModeCounters — v0.10.2501: skill kipinin sabit boylu alanları
// (kip adı + sıfırdan büyük sayaçlar); listeleri (skills, sel, misses)
// LoopStopDetail sonda yazar.
func writeLoopSkillModeCounters(b *strings.Builder, l LoopShape) {
	b.WriteString(" skill_mode=" + l.SkillMode)
	for _, kv := range []struct {
		k string
		v int
	}{{"loads", l.Loads}, {"load_rounds", l.LoadRounds}, {"load_err", l.LoadErr}, {"widen", l.Widen}, {"hint_tools", l.HintTools},
		{"peak_tools", l.PeakTools}, {"peak_bytes", l.PeakBytes}, {"doc_bytes", l.DocBytes}} {
		if kv.v > 0 {
			b.WriteString(" " + kv.k + "=" + strconv.Itoa(kv.v))
		}
	}
}
