package mcptools

// query_metrics_runtime.go — 2026-12-03 (operatör: "araçları daha akıllı
// yapalım"): query_metrics'in runtimesig profilinden okuyan aileleri.
//
//	jvm_threads → profilin thread sinyali (JVM thread / .NET thread-pool
//	    thread / Go goroutine / CPython thread) + varsa .NET thread-pool
//	    kuyruğu, pod başına seri (runtimesig.ReadRange — Trace › Metrics ve
//	    runtime dedektörünün AYNI okuması).
//	db_pool → profil HikariCP çözdüyse (runtimesig.hikariOnPods: yalnız
//	    servisin kendi entity pod'ları hikaricp_ serisi taşıyorsa) o seriler,
//	    pod × havuz; çözmediyse ve runtime JVM / bilinmiyorsa JBoss / WildFly
//	    datasource JMX serileri küme Thanos'undan (servis sağlık taramasının
//	    okuyucusu Deps.ServicePods{JBossDS}). Seçim çözülen profile göre;
//	    metrik adına bakılarak aile tahmin edilmez, ikinci çözüm yazılmaz.
//
// Profil Deps.RuntimeSignals'tan (api runtimeSignalReport — /runtime-signals
// ile tek gövde); sinyal okuması Deps.Metrics (VM ya da CH, profilin çözüldüğü
// AYNI kaynak).

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/runtimesig"
	"github.com/cilcenk/coremetry/internal/thanos"
)

// qmMetricsSource — profil okuyucusunun kanıt adı.
func qmMetricsSource(m MetricSource) string {
	if n, ok := m.(interface{ Name() string }); ok && n.Name() == "vm" {
		return evSourceVM
	}
	return evSourceCH
}

// qmProfileQueryText — SAF: profil sinyal okumasının deterministik özeti.
func qmProfileQueryText(res []runtimesig.Resolved, service string, filters []chstore.FilterExpr, podScoped bool, q qmReq) string {
	parts := make([]string, 0, len(res))
	for _, r := range res {
		by := "pod"
		if r.GenLabel != "" {
			by += ", " + r.GenLabel
		}
		parts = append(parts, fmt.Sprintf("%s(%s) BY %s", r.Agg, r.Metric, by))
	}
	where := []string{}
	if !podScoped {
		where = append(where, "service = "+sqlQuote(service))
	}
	if len(filters) > 0 {
		where = append(where, filtersSummary(filters))
	}
	where = append(where, "time >= "+sqlLiteral(q.from), "time < "+sqlLiteral(q.to))
	return "runtimesig.ReadRange[pod = " + strings.Join(runtimesig.PodGroupBy, " | ") + "] " + strings.Join(parts, "; ") +
		" WHERE " + strings.Join(where, " AND ")
}

// qmResolvedKeys — profilde çözülmüş olanlar (sıra korunur).
func qmResolvedKeys(p runtimesig.Profile, keys ...runtimesig.SignalKey) ([]runtimesig.SignalKey, []runtimesig.Resolved) {
	var ks []runtimesig.SignalKey
	var rs []runtimesig.Resolved
	for _, k := range keys {
		if r, ok := p.Get(k); ok {
			ks = append(ks, k)
			rs = append(rs, r)
		}
	}
	return ks, rs
}

// qmCandidateNames — SAF: sinyalin runtime'daki aday adları (boş-sonuç ipucu).
func qmCandidateNames(rt runtimesig.Runtime, k runtimesig.SignalKey) []string {
	if rt == runtimesig.RuntimeUnknown {
		rt = runtimesig.RuntimeJVM
	}
	var out []string
	for _, s := range runtimesig.Mappings(rt)[k] {
		out = append(out, s.Names[len(s.Names)-1])
	}
	return out
}

func qmRuntimeName(rt runtimesig.Runtime) string {
	if rt == runtimesig.RuntimeUnknown {
		return "bilinmiyor"
	}
	return string(rt)
}

