package chstore

// trace_detail_partial.go — v0.10.2544 (operator-reported, prod 2026-12-04):
// çok büyük trace KISMİ açılır.
//
// Belirti: bir toplu iş servisinin tek trace'i ~814 bin span, ~2 saat.
// Traces listesi satırı MV'den çiziyor; trace sayfası "Failed to load
// trace". getTraceIn GENİŞ kolon kümesini (traceSpanCols: attr/res
// dizileri + events) `ORDER BY time LIMIT 50000` ile okuyor: ClickHouse
// sıralama için geniş kolonları trace'in BÜTÜN satırlarından açmak
// zorunda (24.x'te LIMIT 50000 için tembel materyalizasyon yok) —
// 20 sn tavanı (kod 159) ya da bellek (kod 241). Geçse bile 50 bin
// öznitelikli span'in JSON gövdesi ve tarayıcı çizimi ayrı risk.
//
// Çözüm (Elastic APM'in trace başına 5000 span tavanının emsali):
//  1. Toplam ÖNCE — trace_summary_5m'den, trace penceresiyle sınırlı
//     (traceTotalsSQL; yeni MV yok).
//  2. Toplam > TraceFullReadMax → kısmi kip. Tam okuma zaman aşımı /
//     bellek hatası verirse de kısmi kipe düşülür.
//  3. Kısmi kip DAR okur (span_id, parent_id, time, status_code):
//     zamana göre ilk N + kök/hata adayları; geniş kolonlar yalnız seçilen
//     span'ler için, üst sınır N'inci span'in zamanına çekilerek okunur.
//
// ≤ TraceFullReadMax trace'te spans sorgusu getTraceIn'in AYNI metnidir
// (bayt pini trace_detail_partial_test.go); yalnız önündeki MV sayım probu yeni.

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/servertiming"
)

// Kısmi kip sabitleri — TEK yer.
const (
	// TraceFullReadMax — getTraceIn'in mevcut LIMIT'i. Toplamı bunu AŞAN
	// trace tam okunmaz (okunsa bile kesik olurdu; bugünkü davranış bu
	// tavanın altında bayt aynı kalır).
	TraceFullReadMax = 50000
	// TracePartialFirstN — zamana göre ilk N span. 5000: Elastic APM'in
	// trace başına span tavanı (operatörün bildiği sınır); öznitelikli
	// gövde ~birkaç MB, şelale sanallaştırılmış çizimde akıcı.
	TracePartialFirstN = 5000
	// TracePartialMaxErrors — ilk N'in DIŞINDAKİ hata span'i tavanı.
	// Batch trace'te hata sonda olabilir; 500 hata sorunun kalıbını
	// göstermeye yeter, gövdeyi %10'dan fazla büyütmez.
	TracePartialMaxErrors = 500
	// TracePartialMaxRoots — ilk N'in dışındaki kök (parent_id boş)
	// span tavanı. Normal trace'in tek kökü ilk N'dedir; çok köklü
	// (kırık bağlam) trace'te sınırsız kalmasın.
	TracePartialMaxRoots = 20
)

// Server-Timing / log adım adları (v0.10.2546). Trace ucu ayrıca
// "analysis" ve "json" ekler (internal/api).
const (
	TraceTimingWindow = "window" // pencere araması (trace_id_ts / trace_summary_5m kademesi)
	TraceTimingTotals = "totals" // MV toplam probu
	TraceTimingFull   = "full"   // tam okuma (≤ 50.000 span ya da düşen deneme)
	TraceTimingNarrow = "narrow" // kısmi kip: iki dar okuma
	TraceTimingWide   = "wide"   // kısmi kip: iki geniş okuma
)

// withTraceTimer — bağlamda kaydedici yoksa (CoSRE açıklama, MCP) yerel bir
// kaydedici bağlar: kısmi trace'in log satırı adım sürelerini her yoldan taşır.
func withTraceTimer(ctx context.Context) context.Context {
	if servertiming.From(ctx) != nil {
		return ctx
	}
	ctx, _ = servertiming.With(ctx)
	return ctx
}

