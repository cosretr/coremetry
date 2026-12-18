package ml

// pod_cpu_throttle_chart.go — CPU throttle dilim 3 (2026-12-18): Problem
// detayının grafiği. Pod başına throttle oranı (%) zaman içinde + %50 eşiği.
//
// KAYNAK dedektörünkiyle AYNI: olayın Remote Cluster'ı (kanıttaki cluster
// kimliği; ThanosRanger = thanos.Service.WorkerQuery, NamespaceFilter
// kalkanı), ifade throttleRangeExpr (container başına oran, payda > 0) ve pod
// değeri dedektördeki gibi dakika başına en kötü container (max by namespace,
// pod). İkinci, farklı bir sorgu biçimi yok.
//
// POD KÜMESİ olayın kanıtındaki pod listesi (en çok throttleMaxPodsEvidence):
// dedektör bu pod'ları entity canlı dizininden iş yükü → servise çözdü; ad
// eşlemesi yok. Grafik en yüksek oranlı ThrottleChartMaxPods pod'u çizer,
// kalan sayı (kanıtın toplam pod sayısı dahil) "+N" olarak döner.
//
// PENCERE (SAF, ThrottleChartWindow): Problem başlangıcı − 30 dk → bitiş (ya
// da açıksa şimdi), en çok 7 gün (uzunsa son 7 gün); adım 1 dakikanın katı,
// seri başına en çok ThrottleChartMaxPoints nokta.

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/thanos"
)

const (
	// ThrottleChartLead — grafiğin Problem başlangıcından önceki payı.
	ThrottleChartLead = 30 * time.Minute
	// ThrottleChartMaxSpan — pencere tavanı (uzun Problem'de son 7 gün).
	ThrottleChartMaxSpan = 7 * 24 * time.Hour
	// ThrottleChartMaxPoints — seri başına en çok nokta.
	ThrottleChartMaxPoints = 300
	// ThrottleChartMaxPods — çizilen en çok pod.
	ThrottleChartMaxPods = 6
)

// ErrThrottleChartNoSource — Remote Cluster / aralık okuması yok.
var ErrThrottleChartNoSource = errors.New("pod_cpu_throttle grafiği: Remote Cluster okuması yok")

// ErrThrottleChartNoCluster — olayın cluster'ı artık etkin değil.
var ErrThrottleChartNoCluster = errors.New("pod_cpu_throttle grafiği: olayın cluster'ı etkin değil")

// ThrottleChartWindow — SAF: Problem penceresi (ns; endNs 0 = sürüyor) →
// sorgu penceresi ve adımı (sn). Adım 60'ın katı; uçlar adıma hizalı (aşağı),
// nokta sayısı ≤ ThrottleChartMaxPoints. ok=false: başlangıç yok ya da pencere boş.
func ThrottleChartWindow(startNs, endNs int64, now time.Time) (from, to time.Time, stepSec int, ok bool) {
	if startNs <= 0 {
		return time.Time{}, time.Time{}, 0, false
	}
	to = now
	if endNs > 0 && endNs < now.UnixNano() {
		to = time.Unix(0, endNs)
	}
	from = time.Unix(0, startNs).Add(-ThrottleChartLead)
	if to.Sub(from) > ThrottleChartMaxSpan {
		from = to.Add(-ThrottleChartMaxSpan)
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, 0, false
	}
	// Hizalama iki uçta en çok bir adım ekler: (to−from)/adım + 1 ≤ span/adım + 2.
	minutes := math.Ceil(to.Sub(from).Seconds() / 60 / float64(ThrottleChartMaxPoints-2))
	stepSec = int(math.Max(1, minutes)) * 60
	st := int64(stepSec)
	fs, ts := from.Unix()/st*st, to.Unix()/st*st
	if ts <= fs {
		ts = fs + st
	}
	return time.Unix(fs, 0), time.Unix(ts, 0), stepSec, true
}

// ThrottleChartTarget — olayın grafiği için okunacak cluster ve pod'lar.
type ThrottleChartTarget struct {
	ClusterID, ClusterName string
	Pods                   []leakKey
	// Total — kanıttaki throttle'lı pod sayısı (listeden uzun olabilir).
	Total int
}

