package api

// hosts_system_metric.go — Windows ajanı Faz 1, VM yarısı (operatör kararı
// 2026-12-15, seçenek 2): yalnız hostmetrics (system.*) basan host
// VictoriaMetrics-birincil kurulumda da /hosts'ta görünür.
//
// Kaynak kuralı: system.* satırları sayfanın GERİ KALANIYLA AYNI kaynaktan
// okunur (metricSourceFor). CH kurulumunda chstore.GetHosts metric_points'i
// okur; VM kurulumunda buildHostsMetric bu dosyayı çağırır. İki kaynak
// BİRLEŞTİRİLMEZ → her iki depoda veri olsa da host bir kez sayılır,
// yapılandırılmış metrik kaynağı kazanır. Türetme CH yoluyla ortaktır
// (chstore.MergeHostSystem / SystemTrendPoint).
//
// Etiket çözümü (vmetrics.ResolveHostSysLabels) metrik başına; sonuç
// hostSysPlanTTL boyunca önbellekte. Maliyet: çözüm ≤ 3 MetricExists + ≤ 3
// /api/v1/labels (5 dk'da bir); sayfa başına ≤ 3 QueryMetric, seri sayısı
// host × ≤ 4 durum, ≤ 6 sa pencere, ≤ 60 nokta, 60 sn sunucu önbelleği.

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// hostSysPlan — üç metriğin çözümü; OK olmayan metrik okunmaz.
type hostSysPlan struct {
	CPU, MemUse, MemUtil vmetrics.HostSysLabels
}

// Note — yanıt başlığı için özet ("" = not yok).
func (p hostSysPlan) Note() string {
	var notes []string
	for _, l := range []vmetrics.HostSysLabels{p.CPU, p.MemUse, p.MemUtil} {
		if l.Note != "" {
			notes = append(notes, l.Metric+": "+l.Note)
		}
	}
	return strings.Join(notes, " | ")
}

const (
	hostSysPlanTTL    = 5 * time.Minute
	hostSysLabelSince = 6 * time.Hour
	// hostSysNoteHeader — çözüm notu (ör. host etiketi yok / noktalı):
	// gövde şekli değişmez, sayfa bozulmaz; operatör DevTools'ta görür.
	hostSysNoteHeader = "X-Coremetry-Host-Metrics"
)

var hostSysPlans = struct {
	sync.Mutex
	m map[string]hostSysPlanEntry
}{m: map[string]hostSysPlanEntry{}}

type hostSysPlanEntry struct {
	plan hostSysPlan
	at   time.Time
}

// resetHostSysPlans — testler.
func resetHostSysPlans() {
	hostSysPlans.Lock()
	hostSysPlans.m = map[string]hostSysPlanEntry{}
	hostSysPlans.Unlock()
}

// hostSysPlanFor — kaynak adına göre önbellekli çözüm. Hata önbelleğe
// girmez.
func hostSysPlanFor(ctx context.Context, src metricSource) (hostSysPlan, error) {
	key := src.Name()
	hostSysPlans.Lock()
	e, ok := hostSysPlans.m[key]
	hostSysPlans.Unlock()
	if ok && time.Since(e.at) < hostSysPlanTTL {
		return e.plan, nil
	}
	plan, err := resolveHostSysPlan(ctx, src)
	if err != nil {
		return hostSysPlan{}, err
	}
	hostSysPlans.Lock()
	hostSysPlans.m[key] = hostSysPlanEntry{plan: plan, at: time.Now()}
	hostSysPlans.Unlock()
	return plan, nil
}

func resolveHostSysPlan(ctx context.Context, src metricSource) (hostSysPlan, error) {
	resolve := func(name string) (vmetrics.HostSysLabels, error) {
		ok, err := src.MetricExists(ctx, name)
		if err != nil || !ok {
			return vmetrics.HostSysLabels{Metric: name}, err
		}
		keys, err := src.MetricAttrKeys(ctx, name, "", hostSysLabelSince)
		if err != nil {
			return vmetrics.HostSysLabels{Metric: name}, err
		}
		return vmetrics.ResolveHostSysLabels(name, keys), nil
	}
	var p hostSysPlan
	var err error
	if p.CPU, err = resolve(chstore.HostSysCPUUtil); err != nil {
		return p, err
	}
	if p.MemUse, err = resolve(chstore.HostSysMemUse); err != nil {
		return p, err
	}
	if p.MemUtil, err = resolve(chstore.HostSysMemUtil); err != nil {
		return p, err
	}
	return p, nil
}

// setHostSysNote — VM yolunda çözüm notunu yanıt başlığına yazar
// (serveCached'den ÖNCE; çözüm önbellekli olduğu için ucuz).
func setHostSysNote(ctx context.Context, w http.ResponseWriter, src metricSource) {
	if src.Name() == metricSourceCH {
		return
	}
	if p, err := hostSysPlanFor(ctx, src); err == nil {
		if n := p.Note(); n != "" {
			w.Header().Set(hostSysNoteHeader, n)
		}
	}
}

