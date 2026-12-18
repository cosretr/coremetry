package chstore

// trace_nav.go — v0.10.2548 (operatör onayı 2026-12-04): dev trace'te
// kalan span'lere ulaşım. Prod: ~843 bin span, ~2 saatlik batch trace;
// ilk 5.000 span işin yalnız ilk saniyelerini gösteriyordu. Karar:
// hepsini yükleme, hepsine ulaştır.
//
//   - Sayfa (GetTracePage): imleçten itibaren zamana göre N span; imleç
//     (zaman, span_id) — eşit zamanlı span'lerde kayıp / tekrar yok.
//   - Zaman şeridi (TraceTimeline): kova başına span / hata sayısı.
//   - Adım özeti (TraceSteps / TraceStepSamples): servis + span adına göre.
//
// HAM spans ÜZERİNDE TOPLAMA — CLAUDE.md "raw spans for an aggregate = bug"
// kuralının bilinçli istisnası, gerekçesi: (1) tek trace (trace_id eşitliği
// + bloom idx_trace), (2) iki uçlu zaman sınırı (MV / trace_id_ts
// penceresi → partisyon + PK budaması), (3) yalnız dar kolonlar
// (time / status_code / service_name / name / duration), (4) LIMIT +
// max_execution_time + bellek ayarı. trace_summary_5m'in kovası 5 dk
// (2 saatlik trace'te 24 kova, kaba) ve span adı / servis kırılımı yok;
// bu çözünürlükte bir MV yok ve şema değişikliği kapsam dışı. Bu okumalar
// YALNIZ kısmi açılan trace'te (önyüz bir kez ister, 60 sn önbellek).
//
// YEREL DOĞRULAMA için eşik (YALNIZ geliştirme / test): COREMETRY_TRACE_FULL_MAX
// (1..50000) ve COREMETRY_TRACE_PARTIAL_N (1..5000) kısmi kip eşiğini ve N'i
// DÜŞÜRÜR; ayarlı değilken / geçersizken sabitler (sorgu metni bayt aynı).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/cilcenk/coremetry/internal/servertiming"
)

// ── eşik geçersiz kılma (yalnız yerel doğrulama) ───────────────────────────

type traceLimits struct {
	FullMax int // kısmi kip eşiği (toplam > FullMax → kısmi)
	N       int // sayfa başına span
}

// traceLimitsFrom — SAF: ortam değerlerinden sınırlar; boş / geçersiz /
// aralık dışı → sabit (yalnız AŞAĞI çekilebilir).
func traceLimitsFrom(get func(string) string) traceLimits {
	lim := traceLimits{FullMax: TraceFullReadMax, N: TracePartialFirstN}
	parse := func(key string, max int) (int, bool) {
		raw := strings.TrimSpace(get(key))
		if raw == "" {
			return 0, false
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > max {
			log.Printf("[trace] %s=%q geçersiz (1..%d) — sabit kullanılıyor", key, raw, max)
			return 0, false
		}
		log.Printf("[trace] %s=%d — YALNIZ yerel doğrulama içindir", key, n)
		return n, true
	}
	if n, ok := parse("COREMETRY_TRACE_FULL_MAX", TraceFullReadMax); ok {
		lim.FullMax = n
	}
	if n, ok := parse("COREMETRY_TRACE_PARTIAL_N", TracePartialFirstN); ok {
		lim.N = n
	}
	return lim
}

var traceLim = traceLimitsFrom(os.Getenv)

// TracePartialN — yürürlükteki sayfa boyu (önyüz metni "ilk N").
func TracePartialN() int { return traceLim.N }

// ── imleç ─────────────────────────────────────────────────────────────────

// Cursor kipleri.
const (
	TraceCursorFrom   = 'f' // o andan itibaren (şerit kovası, örnek span)
	TraceCursorAfter  = 'a' // (zaman, span_id)'den SONRA — "Sonraki N"
	TraceCursorBefore = 'b' // (zaman, span_id)'den ÖNCE — "Önceki N"
)

// TraceCursor — sayfa imleci. Sıra anahtarı (time, span_id): eşit zamanlı
// span'ler span_id ile kesin sıralanır, sınırda kayıp / tekrar olmaz.
type TraceCursor struct {
	Mode   byte
	TimeNs int64
	SpanID string
}

var traceCursorRe = regexp.MustCompile(`^([fab]):(\d{1,19})(?::([0-9a-fA-F]{1,64}))?$`)

// ParseTraceCursor — SAF: "f:<ns>" | "a:<ns>:<span>" | "b:<ns>:<span>".
func ParseTraceCursor(s string) (TraceCursor, error) {
	m := traceCursorRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return TraceCursor{}, errors.New("cursor biçimi: f:<ns> | a:<ns>:<span> | b:<ns>:<span>")
	}
	ns, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil || ns <= 0 {
		return TraceCursor{}, errors.New("cursor zamanı geçersiz")
	}
	c := TraceCursor{Mode: m[1][0], TimeNs: ns, SpanID: strings.ToLower(m[3])}
	if c.Mode != TraceCursorFrom && c.SpanID == "" {
		return TraceCursor{}, errors.New("a / b imleci span_id ister")
	}
	if c.Mode == TraceCursorFrom {
		c.SpanID = ""
	}
	return c, nil
}

