// stream.go (v0.8.404) — token streaming for the one-shot narration
// call, with a TRANSPARENT runtime fallback to the buffered path.
//
// StreamText is the streaming twin of Explain: same answer contract
// (full text + error return, one self-recorded ai_calls row), plus an
// onDelta callback fired per content chunk so the API layer can relay
// live tokens over its SSE stream. It covers the GUIDED chat path's
// single tool-less call — the clean streaming case.
//
// FAZ 1.3 (v0.9.1125) — bu dosya artık POLİTİKA. İstek gövdesi, SSE
// çözümlemesi ve yanıt-başı sınıflandırması internal/ai/provider'da
// (stream.go); burada kalan tek şey KARARLAR:
//   - bilinen-desteklemez uçta yoklamayı hiç yapma,
//   - taşımadan gelen *StreamFallbackError'a bakıp buffered ikize düş,
//   - kararı (provider,baseURL,model) anahtarıyla önbelleğe yaz,
//   - operatörün gördüğü log satırını yaz,
//   - ai_calls satırını + kota kesicisini işlet.
//
// Deliberately OUT of scope this slice:
//   - GitHub Copilot: the session-token exchange + integration-header
//     dance has no verified streaming contract; it uses the buffered
//     call (zero deltas — the caller's final answer event still lands).
//
// FALLBACK (the critical part — vLLM stream support is UNVERIFIED on
// the primary target, so the code adapts instead of assuming): when
// the stream:true request fails at CONNECT/first-byte — non-200,
// non-SSE content-type, immediate EOF before any event, JSON error
// body — we transparently retry ONCE with the existing buffered call
// and log "[copilot] stream unsupported, buffered fallback". A
// deterministic rejection additionally caches an "unsupported" verdict
// per (provider,baseURL,model) so subsequent guided calls skip the
// probe; Configure resets the cache. A connection cut AFTER data has
// flowed also gets ONE buffered retry (retryCutStream): the returned text
// is complete and replaces the partial deltas in the caller's answer event.
// Timeouts and cancellations are never retried.
package copilot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	// aiprov — tek transport. Takma ad, bu dosyadaki
	// `provider, model, baseURL := s.provider, …` yerel değişkeninin
	// paket adını gölgelememesi için.
	aiprov "github.com/cilcenk/coremetry/internal/ai/provider"
)

// StreamText runs a single system+user narration call, streaming
// answer tokens through onDelta as they arrive. Returns the FULL final
// text — identical to what Explain would have returned — so the caller
// keeps its existing "answer is the source of truth" contract; the
// deltas are a pure progressive-rendering bonus. onDelta may be nil.
// Reasoning output (delta.reasoning_content / delta.reasoning /
// inline <think> or Gemma channel-thought blocks ANYWHERE in content —
// v0.10.1304, provider/live_think_gate.go — / Anthropic thinking_delta)
// is buffered silently and never streamed; if the model emits ONLY reasoning, the
// salvaged answer (v0.8.384 chain) is emitted as one final delta.
func (s *Service) StreamText(ctx context.Context, systemPrompt, userPrompt string, onDelta func(string)) (string, error) {
	if !s.activeFor(ctx, true) { // v0.10.175 — çözülen profilin kimliği (#1)
		return "", errors.New("AI copilot not available (disabled or not configured — open Settings → AI Copilot)")
	}
	provider, model, baseURL := s.profileIdentity(ctx) // v0.10.175
	// v0.10.1451 — karar 8: sağlayıcıdan ÖNCE
	if err := s.localOnlyGate(ctx); err != nil {
		s.recordNarration(ctx, time.Now(), provider, model, baseURL, systemPrompt, userPrompt, "", 0, 0, err)
		return "", err
	}
	// v0.10.409 (CoSRE denetimi O4) — ilk token damgası + akış düşüşü.
	st := &streamStats{started: time.Now()}
	ctx = withStreamStats(ctx, st)
	inner := onDelta
	onDelta = func(d string) {
		st.markFirst()
		if inner != nil {
			inner(d)
		}
	}

	started := time.Now()
	var (
		out          string
		err          error
		inputTokens  uint32
		outputTokens uint32
	)
	obs := s.thinkingObserve(ctx) // v0.10.2458
	switch provider {
	case ProviderOpenAI:
		out, inputTokens, outputTokens, err = s.streamOpenAIWithUsage(ctx, systemPrompt, userPrompt, onDelta)
	case ProviderGitHub:
		// No streaming twin this slice (see the package comment) —
		// buffered call, zero deltas, same answer contract.
		markStreamFallback(ctx) // v0.10.409 — buffered = düşüş, ttft 0 sağlıklı değil
		out, inputTokens, outputTokens, err = s.explainGitHub(ctx, systemPrompt, userPrompt)
	default: // anthropic
		out, inputTokens, outputTokens, err = s.streamAnthropicWithUsage(ctx, systemPrompt, userPrompt, onDelta)
	}
	obs(err)
	s.recordNarration(ctx, started, provider, model, baseURL, systemPrompt, userPrompt, out, inputTokens, outputTokens, err)
	s.noteProviderError(err) // v0.9.200 — kota devre-kesici (Explain ile aynı)
	return out, err
}

