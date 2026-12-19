package copilot

// thinking_surface.go — v0.10.2458 (operatör kararı 2026-11-22: "Qwen düşünme
// kipi varsayılan KAPALI"; v0.10.2456 takibi "yüzey başına düşünme").
// v0.10.2471 (operatör 2026-11-26, v0.10.2458 varsayılanı TERSİNE): düşünme
// varsayılanı AÇIK — `intent` hariç her yüzey (defaultThinkMode). Kayıtlı
// admin ayarı (ai_thinking_surfaces) varsayılanı ezer; yalnız kaydı olmayan
// yüzey değişir. Mekanik (bütçe, cevap tavanı, örnekleme, gövde) aynı.
// v0.10.2503 (operatör 2026-11-29: "prodtaki ayarları sen default en iyi
// performans edecek şekilde ayarla"; v0.10.2471 varsayılanını anlatım
// yüzeylerinde TERSİNE çevirir): anlatım / açıklama / özet yüzeyleri KAPALI,
// araştırma ve Derin kip AÇIK (defaultThinkMode). Kayıtlı tablo BİR KEZ
// sıfırlanır (thinkingDefaultsRev); sonraki admin seçimi yine kazanır.
//
// Her LLM çağrısı bir DÜŞÜNME YÜZEYİNE düşer (niyet sınıflayıcı, guided
// anlatım, sağlık raporu, kısa ✨ açıklama, trace açıklaması, CoSRE serbest
// döngü / araştırma, doğrulayıcı yeniden üretimi, diğer). Yüzey başına ayar:
//
//	off      → enable_thinking=false (varsayılan: intent, guided,
//	           health_report, explain, trace, trace_narrative;
//	           Derin kipte kayıtsız trace "on")
//	on       → enable_thinking=true (varsayılan: investigation, verifier, other)
//	inherit  → profilin `Thinking` alanı ("" = modele dokunma — v0.10.534'ün
//	           davranışı bayt bayt)
//
// v0.10.2658 (operatör kararı 2026-12-19): model kartı
// (modelcaps.Caps.LoopThinkingDefault, yalnız Qwen3.8 Flash satırı "off")
// KAYITSIZ investigation yüzeyini kapatır; Derin turu düşünür; kayıtlı kip
// kazanır (unsavedThinkMode). "Kayıtlı mı" ayrımı tablonun kendisidir:
// ai_thinking_surfaces yalnız admin'in açıkça değiştirdiği yüzeyleri taşır
// (v0.10.2471 kısmi yazım, v0.10.2503 kuşak damgası) — kayıtta olmayan yüzey
// varsayılandadır, kayıttaki "on" bir admin seçimidir.
//
// Çözüm sırası: ctx'te AÇIK yüzey (WithThinkingSurface — çağıran yer bilir:
// sağlık raporu anlatımı, doğrulayıcı) > CallMeta.Surface etiketinden SAF
// sınıflama (ClassifyThinkSurface). Ayar tek yerde uygulanır: callSnapshot
// (buffered / akış / araçlı — bütün çağrılar oradan geçer).
//
// Gövdeye ne iner: modelcaps.ExtraBody — yalnız düşünme anahtarı BİLİNEN
// modelde (Qwen3 ailesi, ya da profilde `thinkingSwitch` beyanı: geçit takma
// adı ailesini saklıyorsa). gemma / llama / bilinmeyen modelde gövde
// değişmez; model dalı YOK, istem metinleri aynı.
//
// Neden ayrı system_settings anahtarı (ai_thinking_surfaces), ai_copilot
// blobu değil: o blob her profil yazımında yeniden yazılır ve eski binary
// rolling deploy'da düz alanları okur; bu ayar profillerden bağımsız. Yine de
// LoadPersisted içinde okunur — 30 sn'lik StartConfigRefresh ve
// publishConfigReload("ai") öteki pod'lara aynı yoldan taşır.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/modelcaps"
	"github.com/cilcenk/coremetry/internal/selfobs"
)

