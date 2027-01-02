package thanos

// node_page.go — node sayfası (operatör onayı 2026-12-25;
// docs/frontend/hosts-page-plan.md dilim 5): node'u en çok kullanan pod'lar ve
// kök diskin eğilimi. Hepsi TEK node; node sayısıyla büyümez.
//
// Pod'lar cAdvisor'ın `node` etiketinden okunur (nodePodCountQuery ile aynı
// aile). Scrape bu etiketi taşımıyorsa sonuç boştur: "pod yok" değil,
// "bilinmiyor". NodeTopPodsQuery burada kullanılmaz: namespace süzgeci yok ve
// node yüzdesi döner; burada çekirdek ve bayt gerekir.
//
// Dışlanan namespace iki kapıdan geçer: sorgudaki nsMatcher ve satırlardaki
// NamespaceAllowed. İkincisi birincisi unutulursa diye.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"sync"
	"time"
)

// NodePodUsage — node'un bir pod'u. nil = ölçülemedi; sınır nil = sınır yok ya da okunamadı (LimitsFailed).
type NodePodUsage struct {
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	// Service — api doldurur (entity çözücüsü); boş = eşlenemedi.
	Service       string   `json:"service,omitempty"`
	CPUCores      *float64 `json:"cpuCores"`
	MemBytes      *float64 `json:"memBytes"`
	CPULimitCores *float64 `json:"cpuLimitCores"`
	MemLimitBytes *float64 `json:"memLimitBytes"`
	// Sınır her konteynerde tanımlı değil: değer pod'un tavanı DEĞİL, yüzde hesaplanmaz.
	CPULimitPartial bool `json:"cpuLimitPartial,omitempty"`
	MemLimitPartial bool `json:"memLimitPartial,omitempty"`
}

// NodeTopPods — CPU'ya ve belleğe göre ilk k'nın birleşimi, CPU sırasıyla.
type NodeTopPods struct {
	Pods         []NodePodUsage `json:"pods"`
	Measured     int            `json:"measured"` // node'da ölçülen (dışlanmamış) pod sayısı
	CPUFailed    bool           `json:"cpuFailed,omitempty"`
	MemFailed    bool           `json:"memFailed,omitempty"`
	LimitsFailed bool           `json:"limitsFailed,omitempty"`
}

// Partial — en az bir parça okunamadı (handler bunu önbelleğe yazmaz).
func (t NodeTopPods) Partial() bool { return t.CPUFailed || t.MemFailed || t.LimitsFailed }

func nodePodSelector(node, nsFilter string) string {
	return fmt.Sprintf(`%s,pod!="",node="%s"%s`, RealContainerMatcher, escapeLabelValue(node), nsMatcher(nsFilter))
}

func nodePodsCPUQuery(node, nsFilter string) string {
	return `sum by (namespace, pod) (rate(container_cpu_usage_seconds_total{` + nodePodSelector(node, nsFilter) + `}[5m]))`
}

func nodePodsMemQuery(node, nsFilter string) string {
	return `sum by (namespace, pod) (` + MetricMemWorkingSet + `{` + nodePodSelector(node, nsFilter) + `})`
}

// nodePodLimitsQuery — üç kol: sınır toplamı, sınırı olan konteyner sayısı, pod'un
// konteyner sayısı. Sayılar olmadan yarım toplam pod'un tavanı sanılırdı. İçteki
// max: kopya kube-state-metrics serisi sınırı ikiye katlamaz.
func nodePodLimitsQuery(podRe, nsFilter string) string {
	sel := podMatcher(podRe) + nsMatcher(nsFilter)
	lims := `max by (namespace, pod, container, resource) (kube_pod_container_resource_limits{resource=~"cpu|memory",` + sel + `})`
	arm := func(expr, w string) string { return `label_replace(` + expr + `, "w", "` + w + `", "", "")` }
	return arm(`sum by (namespace, pod, resource) (`+lims+`)`, "sum") + " or " +
		arm(`count by (namespace, pod, resource) (`+lims+`)`, "n") + " or " +
		arm(`count by (namespace, pod) (max by (namespace, pod, container) (kube_pod_container_info{`+sel+`}))`, "ctr")
}

type nsPod struct{ ns, pod string }

// topNodePods — SAF: CPU'da ya da bellekte ilk k'ya giren pod'lar.
func topNodePods(cpu, mem map[nsPod]float64, k int) []nsPod {
	pick := map[nsPod]bool{}
	for _, set := range []map[nsPod]float64{cpu, mem} {
		keys := make([]nsPod, 0, len(set))
		for p := range set {
			keys = append(keys, p)
		}
		sort.Slice(keys, func(i, j int) bool { return lessPodUsage(keys[i], keys[j], set) })
		for _, p := range keys[:min(k, len(keys))] {
			pick[p] = true
		}
	}
	out := make([]nsPod, 0, len(pick))
	for p := range pick {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return lessPodUsage(out[i], out[j], cpu) })
	return out
}