// ─── Streaming-support verdict cache ────────────────────────────────

// streamVerdictKey — the cache key hashes ALL inputs that select an
// endpoint behaviour (provider + baseURL + model), never a subset:
// the same vLLM base can host a streamable and a non-streamable model.
func streamVerdictKey(provider, baseURL, model string) string {
	return provider + "\x00" + baseURL + "\x00" + model
}

func (s *Service) streamKnownUnsupported(provider, baseURL, model string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.streamUnsupported[streamVerdictKey(provider, baseURL, model)]
}

func (s *Service) markStreamUnsupported(provider, baseURL, model string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streamUnsupported == nil {
		s.streamUnsupported = map[string]bool{}
	}
	s.streamUnsupported[streamVerdictKey(provider, baseURL, model)] = true
}

// ─── Fallback policy (the DECISION half) ────────────────────────────

// streamFallback turns a transport-side "no stream" report into an
// answer. ONE writing for both providers on purpose: this whole phase
// exists because the same decision written twice drifts (the 1024
// budget lived in three builders for ~1000 releases).
//
// parseOneShot is only reached on VerdictParseBuffered, where the
// server answered the stream request with a complete one-shot body:
// that body IS the completion, so it is parsed instead of paying for a
// second call (v0.8.404).
func (s *Service) streamFallback(fe *aiprov.StreamFallbackError, provider, baseURL, model string,
	parseOneShot func([]byte) (string, uint32, uint32, error),
	buffered func() (string, uint32, uint32, error)) (string, uint32, uint32, error) {

	wrap := func(f func() (string, uint32, uint32, error)) (textOut, error) {
		o, in, out, err := f()
		return textOut{o, in, out}, err
	}
	r, err := streamFallbackPolicy(s, fe, provider, baseURL, model,
		func(b []byte) (textOut, error) {
			return wrap(func() (string, uint32, uint32, error) { return parseOneShot(b) })
		},
		func() (textOut, error) { return wrap(buffered) })
	return r.text, r.in, r.out, err
}

// textOut — anlatım yolunun (StreamText) üçlüsü, genel politikadan geçerken.
type textOut struct {
	text    string
	in, out uint32
}

