package ml

// trace_pods.go — ML trace T3 (v0.10.1759).
//   - trace_pod_outlier: operatör kararı (2026-10-31) kaynak VM server RED
//     aileleri (T1 pinleri) + pod etiketi (k8s_pod_name / pod …, saatte bir
//     keşif); etiket yoksa aile atlanır, hiçbirinde yoksa sessiz + lastError.
//     spanmetrics_1m pod kolonu örneklenmiş span'den türer, KULLANILMAZ.
//     Dwell penceresi üzerinde anlık sorgu: servis × pod istek / hata artışı
//     ve p95; hata oranında log ile aynı podOutliers kuralı, p95'te pod'lar
//     arası medyan+MAD (≥3 pod, ≥1.5× medyan).
//   - trace_change_point: change_point.go çekirdeği, trace ml_series'in
//     endpoint p95 serileri (`|p95`).

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
)

const (
	detTracePodOutlier  = "trace_pod_outlier"
	detTraceChangePoint = "trace_change_point"
)

var podLabelCandidates = []string{"k8s_pod_name", "pod", "k8s_pod", "pod_name", "kubernetes_pod_name"}

// podLatency — bir pod'un p95'i.
type podLatency struct {
	Pod string
	P95 float64
}

// podP95MinGapMs — pod p95'inin medyandan en az bu kadar uzak olması gerekir.
// Prod (30 gün): 1.860 olayın 1.418'inde fark 50 ms'nin altındaydı, çoğu tek
// histogram kovası (5 ms → 10 ms); kullanıcının hissettiği bir yavaşlık değil.
const podP95MinGapMs = 50

// latencyOutliers — SAF: pod'lar arası p95 aykırıları (ms).
func latencyOutliers(pods []podLatency, cfg chstore.MLConfig) []podJudgement {
	if len(pods) < podMinPods {
		return nil
	}
	xs := make([]float64, len(pods))
	for i, p := range pods {
		xs[i] = p.P95
	}
	med, mad := medianMAD(xs)
	eff := effMAD(med, mad)
	var out []podJudgement
	for _, p := range pods {
		z := (p.P95 - med) / eff
		if z >= cfg.CriticalZ && p.P95 >= 1.5*med && p.P95-med >= podP95MinGapMs {
			out = append(out, podJudgement{Pod: p.Pod, Ratio: p.P95, Median: med, Z: z, Pods: len(pods)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Z > out[j].Z })
	return out
}

// tracePodQueries — SAF: (toplam, hata, p95) anlık PromQL, pencere w.
func tracePodQueries(pin anomaly.REDFamilyPin, svc, pod, status string, winSec int) (total, errq, p95 string) {
	by := svc + ", " + pod
	w := fmt.Sprintf("%ds", winSec)
	total = fmt.Sprintf("sum by (%s) (increase(%s[%s]))", by, redSel(pin, partCount), w)
	errq = fmt.Sprintf("sum by (%s) (increase(%s[%s]))", by, redSel(pin, partCount, mRe(status, pin.ServerErr)), w)
	p95 = fmt.Sprintf("histogram_quantile(0.95, sum by (%s, le) (rate(%s[%s])))", by, redSel(pin, partBucket), w)
	return
}

type podFamLabels struct {
	svc, pod, status string
	at               time.Time
	ok               bool
	err              string // keşif hatası; saklanmaz (sonraki tik yeniden dener)
}

// TracePods — trace_pod_outlier + trace_change_point.
type TracePods struct {
	mu     sync.Mutex
	labels map[string]podFamLabels
	// miss — aile → son tikte ölçülemeyişinin nedeni (Unmeasured, runBlind).
	miss map[string]string
	capper
}

func NewTracePods() *TracePods {
	return &TracePods{labels: map[string]podFamLabels{}, capper: capper{daily: map[string]int{}}}
}

func (d *TracePods) Name() string { return "trace_pods" }

func (d *TracePods) Enabled(cfg chstore.MLConfig) bool {
	return cfg.DetectorOn(detTracePodOutlier) || cfg.DetectorOn(detTraceChangePoint)
}

func (d *TracePods) famLabels(ctx context.Context, deps Deps, pin anomaly.REDFamilyPin, from, to time.Time) podFamLabels {
	d.mu.Lock()
	cached, have := d.labels[pin.ID]
	d.mu.Unlock()
	if have && time.Since(cached.at) < time.Hour {
		return cached
	}
	l := podFamLabels{at: time.Now()}
	names, _, err := deps.VM.MetricLabelNamesIn(ctx, REDDiscoveryMetric(pin), from, to)
	if err != nil {
		// Hata bir saat "etiket yok" diye saklanmaz: bayat ama iyi sonuç sürer,
		// yoksa aile bu tik ölçülemedi sayılır.
		if cached.ok {
			return cached
		}
		l.err = truncRunes("etiket keşfi: "+err.Error(), 120)
		return l
	}
	// v0.10.2055 — seçim detay grafiğiyle ortak (PickTracePodLabels).
	tl, ok := PickTracePodLabels(names, deps.VM.MetricLabelMap().Service, pin)
	l.svc, l.pod, l.status, l.ok = tl.Svc, tl.Pod, tl.Status, ok
	d.mu.Lock()
	d.labels[pin.ID] = l
	d.mu.Unlock()
	return l
}

// Unmeasured — son tikte düşen aileler (unmeasuredReporter).
func (d *TracePods) Unmeasured() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.miss) == 0 {
		return nil
	}
	parts := make([]string, 0, len(d.miss))
	for id, why := range d.miss {
		parts = append(parts, famEmptyLabel(id)+": "+why)
	}
	sort.Strings(parts)
	return map[string]string{detTracePodOutlier: "kısmen ölçülüyor: " + strings.Join(parts, "; ")}
}