// qmPodsToSeries — SAF: PodData → agg adı başına SpanMetricSeries (GroupKey
// [pod] ya da SplitGen'de [pod|havuz]); pod verilmişse yalnız o pod.
func qmPodsToSeries(data []runtimesig.PodData, names map[runtimesig.SignalKey]string, pod string) map[string][]chstore.SpanMetricSeries {
	out := map[string][]chstore.SpanMetricSeries{}
	for _, d := range data {
		if pod != "" && d.Pod != pod {
			continue
		}
		g := d.Pod
		if g == "" {
			g = "(pod etiketi yok)"
		}
		if d.Group != "" {
			g += "|" + d.Group
		}
		for k, name := range names {
			pts := d.Series[k]
			if len(pts) == 0 {
				continue
			}
			s := chstore.SpanMetricSeries{GroupKey: []string{g}, Points: make([]chstore.SpanMetricPoint, len(pts))}
			for i, p := range pts {
				s.Points[i] = chstore.SpanMetricPoint{Time: p.T, Value: p.V}
			}
			out[name] = append(out[name], s)
		}
	}
	return out
}

// ── jvm_threads ─────────────────────────────────────────────────────────

func qmRunThreads(ctx context.Context, b qmBackends, q qmReq, warnings []string) (cosreResult, error) {
	if b.runtimeReport == nil || b.metrics == nil {
		return cosreFail(queryMetricsName, q.echo(), warnings, cosreErrNotConfigured, "runtime profili okuyucusu bağlı değil (Deps.RuntimeSignals / Metrics)"), nil
	}
	if q.env != "" {
		warnings = append(warnings, "env runtime profil okumasında uygulanmaz (/runtime-signals ile aynı kapsam) — seriler ortamdan bağımsız")
	}
	if q.cluster != "" {
		warnings = append(warnings, "cluster runtime profil okumasında uygulanamaz — yok sayıldı")
	}
	source := qmMetricsSource(b.metrics)
	elapsed := stopwatch()
	rctx, cancel := context.WithTimeout(ctx, cosreBudget)
	defer cancel()
	rep, err := b.runtimeReport(rctx, q.service)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return cosreResult{}, ctx.Err()
		}
		return cosreFail(queryMetricsName, q.echo(), warnings, cosreClassify(err), cosreErrMsg("runtime profili okunamadı", err)), nil
	}
	rt := rep.Profile.Runtime
	keys, res := qmResolvedKeys(rep.Profile, runtimesig.SigThreads, runtimesig.SigPoolQueue)
	ev := &cosreEvidence{Source: source, QueryKind: evKindSummary, Window: evWin(q.from, q.to), Env: q.env}
	if len(keys) == 0 {
		ev.DurationMs = elapsed()
		ev.Query = "runtimesig profil: runtime=" + qmRuntimeName(rt) + ", thread sinyali çözülmedi"
		return cosreResult{Tool: queryMetricsName, OK: true, Empty: true, Request: q.echo(), Warnings: warnings, Evidence: ev,
			Message: "veri yok: " + q.service + " runtime profilinde (runtime=" + qmRuntimeName(rt) + ", " + source +
				") thread sinyali çözülmedi — denenen adlar: " + strings.Join(qmCandidateNames(rt, runtimesig.SigThreads), ", ")}, nil
	}
	if rt != runtimesig.RuntimeJVM {
		warnings = append(warnings, "runtime="+qmRuntimeName(rt)+": threads = "+res[0].Metric+" (JVM thread sayısı değil, runtime'ın eşdeğeri)")
	}
	ev.Query = qmProfileQueryText(res, q.service, rep.ScopeFilters, false, q)
	data, notes, err := runtimesig.ReadRange(rctx, b.metrics, q.service, rep.Profile, runtimesig.RangeOpts{
		Keys: keys, Filters: rep.ScopeFilters, From: q.from, To: q.to, MaxPoints: mtStepBudget})
	ev.DurationMs = elapsed()
	for _, n := range notes {
		warnings = append(warnings, "kısmi: "+n)
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return cosreResult{}, ctx.Err()
		}
		r := cosreFail(queryMetricsName, q.echo(), warnings, cosreClassify(err), cosreErrMsg(source+" okuması başarısız", err))
		r.Evidence = ev
		return r, nil
	}
	names := map[runtimesig.SignalKey]string{runtimesig.SigThreads: "threads", runtimesig.SigPoolQueue: "pool_queue"}
	var aggs []qmAgg
	for _, k := range keys {
		aggs = append(aggs, qmAgg{names[k], names[k], "count"})
	}
	if q.pod != "" {
		ev.Query += " | pod = " + sqlQuote(q.pod) + " (seri süzgeci)"
	}
	series, total := qmShapeSpanSeries(qmPodsToSeries(data, names, q.pod), aggs, mtMaxSeries, mtMaxPoints)
	if total > len(series) {
		warnings = append(warnings, fmt.Sprintf("%d seriden en büyük %d'si döndü (tavan %d)", total, len(series), mtMaxSeries))
	}
	ev.Series = intPtr(len(series))
	out := cosreResult{Tool: queryMetricsName, OK: true, Request: q.echo(), Warnings: warnings, Evidence: ev}
	if len(series) == 0 {
		out.Empty = true
		out.Message = "veri yok: " + scopeTR([2]string{"servis", q.service}, [2]string{"aile", q.family}, [2]string{"pod", q.pod}) + " için " +
			windowTR(q.from, q.to) + " penceresinde " + res[0].Metric + " serisi yok (" + source + ", pod etiketleri " + strings.Join(runtimesig.PodGroupBy, " | ") + ")"
		return out, nil
	}
	out.Data = map[string]any{"runtime": string(rt), "metric": res[0].Metric, "series": series}
	return out, nil
}