// Kısmi kip nedenleri (yanıt `partial.reason`; FE metni seçer).
const (
	TracePartialTooLarge    = "too_large"    // MV toplamı > TraceFullReadMax
	TracePartialTimeout     = "read_timeout" // tam okuma zaman aşımı
	TracePartialMemory      = "read_memory"  // tam okuma bellek sınırı (kod 241)
	TracePartialReadFailed  = "read_failed"  // tam okuma başka bir hatayla düştü
	TracePartialTrimmedRead = "trimmed"      // okunduktan SONRA kırpıldı (Tempo / tüm replikalar)
)

// TraceTotals — trace'in toplamları TOPLU kaynaktan (trace_summary_5m);
// kırpılmış span kümesinden HESAPLANMAZ.
type TraceTotals struct {
	Spans      uint64  `json:"spans"`
	Errors     uint64  `json:"errors"`
	StartNs    int64   `json:"startNs"`
	EndNs      int64   `json:"endNs"`
	DurationMs float64 `json:"durationMs"`
}

// TraceDetailPartial — yanıtın `partial` alanı. Total = 0 → toplam bilinmiyor
// (MV probu başarısız; kısmi kip zaman aşımından geldi).
type TraceDetailPartial struct {
	Total       uint64       `json:"total"`
	Shown       int          `json:"shown"`
	ErrorsShown int          `json:"errorsShown"`
	Reason      string       `json:"reason"`
	FirstN      int          `json:"firstN"`
	Totals      *TraceTotals `json:"totals,omitempty"`
	// Page — v0.10.2548: gösterilen dilimin sırası / aralığı ve gezinme
	// imleçleri (trace_nav.go). Tempo kırpmasında yok (gezinme CH'den).
	Page *TracePage `json:"page,omitempty"`
}

// TraceRead — span'ler + (kısmiyse) künye.
type TraceRead struct {
	Spans   []SpanRow
	Partial *TraceDetailPartial
}

// TraceNeedsPartial — SAF eşik kararı: toplam tam okuma tavanını aşıyor mu.
func TraceNeedsPartial(total uint64) bool { return total > uint64(traceLim.FullMax) }

// tracePartialReasonFor — SAF: tam okuma hatasından kısmi kip nedeni.
// Operatör kanıtı (prod, 2026-12-04): istek ~2 sn'de düşüyor — 20 sn
// tavanı değil, büyük olasılıkla geniş kolonlu sıralamanın bellek sınırı
// (kod 241). Her hata kısmi kipe düşer (kısmi okuma da düşerse ÖZGÜN
// hata döner); neden log + yanıt için sınıflanır.
func tracePartialReasonFor(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "code: 241") || strings.Contains(msg, "memory limit exceeded"):
		return TracePartialMemory
	case isResourceExhaustion(err):
		return TracePartialTimeout
	}
	return TracePartialReadFailed
}

// tracePartialReasonLabel — SAF: log satırının Türkçe sınıfı.
func tracePartialReasonLabel(reason string) string {
	switch reason {
	case TracePartialMemory:
		return "bellek"
	case TracePartialTimeout:
		return "zaman aşımı"
	}
	return "diğer"
}

// ── sorgular ────────────────────────────────────────────────────────────

// traceTotalsSQL — trace_summary_5m'den toplam; time_bucket İKİ UÇLU
// (pencere TraceWindow'dan), GROUP'suz (ıskada span 0).
const traceTotalsSQL = `
		SELECT countMerge(span_count_state), countMerge(error_count_state),
		       toUnixTimestamp64Nano(minMerge(trace_start_state)), toInt64(maxMerge(trace_end_state))
		FROM trace_summary_5m
		WHERE trace_id = ? AND time_bucket >= toDateTime(?, 'UTC') AND time_bucket <= toDateTime(?, 'UTC')
		SETTINGS max_execution_time = 3`

