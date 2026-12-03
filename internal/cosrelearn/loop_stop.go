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
// skills    v0.10.2494 (yakınsama audit'i C9, GÖLGE): skill seçicisinin
//           seçtiği skill'ler "+" ile (kapalı küme); would_tools / would_bytes
//           daraltma açık olsaydı katalog; route fast|investigation (K13 a);
//           misses seçim dışında kalan yürütülmüş yerli çağrılar (en çok
//           loopMissesMax ad). Yalnız cosre_conversation.skillShadow açıkken.
// struct_rounds text_rounds nocall_rounds length_rounds
//           v0.10.2495 (loop-first audit dilim 1): model turlarının araç
//           çağrısı kaynağı — yapılandırılmış tool_calls / metinden ayrıştırılan
//           (provider/toolcall_text.go) / çağrısız — ve finish_reason=length
//           ile kesilen tur sayısı. Dördü birlikte, en az bir tur sayıldıysa
//           yazılır; hep SONDA (eski okuyucular ve S4 sorgusu değişmez).
// fast_thinking
//           v0.10.2499: basit sınıflanan turda düşünme kararı — 1 = model
//           turları düşünme kapalı gitti, 0 = profilin anahtarı yok (istek
//           değişmedi). Ayar kapalıyken ya da tur basit değilken yazılmaz.
//           Künyenin EN SON anahtarı.
//
// Başarısız tur dedektörü bu sinyalden iki gerekçe okur (failed_turns.go):
// round_cap (tur / çağrı / token tavanı) ve context_overflow. Etiket DEĞİL —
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

// loopCapStops — round_cap gerekçesini doğuran durma nedenleri.
var loopCapStops = map[string]bool{"round_cap": true, "call_cap": true, "token_budget": true}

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
	// v0.10.2494 — C9 gölge skill kaydı (api/chat_skill_shadow.go); Skills
	// boşsa hiçbiri yazılmaz.
	Skills     string
	WouldTools int
	WouldBytes int
	Route      string
	Misses     string
	// v0.10.2495 — model turu sayaçları (araç çağrısı kaynağı + kesilme).
	StructRounds int
	TextRounds   int
	NocallRounds int
	LengthRounds int
	// LoopFirst — v0.10.2497 (loop-first audit dilim 3): tur döngü-önce kipinde
	// koştu. Yalnız doğruyken, künyenin SONUNA `loop_first=1` yazılır.
	LoopFirst bool
	// v0.10.2501 — döngü-önce turun skill kipi (api/chat_skill_mode.go;
	// loop-first-spec 1.6). SkillMode boşsa hiçbiri yazılmaz. Kip etkin turda
	// gölge çalışmaz: Skills (son etkin küme) ve Misses (sunulmadan çağrılan
	// araçlar) alanları bu kaydı taşır, would_* ve route yazılmaz.
	SkillMode  string // server | model
	SkillSel   string // signal+state+offer+default (server kipinin seçim kaynağı)
	Loads      int    // load_skill ile açılan yeni skill
	LoadRounds int    // çağrıları yalnız load_skill olan model turu (ek tur maliyeti)
	LoadErr    int    // hatayla dönen load_skill
	Widen      int    // ıska ile etkin kümeye eklenen skill
	PeakTools  int    // bir turda sunulan en çok araç
	PeakBytes  int    // bir turda sunulan en büyük katalog (bayt)
	DocBytes   int    // isteme eklenen en büyük talimat eki (bayt)
	// FastThinking — v0.10.2499: basit tur kararı (cosre_conversation.
	// fastThinking açık + tur basit sınıflandı). "1" = model turları düşünme
	// kapalı gitti, "0" = profilin düşünme anahtarı yok, istek değişmedi;
	// "" = karar yok (ayar kapalı ya da tur basit değil) → anahtar yazılmaz.
	// Künyenin EN SONUNA `fast_thinking=…`.
	FastThinking string
	// Fills — sunucunun kapsamdan doldurduğu argüman türleri, "+" ile
	// (pod | service | env; api/chat_slots.go, cosre_conversation.argFill).
	// Boşsa yazılmaz; fast_thinking'ten önce `fills=…`.
	Fills string
}

// loopFillsKnown — fills değerlerinin kapalı kümesi (yazım sırası).
var loopFillsKnown = []string{"pod", "service", "env"}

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

