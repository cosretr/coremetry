package api

// host_app.go — uygulamanın KENDİ ölçtüğü CPU ve bellek; Kubernetes (Thanos)
// verisi olmayan pod'un yedeği (docs/frontend/hosts-page-plan.md §1.3).
//
//	GET /api/hosts/app-usage?host=&to=   host.name başına, servis servis:
//	    CPU payı, uygulamanın gördüğü çekirdek, bellek, JVM heap / heap dışı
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
	"fmt"
	"net/http"
	"sort"
	"strings"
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
// servis bir ölçümü ilk veren adaydan alır.
func buildHostAppUsage(ctx context.Context, src metricSource, host string, to time.Time) (*HostAppUsage, error) {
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
			return nil, err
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
			return nil, err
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
			return nil, err
		}
	}
	if err := each(jvmCPUCount, fillCPU, func(row *HostAppService, v *hostSample) {
		if n := v.cpu; n > 0 {
			row.CPUCount = &n
		}
	}); err != nil {
		return nil, err
	}
	out := &HostAppUsage{Host: host, Services: []HostAppService{}}
	for _, row := range by {
		if row.CPUPct != nil || row.MemBytes != nil {
			out.Services = append(out.Services, *row)
		}
	}
	sort.Slice(out.Services, func(i, j int) bool { return out.Services[i].Service < out.Services[j].Service })
	return out, nil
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
	_, to := parseFromTo(r, hostAppWindow)
	key := fmt.Sprintf("hosts-app:%s:%s:%s", src.Name(), fnvStr(host), cacheBucket(to.Add(-hostAppWindow), to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		return buildHostAppUsage(ctx, src, host, to)
	})
}

// HostPlace — GET /api/hosts/place.
type HostPlace struct {
	Host string `json:"host"`
	// Matches — bu adı taşıyan pod sayısı; Pod yalnız tek ve kesin eşleşmede dolar.
	Matches int         `json:"matches"`
	Pod     *HostPodRef `json:"pod"`
	// Reported — uygulama kendini pod olarak bildiriyor (k8s.pod.name bu ad).
	Reported bool `json:"reported"`
}

// buildHostPlace — sayfa "Bu bir pod" cümlesini buradan yazar; tahmin yok,
// kural listedekiyle aynı (hostPodIndex.match).
func buildHostPlace(ctx context.Context, d hostKindsDeps, host string, to time.Time) (*HostPlace, error) {
	out := &HostPlace{Host: host}
	if d.pods != nil {
		pctx, cancel := context.WithTimeout(ctx, hostKindsPodBudget)
		out.Matches, out.Pod = readHostPods(pctx, d, func(hostCluster, error) {}).match(host)
		cancel()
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
	var clusters []hostCluster
	for _, c := range s.thanosEnabledClusters() {
		clusters = append(clusters, hostCluster{ID: c.EffectiveID(), Name: c.Name, digest: clusterCfgDigest(c)})
	}
	key := "hosts-place:" + fnvStr(host) + ":" + hostKindsKey(src.Name(), clusters, to.Add(-hostAppWindow), to)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		d := hostKindsDeps{src: src, clusters: clusters}
		if s.thanos != nil {
			res := s.entityResolver()
			d.pods = func(ctx context.Context, cid string) ([]entity.ResolvedPod, error) {
				return res.Pods(ctx, cid, entity.PodQuery{}, to)
			}
		}
		return buildHostPlace(ctx, d, host, to)
	})
}