// traceNarrowCols — DAR okuma kolonları: geniş dizi / events YOK.
const traceNarrowCols = `span_id, parent_id, time, status_code`

// traceSource — kısmi okumanın FROM ifadesi + ek SETTINGS (tüm-replika
// yolu clusterAllReplicas + skip_unavailable_shards).
type traceSource struct {
	from     string
	settings string // ", skip_unavailable_shards = 1" gibi; boş = yok
}

// spansSource — `spans` + açık bellek tavanı (query_memory.go kalıbı:
// sunucu tavanına oranlı; prob yoksa sürücü varsayılanı).
func (s *Store) spansSource() traceSource {
	return traceSource{from: "spans", settings: ", " + s.queryMemSetting(defaultQueryMemory)}
}

// traceNarrowFirstSQL — zamana göre ilk N, DAR. Sıralama yalnız 4 dar
// kolonu taşır; N'inci satırın zamanı geniş okumanın üst sınırı olur.
func traceNarrowFirstSQL(src traceSource) string {
	return `SELECT ` + traceNarrowCols + `
		FROM ` + src.from + `
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		ORDER BY time ASC
		LIMIT ` + fmt.Sprint(traceLim.N) + `
		SETTINGS max_execution_time = 10` + src.settings
}

// traceNarrowExtraSQL — kök + hata adayları, DAR; kökler önce. LIMIT
// ilk N'in içine düşecek adaylar için pay bırakır (kök/hata ilk N'de de
// olabilir; seçim onları tekrar saymaz).
func traceNarrowExtraSQL(src traceSource) string {
	return `SELECT ` + traceNarrowCols + `
		FROM ` + src.from + `
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND (parent_id = '' OR status_code = 'error')
		ORDER BY parent_id != '' ASC, time ASC
		LIMIT ` + fmt.Sprint(traceNarrowExtraLimit()) + `
		SETTINGS max_execution_time = 10` + src.settings
}

// traceNarrowExtraLimit — ilk N'deki aday payı + iki tavan.
func traceNarrowExtraLimit() int { return traceLim.N + TracePartialMaxErrors + TracePartialMaxRoots }

// traceWideFirstSQL — geniş kolonlar, üst sınır N'inci span'in zamanı:
// koşul ~N satıra iner, geniş kolonlar 800 bin satırdan açılmaz.
func traceWideFirstSQL(src traceSource) string {
	return `SELECT ` + traceSpanCols + `
		FROM ` + src.from + `
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		ORDER BY time ASC
		LIMIT ` + fmt.Sprint(traceLim.N) + `
		SETTINGS max_execution_time = 20` + src.settings
}

// traceWideExtraSQL — geniş kolonlar yalnız seçilen kök/hata span'leri
// için (açık span_id listesi, alt sorgu değil); zaman sınırı adayların
// kendi [min, max] aralığı.
func traceWideExtraSQL(src traceSource) string {
	return `SELECT ` + traceSpanCols + `
		FROM ` + src.from + `
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND span_id IN (?)
		ORDER BY time ASC
		LIMIT ` + fmt.Sprint(TracePartialMaxErrors+TracePartialMaxRoots) + `
		SETTINGS max_execution_time = 20` + src.settings
}

// SAAT DİLİMİ (v0.10.2545, operator-reported): zaman sınırları metin olarak
// bağlanır (chDateTime64Arg / chDateTimeArg, UTC biçimli). spans.time
// `DateTime64(9)` ve trace_summary_5m.time_bucket `DateTime` saat dilimsiz
// tanımlı; çıplak metin sabiti SUNUCUNUN saat dilimiyle yorumlanır. Sunucu
// UTC değilse pencere saat farkı kadar kayar ve okuma 0 satır döner (v0.10.2544
// prod'da kısmi trace'i "bulunamadı" gösterdi). Bu yüzden her sınır açık
// `toDateTime64(?, 9, 'UTC')` / `toDateTime(?, 'UTC')` ile sarılır (chtime.go
// sözleşmesi: chDateTime64Arg yalnız bu sarmalayıcının argümanıdır).

