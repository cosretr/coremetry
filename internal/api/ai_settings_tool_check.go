package api

// ai_settings_tool_check.go — v0.10.2504 (operatör: Ayarlar › CoSRE, profil
// başına "Araç çağrısını sına").
//
//	POST /api/settings/ai/profiles/{id}/tool-check     (yalnız admin)
//	200 {"profile","probes":[3 satır],"verdict","instruction"}   404 profil yok
//
// Ne yapar: profilin model ucuna ürünün KENDİ sağlayıcı istemcisiyle
// (copilot.ProbeToolCall → ChatWithTools: kayıtlı anahtar, başlıklar, taban
// adres, düşünme ve bütçe kararları) sahte bir araçla üç tur yollar:
//
//	single      tek araç çağrısı gerektiren soru
//	parallel    aynı turda iki bağımsız çağrı gerektiren soru
//	low_budget  ilk soru, düşük max_tokens tavanıyla (kesilmeyi görmek için)
//
// Satır başına: HTTP durumu, gecikme, finish_reason, çağrının kaynağı
// (struct | text | none), argümanlar eksiksiz geçerli JSON mu, düşünme boyu,
// kullanım. Profil başına TEK sınıflı karar + tek satır Türkçe talimat.
//
// Sır kuralı: yanıt anahtarı da uç adresini de taşımaz (copilot/tool_probe.go
// taşıma hatasını sınıfa, sunucu hata gövdesini temizlenmiş özete indirir).
// Audit satırı yalnız profil kimliği. Cache-Control: no-store; serveCached yok.
// Sahte araç yürütülmez: çağrı yalnız sayılır.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	aiprov "github.com/cilcenk/coremetry/internal/ai/provider"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

func init() {
	registerRoutesExtra("ai-settings-tool-check", (*Server).registerAISettingsToolCheckRoutes)
}

func (s *Server) registerAISettingsToolCheckRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/settings/ai/profiles/{id}/tool-check", auth.RequireRole(auth.RoleAdmin, s.toolCheckAIProfile))
}

// Sınamanın sabit girdileri. Servis adları genel örnek adlardır.
const (
	toolCheckToolName   = "servis_durumu"
	toolCheckSystem     = "Sen bir izlenebilirlik asistanısın. Servis verisi gerektiren soruda önce servis_durumu aracını çağır; sayı uydurma."
	toolCheckQuestion   = "checkout servisinin son 30 dakikadaki hata oranı kaç?"
	toolCheckQuestion2  = "checkout ve payments servislerinin son 30 dakikadaki hata oranlarını ayrı ayrı getir."
	toolCheckLowBudget  = 24
	toolCheckMaxTimeout = 45 * time.Second
)

// toolCheckTool — sahte araç: servis_durumu(service, range_s).
func toolCheckTool() copilot.ToolSpec {
	return copilot.ToolSpec{
		Name: toolCheckToolName,
		Description: "Bir servisin verilen zaman penceresindeki durumunu döndürür: istek sayısı, hata oranı (yüzde) ve p95 gecikmesi. " +
			"Servis hakkında sayısal bir soru sorulduğunda cevap vermeden önce bu aracı çağır; her servis için ayrı çağrı yap. " +
			"Sonuç JSON nesnesidir: requests (istek sayısı), error_rate (0 ile 100 arası yüzde), p95_ms (milisaniye). " +
			"Pencereyi sorudaki süreden saniyeye çevir; süre belirtilmemişse son bir saati (3600) kullan.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{"type": "string", "description": "Servis adı, sorudaki yazımıyla (örnek: checkout)."},
				"range_s": map[string]any{"type": "integer", "description": "Geriye dönük pencere, saniye cinsinden (30 dakika = 1800)."},
			},
			"required": []string{"service", "range_s"},
		},
	}
}

// toolCheckPromptFloor — SAF: araç tanımı modele ULAŞMADIYSA prompt_tokens'ın
// aşamayacağı üst sınır (sezgisel). Araçsız istem = sistem + soru: en kötü
// tokenizer'da ~2 bayt/token + şablon payı. Araç tanımı ulaştıysa istem bunun
// belirgin üstündedir (tanım ≥ 600 bayt; TestToolCheckPromptFloorSeparates).
func toolCheckPromptFloor(system, question string) int {
	return (len(system)+len(question))/2 + 40
}

// Karar sınıfları (kapalı küme; önyüz aynı anahtarları okur).
const (
	toolVerdictWorks    = "works"           // yapılandırılmış çağrı, argümanlar geçerli
	toolVerdictRejected = "tools_rejected"  // sunucu araçlı isteği reddetti (4xx)
	toolVerdictDropped  = "tools_dropped"   // araç tanımı modele ulaşmıyor
	toolVerdictText     = "text_embedded"   // çağrı metne gömülü (sunucu ayrıştırıcısı kapalı)
	toolVerdictThinking = "thinking_budget" // çıktı bütçesi çağrı tamamlanmadan bitti
	toolVerdictPlain    = "plain_text"      // model aracı çağırmadan düz metinle cevapladı
	toolVerdictBadArgs  = "bad_args"        // çağrı var, argümanlar geçerli JSON değil
	toolVerdictError    = "error"           // uç cevap vermedi / kimlik / sunucu hatası
)

