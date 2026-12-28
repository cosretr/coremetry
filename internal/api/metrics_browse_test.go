package api

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func browseRows(names ...string) []metricNameRow {
	in := make([]chstore.MetricInfo, 0, len(names))
	for _, n := range names {
		u, typ := vmetrics.DescribeMetricName(n)
		in = append(in, chstore.MetricInfo{Name: n, Unit: u, Type: typ})
	}
	return annotateMetricNames(in, metricSourceVM, nil, nil)
}

func labelsOfPage(r browseResponse) string {
	out := []string{}
	for _, m := range r.Metrics {
		out = append(out, m.Label+":"+m.Kind)
	}
	return strings.Join(out, " ")
}

func TestBrowseFoldsHistogramParts(t *testing.T) {
	got := browsePage(browseRows(
		"http_request_duration_seconds_bucket", "http_request_duration_seconds_count", "http_request_duration_seconds_sum",
		"http_request_duration_seconds", // aynı aile taban adla da yazılmışsa ikinci satır olmaz
		"queue_message_count",           // `_bucket`'ı yok: gerçek sayaç olabilir, durur
		"jvm_memory_used_bytes",
	), browseFilter{Limit: 24})
	if want := "http_request_duration_seconds:histogram jvm_memory_used_bytes:gauge queue_message_count:counter"; labelsOfPage(got) != want || got.Total != 3 {
		t.Fatalf("got %q total %d, want %q", labelsOfPage(got), got.Total, want)
	}
	if got.Metrics[0].Name != "http_request_duration_seconds_bucket" || got.Metrics[0].Unit != "s" {
		t.Errorf("histogram satırı sorgunun okuduğu seriyi ve birimi taşımalı: %+v", got.Metrics[0])
	}
}

func TestBrowseFiltersBeforePaging(t *testing.T) {
	rows := browseRows("db_a_total", "db_b_total", "db_pool_size", "kafka_lag", "kafka_out_total", "up")
	rows[3].Help = "Tüketicinin geride kaldığı kayıt"
	cases := []struct {
		name  string
		f     browseFilter
		want  string
		total int
	}{
		{"tür sayfadan önce", browseFilter{Kind: "counter", Limit: 2}, "db_a_total:counter db_b_total:counter", 3},
		{"ikinci sayfa", browseFilter{Kind: "counter", Limit: 2, Offset: 2}, "kafka_out_total:counter", 3},
		{"listenin ötesi boş", browseFilter{Limit: 2, Offset: 99}, "", 6},
		{"aile", browseFilter{Family: "kafka", Limit: 9}, "kafka_lag:gauge kafka_out_total:counter", 2},
		{"açıklamada arama", browseFilter{Q: "geride kayıt", Limit: 9}, "kafka_lag:gauge", 1},
		{"her parça aranır", browseFilter{Q: "db total", Limit: 9}, "db_a_total:counter db_b_total:counter", 2},
	}
	for _, tc := range cases {
		got := browsePage(rows, tc.f)
		if labelsOfPage(got) != tc.want || got.Total != tc.total {
			t.Errorf("%s: got %q total %d", tc.name, labelsOfPage(got), got.Total)
		}
	}
	// Aile sayıları seçili aileden etkilenmez; tek üyeli aile (up) listelenmez.
	fams, _ := json.Marshal(browsePage(rows, browseFilter{Family: "kafka", Limit: 9}).Families)
	if string(fams) != `[{"name":"db","count":3},{"name":"kafka","count":2}]` {
		t.Errorf("families %s", fams)
	}
}

func TestBrowseReportedTypeBeatsSuffix(t *testing.T) {
	rows := annotateMetricNames([]chstore.MetricInfo{{Name: "queue_message_count"}, {Name: "gc_pause_count"}}, metricSourceVM,
		map[string]vmetrics.MetricMetadata{"queue_message_count": {Type: "gauge", Help: "Bekleyen mesaj"}}, nil)
	got := browsePage(rows, browseFilter{Limit: 9}).Metrics
	if got[0].Kind != "counter" || !got[0].Estimated || got[1].Kind != "gauge" || got[1].Estimated {
		t.Errorf("bildirilen tür son eki yenmeli: %+v", got)
	}
}

func TestTopFamiliesKeepsSelection(t *testing.T) {
	counts := map[string]int{"rare": 1}
	for i := range 20 {
		counts[string(rune('a'+i))] = 20 - i
	}
	got := topFamilies(counts, "rare")
	if len(got) != browseFamilyMax {
		t.Fatalf("len %d", len(got))
	}
	found := false
	for _, f := range got {
		found = found || f.Name == "rare"
	}
	if !found {
		t.Error("seçili aile listeden düşmemeli")
	}
}

// Sayfa, arama ve süzgeç değişince VM'e yeni okuma gitmez; cluster kapsamı
// ad okumasına uygulanır ve önbellek girdisini ayırır.
func TestBrowseReadsCatalogueOnce(t *testing.T) {
	fv := newFakeVM(t, func(path string, _ url.Values) (int, string) {
		if path == "/api/v1/label/__name__/values" {
			return 200, `{"status":"success","data":["db_a_total","db_b_total","kafka_lag"]}`
		}
		return 200, `{"status":"success","data":{}}`
	})
	s := fv.server()
	for _, u := range []string{"", "?q=db", "?kind=gauge", "?offset=1&limit=1", "?family=db"} {
		if code, m := discGet(t, s.browseMetrics, "/api/metrics/browse"+u, ""); code != 200 || m["source"] != "vm" {
			t.Fatalf("%s: %d %v", u, code, m)
		}
	}
	const p = "/api/v1/label/__name__/values"
	if n := len(fv.requestsTo(p)); n != 1 {
		t.Fatalf("ad listesi %d kez okundu, 1 beklenir", n)
	}
	discGet(t, s.browseMetrics, "/api/metrics/browse?cluster=acme-prod-1", "")
	reqs := fv.requestsTo(p)
	if len(reqs) != 2 || !strings.Contains(strings.Join(reqs[1].Values["extra_filters[]"], ""), "acme-prod-1") {
		t.Fatalf("cluster kapsamı: %+v", reqs)
	}
}
