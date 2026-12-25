package api

// host_app.go — uygulamanın KENDİ ölçtüğü CPU ve bellek; Kubernetes (Thanos)
// verisi olmayan pod'un yedeği (docs/frontend/hosts-page-plan.md §1.3).
//
//	GET /api/hosts/app-usage?host=&cluster=&namespace=&to=
//	    host.name başına, servis servis: CPU payı, uygulamanın gördüğü çekirdek,
//	    bellek, JVM heap / heap dışı. cluster + namespace aynı adlı pod'ları ayırır
//	GET /api/hosts/place?host=           bu ad hangi pod: cluster + namespace
//
// NEDEN hosts/detail genişletilmedi: o uç CH'de tek SQL'dir ve belleğin
// parçalarını (heap / heap dışı) ayırmaz; burada kaynak dikişi (metricSource)
// iki depoda da aynı okumayı yapar. place, listenin /hosts/kinds'ından ayrı:
// tek ad sorulur ve liste önbelleğine bağlanmaz.
//
// Rol kapısı yok: hosts/detail ile aynı salt-okunur duruş.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

func init() { registerRoutesExtra("host-app", (*Server).registerHostAppRoutes) }

func (s *Server) registerHostAppRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts/app-usage", s.getHostAppUsage)
	mux.HandleFunc("GET /api/hosts/place", s.getHostPlace)
}

const (
	// hostAppWindow — son değer için bakılan süre; "son veri 16 dk önce"
	// denebilsin diye sayfanın aralığından bağımsız.
	hostAppWindow = time.Hour
	hostNameCap   = 253
	jvmCPUCount   = "jvm.cpu.count"
)

// HostAppService — tek sürecin son ölçümü. nil = uygulama o ölçümü göndermiyor.
type HostAppService struct {
	Service string `json:"service"`
	// Runtime — belleğin ölçüsü: jvm (heap + heap dışı) | dotnet | process.
	Runtime string   `json:"runtime,omitempty"`
	CPUPct  *float64 `json:"cpuPct"`
	// CPUCount — uygulamanın gördüğü çekirdek; CPUPct bunun payıdır.
	CPUCount       *float64 `json:"cpuCount"`
	MemBytes       *float64 `json:"memBytes"`
	HeapBytes      *float64 `json:"heapBytes"`
	NonHeapBytes   *float64 `json:"nonHeapBytes"`
	HeapLimitBytes *float64 `json:"heapLimitBytes"`
	LastSeen       int64    `json:"lastSeen"` // unix ns
}

// HostAppUsage — GET /api/hosts/app-usage.
type HostAppUsage struct {
	Host     string           `json:"host"`
	Services []HostAppService `json:"services"`
	// Places — bu adı taşıyan pod sayısı, birden çoksa. Ada göre çizilen grafik
	// hepsini toplar; Services yalnız sorulan pod'undur.
	Places int `json:"places,omitempty"`
	// Ambiguous — ölçümler pod'lara ayrılamadı; Services bilerek boştur.
	Ambiguous bool `json:"ambiguous,omitempty"`
	// Failed — okunamayan parçalar: cpu | memory | limits | cores | place.
	Failed []string `json:"failed,omitempty"`
}

// hostAppPlace — sorulan pod'un yeri; boş alan bilinmiyor demektir.
type hostAppPlace struct {
	namespace string
	clusters  []string // cluster'ın telemetrideki adları
	// pods — bu adı taşıyan pod'lar, kayıtlı cluster'ların hepsinde (nil = bakılamaz).
	pods func(ctx context.Context) ([]entity.ResolvedPod, error)
	// clusterID — pods satırlarıyla karşılaştırılan kimlik.
	clusterID string
}

// appPlaceSource — her okumayı namespace ve cluster etiketine göre de böler,
// sonra yalnız sorulan pod'un serilerini bırakır. İki cluster'daki aynı adlı
// pod'ların belleği eskiden toplanıyordu.
type appPlaceSource struct {
	metricSource
	want   hostAppPlace
	prefix string
	seen   map[[2]string]bool // etiketlerde görülen (namespace, cluster)
	mixed  bool               // sorulan pod seçilemedi
	// nsOpen / clusterOpen — en az bir okumanın etiketi namespace'i (cluster'ı)
	// söylemedi: ölçüm aynı adlı başka pod'un da olabilir.
	nsOpen, clusterOpen bool
}

