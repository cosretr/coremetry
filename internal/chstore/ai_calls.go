package chstore

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/aisurface"
)

// AICall is one Copilot LLM round-trip. Recorded by copilot.Service
// on every Explain() call regardless of success — error rows show
// up in the /ai page so the operator can see "this Ollama endpoint
// is timing out half the time" instantly. Prompt/response samples
// are size-capped at the record path (see SamplePromptCap) so a
// runaway prompt can't blow up the row size.
type AICall struct {
	ID           string `json:"id"`
	CreatedAt    int64  `json:"createdAt"`            // unix ns
	Surface      string `json:"surface"`              // explain-span, explain-slo, …
	ExchangeID   string `json:"exchangeId,omitempty"` // v0.8.399 — feedback correlation key ('' pre-v0.8.399 / non-chat)
	Provider     string `json:"provider"`             // openai | anthropic | github
	Model        string `json:"model"`
	BaseURL      string `json:"baseUrl,omitempty"`
	DurationMs   uint32 `json:"durationMs"`
	InputTokens  uint32 `json:"inputTokens"`
	OutputTokens uint32 `json:"outputTokens"`
	// CachedTokens — v0.10.807 (dış skill denetimi L2): sağlayıcının önek
	// önbelleğinden okuduğu giriş token'ı (InputTokens'ın alt kümesi).
	// 0 = önbellek yok YA DA uç bildirmiyor (Ollama). Kolon ayrı probe ile.
	CachedTokens   uint32 `json:"cachedTokens,omitempty"`
	Status         string `json:"status"` // ok | error
	ErrorMsg       string `json:"errorMsg,omitempty"`
	PromptChars    uint32 `json:"promptChars"`
	ResponseChars  uint32 `json:"responseChars"`
	UserID         string `json:"userId,omitempty"`
	UserEmail      string `json:"userEmail,omitempty"`
	PromptSample   string `json:"promptSample,omitempty"`
	ResponseSample string `json:"responseSample,omitempty"`
	// v0.10.409 (CoSRE denetimi E2/O3/O4) — prompt sürümü (prompts.go
	// sabitlerinin FNV'si), kullanılan profil, hata SINIFI (timeout /
	// quota / refusal / context_overflow / http_4xx / http_5xx /
	// unavailable / other), ilk token gecikmesi, akış→buffered düşüşü ve
	// (E6 için hazır) kalkan isabeti. Kolonlar boot ALTER'ıyla gelir;
	// INSERT probe görene dek eski kolon listesini kullanır (iki-boot).
	PromptVersion  string `json:"promptVersion,omitempty"`
	ProfileID      string `json:"profileId,omitempty"`
	ErrorClass     string `json:"errorClass,omitempty"`
	TTFTMs         uint32 `json:"ttftMs,omitempty"`
	StreamFallback bool   `json:"streamFallback,omitempty"`
	ShieldHits     uint8  `json:"shieldHits,omitempty"`
	// TraceID — v0.10.1463 (CoSRE D1): çağrının self-telemetri trace'i (32
	// hex; yalnız span ÖRNEKLENMİŞSE dolu — sorgulanabilir bir trace). Sohbet
	// satırları ai.chat ağacına, arka plan anlatımı sre.investigation köküne
	// bağlanır; /ai çekmecesi "Trace" linkini bundan çizer. Kolon ayrı probe
	// ile (iki-boot); kolon yokken alan boş döner.
	TraceID string `json:"traceId,omitempty"`
	// ModelRounds / PeakInputTokens — v0.10.2297: serbest döngünün TEK
	// satırı turların toplamını taşır; bu iki alan kaç model gidiş-dönüşü
	// olduğunu (tavan turu + bozuk-cevap yeniden denemesi dahil) ve en büyük
	// tek tur giriş token'ını söyler. 0 = bilinmiyor (döngü dışı satır, eski
	// satır ya da kolon henüz yok) — asla "1 tur" diye okunmaz.
	ModelRounds     uint16 `json:"modelRounds,omitempty"`
	PeakInputTokens uint32 `json:"peakInputTokens,omitempty"`
	// v0.10.2318 — serbest döngünün süre ve araç çağrısı kırılımı (TTFT
	// mevcut ttft_ms kolonunda: döngü satırında CEVAP turunun ilk token'ı).
	// LoopModelMs / LoopToolMs — turların ve yürüyen araç çağrılarının
	// toplam süresi (ai.chat.turn / ai.tool span sınırları); LoopToolCalls —
	// modelin istediği toplam araç çağrısı; LoopMaxRoundToolCalls — tek
	// turda en çok çağrı (model çağrıları topluyor mu). 0 = bilinmiyor.
	LoopModelMs           uint32 `json:"loopModelMs,omitempty"`
	LoopToolMs            uint32 `json:"loopToolMs,omitempty"`
	LoopToolCalls         uint16 `json:"loopToolCalls,omitempty"`
	LoopMaxRoundToolCalls uint16 `json:"loopMaxRoundToolCalls,omitempty"`
	// LoopGatewayRetry — v0.10.2321: döngünün bir model turu geçici ağ geçidi
	// hatasında (502/503/504, bağlantı sıfırlanması) bir kez yeniden denendi.
	LoopGatewayRetry bool `json:"loopGatewayRetry,omitempty"`
	// LoopCompactedResults — v0.10.2340: proaktif tur bütçesi tek bir model
	// çağrısında kaç araç sonucunu tam göstermedi (saplama ya da çıkarılan
	// tur; alışverişin en büyüğü). 0 = daraltma yok ya da bilinmiyor.
	LoopCompactedResults uint16 `json:"loopCompactedResults,omitempty"`
	// LoopResearchModel / LoopResearchTokens — v0.10.2365 (S6): profil ayrımı
	// eşliyken araştırma turlarının modeli ve giriş+çıkış token'ı; satırın
	// model'i anlatım profilidir. "" / 0 = ayrım koşmadı.
	LoopResearchModel  string `json:"loopResearchModel,omitempty"`
	LoopResearchTokens uint32 `json:"loopResearchTokens,omitempty"`
	// v0.10.2492 (yakınsama audit'i C1) — modele gösterilen: ilk turun araç
	// sayısı, katalog baytı (açıklama + JSON şema; mcptools.CatalogSize sayım
	// tanımı) ve sistem istemi baytı. LoopToolsOfferedMin araç çağırabilen
	// turların en küçük araç sayısı (katalog döngü içinde daralırsa ilkinden
	// küçük). 0 = bilinmiyor (döngü dışı satır, eski satır ya da kolon yok).
	LoopToolsOffered    uint16 `json:"loopToolsOffered,omitempty"`
	LoopToolsOfferedMin uint16 `json:"loopToolsOfferedMin,omitempty"`
	LoopCatalogBytes    uint32 `json:"loopCatalogBytes,omitempty"`
	LoopSystemBytes     uint32 `json:"loopSystemBytes,omitempty"`
}