// loopSkillsKnown — skills değerlerinin kapalı kümesi (mcptools.Skills aynası; api testi pinler).
var loopSkillsKnown = map[string]bool{"health": true, "traces": true, "logs": true, "metrics": true,
	"changes": true, "topology": true, "problems": true, "knowledge": true}

// loopRoutes — route değerinin kapalı kümesi.
var loopRoutes = map[string]bool{"fast": true, "investigation": true}

// loopMissesMax — misses'e yazılan en çok ad.
const loopMissesMax = 6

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
	var stuck []string
	for _, r := range strings.Split(l.Stuck, "+") {
		if loopStuckKnown[r] {
			stuck = append(stuck, r)
		}
	}
	if len(stuck) > 0 {
		b.WriteString(" stuck=" + strings.Join(stuck, "+"))
	}
	if !loopSkillModes[l.SkillMode] { // kip etkin turda gölge anahtarları yazılmaz
		writeLoopSkillShadow(&b, l)
	}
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
	writeLoopSkillMode(&b, l) // v0.10.2501 — yalnız kip etkin turda
	writeLoopFills(&b, l.Fills)
	if l.FastThinking == "1" || l.FastThinking == "0" { // v0.10.2499 — hep en sonda
		b.WriteString(" fast_thinking=" + l.FastThinking)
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
		case "would_tools":
			l.WouldTools = n
		case "would_bytes":
			l.WouldBytes = n
		case "route":
			l.Route = v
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
		case "peak_tools":
			l.PeakTools = n
		case "peak_bytes":
			l.PeakBytes = n
		case "doc_bytes":
			l.DocBytes = n
		case "fills":
			l.Fills = v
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
	if loopCapStops[l.Stop] {
		out = append(out, FailRoundCap)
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

// writeLoopSkillMode — v0.10.2501: skill kipi alanları, sabit sırayla; kip
// etkin değilse hiçbiri (bayt aynı). Sıfır sayaç yazılmaz.
func writeLoopSkillMode(b *strings.Builder, l LoopShape) {
	if !loopSkillModes[l.SkillMode] {
		return
	}
	b.WriteString(" skill_mode=" + l.SkillMode)
	join := func(key, raw string, ok func(string) bool, limit int) {
		var out []string
		for _, s := range strings.Split(raw, "+") {
			if ok(s) && len(out) < limit {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			b.WriteString(" " + key + "=" + strings.Join(out, "+"))
		}
	}
	join("skills", l.Skills, func(s string) bool { return loopSkillsKnown[s] }, len(loopSkillsKnown))
	join("sel", l.SkillSel, func(s string) bool { return loopSkillSel[s] }, len(loopSkillSel))
	for _, kv := range []struct {
		k string
		v int
	}{{"loads", l.Loads}, {"load_rounds", l.LoadRounds}, {"load_err", l.LoadErr}, {"widen", l.Widen}} {
		if kv.v > 0 {
			b.WriteString(" " + kv.k + "=" + strconv.Itoa(kv.v))
		}
	}
	join("misses", l.Misses, loopToolName, loopMissesMax)
	for _, kv := range []struct {
		k string
		v int
	}{{"peak_tools", l.PeakTools}, {"peak_bytes", l.PeakBytes}, {"doc_bytes", l.DocBytes}} {
		if kv.v > 0 {
			b.WriteString(" " + kv.k + "=" + strconv.Itoa(kv.v))
		}
	}
}

// writeLoopSkillShadow — C9 gölge alanları; seçim yoksa hiçbiri (bayt aynı).
func writeLoopSkillShadow(b *strings.Builder, l LoopShape) {
	var skills []string
	for _, s := range strings.Split(l.Skills, "+") {
		if loopSkillsKnown[s] {
			skills = append(skills, s)
		}
	}
	if len(skills) == 0 {
		return
	}
	b.WriteString(" skills=" + strings.Join(skills, "+"))
	b.WriteString(" would_tools=" + strconv.Itoa(max(l.WouldTools, 0)) + " would_bytes=" + strconv.Itoa(max(l.WouldBytes, 0)))
	if loopRoutes[l.Route] {
		b.WriteString(" route=" + l.Route)
	}
	var misses []string
	for _, m := range strings.Split(l.Misses, "+") {
		if loopToolName(m) && len(misses) < loopMissesMax {
			misses = append(misses, m)
		}
	}
	if len(misses) > 0 {
		b.WriteString(" misses=" + strings.Join(misses, "+"))
	}
}