// ── db_pool ─────────────────────────────────────────────────────────────

// qmDBPoolRow — pod × datasource satırı. Değer yoksa alan yok (0 değil).
type qmDBPoolRow struct {
	Pod         string   `json:"pod"`
	Datasource  string   `json:"datasource"`
	Cluster     string   `json:"cluster,omitempty"`
	XA          bool     `json:"xa,omitempty"`
	Active      *float64 `json:"active,omitempty"`
	Available   *float64 `json:"available,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Pending     *float64 `json:"pending,omitempty"`
	UtilPct     *float64 `json:"utilPct,omitempty"`
	PeakUtilPct *float64 `json:"peakUtilPct,omitempty"`
	PeakPending *float64 `json:"peakPending,omitempty"`
}

func qmF64(v float64) *float64 { r := round4(v); return &r }

// qmHikariRows — SAF: Hikari PodData (SplitGen: Group = havuz) → satırlar.
// Değerler pencere SONU (son nokta); tepe kullanım aynı anlı active / max.
func qmHikariRows(data []runtimesig.PodData, pod string) []qmDBPoolRow {
	var rows []qmDBPoolRow
	for _, d := range data {
		if pod != "" && d.Pod != pod {
			continue
		}
		r := qmDBPoolRow{Pod: d.Pod, Datasource: d.Group}
		last := func(k runtimesig.SignalKey) *float64 {
			if p := d.Series[k]; len(p) > 0 {
				return qmF64(p[len(p)-1].V)
			}
			return nil
		}
		r.Active, r.Max, r.Pending = last(runtimesig.SigDBPoolActive), last(runtimesig.SigDBPoolMax), last(runtimesig.SigDBPoolPending)
		if r.Active == nil && r.Max == nil && r.Pending == nil {
			continue
		}
		if r.Active != nil && r.Max != nil && *r.Max > 0 {
			r.UtilPct = qmF64(100 * *r.Active / *r.Max)
		}
		maxAt := map[int64]float64{}
		for _, p := range d.Series[runtimesig.SigDBPoolMax] {
			maxAt[p.T] = p.V
		}
		peak := -1.0
		for _, p := range d.Series[runtimesig.SigDBPoolActive] {
			if m := maxAt[p.T]; m > 0 && 100*p.V/m > peak {
				peak = 100 * p.V / m
			}
		}
		if peak >= 0 {
			r.PeakUtilPct = qmF64(peak)
		}
		if pp := d.Series[runtimesig.SigDBPoolPending]; len(pp) > 0 {
			mx := pp[0].V
			for _, p := range pp {
				if p.V > mx {
					mx = p.V
				}
			}
			r.PeakPending = qmF64(mx)
		}
		rows = append(rows, r)
	}
	return rows
}

// qmJBossRows — SAF: JBoss DS değer örnekleri (şimdi) → pod × datasource
// satırları. active = in_use (yoksa active yedek — WildFly'da boştakileri de
// sayar), available = AvailableCount, max = active + available (türetilmiş).
func qmJBossRows(samples []thanos.Sample, cluster, pod string) []qmDBPoolRow {
	type key struct {
		pod, ds string
		xa      bool
	}
	vals := map[key]map[string]float64{}
	for _, s := range samples {
		role := thanos.JBossDSRole(s.Labels["__name__"])
		if role == "" {
			continue
		}
		k := key{pod: s.Labels["pod"], ds: s.Labels["data_source"]}
		if k.ds == "" {
			k.ds, k.xa = s.Labels["xa_data_source"], true
		}
		if k.ds == "" || (pod != "" && k.pod != pod) {
			continue
		}
		if vals[k] == nil {
			vals[k] = map[string]float64{}
		}
		vals[k][role] += s.Value
	}
	rows := make([]qmDBPoolRow, 0, len(vals))
	for k, m := range vals {
		r := qmDBPoolRow{Pod: k.pod, Datasource: k.ds, XA: k.xa, Cluster: cluster}
		act, okA := m[thanos.JBossDSInUse]
		if !okA {
			act, okA = m[thanos.JBossDSActive]
		}
		av, okV := m[thanos.JBossDSAvailable]
		if okA {
			r.Active = qmF64(act)
		}
		if okV {
			r.Available = qmF64(av)
		}
		if okA && okV && act+av > 0 {
			r.Max = qmF64(act + av)
			r.UtilPct = qmF64(100 * act / (act + av))
		}
		if r.Active == nil && r.Available == nil {
			continue
		}
		rows = append(rows, r)
	}
	return rows
}

// qmSortDBPoolRows — SAF: en dolu önce (kullanım %, sonra bekleyen), tavanlı.
func qmSortDBPoolRows(rows []qmDBPoolRow, max int) ([]qmDBPoolRow, int) {
	v := func(p *float64) float64 {
		if p == nil {
			return -1
		}
		return *p
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if a, b := v(rows[i].UtilPct), v(rows[j].UtilPct); a != b {
			return a > b
		}
		if a, b := v(rows[i].Pending), v(rows[j].Pending); a != b {
			return a > b
		}
		if rows[i].Pod != rows[j].Pod {
			return rows[i].Pod < rows[j].Pod
		}
		return rows[i].Datasource < rows[j].Datasource
	})
	total := len(rows)
	if len(rows) > max {
		rows = rows[:max]
	}
	return rows, total
}

// qmDBPoolSummary — SAF: satırların deterministik özeti (sıralı satırlardan).
func qmDBPoolSummary(rows []qmDBPoolRow, total int) map[string]any {
	m := map[string]any{"rows": total}
	pods, dss := map[string]bool{}, map[string]bool{}
	pending := 0
	for _, r := range rows {
		pods[r.Pod], dss[r.Datasource] = true, true
		if r.Pending != nil && *r.Pending > 0 {
			pending++
		}
	}
	m["pods"], m["datasources"] = len(pods), len(dss)
	if len(rows) > 0 && rows[0].UtilPct != nil {
		m["worstUtilPct"], m["worstPod"], m["worstDatasource"] = *rows[0].UtilPct, rows[0].Pod, rows[0].Datasource
	}
	if pending > 0 {
		m["rowsWithPending"] = pending
	}
	return m
}

func qmRunDBPool(ctx context.Context, b qmBackends, q qmReq, warnings []string) (cosreResult, error) {
	if b.runtimeReport == nil && b.servicePods == nil {
		return cosreFail(queryMetricsName, q.echo(), warnings, cosreErrNotConfigured,
			"datasource okuyucusu bağlı değil (runtime profili ve Thanos pod okuyucusu yok)"), nil
	}
	if q.env != "" {
		warnings = append(warnings, "env datasource okumasında uygulanmaz — havuzlar servisin entity pod'larından seçildi")
	}
	rctx, cancel := context.WithTimeout(ctx, cosreBudget)
	defer cancel()
	elapsed := stopwatch()
	var probed []string
	var rep runtimesig.Report
	if b.runtimeReport != nil {
		var err error
		rep, err = b.runtimeReport(rctx, q.service)
		switch {
		case err != nil && errors.Is(ctx.Err(), context.Canceled):
			return cosreResult{}, ctx.Err()
		case err != nil:
			probed = append(probed, "runtime profili okunamadı ("+truncateRunes(err.Error(), 120)+")")
		}
	} else {
		probed = append(probed, "HikariCP: runtime profili okuyucusu yok")
	}
	if keys, res := qmResolvedKeys(rep.Profile, runtimesig.SigDBPoolActive, runtimesig.SigDBPoolMax, runtimesig.SigDBPoolPending); len(keys) > 0 && b.metrics != nil {
		return qmDBPoolHikari(rctx, ctx, b, q, warnings, rep, keys, res, elapsed)
	}
	if b.runtimeReport != nil && len(probed) == 0 {
		probed = append(probed, fmt.Sprintf("HikariCP: profil çözmedi (servisin %d entity pod'unda hikaricp_ serisi yok; %s)", len(rep.PodNames), qmMetricsSourceOrNone(b.metrics)))
	}
	rt := rep.Profile.Runtime
	switch {
	case rt != runtimesig.RuntimeUnknown && rt != runtimesig.RuntimeJVM:
		probed = append(probed, "JBoss/WildFly datasource: runtime="+string(rt)+", JMX datasource ailesi yalnız JVM'de denenir")
	case b.servicePods == nil:
		probed = append(probed, "JBoss/WildFly datasource: Thanos pod okuyucusu yok")
	default:
		return qmDBPoolJBoss(rctx, ctx, b, q, warnings, probed, elapsed)
	}
	return cosreResult{Tool: queryMetricsName, OK: true, Empty: true, Request: q.echo(), Warnings: warnings,
		Evidence: &cosreEvidence{Source: qmMetricsSourceOrNone(b.metrics), QueryKind: evKindSummary, Window: evWin(q.from, q.to), Env: q.env,
			Query: "runtimesig profil: runtime=" + qmRuntimeName(rt) + "; " + strings.Join(probed, "; "), DurationMs: elapsed()},
		Message: "veri yok: " + q.service + " için bağlantı havuzu bulunamadı — yoklanan: " + strings.Join(probed, "; ")}, nil
}

func qmMetricsSourceOrNone(m MetricSource) string {
	if m == nil {
		return "metrik kaynağı yok"
	}
	return qmMetricsSource(m)
}

func qmDBPoolHikari(rctx, ctx context.Context, b qmBackends, q qmReq, warnings []string, rep runtimesig.Report,
	keys []runtimesig.SignalKey, res []runtimesig.Resolved, elapsed func() int64) (cosreResult, error) {
	source := qmMetricsSource(b.metrics)
	if q.cluster != "" {
		warnings = append(warnings, "cluster HikariCP okumasında uygulanmaz — servisin entity pod'ları okundu")
	}
	pods := rep.PodNames
	if q.pod != "" {
		found := false
		for _, p := range pods {
			found = found || p == q.pod
		}
		if !found {
			return cosreResult{Tool: queryMetricsName, OK: true, Empty: true, Request: q.echo(), Warnings: warnings,
				Message: fmt.Sprintf("veri yok: pod %s, entity deposunda %s servisinin pod'ları arasında değil (%d pod) — HikariCP sorgulanmadı", q.pod, q.service, len(pods))}, nil
		}
		pods = []string{q.pod}
	}
	pf, _ := runtimesig.HikariPodFilter(pods)
	filters := []chstore.FilterExpr{pf}
	ev := &cosreEvidence{Source: source, QueryKind: evKindSummary, Window: evWin(q.from, q.to), Env: q.env,
		Query: qmProfileQueryText(res, q.service, filters, true, q)}
	data, notes, err := runtimesig.ReadRange(rctx, b.metrics, q.service, rep.Profile, runtimesig.RangeOpts{
		Keys: keys, Filters: filters, PodScoped: true, From: q.from, To: q.to, MaxPoints: mtStepBudget, SplitGen: true})
	ev.DurationMs = elapsed()
	for _, n := range notes {
		warnings = append(warnings, "kısmi: "+n)
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return cosreResult{}, ctx.Err()
		}
		r := cosreFail(queryMetricsName, q.echo(), warnings, cosreClassify(err), cosreErrMsg(source+" HikariCP okuması başarısız", err))
		r.Evidence = ev
		return r, nil
	}
	rows, total := qmSortDBPoolRows(qmHikariRows(data, q.pod), mtMaxSeries)
	if total > len(rows) {
		warnings = append(warnings, fmt.Sprintf("%d havuz satırından en dolu %d'i döndü", total, len(rows)))
	}
	ev.Rows = intPtr(len(rows))
	out := cosreResult{Tool: queryMetricsName, OK: true, Request: q.echo(), Warnings: warnings, Evidence: ev}
	if len(rows) == 0 {
		out.Empty = true
		out.Message = "veri yok: " + scopeTR([2]string{"servis", q.service}, [2]string{"pod", q.pod}) + " için " + windowTR(q.from, q.to) +
			" penceresinde HikariCP serisi yok (" + source + ", " + filtersSummary(filters) + ")"
		return out, nil
	}
	out.Data = map[string]any{"pool": "hikaricp", "values": "pencere sonu; peak* pencere tepesi",
		"unavailable": []string{"idle"}, "summary": qmDBPoolSummary(rows, total), "rows": rows}
	return out, nil
}

func qmDBPoolJBoss(rctx, ctx context.Context, b qmBackends, q qmReq, warnings, probed []string, elapsed func() int64) (cosreResult, error) {
	var refs []string
	if q.cluster != "" {
		refs = []string{q.cluster}
	}
	res, err := b.servicePods(rctx, q.service, refs, q.from, q.to, ServicePodsOpts{JBossDS: true})
	ev := &cosreEvidence{Source: evSourceThanos, QueryKind: evKindPromQL, Window: evWin(q.from, q.to), Env: q.env}
	if err != nil {
		ev.DurationMs = elapsed()
		if errors.Is(ctx.Err(), context.Canceled) {
			return cosreResult{}, ctx.Err()
		}
		r := cosreFail(queryMetricsName, q.echo(), warnings, cosreClassify(err), cosreErrMsg("Thanos datasource okuması başarısız", err))
		r.Evidence = ev
		return r, nil
	}
	var rows []qmDBPoolRow
	var pools []DatasourcePool
	var queries, names []string
	switch {
	case !res.Thanos:
		probed = append(probed, "JBoss/WildFly datasource: Thanos Remote Cluster yapılandırılmamış")
	case res.PodsUnknown:
		probed = append(probed, "JBoss/WildFly datasource: entity deposunda servisin pod'u yok — Thanos sorgulanmadı")
	case len(res.Clusters) == 0:
		probed = append(probed, "JBoss/WildFly datasource: servisin pod'u bilinen etkin cluster yok")
	}
	for _, cl := range res.Clusters {
		names = append(names, cl.Name)
		if cl.Query != "" {
			queries = append(queries, cl.Query)
		}
		switch {
		case cl.Err != "":
			probed = append(probed, cl.Name+": pod okuması düştü ("+truncateRunes(cl.Err, 120)+")")
			continue
		case !cl.DSDiscoveryOK:
			probed = append(probed, cl.Name+": datasource keşfi okunamadı "+truncateRunes(cl.DSErr, 120))
			continue
		case len(cl.DSNames) == 0:
			probed = append(probed, cl.Name+": servis pod'larında jboss_/wildfly_ datasources_pool ailesi yok")
			continue
		case cl.DSErr != "":
			probed = append(probed, cl.Name+": datasource değerleri okunamadı ("+truncateRunes(cl.DSErr, 120)+")")
			continue
		}
		rows = append(rows, qmJBossRows(cl.DSSamples, cl.Name, q.pod)...)
		for _, p := range cl.DS {
			p.Name = p.Name + " (" + cl.Name + ")"
			pools = append(pools, p)
		}
	}
	ev.DurationMs = elapsed()
	ev.Query = strings.Join(queries, "\n")
	ev.Cluster = strings.Join(names, ", ")
	rows, total := qmSortDBPoolRows(rows, mtMaxSeries)
	if total > len(rows) {
		warnings = append(warnings, fmt.Sprintf("%d havuz satırından en dolu %d'i döndü", total, len(rows)))
	}
	ev.Rows = intPtr(len(rows))
	out := cosreResult{Tool: queryMetricsName, OK: true, Request: q.echo(), Warnings: warnings, Evidence: ev}
	if len(rows) == 0 {
		out.Empty = true
		what := strings.Join(probed, "; ")
		if q.pod != "" {
			what += "; pod süzgeci " + q.pod + " (servisin datasource satırlarında bu pod yok olabilir)"
		}
		if what == "" {
			what = "datasource satırı yok"
		}
		out.Message = "veri yok: " + q.service + " için bağlantı havuzu bulunamadı — yoklanan: " + what
		return out, nil
	}
	if len(pools) > 10 {
		pools = pools[:10]
	}
	out.Data = map[string]any{"pool": "jboss_jmx", "values": "pencere sonu (anlık); datasources.*Inc pencere artışı",
		"unavailable": []string{"idle", "pending"}, "summary": qmDBPoolSummary(rows, total), "rows": rows, "datasources": pools}
	return out, nil
}