// aiCallsExtended — v0.10.409 kolonları bu kurulumda var mı (boot probe;
// küme kipinde DDL ertelenir, ilk boot false okur → eski INSERT).
var aiCallsExtended atomic.Bool

// AICallsExtended — /admin/stats + stats sorguları için.
func AICallsExtended() bool { return aiCallsExtended.Load() }

// aiCallsCachedCol — v0.10.807 cached_tokens kolonu INSERT hedefinde var mı.
var aiCallsCachedCol atomic.Bool

// AICallsCachedCol — okuma/istatistik sorguları için.
func AICallsCachedCol() bool { return aiCallsCachedCol.Load() }

// probeAICallsCachedColumn — v0.10.807; probeAICallsColumns ile aynı
// sözleşme (yalnız INSERT hedefi ai_calls).
func (s *Store) probeAICallsCachedColumn(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls' AND name = 'cached_tokens'`).Scan(&n)
	ok := err == nil && n > 0
	aiCallsCachedCol.Store(ok)
	return ok
}

// aiCallsTraceCol — v0.10.1463 trace_id kolonu INSERT hedefinde var mı.
var aiCallsTraceCol atomic.Bool

// AICallsTraceCol — okuma yolları için.
func AICallsTraceCol() bool { return aiCallsTraceCol.Load() }

// probeAICallsTraceColumn — v0.10.1463; cached_tokens probe'uyla aynı
// sözleşme (yalnız INSERT hedefi ai_calls; küme kipinde ertelenen ALTER
// inene dek false → INSERT kolonu anmaz).
func (s *Store) probeAICallsTraceColumn(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls' AND name = 'trace_id'`).Scan(&n)
	ok := err == nil && n > 0
	aiCallsTraceCol.Store(ok)
	return ok
}

// aiCallsRoundsCol — v0.10.2297 model_rounds + peak_input_tokens INSERT
// hedefinde var mı (İKİSİ birden; tek ALTER dizisinde gelirler ama küme
// kipinde ertelenen DDL birini önce indirebilir).
var aiCallsRoundsCol atomic.Bool

// AICallsRoundsCol — okuma yolları için.
func AICallsRoundsCol() bool { return aiCallsRoundsCol.Load() }

// probeAICallsRoundsColumns — v0.10.2297; trace_id probe'uyla aynı sözleşme
// (yalnız INSERT hedefi ai_calls; iki kolon da görünene dek false → INSERT ve
// SELECT kolonları anmaz, alanlar 0 = bilinmiyor okunur).
func (s *Store) probeAICallsRoundsColumns(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls'
		   AND name IN ('model_rounds', 'peak_input_tokens')`).Scan(&n)
	ok := err == nil && n == 2
	aiCallsRoundsCol.Store(ok)
	return ok
}

// aiCallsTimingCol — v0.10.2318 döngü süre kolonları (loop_model_ms,
// loop_tool_ms, loop_tool_calls, loop_max_round_tool_calls) VE okunan
// ttft_ms INSERT hedefinde var mı (beşi birden).
var aiCallsTimingCol atomic.Bool

// AICallsTimingCol — okuma yolları için.
func AICallsTimingCol() bool { return aiCallsTimingCol.Load() }

// probeAICallsTimingColumns — v0.10.2318; rounds probe'uyla aynı sözleşme.
// ttft_ms (v0.10.409) da sayılır: SELECT onu bu bayrakla okur.
func (s *Store) probeAICallsTimingColumns(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls'
		   AND name IN ('ttft_ms', 'loop_model_ms', 'loop_tool_ms', 'loop_tool_calls', 'loop_max_round_tool_calls')`).Scan(&n)
	ok := err == nil && n == 5
	aiCallsTimingCol.Store(ok)
	return ok
}

// aiCallsRetryCol — v0.10.2321 loop_gateway_retry INSERT hedefinde var mı.
var aiCallsRetryCol atomic.Bool

// AICallsRetryCol — okuma yolları için.
func AICallsRetryCol() bool { return aiCallsRetryCol.Load() }

// probeAICallsRetryColumn — v0.10.2321; trace_id probe'uyla aynı sözleşme.
func (s *Store) probeAICallsRetryColumn(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls' AND name = 'loop_gateway_retry'`).Scan(&n)
	ok := err == nil && n > 0
	aiCallsRetryCol.Store(ok)
	return ok
}

// aiCallsCompactCol — v0.10.2340 loop_compacted_results INSERT hedefinde var mı.
var aiCallsCompactCol atomic.Bool

// AICallsCompactCol — okuma yolları için.
func AICallsCompactCol() bool { return aiCallsCompactCol.Load() }

// probeAICallsCompactColumn — v0.10.2340; loop_gateway_retry probe'uyla aynı sözleşme.
func (s *Store) probeAICallsCompactColumn(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls' AND name = 'loop_compacted_results'`).Scan(&n)
	ok := err == nil && n > 0
	aiCallsCompactCol.Store(ok)
	return ok
}

// aiCallsResearchCol — v0.10.2365 loop_research_model/tokens INSERT hedefinde var mı.
var aiCallsResearchCol atomic.Bool

// AICallsResearchCol — okuma yolları için.
func AICallsResearchCol() bool { return aiCallsResearchCol.Load() }

// probeAICallsResearchColumn — v0.10.2365; loop_compacted_results probe'uyla aynı sözleşme
// (ikinci kolon ALTER sırasında sonra gelir; o varsa ikisi de var).
func (s *Store) probeAICallsResearchColumn(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls' AND name = 'loop_research_tokens'`).Scan(&n)
	ok := err == nil && n > 0
	aiCallsResearchCol.Store(ok)
	return ok
}

// aiCallsShownCol — v0.10.2492 loop_tools_offered, loop_tools_offered_min,
// loop_catalog_bytes, loop_system_bytes INSERT hedefinde var mı (dördü birden).
var aiCallsShownCol atomic.Bool