func lessPodUsage(a, b nsPod, by map[nsPod]float64) bool {
	if by[a] != by[b] {
		return by[a] > by[b]
	}
	if a.ns != b.ns {
		return a.ns < b.ns
	}
	return a.pod < b.pod
}

// nodeUsageShare — CPU ve bellek okumasının süre payı; kalanı sınırlara.
const nodeUsageShare = 0.6

// shareDeadline — kalan sürenin verilen payı; süresiz ctx olduğu gibi döner.
func shareDeadline(ctx context.Context, share float64) (context.Context, context.CancelFunc) {
	dl, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Duration(float64(time.Until(dl))*share))
}

func inParallel(fns ...func()) {
	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Go(fn)
	}
	wg.Wait()
}

// nodePodLimit — bir pod'un sınırları; anahtarlar kaynak adı (cpu | memory).
type nodePodLimit struct {
	sum        map[string]*float64
	n          map[string]int
	containers int
}

// partial — SAF: sınırı olan konteyner, pod'un konteynerinden az.
func (l nodePodLimit) partial(res string) bool {
	return l.sum[res] != nil && l.n[res] < max(l.containers, l.n["cpu"], l.n["memory"])
}

func foldNodePodLimits(series []promSeries) map[nsPod]nodePodLimit {
	out := map[nsPod]nodePodLimit{}
	for _, ser := range series {
		v, ok := sampleValue(ser.Value)
		if !ok || v <= 0 {
			continue
		}
		p, res := nsPod{ser.Metric["namespace"], ser.Metric["pod"]}, ser.Metric["resource"]
		l, seen := out[p]
		if !seen {
			l = nodePodLimit{sum: map[string]*float64{}, n: map[string]int{}}
		}
		switch ser.Metric["w"] {
		case "sum":
			l.sum[res] = &v
		case "n":
			l.n[res] = int(v)
		case "ctr":
			l.containers = int(v)
		}
		out[p] = l
	}
	return out
}

// NodeTopPods — 3 anlık sorgu. İkisi de (CPU, bellek) düşerse hata.
func (s *Service) NodeTopPods(ctx context.Context, c ClusterConfig, node string, k int) (NodeTopPods, error) {
	out := NodeTopPods{Pods: []NodePodUsage{}}
	allowed := c.NamespaceAllowed()
	read := func(ctx context.Context, q string) (map[nsPod]float64, error) {
		series, err := s.doQuery(ctx, c, "/api/v1/query", url.Values{"query": {q}})
		if err != nil {
			return nil, err
		}
		m := map[nsPod]float64{}
		for _, ser := range series {
			p := nsPod{ser.Metric["namespace"], ser.Metric["pod"]}
			if v, ok := sampleValue(ser.Value); ok && p.pod != "" && allowed(p.ns) {
				m[p] = v
			}
		}
		return m, nil
	}
	// CPU ve bellek birlikte; sürenin bir payı sınır okumasına kalır.
	uctx, cancel := shareDeadline(ctx, nodeUsageShare)
	defer cancel()
	var cpu, mem map[nsPod]float64
	var cpuErr, memErr error
	inParallel(
		func() { cpu, cpuErr = read(uctx, nodePodsCPUQuery(node, c.NamespaceFilter)) },
		func() { mem, memErr = read(uctx, nodePodsMemQuery(node, c.NamespaceFilter)) },
	)
	if cpuErr != nil && memErr != nil {
		return out, errors.Join(cpuErr, memErr)
	}
	out.CPUFailed, out.MemFailed = cpuErr != nil, memErr != nil
	out.Measured = max(len(cpu), len(mem))
	top := topNodePods(cpu, mem, k)
	if len(top) == 0 {
		return out, nil
	}
	names := make([]string, len(top))
	for i, p := range top {
		names[i] = p.pod
	}
	re, _ := PodNamesRegex(names)
	series, err := s.doQuery(ctx, c, "/api/v1/query", url.Values{"query": {nodePodLimitsQuery(re, c.NamespaceFilter)}})
	out.LimitsFailed = err != nil
	limits := foldNodePodLimits(series)
	val := func(m map[nsPod]float64, p nsPod) *float64 {
		if v, ok := m[p]; ok {
			return &v
		}
		return nil
	}
	for _, p := range top {
		l := limits[p]
		out.Pods = append(out.Pods, NodePodUsage{Namespace: p.ns, Pod: p.pod, CPUCores: val(cpu, p), MemBytes: val(mem, p),
			CPULimitCores: l.sum["cpu"], MemLimitBytes: l.sum["memory"],
			CPULimitPartial: l.partial("cpu"), MemLimitPartial: l.partial("memory")})
	}
	return out, nil
}

