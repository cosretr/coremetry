package api

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/runtimesig"
)

// v0.10.2530 — /metric-throughput ?pod= kapsamı (yeni görünüm pod Overview'u).
// Kapsamsız istek v0.10.2529 ile bayt bayt aynı kalmalı; kapsamlı istek pod'u
// Go'nun tek pod etiketi sırasıyla (runtimesig.PodGroupBy) seçer.

func podTestFilter() chstore.MetricQueryFilter {
	return chstore.MetricQueryFilter{
		Name:    "http.server.request.duration",
		GroupBy: []string{"http.route"},
		Filters: []chstore.FilterExpr{{Key: "service_name", Op: "=~", Values: []string{"svc-alpha"}}},
	}
}

// Kapsamsız: okuyucu AYNI fonksiyon, süzgeç dokunulmadan geçer, anahtar eki boş.
func TestPodScopeAbsentIsByteIdentical(t *testing.T) {
	var got []chstore.MetricQueryFilter
	rate := func(_ context.Context, f chstore.MetricQueryFilter, _ string) ([]chstore.SpanMetricSeries, error) {
		got = append(got, f)
		return []chstore.SpanMetricSeries{{GroupKey: []string{"/a"}}}, nil
	}
	label := ""
	wrapped := withPodScopeRate(rate, "", &label)
	if _, err := wrapped(context.Background(), podTestFilter(), "rate"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], podTestFilter()) {
		t.Fatalf("kapsamsız okuma süzgeci değiştirdi: %+v", got)
	}
	if label != "" {
		t.Errorf("kapsamsız okumada pod etiketi yazıldı: %q", label)
	}
	if podScopeKeySuffix("") != "" {
		t.Error("kapsamsız anahtar eki boş değil — v0.10.2529 önbellek anahtarı değişir")
	}
	if pod, ok := parsePodScope("  "); !ok || pod != "" {
		t.Errorf("boş ?pod= kapsam sayılmamalı: %q %v", pod, ok)
	}
	// Kaynakta ek yalnız anahtarın SONUNDA ve kapsamsızken boş.
	src := readThroughputSource(t)
	if !strings.Contains(src, `fmt.Sprintf(":infraOff=%t", infraOff) + podScopeKeySuffix(pod)`) {
		t.Error("pod eki önbellek anahtarına bağlı değil")
	}
	if !strings.Contains(src, `if pod != "" {`) {
		t.Error("pod / podLabel alanları kapsamsız zarfa da yazılıyor olabilir")
	}
}

// Sıra: host.name → k8s.pod.name → service.instance.id; ilk seri döndüren kazanır.
func TestPodScopeFallbackOrder(t *testing.T) {
	if !reflect.DeepEqual(runtimesig.PodGroupBy, []string{"resource.host.name", "resource.k8s.pod.name", "resource.service.instance.id"}) {
		t.Fatalf("PodGroupBy sırası değişti: %v", runtimesig.PodGroupBy)
	}
	for _, tc := range []struct {
		hit, want string
		tries     int
	}{
		{"resource.host.name", "resource.host.name", 1},
		{"resource.k8s.pod.name", "resource.k8s.pod.name", 2},
		{"resource.service.instance.id", "resource.service.instance.id", 3},
		{"", "", 3},
	} {
		var tried []string
		rate := func(_ context.Context, f chstore.MetricQueryFilter, _ string) ([]chstore.SpanMetricSeries, error) {
			last := f.Filters[len(f.Filters)-1]
			tried = append(tried, last.Key)
			if last.Op != "=" || len(last.Values) != 1 || last.Values[0] != "pod-alpha-7f9c" {
				t.Errorf("pod eşleyicisi yanlış: %+v", last)
			}
			if len(f.Filters) != 2 || f.Filters[0].Key != "service_name" {
				t.Errorf("servis kimliği eşleyicisi kayboldu: %+v", f.Filters)
			}
			if last.Key == tc.hit {
				return []chstore.SpanMetricSeries{{GroupKey: []string{"/a"}}}, nil
			}
			return nil, nil
		}
		label := ""
		base := podTestFilter()
		ser, err := withPodScopeRate(rate, "pod-alpha-7f9c", &label)(context.Background(), base, "rate")
		if err != nil {
			t.Fatal(err)
		}
		if label != tc.want || len(tried) != tc.tries || (tc.want != "") != (len(ser) > 0) {
			t.Errorf("hit=%q: label=%q tried=%v ser=%d", tc.hit, label, tried, len(ser))
		}
		if len(base.Filters) != 1 {
			t.Error("çağıranın süzgeç dilimi değiştirildi")
		}
	}
}

// Tüm adaylar hata verirse hata yükselir (aday döngüsü candidateErrors'a yazar);
// bir aday boş, biri hatalıysa "seri yok".
func TestPodScopeErrors(t *testing.T) {
	boom := errors.New("vm down")
	all := func(context.Context, chstore.MetricQueryFilter, string) ([]chstore.SpanMetricSeries, error) {
		return nil, boom
	}
	label := ""
	if _, err := withPodScopeRate(all, "pod-a", &label)(context.Background(), podTestFilter(), "rate"); !errors.Is(err, boom) {
		t.Errorf("tüm adaylar hatalıyken hata yutuldu: %v", err)
	}
	n := 0
	some := func(context.Context, chstore.MetricQueryFilter, string) ([]chstore.SpanMetricSeries, error) {
		n++
		if n == 1 {
			return nil, boom
		}
		return nil, nil
	}
	if ser, err := withPodScopeRate(some, "pod-a", &label)(context.Background(), podTestFilter(), "rate"); err != nil || len(ser) != 0 {
		t.Errorf("kısmi hata: ser=%v err=%v", ser, err)
	}
}

func TestPodScopeValidationAndKey(t *testing.T) {
	if _, ok := parsePodScope(strings.Repeat("a", 254)); ok {
		t.Error("254 karakter kabul edildi")
	}
	if _, ok := parsePodScope("pod\nx"); ok {
		t.Error("kontrol karakteri kabul edildi")
	}
	if pod, ok := parsePodScope(" pod-alpha-7f9c "); !ok || pod != "pod-alpha-7f9c" {
		t.Errorf("geçerli pod reddedildi: %q", pod)
	}
	a, b := podScopeKeySuffix("pod-alpha-7f9c"), podScopeKeySuffix("pod-beta-1a2b")
	if a == "" || a == b {
		t.Errorf("pod anahtarda ayrışmıyor: %q %q", a, b)
	}
	if a != podScopeKeySuffix("pod-alpha-7f9c") {
		t.Error("aynı pod farklı anahtar")
	}
}

// Negatif bağ pod kapsamında yazılmaz (pod'da seri yok ≠ serviste seri yok).
func TestPodScopeSkipsNegativeBinding(t *testing.T) {
	src := readThroughputSource(t)
	if got := strings.Count(src, `jobLabel == "" && pod == ""`); got != 2 {
		t.Errorf("negatif bağ korumaları %d yerde, beklenen 2", got)
	}
}
