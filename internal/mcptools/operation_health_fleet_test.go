package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func epRow(svc, path string, calls, errs uint64, p99 float64) chstore.EndpointRow {
	return chstore.EndpointRow{Service: svc, Path: path, Method: "POST", Calls: calls, Errors: errs, ErrorRate: float64(errs) / float64(calls) * 100, P99Ms: p99}
}

// Filo sıralaması tek okumadır; geçit ile altındaki servis aynı isteği sayar.
func TestFleetEndpointsRankInOneRead(t *testing.T) {
	var qs []chstore.EndpointsQuery
	read := func(_ context.Context, q chstore.EndpointsQuery) ([]chstore.EndpointRow, error) {
		qs = append(qs, q)
		return []chstore.EndpointRow{epRow("gateway", "/pay", 5000, 400, 900), epRow("payments", "/pay", 5000, 400, 880), epRow("orders", "/o", 9000, 30, 100)}, nil
	}
	out, err := readFleetEndpoints(context.Background(), read, nil, getOperationHealthArgs{Sort: "errors", Limit: 5})
	if err != nil || len(qs) != 1 || qs[0].Service != "" || qs[0].Sort != "errors" || qs[0].Limit != 6 || !qs[0].SkipStatus {
		t.Fatalf("err %v, okumalar %+v", err, qs)
	}
	rows := out["rows"].([]FleetEndpointRow)
	if len(rows) != 3 || rows[0].Service != "gateway" || rows[0].SameAs != "payments /pay" || rows[1].SameAs != "gateway /pay" || rows[2].SameAs != "" {
		t.Fatalf("satırlar %+v", rows)
	}
	if n, _ := out["same_as_note"].(string); !strings.Contains(n, "toplama") {
		t.Fatalf("çift sayım notu yok: %v", out)
	}
}

// Kötüleşme = önceki eşit pencereye göre artış; yüksek ama değişmeyen oran değil.
func TestFleetEndpointsWorsened(t *testing.T) {
	cur := []chstore.EndpointRow{epRow("a", "/steady", 10000, 2000, 300), epRow("b", "/worse", 8000, 640, 300), epRow("c", "/slow", 8000, 8, 2400), epRow("d", "/new", 8000, 800, 100)}
	prior := []chstore.EndpointRow{epRow("a", "/steady", 10000, 2010, 300), epRow("b", "/worse", 8000, 80, 300), epRow("c", "/slow", 8000, 8, 400)}
	n := 0
	read := func(_ context.Context, q chstore.EndpointsQuery) ([]chstore.EndpointRow, error) {
		if n++; n == 1 {
			if q.Limit != fleetEndpointPool {
				t.Errorf("aday havuzu %d", q.Limit)
			}
			return cur, nil
		}
		return prior, nil
	}
	out, err := readFleetEndpoints(context.Background(), read, nil, getOperationHealthArgs{Sort: "worsened"})
	if err != nil || n != 2 {
		t.Fatalf("err %v, %d okuma", err, n)
	}
	got := map[string]bool{}
	for _, r := range out["rows"].([]FleetEndpointRow) {
		got[r.Service] = true
		if len(r.Worse) == 0 || r.PriorP99Ms == nil {
			t.Errorf("gerekçesiz satır %+v", r)
		}
	}
	if len(got) != 2 || !got["b"] || !got["c"] {
		t.Fatalf("kötüleşenler %v", got)
	}
	n, cur = 0, prior
	out, _ = readFleetEndpoints(context.Background(), read, nil, getOperationHealthArgs{Sort: "worsened"})
	if out["note"] != fleetEndpointNoWorseTR || out["count"] != 0 {
		t.Fatalf("kötüleşen yokken: %v", out)
	}
}