// streamFallbackPolicy — KARARIN tek yazılışı (v0.10.1273: anlatım ve
// tool'lu tur akışı aynı politikayı paylaşır; sonuç tipi çağırana göre).
// provider, karar önbelleğinin anahtar önekidir: tool'lu tur kendi önekini
// verir ki "tool'lu akış yok" kararı anlatım akışını kapatmasın.
func streamFallbackPolicy[T any](s *Service, fe *aiprov.StreamFallbackError, provider, baseURL, model string,
	parseOneShot func([]byte) (T, error), buffered func() (T, error)) (T, error) {

	switch fe.Stage {
	case aiprov.StageConnect:
		log.Printf("[copilot] stream unsupported, buffered fallback (%s connect: %v)", fe.Provider, fe.Err)
		return buffered()
	case aiprov.StageEmptyStream:
		log.Printf("[copilot] stream unsupported, buffered fallback (%s empty stream, read err: %v)", fe.Provider, fe.Err)
		return buffered()
	}
	switch fe.Verdict {
	case aiprov.VerdictParseBuffered:
		s.markStreamUnsupported(provider, baseURL, model)
		log.Printf("[copilot] stream unsupported, buffered fallback (%s %d %s — parsing one-shot body, verdict cached)",
			fe.Provider, fe.Status, fe.ContentType)
		return parseOneShot(fe.Body)
	case aiprov.VerdictFallbackCache:
		// v0.9.526 kuralı (JSON merdiveni, provider_calls.go): karar YALNIZ alt
		// basamak başarırsa yazılır. Aynı 400/404 buffered'da da dönüyorsa sorun
		// akış desteği değil isteğin/hesabın/modelin kendisidir (kredi, bağlam
		// taşması, model adı); kalıcı "akış yok" kararı sonraki her anlatımı
		// süreç ömrü boyunca buffered'a (akışsız) mahkûm ederdi.
		out, err := buffered()
		if err != nil {
			log.Printf("[copilot] %s %d: akış ve buffered ikisi de başarısız — akış kararı YAZILMADI (%.200s)",
				fe.Provider, fe.Status, strings.TrimSpace(string(fe.Body)))
			return out, err
		}
		s.markStreamUnsupported(provider, baseURL, model)
		log.Printf("[copilot] stream unsupported, buffered fallback (%s %d: %.200s — verdict cached)",
			fe.Provider, fe.Status, strings.TrimSpace(string(fe.Body)))
		return out, nil
	default: // VerdictFallbackOnce — geçici, karar YAZILMAZ
		log.Printf("[copilot] stream unsupported, buffered fallback (%s %d transient: %.200s)",
			fe.Provider, fe.Status, strings.TrimSpace(string(fe.Body)))
	}
	return buffered()
}

// streamCutRetryable — SAF: metin aktıktan sonraki kopma (sıfırlanma,
// beklenmeyen EOF, bitiş işaretsiz son, akış içi hata). Süre sınırı ve iptal değil.
func streamCutRetryable(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	return errors.Is(err, aiprov.ErrStreamCut) || errors.Is(err, aiprov.ErrStreamNoEnd) || isConnResetOrEOF(err)
}

// retryCutStream — operatör bildirimi: trace açıklaması cümle ortasında kopuyor,
// sonda yazılan log bölümü hiç gelmiyordu. Tek tekrar, akışsız. O da düşerse iki
// hata birlikte döner (kota / aşırı yük kesicisi tekrarın hatasını görür); işaretsiz
// biten akışta ise elde kalan metin. Yarım denemenin token'ları da sayılır.
func (s *Service) retryCutStream(ctx context.Context, cut aiprov.Response, cutErr error,
	buffered func() (string, uint32, uint32, error)) (string, uint32, uint32, error) {

	markStreamFallback(ctx)
	log.Printf("[copilot] akış cevap bitmeden koptu, bir kez akışsız yeniden deneniyor (%v)", cutErr)
	out, in, outTok, err := buffered()
	in += clampTokens(cut.InputTokens)
	outTok += clampTokens(cut.OutputTokens)
	if err != nil {
		log.Printf("[copilot] kopan akışın tekrarı da başarısız: %v", err)
		if errors.Is(cutErr, aiprov.ErrStreamNoEnd) && cut.Text != "" {
			s.noteProviderError(err)
			return cut.Text, in, outTok, nil
		}
		return "", in, outTok, fmt.Errorf("%w; tekrar: %w", cutErr, err)
	}
	return out, in, outTok, nil
}

// streamNoEndLimit — bir uç art arda bu kadar kez işaretsiz biterse işaret
// göndermediği kabul edilir ve tekrar yapılmaz (her çağrı ikiye katlanmasın).
const streamNoEndLimit = 3

// noteStreamEnd — ucun art arda işaretsiz bitiş sayısı; düzgün biten akış sıfırlar,
// başka hatalar sayıyı değiştirmez.
func (s *Service) noteStreamEnd(baseURL, model string, noEnd bool, err error) int {
	if !noEnd && err != nil {
		return 0
	}
	key := streamVerdictKey(ProviderOpenAI, baseURL, model)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !noEnd {
		delete(s.streamNoEnd, key)
		return 0
	}
	if s.streamNoEnd == nil {
		s.streamNoEnd = map[string]int{}
	}
	s.streamNoEnd[key]++
	return s.streamNoEnd[key]
}