// ThinkSurface — düşünme ayarının yüzey sınıfı (sabit küme; metrik etiketi).
type ThinkSurface string

const (
	ThinkIntent       ThinkSurface = "intent"        // niyet / yönlendirici sınıflayıcı
	ThinkGuided       ThinkSurface = "guided"        // guided anlatım (chat-guided / çekmece)
	ThinkHealthReport ThinkSurface = "health_report" // servis sağlığı / servis raporu anlatımı
	ThinkExplain      ThinkSurface = "explain"       // kısa ✨ açıklamalar + arka plan açıklayıcıları
	ThinkTrace        ThinkSurface = "trace"         // trace açıklaması (✨ + sohbet)
	// ThinkTraceNarrative — v0.10.2480: trace açıklamasının anlatım biçimi
	// (api/trace_explain_narrative.go ctx'e açıkça yazar). Varsayılan KAPALI.
	ThinkTraceNarrative ThinkSurface = "trace_narrative"
	ThinkInvestigation  ThinkSurface = "investigation" // CoSRE serbest döngü / araştırma / kök neden
	ThinkVerifier       ThinkSurface = "verifier"      // doğrulayıcı düzeltme notuyla yeniden üretim
	ThinkOther          ThinkSurface = "other"         // geri kalan (genel sohbet, wiki, NL sorgu, yoklama…)
)

// Thinking surface modes.
const (
	ThinkModeOff     = "off"
	ThinkModeOn      = "on"
	ThinkModeInherit = "inherit"
)

// ThinkingSettingsKey — system_settings anahtarı.
const ThinkingSettingsKey = "ai_thinking_surfaces"

// ThinkingRevKey — v0.10.2503: kayıtlı tablonun varsayılan kuşağı, AYRI
// anahtar: `{"rev":1}`. Neden tablonun içinde değil: tablo yüzey → kip
// haritasıdır ve bilinmeyen anahtarlı blobu eski binary (rolling deploy, geri
// dönüş) bütünüyle yok sayar; ayrı anahtarı eski binary hiç okumaz.
const ThinkingRevKey = "ai_thinking_surfaces_rev"

// thinkingDefaultsRev — yüzey varsayılanlarının kuşağı (emsal:
// chstore.cosreDefaultsRev). 0 = v0.10.2500 ve öncesi (kuşak anahtarı yok),
// 1 = v0.10.2503. Kuşağı eski kurulumda kayıtlı tablo OKUNMAZ: her yüzey
// önerilen varsayılanı BİR KEZ alır (o kayıt eski varsayılan döneminde
// yazıldı; v0.10.2471 öncesi her kayıt bütün yüzeyleri yazıyordu, seçim mi
// varsayılan mı ayırt edilemez). İlk admin yazımı kuşağı damgalar; sonraki
// seçimler saklanır ve okunur.
const thinkingDefaultsRev = 1

// ThinkSurfaceInfo — admin görünümü için sabit sıra + açıklama (İngilizce).
type ThinkSurfaceInfo struct {
	ID    ThinkSurface `json:"id"`
	Label string       `json:"label"`
	Hint  string       `json:"hint"`
}

var thinkSurfaceInfos = []ThinkSurfaceInfo{
	{ThinkIntent, "Intent / router classifier", "chat-intent, resource classify, wiki page select"},
	{ThinkGuided, "Guided narration", "chat-guided, drawer and prefetch narration"},
	{ThinkHealthReport, "Health report narration", "guided service health / service report answers"},
	{ThinkExplain, "Short ✨ explains", "explain-* buttons, runbook, insight cards, auto-explain workers"},
	{ThinkTrace, "Trace explain", "explain-trace (button and chat), compare-traces; off by default, Deep mode keeps thinking unless a mode is saved here"},
	{ThinkTraceNarrative, "Trace explain (narrative style)", "explain-trace in the default narrative style: label + 2-3 sentence verdict + next step"},
	{ThinkInvestigation, "CoSRE free loop / investigation", "chat agent loop, research, AI SRE investigation, root-cause verdicts; models whose card says so (Qwen 3.8 Flash) default to off, Deep mode keeps thinking unless a mode is saved here"},
	{ThinkVerifier, "Verifier regeneration", "one buffered re-answer after a verifier mismatch (Deep + enforce)"},
	{ThinkOther, "Other", "general chat, wiki / RAG chat, NL query, settings probe, replay judge"},
}