// runBlind — recorder kancası: açık koşunun ailesi son tikte ölçülemedi mi.
func (d *TracePods) runBlind(ev chstore.MLEvent) bool {
	if ev.Detector != detTracePodOutlier {
		return false
	}
	fam, _ := evidenceMap(ev.Evidence)["family"].(string)
	d.mu.Lock()
	defer d.mu.Unlock()
	_, ok := d.miss[fam]
	return ok
}

func (d *TracePods) Tick(ctx context.Context, deps Deps, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	var evs []chstore.MLEvent
	var firstErr error
	if cfg.DetectorOn(detTracePodOutlier) {
		pe, err := d.pods(ctx, deps, cfg, now)
		evs, firstErr = append(evs, pe...), err
	}
	if cfg.DetectorOn(detTraceChangePoint) {
		ce, err := runChangePoint(ctx, deps, cfg, now, cpTarget{signal: chstore.MLSignalTrace, suffix: "|p95", detector: detTraceChangePoint,
			fields: func(part string) (string, string) {
				route, _ := splitTracePart(part)
				return "", route
			}}, func() bool { return d.take(detTraceChangePoint, cfg, now) })
		evs = append(evs, ce...)
		if firstErr == nil {
			firstErr = err
		}
	}
	return evs, firstErr
}

