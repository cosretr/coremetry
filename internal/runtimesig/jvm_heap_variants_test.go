package runtimesig

import (
	"context"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// heapProbeReader — yoklama okumasına (süzgeç etiketleriyle gruplu) şemaya göre
// yanıt verir; öteki okumalar boş.
type heapProbeReader struct {
	fakeReader
	probe map[string][]chstore.SpanMetricSeries // metrik adı → yoklama serileri
}

func (h *heapProbeReader) QueryMetric(_ context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
	h.queries = append(h.queries, q)
	if len(q.GroupBy) == 3 && q.GroupBy[0] == "jvm.memory.type" {
		return h.probe[q.Name], nil
	}
	return nil, nil
}

// Aynı ad (jvm_memory_used_bytes) üç etiket şemasıyla gelir; yalnız OTel
// şeması (jvm_memory_type) tanınırken Micrometer servislerinde heap boş
// dönüyordu. Şema seriden seçilir, havuz etiketi de onunla değişir.
func TestJVMHeapLabelVariants(t *testing.T) {
	now := time.Unix(0, fixNow)
	pt := series(func(int) float64 { return 1 })
	off := th()
	off.Mode = chstore.RuntimeSignalsOff
	cases := []struct {
		name         string
		gk           []string // yoklama grup anahtarı: jvm.memory.type, area, type
		key, genWant string
	}{
		{"otel agent", []string{"heap", "", ""}, "jvm.memory.type", "jvm.memory.pool.name"},
		{"micrometer", []string{"", "heap", ""}, "area", "id"},
		{"eski semconv", []string{"", "", "heap"}, "type", "pool"},
		// İkisi birden gelirse OTel şeması önce.
		{"otel + micrometer", []string{"heap", "heap", ""}, "jvm.memory.type", "jvm.memory.pool.name"},
	}
	for _, c := range cases {
		r := &heapProbeReader{probe: map[string][]chstore.SpanMetricSeries{}}
		r.names = []string{"jvm_memory_used_bytes", "jvm_memory_committed_bytes", "jvm_memory_max_bytes"}
		for _, n := range []string{"jvm_memory_used_bytes", "jvm_memory_committed_bytes"} {
			r.probe[n] = []chstore.SpanMetricSeries{
				toSMS([]string{"nonheap", "nonheap", "non_heap"}, pt), // heap dışı seri seçimi etkilemez
				toSMS(c.gk, pt),
			}
		}
		rep, err := Analyze(context.Background(), r, "svc-a", "java", "", off, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range []SignalKey{SigHeapUsed, SigHeapCommitted} {
			g, ok := rep.Profile.Get(k)
			if !ok || g.FilterKey != c.key || g.FilterValue != "heap" || g.GenLabel != c.genWant {
				t.Errorf("%s / %s: %+v ok=%v, beklenen süzgeç %s, havuz %s", c.name, k, g, ok, c.key, c.genWant)
			}
		}
		// Micrometer limiti kendi adıyla (jvm_memory_max_bytes) ve area etiketiyle.
		if l, ok := rep.Profile.Get(SigHeapLimit); !ok || l.Metric != "jvm_memory_max_bytes" || l.FilterKey != "area" || l.GenLabel != "id" {
			t.Errorf("%s: heap limit %+v ok=%v", c.name, l, ok)
		}
		// Sinyal başına TEK yoklama, sınırlı pencere.
		if len(r.queries) != 2 {
			t.Fatalf("%s: %d okuma, beklenen 2 yoklama", c.name, len(r.queries))
		}
		for _, q := range r.queries {
			if q.Service != "svc-a" || q.To.Sub(q.From) != filterProbeWindow || !q.PlainSeries {
				t.Errorf("%s: yoklama sınırsız / yanlış %+v", c.name, q)
			}
		}
	}
	// Veri yoksa profil OTel şemasında kalır (davranış değişmez).
	r := &heapProbeReader{}
	r.names = []string{"jvm_memory_used_bytes"}
	rep, _ := Analyze(context.Background(), r, "svc-a", "java", "", off, now)
	if g, _ := rep.Profile.Get(SigHeapUsed); g.FilterKey != "jvm.memory.type" || g.GenLabel != "jvm.memory.pool.name" {
		t.Errorf("verisiz: %+v", g)
	}
	if !IsRuntimeMetric("jvm_memory_max_bytes") {
		t.Error("katalog süzgeci jvm_memory_max_bytes adını düşürüyor")
	}
}