// ThinkSurfaces — sabit sıralı yüzey listesi.
func ThinkSurfaces() []ThinkSurfaceInfo { return append([]ThinkSurfaceInfo(nil), thinkSurfaceInfos...) }

func knownThinkSurface(s ThinkSurface) bool {
	for _, i := range thinkSurfaceInfos {
		if i.ID == s {
			return true
		}
	}
	return false
}

// ValidThinkMode — off | on | inherit.
func ValidThinkMode(m string) bool {
	return m == ThinkModeOff || m == ThinkModeOn || m == ThinkModeInherit
}

// ValidateThinkingModes — bilinmeyen yüzey ya da kip reddedilir.
func ValidateThinkingModes(m map[string]string) error {
	for k, v := range m {
		if !knownThinkSurface(ThinkSurface(k)) {
			return fmt.Errorf("unknown thinking surface: %s", k)
		}
		if !ValidThinkMode(v) {
			return fmt.Errorf("invalid thinking mode for %s: %q (off | on | inherit)", k, v)
		}
	}
	return nil
}

type thinkSurfaceKey struct{}

// WithThinkingSurface — çağıran yer yüzeyi açıkça bildirir (etiket sınıflaması
// yerine). Boş değer ctx'i aynen döndürür.
func WithThinkingSurface(ctx context.Context, s ThinkSurface) context.Context {
	if s == "" {
		return ctx
	}
	return context.WithValue(ctx, thinkSurfaceKey{}, s)
}

// ThinkSurfaceOf — ctx'teki açık yüzey, yoksa CallMeta.Surface sınıflaması.
func ThinkSurfaceOf(ctx context.Context) ThinkSurface {
	if s, ok := ctx.Value(thinkSurfaceKey{}).(ThinkSurface); ok && s != "" {
		return s
	}
	return ClassifyThinkSurface(MetaFromContext(ctx).Surface)
}

// ClassifyThinkSurface — SAF: ai_calls yüzey etiketi → düşünme yüzeyi.
func ClassifyThinkSurface(label string) ThinkSurface {
	l := strings.TrimSpace(label)
	switch l {
	case "chat-intent", "chat-intent-none", "chat-offtopic", "chat-resource-classify", "wiki-select":
		return ThinkIntent
	case "chat-guided", "chat-drawer", "chat-prefetch":
		return ThinkGuided
	case "chat", SurfaceChatResearch, "rootcause-verdict", "rootcause-auto":
		return ThinkInvestigation
	case "compare-traces":
		return ThinkTrace
	case "runbook", "runbook-update", "analyze-service", "deploy-impact", "draft-postmortem",
		"problem-auto-explain", "exception-auto-explain", "cosre-briefing", "anomaly-detail-log-chart",
		"ch-optimize", "suggest-service-tags":
		return ThinkExplain
	case "sre-replay-judge":
		return ThinkOther
	}
	base, _, _ := strings.Cut(l, ":") // "explain-trace:chat", "runbook:chat"
	switch {
	case base == "explain-trace":
		return ThinkTrace
	case strings.HasPrefix(base, "explain-"), base == "runbook", strings.HasPrefix(base, "insight-"):
		return ThinkExplain
	case strings.HasPrefix(base, "sre-"):
		return ThinkInvestigation
	}
	return ThinkOther
}