// AICallsShownCol — okuma yolları için.
func AICallsShownCol() bool { return aiCallsShownCol.Load() }

// probeAICallsShownColumns — v0.10.2492; rounds probe'uyla aynı sözleşme
// (yalnız INSERT hedefi ai_calls; dört kolon da görünene dek false → INSERT ve
// SELECT kolonları anmaz, alanlar 0 = bilinmiyor okunur).
func (s *Store) probeAICallsShownColumns(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls'
		   AND name IN ('loop_tools_offered', 'loop_tools_offered_min', 'loop_catalog_bytes', 'loop_system_bytes')`).Scan(&n)
	ok := err == nil && n == 4
	aiCallsShownCol.Store(ok)
	return ok
}

// probeAICallsColumns — INSERT hedefi olan ai_calls'ta (küme kipinde
// Distributed) error_class var mı. Yalnız INSERT hedefine bakılır: yerel
// parçada olup Distributed'da henüz olmayan kolon INSERT'i kırar.
func (s *Store) probeAICallsColumns(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'ai_calls' AND name = 'error_class'`).Scan(&n)
	ok := err == nil && n > 0
	aiCallsExtended.Store(ok)
	return ok
}

// SamplePromptCap is the byte limit applied to prompt_sample /
// response_sample at insert time. 4KB is enough to see what the
// model was asked + how it answered without blowing up rows when
// an operator pastes a 30KB log into a custom Explain. CH compresses
// the column with ZSTD anyway so this is mostly a CH I/O guard.
const SamplePromptCap = 4 * 1024

// InsertAICall writes one row. Sync (single-row INSERT) — the
// recording happens on a goroutine in copilot.Service so the
// user-facing latency isn't impacted by CH ingest time.
// aiCallsBaseCols — v0.10.409 öncesi kolon listesi. aiCallsExtCols yalnız
// boot probe'u kolonları GÖRDÜYSE eklenir (iki-boot sözleşmesi): küme
// kipinde ertelenen ALTER inene dek INSERT bu altı adı ANMAZ — Distributed
// tablo tanımadığı kolonu reddeder ve her AI çağrısı kaydı kaybolurdu.
const aiCallsBaseCols = `id, created_at, surface, exchange_id, provider, model, base_url,
		 duration_ms, input_tokens, output_tokens, status,
		 error_msg, prompt_chars, response_chars,
		 user_id, user_email, prompt_sample, response_sample`

const aiCallsExtCols = `prompt_version, profile_id, error_class, ttft_ms, stream_fallback, shield_hits`

// aiCallsCachedCols — v0.10.807; kendi bayrağıyla (aiCallsCachedCol).
const aiCallsCachedCols = `cached_tokens`

// aiCallsTraceCols — v0.10.1463; kendi bayrağıyla (aiCallsTraceCol).
const aiCallsTraceCols = `trace_id`

// aiCallsRoundsCols — v0.10.2297; kendi bayrağıyla (aiCallsRoundsCol).
const aiCallsRoundsCols = `model_rounds, peak_input_tokens`

// aiCallsTimingCols — v0.10.2318; kendi bayrağıyla (aiCallsTimingCol).
// INSERT'te ttft_ms YOK (aiCallsExtCols yazar); SELECT'te var (aiCallsTimingSel).
const aiCallsTimingCols = `loop_model_ms, loop_tool_ms, loop_tool_calls, loop_max_round_tool_calls`

// aiCallsRetryCols — v0.10.2321; kendi bayrağıyla (aiCallsRetryCol).
const aiCallsRetryCols = `loop_gateway_retry`

// aiCallsCompactCols — v0.10.2340; kendi bayrağıyla (aiCallsCompactCol).
const aiCallsCompactCols = `loop_compacted_results`

// aiCallsResearchCols — v0.10.2365; kendi bayrağıyla (aiCallsResearchCol).
const aiCallsResearchCols = `loop_research_model, loop_research_tokens`

// aiCallsShownCols — v0.10.2492; kendi bayrağıyla (aiCallsShownCol).
const aiCallsShownCols = `loop_tools_offered, loop_tools_offered_min, loop_catalog_bytes, loop_system_bytes`

// aiCallsTimingSel — okuma: TTFT + döngü kırılımı.
const aiCallsTimingSel = `ttft_ms, ` + aiCallsTimingCols

// aiCallsInsertSQL — saf: kolon listesi bayraklara göre (ai_calls_insert_test).
func aiCallsInsertSQL(extended, cached, traced, rounds, timing, retry, compact, research, shown bool) string {
	cols := aiCallsBaseCols
	if extended {
		cols += ",\n\t\t " + aiCallsExtCols
	}
	if cached {
		cols += ",\n\t\t " + aiCallsCachedCols
	}
	if traced {
		cols += ",\n\t\t " + aiCallsTraceCols
	}
	if rounds {
		cols += ",\n\t\t " + aiCallsRoundsCols
	}
	if timing {
		cols += ",\n\t\t " + aiCallsTimingCols
	}
	if retry {
		cols += ",\n\t\t " + aiCallsRetryCols
	}
	if compact {
		cols += ",\n\t\t " + aiCallsCompactCols
	}
	if research {
		cols += ",\n\t\t " + aiCallsResearchCols
	}
	if shown {
		cols += ",\n\t\t " + aiCallsShownCols
	}
	return "INSERT INTO ai_calls (" + cols + ")"
}

// aiCallsInsertArgs — saf: aiCallsInsertSQL kolon sırasıyla birebir.
func aiCallsInsertArgs(c AICall, created time.Time, extended, cached, traced, rounds, timing, retry, compact, research, shown bool) []any {
	args := []any{c.ID, created, c.Surface, c.ExchangeID, c.Provider, c.Model, c.BaseURL,
		c.DurationMs, c.InputTokens, c.OutputTokens, c.Status,
		c.ErrorMsg, c.PromptChars, c.ResponseChars,
		c.UserID, c.UserEmail, c.PromptSample, c.ResponseSample}
	if extended {
		args = append(args, c.PromptVersion, c.ProfileID, c.ErrorClass, c.TTFTMs, boolU8(c.StreamFallback), c.ShieldHits)
	}
	if cached {
		args = append(args, c.CachedTokens)
	}
	if traced {
		args = append(args, c.TraceID)
	}
	if rounds {
		args = append(args, c.ModelRounds, c.PeakInputTokens)
	}
	if timing {
		args = append(args, c.LoopModelMs, c.LoopToolMs, c.LoopToolCalls, c.LoopMaxRoundToolCalls)
	}
	if retry {
		args = append(args, boolU8(c.LoopGatewayRetry))
	}
	if compact {
		args = append(args, c.LoopCompactedResults)
	}
	if research {
		args = append(args, c.LoopResearchModel, c.LoopResearchTokens)
	}
	if shown {
		args = append(args, c.LoopToolsOffered, c.LoopToolsOfferedMin, c.LoopCatalogBytes, c.LoopSystemBytes)
	}
	return args
}