func (c TraceCursor) String() string {
	if c.Mode == TraceCursorFrom {
		return fmt.Sprintf("f:%d", c.TimeNs)
	}
	return fmt.Sprintf("%c:%d:%s", c.Mode, c.TimeNs, c.SpanID)
}

// TracePage — gösterilen dilimin künyesi. From/To 1 tabanlı sıra
// (zaman, span_id sırasında); Prev / Next imleç metni (yoksa boş).
type TracePage struct {
	From    uint64 `json:"from"`
	To      uint64 `json:"to"`
	StartNs int64  `json:"startNs"`
	EndNs   int64  `json:"endNs"`
	Prev    string `json:"prev,omitempty"`
	Next    string `json:"next,omitempty"`
	Cursor  string `json:"cursor,omitempty"` // bu dilimi açan imleç ("" = ilk dilim)
	// lastID / firstID — imleç kurulumu için (telde yok).
	firstID, lastID string
}

// firstPageOf — SAF: ilk dilimin (zamana göre ilk N) künyesi.
func firstPageOf(first []partialCand) *TracePage {
	if len(first) == 0 {
		return nil
	}
	return &TracePage{From: 1, To: uint64(len(first)),
		StartNs: first[0].TimeNs, EndNs: first[len(first)-1].TimeNs,
		firstID: first[0].SpanID, lastID: first[len(first)-1].SpanID}
}

// finishTracePage — SAF: imleçleri kurar. Önceki: From > 1. Sonraki: toplam
// biliniyorsa To < toplam; bilinmiyorsa dilim doluysa (len == n).
func finishTracePage(pg *TracePage, total uint64, n int) *TracePage {
	if pg == nil {
		return nil
	}
	out := *pg
	if out.From > 1 {
		out.Prev = TraceCursor{Mode: TraceCursorBefore, TimeNs: out.StartNs, SpanID: out.firstID}.String()
	}
	more := out.To < total
	if total == 0 {
		more = out.To-out.From+1 >= uint64(n)
	}
	if more && out.lastID != "" {
		out.Next = TraceCursor{Mode: TraceCursorAfter, TimeNs: out.EndNs, SpanID: out.lastID}.String()
	}
	return &out
}

// ── sayfa sorguları ───────────────────────────────────────────────────────