func (a *appPlaceSource) QueryMetric(ctx context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
	n := len(hostGroupMem)
	q.GroupBy = slices.Insert(slices.Clone(q.GroupBy), n, a.prefix+"k8s.namespace.name", a.prefix+"k8s.cluster.name")
	series, err := a.metricSource.QueryMetric(ctx, q)
	if err != nil {
		return nil, err
	}
	place := func(ser chstore.SpanMetricSeries) [2]string {
		return [2]string{groupKeyAt(ser, n), groupKeyAt(ser, n+1)}
	}
	for _, ser := range series {
		if p := place(ser); len(ser.Points) > 0 && p != [2]string{} { // etiketsiz ölçüm ayrı bir yer değildir
			a.seen[p] = true
		}
	}
	// Etiket eşleşiyorsa daraltır; hiç eşleşmeyen ad (mantıksal namespace, kayıtlı
	// olmayan cluster adı) kanıt sayılmaz.
	narrow := func(match func(p [2]string) bool) bool {
		if !slices.ContainsFunc(series, func(ser chstore.SpanMetricSeries) bool { return match(place(ser)) }) {
			return false
		}
		series = slices.DeleteFunc(series, func(ser chstore.SpanMetricSeries) bool { return !match(place(ser)) })
		return true
	}
	byNS := a.want.namespace != "" && narrow(func(p [2]string) bool { return p[0] == a.want.namespace })
	byCluster := narrow(func(p [2]string) bool { return p[1] != "" && slices.Contains(a.want.clusters, p[1]) })
	if len(series) == 0 {
		return nil, nil
	}
	one := place(series[0])
	a.nsOpen = a.nsOpen || !byNS && (a.want.namespace != "" || one[0] == "")
	a.clusterOpen = a.clusterOpen || !byCluster && (len(a.want.clusters) > 0 || one[1] == "")
	left := map[[2]string]bool{}
	for i, ser := range series {
		left[place(ser)] = true
		series[i].GroupKey = slices.Delete(slices.Clone(ser.GroupKey), min(n, len(ser.GroupKey)), min(n+2, len(ser.GroupKey)))
	}
	if len(left) > 1 {
		a.mixed = true
		return nil, nil
	}
	return series, nil
}

func hostAppRuntime(metric string) string {
	switch {
	case strings.Contains(metric, "jvm."):
		return "jvm"
	case strings.Contains(metric, "dotnet"), strings.Contains(metric, "clr"):
		return "dotnet"
	}
	return "process"
}

// buildHostAppUsage — aday sırası listedekiyle aynı (chstore.Inst*Sources);
// servis bir ölçümü ilk veren adaydan alır. Düşen okuma yalnız kendi alanını
// boş bırakır (Failed); CPU da bellek de okunamazsa hata.
func buildHostAppUsage(ctx context.Context, base metricSource, host string, want hostAppPlace, to time.Time) (*HostAppUsage, error) {
	src := &appPlaceSource{metricSource: base, want: want, seen: map[[2]string]bool{}}
	if base.Name() == metricSourceCH {
		src.prefix = "resource."
	}
	var errs []error
	failed := map[string]bool{}
	fail := func(part string, err error) {
		failed[part] = true
		errs = append(errs, fmt.Errorf("host app %s: %w", part, err))
	}
	from := to.Add(-hostAppWindow)
	step := hostsMetricStep(from, to)
	flt := hostFilter(host)
	by := map[string]*HostAppService{}
	// each — bir metriğin servis başına son değeri.
	each := func(name string, fill func(*hostSample, chstore.SpanMetricSeries, chstore.SpanMetricPoint), take func(row *HostAppService, v *hostSample)) error {
		samples := map[[2]string]*hostSample{}
		if err := collectHostSamples(ctx, src, []string{name}, hostGroupMem, flt, from, to, step, samples, fill); err != nil {
			return err
		}
		for _, v := range samples {
			row := by[v.service]
			if row == nil {
				row = &HostAppService{Service: v.service}
				by[v.service] = row
			}
			take(row, v)
			row.LastSeen = max(row.LastSeen, v.lastSeen.UnixNano())
		}
		return nil
	}
	for _, name := range chstore.InstCPUSources {
		if err := each(name, fillCPU, func(row *HostAppService, v *hostSample) {
			if row.CPUPct == nil {
				pct := clampPct100(v.cpu * 100)
				row.CPUPct = &pct
			}
		}); err != nil {
			fail("cpu", err)
		}
	}
	for _, name := range chstore.InstMemSources {
		if err := each(name, fillMem, func(row *HostAppService, v *hostSample) {
			if row.MemBytes != nil {
				return
			}
			total, heap := v.mem, v.memCap
			row.MemBytes, row.Runtime = &total, hostAppRuntime(name)
			if row.Runtime == "jvm" {
				row.HeapBytes = &heap
				if nonHeap := total - heap; nonHeap > 0 {
					row.NonHeapBytes = &nonHeap
				}
			}
		}); err != nil {
			fail("memory", err)
		}
	}
	for _, name := range chstore.InstLimSources {
		if jvmPoolType[name] == "" {
			continue // konteyner sınırı heap'in sınırı değil
		}
		if err := each(name, fillLim, func(row *HostAppService, v *hostSample) {
			if row.HeapLimitBytes == nil && v.hasLim && v.lim > 0 {
				lim := v.lim
				row.HeapLimitBytes = &lim
			}
		}); err != nil {
			fail("limits", err)
		}
	}
	if err := each(jvmCPUCount, fillCPU, func(row *HostAppService, v *hostSample) {
		if n := v.cpu; n > 0 {
			row.CPUCount = &n
		}
	}); err != nil {
		fail("cores", err)
	}
	if failed["cpu"] && failed["memory"] {
		return nil, errors.Join(errs...)
	}
	out := &HostAppUsage{Host: host, Services: []HostAppService{}}
	for _, row := range by {
		if row.CPUPct != nil || row.MemBytes != nil {
			out.Services = append(out.Services, *row)
		}
	}
	sort.Slice(out.Services, func(i, j int) bool { return out.Services[i].Service < out.Services[j].Service })
	out.settlePlace(ctx, src, func(err error) { fail("place", err) })
	for part := range failed {
		out.Failed = append(out.Failed, part)
	}
	sort.Strings(out.Failed)
	return out, nil
}

