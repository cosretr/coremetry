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
// etiket okuması (5 dk'da bir). Listenin satır okumaları anlık sorgudur
// (hosts_metric_read.go); bu dosyada çözüm, katlama ve çekmece trendi var.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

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
	hostSysPlanRetry  = 30 * time.Second // düşen çözüm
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
	err  error
	at   time.Time
}

// resetHostSysPlans — testler.
func resetHostSysPlans() {
	hostSysPlans.Lock()
	hostSysPlans.m = map[string]hostSysPlanEntry{}
	hostSysPlans.Unlock()
}

func cachedHostSysPlan(src metricSource) (hostSysPlanEntry, bool) {
	hostSysPlans.Lock()
	defer hostSysPlans.Unlock()
	e, ok := hostSysPlans.m[src.Name()]
	return e, ok
}

// hostSysPlanFor — kaynak adına göre önbellekli çözüm. Hata varsa plan yine
// döner: çözülen metrikler okunur. Yenileme düşerse eldeki tam plan kalır
// (etiket adları değişmez); hata hostSysPlanRetry boyunca yeniden sorulmaz.
func hostSysPlanFor(ctx context.Context, src metricSource) (hostSysPlan, error) {
	old, ok := cachedHostSysPlan(src)
	ttl := hostSysPlanTTL
	if old.err != nil {
		ttl = hostSysPlanRetry
	}
	if ok && time.Since(old.at) < ttl {
		return old.plan, old.err
	}
	next := hostSysPlanEntry{at: time.Now()}
	next.plan, next.err = resolveHostSysPlan(ctx, src)
	if ctx.Err() != nil && next.err != nil {
		return next.plan, next.err // yarıda kesilen istek saklanmaz
	}
	if next.err != nil && ok && old.err == nil {
		log.Printf("[hosts] system.* labels could not be refreshed, keeping the known ones: %v", next.err)
		next.plan, next.err, next.at = old.plan, nil, time.Now().Add(hostSysPlanRetry-hostSysPlanTTL)
	}
	hostSysPlans.Lock()
	hostSysPlans.m[src.Name()] = next
	hostSysPlans.Unlock()
	return next.plan, next.err
}

// forgetFailedHostSysPlan — operatör tazeledi: düşen çözüm yeniden sorulur.
func forgetFailedHostSysPlan(src metricSource) {
	hostSysPlans.Lock()
	defer hostSysPlans.Unlock()
	if e, ok := hostSysPlans.m[src.Name()]; ok && e.err != nil {
		delete(hostSysPlans.m, src.Name())
	}
}

// labelNamesInSource — sınırlı yedeği olan etiket keşfi (yalnız VM): etiket ucu
// büyük ailede düşerse örnek seriden okur (vmetrics/investigate.go).
type labelNamesInSource interface {
	MetricLabelNamesIn(ctx context.Context, metric string, from, to time.Time) ([]string, bool, error)
}