// tracePageNarrowSQL — imleçten itibaren dar N satır. Sınırlar açık UTC;
// "önce" kipi ters sırayla okunur (Go'da çevrilir). Argümanlar:
// f: id, cur, hi · a: id, cur, hi, cur, span · b: id, lo, cur, cur, span.
func tracePageNarrowSQL(src traceSource, mode byte) string {
	where, order := "", "time ASC, span_id ASC"
	switch mode {
	case TraceCursorAfter:
		where = `time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND (time > toDateTime64(?, 9, 'UTC') OR span_id > ?)`
	case TraceCursorBefore:
		where = `time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND (time < toDateTime64(?, 9, 'UTC') OR span_id < ?)`
		order = "time DESC, span_id DESC"
	default:
		where = `time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')`
	}
	return `SELECT ` + traceNarrowCols + `
		FROM ` + src.from + `
		WHERE trace_id = ? AND ` + where + `
		ORDER BY ` + order + `
		LIMIT ` + fmt.Sprint(traceLim.N) + `
		SETTINGS max_execution_time = 10` + src.settings
}

// tracePageExtraSQL — kökler (bütün pencere) + hatalar (YALNIZ dilimin
// penceresi). Argümanlar: id, lo, hi, pageLo, pageHi.
func tracePageExtraSQL(src traceSource) string {
	return `SELECT ` + traceNarrowCols + `
		FROM ` + src.from + `
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND (parent_id = '' OR (status_code = 'error' AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')))
		ORDER BY parent_id != '' ASC, time ASC
		LIMIT ` + fmt.Sprint(traceNarrowExtraLimit()) + `
		SETTINGS max_execution_time = 10` + src.settings
}

// tracePageWideSQL — dilimin span'leri, geniş kolonlar; açık span_id
// listesi + dilimin [ilk, son] zamanı (ID listesi alt sorgu değil).
func tracePageWideSQL(src traceSource) string {
	return `SELECT ` + traceSpanCols + `
		FROM ` + src.from + `
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND span_id IN (?)
		ORDER BY time ASC, span_id ASC
		LIMIT ` + fmt.Sprint(traceLim.N) + `
		SETTINGS max_execution_time = 20` + src.settings
}

// tracePageRankSQL — dilimden ÖNCEKİ span sayısı (sıra "5.001–10.000"
// için). Tek trace, dar kolon (time, span_id). Argümanlar: id, lo,
// pageStart, pageStart, firstSpan.
func tracePageRankSQL(src traceSource) string {
	return `SELECT count()
		FROM ` + src.from + `
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND (time < toDateTime64(?, 9, 'UTC') OR span_id < ?)
		LIMIT 1
		SETTINGS max_execution_time = 10` + src.settings
}

// pageArgs — SAF: dar sayfa sorgusunun argümanları (tracePageNarrowSQL sırası).
func pageArgs(id string, lo, hi time.Time, c TraceCursor) []any {
	at := chDateTime64Arg(time.Unix(0, c.TimeNs))
	switch c.Mode {
	case TraceCursorAfter:
		return []any{id, at, chDateTime64Arg(hi), at, c.SpanID}
	case TraceCursorBefore:
		return []any{id, chDateTime64Arg(lo), at, at, c.SpanID}
	}
	if c.TimeNs < lo.UnixNano() {
		at = chDateTime64Arg(lo)
	}
	return []any{id, at, chDateTime64Arg(hi)}
}

// orderPage — SAF: "önce" kipinde ters okunan satırları (zaman, span_id)
// artan sıraya çevirir; diğer kiplerde dokunmaz.
func orderPage(mode byte, cands []partialCand) []partialCand {
	if mode != TraceCursorBefore {
		return cands
	}
	out := make([]partialCand, len(cands))
	for i, c := range cands {
		out[len(cands)-1-i] = c
	}
	return out
}

