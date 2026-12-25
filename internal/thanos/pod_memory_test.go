package thanos

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/trend"
)

const mib = 1 << 20

var leakLimits = trend.LeakLimits{MinR2: 0.85, MinGrowthPct: 20, MinGrowthB: 50 * mib}

// memContainer — dakikada bir örnek, 6 saat; f nil dönerse (NaN) o an örnek yok.
func memContainer(name string, limitMiB float64, f func(min int) float64) podMemoryContainer {
	c := podMemoryContainer{name: name, limit: limitMiB * mib}
	for m := 0; m <= 360; m++ {
		if v := f(m); !math.IsNaN(v) {
			c.mem = append(c.mem, memSample{int64(m) * 60, v * mib})
		}
	}
	return c
}

func sawMiB(period int) func(int) float64 {
	return func(m int) float64 { return 300 + 400*float64(m%period)/float64(period) }
}

func TestEvalPodMemory(t *testing.T) {
	line := func(from, to float64) func(int) float64 {
		return func(m int) float64 { return from + (to-from)*float64(m)/360 }
	}
	only := func(keep func(int) bool, f func(int) float64) func(int) float64 {
		return func(m int) float64 {
			if keep(m) {
				return f(m)
			}
			return math.NaN()
		}
	}
	for _, c := range []struct {
		name      string
		ctrs      []podMemoryContainer
		restarted bool
		kind      string
		reason    string
		period    int     // dakika
		eta       float64 // saat; 0 = yok
		etaOf     string
	}{
		{name: "düzenli artış, sınır var", ctrs: []podMemoryContainer{memContainer("app", 2048, line(700, 1536))},
			kind: PodMemoryGrowing, eta: 512 / (836.0 / 6)},
		{name: "düzenli artış, sınır yok", ctrs: []podMemoryContainer{memContainer("app", 0, line(700, 1536))}, kind: PodMemoryGrowing},
		{name: "sınırı en erken dolan konteyner", ctrs: []podMemoryContainer{memContainer("app", 1024, line(400, 1000)), memContainer("proxy", 4096, line(50, 60))},
			kind: PodMemoryGrowing, eta: 24 / 100.0, etaOf: "app"},
		{name: "testere 20 dk", ctrs: []podMemoryContainer{memContainer("app", 1024, sawMiB(20))}, kind: PodMemoryCycling, period: 20},
		{name: "testere 30 dk", ctrs: []podMemoryContainer{memContainer("app", 1024, sawMiB(30))}, kind: PodMemoryCycling, period: 30},
		{name: "testere 60 dk", ctrs: []podMemoryContainer{memContainer("app", 1024, sawMiB(60))}, kind: PodMemoryCycling, period: 60},
		{name: "üç tam tur yok", ctrs: []podMemoryContainer{memContainer("app", 1024, sawMiB(150))}, kind: PodMemoryChanged},
		{name: "dipleri yükselen testere", ctrs: []podMemoryContainer{memContainer("app", 4096, func(m int) float64 { return sawMiB(40)(m) + float64(m) })},
			kind: PodMemoryUnknown, reason: "rising-floor"},
		{name: "düz", ctrs: []podMemoryContainer{memContainer("app", 1024, line(500, 502))}, kind: PodMemorySteady},
		{name: "küçük salınım", ctrs: []podMemoryContainer{memContainer("app", 1024, func(m int) float64 { return 500 + float64(m%30) })}, kind: PodMemorySteady},
		{name: "artış yalnız son yarım saatte", ctrs: []podMemoryContainer{memContainer("app", 0, func(m int) float64 { return 500 + 20*math.Max(0, float64(m-330)) })},
			kind: PodMemoryChanged},
		{name: "üçüncü saatte sıçradı", ctrs: []podMemoryContainer{memContainer("app", 0, func(m int) float64 {
			if m < 180 {
				return 600
			}
			return 1800
		})}, kind: PodMemoryChanged},
		{name: "son saatte tırmandı", ctrs: []podMemoryContainer{memContainer("app", 0, func(m int) float64 { return 600 + 15*math.Max(0, float64(m-300)) })},
			kind: PodMemoryChanged},
		{name: "düştü ve kaldı", ctrs: []podMemoryContainer{memContainer("app", 0, func(m int) float64 {
			if m < 180 {
				return 1800
			}
			return 600
		})}, kind: PodMemoryChanged},
		{name: "yavaş ama düzenli artış, eşiğin altında", ctrs: []podMemoryContainer{memContainer("app", 0, line(1000, 1180))}, kind: PodMemoryChanged},
		{name: "daha yavaş düzenli artış", ctrs: []podMemoryContainer{memContainer("app", 0, line(1000, 1100))}, kind: PodMemoryChanged},
		{name: "yeniden başladı", ctrs: []podMemoryContainer{memContainer("app", 2048, line(700, 1536))}, restarted: true, kind: PodMemoryUnknown, reason: "restart"},
		{name: "pencere içinde açıldı", ctrs: []podMemoryContainer{memContainer("app", 0, only(func(m int) bool { return m >= 20 }, line(700, 1536)))},
			kind: PodMemoryUnknown, reason: "young"},
		{name: "ortada veri yok", ctrs: []podMemoryContainer{memContainer("app", 0, only(func(m int) bool { return m < 100 || m > 130 }, sawMiB(30)))},
			kind: PodMemoryUnknown, reason: "gap"},
		{name: "artık veri gelmiyor", ctrs: []podMemoryContainer{memContainer("app", 0, only(func(m int) bool { return m < 340 }, line(700, 1536)))},
			kind: PodMemoryUnknown, reason: "gone"},
		{name: "hiç veri yok", kind: PodMemoryUnknown, reason: "gone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := evalPodMemory(c.ctrs, c.restarted, 0, 360*60, leakLimits)
			if got.Kind != c.kind || got.Reason != c.reason || got.WindowSec != 6*3600 {
				t.Fatalf("got %+v", got)
			}
			if got.PeriodSec != c.period*60 {
				t.Errorf("tur = %d sn, want %d dk", got.PeriodSec, c.period)
			}
			if (got.EtaHours != nil) != (c.eta > 0) || got.EtaHours != nil && math.Abs(*got.EtaHours-c.eta) > 0.05 || got.EtaContainer != c.etaOf {
				t.Errorf("eta = %v %q, want %.2f %q", got.EtaHours, got.EtaContainer, c.eta, c.etaOf)
			}
		})
	}
}