// defaultThinkMode — SAF: kaydı olmayan yüzeyin kipi. v0.10.2503 (operatör
// 2026-11-29; hedef: kalite kaybı olmadan en hızlı cevap, model adı / aile
// dalı yok — anahtarı olmayan modelde gövde zaten değişmez):
//
//   - AÇIK: investigation (sohbet döngüsü, araştırma, AI SRE, kök neden —
//     kanıtı model toplar ve tartar), verifier (Derin + zorla kipindeki
//     yeniden üretim), other (karışık yüzey: genel / wiki sohbeti, NL sorgu,
//     replay hakemi — hakem notu hız için bozulmasın; v0.10.2471'deki gibi).
//   - KAPALI: intent (tek satır katı JSON), guided ve health_report (kanıt
//     sunucuda hazır, model yalnız anlatır), explain (kısa ✨ açıklamalar ve
//     arka plan açıklayıcıları), trace ve trace_narrative (trace açıklaması;
//     kanıt bloğu sunucuda hazır). v0.10.2471'in "her yüzey açık"
//     varsayılanını bu yüzeylerde tersine çevirir.
//
// Sohbet döngüsünde basit tur ayrıca cosre_conversation.fastThinking ile
// kısalır (fast_thinking.go); operatör her yüzeyi "Thinking mode per surface"
// kartından değiştirebilir.
//
// v0.10.2505 (operatör-bildirimli, prod ölçümü: bir "Bu trace'i açıkla" turu
// explain-trace:chat yüzeyinde 64,6 sn, 5.927 girdi / 17.302 çıktı tokenı;
// görünen cevap ~2.000 karakter — çıktının ~%96'sı düşünme; "70 saniye çok
// uzun") — bölümlü biçim (ThinkTrace: explain-trace, explain-trace:*,
// compare-traces) de varsayılan KAPALI: açıklama kodun topladığı kanıtı
// anlatır. Derin kip düşünmeyi korur (deepKeepsThinking); kayıtlı admin
// ayarı her iki durumda da kazanır.
func defaultThinkMode(surface ThinkSurface) string {
	switch surface {
	case ThinkInvestigation, ThinkVerifier, ThinkOther:
		return ThinkModeOn
	}
	return ThinkModeOff
}

// deepKeepsThinking — SAF (v0.10.2505): Derin kipte KAYITSIZ varsayılanı
// "on"a çeviren yüzeyler. ThinkTrace: Derin'i açan operatör uzun düşünmeyi
// bilerek ister; v0.10.2505 öncesi istek gövdesi aynen korunur.
// v0.10.2658 — ThinkInvestigation da: model kartı döngü düşünmesini kapatsa
// (LoopThinkingDefault "off") Derin turu düşünür (operatör: "düşünme yalnız
// kullanıcı derinlik istediğinde"). Kartı boş modelde yüzeyin varsayılanı
// zaten "on" — gövde bayt bayt aynı. ThinkTraceNarrative ve intent Derin'de
// de eskisi gibi kapalı.
func deepKeepsThinking(surface ThinkSurface) bool {
	return surface == ThinkTrace || surface == ThinkInvestigation
}

// Kayıtsız varsayılanın kaynağı (admin görünümü).
const (
	ThinkDefaultSurface = "surface" // defaultThinkMode
	ThinkDefaultModel   = "model"   // modelcaps.Caps.LoopThinkingDefault
)