// ─── OpenAI-compat streaming (policy shell) ─────────────────────────

func (s *Service) streamOpenAIWithUsage(ctx context.Context, systemPrompt, userPrompt string, onDelta func(string)) (string, uint32, uint32, error) {
	cfg, req, _, base, model := s.callSnapshot(ctx)
	req.System, req.User = systemPrompt, userPrompt
	// Verdict anahtarı VARSAYILANLARI UYGULANMIŞ hâli kullanır — aynı uç
	// bir çağrıda boş model, bir çağrıda "gpt-4o-mini" olarak
	// anahtarlanırsa karar kaybolur (explainOpenAI ile aynı gerekçe).
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if model == "" {
		model = "gpt-4o-mini"
	}
	if s.streamKnownUnsupported(ProviderOpenAI, base, model) {
		// Known-unsupported endpoint: no re-probe, straight buffered.
		markStreamFallback(ctx) // v0.10.409 — önbellekli karar da düşüştür
		return s.explainOpenAI(ctx, systemPrompt, userPrompt)
	}

	resp, err := aiprov.StreamOpenAI(ctx, cfg, req, onDelta)
	noteCachedTokens(ctx, resp.CachedTokens) // v0.10.807 (düşüşte buffered çağrı üzerine yazar)
	var fe *aiprov.StreamFallbackError
	if errors.As(err, &fe) {
		markStreamFallback(ctx)
		return s.streamFallback(fe, ProviderOpenAI, base, model, parseBufferedOpenAI,
			func() (string, uint32, uint32, error) {
				return s.explainOpenAI(ctx, systemPrompt, userPrompt)
			})
	}
	noEnd := errors.Is(err, aiprov.ErrStreamNoEnd)
	if n := s.noteStreamEnd(base, model, noEnd, err); noEnd && n >= streamNoEndLimit {
		err = nil // bu uç bitiş işareti hiç göndermiyor: metin tam kabul edilir
	}
	if streamCutRetryable(ctx, err) {
		return s.retryCutStream(ctx, resp, err, func() (string, uint32, uint32, error) {
			return s.explainOpenAI(ctx, systemPrompt, userPrompt)
		})
	}
	// Mid-stream hatası ve boş-cevap hatası token sayılarını TAŞIR
	// (başarısız çağrı da faturalıdır ve /ai satırı maliyeti gösterir).
	return resp.Text, clampTokens(resp.InputTokens), clampTokens(resp.OutputTokens), err
}

// ─── Anthropic streaming (policy shell) ─────────────────────────────

func (s *Service) streamAnthropicWithUsage(ctx context.Context, systemPrompt, userPrompt string, onDelta func(string)) (string, uint32, uint32, error) {
	cfg, req, _, _, model := s.callSnapshot(ctx)
	req.System, req.User = systemPrompt, userPrompt
	if model == "" {
		model = aiprov.DefaultAnthropicModel // v0.10.253 — tek kaynak (D5)
	}
	// baseURL is not consulted by the anthropic provider (fixed API
	// host) — key on the empty string so the verdict stays coherent.
	if s.streamKnownUnsupported(ProviderAnthropic, "", model) {
		markStreamFallback(ctx) // v0.10.409 — önbellekli karar da düşüştür
		return s.explainAnthropic(ctx, systemPrompt, userPrompt)
	}

	resp, err := aiprov.StreamAnthropic(ctx, cfg, req, onDelta)
	noteCachedTokens(ctx, resp.CachedTokens) // v0.10.807
	var fe *aiprov.StreamFallbackError
	if errors.As(err, &fe) {
		markStreamFallback(ctx)
		return s.streamFallback(fe, ProviderAnthropic, "", model, parseBufferedAnthropic,
			func() (string, uint32, uint32, error) {
				return s.explainAnthropic(ctx, systemPrompt, userPrompt)
			})
	}
	if streamCutRetryable(ctx, err) {
		return s.retryCutStream(ctx, resp, err, func() (string, uint32, uint32, error) {
			return s.explainAnthropic(ctx, systemPrompt, userPrompt)
		})
	}
	return resp.Text, clampTokens(resp.InputTokens), clampTokens(resp.OutputTokens), err
}