// settlePlace — aynı adı birden çok pod taşıyor mu; ölçüm hangisinin belli mi.
func (o *HostAppUsage) settlePlace(ctx context.Context, src *appPlaceSource, fail func(error)) {
	places, same := len(src.seen), 0
	if src.want.pods != nil && (src.nsOpen || src.clusterOpen) && (len(o.Services) > 0 || src.mixed) {
		pods, err := src.want.pods(ctx)
		if err != nil {
			fail(err)
		}
		// left — etiketlerin dışlamadığı pod'lar.
		all, left := map[[2]string]bool{}, map[[2]string]bool{}
		for _, p := range pods {
			at := [2]string{p.Namespace, p.ClusterID}
			all[at] = true
			if !src.nsOpen {
				if src.want.namespace != "" && at[0] != src.want.namespace {
					continue
				}
				at[0] = ""
			}
			if !src.clusterOpen {
				if src.want.clusterID != "" && at[1] != src.want.clusterID {
					continue
				}
				at[1] = ""
			}
			left[at] = true
		}
		places, same = max(places, len(all)), len(left)
	}
	if places > 1 {
		o.Places = places
	}
	// Etiketsiz ölçüm, aynı adlı pod'ların hepsinden gelmiş olabilir.
	if src.mixed || same > 1 {
		o.Ambiguous, o.Services = true, []HostAppService{}
	}
}

// hostParam — host parametresi; ok=false ise cevap yazılmıştır.
func hostParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	host := strings.TrimSpace(r.URL.Query().Get("host"))
	if host == "" || len(host) > hostNameCap {
		writeJSONError(w, http.StatusBadRequest, "host required (max 253 characters)")
		return "", false
	}
	return host, true
}

func (s *Server) getHostAppUsage(w http.ResponseWriter, r *http.Request) {
	host, ok := hostParam(w, r)
	if !ok {
		return
	}
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	cluster, namespace := r.URL.Query().Get("cluster"), r.URL.Query().Get("namespace")
	if len(cluster) > hostNameCap || len(namespace) > hostNameCap {
		writeJSONError(w, http.StatusBadRequest, "cluster / namespace too long (max 253 characters)")
		return
	}
	_, to := parseFromTo(r, hostAppWindow)
	want := hostAppPlace{namespace: namespace}
	clusters := s.hostClusters()
	for _, c := range s.thanosEnabledClusters() {
		if c.Name == cluster {
			want.clusterID, want.clusters = c.EffectiveID(), append([]string{c.Name}, c.SpanClusterKeys()...)
		}
	}
	if s.thanos != nil && len(clusters) > 0 {
		ids := make([]string, len(clusters))
		for i, c := range clusters {
			ids[i] = c.ID
		}
		want.pods = func(ctx context.Context) ([]entity.ResolvedPod, error) {
			pctx, cancel := context.WithTimeout(ctx, hostKindsPodBudget)
			defer cancel()
			return s.entityResolver().PodsNamed(pctx, host, ids, to)
		}
	}
	// hostKindsKey cluster kümesini taşır: aynı adın kaç pod olduğu ona bağlı.
	key := "hosts-app:v2:" + fnvStr(host, cluster, namespace) + ":" + hostKindsKey(src.Name(), clusters, to.Add(-hostAppWindow), to)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		out, err := buildHostAppUsage(ctx, src, host, want, to)
		if err != nil {
			return nil, err
		}
		if len(out.Failed) > 0 {
			return uncacheable(out), nil
		}
		return out, nil
	})
}