// hostSystemRowsMetric — chstore.hostSystemRows'un seam karşılığı.
func hostSystemRowsMetric(ctx context.Context, src metricSource, plan hostSysPlan, from, to time.Time, step int) ([]chstore.HostSystemRow, error) {
	var cpu, mem, util []chstore.SpanMetricSeries
	var err error
	if plan.CPU.OK() {
		if cpu, err = src.QueryMetric(ctx, vmetrics.HostSysCPUFilter(plan.CPU, "", true, from, to, step, hostsMetricMaxPoints)); err != nil {
			return nil, err
		}
	}
	if plan.MemUse.OK() {
		if mem, err = src.QueryMetric(ctx, vmetrics.HostSysMemFilter(plan.MemUse, "", false, from, to, step, hostsMetricMaxPoints)); err != nil {
			return nil, err
		}
	}
	if plan.MemUtil.OK() {
		if util, err = src.QueryMetric(ctx, vmetrics.HostSysUtilFilter(plan.MemUtil, from, to, step, hostsMetricMaxPoints)); err != nil {
			return nil, err
		}
	}
	return foldHostSysSeries(cpu, mem, util), nil
}

// foldHostSysSeries — SAF: üç sorgunun serileri → host başına satır.
// cpu GroupKey [host] = CPU'lar üzerinde ortalama idle; mem GroupKey
// [host, durum]; util GroupKey [host]. Her serinin SON noktası okunur
// (CH yolunun argMax(value, time)'ı).
func foldHostSysSeries(cpu, mem, util []chstore.SpanMetricSeries) []chstore.HostSystemRow {
	at := map[string]*chstore.HostSystemRow{}
	get := func(ser chstore.SpanMetricSeries) (*chstore.HostSystemRow, chstore.SpanMetricPoint, bool) {
		h := groupKeyAt(ser, 0)
		p, ok := latestPoint(ser)
		if h == "" || !ok {
			return nil, p, false
		}
		r := at[h]
		if r == nil {
			r = &chstore.HostSystemRow{Host: h}
			at[h] = r
		}
		if t := time.Unix(0, p.Time); t.After(r.LastSeen) {
			r.LastSeen = t
		}
		return r, p, true
	}
	for _, ser := range cpu {
		if r, p, ok := get(ser); ok {
			r.CPUIdle, r.HasCPU = p.Value, true
		}
	}
	for _, ser := range mem {
		r, p, ok := get(ser)
		if !ok {
			continue
		}
		st := groupKeyAt(ser, 1)
		if st == "used" {
			r.MemUsed += p.Value
		}
		for _, s := range vmetrics.HostSysMemStates {
			if st == s {
				r.MemTotal += p.Value
			}
		}
	}
	for _, ser := range util {
		if r, p, ok := get(ser); ok {
			r.MemUtil, r.HasMemUtil = p.Value, true
		}
	}
	out := make([]chstore.HostSystemRow, 0, len(at))
	for _, r := range at {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

// hostSystemTrendMetric — çekmece trendi, yalnız süreç / JVM trendi boşsa
// (chstore.hostSystemTrend'in seam karşılığı). Dakika adımı.
func hostSystemTrendMetric(ctx context.Context, src metricSource, plan hostSysPlan, host string, from, to time.Time) ([]chstore.HostTrendPoint, error) {
	const step = 60
	var cpu, mem []chstore.SpanMetricSeries
	var err error
	if plan.CPU.OK() {
		if cpu, err = src.QueryMetric(ctx, vmetrics.HostSysCPUFilter(plan.CPU, host, false, from, to, step, 0)); err != nil {
			return nil, err
		}
	}
	if plan.MemUse.OK() {
		if mem, err = src.QueryMetric(ctx, vmetrics.HostSysMemFilter(plan.MemUse, host, true, from, to, step, 0)); err != nil {
			return nil, err
		}
	}
	return foldHostSysTrend(cpu, mem), nil
}

// foldHostSysTrend — SAF: tek serilik cpu (ort. idle) ve mem (used)
// sorguları → dakika noktaları, artan sırada.
func foldHostSysTrend(cpu, mem []chstore.SpanMetricSeries) []chstore.HostTrendPoint {
	type acc struct {
		cpuN, memN uint64
		idle, used float64
	}
	by := map[int64]*acc{}
	get := func(ns int64) *acc {
		m := ns / int64(time.Minute)
		a := by[m]
		if a == nil {
			a = &acc{}
			by[m] = a
		}
		return a
	}
	for _, ser := range cpu {
		for _, p := range ser.Points {
			a := get(p.Time)
			a.idle, a.cpuN = p.Value, a.cpuN+1
		}
	}
	for _, ser := range mem {
		for _, p := range ser.Points {
			a := get(p.Time)
			a.used, a.memN = p.Value, a.memN+1
		}
	}
	mins := make([]int64, 0, len(by))
	for m := range by {
		mins = append(mins, m)
	}
	sort.Slice(mins, func(i, j int) bool { return mins[i] < mins[j] })
	out := make([]chstore.HostTrendPoint, 0, len(mins))
	for _, m := range mins {
		a := by[m]
		out = append(out, chstore.SystemTrendPoint(time.Unix(m*60, 0), a.cpuN, a.idle, a.memN, a.used))
	}
	return out
}
