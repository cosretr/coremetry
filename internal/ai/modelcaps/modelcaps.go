// Package modelcaps — v0.10.534 (CoSRE v2 Faz 2.1b): MODEL-FARKINDA yetenek
// tablosu. Yaprak paket (bağımlılık yok); copilot ve provider buradan okur.
//
// Neden var: Qwen3 olayı — düşünme fazı sabit max_tokens'ı yiyip boş içerik
// döndürdü; yama 4096 completion tavanı + salvage zinciriydi (semptom), ama
// "bu model düşünür, düşünmesi nasıl kapatılır, temperature kabul eder mi"
// bilgisi hiçbir yerde yoktu. Burada tek tabloda: model adı desenine göre
// aile + düşünme anahtarı. Varsayılanlar BUGÜNKÜ davranışı korur (bütçe ve
// temperature değişmez); yalnız operatör profilde `thinking: off|on` derse
// gövdeye ailenin anahtarı iner.
//
// v0.10.2375 — tek istisna kayıtlı model satırıdır (tuning.go, Qwen3.8 Flash
// Next): model kartının sınırları ve önerilen örneklemesi varsayılan olur.
// Kaydı olmayan her model için yukarıdaki söz aynen geçerli.
package modelcaps

import "strings"

// Family — model ailesi (ad desenine göre, küçük harf `contains`).
type Family string

const (
	FamilyQwen3      Family = "qwen3"
	FamilyQwQ        Family = "qwq"
	FamilyDeepSeekR1 Family = "deepseek-r1"
	FamilyGemma      Family = "gemma"
	FamilyLlama      Family = "llama"
	FamilyMistral    Family = "mistral"
	FamilyGPT        Family = "gpt"
	FamilyOSeries    Family = "o-series"
	FamilyClaude     Family = "claude"
	FamilyUnknown    Family = "unknown"
)

// Thinking — profil ayarı: "" (dokunma) | "off" | "on".
type Thinking string

const (
	ThinkingDefault Thinking = ""
	ThinkingOff     Thinking = "off"
	ThinkingOn      Thinking = "on"
)

func ValidThinking(s string) bool {
	switch Thinking(s) {
	case ThinkingDefault, ThinkingOff, ThinkingOn:
		return true
	}
	return false
}

// SwitchChatTemplate — vLLM / SGLang / Ollama'nın Qwen3 şablon anahtarı:
// {"chat_template_kwargs": {"enable_thinking": bool}} (openai-uyumlu gövde).
const SwitchChatTemplate = "chat_template_kwargs"

// SwitchReasoning — v0.10.2656: gövdenin üst düzey "reasoning" nesnesi
// (barındırılan openai-uyumlu yönlendiricilerin belgelenmiş denetimi):
// kapalı {"reasoning": {"effort": "none"}}, açık {"reasoning": {"enabled": true}}.
// Model adından çıkarılmaz; yalnız profil beyanıyla seçilir.
const SwitchReasoning = "reasoning"

// SwitchEnableThinking — gövdenin üst düzey "enable_thinking" boolean alanı
// (bazı openai-uyumlu uçların denetimi): kapalı {"enable_thinking": false},
// açık {"enable_thinking": true}. Başka alan eklenmez. Model adından
// çıkarılmaz; yalnız profil beyanıyla seçilir.
const SwitchEnableThinking = "enable_thinking"

// ValidSwitch — SAF: profilde beyan edilebilen anahtar türleri ("" = otomatik).
func ValidSwitch(s string) bool {
	return s == "" || s == SwitchChatTemplate || s == SwitchReasoning || s == SwitchEnableThinking
}

