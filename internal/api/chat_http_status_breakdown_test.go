package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func statusSeries(v float64, kv ...string) chstore.SpanMetricSeries {
	return chstore.SpanMetricSeries{GroupKey: kv, Points: []chstore.SpanMetricPoint{{Value: v}}}
}

// v0.10.2587 — top_errors breakdown=status: sorgu şekli, sınıflar, satırlar.
func TestStatusBreakdownQueries(t *testing.T) {
	in := svcREDInputs{fam: redFamilies[0], svcLabel: "service_name", statusLabel: "http_response_status_code", routeLabelOK: true}
	cur, prev := statusBreakdownQueries(in, "kasa-api", "host_name", 3600)
	for _, w := range []string{"sum by (http_response_status_code, http_route, host_name)", `service_name="kasa-api"`, "[3600s]"} {
		if !strings.Contains(cur, w) {
			t.Errorf("cur %q yok: %s", w, cur)
		}
	}
	if !strings.HasSuffix(prev, " offset 3600s))") || strings.Contains(cur, "offset") {
		t.Errorf("önceki pencere offset ile: cur=%s prev=%s", cur, prev)
	}
	in.routeLabelOK = false
	if cur, _ := statusBreakdownQueries(in, "kasa-api", "", 600); !strings.Contains(cur, "sum by (http_response_status_code) (") {
		t.Errorf("route / pod yokken yalnız durum etiketi: %s", cur)
	}
}

func TestComputeStatusBreakdown(t *testing.T) {
	cur := []chstore.SpanMetricSeries{
		statusSeries(900, `code="200"`, `route="/login"`, `pod="p1"`),
		statusSeries(80, `code="401"`, `route="/login"`, `pod="p1"`),
		statusSeries(20, `code="503"`, `route="/login"`, `pod="p2"`),
		statusSeries(5, `code="abc"`, `route="/x"`, `pod="p1"`), // tanınmayan kod sayılmaz
	}
	prev := []chstore.SpanMetricSeries{
		statusSeries(950, `code="200"`, `route="/login"`, `pod="p1"`),
		statusSeries(4, `code="401"`, `route="/login"`, `pod="p1"`),
		statusSeries(7, `code="500"`, `route="/old"`, `pod="p3"`), // yalnız önceki pencerede
	}
	b := computeStatusBreakdown(cur, prev, "code", "route", "pod")
	if b.ClassNow["2xx"] != 900 || b.ClassNow["4xx"] != 80 || b.ClassNow["5xx"] != 20 || b.ClassPrev["4xx"] != 4 {
		t.Fatalf("sınıflar: %+v / %+v", b.ClassNow, b.ClassPrev)
	}
	if len(b.Rows) != 3 || b.Rows[0].Code != "401" || b.Rows[0].Prev != 4 || b.Rows[2].Code != "500" || b.Rows[2].Now != 0 {
		t.Fatalf("satırlar: %+v", b.Rows)
	}
	txt := renderStatusBreakdownTR("login-svc", 3600, b, true, true, nil)
	for _, w := range []string{"4xx 80 (%8.0), önce 4", "- 401 · /login · p1 · 80 · 4", "- 500 · /old · p3 · 0 · 7"} {
		if !strings.Contains(txt, w) {
			t.Errorf("%q yok:\n%s", w, txt)
		}
	}
	if !strings.Contains(renderStatusBreakdownTR("s", 600, b, true, false, nil), "pod kırılımı YOK") {
		t.Error("pod etiketi yokken dürüst not")
	}
	if statusClass("503") != "5xx" || statusClass("0") != "" || statusClass("x") != "" {
		t.Error("statusClass")
	}
}

// v0.10.2587 — pod etiketi: host_name önce (prod), yoksa k8s_pod_name, yoksa "".
func TestVMPodLabel(t *testing.T) {
	var lm struct{ v vmetrics.LabelMap }
	if got := vmPodLabel(lm.v, map[string]bool{"host_name": true, "k8s_pod_name": true}); got != "host_name" {
		t.Errorf("host_name önce: %q", got)
	}
	if got := vmPodLabel(lm.v, map[string]bool{"k8s_pod_name": true}); got != "k8s_pod_name" {
		t.Errorf("k8s_pod_name: %q", got)
	}
	if got := vmPodLabel(lm.v, map[string]bool{"http_route": true}); got != "" {
		t.Errorf("pod etiketi yok: %q", got)
	}
}

// v0.10.2587 — exception gruplarında ilk / son görülme (görüntüleyenin saati);
// zaman bilgisiz eski çıktı bayt bayt.
func TestRenderServiceExceptionsAtSeen(t *testing.T) {
	ist, _ := time.LoadLocation("Europe/Istanbul")
	first := time.Date(2026, 12, 6, 0, 37, 0, 0, time.UTC).UnixNano()
	last := time.Date(2026, 12, 6, 0, 42, 0, 0, time.UTC).UnixNano()
	exs := []chstore.ExceptionRow{{Type: "java.net.SocketTimeoutException", Count: 12, FirstSeen: first, LastSeen: last}}
	got := renderServiceExceptionsAt("login-svc", exs, 3600, ist)
	if !strings.Contains(got, "- java.net.SocketTimeoutException · 12 kez · ilk 06.12 03:37 · son 06.12 03:42") {
		t.Errorf("ilk / son görülme:\n%s", got)
	}
	if old := renderServiceExceptionsTR("login-svc", exs, 3600); strings.Contains(old, "ilk ") {
		t.Errorf("zaman bilgisiz çıktı değişmemeli:\n%s", old)
	}
}
