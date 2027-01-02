package chstore

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"
)

// Deploy is one observed (service, service.version) entry. The
// frontend renders one vertical dashed line per Deploy on the
// metric / latency / error charts so an operator can read at a
// glance whether a regression coincides with a deploy.
//
// "Deploy" here is the moment a previously-unseen version of
// the service first emitted a span — that's what an operator
// reads as "the new code shipped". OTel populates
// resource.service.version from the SDK; if your build process
// doesn't set it (no SDK env var, no .ServiceVersion()), there
// will be nothing to show, which is the right answer.
type Deploy struct {
	Service string `json:"service"`
	Version string `json:"version"`
	// TimeUnixNs is the first-seen timestamp of this version
	// in the queried window — the marker position on the chart.
	TimeUnixNs int64 `json:"timeUnixNs"`
	// SpanCount = how many spans this version has produced
	// since first appearance. Helps the UI dim out noise: a
	// version that produced 3 spans is probably a stuck
	// straggler instance, not a real deploy.
	SpanCount int `json:"spanCount"`
	// Source — bkz. RecentDeployEntry.Source (v0.9.1204).
	Source string `json:"source,omitempty"`
}

// RecentDeployEntry is one row from GetRecentDeploys —
// powers the "what changed" page-top banner (v0.5.277).
type RecentDeployEntry struct {
	Service     string `json:"service"`
	Version     string `json:"version"`
	FirstSeenNs int64  `json:"firstSeenNs"`
	SpanCount   uint64 `json:"spanCount"`
	// Source — deploy kaydının nereden öğrenildiği (v0.9.1204):
	// "" = span çıkarımı (versiyon attribute zinciri), "event" =
	// operatör/pipeline kaydı (events kind='deploy'). Event kaynaklı
	// satırlar span taşımaz — SpanCount=0 dürüst değerdir.
	Source string `json:"source,omitempty"`
}

// v0.5.278 — placeholder versions that aren't real deploys.
// v0.5.283 — broadened to cover more Maven/Gradle/Node defaults
// plus unresolved literal placeholders (`${project.version}`).
//
// Operator-reported: Java apps emit Maven's default
// "0.0.1-SNAPSHOT" when devs don't override it, so the deploy
// detector flagged every pod restart as a fresh deploy. Same
// shape for k8s `latest` tags and the "dev" / "unknown"
// placeholders OTel SDKs sometimes default to.
//
// CH-readable form: any version IN this list is excluded from
// the deploy listing. Container.image.tag is consulted as a
// fallback when service.version is empty or placeholder.
const placeholderVersionList = `(
    '', '0.0.1', '0.0.1-SNAPSHOT', '0.1.0-SNAPSHOT',
    '1.0-SNAPSHOT', '1.0.0-SNAPSHOT',
    '${project.version}', '${version}',
    'latest', 'dev', 'unknown', 'snapshot',
    'main', 'master', 'HEAD',
    'null', 'none', 'n/a', 'NULL'
  )`

// effectiveVersionExpr is the SQL fragment that picks a service's VERSION
// per row: its container image tag, nothing else.
//
// v0.10.2564 (operatör kuralı) — bir servisin / deploy'un sürümü HER ZAMAN
// konteyner imaj tag'idir. service.version sürüm DEĞİLDİR: prod'daki JBoss
// servislerinde runtime'ın sürümünü taşır ("2.1.6.Final-redhat-00001") ve
// Problems listesi "deploy 2.1.6.Final-redhat-00001" gösteriyordu. Helm /
// k8s sürüm label'ları da zincirden çıktı. Span'de tag yoksa sürüm
// rollout_events imajından çözülür (resolveDeploys, deploy_image_tag.go) ya
// da HİÇ gösterilmez. Go ikizleri: effectiveVersionKeys (compare_periods.go),
// devops.runningVersionKeys; önyüz ikizi lib/runningVersion.ts.
const effectiveVersionExpr = `
  multiIf(
    res_values[indexOf(res_keys, 'container.image.tag')] NOT IN ` + placeholderVersionList + `,
      res_values[indexOf(res_keys, 'container.image.tag')],
    res_values[indexOf(res_keys, 'k8s.container.image.tag')] NOT IN ` + placeholderVersionList + `,
      res_values[indexOf(res_keys, 'k8s.container.image.tag')],
    ''
  )`

// deployKeyExpr — deploy TESPİT anahtarı (v0.10.2564): imaj tag'i, yoksa
// service.version. Yalnız "bir şey değişti" tetikleyicisidir, ASLA
// gösterilmez: tag'i hiçbir kaynaktan bilinmeyen servis için service.version
// değişimi sürümsüz bir deploy olur (resolveDeploys). service_version_5m'in
// `version` kolonu bu ifadedir; gösterilen sürüm `image_tag` kolonundan.
const deployKeyExpr = `
  multiIf(
    res_values[indexOf(res_keys, 'container.image.tag')] NOT IN ` + placeholderVersionList + `,
      res_values[indexOf(res_keys, 'container.image.tag')],
    res_values[indexOf(res_keys, 'k8s.container.image.tag')] NOT IN ` + placeholderVersionList + `,
      res_values[indexOf(res_keys, 'k8s.container.image.tag')],
    res_values[indexOf(res_keys, 'service.version')] NOT IN ` + placeholderVersionList + `,
      res_values[indexOf(res_keys, 'service.version')],
    ''
  )`

// deployKeyWhere — deployKeyExpr'in dokunduğu anahtarlardan en az biri
// (ham yolların ve MV'nin satır süzgeci).
const deployKeyWhere = `(has(res_keys, 'container.image.tag')
		    OR has(res_keys, 'k8s.container.image.tag')
		    OR has(res_keys, 'service.version'))`