// ── saf seçim ───────────────────────────────────────────────────────────

// partialCand — dar okumanın satırı.
type partialCand struct {
	SpanID   string
	ParentID string
	TimeNs   int64
	Error    bool
}

// partialSelection — seçimin sonucu.
type partialSelection struct {
	First    []partialCand // zamana göre ilk N (sıralı)
	Extra    []partialCand // ilk N dışındaki kökler + hatalar (zamana göre sıralı, tekil)
	CutoffNs int64         // First'ün son zamanı (0 = First boş)
}

// selectPartial — SAF kural: kök(ler) + zamana göre ilk N + ilk N dışında
// en çok maxErr hata span'i (ve en çok maxRoots kök). Yineleme yok
// (span_id tekil), Extra zamana göre sıralı. first sırasız gelebilir
// (Tempo kırpması tüm listeyi verir); extra kökler + hatalar karışık.
func selectPartial(first, extra []partialCand, n, maxErr, maxRoots int) partialSelection {
	f := append([]partialCand(nil), first...)
	sort.SliceStable(f, func(a, b int) bool { return f[a].TimeNs < f[b].TimeNs })
	seen := make(map[string]struct{}, len(f))
	kept := f[:0:0]
	for _, c := range f {
		if len(kept) >= n {
			break
		}
		if c.SpanID != "" {
			if _, dup := seen[c.SpanID]; dup {
				continue
			}
			seen[c.SpanID] = struct{}{}
		}
		kept = append(kept, c)
	}
	var out partialSelection
	out.First = kept
	if len(kept) > 0 {
		out.CutoffNs = kept[len(kept)-1].TimeNs
	}
	ex := append([]partialCand(nil), extra...)
	sort.SliceStable(ex, func(a, b int) bool { return ex[a].TimeNs < ex[b].TimeNs })
	roots, errs := 0, 0
	for _, c := range ex {
		if c.SpanID == "" {
			continue
		}
		if _, dup := seen[c.SpanID]; dup {
			continue
		}
		switch {
		case c.ParentID == "" && roots < maxRoots:
			roots++
		case c.Error && errs < maxErr:
			errs++
		default:
			continue
		}
		seen[c.SpanID] = struct{}{}
		out.Extra = append(out.Extra, c)
	}
	return out
}

// countErrorSpans — SAF.
func countErrorSpans(spans []SpanRow) int {
	n := 0
	for i := range spans {
		if spans[i].StatusCode == "error" {
			n++
		}
	}
	return n
}

// mergePartialSpans — SAF: iki geniş okumanın birleşimi, span_id tekil,
// zamana göre sıralı.
func mergePartialSpans(first, extra []SpanRow) []SpanRow {
	out := make([]SpanRow, 0, len(first)+len(extra))
	seen := make(map[string]struct{}, len(first)+len(extra))
	for _, part := range [][]SpanRow{first, extra} {
		for _, sp := range part {
			if sp.SpanID != "" {
				if _, dup := seen[sp.SpanID]; dup {
					continue
				}
				seen[sp.SpanID] = struct{}{}
			}
			out = append(out, sp)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].StartTime < out[b].StartTime })
	return out
}