// GetTracePage — imleçli trace okuması. Trace kısmi değilse (toplam eşik
// altında ya da bilinmiyor) imleç YOK sayılır ve normal okuma döner (küçük
// trace'in yolu değişmez).
func (s *Store) GetTracePage(ctx context.Context, id string, cur TraceCursor) (TraceRead, error) {
	ctx = withTraceTimer(ctx)
	t0 := time.Now()
	lo, hi, ok, olderThan := s.traceWindowOrAbsent(ctx, id)
	servertiming.Add(ctx, TraceTimingWindow, time.Since(t0))
	if !ok {
		return s.readTraceUnknown(ctx, id, olderThan) // 2026-12-18 — yokluk sınırı (trace_absence.go)
	}
	t1 := time.Now()
	tot, totOK := s.traceTotalsIn(ctx, id, lo, hi)
	servertiming.Add(ctx, TraceTimingTotals, time.Since(t1))
	if !totOK || !TraceNeedsPartial(tot.Spans) {
		return s.readTrace(ctx, id, lo, hi, ok)
	}
	spans, pg, err := s.readTracePage(ctx, s.spansSource(), id, lo, hi, cur)
	if err != nil {
		return TraceRead{}, err
	}
	if pg != nil {
		pg.Cursor = cur.String()
	}
	return TraceRead{Spans: spans, Partial: newTraceDetailPartial(ctx, id, spans, pg, TracePartialTooLarge, tot, true)}, nil
}

// readTracePage — dar dilim → kök + dilim içi hata → sıra → geniş okuma.
func (s *Store) readTracePage(ctx context.Context, src traceSource, id string, lo, hi time.Time, cur TraceCursor) ([]SpanRow, *TracePage, error) {
	t0 := time.Now()
	page, err := s.scanNarrow(ctx, tracePageNarrowSQL(src, cur.Mode), pageArgs(id, lo, hi, cur)...)
	if err != nil {
		return nil, nil, fmt.Errorf("trace page narrow: %w", err)
	}
	page = orderPage(cur.Mode, page)
	if len(page) == 0 {
		servertiming.Add(ctx, TraceTimingNarrow, time.Since(t0))
		return []SpanRow{}, nil, nil
	}
	pLo, pHi := time.Unix(0, page[0].TimeNs), time.Unix(0, page[len(page)-1].TimeNs)
	extra, err := s.scanNarrow(ctx, tracePageExtraSQL(src), id, chDateTime64Arg(lo), chDateTime64Arg(hi), chDateTime64Arg(pLo), chDateTime64Arg(pHi))
	if err != nil {
		log.Printf("[trace] %s dilim kök/hata adayları okunamadı: %v", id, err)
		extra = nil
	}
	var before uint64
	if err := s.telemetryReadConn().QueryRow(ctx, tracePageRankSQL(src), id, chDateTime64Arg(lo), chDateTime64Arg(pLo),
		chDateTime64Arg(pLo), page[0].SpanID).Scan(&before); err != nil {
		log.Printf("[trace] %s dilim sırası okunamadı: %v", id, err)
	}
	servertiming.Add(ctx, TraceTimingNarrow, time.Since(t0))
	sel := selectPartial(page, extra, len(page), TracePartialMaxErrors, TracePartialMaxRoots)
	t1 := time.Now()
	defer func() { servertiming.Add(ctx, TraceTimingWide, time.Since(t1)) }()
	wide, err := s.readWideIDs(ctx, tracePageWideSQL(src), id, page)
	if err != nil {
		return nil, nil, fmt.Errorf("trace page wide: %w", err)
	}
	var wideExtra []SpanRow
	if len(sel.Extra) > 0 {
		if wideExtra, err = s.readWideIDs(ctx, traceWideExtraSQL(src), id, sel.Extra); err != nil {
			log.Printf("[trace] %s dilim kök/hata geniş okuması başarısız: %v", id, err)
			wideExtra = nil
		}
	}
	pg := &TracePage{From: before + 1, To: before + uint64(len(page)),
		StartNs: page[0].TimeNs, EndNs: page[len(page)-1].TimeNs,
		firstID: page[0].SpanID, lastID: page[len(page)-1].SpanID}
	return mergePartialSpans(wide, wideExtra), pg, nil
}

// ── zaman şeridi ──────────────────────────────────────────────────────────