// GetRecentDeploys returns service.version transitions
// first-seen in the requested window, ordered most-recent
// first. Cross-service "what changed" signal for the global
// banner — operator sees "frontend just shipped v1.2.3 14m
// ago" the moment they open ANY page.
//
// CH posture: scans the (service_name, time) primary key
// inside the time bound, then min()s per (service, version)
// pair so a service that's been emitting the same version
// for hours doesn't dominate the result. Limit 20 caps the
// banner footprint; SETTINGS max_execution_time = 5 keeps it
// snappy enough to fire from a global 30s poll.
func (s *Store) recentDeploysInferred(ctx context.Context, since time.Duration, limit int) ([]deployRow, error) {
	if since <= 0 {
		since = 30 * time.Minute
	}
	if limit <= 0 {
		limit = 20
	}
	// v0.5.309 — Operator-reported (test env w/ 3000+ services):
	// /deploys page hit "Failed to load deploys". Two clamps
	// fought it: (a) hard limit at 100 capped /deploys' 500-row
	// request, hiding most rows, and (b) max_execution_time=5
	// was tuned for the 30m banner case — 30-day spans GROUP BY
	// at billion-span scale needs more headroom. Now: cap raised
	// to 2000 (matches handler's hard cap) and timeout scales
	// with `since`: 5s for ≤30m (banner stays snappy), 30s for
	// medium windows, 60s for ≥1d.
	if limit > 2000 {
		limit = 2000
	}
	cutoff := time.Now().Add(-since)
	// v0.9.493 — MV hızlı yol: filo-geneli ham taramanın (aşağıda) iki
	// derdi birden burada kapanır. (1) Perf: banner her sayfanın 30s
	// poll'ünden ateşlenir; ham yol prod'da sürücünün 30s ReadTimeout'una
	// çarpıyordu. (2) Doğruluk: ham sorgunun HAVING first_seen >= cutoff
	// hükmü tarama penceresi == hüküm penceresi olduğu için TOTOLOJİYDİ
	// (v0.9.478'in /deploys'ta düzelttiği sınıf — banner/marker/problem
	// korelasyonu "pencerede yaşayan her sürümü" deploy sanıyordu). MV
	// yolu 24h lookback'le tarar, yalnız pencerede DOĞAN sürümler döner.
	// Ham fallback (48h MV ısınması) eski totolojik davranışıyla kalır —
	// yanlış-pozitif eski durumun aynısı, regresyon değil.
	if s.deployMVCovers(ctx, cutoff.Add(-deployJudgmentLookback)) {
		out, err := s.deploysInWindowFromMV(ctx, cutoff, time.Now(), limit)
		if err == nil {
			return out, nil
		}
		log.Printf("[deploys] recent MV path: %v — falling back to raw spans", err)
	}
	maxExecSec := 5
	if since > time.Hour {
		// v0.9.493 — 30/60s kademeleri sürücü ReadTimeout'unun (30s,
		// v0.8.340) üstündeydi; tavan 25s (GetDeploysInWindow ile aynı).
		maxExecSec = 25
	}
	// v0.5.278 — placeholder filter + image-tag fallback (see
	// effectiveVersionExpr / placeholderVersionList). Operator-
	// reported: Java apps emitting Maven's default
	// "0.0.1-SNAPSHOT" turned every pod restart into a "deploy"
	// in the banner.
	sql := fmt.Sprintf(`
		SELECT
		  service_name,
		  `+deployKeyExpr+` AS version,
		  max(`+effectiveVersionExpr+`) AS tag,
		  toUnixTimestamp64Nano(min(time)) AS first_seen,
		  count() AS span_count
		FROM spans
		WHERE time >= ?
		  AND `+deployKeyWhere+`
		GROUP BY service_name, version
		HAVING version != ''
		   AND first_seen >= ?
		ORDER BY first_seen DESC
		LIMIT ?
		SETTINGS max_execution_time = %d`, maxExecSec)
	return s.scanDeployRows(ctx, sql, cutoff, cutoff.UnixNano(), limit)
}

