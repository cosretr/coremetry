package chstore

import (
	"strings"
	"testing"
)

func TestDBCallerPodsSQLBounded(t *testing.T) {
	sql := dbCallerPodsSQL()
	for _, want := range []string{"FROM entity_seen_5m", "service_name IN (?)", "k8s_pod IN (?)",
		"time_bucket >= toStartOfFiveMinute(?)", "time_bucket <= ?", "LIMIT 2000", "max_execution_time = 5"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("%q yok:\n%s", want, sql)
		}
	}
	// Boş cluster / namespace satırı elenirse belirsiz çift "tek" görünür.
	if strings.Contains(sql, "!= ''") {
		t.Fatalf("boş konumlar SQL'de elenmemeli:\n%s", sql)
	}
}

func TestApplyCallerPodLocs(t *testing.T) {
	callers := []DBCallerBreakdown{
		{Service: "orders", Pod: "orders-1"},  // tek konum
		{Service: "billing", Pod: "orders-1"}, // aynı pod adı, başka servis
		{Service: "orders", Pod: "worker-0"},  // iki cluster → belirsiz
		{Service: "orders", Pod: "vm-host-7"}, // K8s dışı
		{Service: "orders", Pod: "orders-0"},  // ikinci cluster namespace basmıyor → belirsiz
		{Service: "orders", Pod: "orders-2"},  // aynı cluster'da namespace'siz satır → konum belli
		{Service: "orders", Pod: "orders-3"},  // cluster'ı bilinmeyen satır var → belirsiz
		{Service: "orders", Pod: "orders-4"},  // yalnız cluster belli → bağlantı yok
	}
	applyCallerPodLocs(callers, []callerPodLoc{
		{"orders", "orders-1", "c-north", "shop"},
		{"orders", "worker-0", "c-north", "shop"},
		{"orders", "worker-0", "c-south", "shop"},
		{"orders", "orders-0", "c-north", "shop"},
		{"orders", "orders-0", "c-south", ""},
		{"orders", "orders-2", "c-north", ""},
		{"orders", "orders-2", "c-north", "shop"},
		{"orders", "orders-3", "c-north", "shop"},
		{"orders", "orders-3", "", "shop"},
		{"orders", "orders-4", "c-north", ""},
	})
	want := [][2]string{{"c-north", "shop"}, {"", ""}, {"", ""}, {"", ""},
		{"", ""}, {"c-north", "shop"}, {"", ""}, {"", ""}}
	for i, w := range want {
		if got := [2]string{callers[i].Cluster, callers[i].Namespace}; got != w {
			t.Errorf("satır %d: %v, beklenen %v", i, got, w)
		}
	}
}