// "200 ms altında" — satırları eşiğe göre sunucu ayırır (229 ms altında sayılmaz).
func TestStampThreshold(t *testing.T) {
	out := map[string]any{"rows": []OperationHealthRow{{Path: "Hold", P99Ms: 198}, {Path: "ScoreCard", P99Ms: 229}}}
	stampThreshold(WithAskedThreshold(context.Background(), 200), out)
	b, _ := json.Marshal(out["asked_threshold"])
	if string(b) != `{"p99_at_or_over":["ScoreCard (p99 229 ms)"],"p99_under":["Hold (p99 198 ms)"],"threshold_ms":200}` {
		t.Fatalf("%s", b)
	}
	plain := map[string]any{"rows": out["rows"]}
	if stampThreshold(context.Background(), plain); plain["asked_threshold"] != nil {
		t.Fatal("eşik sorulmadıysa alan yok")
	}
}

// Görünmeyen tüketici "kimse okumuyor" demek değildir.
func TestUnseenConsumersNote(t *testing.T) {
	if n := unseenConsumersTR([]MessagingHealthRow{{ProduceCalls: 9}, {ProduceCalls: 9, ConsumeCalls: 9}}); !strings.Contains(n, "1 hedefte") || !strings.Contains(n, "göstermez") {
		t.Fatalf("%q", n)
	}
	if n := unseenConsumersTR([]MessagingHealthRow{{ProduceCalls: 9, ConsumeCalls: 9}}); n != "" {
		t.Fatalf("%q", n)
	}
}