// Şerit kova hedefi: en çok traceTimelineMaxBuckets kova; adımlar "güzel"
// süreler (ms → saat). 2 s'lik trace 10 ms, 2 saatlik trace 1 dk kova.
const traceTimelineMaxBuckets = 240

var traceTimelineSteps = []time.Duration{
	time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond, 10 * time.Millisecond,
	20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond,
	500 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second,
	15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute,
	10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour,
}

// TraceTimelineBucketNs — SAF: süreyi en çok 240 kovaya bölen en küçük
// güzel adım (≥ 1 ms). Adımlar ×2–×2,5 arttığı için kova sayısı ~96–240.
func TraceTimelineBucketNs(durNs int64) int64 {
	for _, st := range traceTimelineSteps {
		if durNs/int64(st) < traceTimelineMaxBuckets {
			return int64(st)
		}
	}
	last := int64(traceTimelineSteps[len(traceTimelineSteps)-1])
	return (durNs/traceTimelineMaxBuckets/last + 1) * last
}

// TraceTimelineBucket — bir kova.
type TraceTimelineBucket struct {
	StartNs int64  `json:"startNs"`
	Spans   uint64 `json:"spans"`
	Errors  uint64 `json:"errors"`
}

// TraceTimeline — /api/traces/{id}/timeline gövdesi.
type TraceTimeline struct {
	StartNs  int64                 `json:"startNs"`
	EndNs    int64                 `json:"endNs"`
	BucketNs int64                 `json:"bucketNs"`
	Total    uint64                `json:"total"`
	Errors   uint64                `json:"errors"`
	Buckets  []TraceTimelineBucket `json:"buckets"`
	// Services — v0.10.2551: bütün trace'in servis sayısı (başlık); kova
	// başına en çok traceTimelineSvcPerBucket ad, Go'da birleşir.
	// ServicesCapped: bir kova tavana çarptı ya da birleşim tavanı aştı
	// → sayı alt sınır ("N+").
	Services       int  `json:"services"`
	ServicesCapped bool `json:"servicesCapped"`
}

const (
	// traceTimelineSvcPerBucket — kova başına servis adı tavanı (groupUniqArray).
	traceTimelineSvcPerBucket = 64
	// traceTimelineSvcMax — birleşik servis sayısı tavanı.
	traceTimelineSvcMax = 500
)

// mergeTimelineServices — SAF: kova servis kümelerinin birleşimi; bir kova
// tavana çarptıysa ya da birleşim tavanı aştıysa capped.
func mergeTimelineServices(perBucket [][]string) (int, bool) {
	seen := map[string]struct{}{}
	capped := false
	for _, names := range perBucket {
		if len(names) >= traceTimelineSvcPerBucket {
			capped = true
		}
		for _, n := range names {
			if len(seen) >= traceTimelineSvcMax {
				return len(seen), true
			}
			seen[n] = struct{}{}
		}
	}
	return len(seen), capped
}

// traceTimelineSQL — kova dizini = (time_ns − başlangıç) / genişlik; dar
// kolon (time, status_code). Argümanlar: start, width, id, lo, hi.
// toStartOfInterval kullanılmaz (CHECK 9; kova trace başlangıcına hizalı).
func (s *Store) traceTimelineSQL() string {
	return `SELECT intDiv(toUnixTimestamp64Nano(time) - ?, ?) AS b, count(), countIf(status_code = 'error'),
		       groupUniqArray(` + fmt.Sprint(traceTimelineSvcPerBucket) + `)(service_name)
		FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		GROUP BY b
		ORDER BY b
		LIMIT 1000
		SETTINGS max_execution_time = 10, ` + s.queryMemSetting(defaultQueryMemory)
}