// aiCallsRowSelect / aiCallsRowScan — v0.10.807: liste ve nokta okuması
// cached_tokens'ı yalnız kolon varsa seçer (SQL kolon sayısı == Scan hedefi).
// v0.10.1463 — trace_id aynı kuralla (kendi bayrağı).
// v0.10.2297 — model_rounds / peak_input_tokens aynı kuralla (kendi bayrağı).
// v0.10.2318 — ttft_ms + döngü süre kolonları aynı kuralla (kendi bayrağı).
// v0.10.2321 — loop_gateway_retry aynı kuralla (kendi bayrağı).
// v0.10.2340 — loop_compacted_results aynı kuralla (kendi bayrağı).
// v0.10.2492 — modele gösterilen katalog / istem kolonları aynı kuralla (kendi bayrağı).
func aiCallsRowSelect(cached, traced, rounds, timing, retry, compact, research, shown bool) string {
	q := `SELECT id, toUnixTimestamp64Nano(created_at), surface, exchange_id, provider, model, base_url,
		       duration_ms, input_tokens, output_tokens, status, error_msg,
		       prompt_chars, response_chars, user_id, user_email,
		       prompt_sample, response_sample`
	if cached {
		q += `, cached_tokens`
	}
	if traced {
		q += `, trace_id`
	}
	if rounds {
		q += `, model_rounds, peak_input_tokens`
	}
	if timing {
		q += `, ` + aiCallsTimingSel
	}
	if retry {
		q += `, ` + aiCallsRetryCols
	}
	if compact {
		q += `, ` + aiCallsCompactCols
	}
	if research {
		q += `, ` + aiCallsResearchCols
	}
	if shown {
		q += `, ` + aiCallsShownCols
	}
	return q
}

func aiCallsRowScan(c *AICall, cached, traced, rounds, timing, retry, compact, research, shown bool) []any {
	dest := []any{
		&c.ID, &c.CreatedAt, &c.Surface, &c.ExchangeID, &c.Provider, &c.Model, &c.BaseURL,
		&c.DurationMs, &c.InputTokens, &c.OutputTokens, &c.Status, &c.ErrorMsg,
		&c.PromptChars, &c.ResponseChars, &c.UserID, &c.UserEmail,
		&c.PromptSample, &c.ResponseSample,
	}
	if cached {
		dest = append(dest, &c.CachedTokens)
	}
	if traced {
		dest = append(dest, &c.TraceID)
	}
	if rounds {
		dest = append(dest, &c.ModelRounds, &c.PeakInputTokens)
	}
	if timing {
		dest = append(dest, &c.TTFTMs, &c.LoopModelMs, &c.LoopToolMs, &c.LoopToolCalls, &c.LoopMaxRoundToolCalls)
	}
	if retry {
		dest = append(dest, &c.LoopGatewayRetry)
	}
	if compact {
		dest = append(dest, &c.LoopCompactedResults)
	}
	if research {
		dest = append(dest, &c.LoopResearchModel, &c.LoopResearchTokens)
	}
	if shown {
		dest = append(dest, &c.LoopToolsOffered, &c.LoopToolsOfferedMin, &c.LoopCatalogBytes, &c.LoopSystemBytes)
	}
	return dest
}

func (s *Store) InsertAICall(ctx context.Context, c AICall) error {
	if c.ID == "" {
		c.ID = randHex(12)
	}
	created := time.Now().UTC()
	if c.CreatedAt > 0 {
		created = time.Unix(0, c.CreatedAt).UTC()
	}
	if len(c.PromptSample) > SamplePromptCap {
		c.PromptSample = c.PromptSample[:SamplePromptCap]
	}
	if len(c.ResponseSample) > SamplePromptCap {
		c.ResponseSample = c.ResponseSample[:SamplePromptCap]
	}
	// v0.10.409 — tek dal, bayraklar yalnız kolon listesini seçer.
	ext, cached, traced, rounds, timing, retry := aiCallsExtended.Load(), aiCallsCachedCol.Load(), aiCallsTraceCol.Load(), aiCallsRoundsCol.Load(), aiCallsTimingCol.Load(), aiCallsRetryCol.Load()
	// v0.10.2340 — loop_compacted_results kendi bayrağıyla.
	compact, research := aiCallsCompactCol.Load(), aiCallsResearchCol.Load() // v0.10.2365 — araştırma kolonları kendi bayrağıyla
	shown := aiCallsShownCol.Load()                                          // v0.10.2492 — gösterilen katalog kolonları kendi bayrağıyla
	batch, err := s.conn.PrepareBatch(ctx, aiCallsInsertSQL(ext, cached, traced, rounds, timing, retry, compact, research, shown))
	if err != nil {
		return err
	}
	if err := batch.Append(aiCallsInsertArgs(c, created, ext, cached, traced, rounds, timing, retry, compact, research, shown)...); err != nil {
		return err
	}
	return batch.Send()
}

// ── v0.10.940 (değerlendirme paneli, K2) — kaynak ayrımı ─────────────────
//
// Settings › AI › Değerlendirme evalset vakalarını üretimle AYNI yoldan
// koşuyor (s.aiCall → recorder → ai_calls). Satırı ayıran tek şey yüzey
// öneki: "evalset-"+<EvalsetSurface> — CLI koşucusunun zaten kullandığı
// önek. Yeni kolon YOK: ai_calls INSERT'i iki boot probe'una bağlı
// (iki-boot sözleşmesi); bir `source` kolonu üçüncü bayrak ve küme kipinde
// bir boot boyunca etiketsiz satır demekti. Önek her satırda, geriye dönük.
//
// Sözleşme (ai_calls_source_test pinler): /ai ve bütçe agregatları
// VARSAYILAN üretimdir, evalset satırları DIŞARIDA — sıfır değer
// AICallSource("") üretim sayılır, unutulmuş bir parametre sayıları
// şişirmez, en kötü evalset'i gizler. AICallSourceEvalset YALNIZ evalset.
// Nokta/geri bildirim okumaları (GetAICall, AICallForEvalset, 👎 listeleri,
// KB adayları, exchange okumaları) süzülmez: kimliğiyle istenen satır
// kaynağından bağımsız bulunmalı.
const AICallEvalsetSurfacePrefix = "evalset-"

