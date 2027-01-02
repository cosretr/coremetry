package chstore

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"
)

// callersClusterCol — v0.10.2584: service_callers_5m.caller_cluster var mı
// (ALTER küme kipinde ertelenebilir; yazma ve okuma buna göre şekillenir).
var callersClusterCol atomic.Bool

func (s *Store) probeCallersClusterColumn(ctx context.Context) bool {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'service_callers_5m' AND name = 'caller_cluster'`).Scan(&n)
	ok := err == nil && n > 0
	callersClusterCol.Store(ok)
	return ok
}

// callersClusterExprs — SAF: (INSERT sütunu, SELECT ifadesi, alt sorgu
// sütunu). Hedef kolon yoksa üçü de boş (sorgu bayt bayt eski). Çağıranın
// cluster'ı span'in türetilmiş `cluster` kolonundan (yoksa ”).
func callersClusterExprs(target, spansCluster bool) (ins, sel, sub string) {
	if !target {
		return "", "", ""
	}
	src := "''"
	if spansCluster {
		src = "cluster"
	}
	return ", caller_cluster", ",\n\t\t\tany(p.caller_cluster) AS caller_cluster", ", " + src + " AS caller_cluster"
}

// WriteServiceCallersBucket batch-aggregates the per-(receiver,
// caller pod / client / UA) rollup for one 5-min slice. Called
// by the topology aggregator alongside WriteTopologyBucket so
// the schedule + settle-delay semantics stay aligned.
//
// Same shape as the prior raw-spans ServiceCallers query, just
// run ONCE per bucket instead of on every operator request.
// All the dimensional cardinality concerns we already accepted
// for the raw path (client_address can be high-card) carry
// forward into the MV unchanged — the TTL keeps storage
// bounded.
//
// Bellek: topoloji JOIN'leriyle AYNI disiplin (topoJoinMemSettings). Bu geçiş
// v0.9.1190'da eski üçlüyle kalmıştı (tek kova, 4e9 eşik) ve kovayı 241
// "While executing FillingRightJoinSide" ile düşürüyordu. Üç yüzdelik tek
// quantilesExact durumundan okunur: değer aynı, grup belleği üçte bir.
func (s *Store) WriteServiceCallersBucket(ctx context.Context, bucketStart time.Time) error {
	end := bucketStart.Add(5 * time.Minute)
	ins, sel, sub := callersClusterExprs(callersClusterCol.Load(), s.hasClusterCol) // v0.10.2584
	return s.execTopoJoin(ctx, end, func(part string) string {
		return `
		INSERT INTO service_callers_5m
			(time_bucket, service, caller_service, caller_host,
			 caller_instance, client_address, user_agent,
			 calls, errors, sum_duration_ns,
			 p50_ms, p95_ms, p99_ms, last_seen_ns, version` + ins + `)
		SELECT
			toDateTime(?, 'UTC')                                        AS time_bucket,
			c.service_name                                              AS service,
			p.service_name                                              AS caller_service,
			p.host_name                                                 AS caller_host,
			p.caller_instance                                           AS caller_instance,
			c.attr_values[indexOf(c.attr_keys, 'client.address')]       AS client_address,
			c.attr_values[indexOf(c.attr_keys, 'user_agent.original')]  AS user_agent,
			toUInt64(count())                                           AS calls,
			toUInt64(countIf(c.status_code = 'error'))                  AS errors,
			toUInt64(sum(c.duration))                                   AS sum_duration_ns,
			toFloat64(quantilesExact(0.5, 0.95, 0.99)(c.duration)[1]) / 1e6 AS p50_ms,
			toFloat64(quantilesExact(0.5, 0.95, 0.99)(c.duration)[2]) / 1e6 AS p95_ms,
			toFloat64(quantilesExact(0.5, 0.95, 0.99)(c.duration)[3]) / 1e6 AS p99_ms,
			toUInt64(toUnixTimestamp64Nano(max(c.time)))                AS last_seen_ns,
			toUInt64(?)                                                 AS version` + sel + `
		FROM spans AS c
		GLOBAL INNER JOIN (
			-- v0.5.438 — pre-extract caller_instance inside the
			-- subquery so the res_keys / res_values arrays don't
			-- ride the GLOBAL broadcast. Pre-fix the right side
			-- carried two Array(String) columns per row across N
			-- shards, blowing the FillingRightJoinSide hash build
			-- past max_memory_usage (operator-reported: 7.48 GiB
			-- query on 7.45 GiB limit, code 241). Projecting
			-- caller_instance to a single string column here drops
			-- the right-side row width by an order of magnitude.
			SELECT trace_id, span_id, service_name, host_name,
			       ifNull(res_values[indexOf(res_keys, 'service.instance.id')], '') AS caller_instance` + sub + `
			FROM spans
			WHERE time >= toDateTime(?, 'UTC') AND time < toDateTime(?, 'UTC')
			  AND span_id != ''` + part + `
		) AS p
			ON p.trace_id = c.trace_id AND p.span_id = c.parent_id
		WHERE c.time >= toDateTime(?, 'UTC') AND c.time < toDateTime(?, 'UTC')
		  AND c.parent_id != '' AND c.parent_id != '0000000000000000'
		  AND p.service_name != c.service_name
		GROUP BY service, caller_service, caller_host,
		         caller_instance, client_address, user_agent
		SETTINGS max_execution_time = 180,
		         ` + s.topoJoinMemSettings() + `,
		         distributed_product_mode = 'global'`
	},
		bucketStart.Unix(),
		uint64(time.Now().UnixNano()),
		bucketStart.Unix(), end.Unix(),
		bucketStart.Unix(), end.Unix(),
	)
}

// serviceCallersAggSQL builds the inbound-callers rollup query for the service
// backtrace.
//
// v0.7.41 — Operator-reported: Backtrace returned HTTP 500 "code 184: Aggregate
// function sum(errors) AS errors is found inside another aggregate function".
// calls/errors are plain UInt64, but aliasing `sum(calls) AS calls` /
// `sum(errors) AS errors` SHADOWED those columns — so the later error_rate /
// avg_ms expressions re-summed the ALIASES (sum(sum(...))), tripping CH's
// nested-aggregate guard. Fix: alias the totals c_calls / c_errors so the
// compound expressions still reference the raw columns. Scan stays positional,
// so the alias rename is invisible to the Go side.
//
// Pencere yüzdeliği bu tablodan hesaplanamaz: satırda yalnız 5 dakikalık kovanın
// bitmiş p50/p95/p99 değeri var, birleştirilebilir durum yok. max(p50_ms) pencerenin
// p50'si diye sunuluyordu (ölçüm: ortalama 1071 ms iken p50 = p95 = p99 = 2663 ms).
// Artık p50 okunmaz; p95/p99 ne iseler o adla döner: en yüksek 5 dk değeri.
func serviceCallersAggSQL(limit int, cluster bool) string {
	cl := "''" // v0.10.2584 — kolon yoksa boş
	if cluster {
		cl = "anyIf(caller_cluster, caller_cluster != '')"
	}
	return fmt.Sprintf(`
		SELECT caller_service,
		       caller_host,
		       caller_instance,
		       client_address,
		       user_agent,
		       sum(calls)                                              AS c_calls,
		       sum(errors)                                             AS c_errors,
		       sum(errors) * 100.0 / nullIf(sum(calls), 0)             AS error_rate,
		       sum(sum_duration_ns) / nullIf(sum(calls), 0) / 1e6      AS avg_ms,
		       max(p95_ms)                                             AS max_5m_p95_ms,
		       max(p99_ms)                                             AS max_5m_p99_ms,
		       toInt64(max(last_seen_ns))                              AS last_seen_ns,
		       %s                                                      AS caller_cluster
		FROM service_callers_5m FINAL
		WHERE service = ?
		  AND time_bucket >= ?
		  AND time_bucket < ?
		GROUP BY caller_service, caller_host, caller_instance,
		         client_address, user_agent
		ORDER BY c_calls DESC
		LIMIT %d
		SETTINGS max_execution_time = 10`, cl, limit)
}

// ReadServiceCallersAgg reads the callers rollup (CallerRow) from
// the MV. Bucket-aligns the lower bound (the standard *_5m
// idiom) and reads with FINAL so ReplacingMergeTree version
// dedup is honoured. Sub-second even at billion-span scale —
// the prior raw-spans self-join could exceed 30s.
func (s *Store) ReadServiceCallersAgg(
	ctx context.Context, service string, from, to time.Time, limit int,
) ([]CallerRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	from, to = callersWindow(from, to)
	rows, err := s.conn.Query(ctx, serviceCallersAggSQL(limit, callersClusterCol.Load()), service, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CallerRow{}
	for rows.Next() {
		var r CallerRow
		var errRate, avgMs, maxP95, maxP99 *float64
		if err := rows.Scan(
			&r.CallerService, &r.CallerHost, &r.CallerInstance,
			&r.ClientAddress, &r.UserAgent,
			&r.Calls, &r.Errors, &errRate, &avgMs,
			&maxP95, &maxP99,
			&r.LastSeenNs, &r.CallerCluster,
		); err != nil {
			return nil, err
		}
		r.ErrorRate = safeF(errRate)
		r.AvgMs = safeF(avgMs)
		r.Max5mP95Ms = safeF(maxP95)
		r.Max5mP99Ms = safeF(maxP99)
		out = append(out, r)
	}
	return out, rows.Err()
}

// callerSummaryCap — servis özetinde dönen çağıran servis tavanı. Genel toplamlar
// (pencere fonksiyonu) LIMIT'ten önce hesaplanır, tavandan etkilenmez.
const callerSummaryCap = 500

// callerClusterCap — bir çağıranın adıyla dönen cluster sayısı.
const callerClusterCap = 50

// serviceCallerSummarySQL — çağıran SERVİS başına toplamlar. Kırılım sorgusu
// (serviceCallersAggSQL) LIMIT'lidir; ondan toplanan servis değeri liste kesildiğinde
// eksik kalır ve az çağıran servis hiç görünmez. Burada iç GROUP BY kırılımla aynı
// beşli, dış GROUP BY servis; süre yüzdelikleri yine en yüksek 5 dk değeridir.
// Takma adlar kolon adlarını gölgelemez (CH 184).
func serviceCallerSummarySQL(cluster bool) string {
	cl := "emptyArrayString()"
	if cluster {
		cl = fmt.Sprintf("groupUniqArrayIf(%d)(caller_cluster, caller_cluster != '')", callerClusterCap)
	}
	return fmt.Sprintf(`
		SELECT caller_service, s_calls, s_errors, s_dur_ns,
		       s_p95_ms, s_p99_ms, s_last_ns,
		       s_instances, s_rows, s_err_rows, s_clusters,
		       sum(s_calls) OVER ()     AS t_calls,
		       sum(s_errors) OVER ()    AS t_errors,
		       sum(s_instances) OVER () AS t_instances,
		       sum(s_rows) OVER ()      AS t_rows,
		       count() OVER ()          AS t_services
		FROM (
			SELECT caller_service,
			       sum(c_calls)           AS s_calls,
			       sum(c_errors)          AS s_errors,
			       sum(c_dur_ns)          AS s_dur_ns,
			       max(c_p95_ms)          AS s_p95_ms,
			       max(c_p99_ms)          AS s_p99_ms,
			       toInt64(max(c_last_ns)) AS s_last_ns,
			       uniqExactIf(c_instance, c_instance != '') AS s_instances,
			       count()                AS s_rows,
			       countIf(c_errors > 0)  AS s_err_rows,
			       arraySort(groupUniqArrayArray(%d)(c_clusters)) AS s_clusters
			FROM (
				SELECT caller_service,
				       if(caller_host != '', caller_host, caller_instance) AS c_instance,
				       sum(calls)           AS c_calls,
				       sum(errors)          AS c_errors,
				       sum(sum_duration_ns) AS c_dur_ns,
				       max(p95_ms)          AS c_p95_ms,
				       max(p99_ms)          AS c_p99_ms,
				       max(last_seen_ns)    AS c_last_ns,
				       %s AS c_clusters
				FROM service_callers_5m FINAL
				WHERE service = ?
				  AND time_bucket >= ?
				  AND time_bucket < ?
				GROUP BY caller_service, caller_host, caller_instance,
				         client_address, user_agent
			)
			GROUP BY caller_service
		)
		ORDER BY s_calls DESC, caller_service
		LIMIT %d
		SETTINGS max_execution_time = 10`, callerClusterCap, cl, callerSummaryCap)
}

// callersWindow — iki okumanın ortak penceresi: alt sınır 5 dk kovaya hizalı.
func callersWindow(from, to time.Time) (time.Time, time.Time) {
	if from.IsZero() {
		from = time.Now().Add(-1 * time.Hour)
	}
	if to.IsZero() {
		to = time.Now()
	}
	return from.Truncate(5 * time.Minute), to
}

// CallerServiceSummary — bir çağıran servisin penceredeki toplamı. Rows / ErrorRows:
// kaç kırılım satırı var, kaçında hata var (kırılım listesinin LIMIT'inden bağımsız).
type CallerServiceSummary struct {
	CallerService string   `json:"callerService"`
	Clusters      []string `json:"clusters"`
	Instances     uint64   `json:"instances"`
	Calls         uint64   `json:"calls"`
	Errors        uint64   `json:"errors"`
	ErrorRate     float64  `json:"errorRate"`
	AvgMs         float64  `json:"avgMs"`
	Max5mP95Ms    float64  `json:"max5mP95Ms"`
	Max5mP99Ms    float64  `json:"max5mP99Ms"`
	LastSeenNs    int64    `json:"lastSeenNs"`
	Rows          uint64   `json:"rows"`
	ErrorRows     uint64   `json:"errorRows"`
}

// CallerTotals — bütün çağıranların toplamı (servis tavanından bağımsız).
type CallerTotals struct {
	Calls     uint64 `json:"calls"`
	Errors    uint64 `json:"errors"`
	Services  uint64 `json:"services"`
	Instances uint64 `json:"instances"`
	Rows      uint64 `json:"rows"`
}

// ReadServiceCallerSummary — service_callers_5m'den çağıran servis başına toplamlar.
func (s *Store) ReadServiceCallerSummary(
	ctx context.Context, service string, from, to time.Time,
) ([]CallerServiceSummary, CallerTotals, error) {
	var tot CallerTotals
	from, to = callersWindow(from, to)
	rows, err := s.conn.Query(ctx, serviceCallerSummarySQL(callersClusterCol.Load()), service, from, to)
	if err != nil {
		return nil, tot, err
	}
	defer rows.Close()
	out := []CallerServiceSummary{}
	for rows.Next() {
		var r CallerServiceSummary
		var durNs uint64
		var p95, p99 float64
		if err := rows.Scan(
			&r.CallerService, &r.Calls, &r.Errors, &durNs,
			&p95, &p99, &r.LastSeenNs,
			&r.Instances, &r.Rows, &r.ErrorRows, &r.Clusters,
			&tot.Calls, &tot.Errors, &tot.Instances, &tot.Rows, &tot.Services,
		); err != nil {
			return nil, tot, err
		}
		if r.Calls > 0 {
			r.ErrorRate = float64(r.Errors) * 100 / float64(r.Calls)
			r.AvgMs = float64(durNs) / float64(r.Calls) / 1e6
		}
		r.Max5mP95Ms, r.Max5mP99Ms = safeF(&p95), safeF(&p99)
		if r.Clusters == nil {
			r.Clusters = []string{}
		}
		out = append(out, r)
	}
	return out, tot, rows.Err()
}

// callerStats is the part shared by both sources of the inbound-callers backtrace for a
// service. A row is a unique combination of (caller service × caller pod /
// instance × client address × user agent) that has invoked the
// inspected service over the requested window, plus RED stats.
//
// Caller service / host / instance come from the PARENT span's
// resource attributes via a self-join on (trace_id, parent_id);
// client.address and user_agent.original are read directly off
// the receiving (server) span.
type callerStats struct {
	CallerService  string  `json:"callerService"`
	CallerHost     string  `json:"callerHost"`
	CallerInstance string  `json:"callerInstance"`
	CallerCluster  string  `json:"callerCluster"` // v0.10.2584 — çağıran span'in cluster'ı ('' = bilinmiyor)
	ClientAddress  string  `json:"clientAddress"`
	UserAgent      string  `json:"userAgent"`
	Calls          uint64  `json:"calls"`
	Errors         uint64  `json:"errors"`
	ErrorRate      float64 `json:"errorRate"`
	AvgMs          float64 `json:"avgMs"`
	LastSeenNs     int64   `json:"lastSeenNs"`
}

// CallerRow — service_callers_5m satırı. Max5m*: penceredeki 5 dakikalık
// kovaların en yüksek p95 / p99'u; pencerenin yüzdeliği DEĞİL (o ham span ister).
type CallerRow struct {
	callerStats
	Max5mP95Ms float64 `json:"max5mP95Ms"`
	Max5mP99Ms float64 `json:"max5mP99Ms"`
}

// CallerSpanRow — ham spans okuması: yüzdelikler pencerenin tamamından
// hesaplanır, CallerRow'un en yüksek 5 dk değerleriyle aynı şey değildir.
type CallerSpanRow struct {
	callerStats
	P50Ms float64 `json:"p50Ms"`
	P95Ms float64 `json:"p95Ms"`
	P99Ms float64 `json:"p99Ms"`
}

// ServiceCallers returns the inbound-callers backtrace for `service`
// over [from,to]. Each row identifies a distinct caller pod /
// instance + client IP combination so the operator can answer "who
// is hammering me right now". Self-join on (trace_id, parent_id) so
// caller pod / host comes from the calling span's resource attrs;
// client.address + user_agent.original come from the receiving
// (server) span itself, so even traces missing the parent edge
// still surface the IP-level identity.
//
// Performance posture:
//   - The receiving-side filter (service_name = ?) limits the LEFT
//     side aggressively — typically a small fraction of the spans.
//   - The right side is constrained by trace_id IN (LEFT.trace_id)
//     so ClickHouse can use the trace_id skip index instead of a
//     full window scan.
//   - v0.9.1285 — the parent side is a GLOBAL join over a
//     time-bounded subquery, not a bare `JOIN spans` with the
//     bounds in the WHERE. `spans` is Distributed with a rand()
//     sharding key, so a non-GLOBAL join resolves each trace
//     against one shard's slice only; and the bound has to live in
//     the joined subquery's WHERE to prune (see repeats.go for the
//     measured 22.69M→75.65K rows on the ON-clause variant).
//   - GROUP BY columns are all low-cardinality lookups extracted
//     once in the LEFT subquery; aggregation happens on a few
//     thousand rows in the typical case.
func (s *Store) ServiceCallers(
	ctx context.Context, service string, from, to time.Time, limit int,
) ([]CallerSpanRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.conn.Query(ctx, `
		WITH child AS (
		  SELECT trace_id, parent_id, time, duration, status_code,
		         attr_values[indexOf(attr_keys, 'client.address')]      AS client_addr,
		         attr_values[indexOf(attr_keys, 'user_agent.original')] AS user_agent
		  FROM spans
		  WHERE service_name = ?
		    AND time >= ? AND time <= ?
		    AND parent_id != '' AND parent_id != '0000000000000000'
		)
		SELECT
		  p.service_name AS caller_service,
		  p.host_name    AS caller_host,
		  ifNull(p.res_values[indexOf(p.res_keys, 'service.instance.id')], '') AS caller_instance,
		  c.client_addr  AS client_address,
		  c.user_agent   AS user_agent,
		  count()                                          AS calls,
		  countIf(c.status_code = 'error')                 AS errors,
		  countIf(c.status_code = 'error') / count() * 100 AS error_rate,
		  avg(c.duration) / 1e6                            AS avg_ms,
		  quantile(0.50)(c.duration) / 1e6                 AS p50_ms,
		  quantile(0.95)(c.duration) / 1e6                 AS p95_ms,
		  quantile(0.99)(c.duration) / 1e6                 AS p99_ms,
		  toUnixTimestamp64Nano(max(c.time))               AS last_seen_ns
		FROM child c
		GLOBAL INNER JOIN (
		  SELECT trace_id, span_id, service_name, host_name, res_keys, res_values
		  FROM spans
		  WHERE time >= ? AND time <= ?
		) AS p ON p.trace_id = c.trace_id AND p.span_id = c.parent_id
		WHERE p.trace_id GLOBAL IN (SELECT trace_id FROM child)
		  AND p.service_name != ?
		GROUP BY caller_service, caller_host, caller_instance, client_address, user_agent
		ORDER BY calls DESC
		LIMIT ?
		SETTINGS max_execution_time = 25,
		         join_use_nulls = 0,
		         `+s.shardSkipSetting()+`,
		         distributed_product_mode = 'global'`,
		service, from, to,
		from, to, service,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []CallerSpanRow{}
	for rows.Next() {
		var r CallerSpanRow
		if err := rows.Scan(
			&r.CallerService, &r.CallerHost, &r.CallerInstance,
			&r.ClientAddress, &r.UserAgent,
			&r.Calls, &r.Errors, &r.ErrorRate,
			&r.AvgMs, &r.P50Ms, &r.P95Ms, &r.P99Ms,
			&r.LastSeenNs,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