// toolVerdictInstructions — sınıf başına tek satır talimat.
var toolVerdictInstructions = map[string]string{
	toolVerdictWorks:    "Araç çağrısı çalışıyor: sunucu yapılandırılmış tool_calls döndürüyor; profilde değişiklik gerekmez.",
	toolVerdictRejected: "Sunucu araçlı isteği reddediyor: model sunucusunda araç çağrısını (otomatik araç seçimi + araç ayrıştırıcısı) etkinleştirin.",
	toolVerdictDropped:  "Araç tanımı modele ulaşmıyor: ağ geçidinin istekteki tools alanını model sunucusuna aynen geçirmesini sağlayın.",
	toolVerdictText:     "Model çağrıyı metne gömüyor, sunucu ayrıştırmıyor: model sunucusunda araç ayrıştırıcısını açın; açılana dek profilde \"Metinden araç çağrısı\" = açık seçin.",
	toolVerdictThinking: "Çıktı bütçesi çağrı tamamlanmadan bitti (düşünme bütçeyi yiyor): profilde maxTokens değerini yükseltin ya da düşünmeyi kapatın.",
	toolVerdictPlain:    "Model aracı çağırmadan düz metinle cevaplıyor: model sunucusunda otomatik araç seçimini ve modele uygun sohbet şablonunu etkinleştirin.",
	toolVerdictBadArgs:  "Model araç çağırıyor ama argümanlar geçerli JSON değil: model sunucusunda bu modele uygun araç ayrıştırıcısını seçin.",
	toolVerdictError:    "Uç cevap vermedi ya da isteği yetkilendirmedi: önce \"Bağlantıyı dene\" ile adresi, anahtarı ve başlıkları doğrulayın.",
}

// toolVerdictWorksSingle — works + tek turda tek çağrı (paralel yok): bilgi eki.
const toolVerdictWorksSingle = "Araç çağrısı çalışıyor: sunucu yapılandırılmış tool_calls döndürüyor; model aynı turda tek çağrı yapıyor (paralel çağrı yok)."

// classifyToolCheck — SAF karar tablosu. a = tek çağrı turu, b = iki çağrı
// turu (koşmadıysa sıfır değer), floor = toolCheckPromptFloor.
func classifyToolCheck(a, b copilot.ToolProbeResult, floor int) string {
	valid := func(p copilot.ToolProbeResult) bool {
		return p.Status == http.StatusOK && p.Source == aiprov.ToolSourceStructured && p.ArgsValid
	}
	switch {
	case a.Status == 0 || a.Status == http.StatusUnauthorized || a.Status == http.StatusForbidden || a.Status == http.StatusNotFound ||
		a.Status == http.StatusRequestTimeout || a.Status == http.StatusTooManyRequests || a.Status >= 500:
		return toolVerdictError
	case a.Status != http.StatusOK:
		return toolVerdictRejected
	case valid(a) || valid(b):
		return toolVerdictWorks
	case a.Source == aiprov.ToolSourceText:
		return toolVerdictText
	case a.FinishReason == aiprov.FinishLength:
		return toolVerdictThinking
	case a.Source == aiprov.ToolSourceStructured:
		return toolVerdictBadArgs
	case a.PromptTokens > 0 && a.PromptTokens <= floor:
		return toolVerdictDropped
	}
	return toolVerdictPlain
}

// toolCheckInstruction — SAF: sınıf + (works'te) paralel bilgisi → talimat.
func toolCheckInstruction(verdict string, b copilot.ToolProbeResult) string {
	if verdict == toolVerdictWorks && b.Status == http.StatusOK && b.Calls < 2 {
		return toolVerdictWorksSingle
	}
	return toolVerdictInstructions[verdict]
}

// toolCheckRow — yanıt satırı: ölçüm + satır kimliği; skipped = ilk tur cevap
// alamadığı için koşmadı.
type toolCheckRow struct {
	ID string `json:"id"`
	copilot.ToolProbeResult
	Skipped bool `json:"skipped,omitempty"`
}

func (s *Server) toolCheckAIProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := strings.TrimSpace(r.PathValue("id"))
	if s.copilot == nil {
		profileErr(w, copilot.ErrProfileNotFound)
		return
	}
	meta := copilot.CallMeta{Surface: "settings-probe"}
	if c := auth.FromContext(r.Context()); c != nil {
		meta.UserID, meta.UserEmail = c.UserID, c.Email
	}
	base := copilot.WithMeta(r.Context(), meta)
	if chstore.CurrentCosreConversation().ToolTransport == chstore.CosreToolTransportV2 {
		base = copilot.WithLenientToolArgs(base) // sohbet döngüsünün taşıma kipiyle aynı çözümleme
	}
	timeout := min(s.copilot.ProfileTimeout(id), toolCheckMaxTimeout)
	tool := toolCheckTool()
	probe := func(question string, budget int) (copilot.ToolProbeResult, error) {
		ctx, cancel := context.WithTimeout(base, timeout)
		defer cancel()
		return s.copilot.ProbeToolCall(ctx, id, toolCheckSystem, question, tool, budget)
	}
	a, err := probe(toolCheckQuestion, 0)
	if errors.Is(err, copilot.ErrProfileNotFound) {
		profileErr(w, err)
		return
	}
	rows := []toolCheckRow{{ID: "single", ToolProbeResult: a}, {ID: "parallel", Skipped: true}, {ID: "low_budget", Skipped: true}}
	var b copilot.ToolProbeResult
	if a.Status == http.StatusOK { // cevap alınamadıysa diğer iki tur aynı duvara çarpar
		b, _ = probe(toolCheckQuestion2, 0)
		c, _ := probe(toolCheckQuestion, toolCheckLowBudget)
		rows[1], rows[2] = toolCheckRow{ID: "parallel", ToolProbeResult: b}, toolCheckRow{ID: "low_budget", ToolProbeResult: c}
	}
	verdict := classifyToolCheck(a, b, toolCheckPromptFloor(toolCheckSystem, toolCheckQuestion))
	s.audit(r, "settings.ai.profile.tool_check", "settings", id, "")
	writeJSON(w, map[string]any{"profile": id, "probes": rows, "verdict": verdict, "instruction": toolCheckInstruction(verdict, b)})
}
