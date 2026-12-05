package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestEvalLFArgCallMatches(t *testing.T) {
	for _, c := range []struct {
		name string
		want map[string]string
		call evalLFCall
		ok   bool
	}{
		{"varsayılan sort_by", map[string]string{"sort_by": "recent", "status": "error"},
			evalLFCall{Name: mcptools.FindTracesName, Args: `{"status":"error"}`}, true},
		{"status eksik", map[string]string{"sort_by": "recent", "status": "error"},
			evalLFCall{Name: mcptools.FindTracesName, Args: `{}`}, false},
		{"attr filters", map[string]string{"attr_key": "tenant.id", "attr_value": "t-042"},
			evalLFCall{Name: mcptools.FindTracesName, Args: `{"filters":[{"key":"tenant.id","value":"t-042"}]}`}, true},
		{"tam http kodu filters", map[string]string{"http_status": "500"},
			evalLFCall{Name: mcptools.FindTracesName, Args: `{"filters":[{"key":"http.response.status_code","value":"500"}]}`}, true},
		{"5xx aralığı karşılıksız", map[string]string{"http_status": "5xx"},
			evalLFCall{Name: mcptools.FindTracesName, Args: `{"status":"error"}`}, false},
		{"log metni words", map[string]string{"text": "connection reset"},
			evalLFCall{Name: mcptools.SearchLogsV2Name, Args: `{"words":"connection reset"}`}, true},
		{"log order karşılıksız", map[string]string{"order": "oldest"},
			evalLFCall{Name: mcptools.SearchLogsV2Name, Args: `{"severity":"error"}`}, false},
		{"metrik ailesi", map[string]string{"family": "jvm_threads"},
			evalLFCall{Name: mcptools.LFMetricChartName, Args: `{"metric":"threads"}`}, true},
		{"metrik pod kırılımı", map[string]string{"family": "db_pool", "pod": "x-1"},
			evalLFCall{Name: mcptools.LFMetricChartName, Args: `{"metric":"db_pool","group_by":"pod"}`}, true},
	} {
		if got := evalLFArgCallMatches(c.want, c.call); got != c.ok {
			t.Errorf("%s: got %v, want %v", c.name, got, c.ok)
		}
	}
}