// unsavedThinkMode — SAF (v0.10.2658): admin KAYDETMEDİĞİ yüzeyin kipi ve
// kaynağı. Sıra: Derin turu (deepKeepsThinking) > model kartının döngü
// varsayılanı (yalnız ThinkInvestigation — serbest araç döngüsü; ölçüm o
// yüzeyde yapıldı) > yüzeyin genel varsayılanı.
//
// Neden yalnız investigation: verifier yalnız Derin + zorla kipinde koşar
// (answer_seam.go) — kullanıcı derinlik istemiştir, "on" kalır; other (genel /
// wiki sohbeti, NL sorgu, replay hakemi) deneyde ölçülmedi, "on" kalır.
func unsavedThinkMode(surface ThinkSurface, c modelcaps.Caps, deep bool) (mode, source string) {
	if deep && deepKeepsThinking(surface) {
		return ThinkModeOn, ThinkDefaultSurface
	}
	if surface == ThinkInvestigation && c.LoopThinkingDefault == modelcaps.ThinkingOff {
		return ThinkModeOff, ThinkDefaultModel
	}
	return defaultThinkMode(surface), ThinkDefaultSurface
}

// DefaultThinkingModes — her yüzeyin varsayılan kipi (admin kartı ve testler).
func DefaultThinkingModes() map[string]string {
	out := make(map[string]string, len(thinkSurfaceInfos))
	for _, i := range thinkSurfaceInfos {
		out[string(i.ID)] = defaultThinkMode(i.ID)
	}
	return out
}

// ResolveSurfaceThinking — SAF: yüzey kipi + profil ayarı → gövdeye giden
// modelcaps değeri. Boş / bilinmeyen KİP dizgisi = off (savunma; yüzeyin
// varsayılanı thinkingModeFor'da çözülür, buraya hep geçerli kip gelir).
func ResolveSurfaceThinking(mode, profileThinking string) string {
	switch mode {
	case ThinkModeOn:
		return string(modelcaps.ThinkingOn)
	case ThinkModeInherit:
		return profileThinking
	}
	return string(modelcaps.ThinkingOff)
}

// thinkingModeFor — ayar tablosundan; kaydı yoksa yüzeyin varsayılanı
// (defaultThinkMode). Kayıtlı değer hep kazanır.
func (s *Service) thinkingModeFor(surface ThinkSurface) string {
	m, _ := s.thinkingModeStored(surface)
	return m
}

// thinkingModeStored — yürürlükteki kip + kayıtlı mı (false = yüzey varsayılanı).
func (s *Service) thinkingModeStored(surface ThinkSurface) (mode string, stored bool) {
	s.thinkMu.RLock()
	defer s.thinkMu.RUnlock()
	if m, ok := s.thinkModes[surface]; ok && ValidThinkMode(m) {
		return m, true
	}
	return defaultThinkMode(surface), false
}

// ThinkingModes — her yüzeyin yürürlükteki kipi (kayıtsız = yüzey varsayılanı).
func (s *Service) ThinkingModes() map[string]string {
	out := make(map[string]string, len(thinkSurfaceInfos))
	for _, i := range thinkSurfaceInfos {
		out[string(i.ID)] = s.thinkingModeFor(i.ID)
	}
	return out
}

// ThinkSurfaceState — v0.10.2658 admin görünümü: yüzeyi karşılayan profile
// göre yürürlükteki kip (Derin olmayan tur), kayıtlı mı, kayıtsız varsayılan
// ve kaynağı ("surface" | "model").
type ThinkSurfaceState struct {
	Mode          string
	Stored        bool
	Default       string
	DefaultSource string
	Profile       string // yüzeyi karşılayan profil kimliği
	Model         string
}

// thinkSurfaceProbeLabel — yüzeyin profilini çözmek için temsilî ai_calls
// etiketi (investigation → "chat": serbest döngü). "" = varsayılan profil.
func thinkSurfaceProbeLabel(surface ThinkSurface) string {
	if surface == ThinkInvestigation {
		return "chat"
	}
	return ""
}