// Bir konteynerin örneği eksikken yazılan yarım toplam düşüş gibi görünürdü.
func TestPodMemoryTotalSkipsPartial(t *testing.T) {
	got := podMemoryTotal([]podMemoryContainer{
		{name: "a", mem: []memSample{{0, 10}, {60, 11}, {120, 12}}},
		{name: "b", mem: []memSample{{0, 1}, {120, 1}}},
	})
	if len(got) != 2 || got[0] != (memSample{0, 11}) || got[1] != (memSample{120, 13}) {
		t.Fatalf("got %+v", got)
	}
}

func TestPodMemoryTrendQuery(t *testing.T) {
	now := time.Unix(1784271030, 0)
	end := now.Truncate(time.Minute).Unix()
	queries := make(chan string, 4)
	s, c, _ := podChartsServer(t, func(q string) (int, string) {
		queries <- q
		var mem, rst []string
		for ts := end - 6*3600; ts <= end; ts += 60 {
			m := int(ts-(end-6*3600)) / 60
			mem = append(mem, fmt.Sprintf(`[%d,"%.0f"]`, ts, sawMiB(30)(m)*mib))
			rst = append(rst, fmt.Sprintf(`[%d,"4"]`, ts))
		}
		return 200, `{"metric":{"container":"app","w":"mem"},"values":[` + strings.Join(mem, ",") + `]},` +
			`{"metric":{"container":"app","w":"lim"},"values":[[` + strconv.FormatInt(end, 10) + `,"1073741824"]]},` +
			`{"metric":{"container":"app","w":"rst"},"values":[` + strings.Join(rst, ",") + `]}`
	})
	got, err := s.PodMemoryTrend(context.Background(), c, "shop", "api-1", now, leakLimits)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != PodMemoryCycling || got.PeriodSec != 1800 || got.LimitBytes != 1<<30 {
		t.Fatalf("got %+v", got)
	}
	if len(queries) != 1 {
		t.Fatalf("%d sorgu, 1 bekleniyordu", len(queries))
	}
	if q := <-queries; strings.Count(q, `namespace="shop",pod="api-1"`) != 3 {
		t.Fatalf("üç kol da tek poda bağlı olmalı: %s", q)
	}
}