// scanDeployRows — filo okumalarının ortak yürütücüsü: (service, key, tag,
// first_seen, span_count) satırları. Boş anahtar satır değildir.
func (s *Store) scanDeployRows(ctx context.Context, sql string, args ...any) ([]deployRow, error) {
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []deployRow{}
	for rows.Next() {
		var r deployRow
		if err := rows.Scan(&r.Service, &r.Key, &r.Tag, &r.Ns, &r.Spans); err != nil {
			return nil, err
		}
		if r.Key == "" {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetServiceDeploys returns every distinct service.version
// observed for `service` in the time window, ordered by first
// appearance. Each row carries the first-seen timestamp — the
// position the deploy marker lands on the chart.
//
// Why min(time): in a continuous-deployment shop, an old
// version may have stragglers running for a few minutes after
// the new one ships. Using min(time) per version finds the
// *earliest* moment that version became active — the actual
// deploy timestamp — rather than the moment some pod last saw
// it.
//
// CH posture: the (service_name, time) primary key prunes by
// the time bound; the resource-attribute lookup is a single
// indexOf per row, cheap. Limit 50 is a hard cap so a chatty
// CD pipeline doesn't return thousands of rows.
// DeployImpactStats is one window's worth of RED for a deploy
// comparison (v0.5.189). Always reported as a pair (before /
// after) so the operator can read the delta directly without
// math-by-eye.
type DeployImpactStats struct {
	Count     uint64  `json:"count"`
	RPS       float64 `json:"rps"`
	ErrorRate float64 `json:"errorRate"` // 0..1
	P99Ms     float64 `json:"p99Ms"`
	AvgMs     float64 `json:"avgMs"`
}

// DeployImpact captures a service.version transition's before/
// after RED + computed delta. Surfaced as the "last deploy
// impact" panel on the Service detail page so the operator gets
// a "did the new code regress something?" answer at a glance
// without opening the AI Copilot.
type DeployImpact struct {
	Service      string            `json:"service"`
	Version      string            `json:"version"`
	DeployTimeNs int64             `json:"deployTimeNs"`
	WindowSec    int               `json:"windowSec"`
	Before       DeployImpactStats `json:"before"`
	After        DeployImpactStats `json:"after"`
	// Delta — friendly signed deltas the UI renders as
	// colour-coded chips. Positive = worse, negative = better.
	P99DeltaPct       float64 `json:"p99DeltaPct"`       // % change
	AvgDeltaPct       float64 `json:"avgDeltaPct"`       // % change
	ErrorRateDeltaPct float64 `json:"errorRateDeltaPct"` // absolute pct points (after - before) * 100
}

// DeployDiffMinCalls — iki yanda da bu kadar çağrı yoksa önce/sonra farkı
// hüküm taşımaz.
const DeployDiffMinCalls = 20

// EmptySides — SAF: pencerede hiç span yok mu (önce, sonra). Boş yanla fark
// 0'dan başlar: "p99 0→324ms (+0%)" kıyas değildir.
func (im *DeployImpact) EmptySides() (before, after bool) {
	empty := func(w DeployImpactStats) bool { return w.Count == 0 && w.RPS == 0 }
	return empty(im.Before), empty(im.After)
}

// NoComparisonTR — SAF: bir yan boşsa kıyas yerine yazılan cümle ("" = iki yan
// da dolu).
func (im *DeployImpact) NoComparisonTR() string {
	side := func(w DeployImpactStats) string {
		return fmt.Sprintf("%d span, p99 %.0fms, error %%%.2f", w.Count, w.P99Ms, w.ErrorRate*100)
	}
	switch before, after := im.EmptySides(); {
	case before && after:
		return "öncesinde ve sonrasında trafik yok — kıyas yapılamaz"
	case before:
		return "öncesinde trafik yok — kıyas yapılamaz; sonrası " + side(im.After)
	case after:
		return "sonrasında trafik yok — kıyas yapılamaz; öncesi " + side(im.Before)
	}
	return ""
}

const deployImpactRawSQL = `
		SELECT
		  countIf(time < ?)                                        AS bef_count,
		  countIf(time >= ?)                                       AS aft_count,
		  countIf(time < ?  AND status_code = 'error')             AS bef_err,
		  countIf(time >= ? AND status_code = 'error')             AS aft_err,
		  quantileIf(0.99)(duration, time < ?)  / 1e6              AS bef_p99,
		  quantileIf(0.99)(duration, time >= ?) / 1e6              AS aft_p99,
		  avgIf(duration,            time < ?)  / 1e6              AS bef_avg,
		  avgIf(duration,            time >= ?) / 1e6              AS aft_avg
		FROM spans
		WHERE service_name = ? AND time >= ? AND time <= ?`

// deployImpactSummarySQL — aynı sütunlar service_summary_5m'den (5 dk gren;
// deploy anını içeren kova "sonra"ya sayılır).
const deployImpactSummarySQL = `
		SELECT
		  countMergeIf(span_count_state, time_bucket < ?)          AS bef_count,
		  countMergeIf(span_count_state, time_bucket >= ?)         AS aft_count,
		  countIfMergeIf(error_count_state, time_bucket < ?)       AS bef_err,
		  countIfMergeIf(error_count_state, time_bucket >= ?)      AS aft_err,
		  toFloat64(quantilesTDigestMergeIf(0.5, 0.95, 0.99)(duration_q_state, time_bucket < ?)[3])  / 1e6 AS bef_p99,
		  toFloat64(quantilesTDigestMergeIf(0.5, 0.95, 0.99)(duration_q_state, time_bucket >= ?)[3]) / 1e6 AS aft_p99,
		  sumMergeIf(duration_sum_state, time_bucket < ?)  / bef_count / 1e6 AS bef_avg,
		  sumMergeIf(duration_sum_state, time_bucket >= ?) / aft_count / 1e6 AS aft_avg
		FROM service_summary_5m
		WHERE service_name = ? AND time_bucket >= ? AND time_bucket < ?`

// ComputeDeployImpact runs the side-by-side window comparison
// for one (service, deployTime). Single CH pass via quantileIf /
// countIf gates so before + after come back together without
// two scans. Cost is bounded by the window size (default 10
// min) — at 1B-span/day this is sub-second on the partition-
// pruned spans table.
func (s *Store) ComputeDeployImpact(
	ctx context.Context, service, version string, deployTimeNs int64, windowSec int,
) (*DeployImpact, error) {
	if windowSec <= 0 {
		windowSec = 600
	}
	if windowSec > 6*3600 {
		windowSec = 6 * 3600
	}
	deployT := time.Unix(0, deployTimeNs)
	beforeStart := deployT.Add(-time.Duration(windowSec) * time.Second)
	afterEnd := deployT.Add(time.Duration(windowSec) * time.Second)
	// İnceltilmiş günde ham span'lerin çoğu yok ama hatalıların hepsi duruyor:
	// hata oranı olduğundan yüksek çıkardı. O aralık silinmeyen özetten okunur.
	src, args := deployImpactRawSQL, []any{deployT, deployT, deployT, deployT, deployT, deployT, deployT, deployT, service, beforeStart, afterEnd}
	if full, _, terr := s.TraceFullSince(ctx); terr == nil && beforeStart.Before(full) {
		cut := deployT.Truncate(5 * time.Minute)
		src, args = deployImpactSummarySQL, []any{cut, cut, cut, cut, cut, cut, cut, cut, service, beforeStart.Truncate(5 * time.Minute), afterEnd}
	}
	row := s.telemetryReadConn().QueryRow(ctx, src+`
		SETTINGS max_execution_time = 15,
		         `+s.shardSkipSetting(), args...)
	var befCount, aftCount, befErr, aftErr uint64
	var befP99, aftP99, befAvg, aftAvg float64
	if err := row.Scan(&befCount, &aftCount, &befErr, &aftErr,
		&befP99, &aftP99, &befAvg, &aftAvg); err != nil {
		return nil, fmt.Errorf("compute deploy impact: %w", err)
	}
	mkStats := func(c, e uint64, p99, avg float64) DeployImpactStats {
		// v0.9.1095 (MCP smoke'un yakaladığı bug) — boş taraf penceresi:
		// quantileIf/avgIf boş kümede NaN döndürür; Go'nun json.Marshal'ı
		// NaN yazamaz ve Impact taşıyan TÜM cevap gövdesi "unsupported
		// value: NaN" ile düşer (get_deploy_diff'te göründü; Impact'i
		// gömen her API cevabı aynı sınıfta). NaN/Inf burada, kaynağında
		// sıfırlanır — delta hesapları zaten >0 kapılı, 0 tabanı "kıyas
		// yok" anlamını korur (Count=0 zaten yanında taşınıyor).
		st := DeployImpactStats{Count: c, P99Ms: nanToZero(p99), AvgMs: nanToZero(avg)}
		if c > 0 {
			st.ErrorRate = float64(e) / float64(c)
			st.RPS = float64(c) / float64(windowSec)
		}
		return st
	}
	before := mkStats(befCount, befErr, befP99, befAvg)
	after := mkStats(aftCount, aftErr, aftP99, aftAvg)
	out := &DeployImpact{
		Service:      service,
		Version:      version,
		DeployTimeNs: deployTimeNs,
		WindowSec:    windowSec,
		Before:       before,
		After:        after,
	}
	if before.P99Ms > 0 {
		out.P99DeltaPct = (after.P99Ms - before.P99Ms) / before.P99Ms * 100
	}
	if before.AvgMs > 0 {
		out.AvgDeltaPct = (after.AvgMs - before.AvgMs) / before.AvgMs * 100
	}
	out.ErrorRateDeltaPct = (after.ErrorRate - before.ErrorRate) * 100
	return out, nil
}

// nanToZero — JSON-taşınabilirlik kapısı (saf, tablo testli):
// NaN/±Inf → 0. encoding/json bu değerleri YAZAMAZ; tek kaçak float
// tüm cevabı düşürür.
func nanToZero(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// deployLookback (v0.9.205) — bir sürümün pencere İÇİNDE mi başladığını
// ayırt etmek için pencerenin gerisine bakılan tampon. 48h: günlük
// batch servislerinin sessiz aralıklarını da örter; service+time PK
// budaması ile taranan dilim servis-scoped kalır.
const deployLookback = 48 * time.Hour

// serviceDeploysSQL — GetServiceDeploys'un gövdesi; const olarak dışarıda
// ki deploys_test.go pencere-içi-başlangıç sözleşmesini (HAVING
// first_seen_ns >= ?) shape-assert edebilsin (v0.9.205 regresyon pini).
// Arg sırası: service, scanFrom(=from-deployLookback), to, fromNs.
const serviceDeploysSQL = `
		SELECT
			` + deployKeyExpr + `                            AS version,
			max(` + effectiveVersionExpr + `)                AS tag,
			toUnixTimestamp64Nano(min(time))                 AS first_seen_ns,
			count()                                          AS span_count
		FROM spans
		WHERE service_name = ?
		  AND time >= ? AND time <= ?
		  AND ` + deployKeyWhere + `
		GROUP BY version
		HAVING version != ''
		   AND first_seen_ns >= ?
		ORDER BY first_seen_ns ASC
		LIMIT 50
		SETTINGS max_execution_time = 15,
		         `

func (s *Store) serviceDeploysInferred(
	ctx context.Context, service string, from, to time.Time,
) ([]deployRow, error) {
	// v0.5.278 — same placeholder filter + image-tag fallback
	// as GetRecentDeploys. The service detail page's Deploy
	// History panel was the loudest victim of the
	// "0.0.1-SNAPSHOT" Maven default — every restart looked
	// like a deploy.
	//
	// v0.9.205 (operator-reported) — SABİT sürüm sahte marker'ı:
	// image-tag'siz bir serviste zincir service.version'a düşer
	// ("2.1.6.Final-redhat-00001" gibi bir artifact sürümü, hiç
	// değişmez); pencere-içi min(time) her pencerenin SOL KENARINA
	// bir "deploy" işaretçisi basıyordu. Fix: 48h lookback'li tarama +
	// HAVING first_seen >= pencere-başı — yalnız pencere İÇİNDE
	// gerçekten BAŞLAYAN sürümler (gerçek rollout'lar) döner; sabit
	// sürüm lookback'te görünür olduğundan elenir. (GetRecentDeploys
	// banner'ında aynı sınıf vacuous filtre duruyor — ayrı iş.)
	// v0.9.249 — MV fast path when service_version_5m covers the whole
	// lookback; otherwise the raw-spans query below (see
	// deployMVCovers for why the coverage check matters).
	if s.deployMVCovers(ctx, from.Add(-deployLookback)) {
		out, err := s.serviceDeploysFromMV(ctx, service, from, to)
		if err == nil {
			return out, nil
		}
		// Soft-fail to the raw path: a malformed/absent MV must
		// degrade to the slower-but-correct query, not to an error.
		log.Printf("[deploys] MV path %s: %v — falling back to raw spans", service, err)
	}

	sql := serviceDeploysSQL + s.shardSkipSetting()
	out, err := s.scanServiceDeployRows(ctx, service, sql, service, from.Add(-deployLookback), to, from.UnixNano())
	if err != nil {
		return nil, fmt.Errorf("query deploys: %w", err)
	}
	return out, nil
}

// scanServiceDeployRows — tek servis okumalarının yürütücüsü: (key, tag,
// first_seen_ns, span_count) satırları.
func (s *Store) scanServiceDeployRows(ctx context.Context, service, sql string, args ...any) ([]deployRow, error) {
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []deployRow{}
	for rows.Next() {
		r := deployRow{Service: service}
		if err := rows.Scan(&r.Key, &r.Tag, &r.Ns, &r.Spans); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// instanceIdExpr picks a stable per-pod identity from a span's
// resource attributes: k8s.pod.name (the rollout-tracking gold
// standard) → service.instance.id → the host_name column. Empty
// when none are present — the service emits no pod identity, so we
// can't detect pod churn, which is the honest answer (the UI then
// shows nothing rather than a misleading empty rollout list).
const instanceIdExpr = `
  multiIf(
    res_values[indexOf(res_keys, 'k8s.pod.name')] != '',       res_values[indexOf(res_keys, 'k8s.pod.name')],
    res_values[indexOf(res_keys, 'service.instance.id')] != '', res_values[indexOf(res_keys, 'service.instance.id')],
    host_name != '',                                            host_name,
    ''
  )`

// Rollout is one detected pod-churn event — a 5-minute bucket where
// the service's active instance set materially turned over (old pods
// gone + new pods in), i.e. a rollout / restart. Replaces the
// version-bump deploy marker in environments where service.version
// is constant (the common case when the build pipeline doesn't set
// it). v0.8.x — operator-reported: constant service.version made the
// version-based markers pure noise.
type Rollout struct {
	TimeUnixNs    int64    `json:"timeUnixNs"`
	PodsAdded     int      `json:"podsAdded"`
	PodsRemoved   int      `json:"podsRemoved"`
	ActivePods    int      `json:"activePods"`            // active set size after the rollout
	AddedPods     []string `json:"addedPods,omitempty"`   // up to 5 sample ids
	RemovedPods   []string `json:"removedPods,omitempty"` // up to 5 sample ids
	VersionBefore string   `json:"versionBefore,omitempty"`
	// Kind (v0.8.405): "deploy" when the effective version changed
	// across the churn, "restart" when pods were replaced at the SAME
	// version (reschedule / node drain / crash-restart / HPA wave) —
	// the operator-reported false-deploy class. Deploy chips, markers
	// and impact analysis key on "deploy"; restarts render as their
	// own muted event type.
	Kind         string        `json:"kind"`
	VersionAfter string        `json:"versionAfter,omitempty"`
	Impact       *DeployImpact `json:"impact,omitempty"` // before/after RED, filled by the API layer
	// Cluster (v0.10.717, multi-cluster ilkesi) — rollout'un koştuğu cluster
	// (span cluster türevi). Kademeli çıkış her cluster'da ayrı satır;
	// boş = cluster türetilemedi.
	Cluster string `json:"cluster,omitempty"`
	// v0.10.984 (Rollouts v2 P2.3) — rollouts.source="v2" iken satır pod
	// değişiminden DEĞİL rollout_events'ten (KSM) gelir: Source="ksm" +
	// iş yükü kimliği + v1 sözlüğünde durum + replika sayıları. Pod-churn
	// satırında hepsi boş (omitempty → v1 cevabı aynı). KSM satırında
	// PodsAdded = güncel şablondaki replika, PodsRemoved = 0 (KSM emekli pod
	// saymaz), ActivePods = hazır replika; tüketiciler Source'a bakar.
	Source          string `json:"source,omitempty"`
	WorkloadKind    string `json:"workloadKind,omitempty"`
	Namespace       string `json:"namespace,omitempty"`
	Workload        string `json:"workload,omitempty"`
	Status          string `json:"status,omitempty"`
	SpecReplicas    int    `json:"specReplicas,omitempty"`
	UpdatedReplicas int    `json:"updatedReplicas,omitempty"`
}

// RolloutsResult is the GetServiceRollouts payload.
type RolloutsResult struct {
	Service  string    `json:"service"`
	Rollouts []Rollout `json:"rollouts"`
	// VersionConstant is true when the effective service.version never
	// changes across the window — the UI uses it to HIDE the version
	// chip/column so "1.0.0" isn't rendered on every surface.
	VersionConstant bool `json:"versionConstant"`
	// InstancesTracked is false when no pod identity (k8s.pod.name /
	// service.instance.id / host_name) is present, so churn can't be
	// computed — the UI shows nothing rather than a misleading empty.
	InstancesTracked bool `json:"instancesTracked"`
	// Source — v0.10.984: "ksm" = satırlar rollout_events'ten (v2 okuma
	// yolu); boş = pod-churn (v1, JSON'da yok).
	Source string `json:"source,omitempty"`
	// Note — v0.10.984: v2 okumasının sınırı (iş yükü listesi kesildi, span
	// cluster değeri eşlenemedi…); boş = yok.
	Note string `json:"note,omitempty"`
}

// GetServiceRollouts detects pod-churn rollouts for a service by
// reading the DISTINCT active instance set per 5-minute bucket from
// raw spans and diffing consecutive buckets: a rollout is a bucket
// where ≥50% of the previous active pods disappeared AND ≥1 new pod
// appeared (full turnover, not autoscaling jitter). Adjacent churn
// buckets coalesce into one event (a staggered rollout spans a few
// buckets). Also reports whether the effective service.version is
// constant across the window.
//
// CH posture: single-service + time-bound WHERE prunes by the
// (service_name, time) primary key; groupUniqArray over a bucket is
// bounded by pod count (tens), not span count. LIMIT on buckets +
// max_execution_time cap it. At billions-of-spans/day a per-bucket
// distinct-instance scan over a WIDE window could get hot — add a
// service_instances_5m MV if system.query_log flags it; bounded raw
// is fine for the service-detail windows this serves.
func (s *Store) GetServiceRollouts(
	ctx context.Context, service string, from, to time.Time,
) (*RolloutsResult, error) {
	sql := `
		SELECT cl, bucket, groupUniqArrayIf(iid, iid != '') AS pods, argMax(ver, t) AS version, argMax(tag, t) AS tag
		FROM (
			SELECT
				` + s.clusterExpr() + `                    AS cl,
				toStartOfInterval(time, INTERVAL 5 MINUTE) AS bucket,
				time                                       AS t,
				` + instanceIdExpr + `                     AS iid,
				` + deployKeyExpr + `                      AS ver,
				` + effectiveVersionExpr + `               AS tag
			FROM spans
			WHERE service_name = ? AND time >= ? AND time <= ?
		)
		GROUP BY cl, bucket
		ORDER BY cl, bucket ASC
		LIMIT 4000
		SETTINGS max_execution_time = 15,
		         ` + s.shardSkipSetting()
	rows, err := s.telemetryReadConn().Query(ctx, sql, service, from, to)
	if err != nil {
		return nil, fmt.Errorf("query rollouts: %w", err)
	}
	defer rows.Close()

	// v0.10.717 (multi-cluster ilkesi) — kovalar CLUSTER × 5 dk: kademeli
	// çıkışta her cluster'ın pod kümesi ayrı analiz edilir; eskiden
	// cluster'lar arası pod kimlikleri tek kovada karışıyordu.
	var order []string
	byCl := map[string][]rolloutBucket{}
	for rows.Next() {
		var cl string
		var b rolloutBucket
		if err := rows.Scan(&cl, &b.t, &b.pods, &b.version, &b.tag); err != nil {
			return nil, err
		}
		if _, seen := byCl[cl]; !seen {
			order = append(order, cl)
		}
		byCl[cl] = append(byCl[cl], b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return analyzeRolloutsByCluster(service, order, byCl), nil
}

// analyzeRolloutsByCluster — SAF (v0.10.717): cluster başına analyzeRollouts,
// satırlara Cluster damgası, zaman sırasıyla birleştirme. VersionConstant =
// her cluster sabitse; InstancesTracked = herhangi bir cluster'da kimlik varsa.
func analyzeRolloutsByCluster(service string, order []string, byCl map[string][]rolloutBucket) *RolloutsResult {
	if len(order) == 0 {
		return analyzeRollouts(service, nil)
	}
	res := &RolloutsResult{Service: service, Rollouts: []Rollout{}, VersionConstant: true}
	for _, cl := range order {
		part := analyzeRollouts(service, byCl[cl])
		for i := range part.Rollouts {
			part.Rollouts[i].Cluster = cl
		}
		res.Rollouts = append(res.Rollouts, part.Rollouts...)
		res.VersionConstant = res.VersionConstant && part.VersionConstant
		res.InstancesTracked = res.InstancesTracked || part.InstancesTracked
	}
	sort.SliceStable(res.Rollouts, func(i, j int) bool { return res.Rollouts[i].TimeUnixNs < res.Rollouts[j].TimeUnixNs })
	return res
}

// rolloutBucket is one 5-minute slice of a service's active pod set +
// its dominant effective version — the input to analyzeRollouts.
type rolloutBucket struct {
	t       time.Time
	pods    []string
	version string // tespit anahtarı (deployKeyExpr) — gösterilmez
	tag     string // imaj tag'i (v0.10.2564: gösterilen sürüm)
}

// analyzeRollouts is the PURE pod-churn detection over the per-bucket
// active sets (no I/O), split out so the subtle instant-cutover
// windowing is table-testable. See deploys_test.go. v0.8.x.
func analyzeRollouts(service string, buckets []rolloutBucket) *RolloutsResult {
	res := &RolloutsResult{Service: service, Rollouts: []Rollout{}}

	// Version-constancy + instance-availability across the window.
	seenVer := ""
	res.VersionConstant = true
	for _, b := range buckets {
		if len(b.pods) > 0 {
			res.InstancesTracked = true
		}
		if b.version != "" {
			if seenVer == "" {
				seenVer = b.version
			} else if b.version != seenVer {
				res.VersionConstant = false
			}
		}
	}

	// Churn detection. Compare each bucket's active pod set to the set
	// `lookback` buckets EARLIER — not just i-1. An instant cutover
	// (all old pods stop + all new pods start at the same moment, e.g.
	// a process restart) puts the new pods in one single-bucket diff
	// and the gone pods in the NEXT one, so neither adjacent diff alone
	// shows both add + remove. The wider baseline straddles the whole
	// transition. A rollout = ≥50% of the baseline pods gone AND ≥1 new
	// pod present. Detections within `lookback` of the last are the
	// same (staggered) rollout, not a fresh one.
	// v0.8.405 — lookback widened 2→3: presence smoothing (below)
	// carries bucket i-1 into i, which delays a cutover's "old pods
	// gone" signal by one bucket; a 2-bucket baseline then lands ON
	// the mixed transition bucket (new pods already in base → added=0,
	// detection lost). 3 buckets straddles smoothing + transition.
	const lookback = 3 // ≈ a 15-minute rollout window
	lastRolloutIdx := -100
	for i := 1; i < len(buckets); i++ {
		// v0.8.405 (operator-reported: "deploy yapılmasa da deploy
		// algılıyor") — bucket presence means "emitted spans that 5
		// minutes", NOT liveness: a pod quiet for one bucket (low
		// traffic, collector restart, sampling burst) read as
		// "removed", then "added" when it spoke again — a fabricated
		// rollout. Smooth presence over [i-1, i]: one quiet bucket no
		// longer counts as a removal; a real rollout (pods actually
		// replaced for ≥2 buckets) still trips the wider baseline.
		cur := podSetSmoothed(buckets, i)
		if len(cur) == 0 {
			continue
		}
		j := i - lookback
		if j < 0 {
			j = 0
		}
		base := podSetSmoothed(buckets, j)
		if len(base) == 0 {
			continue
		}
		added := podDiff(cur, base)      // in cur, not in baseline
		removed := podDiff(base, cur)    // in baseline, not in cur
		threshold := (len(base) + 1) / 2 // ceil(0.5 * len(base))
		if len(added) < 1 || len(removed) < threshold {
			continue
		}
		if i-lastRolloutIdx <= lookback {
			lastRolloutIdx = i // same (staggered) rollout, already recorded
			continue
		}
		r := Rollout{
			TimeUnixNs:  buckets[i].t.UnixNano(),
			PodsAdded:   len(added),
			PodsRemoved: len(removed),
			ActivePods:  len(cur),
			AddedPods:   podSample(added, 5),
			RemovedPods: podSample(removed, 5),
		}
		r.Kind = "restart"
		if buckets[i].version != "" && buckets[j].version != "" && buckets[i].version != buckets[j].version {
			// v0.10.2564 — gösterilen sürüm imaj tag'i; tag yoksa sürümsüz.
			if buckets[i].tag != "" && buckets[j].tag != "" {
				r.VersionBefore = buckets[j].tag
				r.VersionAfter = buckets[i].tag
			}
			r.Kind = "deploy"
		}
		// v0.9.451 (operator-reported: /deploys'ta olmamış restart —
		// web-fund-bff-pilot 08:30 "+1/-1", OpenShift'te 4 pod da 21
		// Mayıs'tan beri 0 restart'la Running) — bucket varlığı canlılık
		// değil "o 5 dakikada span üretti"dir; ~0.002 core'luk pilot
		// pod 10+ dk susunca tek-bucket yumuşatma (v0.8.405) yetmiyor:
		// susan pod "gitti", yeniden konuşan pod "geldi" okunuyordu.
		// Ayırt edici sinyal pod adındaki ReplicaSet template-hash'i:
		// GERÇEK rollout yeni RS hash'i üretir (k8s pod adı
		// <deploy>-<rs-hash>-<rand5>); eklenen ve giden pod'lar AYNI
		// hash'teyse şablon değişmemiştir → rollout/restart yok,
		// telemetri flıker'ı. Sürüm DEĞİŞTİYSE guard atlanır (deploy
		// kanıtı hash'ten güçlü); hash çıkarılamayan adlarda (host adı,
		// UUID) guard devre dışı — eski davranış.
		if r.Kind == "restart" && sameTemplateHash(added, removed) {
			lastRolloutIdx = i // aynı flıker kuyruğu yeni satır üretmesin
			continue
		}
		res.Rollouts = append(res.Rollouts, r)
		lastRolloutIdx = i
	}
	return res
}

// podSetSmoothed is bucket i's pod set unioned with bucket i-1's
// (v0.8.405): presence = "spoke within the last ~10 minutes", so a
// single quiet bucket can't fabricate a removal. Pure — table-tested.
func podSetSmoothed(buckets []rolloutBucket, i int) map[string]struct{} {
	cur := podSet(buckets[i].pods)
	if i > 0 {
		for p := range podSet(buckets[i-1].pods) {
			cur[p] = struct{}{}
		}
	}
	return cur
}

// podTemplateHash extracts the ReplicaSet pod-template-hash segment
// from a k8s pod name (<deploy>-<rs-hash>-<rand5>): son segment 5
// karakterlik random sonekse sondan ikinci segment hash'tir.
// DeploymentConfig adlarında (<name>-<deployNo>-<rand>) aynı kural
// deploy numarasını yakalar — o da rollout'ta değişir. Uymayan adlar
// (host.name, service.instance.id ilk-8) "" döner → guard devre dışı.
// Saf — tablo-testli.
func podTemplateHash(pod string) string {
	parts := strings.Split(pod, "-")
	if len(parts) < 3 {
		return ""
	}
	last := parts[len(parts)-1]
	if len(last) != 5 || !isLowerAlnum(last) {
		return ""
	}
	hash := parts[len(parts)-2]
	if hash == "" || !isLowerAlnum(hash) {
		return ""
	}
	return hash
}

func isLowerAlnum(s string) bool {
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return len(s) > 0
}

// sameTemplateHash — eklenen ve giden pod kümeleri AYNI template-hash
// kümesini paylaşıyor mu? Guard yalnız İKİ taraf da tamamen
// çıkarılabilir olduğunda uygulanır (kısmi bilgiyle bastırma =
// kaçırılmış gerçek rollout riski).
func sameTemplateHash(added, removed []string) bool {
	ah, ok := hashSet(added)
	if !ok {
		return false
	}
	rh, ok := hashSet(removed)
	if !ok {
		return false
	}
	if len(ah) != len(rh) {
		return false
	}
	for h := range ah {
		if _, in := rh[h]; !in {
			return false
		}
	}
	return true
}

func hashSet(pods []string) (map[string]struct{}, bool) {
	out := make(map[string]struct{}, len(pods))
	for _, p := range pods {
		h := podTemplateHash(p)
		if h == "" {
			return nil, false
		}
		out[h] = struct{}{}
	}
	return out, len(out) > 0
}

func podSet(xs []string) map[string]struct{} {
	m := make(map[string]struct{}, len(xs))
	for _, x := range xs {
		if x != "" {
			m[x] = struct{}{}
		}
	}
	return m
}

// podDiff returns keys in a that are absent from b.
func podDiff(a, b map[string]struct{}) []string {
	var out []string
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

func podSample(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	return xs[:n]
}

// ── service_version_5m fast path (v0.9.249) ─────────────────────────

// serviceVersionMVSQL mirrors serviceDeploysSQL's contract against the
// rollup: same HAVING first_seen >= window-start gate (v0.9.205
// phantom-marker fix), same ordering, same cap. Arg order: service,
// scanFrom(=from-deployLookback), to, fromNs.
const serviceVersionMVSQL = `
	SELECT version,
	       ` + svTagSel + `                                  AS tag,
	       toUnixTimestamp64Nano(minMerge(first_seen_state)) AS first_seen_ns,
	       countMerge(span_count_state)                      AS span_count
	FROM service_version_5m
	WHERE service_name = ?
	  AND time_bucket >= ? AND time_bucket < ?
	GROUP BY version
	HAVING version != ''
	   AND first_seen_ns >= ?
	ORDER BY first_seen_ns ASC
	LIMIT 50
	SETTINGS max_execution_time = 10, `

func (s *Store) serviceDeploysFromMV(
	ctx context.Context, service string, from, to time.Time,
) ([]deployRow, error) {
	out, err := s.scanServiceDeployRows(ctx, service, s.svTagSQL(serviceVersionMVSQL)+s.shardSkipSetting(),
		service, from.Add(-deployLookback), to, from.UnixNano())
	if err != nil {
		return nil, fmt.Errorf("query service_version_5m: %w", err)
	}
	return out, nil
}

// deployMVCovers reports whether service_version_5m holds data going
// back at least as far as `need`.
//
// This gate is the whole reason the MV can ship without a backfill. A
// materialized view only populates from inserts made AFTER it exists,
// so for the first deployLookback (48h) after an upgrade the lookback
// window is partially empty — and a version that was already running
// would have no rows before `from`, making it look like it STARTED
// in the window. That is precisely the v0.9.205 phantom-deploy-marker
// bug, and reading the MV early would re-open it for two days. So
// until the MV's own history spans the lookback, reads stay on the
// raw-spans path (which v0.9.244 already moved off the request's
// critical path).
//
// The probe is GLOBAL, not per-service, on purpose: a service that
// genuinely started emitting an hour ago has a recent min(time_bucket)
// through no fault of the MV, and a per-service check would pin every
// young service to the slow path forever. What we actually want to
// know is how long the MV itself has been running.
//
// v0.9.493 — LATCH KALDIRILDI (verify bulgusu). Eski hâli ilk başarılı
// probe'dan sonra `need`'i HİÇ karşılaştırmadan true dönüyordu; tek
// kapı hem 48h'lik (GetServiceDeploys) hem 24h'lik (pencere/banner)
// ihtiyaçlara hizmet etmeye başlayınca bu iki gerçek hataya dönüştü:
// (1) 24h'lik bir probe MV 24.5 saatlikken kilidi kapatıp 48h'lik yolu
// da erken açıyordu (24-48h sessiz servislerde v0.9.205 hayalet-marker
// sınıfı geri gelirdi), (2) kilitli kapı MV'nin DOĞUMUNDAN eski
// tarihsel pencereleri MV'ye yolluyordu — tamamen-eski pencere boş
// "deploy yok" dönerdi (raw fallback hiç devreye girmeden). Şimdi:
// probe'un EN ESKİ değeri önbelleklenir, her çağrı kendi need'ini onunla
// karşılaştırır. 10 dakikalık tazeleme TTL trim'ini de izler (45 gün
// sonra earliest İLERLER); başarısız probe 1 dakikalık geri çekilmeyle
// tekrar denenir.
// deployMVCoverageProbeSQL — hoisted as a const so deploys_mv_test.go can
// pin WHICH column the gate trusts (v0.9.250).
const deployMVCoverageProbeSQL = `
	SELECT minMerge(first_seen_state) FROM service_version_5m
	SETTINGS max_execution_time = 5, `

// deployMVProbeRefresh — earliest önbelleğinin tazelik penceresi.
const deployMVProbeRefresh = 10 * time.Minute

// deployMVCoverageAnswers — saf karşılaştırma: earliest bilinmiyorsa
// (zero) kapı kapalı; biliniyorsa yalnız need'i kapsıyorsa açık.
func deployMVCoverageAnswers(earliest, need time.Time) bool {
	return !earliest.IsZero() && !earliest.After(need)
}

func (s *Store) deployMVCovers(ctx context.Context, need time.Time) bool {
	s.deployMVMu.Lock()
	defer s.deployMVMu.Unlock()
	fresh := !s.deployMVProbedAt.IsZero() && time.Since(s.deployMVProbedAt) < deployMVProbeRefresh
	// Başarılı probe taze ise sorgusuz cevapla; başarısız (zero) probe
	// 1 dakika geri çekilir ki her deploys okuması warm-up sırasında
	// fazladan sorgu ödemesin.
	if fresh && !s.deployMVEarliest.IsZero() {
		return deployMVCoverageAnswers(s.deployMVEarliest, need)
	}
	if s.deployMVEarliest.IsZero() && !s.deployMVProbedAt.IsZero() && time.Since(s.deployMVProbedAt) < time.Minute {
		return false
	}
	s.deployMVProbedAt = time.Now()

	// minMerge(first_seen_state), NOT min(time_bucket) — v0.9.250.
	// The bucket LABEL overstates coverage by up to one bucket width: a
	// span ingested at 14:58 lands in the bucket named 14:55, so a
	// freshly-created MV reports coverage from 14:55 while its earliest
	// real datum is 14:58. The state's own min is exact.
	var earliest time.Time
	err := s.telemetryReadConn().QueryRow(ctx,
		deployMVCoverageProbeSQL+s.shardSkipSetting()).Scan(&earliest)
	if err != nil {
		// Table missing (pre-migration binary, or an operator dropped
		// it) or CH blip — stay on the raw path, which is always
		// correct.
		return false
	}
	if earliest.IsZero() {
		// MV exists but has no rows yet.
		return false
	}
	if s.deployMVEarliest.IsZero() {
		log.Printf("[deploys] service_version_5m earliest datum %s — MV path serves windows starting after it",
			earliest.UTC().Format(time.RFC3339))
	}
	s.deployMVEarliest = earliest
	return deployMVCoverageAnswers(earliest, need)
}

// GetDeploysInWindow (v0.9.435) — GetRecentDeploys'un PENCERE-sınırlı
// ikizi (/deploys sayfası için). GetRecentDeploys [since, ŞİMDİ] tarar
// ve en yeni N'i tutar — geçmiş bir custom pencerede (to << now) o N
// satırın tamamı to'dan sonra kalıp kırpmada elenebiliyordu (sayfa
// dolu pencerede boş görünürdü — verify bulgusu). Burada hem taramanın
// hem HAVING'in sağ ucu to'ya bağlı; LIMIT pencere İÇİNDE uygulanır.
// Placeholder filtresi + effectiveVersion zinciri birebir aynı.
// deployJudgmentLookback (v0.9.478) — "bu pencerede DOĞDU" hükmü için
// geriye bakış ufku. Operator-reported: 15 dakikalık pencerede tüm filo
// "deploy" görünüyordu — tarama penceresi hüküm penceresiyle AYNI
// olunca min(time) her aktif sürüm için kaçınılmaz pencere içindeydi ve
// HAVING first_seen >= from TOTOLOJİYDİ: sayfa "pencerede yaşayan her
// sürümü" listeliyordu, "pencerede doğan"ı değil. Tarama artık 24 saat
// geriden başlar; ufuktan önce de koşan sürümün first_seen'i from'un
// altına düşer ve elenir. Bilinen kenar: 24+ saat susup aynı sürümle
// geri gelen servis "deploy" sayılır — operasyonel olarak da öyledir
// (bir gün sonra aynı imajı geri açmak bir yayındır).
const deployJudgmentLookback = 24 * time.Hour

// deploysWindowMVSQL (v0.9.493) — GetDeploysInWindow'un MV hızlı yolu:
// serviceVersionMVSQL'in (v0.9.249) FİLO-geneli ikizi. Operator-reported:
// prod'da /deploys 30 saniyede timeout — v0.9.478 lookback'i tarama
// penceresini +24h yapınca filo-geneli HAM spans taraması (satır başına
// 14 indexOf'lu effectiveVersionExpr) sürücünün 30s ReadTimeout'unu
// aşıyordu. MV okuma (service, version, bucket) satırlarına iner.
// Kenar notları (hepsi ≤5dk, 5 dakikalık bucket granülaritesi): span_count
// from'u İÇEREN bucket'ın tamamını sayar (fazla sayım); tarama sınırları
// bucket etiketiyle kesildiğinden to'yu içeren bucket'ta doğan bir sürüm
// first_seen > to ile dönebilir, 24h ufku da ≤5dk kayar. first_seen
// DEĞERİ minMerge ile kesindir (v0.9.250); bulanık olan zaten keyfi 24h
// hüküm ufkudur — kabul edilen yaklaşıklıklar (v0.9.493 verify).
//
// v0.9.1172 — bu notun BİR YARISI kabul edilmiş bir yaklaşıklık değil, düpedüz
// fazla kovaydı ve bedavaya kalkıyor. Üst sınır `<=`ten `<`e döndü: `to` tam
// kova sınırına oturduğunda `<= to` başlangıcı tam to olan kovayı alıyordu,
// yani pencereden SONRA doğan bir sürüm (first_seen ∈ [to, to+5dk)) HAVING'in
// alt kapısını geçip "bu pencerede dağıtıldı" diye listeleniyor, span_count'un
// sumIf'i de o kovayı sayıyordu.
//
// Notun AYAKTA kalan yarısı: hizalanmamış bir `to`'da (11:02) to'yu İÇEREN kova
// (11:00) hâlâ alınır ve içinde 11:01'de doğan bir sürüm first_seen > to ile
// dönebilir. O gerçekten kova granülaritesinin bedeli; from'u içeren kovanın
// tamamen sayılması ve 24h ufkunun ≤5dk kayması da öyle. Değişen tek şey,
// granülariteyle GEREKÇELENDİRİLEMEYEN fazladan bir kovanın kalkması.
const deploysWindowMVSQL = `
	SELECT
	  service_name,
	  version,
	  ` + svTagSel + ` AS tag,
	  toUnixTimestamp64Nano(minMerge(first_seen_state)) AS first_seen,
	  toUInt64(sumIf(finalizeAggregation(span_count_state),
	                 time_bucket >= toStartOfInterval(?, INTERVAL 5 MINUTE))) AS span_count
	FROM service_version_5m
	WHERE time_bucket >= ? AND time_bucket < ?
	GROUP BY service_name, version
	HAVING version != ''
	   AND first_seen >= ?
	ORDER BY first_seen DESC
	LIMIT ?
	SETTINGS max_execution_time = 15, `

func (s *Store) deploysInWindowFromMV(ctx context.Context, from, to time.Time, limit int) ([]deployRow, error) {
	out, err := s.scanDeployRows(ctx, s.svTagSQL(deploysWindowMVSQL)+s.shardSkipSetting(),
		from, from.Add(-deployJudgmentLookback), to, from.UnixNano(), limit)
	if err != nil {
		return nil, fmt.Errorf("query service_version_5m window: %w", err)
	}
	return out, nil
}

func (s *Store) deploysInWindowInferred(ctx context.Context, from, to time.Time, limit int) ([]deployRow, error) {
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	scanFrom := from.Add(-deployJudgmentLookback)
	// v0.9.493 — MV hızlı yol; kapı + soft-fail v0.9.249 deseniyle aynı
	// (kapsama yetmiyorsa ya da MV bozuksa ham yol her zaman doğru).
	if s.deployMVCovers(ctx, scanFrom) {
		out, err := s.deploysInWindowFromMV(ctx, from, to, limit)
		if err == nil {
			return out, nil
		}
		log.Printf("[deploys] window MV path: %v — falling back to raw spans", err)
	}
	horizon := to.Sub(scanFrom)
	maxExecSec := 5
	if horizon > time.Hour {
		// v0.9.493 — tavan 25s: eski 30/60s kademeleri sürücünün 30s
		// ReadTimeout'unun (v0.8.340) ÜSTÜNDEYDİ — sunucu sorguya devam
		// ederken istemci 30. saniyede bağlantıyı kesiyordu (operatörün
		// gördüğü "30 saniye sonra timeout" tam buydu). Taşımanın
		// veremeyeceği süreyi vaat etme; ham yol artık yalnız MV
		// ısınma penceresinin (48h) yedeği.
		maxExecSec = 25
	}
	sql := fmt.Sprintf(`
		SELECT
		  service_name,
		  `+deployKeyExpr+` AS version,
		  max(`+effectiveVersionExpr+`) AS tag,
		  toUnixTimestamp64Nano(min(time)) AS first_seen,
		  countIf(time >= ?) AS span_count
		FROM spans
		WHERE time >= ? AND time <= ?
		  AND `+deployKeyWhere+`
		GROUP BY service_name, version
		HAVING version != ''
		   AND first_seen >= ?
		ORDER BY first_seen DESC
		LIMIT ?
		SETTINGS max_execution_time = %d`, maxExecSec)
	return s.scanDeployRows(ctx, sql, from, scanFrom, to, from.UnixNano(), limit)
}

// ── Deploy event'leri kaynağa terfi (v0.9.1204) ─────────────────────────────
//
// Operatör-bildirimi: prod'da (JBoss WAR deploy'ları) versiyon attribute
// zincirinin hiçbir halkası değişmiyor — span çıkarımı deploy'u hiç
// göremiyor, DeployImpact hiç hesaplanmıyor, RCA'nın "ne değişti" ekseni
// kör. Ürünün v0.5.476'dan beri taşıdığı events(kind='deploy') kanalı
// yalnız grafik marker'ı çiziyordu; artık deploy OKUYAN üç huni
// (GetRecentDeploys / GetServiceDeploys / GetDeploysInWindow) span
// çıkarımı ∪ deploy-event birleşimini döner — banner, marker'lar,
// hipotez, impact ve rollouts bedavaya görür. Problem/anomali
// zenginleştirmesi bu hunileri KULLANMAZ (toplu fetchDeploysByService);
// v0.10.1582'ye dek event'leri hiç görmüyordu, artık aynı kuralla
// (event kazanır) mergeDeployEventsByService ile birleştirir.
//
// Kararlar (operatör onayı): event Label'ı OLDUĞU GİBİ versiyondur
// (parse yok); aynı (service, version) iki kaynaktan gelirse EVENT
// KAZANIR (pipeline kaydı gerçeğin kendisi); event okuması soft-fail —
// events tablosu tökezlerse deploy listesi span çıkarımıyla yaşar.

// deployEventEntries — events(kind='deploy') penceresi. service="" = tüm
// servisler. Servissiz olay deploy OLAMAZ (deploy bir servise olur) — atlanır.
// v0.10.2564: imaj tag'i bilinen görüşmede sürüm tag'dir; tag yoksa olayın
// etiketi sürümdür (v0.10.1582 kararı korunur; resolveDeploys).
func (s *Store) deployEventEntries(ctx context.Context, service string, from, to time.Time) []deployEvent {
	evs, err := s.ListEvents(ctx, EventFilter{
		From: from, To: to, Service: service, Kind: "deploy", Limit: 1000,
	})
	if err != nil {
		log.Printf("[deploys] event kaynağı okunamadı: %v — yalnız span çıkarımı", err)
		return nil
	}
	out := make([]deployEvent, 0, len(evs))
	for _, e := range evs {
		if e.Service == "" {
			continue
		}
		out = append(out, deployEvent{Service: e.Service, Label: strings.TrimSpace(e.Label), Ns: e.Time})
	}
	return out
}

// GetRecentDeploys — banner hunisi: span çıkarımı ∪ rollout imajları ∪
// deploy event'leri (resolveDeploys).
func (s *Store) GetRecentDeploys(ctx context.Context, since time.Duration, limit int) ([]RecentDeployEntry, error) {
	if since <= 0 {
		since = 30 * time.Minute
	}
	if limit <= 0 {
		limit = 20
	}
	inferred, err := s.recentDeploysInferred(ctx, since, limit)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	from := now.Add(-since)
	ev := s.deployEventEntries(ctx, "", from, now)
	return deploysDesc(s.resolveDeploys(ctx, inferred, ev, nil, true, from, now), limit), nil
}

// GetEvidenceDeploys — v0.10.1579: kök-neden işçisinin tik başına TEK
// deploy okuması, en eski çıpanın onset penceresini kapsayacak kadar
// geniş (since). Seçim deploy'un onset'ten önceki 30 dk'da doğmasını
// ister; [now−30m, now] okuması, deploy'dan >~30 dk sonra hâlâ açık bir
// problemin deploy kanıtını her tikte yeniden yazılan hipotezden
// düşürüyordu.
//
// Maliyet sözleşmesi: geniş çıkarım YALNIZ service_version_5m MV'si
// pencereyi kapsıyorsa okunur; MV ısınırken (ya da hata verirse) çıkarım
// bugünkü 30 dk banner okumasına iner — her 30 s'de 24 saatlik ham spans
// taraması yok. Deploy event'leri ve rollout imajları (küçük tablolar) her
// zaman tam pencere.
func (s *Store) GetEvidenceDeploys(ctx context.Context, since time.Duration, limit int) ([]RecentDeployEntry, error) {
	const banner = 30 * time.Minute
	if since <= banner {
		return s.GetRecentDeploys(ctx, since, limit)
	}
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	now := time.Now()
	cutoff := now.Add(-since)
	var inferred []deployRow
	var err error
	wide := false
	if s.deployMVCovers(ctx, cutoff.Add(-deployJudgmentLookback)) {
		if inferred, err = s.deploysInWindowFromMV(ctx, cutoff, now, limit); err == nil {
			wide = true
		} else {
			log.Printf("[deploys] evidence MV path: %v — 30 dk banner okumasına iniliyor", err)
		}
	}
	if !wide {
		if inferred, err = s.recentDeploysInferred(ctx, banner, limit); err != nil {
			return nil, err
		}
	}
	ev := s.deployEventEntries(ctx, "", cutoff, now)
	return deploysDesc(s.resolveDeploys(ctx, inferred, ev, nil, true, cutoff, now), limit), nil
}

// GetDeploysInWindow — pencere hunisi: span çıkarımı ∪ rollout imajları ∪
// deploy event'leri.
func (s *Store) GetDeploysInWindow(ctx context.Context, from, to time.Time, limit int) ([]RecentDeployEntry, error) {
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	inferred, err := s.deploysInWindowInferred(ctx, from, to, limit)
	if err != nil {
		return nil, err
	}
	ev := s.deployEventEntries(ctx, "", from, to)
	return deploysDesc(s.resolveDeploys(ctx, inferred, ev, nil, true, from, to), limit), nil
}

// GetServiceDeploys — servis hunisi (grafik marker'ları + impact
// panelleri): span çıkarımı ∪ rollout imajları ∪ deploy event'leri, zaman
// ASC (PickDeploysAroundStart sözleşmesi).
func (s *Store) GetServiceDeploys(
	ctx context.Context, service string, from, to time.Time,
) ([]Deploy, error) {
	inferred, err := s.serviceDeploysInferred(ctx, service, from, to)
	if err != nil {
		return nil, err
	}
	evs := s.deployEventEntries(ctx, service, from, to)
	return entriesToDeploys(service, s.resolveDeploys(ctx, inferred, evs, []string{service}, false, from, to)), nil
}

// entriesToDeploys — SAF: çözülmüş liste → grafik şekli (zaman ASC).
func entriesToDeploys(service string, in []RecentDeployEntry) []Deploy {
	out := make([]Deploy, 0, len(in))
	for _, e := range in {
		out = append(out, Deploy{
			Service: service, Version: e.Version,
			TimeUnixNs: e.FirstSeenNs, SpanCount: int(e.SpanCount), Source: e.Source,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TimeUnixNs < out[j].TimeUnixNs })
	return out
}