func resolveHostSysPlan(ctx context.Context, src metricSource) (hostSysPlan, error) {
	resolve := func(name string) (vmetrics.HostSysLabels, error) {
		none := vmetrics.HostSysLabels{Metric: name}
		ok, probeErr := src.MetricExists(ctx, name)
		if probeErr == nil && !ok {
			return none, nil
		}
		// Ad ucu düştüyse etiket okuması (kendi yedeğiyle) yine sorulur.
		var err error
		var keys []string
		partial := false
		if in, has := src.(labelNamesInSource); has {
			now := time.Now()
			keys, partial, err = in.MetricLabelNamesIn(ctx, name, now.Add(-hostSysLabelSince), now)
		} else {
			keys, err = src.MetricAttrKeys(ctx, name, "", hostSysLabelSince)
		}
		if err != nil {
			return none, err
		}
		if probeErr != nil && len(keys) == 0 {
			return none, nil // hiçbir seri taşımıyor
		}
		l := vmetrics.ResolveHostSysLabels(name, keys)
		if partial && !l.OK() {
			// Örnekte görülmeyen etiket "yok" demek değildir.
			return none, fmt.Errorf("%s: labels are not in the sample", name)
		}
		return l, nil
	}
	var p hostSysPlan
	var g errgroup.Group
	errs := make([]error, 3)
	for i, m := range []struct {
		name string
		dst  *vmetrics.HostSysLabels
	}{{chstore.HostSysCPUUtil, &p.CPU}, {chstore.HostSysMemUse, &p.MemUse}, {chstore.HostSysMemUtil, &p.MemUtil}} {
		g.Go(func() error {
			*m.dst, errs[i] = resolve(m.name)
			return nil
		})
	}
	_ = g.Wait() // hatalar errs'te
	for _, err := range errs {
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

// setHostSysNote — VM yolunda çözüm notunu yanıt başlığına yazar. Yalnız eldeki
// çözümü okur: her istekte önbellekten ÖNCE koşar, sorgu atmaz (v0.10.2720).
func setHostSysNote(w http.ResponseWriter, src metricSource) {
	if e, ok := cachedHostSysPlan(src); ok && src.Name() != metricSourceCH && e.plan.Note() != "" {
		w.Header().Set(hostSysNoteHeader, e.plan.Note())
	}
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

// hostSystemTrendMetric — çekmece trendinin host düzeyi kolu
// (chstore.hostSystemTrend'in seam karşılığı). Dakika adımı.
//
// Kuyruk düzeltmesi (fikstür bulgusu): bellek eskiden "last" ile okunuyordu
// → last_over_time[5m] son örnekten sonra 5 dk boyunca eski değeri taşıdı,
// CPU o dakikalarda yoktu ve 0 çizildi. Trend artık her seriyi "avg" (kova
// içi örnek; boş kova = nokta yok) ile okur; boş alan nil → grafikte boşluk.
func hostSystemTrendMetric(ctx context.Context, src metricSource, plan hostSysPlan, host string, from, to time.Time) ([]chstore.HostTrendPoint, error) {
	const step = 60
	var cpu, mem, util []chstore.SpanMetricSeries
	var err error
	if plan.CPU.OK() {
		if cpu, err = src.QueryMetric(ctx, vmetrics.HostSysCPUFilter(plan.CPU, host, false, from, to, step, 0)); err != nil {
			return nil, err
		}
	}
	if plan.MemUse.OK() {
		if mem, err = src.QueryMetric(ctx, hostSysTrendMemFilter(plan.MemUse, host, from, to, step)); err != nil {
			return nil, err
		}
	}
	if plan.MemUtil.OK() {
		if util, err = src.QueryMetric(ctx, hostSysTrendUtilFilter(plan.MemUtil, host, from, to, step)); err != nil {
			return nil, err
		}
	}
	return foldHostSysTrend(cpu, mem, util), nil
}

// hostSysTrendMemFilter — SAF: tek host, durum başına seri (toplam bellek
// için), kova içi ortalama (taşıma yok).
func hostSysTrendMemFilter(l vmetrics.HostSysLabels, host string, from, to time.Time, step int) chstore.MetricQueryFilter {
	f := vmetrics.HostSysMemFilter(l, host, false, from, to, step, 0)
	f.Aggregation = "avg"
	f.GroupBy = []string{l.State}
	return f
}

// hostSysTrendUtilFilter — SAF: tek host system.memory.utilization{used}.
func hostSysTrendUtilFilter(l vmetrics.HostSysLabels, host string, from, to time.Time, step int) chstore.MetricQueryFilter {
	f := vmetrics.HostSysUtilFilter(l, from, to, step, 0)
	f.Aggregation = "avg"
	f.GroupBy = nil
	f.Filters = append(f.Filters, chstore.FilterExpr{Key: l.Host, Op: "=", Values: []string{host}})
	return f
}

// foldHostSysTrend — SAF: tek serilik cpu (ort. idle), durum başına mem
// (GroupKey [durum]) ve tek serilik util → dakika noktaları, artan sırada.
// Bir alan o dakikada örneksizse nil kalır (0 değil). Son güvence:
// CPU'nun son örneğinden SONRAKİ kuyrukta, bir önceki dakikanın AYNI
// bellek değerini taşıyan nokta taşımadır (kaynak bir lookback ile
// doldurmuştur) → bellek alanları boşaltılır.
func foldHostSysTrend(cpu, mem, util []chstore.SpanMetricSeries) []chstore.HostTrendPoint {
	by := map[int64]*chstore.SystemTrendMinute{}
	get := func(ns int64) *chstore.SystemTrendMinute {
		m := ns / int64(time.Minute)
		a := by[m]
		if a == nil {
			a = &chstore.SystemTrendMinute{Bucket: time.Unix(m*60, 0)}
			by[m] = a
		}
		return a
	}
	for _, ser := range cpu {
		for _, p := range ser.Points {
			a := get(p.Time)
			a.Idle, a.CPUN = p.Value, a.CPUN+1
		}
	}
	for _, ser := range mem {
		st := groupKeyAt(ser, 0)
		inTotal := false
		for _, s := range vmetrics.HostSysMemStates {
			inTotal = inTotal || st == s
		}
		for _, p := range ser.Points {
			a := get(p.Time)
			if st == "used" {
				a.Used, a.MemN = p.Value, a.MemN+1
			}
			if inTotal {
				a.MemSum += p.Value
			}
		}
	}
	for _, ser := range util {
		for _, p := range ser.Points {
			a := get(p.Time)
			a.Util, a.UtilN = p.Value, a.UtilN+1
		}
	}
	mins := make([]int64, 0, len(by))
	for m := range by {
		mins = append(mins, m)
	}
	sort.Slice(mins, func(i, j int) bool { return mins[i] < mins[j] })
	out := make([]chstore.HostTrendPoint, 0, len(mins))
	lastCPU := -1
	for _, m := range mins {
		p, ok := chstore.SystemTrendPoint(*by[m])
		if !ok {
			continue
		}
		if p.CPUPct != nil {
			lastCPU = len(out)
		}
		out = append(out, p)
	}
	if lastCPU >= 0 {
		prev := out[lastCPU].MemBytes
		for i := lastCPU + 1; i < len(out); i++ {
			cur := out[i].MemBytes
			if cur != nil && prev != nil && *cur == *prev {
				out[i].MemBytes, out[i].MemPct, out[i].MemTotalBytes = nil, nil, nil
			}
			prev = cur
		}
		// Boşalan kuyruk noktaları hiçbir şey taşımıyorsa düşer.
		kept := out[:0]
		for _, p := range out {
			if p.CPUPct != nil || p.MemBytes != nil || p.MemPct != nil {
				kept = append(kept, p)
			}
		}
		out = kept
	}
	return out
}
