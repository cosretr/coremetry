package copilot

// tool_probe.go — v0.10.2504 (operatör: Ayarlar › CoSRE "Araç çağrısını
// sına"): bir profilin model ucuna, ürünün KENDİ sağlayıcı istemcisiyle
// (ChatWithTools: kayıtlı anahtar, başlıklar, taban adres, TLS / zaman aşımı,
// düşünme ve bütçe kararları dahil) tek araçlı bir tur yollar ve sonucu
// ölçüm alanlarına indirger. Yeni HTTP yolu YOK — sohbet döngüsünün gittiği
// yolun aynısı; bu yüzden sonuç ürünün gerçekte ne gördüğünü söyler.
//
// Sonuç anahtarı da uç adresini de TAŞIMAZ: taşıma hatasında yalnız sınıf
// (timeout | request), HTTP hatasında durum kodu + sunucu gövdesinin kırpılmış
// ve temizlenmiş (anahtar, başlık değerleri, taban adres, host → "•••") özeti.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	aiprov "github.com/cilcenk/coremetry/internal/ai/provider"
)

// ToolProbeResult — tek sınama turunun ölçümü.
type ToolProbeResult struct {
	// Status — HTTP durum kodu: 200 (cevap çözüldü), sunucunun hata kodu, ya
	// da 0 (cevap yok: ağ / zaman aşımı / istek kurulamadı).
	Status       int    `json:"status"`
	LatencyMs    int64  `json:"ms"`
	FinishReason string `json:"finishReason"`
	// Source — struct (yapılandırılmış tool_calls) | text (çağrı metne gömülü;
	// profilin textToolCalls ayarından BAĞIMSIZ bakılır) | none.
	Source string `json:"source"`
	Calls  int    `json:"calls"`
	// ArgsValid — en az bir çağrı var ve her çağrının argümanı eksiksiz,
	// geçerli bir JSON nesnesi.
	ArgsValid        bool `json:"argsValid"`
	ReasoningLen     int  `json:"reasoningLen"`
	TextLen          int  `json:"textLen"`
	PromptTokens     int  `json:"promptTokens"`
	CompletionTokens int  `json:"completionTokens"`
	// Error — "" | http | timeout | request. Detail yalnız http'de dolu.
	Error  string `json:"error,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Sınama hata sınıfları.
const (
	ToolProbeErrHTTP    = "http"
	ToolProbeErrTimeout = "timeout"
	ToolProbeErrRequest = "request"
)

const toolProbeDetailRunes = 160

// ProbeToolCall — profilin ucuna tek araçlı tur. maxTokensCap > 0 ise çıktı
// bütçesi o tavana iner (kesilme sınaması); 0 = profilin kendi bütçesi.
// Düşünme, sohbet döngüsünün yüzeyiyle (ThinkInvestigation) aynı karardan gelir.
func (s *Service) ProbeToolCall(ctx context.Context, id, system, user string, tool ToolSpec, maxTokensCap int) (ToolProbeResult, error) {
	s.mu.RLock()
	rt, ok := s.profiles[id]
	var secrets []string
	if ok {
		secrets = profileSecrets(rt.cfg)
	}
	s.mu.RUnlock()
	if !ok {
		return ToolProbeResult{}, fmt.Errorf("%w: %s", ErrProfileNotFound, id)
	}
	ctx = WithThinkingSurface(WithProfile(ctx, id), ThinkInvestigation)
	ctx = WithMaxTokensCap(ctx, maxTokensCap)
	t0 := time.Now()
	turn, err := s.ChatWithTools(ctx, system, []ChatMessage{{Role: "user", Text: user}}, []ToolSpec{tool})
	out := ToolProbeResult{LatencyMs: time.Since(t0).Milliseconds(), Source: aiprov.ToolSourceNone}
	if err != nil {
		var he *aiprov.HTTPError
		switch {
		case errors.As(err, &he):
			out.Status, out.Error, out.Detail = he.Status, ToolProbeErrHTTP, scrubProbeDetail(he.Body, secrets)
		case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
			out.Error = ToolProbeErrTimeout
		default:
			out.Error = ToolProbeErrRequest
		}
		return out, nil
	}
	out.Status = 200
	out.FinishReason = turn.FinishReason
	out.ReasoningLen = turn.ReasoningLen
	out.TextLen = len(turn.Text)
	out.PromptTokens, out.CompletionTokens = int(turn.InputTokens), int(turn.OutputTokens)
	calls := turn.ToolCalls
	out.Source = turn.ToolCallSource()
	if len(calls) == 0 {
		// Profil textToolCalls = off olsa da metne gömülü çağrı GÖRÜLSÜN.
		if parsed, _, ok := aiprov.ParseTextToolCalls(turn.Text, []string{tool.Name}); ok {
			calls, out.Source = parsed, aiprov.ToolSourceText
		}
	}
	out.Calls = len(calls)
	out.ArgsValid = toolProbeArgsValid(calls)
	return out, nil
}

// toolProbeArgsValid — SAF: en az bir çağrı ve hepsinin argümanı JSON nesnesi.
func toolProbeArgsValid(calls []ToolCall) bool {
	if len(calls) == 0 {
		return false
	}
	for _, c := range calls {
		var obj map[string]any
		if err := json.Unmarshal(c.Input, &obj); err != nil || obj == nil {
			return false
		}
	}
	return true
}

// profileSecrets — yanıta ASLA girmemesi gereken dizgeler: anahtar, başlık
// değerleri, taban adres ve host'u.
func profileSecrets(p ModelProfile) []string {
	var out []string
	add := func(v string) {
		if v = strings.TrimSpace(v); len(v) >= 4 {
			out = append(out, v)
		}
	}
	add(p.APIKey)
	for _, v := range p.Headers {
		add(v)
	}
	add(p.BaseURL)
	if u, err := url.Parse(p.BaseURL); err == nil {
		add(u.Host)
		add(u.Hostname())
	}
	return out
}

// scrubProbeDetail — SAF: sunucu hata gövdesi → tek satır, gizli dizgeler
// "•••", en çok toolProbeDetailRunes rune.
func scrubProbeDetail(body string, secrets []string) string {
	body = strings.Join(strings.Fields(body), " ")
	for _, sec := range secrets {
		body = strings.ReplaceAll(body, sec, "•••")
	}
	if r := []rune(body); len(r) > toolProbeDetailRunes {
		body = string(r[:toolProbeDetailRunes]) + "…"
	}
	return body
}