// ThrottleChartTargetOf — SAF: olay kanıtı → hedef. ok=false: pod_cpu_throttle
// değil, cluster ya da pod yok.
func ThrottleChartTargetOf(e chstore.MLEvent) (ThrottleChartTarget, bool) {
	if e.Detector != detPodCPUThrottle {
		return ThrottleChartTarget{}, false
	}
	var ev struct {
		Cluster       string `json:"cluster"`
		ClusterName   string `json:"clusterName"`
		Namespace     string `json:"namespace"`
		Pod           string `json:"pod"`
		ThrottledPods int    `json:"throttledPods"`
		Pods          []struct {
			Namespace string `json:"namespace"`
			Pod       string `json:"pod"`
		} `json:"pods"`
	}
	if err := json.Unmarshal([]byte(e.Evidence), &ev); err != nil || ev.Cluster == "" {
		return ThrottleChartTarget{}, false
	}
	t := ThrottleChartTarget{ClusterID: ev.Cluster, ClusterName: ev.ClusterName, Total: ev.ThrottledPods}
	seen := map[leakKey]bool{}
	add := func(ns, pod string) {
		k := leakKey{ns, pod}
		if ns == "" || pod == "" || seen[k] || len(t.Pods) >= throttleMaxPodsEvidence {
			return
		}
		seen[k] = true
		t.Pods = append(t.Pods, k)
	}
	for _, p := range ev.Pods {
		add(p.Namespace, p.Pod)
	}
	add(ev.Namespace, ev.Pod) // eski kanıt: yalnız öncü pod
	if len(t.Pods) == 0 {
		return ThrottleChartTarget{}, false
	}
	if t.Total < len(t.Pods) {
		t.Total = len(t.Pods)
	}
	return t, true
}

// ThrottleChartExpr — SAF: dedektörün aralık ifadesi, pod değeri dakika başına
// en kötü container (ihlalci sorgusundaki max by (namespace, pod) ile aynı).
func ThrottleChartExpr(t ThrottleChartTarget, nsm string) string {
	return "max by (namespace, pod) (" + throttleRangeExpr(t.Pods, nsm) + ")"
}

// ThrottleChartTop — SAF: pod satırları → en yüksek oranlı (pencerenin tepesi;
// eşitlikte ad) en çok ThrottleChartMaxPods seri, değerler yüzde (0,1
// hassasiyet). more = çizilmeyen pod sayısı (veri dönen ya da kanıttaki
// toplamın büyüğünden).
func ThrottleChartTop(rows []ThanosRangeSeries, total int) ([]chstore.SpanMetricSeries, int) {
	type ranked struct {
		pod  string
		peak float64
		pts  []chstore.SpanMetricPoint
	}
	var rs []ranked
	seen := map[string]bool{}
	for _, r := range rows {
		pod := r.Labels["pod"]
		if pod == "" || seen[pod] {
			continue
		}
		peak, pts := math.Inf(-1), make([]chstore.SpanMetricPoint, 0, len(r.Points))
		for _, p := range r.Points {
			if math.IsNaN(p.Value) || math.IsInf(p.Value, 0) {
				continue
			}
			v := math.Round(p.Value*1000) / 10
			peak = math.Max(peak, v)
			pts = append(pts, chstore.SpanMetricPoint{Time: p.Time, Value: v})
		}
		if len(pts) == 0 {
			continue
		}
		seen[pod] = true
		rs = append(rs, ranked{pod, peak, pts})
	}
	sort.Slice(rs, func(i, j int) bool {
		if rs[i].peak != rs[j].peak {
			return rs[i].peak > rs[j].peak
		}
		return rs[i].pod < rs[j].pod
	})
	n := len(rs)
	if n > ThrottleChartMaxPods {
		rs = rs[:ThrottleChartMaxPods]
	}
	out := make([]chstore.SpanMetricSeries, 0, len(rs))
	for _, r := range rs {
		out = append(out, chstore.SpanMetricSeries{GroupKey: []string{r.pod}, Points: r.pts})
	}
	return out, max(n, total) - len(out)
}

// ThrottleChartRead — G/Ç: olayın cluster'ına TEK aralık sorgusu (dedektörün
// yolu). İfade hata durumunda da döner (teknik ayrıntı).
func ThrottleChartRead(ctx context.Context, th ThanosQuerier, t ThrottleChartTarget, from, to time.Time, stepSec int) ([]ThanosRangeSeries, string, error) {
	if th == nil {
		return nil, "", ErrThrottleChartNoSource
	}
	rg, ok := th.(ThanosRanger)
	if !ok {
		return nil, "", ErrThrottleChartNoSource
	}
	var cl ThanosCluster
	for _, c := range th.Clusters() {
		if c.ID == t.ClusterID {
			cl = c
			break
		}
	}
	if cl.ID == "" {
		return nil, "", ErrThrottleChartNoCluster
	}
	expr := ThrottleChartExpr(t, thanos.NamespaceMatcher(cl.NamespaceFilter))
	rows, err := rg.Range(ctx, cl.ID, expr, from, to, time.Duration(stepSec)*time.Second)
	return rows, expr, err
}
