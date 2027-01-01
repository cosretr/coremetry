package chstore

// alert_trace_read.go — trace aramasına göre kuralın okuması: dakika dakika,
// kuralın kendi penceresiyle kayan ölçü. Değerlendirici son noktayı, önizleme ve
// Problem grafiği bir aralığı ister; SQL aynıdır, sayılar ayrışamaz.
//
// KAYNAK: öznitelik süzgeci, en az süre, ortam ve cluster yoksa spanmetrics_1m.
// Varsa ham spans: servis öneki, en çok 15 dakikalık pencere (önizleme 1 saat),
// süre / satır / küme / bellek tavanı. Tavan aşılırsa sorgu HATA verir
// (ErrTraceRuleTooMany), kesilmiş sayı dönmez. Cevap vermeyen shard da hatadır.
//
// Öznitelik süzgeçleri kaç tane olursa olsun tek ek okumadır: servisin aynı
// aralıktaki kayıtlarından, süzgeçlerin hepsini (ayrı kayıtlarda da olsa) taşıyan
// trace'lerin kümesi.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// TraceRulePoint — bir dakikanın sonunda biten pencerenin ölçüsü.
type TraceRulePoint struct {
	T int64 // pencere sonu, ns
	N uint64
	V *float64 // nil: ölçü yok (oran / yüzdelik, eşleşen istek yok)
}

// traceRuleLimits — SAF tavanlar; çağırana göre.
type TraceRuleLimits struct {
	MaxSec  int
	MaxRows int64 // okunan satır, shard başına
}

var (
	// Değerlendirici: 15 dakikalık pencere. Önizleme / grafik: 1 saate kadar.
	TraceRuleEvalLimits    = TraceRuleLimits{MaxSec: 10, MaxRows: 100_000_000}
	TraceRulePreviewLimits = TraceRuleLimits{MaxSec: 15, MaxRows: 300_000_000}
)

const (
	TraceRuleStep        = time.Minute
	traceRuleMaxSet      = 1_000_000     // öznitelik süzgecine uyan trace
	traceRuleMemory      = 2_000_000_000 // sorgu başına bellek isteği; sunucu oranına kırpılır
	traceRuleTraceSpread = time.Minute
)

// TraceRuleLag — SAF: okunan son dakika şimdiden ne kadar geride biter. Kayıt
// bitince gelir ve başlangıç anıyla saklanır: en az 30 sn süren istekler en erken
// 30 sn sonra görünür, pencere o kadar geri çekilir.
func TraceRuleLag(t RuleTarget) time.Duration {
	return time.Minute + time.Duration(math.Ceil(t.MinDurationMs/60_000))*time.Minute
}

// TraceRuleEnd — SAF: now anında okunabilen son pencerenin sonu, tam dakika.
func TraceRuleEnd(t RuleTarget, now time.Time) time.Time {
	return now.Add(-TraceRuleLag(t)).UTC().Truncate(TraceRuleStep)
}

// traceRuleMV — SAF: kural 1 dakikalık özetten okunabilir mi.
func traceRuleMV(t RuleTarget) bool {
	return len(t.TraceFilters) == 0 && t.MinDurationMs == 0 && t.Env == "" && t.Cluster == ""
}

// TraceRuleFromSummary — SAF: uzun aralık ucuz mu (özet tablo).
func TraceRuleFromSummary(r AlertRule) bool { return r.Target != nil && traceRuleMV(*r.Target) }

type traceRulePlan struct {
	mv       bool
	weighted bool
}

// planTraceRule — SAF: kaynak ve ağırlık. from, okunan ilk dakikanın başı.
func planTraceRule(r AlertRule, c IngestSampling, hasCol bool, markers map[string]time.Time, from time.Time) (traceRulePlan, error) {
	if !TraceRuleNeedsWeight(r.Metric, r.Target.OnlyErrors) {
		return traceRulePlan{mv: traceRuleMV(*r.Target)}, nil
	}
	if !traceRuleWeighted(c, hasCol, from) {
		return traceRulePlan{}, ErrTraceRuleSampling
	}
	return traceRulePlan{weighted: true,
		mv: traceRuleMV(*r.Target) && weightedCoverage(c.Mode, markers, from, "spanmetrics_1m").full}, nil
}