// HostPlace — GET /api/hosts/place.
type HostPlace struct {
	Host string `json:"host"`
	// Matches — bu adı taşıyan pod sayısı; Pod yalnız tek ve kesin eşleşmede dolar.
	Matches int         `json:"matches"`
	Pod     *HostPodRef `json:"pod"`
	// Unread — podun aranamadığı cluster'lar; "eşleşme yok" onlar için söylenmez.
	Unread []string `json:"unread,omitempty"`
	// Reported — uygulama kendini pod olarak bildiriyor (k8s.pod.name bu ad).
	Reported bool `json:"reported"`
}

// buildHostPlace — sayfa "Bu bir pod" cümlesini buradan yazar; tahmin yok,
// kural listedekiyle aynı (hostPodIndex.match).
func buildHostPlace(ctx context.Context, d hostKindsDeps, host string, to time.Time) (*HostPlace, error) {
	out := &HostPlace{Host: host}
	if d.pods != nil {
		pctx, cancel := context.WithTimeout(ctx, hostKindsPodBudget)
		var mu sync.Mutex
		out.Matches, out.Pod = readHostPods(pctx, d, func(c hostCluster, err error) {
			if errors.Is(err, errNoPods) {
				return // kalıcı durum: yeniden denemek değiştirmez
			}
			mu.Lock()
			out.Unread = append(out.Unread, c.Name)
			mu.Unlock()
		}).match(host)
		cancel()
		sort.Strings(out.Unread)
	}
	if out.Matches > 0 {
		return out, nil
	}
	rd, err := newHostStackReader(ctx, d.src, to.Add(-hostAppWindow), to, hostKindsStep)
	if err != nil {
		return nil, err
	}
	flt := []chstore.FilterExpr{{Key: rd.resource + "host.name", Op: "=", Values: []string{host}}}
	for _, name := range chstore.InstCPUSources {
		series, err := rd.query(ctx, []string{name}, "last", []string{rd.resource + "k8s.pod.name"}, flt)
		if err != nil {
			return nil, err
		}
		for _, ser := range series {
			if pod := groupKeyAt(ser, 0); pod != "" && podHostname(pod) == podHostname(host) {
				out.Reported = true
				return out, nil
			}
		}
	}
	return out, nil
}

func (s *Server) getHostPlace(w http.ResponseWriter, r *http.Request) {
	host, ok := hostParam(w, r)
	if !ok {
		return
	}
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	_, to := parseFromTo(r, hostAppWindow)
	clusters := s.hostClusters()
	key := "hosts-place:v2:" + fnvStr(host) + ":" + hostKindsKey(src.Name(), clusters, to.Add(-hostAppWindow), to)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		d := hostKindsDeps{src: src, clusters: clusters}
		if s.thanos != nil {
			d.pods, d.oneName = podsForHost(s.entityResolver(), host, to), true
		}
		out, err := buildHostPlace(ctx, d, host, to)
		if err != nil {
			return nil, err
		}
		if len(out.Unread) > 0 {
			return uncacheable(out), nil
		}
		return out, nil
	})
}

// hostClusters — kayıtlı ve etkin cluster'lar.
func (s *Server) hostClusters() []hostCluster {
	var out []hostCluster
	for _, c := range s.thanosEnabledClusters() {
		out = append(out, hostCluster{ID: c.EffectiveID(), Name: c.Name, digest: clusterCfgDigest(c)})
	}
	return out
}

type podNamer interface {
	podLister
	HasPods(ctx context.Context, cid string, at time.Time) bool
}

// hostnameCutMin — bu uzunluktan başlayarak ad, 63 karakterde kesilmiş bir pod
// adı olabilir (kubelet sondaki "-" / "." işaretlerini de atar).
const hostnameCutMin = hostnameMax - 3

// podsForHost — tek adın pod'ları: filonun dizini okunmaz, ad sorulur. Yalnız
// kesilmiş olabilecek uzun adda dizin de taranır.
func podsForHost(l podNamer, host string, at time.Time) func(ctx context.Context, cid string) ([]entity.ResolvedPod, error) {
	return func(ctx context.Context, cid string) ([]entity.ResolvedPod, error) {
		rows, err := l.PodsNamed(ctx, host, []string{cid}, at)
		if err != nil {
			return rows, err
		}
		if len(host) >= hostnameCutMin && len(host) <= hostnameMax {
			all, err := l.Pods(ctx, cid, entity.PodQuery{}, at)
			for _, p := range all {
				if p.Name != host && podHostname(p.Name) == host {
					rows = append(rows, p)
				}
			}
			if err != nil {
				return rows, err
			}
		}
		if len(rows) == 0 && !l.HasPods(ctx, cid, at) {
			return nil, errNoPods
		}
		return rows, nil
	}
}