// AICallSource — /ai okuyucularının kaynak seçimi (HTTP ?source= aynası).
type AICallSource string

const (
	AICallSourceProduction AICallSource = "production"
	AICallSourceEvalset    AICallSource = "evalset"
)

// aiCallsSourceCond — SAF; kaynak süzgecinin TEK yazımı. startsWith (LIKE
// değil): önekteki '-' ve olası '_' LIKE joker sınıfına girmez, kaçış
// derdi yok. Önek derleme-zamanı sabiti → literal gömülür; bind'a
// çevrilmedi çünkü her çağıranın arg sırası (from, to, …) aynen kalsın.
// Tanınmayan her değer üretimdir (K2: evalset asla varsayılan olmaz).
func aiCallsSourceCond(src AICallSource) string {
	cond := "startsWith(surface, '" + AICallEvalsetSurfacePrefix + "')"
	if src == AICallSourceEvalset {
		return cond
	}
	return "NOT " + cond + " AND " + aiCallsNotTurnCond
}

// aiCallsNotTurnCond — v0.10.1153: CoSRE etkileşim satırları (yüzey
// "cosre-turn:…", ai_exchanges.go) model çağrısı DEĞİL; çağrı agregatlarına
// (KPI, seri, bütçe, çağrı listesi) girmez. Üretim koşulunun parçası ki tek
// kurucudan geçen her okuyucu onu kendiliğinden dışlasın (K2'nin aynı
// "tek yazım" gerekçesi). Evalset satırları bu önekle hiç başlamaz.
const aiCallsNotTurnCond = "NOT startsWith(surface, '" + aisurface.TurnPrefix + "')"

// aiCallsWindowWhere — v0.10.940: agregat okuyucuların ortak WHERE'i
// (pencere + kaynak). İki bind (from, to) — çağıranların arg listesi
// değişmedi; kaynak koşulu bind taşımaz.
func aiCallsWindowWhere(src AICallSource) string {
	return `WHERE created_at >= toDateTime64(?, 9, 'UTC')
		  AND created_at <  toDateTime64(?, 9, 'UTC')
		  AND ` + aiCallsSourceCond(src)
}

// ListAICalls returns recent calls filtered by surface/provider/
// status. Filters all optional — empty means "any". Caller-side
// pagination via since/limit; default 100 rows. Latest-first.
type ListAICallsParams struct {
	Surface  string
	Provider string
	Status   string
	From     time.Time // inclusive; zero = no lower bound
	To       time.Time // exclusive; zero = now()
	Limit    int
	// Source — v0.10.940 (K2): sıfır değer = üretim (evalset DIŞARIDA).
	Source AICallSource
}

// aiCallsListSQL — v0.10.940: ListAICalls'ın SAF kurucusu (kaynak pini
// ai_calls_source_test). Kaynak koşulu DAİMA eklenir, ?surface= süzgecine
// rağmen: üretim görünümünde açıkça surface=evalset-X istemek boş döner.
// Kaynak yüzeyden önce gelir — yoksa tek bir süzgeç üretim listesine
// evalset satırı sızdırırdı.
func aiCallsListSQL(p ListAICallsParams, cached, traced, rounds, timing, retry, compact, research, shown bool) (string, []any) {
	var wc whereClause
	if !p.From.IsZero() {
		wc.add("created_at >= toDateTime64(?, 9, 'UTC')", chDateTime64Arg(p.From))
	}
	wc.add("created_at < toDateTime64(?, 9, 'UTC')", chDateTime64Arg(p.To))
	wc.add(aiCallsSourceCond(p.Source))
	if p.Surface != "" {
		wc.add("surface = ?", p.Surface)
	}
	if p.Provider != "" {
		wc.add("provider = ?", p.Provider)
	}
	if p.Status != "" {
		wc.add("status = ?", p.Status)
	}
	q := aiCallsRowSelect(cached, traced, rounds, timing, retry, compact, research, shown) + `
		FROM ai_calls ` + wc.sql() + `
		ORDER BY created_at DESC
		LIMIT ?`
	return q, append(wc.args, p.Limit)
}

