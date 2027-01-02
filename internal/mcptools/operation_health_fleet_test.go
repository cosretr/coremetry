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
	out, err := readFleetEndpoints(context.Background(), read, getOperationHealthArgs{Sort: "errors", Limit: 5})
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
	out, err := readFleetEndpoints(context.Background(), read, getOperationHealthArgs{Sort: "worsened"})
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
	out, _ = readFleetEndpoints(context.Background(), read, getOperationHealthArgs{Sort: "worsened"})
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
