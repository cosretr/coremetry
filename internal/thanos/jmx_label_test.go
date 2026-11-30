package thanos

import (
	"strings"
	"testing"
)

// v0.10.2517 — wildfly_ öneki keşif + trend kapısından geçer; [a-z0-9_]
// enjeksiyon kalkanı aynen. Trend sorgusunun tek etiket süzgeci (runtimesig
// kaynağının tanımı) doğrulanır ve kaçışlanır.
func TestJMXWildflyAndLabelFilter(t *testing.T) {
	for _, ok := range []string{"wildfly_datasources_pool_in_use_count", "wildfly_datasources_pool_available_count_total", "jvm_memory_bytes_used"} {
		if !ValidJMXMetric(ok) {
			t.Errorf("ValidJMXMetric(%q) true olmalı", ok)
		}
	}
	for _, bad := range []string{"wildfly-x", "WILDFLY_X", "wildfly_x} or vector(1)", "wildflyx", "undertow_x"} {
		if ValidJMXMetric(bad) {
			t.Errorf("ValidJMXMetric(%q) false olmalı", bad)
		}
	}
	if b, _ := jmxGrouping("wildfly_datasources_pool_in_use_count", false); b != "data_source, xa_data_source" {
		t.Errorf("wildfly datasource grouping: %q", b)
	}

	q := jmxTrendQueryF("shop", "core", "jvm_memory_bytes_used", false, "core-0", JMXLabelFilter{Key: "area", Value: "heap"})
	if !strings.Contains(q, `pod="core-0",area="heap"`) || !strings.HasPrefix(q, "sum(") {
		t.Errorf("heap süzgeci: %q", q)
	}
	q = jmxTrendQueryF("shop", "core", "jvm_memory_used_bytes", false, "core-0", JMXLabelFilter{Key: "jvm.memory.type", Value: `he"ap`})
	if !strings.Contains(q, `jvm_memory_type="he\"ap"`) {
		t.Errorf("noktalı anahtar + kaçış: %q", q)
	}
	q = jmxTrendQueryF("shop", "core", "jvm_gc_collection_seconds_sum", false, "core-0", JMXLabelFilter{})
	if !strings.HasPrefix(q, "sum(rate(jvm_gc_collection_seconds_sum{") {
		t.Errorf("GC saniyesi rate'lenmeli: %q", q)
	}
	if q := jmxTrendQueryF("shop", "core", "jvm_x", false, "", JMXLabelFilter{Key: `a"} or vector(1`, Value: "v"}); strings.Contains(q, "vector(1") {
		t.Errorf("geçersiz anahtar sorguya girmemeli: %q", q)
	}
	for k, want := range map[string]bool{"area": true, "jvm_memory_type": true, "a-b": false, "": false, "1x": false, `a"`: false} {
		if ValidJMXLabel(k) != want {
			t.Errorf("ValidJMXLabel(%q) = %v", k, !want)
		}
	}
	if PromLabelKey("jvm.memory.type") != "jvm_memory_type" {
		t.Error("PromLabelKey")
	}
}