func TestPodsMemoryAvg(t *testing.T) {
	from := time.Unix(1784271000, 0)
	seen := make(chan string, 4)
	s, c, _ := podChartsServer(t, func(q string) (int, string) {
		seen <- q
		return 200, `{"metric":{"w":"avg"},"values":[[1784271015,"100"],[1784271030,"120"]]},{"metric":{"w":"n"},"values":[[1784271030,"4"]]}`
	})
	got, err := s.PodsMemoryAvg(context.Background(), c, "shop", []string{"api-2", "api.3"}, from, from.Add(15*time.Minute))
	if err != nil || got.Count != 4 || len(got.Avg) != 2 || got.Avg[1].Value != 120 {
		t.Fatalf("got %+v err=%v", got, err)
	}
	if q := <-seen; strings.Count(q, `namespace="shop"`) != 2 || !strings.Contains(q, `api\\.3`) {
		t.Fatalf("tek namespace, kaçışlı adlar: %s", q)
	}
	if got.Truncated {
		t.Error("iki ad sığar")
	}
	many := make([]string, 300)
	for i := range many {
		many[i] = fmt.Sprintf("api-%d", i)
	}
	if got, err := s.PodsMemoryAvg(context.Background(), c, "shop", many, from, from.Add(15*time.Minute)); err != nil || !got.Truncated {
		t.Fatalf("300 pod'un hepsi sorguya sığmaz, söylenmeli: %+v %v", got, err)
	}
	if got, err := s.PodsMemoryAvg(context.Background(), c, "shop", nil, from, from.Add(time.Minute)); err != nil || got.Avg != nil {
		t.Fatalf("pod yokken sorgu yok: %+v %v", got, err)
	}
}

func TestPodNetwork(t *testing.T) {
	from := time.Unix(1784271000, 0)
	s, c, _ := podChartsServer(t, func(q string) (int, string) {
		if strings.Count(q, `namespace="shop",pod="api-1"`) != 2 {
			t.Errorf("sorgu: %s", q)
		}
		return 200, `{"metric":{"dir":"out"},"values":[[1784271015,"5"]]},{"metric":{"dir":"in"},"values":[[1784271015,"7"]]}`
	})
	got, err := s.PodNetwork(context.Background(), c, "shop", "api-1", from, from.Add(15*time.Minute))
	if err != nil || len(got) != 2 || got[0].Name != "in" || got[1].Points[0].Value != 5 {
		t.Fatalf("got %+v err=%v", got, err)
	}
}

// Büyük cluster'da pod ilk 500'de değil; tam adla sorulduğunda satırı eksiksiz gelir.
func TestPodMetricsNamedReadsOnePodOutsideTheList(t *testing.T) {
	const pod = "demo-portal-dashboard-prod-7d9f8c6b5-abcde"
	var seen []string
	var mu sync.Mutex
	srv := onePodQuerier(t, pod, &seen, &mu)
	defer srv.Close()
	s, c := New(), ClusterConfig{Name: "kprod", URL: srv.URL, Enabled: true}
	all, truncated, err := s.PodMetrics(context.Background(), c, "")
	if err != nil || !truncated {
		t.Fatalf("truncated=%v err=%v", truncated, err)
	}
	for _, r := range all {
		if r.Pod == pod {
			t.Fatal("fikstür bozuk: pod listede olmamalı")
		}
	}
	rows, err := s.PodMetricsNamed(context.Background(), c, pod)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if r := rows[0]; r.Phase != "Running" || r.Node != "kprod-worker-3" || r.CPUPct != 20 || r.MemBytes != 1<<30 || r.ReadyContainers != 1 || r.RestartsUnknown {
		t.Fatalf("eksik alan: %+v", r)
	}
}