func (d *TracePods) pods(ctx context.Context, deps Deps, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	if deps.VM == nil || !deps.VM.Configured() {
		return nil, fmt.Errorf("VictoriaMetrics yapılandırılmamış: trace pod ML sessiz (tail sampling nedeniyle span rollup'ı kullanılmaz)")
	}
	bucket := time.Duration(cfg.BucketSec) * time.Second
	last := lastCompleteBucket(now, cfg.BucketSec, cfg.IngestLagSec)
	to := last.Add(bucket)
	win := cfg.DwellBuckets * cfg.BucketSec
	fams := 0
	var evs []chstore.MLEvent
	// Aile yalıtımı (trace_red_isolation.go ile aynı kural): düşen aile yalnız
	// kendini susturur; tik hatası hiçbir aile ölçülemezse döner. Önceden son
	// ailenin hatası bütün dedektörü kör sayıyordu, açık koşular düzelse de
	// 3 saat "veri yok" diye açık kalıyordu.
	miss := map[string]string{}
	var firstErr error
	defer func() {
		d.mu.Lock()
		d.miss = miss
		d.mu.Unlock()
	}()
families:
	for _, pin := range anomaly.REDFamilyPins() {
		l := d.famLabels(ctx, deps, pin, to.Add(-time.Hour), to)
		if l.err != "" {
			fams++
			miss[pin.ID] = l.err
			if firstErr == nil {
				firstErr = fmt.Errorf("vm pod %s: %s", pin.ID, l.err)
			}
			continue
		}
		if !l.ok {
			continue
		}
		fams++
		tq, eq, pq := tracePodQueries(pin, l.svc, l.pod, l.status, win)
		scale := pinMsScale(pin)
		vals := [3]map[[2]string]float64{{}, {}, {}}
		var sampleTs int64 // VM'in döndürdüğü örnek damgası (bayat seri teşhisi)
		for i, q := range []string{tq, eq, pq} {
			t0 := time.Now()
			// Tam okuma (v1.0.32): 1.000 seride kesilen cevapta pod'ların çoğu hiç
			// kıyaslanmıyor, hatası kesilen pod 0 hatalı sayılıyordu.
			rows, cut, err := instantUpTo(ctx, deps.VM, q, to, svcSeriesCap)
			deps.ObserveVM(time.Since(t0))
			if err == nil && cut {
				err = errCut()
			}
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("vm pod %s: %w", pin.ID, err)
				}
				miss[pin.ID] = truncRunes(err.Error(), 120)
				continue families
			}
			for _, r := range rows {
				lb := groupKeyLabels(r.GroupKey)
				k := [2]string{lb[l.svc], lb[l.pod]}
				if k[0] == "" || k[1] == "" || len(r.Points) == 0 || math.IsNaN(r.Points[0].Value) || math.IsInf(r.Points[0].Value, 0) {
					continue
				}
				vals[i][k] = r.Points[0].Value
				sampleTs = max(sampleTs, r.Points[0].Time/1e9)
			}
		}
		rowsBy := map[string][]logstore.MLPodRow{}
		latBy := map[string][]podLatency{}
		for k, total := range vals[0] {
			rowsBy[k[0]] = append(rowsBy[k[0]], logstore.MLPodRow{Service: k[0], Pod: k[1], Total: int64(math.Round(total)), Errors: int64(math.Round(vals[1][k]))})
			if p, ok := vals[2][k]; ok && total >= math.Max(cfg.MinBaselineRate, 1) {
				latBy[k[0]] = append(latBy[k[0]], podLatency{Pod: k[1], P95: p * scale})
			}
		}
		emit := func(svc, measure string, p podJudgement) {
			if !deps.extends(detTracePodOutlier, svc, "pod|"+p.Pod+"|"+measure) && !d.take(detTracePodOutlier, cfg, now) {
				return
			}
			evs = append(evs, chstore.MLEvent{ID: chstore.MLEventID(detTracePodOutlier, svc, "pod|"+p.Pod+"|"+measure), Detector: detTracePodOutlier,
				Signal: chstore.MLSignalTrace, Stage: chstore.MLStageShadow, Service: svc, Pod: p.Pod, Code: measure,
				StartedAt: last.UnixNano(), LastSeen: to.UnixNano(), WindowSec: uint32(cfg.BucketSec), Baseline: p.Median, Observed: p.Ratio,
				Score: p.Z, Direction: "up", Evidence: mergeEvidence("", map[string]any{"source": "vm", "family": pin.ID, "measure": measure,
					"pods": p.Pods, "pod": p.Pod, "errors": p.Errors, "total": p.Total, "windowSec": win,
					"svcLabel": l.svc, "podLabel": l.pod, "statusLabel": l.status, // v0.10.2237 (H12): kayıt serisi
					"queryAt": to.Unix(), "sampleTs": sampleTs, "tickAt": now.Unix()})})
		}
		for svc, rows := range rowsBy {
			for _, p := range podOutliers(rows, cfg) {
				emit(svc, "err_ratio", p)
			}
		}
		for svc, pods := range latBy {
			for _, p := range latencyOutliers(pods, cfg) {
				emit(svc, "p95", p)
			}
		}
	}
	if fams == 0 {
		return nil, fmt.Errorf("VM RED ailelerinde pod etiketi yok (%v): trace pod ML sessiz", podLabelCandidates)
	}
	if len(miss) == fams {
		return nil, firstErr
	}
	return evs, nil
}