func TestListHosts(t *testing.T) {
	pct := func(v float64) *float64 { return &v }
	hosts := []HostFact{{Host: "win-1", OS: "windows", DiskPct: pct(70)}, {Host: "win-2", OS: "Windows Server 2019", DiskPct: pct(91.4), Disk: "D:"},
		{Host: "win-3", OS: "windows"}, {Host: "lin-1", OS: "linux", DiskPct: pct(99)}, {Host: "pod-1", OS: "windows", Pod: true}}
	call := func(hosts []HostFact, args string) map[string]any {
		d := Deps{Hosts: func(_ context.Context, from, to time.Time) (HostsRead, error) {
			if to.Sub(from) != time.Hour {
				t.Errorf("pencere %v", to.Sub(from))
			}
			return HostsRead{Hosts: hosts, DiskWarnPct: 85}, nil
		}}
		v, err := listHostsTool(d).Handler(context.Background(), json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return v.(map[string]any)
	}
	out := call(hosts, `{"os":"windows","metric":"disk"}`)
	rows := out["hosts"].([]HostFact)
	if len(rows) != 3 || rows[0].Host != "win-2" || rows[2].Host != "win-3" {
		t.Fatalf("sıra %+v", rows)
	}
	sum := out["summary"].(string)
	for _, want := range []string{"3 Windows sunucu", "%85 eşiğini aşan 1", "%91,4", "1 tanesi bu ölçüyü göndermiyor"} {
		if !strings.Contains(sum, want) {
			t.Errorf("özette %q yok: %s", want, sum)
		}
	}
	none := call([]HostFact{{Host: "lin-1", OS: "linux"}}, `{"os":"windows","metric":"disk"}`)
	if none["empty"] != true || none["page_url"] != "/hosts" || !strings.Contains(none["summary"].(string), "cevaplayamam") {
		t.Fatalf("veri yokken %v", none)
	}
	if unread := call([]HostFact{{Host: "win-3", OS: "windows"}}, `{"os":"windows","metric":"disk"}`); !strings.Contains(unread["summary"].(string), "dolu ya da boş denemez") {
		t.Fatalf("ölçü yokken %v", unread)
	}
}

// Önceki pencere boşsa kıyas yoktur: "kötüleşen yok" denmez.
func TestWorsenedNeedsAPriorWindow(t *testing.T) {
	cur := []chstore.EndpointRow{epRow("a", "/x", 9000, 4500, 300), epRow("b", "/y", 9000, 9, 300)}
	run := func(prior []chstore.EndpointRow) map[string]any {
		n := 0
		out, err := readFleetEndpoints(context.Background(), func(context.Context, chstore.EndpointsQuery) ([]chstore.EndpointRow, error) {
			if n++; n == 1 {
				return cur, nil
			}
			return prior, nil
		}, nil, getOperationHealthArgs{Sort: "worsened"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := run(nil); out["note"] != fleetEndpointEmptyPriorTR || out["count"] != 0 {
		t.Errorf("boş önceki pencere: %v", out)
	}
	out := run([]chstore.EndpointRow{epRow("b", "/y", 9000, 9, 300)})
	if out["note"] != fleetEndpointNoWorseTR || out["not_compared"] != 1 || !strings.Contains(out["not_compared_note"].(string), "1 endpoint") {
		t.Errorf("kıyasa girmeyen sayılmalı: %v", out)
	}
}

// HTTP endpoint'i olmayan servis operasyonlarından kıyaslanır; cevap filoyu anlatmaz.
func TestWorsenedServiceWithoutHTTP(t *testing.T) {
	none := func(context.Context, chstore.EndpointsQuery) ([]chstore.EndpointRow, error) { return nil, nil }
	ops := func(rows ...chstore.OperationSummary) operationsReader {
		return func(_ context.Context, service string, _, _ time.Time) ([]chstore.OperationSummary, error) {
			if service != "grpc-svc" {
				t.Errorf("servis %q", service)
			}
			return rows, nil
		}
	}
	args := getOperationHealthArgs{Service: "grpc-svc", Sort: "worsened"}
	out, _ := readFleetEndpoints(context.Background(), none, ops(), args)
	if r := strings.Join(out["reasons"].([]string), " "); strings.Contains(r, "hiçbir serviste") || out["sort"] != "worsened" {
		t.Errorf("boş servis: %v", out)
	}
	out, _ = readFleetEndpoints(context.Background(), none, ops(
		chstore.OperationSummary{Name: "Hold", SpanCount: 9000, ErrorCount: 900, ErrorRate: 10, P99Ms: 200, HasPrior: true, PriorSpanCount: 9000, PriorErrorRate: 1, PriorP99Ms: 200},
		chstore.OperationSummary{Name: "Get", SpanCount: 9000, P99Ms: 200, HasPrior: true, PriorSpanCount: 9000, PriorP99Ms: 200}), args)
	rows := out["rows"].([]FleetEndpointRow)
	if len(rows) != 1 || rows[0].Path != "Hold" || out["source"] != "operation_summary_5m" || out["sort"] != "worsened" {
		t.Errorf("operasyon kıyası: %v", out)
	}
}

// Okunamayan ölçü "gönderilmiyor" diye anlatılmaz.
func TestHostsUnreadMetricIsNotUnsent(t *testing.T) {
	v := 40.0
	two := []HostFact{{Host: "h1"}, {Host: "h2"}}
	sum := func(r HostsRead, a listHostsArgs) string {
		return hostsPayload(r, a, 3600, 10)["summary"].(string)
	}
	got := sum(HostsRead{Hosts: two, Unread: []string{"diskler ve dikkat isteyenler"}, UnreadMetrics: []string{"disk"}}, listHostsArgs{Metric: "disk"})
	if !strings.Contains(got, "OKUNAMADI") || strings.Contains(got, "göndermiyor") {
		t.Errorf("%s", got)
	}
	got = sum(HostsRead{Hosts: []HostFact{{Host: "h1", CPUPct: &v}, {Host: "h2"}}, UnreadMetrics: []string{"cpu"}}, listHostsArgs{Metric: "cpu"})
	if !strings.Contains(got, "1 tanesinin değeri okunamadı") || strings.Contains(got, "göndermiyor") {
		t.Errorf("%s", got)
	}
	if got = sum(HostsRead{Hosts: two, UnreadMetrics: []string{"disk"}}, listHostsArgs{Metric: "memory"}); !strings.Contains(got, "göndermiyor") {
		t.Errorf("başka ölçünün eksiği: %s", got)
	}
}