// traceRuleSQL — SAF. Tek sorgu; bağlar sırasıyla args'ta. [from, to) tam dakika:
// dönen ilk pencere from+1 dk'da biter, okuma kuralın penceresi kadar önce başlar.
func traceRuleSQL(r AlertRule, p traceRulePlan, mem, clusterExpr string, promoted map[string]string, from, to time.Time, lim TraceRuleLimits) (string, []any, error) {
	t := *r.Target
	frame := int64(r.WindowSec) - 60
	readFrom := from.Add(-time.Duration(frame) * time.Second)
	q := map[string]int{TraceMetricP95: 3, TraceMetricP99: 4}[r.Metric]

	var wc whereClause
	wc.add("service_name = ?", strings.TrimSpace(t.Service))
	wc.add(EntrySpanKindsWhere)
	if t.Operation != "" {
		wc.add("name = ?", t.Operation)
	}
	if t.OnlyErrors {
		wc.add("status_code = 'error'")
	}

	var bucket, table, inner string
	if p.mv {
		bucket, table = "time_bucket", "spanmetrics_1m"
		wc.add("time_bucket >= toDateTime(?, 'UTC') AND time_bucket < toDateTime(?, 'UTC')", readFrom.Unix(), to.Unix())
		total, errs, quant := "toFloat64(countMerge(calls_state))", "toFloat64(countMerge(error_state))",
			"quantilesTDigestMergeState(0.5, 0.9, 0.95, 0.99)(duration_q_state)"
		if p.weighted {
			total, errs, quant = "sumMerge(w_calls_state)", "sumIfMerge(w_error_state)",
				"quantilesTDigestWeightedMergeState(0.5, 0.9, 0.95, 0.99)(w_duration_q_state)"
		}
		inner = "countMerge(calls_state) AS n, " + total + " AS c, " + errs + " AS e"
		if q > 0 {
			inner += ", " + quant + " AS q"
		}
	} else {
		bucket, table = "toStartOfMinute(time)", "spans"
		wc.add("time >= toDateTime64(?, 9, 'UTC') AND time < toDateTime64(?, 9, 'UTC')", chDateTime64Arg(readFrom), chDateTime64Arg(to))
		if t.MinDurationMs > 0 {
			wc.add("duration >= ?", int64(t.MinDurationMs*1e6))
		}
		if t.Env != "" {
			wc.add("deploy_env = ?", t.Env)
		}
		addClusterConjunct(&wc, clusterExpr, t.Cluster)
		if err := addTraceRuleFilters(&wc, t, promoted, readFrom, to); err != nil {
			return "", nil, err
		}
		total, errs, quant := "toFloat64(count())", "toFloat64(countIf(status_code = 'error'))",
			"quantilesTDigestState(0.5, 0.9, 0.95, 0.99)(duration)"
		if p.weighted {
			total, errs, quant = "sum("+rawWeight+")", "sumIf("+rawWeight+", status_code = 'error')",
				"quantilesTDigestWeightedState(0.5, 0.9, 0.95, 0.99)(duration, "+rawWeightUInt+")"
		}
		inner = "count() AS n, " + total + " AS c, " + errs + " AS e"
		if q > 0 {
			inner += ", " + quant + " AS q"
		}
	}

	value := "sum(c) OVER w"
	switch {
	case r.Metric == TraceMetricErrorCount:
		value = "sum(e) OVER w"
	case r.Metric == TraceMetricErrorRate:
		value = "if(sum(c) OVER w > 0, 100 * (sum(e) OVER w) / (sum(c) OVER w), nan)"
	case q > 0:
		merge := "quantilesTDigestMerge"
		if p.weighted {
			merge = "quantilesTDigestWeightedMerge"
		}
		value = fmt.Sprintf("arrayElement(%s(0.5, 0.9, 0.95, 0.99)(q) OVER w, %d) / 1e6", merge, q)
	}
	rows := max(2000, int(to.Sub(readFrom)/TraceRuleStep)+1)
	args := append(append([]any{}, wc.args...), readFrom.Unix(), to.Unix(), from.Unix())
	return fmt.Sprintf(`
		SELECT b, wn, v FROM (
			SELECT b, sum(n) OVER w AS wn, toFloat64(%s) AS v FROM (
				SELECT toDateTime(%s, 'UTC') AS b, %s
				FROM %s
				%s
				GROUP BY b
				ORDER BY b WITH FILL FROM toDateTime(?, 'UTC') TO toDateTime(?, 'UTC') STEP 60
				LIMIT %d
			)
			WINDOW w AS (ORDER BY toUInt32(b) RANGE BETWEEN %d PRECEDING AND CURRENT ROW)
		)
		WHERE b >= toDateTime(?, 'UTC')
		ORDER BY b
		LIMIT %d
		SETTINGS max_execution_time = %d, timeout_overflow_mode = 'throw',
			max_rows_to_read = %d, read_overflow_mode = 'throw',
			max_rows_in_set = %d, set_overflow_mode = 'throw',
			max_rows_to_transfer = %d, transfer_overflow_mode = 'throw',
			%s, max_threads = 4, skip_unavailable_shards = 0`,
		value, bucket, inner, table, wc.sql(), rows, frame, rows, lim.MaxSec, lim.MaxRows, traceRuleMaxSet, traceRuleMaxSet, mem), args, nil
}