// denseTimeline — SAF: seyrek kovaları sıfırlarla doldurur (kova n = ⌈süre/genişlik⌉).
func denseTimeline(startNs, endNs, width int64, sparse map[int64][2]uint64) []TraceTimelineBucket {
	n := (endNs-startNs)/width + 1
	if n < 1 {
		n = 1
	}
	out := make([]TraceTimelineBucket, n)
	for i := range out {
		v := sparse[int64(i)]
		out[i] = TraceTimelineBucket{StartNs: startNs + int64(i)*width, Spans: v[0], Errors: v[1]}
	}
	return out
}

// traceNavWindow — üç okumanın ortak penceresi: MV / trace_id_ts penceresi
// + toplamlar. Pencere çözülemezse hata (aggregate için 31 günlük tarama YOK).
func (s *Store) traceNavWindow(ctx context.Context, id string) (time.Time, time.Time, TraceTotals, error) {
	t0 := time.Now()
	lo, hi, ok := s.TraceWindow(ctx, id)
	servertiming.Add(ctx, TraceTimingWindow, time.Since(t0))
	if !ok {
		return lo, hi, TraceTotals{}, ErrTraceWindowUnknown
	}
	t1 := time.Now()
	tot, _ := s.traceTotalsIn(ctx, id, lo, hi)
	servertiming.Add(ctx, TraceTimingTotals, time.Since(t1))
	return lo, hi, tot, nil
}

// ErrTraceWindowUnknown — trace penceresi MV'den çözülemedi.
var ErrTraceWindowUnknown = errors.New("trace penceresi çözülemedi")

// TraceTimeline — şerit. Sınırlar MV toplamının [başlangıç, bitiş] aralığı
// (yoksa pencere).
func (s *Store) TraceTimeline(ctx context.Context, id string) (TraceTimeline, error) {
	ctx = withTraceTimer(ctx)
	lo, hi, tot, err := s.traceNavWindow(ctx, id)
	if err != nil {
		return TraceTimeline{}, err
	}
	start, end := tot.StartNs, tot.EndNs
	if start <= 0 || end <= start {
		start, end = lo.UnixNano(), hi.UnixNano()
	}
	width := TraceTimelineBucketNs(end - start)
	t0 := time.Now()
	rows, err := s.telemetryReadConn().Query(ctx, s.traceTimelineSQL(), start, width, id, chDateTime64Arg(lo), chDateTime64Arg(hi))
	if err != nil {
		return TraceTimeline{}, err
	}
	defer rows.Close()
	sparse := map[int64][2]uint64{}
	var total, errs uint64
	var svcSets [][]string
	for rows.Next() {
		var b int64
		var n, e uint64
		var svcs []string
		if err := rows.Scan(&b, &n, &e, &svcs); err != nil {
			return TraceTimeline{}, err
		}
		if b < 0 {
			b = 0 // pencere payı: başlangıç öncesi satır ilk kovaya
		}
		v := sparse[b]
		sparse[b] = [2]uint64{v[0] + n, v[1] + e}
		total += n
		errs += e
		svcSets = append(svcSets, svcs)
		if b*width+start > end {
			end = b*width + start
		}
	}
	if err := rows.Err(); err != nil {
		return TraceTimeline{}, err
	}
	servertiming.Add(ctx, TraceTimingTimeline, time.Since(t0))
	log.Printf("[trace] %s şerit: %s", id, servertiming.FormatMs(servertiming.From(ctx).Durations()))
	svcN, svcCapped := mergeTimelineServices(svcSets)
	return TraceTimeline{StartNs: start, EndNs: end, BucketNs: width, Total: total, Errors: errs,
		Buckets: denseTimeline(start, end, width, sparse), Services: svcN, ServicesCapped: svcCapped}, nil
}

// ── adım özeti ────────────────────────────────────────────────────────────

const (
	// TraceStepsMax — gösterilen grup (toplam süreye göre azalan).
	TraceStepsMax = 100
	// traceStepsGroupCap — GROUP BY hash tablosu tavanı. Span adında SQL
	// metni gibi yüksek kardinalite varsa grup sayısı bununla sınırlanır ve
	// yanıt `groupsCapped` ile söyler (tavandan sonraki yeni anahtarlar
	// sayılmaz — group_by_overflow_mode='any').
	traceStepsGroupCap = 100000
	// TraceStepSamplesMax — grup başına örnek (en yavaş + hatalı, ayrı ayrı).
	TraceStepSamplesMax = 50
)

