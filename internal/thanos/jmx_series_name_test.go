package thanos

import "testing"

// v0.10.2529 — operator-reported (Trace › Metrics DB havuzu boş): JBoss
// datasource serisinin adı regular (data_source) ve XA (xa_data_source)
// etiketinden aynı kuralla çıkar; pod yalnız byPod'da eklenir.
func TestJMXSeriesNameDatasourceLabels(t *testing.T) {
	_, byDS := jmxGrouping("jboss_datasources_pool_in_use_count", false)
	_, byPod := jmxGrouping("jboss_datasources_pool_in_use_count", true)
	for _, tc := range []struct {
		name   string
		labels map[string]string
		names  []string
		want   string
	}{
		{"regular", map[string]string{"data_source": "OrdersDS", "pod": "app-1"}, byDS, "OrdersDS"},
		{"xa", map[string]string{"xa_data_source": "LedgerXADS", "pod": "app-1"}, byDS, "LedgerXADS"},
		{"both", map[string]string{"data_source": "OrdersDS", "xa_data_source": "LedgerXADS"}, byDS, "OrdersDS · LedgerXADS"},
		{"none", map[string]string{"pod": "app-1"}, byDS, ""},
		{"xa by pod", map[string]string{"xa_data_source": "LedgerXADS", "pod": "app-1"}, byPod, "LedgerXADS · app-1"},
	} {
		if got := jmxSeriesName(tc.labels, tc.names); got != tc.want {
			t.Errorf("%s: name = %q, want %q", tc.name, got, tc.want)
		}
	}
}
