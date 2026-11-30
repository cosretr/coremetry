package runtimesig

import "testing"

// v0.10.2514 — JVM GC sinyalleri yalnız OTel Java agent adını tanıyordu;
// Micrometer (jvm_gc_pause_seconds_*) ve client_java (jvm_gc_collection_seconds_*)
// ile ölçülen servislerde GC grafikleri metrik kaynağında boş kalıyordu.
func TestJVMGCFallbackNames(t *testing.T) {
	cases := []struct {
		name          string
		cat           []string
		time, collect string
	}{
		{"otel agent", []string{"jvm_gc_duration_seconds_sum", "jvm_gc_duration_seconds_count"}, "jvm_gc_duration_seconds_sum", "jvm_gc_duration_seconds_count"},
		{"micrometer", []string{"jvm_gc_pause_seconds_sum", "jvm_gc_pause_seconds_count", "jvm_gc_pause_seconds_max"}, "jvm_gc_pause_seconds_sum", "jvm_gc_pause_seconds_count"},
		{"client_java", []string{"jvm_gc_collection_seconds_sum", "jvm_gc_collection_seconds_count"}, "jvm_gc_collection_seconds_sum", "jvm_gc_collection_seconds_count"},
		// İkisi birden varsa OTel adı önce (aile başına tek seçim).
		{"otel + micrometer", []string{"jvm_gc_pause_seconds_sum", "jvm_gc_duration_seconds_sum", "jvm_gc_pause_seconds_count", "jvm_gc_duration_seconds_count"}, "jvm_gc_duration_seconds_sum", "jvm_gc_duration_seconds_count"},
	}
	for _, c := range cases {
		p := Resolve(RuntimeJVM, c.cat)
		if g, ok := p.Get(SigGCTime); !ok || g.Metric != c.time {
			t.Errorf("%s: GC süresi %q (ok=%v), beklenen %q", c.name, g.Metric, ok, c.time)
		}
		if g, ok := p.Get(SigGCCollections); !ok || g.Metric != c.collect {
			t.Errorf("%s: GC sayısı %q (ok=%v), beklenen %q", c.name, g.Metric, ok, c.collect)
		}
	}
	for _, n := range []string{"jvm_gc_pause_seconds_sum", "jvm_gc_collection_seconds_count"} {
		if !IsRuntimeMetric(n) {
			t.Errorf("katalog süzgeci %s adını düşürüyor", n)
		}
	}
}

// v0.10.2517 — client_java / JMX exporter heap limiti: jvm_memory_bytes_max{area="heap"}.
func TestJVMHeapLimitClientJava(t *testing.T) {
	p := Resolve(RuntimeJVM, []string{"jvm_memory_bytes_used", "jvm_memory_bytes_max"})
	u, ok := p.Get(SigHeapUsed)
	if !ok || u.Metric != "jvm_memory_bytes_used" || u.FilterKey != "area" || u.FilterValue != "heap" {
		t.Fatalf("heap kullanım: %+v ok=%v", u, ok)
	}
	l, ok := p.Get(SigHeapLimit)
	if !ok || l.Metric != "jvm_memory_bytes_max" || l.FilterKey != "area" || l.FilterValue != "heap" {
		t.Fatalf("heap limit: %+v ok=%v", l, ok)
	}
	// OTel adı varsa o önce.
	if l, _ := Resolve(RuntimeJVM, []string{"jvm_memory_bytes_max", "jvm_memory_limit_bytes"}).Get(SigHeapLimit); l.Metric != "jvm_memory_limit_bytes" {
		t.Errorf("OTel limit adı önce gelmeli, gelen %q", l.Metric)
	}
}