// TrimTraceSpans — SAF: okunduktan SONRA kırpma (Tempo / tüm-replika yolu
// tam listeyi getirdiğinde). len ≤ TraceFullReadMax → aynen, nil künye.
// Toplam = okunan liste (o kaynakta toplu kaynak budur).
func TrimTraceSpans(spans []SpanRow) ([]SpanRow, *TraceDetailPartial) {
	if len(spans) <= traceLim.FullMax {
		return spans, nil
	}
	cands := make([]partialCand, len(spans))
	byID := make(map[string]int, len(spans))
	var errTotal uint64
	var lo, hi int64
	for i := range spans {
		sp := &spans[i]
		cands[i] = partialCand{SpanID: sp.SpanID, ParentID: sp.ParentSpanID, TimeNs: sp.StartTime, Error: sp.StatusCode == "error"}
		if sp.SpanID != "" {
			if _, dup := byID[sp.SpanID]; !dup {
				byID[sp.SpanID] = i
			}
		}
		if cands[i].Error {
			errTotal++
		}
		if lo == 0 || (sp.StartTime > 0 && sp.StartTime < lo) {
			lo = sp.StartTime
		}
		if sp.EndTime > hi {
			hi = sp.EndTime
		}
	}
	sel := selectPartial(cands, cands, traceLim.N, TracePartialMaxErrors, TracePartialMaxRoots)
	pick := func(cs []partialCand) []SpanRow {
		out := make([]SpanRow, 0, len(cs))
		for _, c := range cs {
			if i, ok := byID[c.SpanID]; ok {
				out = append(out, spans[i])
			}
		}
		return out
	}
	out := mergePartialSpans(pick(sel.First), pick(sel.Extra))
	tot := &TraceTotals{Spans: uint64(len(spans)), Errors: errTotal, StartNs: lo, EndNs: hi}
	if hi > lo {
		tot.DurationMs = float64(hi-lo) / 1e6
	}
	return out, &TraceDetailPartial{
		Total: uint64(len(spans)), Shown: len(out), ErrorsShown: countErrorSpans(out),
		Reason: TracePartialTrimmedRead, FirstN: traceLim.N, Totals: tot,
	}
}

// ── orkestrasyon ────────────────────────────────────────────────────────

// traceReadDeps — okumanın üç adımı; prod'da Store, testte sahte okuyucu.
type traceReadDeps struct {
	Totals  func(ctx context.Context, id string, lo, hi time.Time) (TraceTotals, bool)
	Full    func(ctx context.Context, id string, lo, hi time.Time, bounded bool) ([]SpanRow, error)
	Partial func(ctx context.Context, id string, lo, hi time.Time) ([]SpanRow, *TracePage, error)
}

// readTraceWith — SAF orkestrasyon (okuyucular enjekte):
//   - pencere biliniyorsa toplam MV'den; > TraceFullReadMax → kısmi;
//   - değilse bugünkü tam okuma (sorgu bayt aynı);
//   - tam okuma kaynak tükenmesiyle (159/241) düşerse kısmi kipe düşülür.
func readTraceWith(ctx context.Context, d traceReadDeps, id string, lo, hi time.Time, bounded bool) (TraceRead, error) {
	var tot TraceTotals
	totOK := false
	if bounded && d.Totals != nil {
		t0 := time.Now()
		tot, totOK = d.Totals(ctx, id, lo, hi)
		servertiming.Add(ctx, TraceTimingTotals, time.Since(t0))
	}
	reason := ""
	if totOK && TraceNeedsPartial(tot.Spans) {
		reason = TracePartialTooLarge
	} else {
		t0 := time.Now()
		spans, err := d.Full(ctx, id, lo, hi, bounded)
		servertiming.Add(ctx, TraceTimingFull, time.Since(t0))
		if err == nil {
			return TraceRead{Spans: spans}, nil
		}
		if ctx.Err() != nil {
			return TraceRead{}, err // istemci gitti / üst süre doldu: kısmi okuma da düşer
		}
		reason = tracePartialReasonFor(err)
		log.Printf("[trace] %s tam okuma başarısız (%s) — kısmi kipe geçildi: %v", id, tracePartialReasonLabel(reason), err)
		plo, phi := fallbackWindow(lo, hi, bounded)
		spans, pg, perr := d.Partial(ctx, id, plo, phi)
		if perr != nil {
			log.Printf("[trace] %s kısmi okuma da başarısız: %v", id, perr)
			return TraceRead{}, err
		}
		return TraceRead{Spans: spans, Partial: newTraceDetailPartial(ctx, id, spans, pg, reason, tot, totOK)}, nil
	}
	spans, pg, err := d.Partial(ctx, id, lo, hi)
	if err != nil {
		return TraceRead{}, err
	}
	return TraceRead{Spans: spans, Partial: newTraceDetailPartial(ctx, id, spans, pg, reason, tot, totOK)}, nil
}