// Adım özeti / örnek ve şerit Server-Timing adları.
const (
	TraceTimingTimeline = "timeline"
	TraceTimingSteps    = "steps"
	TraceTimingSamples  = "samples"
)

// TraceStep — bir grup (servis + span adı).
type TraceStep struct {
	Service string  `json:"service"`
	Name    string  `json:"name"`
	Calls   uint64  `json:"calls"`
	TotalNs int64   `json:"totalNs"`
	AvgNs   float64 `json:"avgNs"`
	P95Ns   float64 `json:"p95Ns"`
	MaxNs   int64   `json:"maxNs"`
	Errors  uint64  `json:"errors"`
}

// TraceSteps — /api/traces/{id}/steps gövdesi.
type TraceSteps struct {
	Steps        []TraceStep `json:"steps"`
	Groups       uint64      `json:"groups"`       // toplam grup (tavanlıysa alt sınır)
	GroupsCapped bool        `json:"groupsCapped"` // hash tablosu tavanına çarptı
	Total        uint64      `json:"total"`        // MV toplamı (0 = bilinmiyor)
}

// traceStepAggCols — adım özeti ve gruplu şelalenin (trace_groups.go) ORTAK
// toplamları: iki görünümün sayıları aynı tanımdan (scanTraceStep sırası).
const traceStepAggCols = `count() AS calls, sum(duration) AS total_ns,
		       quantile(0.95)(duration) AS p95_ns, max(duration) AS max_ns,
		       countIf(status_code = 'error') AS errors`

// finishTraceStep — SAF: türetilen alan (ortalama) tek yerde.
func finishTraceStep(st *TraceStep) {
	st.AvgNs = 0
	if st.Calls > 0 {
		st.AvgNs = float64(st.TotalNs) / float64(st.Calls)
	}
}

// traceStepsSQL — dar kolonlar (service_name, name, duration, status_code).
// `count() OVER ()` LIMIT'ten önceki grup sayısı. Argümanlar: id, lo, hi.
func (s *Store) traceStepsSQL() string {
	return `SELECT service_name, name, ` + traceStepAggCols + `, count() OVER () AS groups
		FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		GROUP BY service_name, name
		ORDER BY total_ns DESC, service_name ASC, name ASC
		LIMIT ` + fmt.Sprint(TraceStepsMax) + `
		SETTINGS max_execution_time = 15, max_rows_to_group_by = ` + fmt.Sprint(traceStepsGroupCap) + `,
		         group_by_overflow_mode = 'any', ` + s.queryMemSetting(defaultQueryMemory)
}

// sortTraceSteps — SAF: toplam süre azalan, eşitlikte servis / ad (sunucu
// sırasının aynası; deterministik) ve tavan.
func sortTraceSteps(in []TraceStep, max int) []TraceStep {
	out := append([]TraceStep(nil), in...)
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].TotalNs != out[b].TotalNs {
			return out[a].TotalNs > out[b].TotalNs
		}
		if out[a].Service != out[b].Service {
			return out[a].Service < out[b].Service
		}
		return out[a].Name < out[b].Name
	})
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// TraceSteps — adım özeti.
func (s *Store) TraceSteps(ctx context.Context, id string) (TraceSteps, error) {
	ctx = withTraceTimer(ctx)
	lo, hi, tot, err := s.traceNavWindow(ctx, id)
	if err != nil {
		return TraceSteps{}, err
	}
	t0 := time.Now()
	rows, err := s.telemetryReadConn().Query(ctx, s.traceStepsSQL(), id, chDateTime64Arg(lo), chDateTime64Arg(hi))
	if err != nil {
		return TraceSteps{}, err
	}
	defer rows.Close()
	out := TraceSteps{Steps: []TraceStep{}, Total: tot.Spans}
	for rows.Next() {
		var st TraceStep
		if err := rows.Scan(&st.Service, &st.Name, &st.Calls, &st.TotalNs, &st.P95Ns, &st.MaxNs, &st.Errors, &out.Groups); err != nil {
			return TraceSteps{}, err
		}
		finishTraceStep(&st)
		out.Steps = append(out.Steps, st)
	}
	if err := rows.Err(); err != nil {
		return TraceSteps{}, err
	}
	out.Steps = sortTraceSteps(out.Steps, TraceStepsMax)
	out.GroupsCapped = out.Groups >= traceStepsGroupCap
	servertiming.Add(ctx, TraceTimingSteps, time.Since(t0))
	log.Printf("[trace] %s adım özeti: grup=%d %s", id, out.Groups, servertiming.FormatMs(servertiming.From(ctx).Durations()))
	return out, nil
}