// ThinkingSurfaceStates — her yüzeyin admin görünümü (tek çözücü:
// resolveProfileLocked + unsavedThinkMode; Derin olmayan tur).
func (s *Service) ThinkingSurfaceStates() map[string]ThinkSurfaceState {
	out := make(map[string]ThinkSurfaceState, len(thinkSurfaceInfos))
	for _, i := range thinkSurfaceInfos {
		s.mu.RLock()
		p := s.resolveProfileLocked(WithMeta(context.Background(), CallMeta{Surface: thinkSurfaceProbeLabel(i.ID)})).cfg
		s.mu.RUnlock()
		def, src := unsavedThinkMode(i.ID, capsForProfile(p), false)
		st := ThinkSurfaceState{Default: def, DefaultSource: src, Profile: p.ID, Model: p.Model}
		st.Mode, st.Stored = s.thinkingModeStored(i.ID)
		if !st.Stored {
			st.Mode = def
		}
		out[string(i.ID)] = st
	}
	return out
}

// SetThinkingModes — canlı tabloyu değiştirir (doğrulama çağıranda).
func (s *Service) SetThinkingModes(m map[string]string) {
	next := make(map[ThinkSurface]string, len(m))
	for k, v := range m {
		next[ThinkSurface(k)] = v
	}
	s.thinkMu.Lock()
	s.thinkModes = next
	s.thinkMu.Unlock()
}