// NodeDiskTrendWindow — "bu hızla ne zaman dolar" sorusunun sabit penceresi;
// sayfanın aralığına bağlı değildir.
const NodeDiskTrendWindow = 6 * time.Hour

const nodeDiskTrendStep = 300

// NodeDisk — kök disk: `/` ve `/sysroot`un dolu olanı (nodeDiskUsedQuery ile aynı kural).
type NodeDisk struct {
	SizeBytes float64 `json:"sizeBytes,omitempty"` // 0 = bilinmiyor
	FreeBytes float64 `json:"freeBytes,omitempty"`
	// Trend — seçili aralık; Recent — son 6 saat, 5 dk adım. Kullanılan yüzde.
	Trend        []ValuePoint `json:"trend"`
	Recent       []ValuePoint `json:"recent"`
	SizeFailed   bool         `json:"sizeFailed,omitempty"`
	TrendFailed  bool         `json:"trendFailed,omitempty"`
	RecentFailed bool         `json:"recentFailed,omitempty"`
}

// Partial — en az bir parça okunamadı.
func (d NodeDisk) Partial() bool { return d.SizeFailed || d.TrendFailed || d.RecentFailed }

func nodeDiskSelector(hosts ...string) string {
	return `mountpoint=~"/|/sysroot",fstype!~"tmpfs|overlay|squashfs",` + nodeInstanceMatcher(hosts...)
}

func nodeDiskBytesQuery(which string, hosts ...string) string {
	return `max by (mountpoint) (node_filesystem_` + which + `_bytes{` + nodeDiskSelector(hosts...) + `})`
}

func nodeDiskPctQuery(hosts ...string) string {
	sel := nodeDiskSelector(hosts...)
	return fmt.Sprintf(`100 * max(1 - node_filesystem_avail_bytes{%s} / node_filesystem_size_bytes{%s})`, sel, sel)
}

// fullerMount — SAF: en dolu bağlama noktasının boyu ve boş alanı.
func fullerMount(size, avail map[string]float64) (sizeB, freeB float64) {
	best := -1.0
	for m, sz := range size {
		av, ok := avail[m]
		if !ok || sz <= 0 {
			continue
		}
		if used := 1 - av/sz; used > best {
			best, sizeB, freeB = used, sz, av
		}
	}
	return sizeB, freeB
}

// NodeRootDisk — 4 sorgu, tek node (hosts = IP ve node adı). Hepsi düşerse hata.
func (s *Service) NodeRootDisk(ctx context.Context, c ClusterConfig, hosts []string, from, to, now time.Time) (NodeDisk, error) {
	out := NodeDisk{Trend: []ValuePoint{}, Recent: []ValuePoint{}}
	byMount := func(which string) (map[string]float64, error) {
		series, err := s.doQuery(ctx, c, "/api/v1/query", url.Values{"query": {nodeDiskBytesQuery(which, hosts...)}})
		m := map[string]float64{}
		for _, ser := range series {
			if v, ok := sampleValue(ser.Value); ok {
				m[ser.Metric["mountpoint"]] = v
			}
		}
		return m, err
	}
	ranged := func(from, to time.Time, step int) ([]ValuePoint, error) {
		series, err := s.podChartRange(ctx, c, nodeDiskPctQuery(hosts...), from, to, step)
		pts := []ValuePoint{}
		if err != nil || len(series) == 0 {
			return pts, err
		}
		for _, pair := range series[0].Values {
			if v, ts, ok := samplePair(pair); ok {
				pts = append(pts, ValuePoint{Bucket: ts - ts%int64(step), Value: clampPct(v)})
			}
		}
		return pts, nil
	}
	var size, avail map[string]float64
	var sizeErr, availErr, trendErr, recentErr error
	// Birlikte: yavaş kalan ilk sorgu ötekilerin süresini yemesin.
	inParallel(
		func() { size, sizeErr = byMount("size") },
		func() { avail, availErr = byMount("avail") },
		func() {
			out.Recent, recentErr = ranged(now.Add(-NodeDiskTrendWindow), now, nodeDiskTrendStep)
		},
		func() { out.Trend, trendErr = ranged(from, to, stepForWindow(from, to)) },
	)
	out.SizeFailed = sizeErr != nil || availErr != nil
	out.SizeBytes, out.FreeBytes = fullerMount(size, avail)
	out.RecentFailed, out.TrendFailed = recentErr != nil, trendErr != nil
	if out.SizeFailed && out.RecentFailed && out.TrendFailed {
		return out, errors.Join(sizeErr, availErr, recentErr, trendErr)
	}
	return out, nil
}