// Caps — bir modelin bilinen yetenekleri.
type Caps struct {
	Family Family
	// Reasoning — cevaptan önce düşünme fazı üretir (salvage zinciri ilgili;
	// küçük completion bütçesinde boş cevap riski).
	Reasoning bool
	// ThinkingSwitch — düşünmeyi açıp kapatan gövde anahtarı; "" = bilinmiyor
	// (operatör "off" dese de gövdeye bir şey inmez, çağıran loglar).
	ThinkingSwitch string
	// v0.10.2375 — model kartından gelen sınırlar ve öneriler (tuning.go).
	// Sıfır değer = bilinmiyor: çağıranın bugünkü varsayılanı aynen geçerli.
	//
	// ContextWindow — modelin YEREL bağlam penceresi (jeton). Sunucunun
	// bildirdiği pencere (copilot/context_probe.go) varsa o kazanır.
	ContextWindow int
	// MaxOutputTokens — nihai cevap için belgelenmiş çıktı tavanı (jeton).
	MaxOutputTokens int
	// DefaultMaxTokens — operatör bütçe vermediyse ve düşünme kapalı değilse
	// completion bütçesi (düşünme + cevap aynı bütçeden yer).
	DefaultMaxTokens int
	// RecommendedSampling — true ise aşağıdaki iki kip değeri dolu.
	RecommendedSampling bool
	SamplingThinking    Sampling // düşünme açık (varsayılan-açık dâhil)
	SamplingDirect      Sampling // düşünme kapalı
	// EvidenceScaling — v0.10.2378: KANIT bütçeleri (trace span'leri, stack,
	// log, araç sonucu, geçmiş) yürürlükteki pencereyle ölçeklenir
	// (EvidenceScale, tuning.go). false = bütçeler bugünkü sabitler.
	EvidenceScaling bool
	// LoopThinkingDefault — v0.10.2658 (operatör kararı 2026-12-19, 8 kollu
	// yerel deney, 26 cevap/kol): serbest araç döngüsü (copilot
	// ThinkInvestigation) yüzeyinin KAYITSIZ varsayılanı. "off" = admin o
	// yüzeyi kaydetmediyse ve tur Derin değilse düşünme kapalı; "" = yüzeyin
	// genel varsayılanı (bugünkü davranış, gövde bayt bayt aynı). Kayıtlı
	// admin kipi her zaman kazanır (copilot/thinking_surface.go).
	LoopThinkingDefault Thinking
}

// For — model adından yetenek. Bilinmeyen ad: Unknown, Reasoning=false.
func For(model string) Caps {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case m == "":
		return Caps{Family: FamilyUnknown}
	case isQwen38FlashNext(m):
		return qwen38FlashNext
	case strings.Contains(m, "qwen3"):
		return Caps{Family: FamilyQwen3, Reasoning: true, ThinkingSwitch: SwitchChatTemplate}
	case strings.Contains(m, "qwq"):
		return Caps{Family: FamilyQwQ, Reasoning: true}
	case strings.Contains(m, "deepseek-r1") || strings.Contains(m, "deepseek_r1") || strings.Contains(m, "deepseek-reasoner"):
		return Caps{Family: FamilyDeepSeekR1, Reasoning: true}
	case strings.Contains(m, "gemma"):
		return Caps{Family: FamilyGemma}
	case strings.Contains(m, "llama"):
		return Caps{Family: FamilyLlama}
	case strings.Contains(m, "mistral") || strings.Contains(m, "mixtral"):
		return Caps{Family: FamilyMistral}
	case strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4"):
		return Caps{Family: FamilyOSeries, Reasoning: true}
	case strings.HasPrefix(m, "gpt-5"):
		return Caps{Family: FamilyGPT, Reasoning: true}
	case strings.Contains(m, "gpt"):
		return Caps{Family: FamilyGPT}
	case strings.Contains(m, "claude"):
		// Claude 5 ailesi `thinking` alanı gönderilmediğinde de düşünür
		// (Sonnet 5 / Opus 5 adaptive varsayılan, Fable 5.x hep açık): araç
		// döngüsü thinking bloklarını geri oynatmalı, bütçe uyarısı da geçerli.
		return Caps{Family: FamilyClaude, Reasoning: strings.Contains(m, "opus-5") ||
			strings.Contains(m, "sonnet-5") || strings.Contains(m, "fable") || strings.Contains(m, "mythos")}
	}
	return Caps{Family: FamilyUnknown}
}

// ExtraBody — openai-uyumlu gövdeye eklenecek alanlar. ok=false: ayar var
// ama aile anahtarı bilinmiyor (çağıran uyarır); ThinkingDefault'ta (nil,
// true) — gövde değişmez.
func ExtraBody(c Caps, th Thinking) (map[string]any, bool) {
	if th == ThinkingDefault {
		return nil, true
	}
	switch c.ThinkingSwitch {
	case SwitchChatTemplate:
		return map[string]any{SwitchChatTemplate: map[string]any{"enable_thinking": th == ThinkingOn}}, true
	case SwitchReasoning:
		if th == ThinkingOn {
			return map[string]any{SwitchReasoning: map[string]any{"enabled": true}}, true
		}
		return map[string]any{SwitchReasoning: map[string]any{"effort": "none"}}, true
	case SwitchEnableThinking:
		return map[string]any{SwitchEnableThinking: th == ThinkingOn}, true
	}
	return nil, false
}