func (s *Store) ListAICalls(ctx context.Context, p ListAICallsParams) ([]AICall, error) {
	if p.Limit <= 0 || p.Limit > 1000 {
		p.Limit = 100
	}
	if p.To.IsZero() {
		p.To = time.Now().UTC()
	}
	cached, traced, rounds, timing, retry := aiCallsCachedCol.Load(), aiCallsTraceCol.Load(), aiCallsRoundsCol.Load(), aiCallsTimingCol.Load(), aiCallsRetryCol.Load() // v0.10.807; v0.10.1463; v0.10.2297; v0.10.2318; v0.10.2321
	// v0.10.2340 — loop_compacted_results kendi bayrağıyla.
	compact, research := aiCallsCompactCol.Load(), aiCallsResearchCol.Load() // v0.10.2365
	shown := aiCallsShownCol.Load()                                          // v0.10.2492
	q, args := aiCallsListSQL(p, cached, traced, rounds, timing, retry, compact, research, shown)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AICall, 0, p.Limit)
	for rows.Next() {
		var c AICall
		if err := rows.Scan(aiCallsRowScan(&c, cached, traced, rounds, timing, retry, compact, research, shown)...); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetAICall fetches one row by id — drives the drill-in panel
// where the operator inspects prompt/response in full.
func (s *Store) GetAICall(ctx context.Context, id string) (*AICall, error) {
	if id == "" {
		return nil, nil
	}
	cached, traced, rounds, timing, retry := aiCallsCachedCol.Load(), aiCallsTraceCol.Load(), aiCallsRoundsCol.Load(), aiCallsTimingCol.Load(), aiCallsRetryCol.Load() // v0.10.807; v0.10.1463; v0.10.2297; v0.10.2318; v0.10.2321
	// v0.10.2340 — loop_compacted_results kendi bayrağıyla.
	compact, research := aiCallsCompactCol.Load(), aiCallsResearchCol.Load() // v0.10.2365
	shown := aiCallsShownCol.Load()                                          // v0.10.2492
	row := s.conn.QueryRow(ctx, aiCallsRowSelect(cached, traced, rounds, timing, retry, compact, research, shown)+`
		FROM ai_calls
		WHERE id = ? LIMIT 1`, id)
	var c AICall
	if err := row.Scan(aiCallsRowScan(&c, cached, traced, rounds, timing, retry, compact, research, shown)...); err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

// AIStats is the aggregate summary surfaced on the /ai overview
// cards. Computed in one ClickHouse query over the requested
// window so the page loads with KPIs visible before the table
// data streams in.
type AIStats struct {
	TotalCalls    uint64           `json:"totalCalls"`
	OkCalls       uint64           `json:"okCalls"`
	ErrorCalls    uint64           `json:"errorCalls"`
	ErrorRate     float64          `json:"errorRate"` // 0..1
	AvgDurationMs float64          `json:"avgDurationMs"`
	P50DurationMs float64          `json:"p50DurationMs"`
	P99DurationMs float64          `json:"p99DurationMs"`
	InputTokens   uint64           `json:"inputTokens"`
	OutputTokens  uint64           `json:"outputTokens"`
	DistinctUsers uint64           `json:"distinctUsers"`
	BySurface     []AISurfaceStat  `json:"bySurface"`
	ByProvider    []AIProviderStat `json:"byProvider"`
	// v0.10.409 — hata sınıfı kırılımı ve ortalama ilk-token gecikmesi;
	// yalnız genişletilmiş kolonlar varken dolar (AICallsExtended).
	ByErrorClass []AIErrorClassStat `json:"byErrorClass,omitempty"`
	AvgTTFTMs    float64            `json:"avgTtftMs,omitempty"`
	// v0.10.421 (E6) — kalkan isabeti: en az bir uydurma ad taşıyan çağrı
	// sayısı ve toplam ad sayısı (yalnız genişletilmiş kolonlar varken).
	ShieldHitCalls uint64 `json:"shieldHitCalls,omitempty"`
	ShieldHits     uint64 `json:"shieldHits,omitempty"`
	Extended       bool   `json:"extended"`
	// v0.10.807 — önek önbelleğinden okunan giriş token toplamı (yalnız
	// cached_tokens kolonu varken; CachedCol=false → alan yok).
	CachedTokens uint64 `json:"cachedTokens,omitempty"`
	CachedCol    bool   `json:"cachedCol,omitempty"`
}

type AISurfaceStat struct {
	Surface   string  `json:"surface"`
	Calls     uint64  `json:"calls"`
	ErrorRate float64 `json:"errorRate"`
	AvgMs     float64 `json:"avgMs"`
	// v0.8.399 — operator thumbs up/down quality signal, merged in
	// from ai_feedback (latest verdict per exchange wins). Zero
	// FeedbackCount = no ratings in the window; ThumbsUpRate is only
	// meaningful when FeedbackCount > 0 (omitempty on both keeps the
	// old payload shape for unrated surfaces).
	FeedbackCount uint64  `json:"feedbackCount,omitempty"`
	ThumbsUpRate  float64 `json:"thumbsUpRate,omitempty"` // 0..1 over rated exchanges
}

// AIErrorClassStat — v0.10.409: hata sınıfı kırılımı (kolon varken).
type AIErrorClassStat struct {
	Class string `json:"class"`
	Calls uint64 `json:"calls"`
}

type AIProviderStat struct {
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Calls        uint64 `json:"calls"`
	InputTokens  uint64 `json:"inputTokens"`
	OutputTokens uint64 `json:"outputTokens"`
	CachedTokens uint64 `json:"cachedTokens,omitempty"` // v0.10.807
	// v0.10.400 (CoSRE denetimi O5/E3) — model başına kalite: iki profil
	// (yerel + bulut) yan yana koşarken "hangisi yavaş, hangisi hata
	// veriyor" sorusu bu üç alandan okunur.
	Errors uint64  `json:"errors"`
	AvgMs  float64 `json:"avgMs"`
	P95Ms  float64 `json:"p95Ms"`
}

// newAIStats — v0.10.811 (operatör hatası, prod): pencerede hiç AI çağrısı
// yokken BySurface/ByProvider nil kalıyor, JSON `null` dönüyordu → /ai
// sayfası "byProvider is not iterable" ile hata sınırına düşüyordu. Dilimler
// boş-ama-nil-değil başlar; tel şekli daima dizi.
func newAIStats() AIStats {
	return AIStats{BySurface: []AISurfaceStat{}, ByProvider: []AIProviderStat{}}
}

// aiStatsSQL — v0.10.940 (K2): ComputeAIStats'in sekiz alt sorgusu TEK
// kurucuda. Önceden her biri kendi WHERE'ini elle yazıyordu; kaynak süzgeci
// sekiz yere ayrı ayrı eklenseydi biri unutulur ve o KPI (ör. kalkan
// isabeti) üretim sayısına evalset'i sessizce karıştırırdı. Test tüm
// alanları reflect ile gezer — yeni alt sorgu eklenirse süzgeçsiz kalamaz.
// Her sorgu tam iki bind taşır (from, to); çağıran arg listesi değişmedi.
type aiStatsSQL struct {
	Totals        string
	BySurface     string
	ByProvider    string
	ErrorClass    string
	TTFT          string
	Shield        string
	CachedSum     string
	CachedByModel string
}

func aiStatsQueries(src AICallSource) aiStatsSQL {
	w := aiCallsWindowWhere(src)
	return aiStatsSQL{
		Totals: `
		SELECT
			toUInt64(count()),
			toUInt64(countIf(status = 'ok')),
			toUInt64(countIf(status = 'error')),
			coalesce(toFloat64(avg(duration_ms)), 0),
			coalesce(toFloat64(quantile(0.5)(toFloat64(duration_ms))), 0),
			coalesce(toFloat64(quantile(0.99)(toFloat64(duration_ms))), 0),
			toUInt64(sum(input_tokens)),
			toUInt64(sum(output_tokens)),
			toUInt64(uniqExact(user_id))
		FROM ai_calls
		` + w,
		// v0.10.940 — LIMIT 20 kırılımı: evalset'in 12 "evalset-*" yüzeyi
		// üretim görünümünde ilk 20'ye giremez (süzgeç GROUP BY'dan önce).
		BySurface: `
		SELECT surface,
		       toUInt64(count()),
		       coalesce(toFloat64(countIf(status = 'error')) / nullIf(count(), 0), 0),
		       coalesce(toFloat64(avg(duration_ms)), 0)
		FROM ai_calls
		` + w + `
		GROUP BY surface
		ORDER BY count() DESC
		LIMIT 20`,
		ByProvider: `
		SELECT provider, model,
		       toUInt64(count()),
		       toUInt64(sum(input_tokens)),
		       toUInt64(sum(output_tokens)),
		       toUInt64(countIf(status = 'error')),
		       toFloat64(avg(duration_ms)),
		       toFloat64(quantile(0.95)(duration_ms))
		FROM ai_calls
		` + w + `
		GROUP BY provider, model
		ORDER BY count() DESC
		LIMIT 20`,
		ErrorClass: `
			SELECT error_class, toUInt64(count())
			FROM ai_calls
			` + w + `
			  AND status = 'error'
			GROUP BY error_class ORDER BY count() DESC LIMIT 12`,
		TTFT: `
			SELECT ifNotFinite(toFloat64(avgIf(ttft_ms, ttft_ms > 0)), 0)
			FROM ai_calls
			` + w,
		Shield: `
			SELECT toUInt64(countIf(shield_hits > 0)), toUInt64(sum(shield_hits))
			FROM ai_calls
			` + w,
		CachedSum: `
			SELECT toUInt64(sum(cached_tokens))
			FROM ai_calls
			` + w,
		CachedByModel: `
			SELECT provider, model, toUInt64(sum(cached_tokens))
			FROM ai_calls
			` + w + `
			GROUP BY provider, model`,
	}
}

// ComputeAIStats does the aggregate query for the overview cards.
// Window-bounded (from..to) so we never scan beyond the TTL.
// v0.10.940 — src: üretim (varsayılan, evalset DIŞARIDA) ya da yalnız
// evalset; sekiz alt sorgunun hepsi aynı kaynağı okur (aiStatsQueries).
func (s *Store) ComputeAIStats(ctx context.Context, from, to time.Time, src AICallSource) (*AIStats, error) {
	if to.IsZero() {
		to = time.Now().UTC()
	}
	if from.IsZero() {
		from = to.Add(-24 * time.Hour)
	}
	qs := aiStatsQueries(src)
	row := s.conn.QueryRow(ctx, qs.Totals,
		chDateTime64Arg(from), chDateTime64Arg(to))
	st := newAIStats() // v0.10.811 — kırılımlar boşken [] (null değil)
	if err := row.Scan(&st.TotalCalls, &st.OkCalls, &st.ErrorCalls,
		&st.AvgDurationMs, &st.P50DurationMs, &st.P99DurationMs,
		&st.InputTokens, &st.OutputTokens, &st.DistinctUsers); err != nil {
		return nil, err
	}
	if st.TotalCalls > 0 {
		st.ErrorRate = float64(st.ErrorCalls) / float64(st.TotalCalls)
	}

	// Per-surface breakdown — operator wants "which Explain button
	// gets the most clicks / has the highest error rate".
	sRows, err := s.conn.Query(ctx, qs.BySurface,
		chDateTime64Arg(from), chDateTime64Arg(to))
	if err != nil {
		return nil, err
	}
	for sRows.Next() {
		var row AISurfaceStat
		if err := sRows.Scan(&row.Surface, &row.Calls, &row.ErrorRate, &row.AvgMs); err != nil {
			sRows.Close()
			return nil, err
		}
		st.BySurface = append(st.BySurface, row)
	}
	sRows.Close()
	if err := sRows.Err(); err != nil {
		return nil, err
	}

	// v0.8.399 — thumbs up/down quality per surface, JOIN-free: one
	// small second read over the tiny ai_feedback state table (FINAL
	// so the latest verdict per exchange wins), merged into the
	// surface rows in Go. Surfaces with feedback but no calls in the
	// window are deliberately dropped — the /ai table is call-driven.
	// v0.10.940 — ai_feedback kaynak süzgeci İSTEMEZ: birleşme yüzey
	// adıyla ve "evalset-*" adları üretim satırlarıyla hiç eşleşmez.
	fb, err := s.aiFeedbackBySurface(ctx, from, to)
	if err != nil {
		return nil, err
	}
	for i := range st.BySurface {
		if agg, ok := fb[st.BySurface[i].Surface]; ok && agg.Total > 0 {
			st.BySurface[i].FeedbackCount = agg.Total
			st.BySurface[i].ThumbsUpRate = float64(agg.Up) / float64(agg.Total)
		}
	}

	pRows, err := s.conn.Query(ctx, qs.ByProvider,
		chDateTime64Arg(from), chDateTime64Arg(to))
	if err != nil {
		return nil, err
	}
	for pRows.Next() {
		var row AIProviderStat
		if err := pRows.Scan(&row.Provider, &row.Model, &row.Calls,
			&row.InputTokens, &row.OutputTokens, &row.Errors, &row.AvgMs, &row.P95Ms); err != nil {
			pRows.Close()
			return nil, err
		}
		st.ByProvider = append(st.ByProvider, row)
	}
	pRows.Close()
	if err := pRows.Err(); err != nil {
		return nil, err
	}
	// v0.10.409 — hata sınıfı + TTFT (kolonlar varsa).
	if aiCallsExtended.Load() {
		st.Extended = true
		eRows, err := s.conn.Query(ctx, qs.ErrorClass,
			chDateTime64Arg(from), chDateTime64Arg(to))
		if err != nil {
			log.Printf("[ai_calls] hata sınıfı kırılımı okunamadı: %v", err)
		} else {
			for eRows.Next() {
				var row AIErrorClassStat
				if err := eRows.Scan(&row.Class, &row.Calls); err == nil {
					if row.Class == "" {
						row.Class = "unclassified"
					}
					st.ByErrorClass = append(st.ByErrorClass, row)
				}
			}
			eRows.Close()
			LogCutRows("ai_calls hata sınıfı kırılımı", eRows.Err())
		}
		var ttft float64
		if err := s.conn.QueryRow(ctx, qs.TTFT,
			chDateTime64Arg(from), chDateTime64Arg(to)).Scan(&ttft); err == nil {
			st.AvgTTFTMs = ttft
		}
		// v0.10.421 (E6) — kalkan isabeti.
		if err := s.conn.QueryRow(ctx, qs.Shield,
			chDateTime64Arg(from), chDateTime64Arg(to)).Scan(&st.ShieldHitCalls, &st.ShieldHits); err != nil {
			log.Printf("[ai_calls] kalkan isabeti okunamadı: %v", err)
		}
	}
	// v0.10.807 — önek önbelleği toplamı + model başına (kolon varsa).
	if aiCallsCachedCol.Load() {
		st.CachedCol = true
		if err := s.conn.QueryRow(ctx, qs.CachedSum,
			chDateTime64Arg(from), chDateTime64Arg(to)).Scan(&st.CachedTokens); err != nil {
			log.Printf("[ai_calls] cached_tokens toplamı okunamadı: %v", err)
		}
		cRows, err := s.conn.Query(ctx, qs.CachedByModel,
			chDateTime64Arg(from), chDateTime64Arg(to))
		if err != nil {
			log.Printf("[ai_calls] model başına cached_tokens okunamadı: %v", err)
		} else {
			byKey := map[string]uint64{}
			for cRows.Next() {
				var prov, model string
				var n uint64
				if err := cRows.Scan(&prov, &model, &n); err == nil {
					byKey[prov+"\x00"+model] = n
				}
			}
			cRows.Close()
			LogCutRows("ai_calls model başına cached_tokens", cRows.Err())
			for i := range st.ByProvider {
				st.ByProvider[i].CachedTokens = byKey[st.ByProvider[i].Provider+"\x00"+st.ByProvider[i].Model]
			}
		}
	}
	return &st, nil
}

// AICallsTimeseries is one bucket of the volume-by-time chart.
// Granularity is determined client-side based on window length;
// for v1 we default to 5-minute buckets and let the renderer
// re-bin if it wants coarser resolution.
type AICallsTimePoint struct {
	Time         int64   `json:"time"` // unix ns, bucket start
	Calls        uint64  `json:"calls"`
	Errors       uint64  `json:"errors"`
	AvgMs        float64 `json:"avgMs"`
	InputTokens  uint64  `json:"inputTokens"`
	OutputTokens uint64  `json:"outputTokens"`
}

// aiCallsTimeseriesSQL — v0.10.940: AICallsTimeseries'in SAF kurucusu
// (kaynak pini). bucketSec önceki gibi Sprintf'le girer (int, çağıran
// sınırlı); pencere bind'la, kaynak aiCallsWindowWhere'den.
func aiCallsTimeseriesSQL(bucketSec int, src AICallSource) string {
	return fmt.Sprintf(`
		SELECT toStartOfInterval(created_at, INTERVAL %d second) AS bucket,
		       toUInt64(count()) AS calls,
		       toUInt64(countIf(status = 'error')) AS errors,
		       coalesce(toFloat64(avg(duration_ms)), 0) AS avg_ms,
		       toUInt64(sum(input_tokens)) AS in_tok,
		       toUInt64(sum(output_tokens)) AS out_tok
		FROM ai_calls
		%s
		GROUP BY bucket
		ORDER BY bucket`, bucketSec, aiCallsWindowWhere(src))
}

// v0.10.940 — src: ComputeAIStats ile aynı kaynak sözleşmesi (grafik ve
// KPI kartları aynı popülasyonu çizer).
func (s *Store) AICallsTimeseries(ctx context.Context, from, to time.Time, bucketSec int, src AICallSource) ([]AICallsTimePoint, error) {
	if to.IsZero() {
		to = time.Now().UTC()
	}
	if from.IsZero() {
		from = to.Add(-24 * time.Hour)
	}
	if bucketSec <= 0 {
		bucketSec = 300
	}
	rows, err := s.conn.Query(ctx, aiCallsTimeseriesSQL(bucketSec, src),
		chDateTime64Arg(from), chDateTime64Arg(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AICallsTimePoint
	for rows.Next() {
		var bucket time.Time
		var p AICallsTimePoint
		if err := rows.Scan(&bucket, &p.Calls, &p.Errors, &p.AvgMs,
			&p.InputTokens, &p.OutputTokens); err != nil {
			return nil, err
		}
		p.Time = bucket.UnixNano()
		out = append(out, p)
	}
	return out, rows.Err()
}

func boolU8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// AICallEvalRow — v0.10.423 (CoSRE denetimi E5): bir 👎 satırının evalset
// vakasına dönüşmesi için KAYNAKTAN okunan çağrı. Genişletilmiş kolonlar
// (prompt_version/profile_id/error_class) yalnız probe gördüyse okunur —
// iki-boot sözleşmesi (küme kipinde ilk boot'ta kolon yok).
type AICallEvalRow struct {
	Surface       string
	Provider      string
	Model         string
	CreatedAt     time.Time
	PromptChars   uint32
	ResponseChars uint32
	Prompt        string
	Response      string
	PromptVersion string
	ProfileID     string
	ErrorClass    string
}

// aiCallEvalSelect — saf: kolon listesi bayrağa göre (ai_calls_insert_test kardeşi).
func aiCallEvalSelect(extended bool) string {
	cols := "surface, provider, model, created_at, prompt_chars, response_chars, prompt_sample, response_sample"
	if extended {
		cols += ", prompt_version, profile_id, error_class"
	}
	return "SELECT " + cols + " FROM ai_calls WHERE exchange_id = ? ORDER BY created_at DESC LIMIT 1 SETTINGS max_execution_time = 5"
}

// AICallForEvalset — exchange kimliğiyle nokta okuma; yoksa nil, nil.
func (s *Store) AICallForEvalset(ctx context.Context, exchangeID string) (*AICallEvalRow, error) {
	if exchangeID == "" {
		return nil, nil
	}
	ext := aiCallsExtended.Load()
	rows, err := s.conn.Query(ctx, aiCallEvalSelect(ext), exchangeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var r AICallEvalRow
	dest := []any{&r.Surface, &r.Provider, &r.Model, &r.CreatedAt, &r.PromptChars, &r.ResponseChars, &r.Prompt, &r.Response}
	if ext {
		dest = append(dest, &r.PromptVersion, &r.ProfileID, &r.ErrorClass)
	}
	if err := rows.Scan(dest...); err != nil {
		return nil, err
	}
	return &r, nil
}