// fallbackWindow — pencere bilinmiyorsa retention tabanı (getTraceIn'in
// son çaresiyle aynı sınır).
func fallbackWindow(lo, hi time.Time, bounded bool) (time.Time, time.Time) {
	if bounded {
		return lo, hi
	}
	now := time.Now()
	return now.Add(-traceScanFloor), now
}

// newTraceDetailPartial — künye; toplamlar yalnız MV probundan (kırpılmış
// kümeden hesaplanmaz; prob yoksa Total 0 = bilinmiyor).
func newTraceDetailPartial(ctx context.Context, id string, spans []SpanRow, pg *TracePage, reason string, tot TraceTotals, totOK bool) *TraceDetailPartial {
	p := &TraceDetailPartial{Shown: len(spans), ErrorsShown: countErrorSpans(spans), Reason: reason, FirstN: traceLim.N}
	if totOK {
		t := tot
		p.Total, p.Totals = tot.Spans, &t
	}
	p.Page = finishTracePage(pg, p.Total, traceLim.N)
	// v0.10.2546 — adım süreleri (window / totals / full / narrow / wide) aynı satırda.
	log.Printf("[trace] %s kısmi açıldı: neden=%s toplam=%d gösterilen=%d hata=%d %s", id, reason, p.Total, p.Shown, p.ErrorsShown,
		servertiming.FormatMs(servertiming.From(ctx).Durations()))
	return p
}

// readTrace — Store'un gerçek okuyucularıyla readTraceWith.
func (s *Store) readTrace(ctx context.Context, id string, lo, hi time.Time, bounded bool) (TraceRead, error) {
	return readTraceWith(ctx, traceReadDeps{
		Totals: s.traceTotalsIn,
		Full:   s.getTraceIn,
		Partial: func(ctx context.Context, id string, lo, hi time.Time) ([]SpanRow, *TracePage, error) {
			return s.readTracePartial(ctx, s.spansSource(), id, lo, hi)
		},
	}, id, lo, hi, bounded)
}

// traceTotalsIn — MV toplamı, pencereyle sınırlı. ok=false: hata / ıska.
func (s *Store) traceTotalsIn(ctx context.Context, id string, lo, hi time.Time) (TraceTotals, bool) {
	var t TraceTotals
	err := s.telemetryReadConn().QueryRow(ctx, traceTotalsSQL, id,
		chDateTimeArg(lo.Truncate(5*time.Minute)), chDateTimeArg(hi)).
		Scan(&t.Spans, &t.Errors, &t.StartNs, &t.EndNs)
	if err != nil {
		log.Printf("[trace] %s toplam probu başarısız: %v", id, err)
		return TraceTotals{}, false
	}
	if t.Spans == 0 {
		return TraceTotals{}, false
	}
	if t.EndNs > t.StartNs {
		t.DurationMs = float64(t.EndNs-t.StartNs) / 1e6
	}
	return t, true
}

