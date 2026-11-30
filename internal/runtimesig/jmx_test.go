package runtimesig

import "testing"

// v0.10.2517 — Thanos JMX keşfi → bilinen RuntimeJVM kaynakları. Bilinmeyen
// ad (client_java jvm_memory_bytes_max, jvm_threads_*) eşlenmez; süreç düzeyi
// ortak adaylar (process_files_*) dahil değil.
func TestResolveJMX(t *testing.T) {
	got := ResolveJMX([]string{
		"jvm_memory_bytes_used", "jvm_memory_bytes_max", "jvm_gc_collection_seconds_sum",
		"jvm_gc_collection_seconds_count", "jvm_threads_current", "process_files_open_files",
		"jboss_datasources_pool_in_use_count",
	})
	by := map[SignalKey]Resolved{}
	for _, r := range got {
		by[r.Signal] = r
	}
	// v0.10.2517 — client_java heap limiti (jvm_memory_bytes_max) artık bilinen kaynak: heap payı çıkar.
	if len(got) != 3 {
		t.Fatalf("heap_used + heap_limit + gc_time beklenir: %+v", got)
	}
	if l := by[SigHeapLimit]; l.Metric != "jvm_memory_bytes_max" || l.FilterKey != "area" || l.FilterValue != "heap" {
		t.Errorf("heap limit: %+v", l)
	}
	if h := by[SigHeapUsed]; h.Metric != "jvm_memory_bytes_used" || h.FilterKey != "area" || h.FilterValue != "heap" || h.Agg != "avg" {
		t.Errorf("heap: %+v", h)
	}
	if g := by[SigGCTime]; g.Metric != "jvm_gc_collection_seconds_sum" || g.Agg != "rate" {
		t.Errorf("gc: %+v", g)
	}
	// Bilinen limit adı keşifte varsa çözülür (kaynağın süzgeciyle).
	got = ResolveJMX([]string{"jvm_memory_used_bytes", "jvm_memory_limit_bytes", "jvm_gc_pause_seconds_sum"})
	if len(got) != 3 || got[0].Signal != SigHeapUsed || got[0].FilterKey != "jvm.memory.type" {
		t.Errorf("OTel / Micrometer yazımı: %+v", got)
	}
	if len(ResolveJMX([]string{"jvm_custom_heap_bytes", "jboss_x"})) != 0 {
		t.Error("bilinmeyen ad eşlenmemeli")
	}
}
