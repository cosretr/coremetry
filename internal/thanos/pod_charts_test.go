package thanos

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPodChartQueriesGolden(t *testing.T) {
	for _, c := range []struct{ name, got, want string }{
		{"cpu", podContainerCPUQuery("shop", `a"b`, "300s"),
			`sum by (container) (rate(container_cpu_usage_seconds_total{container!="",container!="POD",namespace="shop",pod="a\"b"}[300s]))`},
		{"bellek", podContainerMemQuery("shop", "api-1"),
			`sum by (container) (container_memory_working_set_bytes{container!="",container!="POD",namespace="shop",pod="api-1"})`},
		{"limits", podContainerResourceQuery(MetricContainerLimits, "shop", "api-1"),
			`max by (container, resource) (kube_pod_container_resource_limits{resource=~"cpu|memory",namespace="shop",pod="api-1"})`},
		{"throttle", podThrottleQuery("shop", "api-1", 60),
			`100 * (sum by (container) (rate(container_cpu_cfs_throttled_periods_total{container!="",container!="POD",namespace="shop",pod="api-1"}[300s])) / ` +
				`(sum by (container) (rate(container_cpu_cfs_periods_total{container!="",container!="POD",namespace="shop",pod="api-1"}[300s])) > 0))`},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, c.got, c.want)
		}
	}
	for step, want := range map[int]string{15: "300s", 300: "300s", 1800: "1800s", 7200: "7200s"} {
		if got := podRateWindow(step); got != want {
			t.Errorf("podRateWindow(%d) = %s, want %s", step, got, want)
		}
	}
}