// TraceStepSample — bir grubun örnek span'i (imlece atlamak için zaman).
type TraceStepSample struct {
	SpanID     string `json:"spanId"`
	TimeNs     int64  `json:"timeNs"`
	DurationNs int64  `json:"durationNs"`
	Error      bool   `json:"error"`
}

// TraceStepSamples — en yavaş + hatalı örnekler (ayrı listeler).
type TraceStepSamples struct {
	Slowest []TraceStepSample `json:"slowest"`
	Errors  []TraceStepSample `json:"errors"`
}

// traceStepSamplesSQL — dar kolonlar; errorsOnly hatalıları zamana göre,
// aksi en yavaşları getirir. Argümanlar: id, lo, hi, service, name.
func (s *Store) traceStepSamplesSQL(errorsOnly bool) string {
	cond, order := "", "duration DESC, time ASC"
	if errorsOnly {
		cond, order = " AND status_code = 'error'", "time ASC"
	}
	return `SELECT span_id, time, duration, status_code
		FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND service_name = ? AND name = ?` + cond + `
		ORDER BY ` + order + `
		LIMIT ` + fmt.Sprint(TraceStepSamplesMax) + `
		SETTINGS max_execution_time = 10, ` + s.queryMemSetting(defaultQueryMemory)
}

// TraceStepSamples — bir grubun örnekleri.
func (s *Store) TraceStepSamples(ctx context.Context, id, service, name string) (TraceStepSamples, error) {
	ctx = withTraceTimer(ctx)
	lo, hi, _, err := s.traceNavWindow(ctx, id)
	if err != nil {
		return TraceStepSamples{}, err
	}
	t0 := time.Now()
	read := func(errorsOnly bool) ([]TraceStepSample, error) {
		rows, err := s.telemetryReadConn().Query(ctx, s.traceStepSamplesSQL(errorsOnly), id, chDateTime64Arg(lo), chDateTime64Arg(hi), service, name)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanStepSamples(rows)
	}
	slow, err := read(false)
	if err != nil {
		return TraceStepSamples{}, err
	}
	errs, err := read(true)
	if err != nil {
		return TraceStepSamples{}, err
	}
	servertiming.Add(ctx, TraceTimingSamples, time.Since(t0))
	return TraceStepSamples{Slowest: slow, Errors: errs}, nil
}

// scanStepSamples — örnek satırları (span_id, time, duration, status_code);
// adım özeti ve gruplu şelalenin dala özel örnekleri ORTAK.
func scanStepSamples(rows driver.Rows) ([]TraceStepSample, error) {
	out := []TraceStepSample{}
	for rows.Next() {
		var sm TraceStepSample
		var t time.Time
		var status string
		if err := rows.Scan(&sm.SpanID, &t, &sm.DurationNs, &status); err != nil {
			return nil, err
		}
		sm.TimeNs, sm.Error = t.UnixNano(), status == "error"
		out = append(out, sm)
	}
	return out, rows.Err()
}