// addTraceRuleFilters — SAF: kimlik anahtarları giriş kaydına, ötekiler tek bir
// trace kümesine. Derlenemeyen süzgeç hatadır, düşürülmez.
func addTraceRuleFilters(wc *whereClause, t RuleTarget, promoted map[string]string, from, to time.Time) error {
	var sqls []string
	var args []any
	for _, f := range t.TraceFilters {
		sql, a, err := f.SQLWithPromoted(promoted)
		if err != nil {
			return err
		}
		if sql == "" {
			return fmt.Errorf("target.traceFilters: %q could not be compiled", f.Key)
		}
		if !traceRuleAnySpanKey(f.Key) {
			wc.add("("+sql+")", a...)
			continue
		}
		sqls = append(sqls, "("+sql+")")
		args = append(args, a...)
	}
	if len(sqls) == 0 {
		return nil
	}
	sub := `trace_id GLOBAL IN (
					SELECT trace_id FROM spans
					WHERE service_name = ? AND time >= toDateTime64(?, 9, 'UTC') AND time < toDateTime64(?, 9, 'UTC')
					  AND (` + strings.Join(sqls, " OR ") + `)
					GROUP BY trace_id`
	all := append([]any{strings.TrimSpace(t.Service), chDateTime64Arg(from.Add(-traceRuleTraceSpread)), chDateTime64Arg(to.Add(traceRuleTraceSpread))}, args...)
	if len(sqls) > 1 {
		for i, q := range sqls {
			sqls[i] = "countIf(" + q + ") > 0"
		}
		sub += "\n\t\t\t\t\tHAVING " + strings.Join(sqls, " AND ")
		all = append(all, args...)
	}
	wc.add(sub+")", all...)
	return nil
}

// TraceRulePoints — (from, to] aralığında biten her dakikanın penceresi.
func (s *Store) TraceRulePoints(ctx context.Context, r AlertRule, from, to time.Time, lim TraceRuleLimits) ([]TraceRulePoint, error) {
	if r.Target == nil || r.WindowSec < TraceRuleMinWindow {
		return nil, errors.New("not a trace_query rule")
	}
	from, to = from.UTC().Truncate(TraceRuleStep), to.UTC().Truncate(TraceRuleStep)
	p, err := planTraceRule(r, CurrentIngestSampling(), s.hasSampleWeightCol.Load(), WeightedSinceMarkers(),
		from.Add(-time.Duration(r.WindowSec-60)*time.Second))
	if err != nil {
		return nil, err
	}
	sql, args, err := traceRuleSQL(r, p, s.queryMemSetting(traceRuleMemory), s.clusterExpr(), promotedCols(), from, to, lim)
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, time.Duration(lim.MaxSec+2)*time.Second)
	defer cancel()
	rows, err := s.telemetryReadConn().Query(qctx, sql, args...)
	if err != nil {
		return nil, traceRuleReadErr(err)
	}
	defer rows.Close()
	out := make([]TraceRulePoint, 0, int(to.Sub(from)/TraceRuleStep))
	for rows.Next() {
		var b time.Time
		var v float64
		var pt TraceRulePoint
		if err := rows.Scan(&b, &pt.N, &v); err != nil {
			return nil, err
		}
		pt.T = b.Add(TraceRuleStep).UnixNano()
		if (pt.N > 0 || TraceMetricIsCount(r.Metric)) && !math.IsNaN(v) && !math.IsInf(v, 0) {
			pt.V = &v
		}
		out = append(out, pt)
	}
	if err := rows.Err(); err != nil {
		return nil, traceRuleReadErr(err)
	}
	// WITH FILL her dakikayı üretir; eksik cevap boş pencere sayılmaz.
	if want := int(to.Sub(from) / TraceRuleStep); len(out) != want {
		return nil, fmt.Errorf("trace rule read: %d of %d minutes returned", len(out), want)
	}
	return out, nil
}

// TraceRuleNow — değerlendiricinin ölçüsü: okunabilen son pencere.
func (s *Store) TraceRuleNow(ctx context.Context, r AlertRule, now time.Time) (TraceRulePoint, error) {
	if r.Target == nil {
		return TraceRulePoint{}, errors.New("not a trace_query rule")
	}
	to := TraceRuleEnd(*r.Target, now)
	pts, err := s.TraceRulePoints(ctx, r, to.Add(-TraceRuleStep), to, TraceRuleEvalLimits)
	if err != nil {
		return TraceRulePoint{}, err
	}
	return pts[len(pts)-1], nil
}

// traceRuleReadErr — SAF: satır (158), bayt (307), küme (191) ve bellek (241)
// tavanı tek hatada birleşir; gerisi olduğu gibi.
func traceRuleReadErr(err error) error {
	var ex *clickhouse.Exception
	if errors.As(err, &ex) {
		switch ex.Code {
		case 158, 191, 241, 307:
			return fmt.Errorf("%w (ClickHouse code %d)", ErrTraceRuleTooMany, ex.Code)
		case 159:
			return fmt.Errorf("%w (ClickHouse code 159)", context.DeadlineExceeded)
		}
	}
	return err
}