func podChartsServer(t *testing.T, respond func(q string) (int, string)) (*Service, ClusterConfig, *[]string) {
	t.Helper()
	paths := []string{}
	ch := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch <- r.URL.Path
		code, result := respond(r.URL.Query().Get("query"))
		w.WriteHeader(code)
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[`+result+`]}}`)
	}))
	t.Cleanup(func() {
		srv.Close()
		close(ch)
		for p := range ch {
			paths = append(paths, p)
			if p != "/api/v1/query_range" {
				t.Errorf("anlık sorgu yok, yol = %s", p)
			}
		}
	})
	return New(), ClusterConfig{ID: "c-0001", Name: "dc-east-1", URL: srv.URL, Enabled: true}, &paths
}

func podChartsRespond(fail string) func(q string) (int, string) {
	return func(q string) (int, string) {
		if fail != "" && strings.Contains(q, fail) {
			return 500, ""
		}
		switch {
		case strings.Contains(q, "container_cpu_usage"):
			return 200, `{"metric":{"container":"sidecar"},"values":[[1784271015,"0.1"]]},` +
				`{"metric":{"container":"app"},"values":[[1784271015,"0.5"],[1784271030,"NaN"],[1784271045,"0.7"]]}`
		case strings.Contains(q, MetricMemWorkingSet):
			return 200, `{"metric":{"container":"app"},"values":[[1784271015,"512"]]}`
		case strings.Contains(q, MetricContainerLimits):
			// İkinci seri pencere içinde bitiyor (pod silindi): son değer yine kullanılır.
			return 200, `{"metric":{"container":"app","resource":"cpu"},"values":[[1784271000,"1"],[1784271030,"2"]]},` +
				`{"metric":{"container":"app","resource":"memory"},"values":[[1784271000,"1024"]]}`
		case strings.Contains(q, MetricContainerRequests):
			return 200, `{"metric":{"container":"app","resource":"cpu"},"values":[[1784271000,"0.5"]]},` +
				`{"metric":{"container":"sidecar","resource":"cpu"},"values":[[1784271000,"0.1"]]}`
		}
		return 200, ""
	}
}

func TestPodResources(t *testing.T) {
	from := time.Unix(1784271000, 0)
	to := from.Add(15 * time.Minute)
	t.Run("container kırılımı ve son görülen limit", func(t *testing.T) {
		s, c, _ := podChartsServer(t, podChartsRespond(""))
		got, err := s.PodResources(context.Background(), c, "shop", "api-1", from, to)
		if err != nil {
			t.Fatal(err)
		}
		want := PodResources{
			CPU: []NamedSeries{
				{Name: "app", Points: []ValuePoint{{Bucket: 1784271015, Value: 0.5}, {Bucket: 1784271045, Value: 0.7}}},
				{Name: "sidecar", Points: []ValuePoint{{Bucket: 1784271015, Value: 0.1}}},
			},
			Mem:     []NamedSeries{{Name: "app", Points: []ValuePoint{{Bucket: 1784271015, Value: 512}}}},
			Running: []string{"app", "sidecar"},
			Containers: []PodContainerResources{
				{Container: "app", CPULimitCores: 2, MemLimitBytes: 1024, CPURequestCores: 0.5},
				{Container: "sidecar", CPURequestCores: 0.1},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got  %+v\nwant %+v", got, want)
		}
	})
	t.Run("tek sorgu düşerse yalnız onun bayrağı", func(t *testing.T) {
		s, c, _ := podChartsServer(t, podChartsRespond(MetricContainerLimits))
		got, err := s.PodResources(context.Background(), c, "shop", "api-1", from, to)
		if err != nil {
			t.Fatal(err)
		}
		if !got.LimitsFailed || got.RequestsFailed || got.CPUFailed || !got.Partial() || len(got.CPU) != 2 || len(got.Containers) != 2 {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("hepsi düşerse hata", func(t *testing.T) {
		s, c, _ := podChartsServer(t, podChartsRespond("pod="))
		if _, err := s.PodResources(context.Background(), c, "shop", "api-1", from, to); err == nil {
			t.Fatal("hata bekleniyordu")
		}
	})
}

func TestPodThrottle(t *testing.T) {
	from := time.Unix(1784271000, 0)
	s, c, _ := podChartsServer(t, func(string) (int, string) {
		return 200, `{"metric":{"container":"app"},"values":[[1784271015,"12.5"]]}`
	})
	series, q, err := s.PodThrottle(context.Background(), c, "shop", "api-1", from, from.Add(15*time.Minute))
	if err != nil || len(series) != 1 || series[0].Name != "app" || series[0].Points[0].Value != 12.5 {
		t.Fatalf("series=%+v err=%v", series, err)
	}
	if q != podThrottleQuery("shop", "api-1", 15) {
		t.Fatalf("dönen sorgu koşan sorgu değil: %s", q)
	}
}

// Pencere içinde kaldırılan limit ve kapanan container bugünkü toplama girmez; silinmiş pod'da hepsi kalır.
func TestMergeContainerResourcesOnlyLive(t *testing.T) {
	ser := func(container, resource string, ts int64, v string) promSeries {
		return promSeries{Metric: map[string]string{"container": container, "resource": resource}, Values: [][]json.RawMessage{{json.RawMessage(strconv.FormatInt(ts, 10)), json.RawMessage(strconv.Quote(v))}}}
	}
	const now = 1784271000
	got := mergeContainerResources(
		[]promSeries{ser("app", "cpu", now-36000, "2"), ser("proxy", "cpu", now-36000, "1"), ser("app", "memory", now-60, "1024")},
		[]promSeries{ser("app", "cpu", now, "0.5"), ser("proxy", "cpu", now-36000, "0.1")})
	if want := []PodContainerResources{{Container: "app", MemLimitBytes: 1024, CPURequestCores: 0.5}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	gone := mergeContainerResources([]promSeries{ser("app", "cpu", now-36000, "2")}, []promSeries{ser("app", "cpu", now-36000, "1")})
	if want := []PodContainerResources{{Container: "app", CPULimitCores: 2, CPURequestCores: 1}}; !reflect.DeepEqual(gone, want) {
		t.Fatalf("silinmiş pod: got %+v, want %+v", gone, want)
	}
}

func TestPodThrottleQueryCarriesClusterLabel(t *testing.T) {
	s, c, _ := podChartsServer(t, func(string) (int, string) { return 200, "" })
	c.ThanosLabelName, c.ThanosLabelValue = "cluster", "east"
	from := time.Unix(1784271000, 0)
	_, q, err := s.PodThrottle(context.Background(), c, "shop", "api-1", from, from.Add(15*time.Minute))
	if err != nil || strings.Count(q, `cluster="east"`) != 2 {
		t.Fatalf("err=%v q=%s", err, q)
	}
}

// v0.10.2697 — toplam ve kırılım aynı pencereyi okur; uzun aralıkta pencere adımın tamamıdır.
func TestPodCPUWindowFollowsStep(t *testing.T) {
	to := time.Unix(1784271000, 0)
	for days, want := range map[int]string{1: "[300s]", 7: "[1800s]", 30: "[7200s]"} {
		seen := make(chan string, 8)
		s, c, _ := podChartsServer(t, func(q string) (int, string) {
			if strings.Contains(q, "container_cpu_usage") {
				seen <- q
			}
			return 200, ""
		})
		from := to.AddDate(0, 0, -days)
		if _, err := s.PodTrend(context.Background(), c, "shop", "api-1", from, to); err != nil {
			t.Fatal(err)
		}
		if _, err := s.PodResources(context.Background(), c, "shop", "api-1", from, to); err != nil {
			t.Fatal(err)
		}
		if got := "[" + strconv.Itoa(PodTrendRateWindowSec(from, to)) + "s]"; got != want {
			t.Errorf("%d gün: bildirilen pencere %s, want %s", days, got, want)
		}
		if _, q, err := s.PodThrottle(context.Background(), c, "shop", "api-1", from, to); err != nil || strings.Count(q, want) != 2 {
			t.Errorf("%d gün kısıtlama: err=%v q=%s", days, err, q)
		}
		close(seen)
		n := 0
		for q := range seen {
			n++
			if !strings.Contains(q, want) {
				t.Errorf("%d gün: %s yok: %s", days, want, q)
			}
		}
		if n != 2 {
			t.Errorf("%d gün: %d CPU sorgusu, 2 bekleniyordu", days, n)
		}
	}
}

// Geniş pencerede yeni bitmiş init container'ın hızı son kovada hâlâ değer üretir; çalışan listesi
// bellek ölçümünden gelir. Dar pencerede CPU'dan.
func TestPodResourcesRunningInWideWindow(t *testing.T) {
	to := time.Unix(1784271000, 0)
	last, prev := strconv.FormatInt(to.Unix(), 10), strconv.FormatInt(to.Unix()-7200, 10)
	respond := func(failMem bool) func(string) (int, string) {
		return func(q string) (int, string) {
			switch {
			case strings.Contains(q, MetricMemWorkingSet) && failMem:
				return 500, ""
			case strings.Contains(q, MetricMemWorkingSet):
				return 200, `{"metric":{"container":"app"},"values":[[` + last + `,"1"]]},{"metric":{"container":"init"},"values":[[` + prev + `,"1"]]}`
			case strings.Contains(q, "container_cpu_usage"):
				return 200, `{"metric":{"container":"app"},"values":[[` + last + `,"0.5"]]},{"metric":{"container":"init"},"values":[[` + last + `,"0.1"]]}`
			}
			return 200, ""
		}
	}
	get := func(failMem bool, from time.Time) PodResources {
		t.Helper()
		s, c, _ := podChartsServer(t, respond(failMem))
		got, err := s.PodResources(context.Background(), c, "shop", "api-1", from, to)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	month := to.AddDate(0, 0, -30)
	if got := get(false, month); !reflect.DeepEqual(got.Running, []string{"app"}) || len(got.CPU) != 2 || got.Partial() {
		t.Errorf("30 gün: %+v", got)
	}
	if got := get(true, month); !reflect.DeepEqual(got.Running, []string{"app", "init"}) || !got.RunningFailed || !got.Partial() {
		t.Errorf("bellek okunamadı: %+v", got)
	}
	if got := get(true, to.Add(-time.Hour)); !reflect.DeepEqual(got.Running, []string{"app", "init"}) || got.RunningFailed || !got.MemFailed || !got.Partial() {
		t.Errorf("1 saat, bellek okunamadı: çalışanlar CPU'dan bilinir: %+v", got)
	}
}

func TestRunningContainers(t *testing.T) {
	to := time.Unix(1784271000, 0)
	ser := func(name string, ago int64) NamedSeries {
		return NamedSeries{Name: name, Points: []ValuePoint{{Bucket: to.Unix() - ago}}}
	}
	for _, c := range []struct {
		name string
		step int
		in   []NamedSeries
		want []string
	}{
		{"init biraz önce bitti", 15, []NamedSeries{ser("app", 0), ser("init", 60)}, []string{"app"}},
		{"silinen pod 30 sn arayla kapandı", 15, []NamedSeries{ser("app", 1830), ser("proxy", 1800), ser("init", 3000)}, []string{"app", "proxy"}},
		{"silinen pod, 2 sa adım", 7200, []NamedSeries{ser("app", 72000), ser("init", 79200)}, []string{"app"}},
		{"seri yok", 15, nil, []string{}},
	} {
		if got := runningContainers(c.in, to, c.step); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