// readTracePartial — dar seçim → iki geniş okuma. Her sorgu LIMIT +
// max_execution_time + iki uçlu zaman sınırı taşır. v0.10.2548 — ilk
// dilimin künyesi (1..N, zaman aralığı, "sonraki" imleci) de döner.
func (s *Store) readTracePartial(ctx context.Context, src traceSource, id string, lo, hi time.Time) ([]SpanRow, *TracePage, error) {
	t0 := time.Now()
	first, err := s.scanNarrow(ctx, traceNarrowFirstSQL(src), id, chDateTime64Arg(lo), chDateTime64Arg(hi))
	if err != nil {
		return nil, nil, fmt.Errorf("trace partial narrow: %w", err)
	}
	extra, err := s.scanNarrow(ctx, traceNarrowExtraSQL(src), id, chDateTime64Arg(lo), chDateTime64Arg(hi))
	servertiming.Add(ctx, TraceTimingNarrow, time.Since(t0))
	if err != nil {
		// Kök/hata adayları best-effort: ilk N yine açılır.
		log.Printf("[trace] %s kısmi kök/hata adayları okunamadı: %v", id, err)
		extra = nil
	}
	if len(first) == 0 {
		// Toplam büyük / tam okuma düştü ama dar okuma hiç satır bulmadı: pencere yanlış demektir.
		// Sessiz 0 span "trace bulunamadı"ya çevriliyordu; operatör nedeni göremiyordu.
		log.Printf("[trace] %s kısmi dar okuma 0 span döndü: pencere %s → %s (UTC)", id, chDateTime64Arg(lo), chDateTime64Arg(hi))
	}
	sel := selectPartial(first, extra, traceLim.N, TracePartialMaxErrors, TracePartialMaxRoots)
	var wideFirst, wideExtra []SpanRow
	t1 := time.Now()
	defer func() { servertiming.Add(ctx, TraceTimingWide, time.Since(t1)) }()
	if len(sel.First) > 0 {
		rows, err := s.telemetryReadConn().Query(ctx, traceWideFirstSQL(src), id, chDateTime64Arg(lo), chDateTime64Arg(time.Unix(0, sel.CutoffNs)))
		if err != nil {
			return nil, nil, fmt.Errorf("trace partial wide: %w", err)
		}
		wideFirst, err = scanSpanRows(rows)
		rows.Close()
		if err != nil {
			return nil, nil, err
		}
	}
	if len(sel.Extra) > 0 {
		wideExtra, err = s.readWideIDs(ctx, traceWideExtraSQL(src), id, sel.Extra)
		if err != nil {
			log.Printf("[trace] %s kısmi kök/hata geniş okuması başarısız: %v", id, err)
			wideExtra = nil
		}
	}
	return mergePartialSpans(wideFirst, wideExtra), firstPageOf(sel.First), nil
}

// scanNarrow — dar okuma satırları (traceNarrowCols sırası).
func (s *Store) scanNarrow(ctx context.Context, q string, args ...any) ([]partialCand, error) {
	rows, err := s.telemetryReadConn().Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []partialCand
	for rows.Next() {
		var c partialCand
		var t time.Time
		var status string
		if err := rows.Scan(&c.SpanID, &c.ParentID, &t, &status); err != nil {
			return nil, err
		}
		c.TimeNs, c.Error = t.UnixNano(), status == "error"
		out = append(out, c)
	}
	return out, rows.Err()
}

// readWideIDs — geniş kolonlar yalnız verilen span'ler için; zaman sınırı
// adayların kendi [min, max] aralığı (cands zamana göre sıralı).
func (s *Store) readWideIDs(ctx context.Context, q, id string, cands []partialCand) ([]SpanRow, error) {
	ids := make([]string, len(cands))
	lo, hi := cands[0].TimeNs, cands[0].TimeNs
	for i, c := range cands {
		ids[i] = c.SpanID
		if c.TimeNs < lo {
			lo = c.TimeNs
		}
		if c.TimeNs > hi {
			hi = c.TimeNs
		}
	}
	rows, err := s.telemetryReadConn().Query(ctx, q, id, chDateTime64Arg(time.Unix(0, lo)), chDateTime64Arg(time.Unix(0, hi)), ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSpanRows(rows)
}