// storedThinkingRev — kayıtlı kuşak; anahtar yok / bozuk = 0 (eski kuşak).
// Okuma hatası ok=false: çağıran son değeri korur.
func storedThinkingRev(ctx context.Context, store SettingsStore) (rev int, ok bool) {
	raw, err := store.GetSetting(ctx, ThinkingRevKey)
	if err != nil {
		return 0, false
	}
	var in struct {
		Rev int `json:"rev"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &in) != nil {
		return 0, true
	}
	return in.Rev, true
}

// loadThinkingPersisted — LoadPersisted'ın parçası (açılış + 30 sn yenileme).
// v0.10.2503 — kuşağı eski kurulumda kayıtlı tablo okunmaz: canlı tablo boş,
// her yüzey önerilen varsayılanda (tek seferlik; SaveThinkingModes damgalar).
func (s *Service) loadThinkingPersisted(ctx context.Context, store SettingsStore) {
	rev, ok := storedThinkingRev(ctx, store)
	if !ok {
		return
	}
	if rev < thinkingDefaultsRev {
		s.SetThinkingModes(nil)
		return
	}
	raw, err := store.GetSetting(ctx, ThinkingSettingsKey)
	if err != nil || len(raw) == 0 {
		return
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		log.Printf("[copilot] %s: %v", ThinkingSettingsKey, err)
		return
	}
	if err := ValidateThinkingModes(m); err != nil {
		log.Printf("[copilot] %s: %v — ignored", ThinkingSettingsKey, err)
		return
	}
	s.SetThinkingModes(m)
}

// storedThinkingModes — yalnız KAYITLI (açıkça ayarlanmış) yüzeyler; varsayılanlar yok.
func (s *Service) storedThinkingModes() map[string]string {
	s.thinkMu.RLock()
	defer s.thinkMu.RUnlock()
	out := make(map[string]string, len(s.thinkModes))
	for k, v := range s.thinkModes {
		if ValidThinkMode(v) {
			out[string(k)] = v
		}
	}
	return out
}

// SaveThinkingModes — kısmi gövde KAYITLI tabloya birleşir, doğrulanır,
// system_settings'e yazılır, canlı tablo güncellenir. Dönen = tam (yürürlükteki)
// tablo. v0.10.2471 — yalnız açıkça ayarlanan yüzeyler yazılır: dokunulmayan
// yüzey kayda varsayılanıyla GİRMEZ, böylece varsayılan değişikliği onu izler
// (eskiden her kayıt 8 yüzeyi de yazıyor, sonraki varsayılanı donduruyordu).
// v0.10.2503 — yazım kuşağı damgalar (ThinkingRevKey): bundan sonra kayıtlı
// yüzeyler operatörün seçimidir. Kuşağı eski kurulumda canlı tablo boştur
// (loadThinkingPersisted), yani ilk yazım yalnız bu gövdedeki yüzeyleri saklar.
// Sıra: önce tablo, sonra kuşak — kuşak yazılamazsa hata döner ve bir sonraki
// yükleme tabloyu yine okumaz (yarım yazım eski kaydı diriltmez).
func (s *Service) SaveThinkingModes(ctx context.Context, store SettingsStore, patch map[string]string) (map[string]string, error) {
	if err := ValidateThinkingModes(patch); err != nil {
		return nil, err
	}
	merged := s.storedThinkingModes()
	for k, v := range patch {
		merged[k] = v
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	if err := store.PutSetting(ctx, ThinkingSettingsKey, b); err != nil {
		return nil, err
	}
	if err := store.PutSetting(ctx, ThinkingRevKey, fmt.Appendf(nil, `{"rev":%d}`, thinkingDefaultsRev)); err != nil {
		return nil, err
	}
	s.SetThinkingModes(merged)
	return s.ThinkingModes(), nil
}

// effectiveThinking — callSnapshot'ın tek kararı: profil + yüzey → thinking
// değeri; fromProfile = kip inherit (bilinmeyen aile uyarısı yalnız onda —
// varsayılan kip gemma'da her çağrıda uyarı basmasın).
//
// v0.10.2505 — Derin kip (DeepAnswerFrom) KAYITSIZ ThinkTrace varsayılanını
// "on"a çevirir; kayıtlı kip (off dahil) Derin'de de aynen uygulanır.
// v0.10.2658 — kayıtsız yüzey unsavedThinkMode'dan: model kartının döngü
// varsayılanı + Derin turu (investigation da). Kayıtlı kip yine kazanır.
func (s *Service) effectiveThinking(ctx context.Context, p ModelProfile) (thinking string, fromProfile bool) {
	// v0.10.2513 — değerlendirme koşusunun açık seçimi (eval_thinking.go) basit
	// tur kısaltmasından önce; üretim ctx'inde anahtar yok → aşağıdaki yol aynen.
	if m, ok := evalThinkingFor(ctx, p); ok {
		return ResolveSurfaceThinking(m, p.Thinking), false
	}
	// v0.10.2499 — basit tur (fast_thinking.go): anahtarı olan profilde düşünme
	// kapalı; anahtarsız profil ve işaretsiz ctx aynen aşağıdaki yoldan geçer.
	if fastThinkingFrom(ctx) && capsForProfile(p).ThinkingSwitch != "" {
		return string(modelcaps.ThinkingOff), false
	}
	surface := ThinkSurfaceOf(ctx)
	mode, stored := s.thinkingModeStored(surface)
	if !stored {
		mode, _ = unsavedThinkMode(surface, capsForProfile(p), DeepAnswerFrom(ctx) || (surface == ThinkInvestigation && healthThinkingFrom(ctx)))
	}
	return ResolveSurfaceThinking(mode, p.Thinking), mode == ThinkModeInherit
}

// capsForProfile — modelcaps + profil beyanı: `thinkingSwitch` işaretli
// profilde ad tanınmasa da Qwen3 şablon anahtarı gönderilir.
//
// v0.10.2656 — `thinkingSwitchKind` doluysa ucun anahtarı odur (aile ve
// thinkingSwitch ezilir); boşsa yol bugünküyle aynı. Gövdeyi kuran her
// çağrı (tek atış, akış, araçlı döngü, düşünmeyi kapatan alt görevler)
// callSnapshot → thinkingBody üzerinden buradan geçer.
func capsForProfile(p ModelProfile) modelcaps.Caps {
	c := modelcaps.For(p.Model)
	if p.ThinkingSwitchKind != "" {
		c.ThinkingSwitch = p.ThinkingSwitchKind
		return c
	}
	if p.ThinkingSwitch && c.ThinkingSwitch == "" {
		c.ThinkingSwitch = modelcaps.SwitchChatTemplate
	}
	return c
}

// ProfileHasThinkingSwitch — v0.10.2656: gövdeye düşünme anahtarı iner mi
// (aile, thinkingSwitch ya da thinkingSwitchKind beyanı). Ayar ekranı okur.
func ProfileHasThinkingSwitch(p ModelProfile) bool {
	return capsForProfile(p).ThinkingSwitch != ""
}

// thinkingLabel — SAF: metrik etiketi. on | off | model_default (gövde
// değişmedi, profil boş) | unsupported (modelin anahtarı yok, gövde değişmedi).
func thinkingLabel(c modelcaps.Caps, thinking string) string {
	if thinking == "" {
		return "model_default"
	}
	if c.ThinkingSwitch == "" {
		return "unsupported"
	}
	return thinking
}

// ── öz-gözlem ───────────────────────────────────────────────────────

type thinkStatKey struct {
	Surface  ThinkSurface
	Thinking string
}

type thinkStatVal struct {
	Calls, Errors int64
	TotalMs       int64
}

// ThinkingStat — admin kartının kıyas satırı (bu pod, açılıştan beri).
type ThinkingStat struct {
	Surface  string  `json:"surface"`
	Thinking string  `json:"thinking"`
	Calls    int64   `json:"calls"`
	Errors   int64   `json:"errors"`
	AvgMs    float64 `json:"avgMs"`
}

// thinkingObserve — dağıtıcılar (Explain / StreamText / ChatWithTools /
// ChatWithToolsStream) çağrıdan önce alır, bitince hatayla çağırır.
// Kardinalite: 8 yüzey × 4 düşünme etiketi × 2 durum.
func (s *Service) thinkingObserve(ctx context.Context) func(error) {
	surface := ThinkSurfaceOf(ctx)
	s.mu.RLock()
	p := s.resolveProfileLocked(ctx).cfg
	s.mu.RUnlock()
	th, _ := s.effectiveThinking(ctx, p)
	label := thinkingLabel(capsForProfile(p), th)
	started := time.Now()
	return func(err error) {
		d := time.Since(started)
		selfobs.RecordAIThinkingCall(string(surface), label, err != nil, d)
		k := thinkStatKey{surface, label}
		s.thinkStatsMu.Lock()
		if s.thinkStats == nil {
			s.thinkStats = map[thinkStatKey]*thinkStatVal{}
		}
		v := s.thinkStats[k]
		if v == nil {
			v = &thinkStatVal{}
			s.thinkStats[k] = v
		}
		v.Calls++
		if err != nil {
			v.Errors++
		}
		v.TotalMs += d.Milliseconds()
		s.thinkStatsMu.Unlock()
	}
}

// ThinkingStats — yüzey sırası, sonra düşünme etiketi.
func (s *Service) ThinkingStats() []ThinkingStat {
	s.thinkStatsMu.Lock()
	out := make([]ThinkingStat, 0, len(s.thinkStats))
	for k, v := range s.thinkStats {
		st := ThinkingStat{Surface: string(k.Surface), Thinking: k.Thinking, Calls: v.Calls, Errors: v.Errors}
		if v.Calls > 0 {
			st.AvgMs = float64(v.TotalMs) / float64(v.Calls)
		}
		out = append(out, st)
	}
	s.thinkStatsMu.Unlock()
	order := map[string]int{}
	for i, inf := range thinkSurfaceInfos {
		order[string(inf.ID)] = i
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Surface != out[j].Surface {
			return order[out[i].Surface] < order[out[j].Surface]
		}
		return out[i].Thinking < out[j].Thinking
	})
	return out
}

// thinkState — Service'e gömülü alanlar (kendi kilitleri: callSnapshot s.mu
// RLock'u altında okunur, kilit sırası thinkMu her zaman içte).
type thinkState struct {
	thinkMu      sync.RWMutex
	thinkModes   map[ThinkSurface]string
	thinkStatsMu sync.Mutex
	thinkStats   map[thinkStatKey]*thinkStatVal
}
