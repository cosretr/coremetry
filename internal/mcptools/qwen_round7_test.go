package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Sohbet turu 7 (2027-01-02): araçların kanıtı olduğundan fazlasını söylemesin.

func TestClassLabelListsMessages(t *testing.T) {
	one := chstore.ErrorProfileRow{Message: "auth declined: fraud DECLINE"}
	if got := hrClassLabel(one); !strings.Contains(got, "fraud DECLINE") {
		t.Fatal(got)
	}
	one.Messages = []chstore.ErrorMessageCount{{Message: "auth declined: NSF", Count: 69}, {Message: "auth declined: fraud DECLINE", Count: 58}}
	got := hrClassLabel(one)
	if !strings.Contains(got, `"auth declined: NSF" 69, "auth declined: fraud DECLINE" 58`) {
		t.Fatal(got)
	}
}

func TestBaselineGapNote(t *testing.T) {
	for _, c := range []struct {
		covered, base float64
		want          string
	}{{0, 2400, "no data to compare"}, {600, 2400, "Only 10 of 40"}, {2400, 2400, ""}} {
		got := baselineGapNote(c.covered, c.base)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%v: %q", c, got)
		}
	}
}

func TestTranslateNameTR(t *testing.T) {
	for in, want := range map[string]string{"kart servisi": "card", "kart": "card", "card servisi": "", "müşteri ödeme": "customer-payment"} {
		if got := translateNameTR(in); got != want {
			t.Errorf("%q → %q, beklenen %q", in, got, want)
		}
	}
	idx := EntityCatalogIndex{Services: []string{"card-service", "loan-service"}}
	c := ResolveEntities(translateNameTR("kart servisi"), idx, 5)
	if len(c) != 1 || c[0].Name != "card-service" {
		t.Fatalf("aday: %+v", c)
	}
}

// Yol satırındaki süre, payının hesaplandığı süredir (tek sayı).
func TestChatPathUsesOwnTime(t *testing.T) {
	an := traceToolAnalysis{CriticalPath: []traceToolPathStep{
		{Service: "a", Name: "op", Kind: "server", SelfMs: 4889.3, SelfOnPathMs: 5528.6, SharePct: 81, Top: true},
		{Service: "a", Name: "call", Kind: "client", SelfMs: 1, SelfOnPathMs: 300, SharePct: 5}}}
	got := withOwnPathMs(an)
	if got.CriticalPath[0].SelfOnPathMs != 4889.3 || got.CriticalPath[1].SelfOnPathMs != 300 || an.CriticalPath[0].SelfOnPathMs != 5528.6 {
		t.Fatalf("%+v", got.CriticalPath)
	}
	if s := criticalSummaryTR(got); !strings.Contains(s, "4889,3") {
		t.Fatal(s)
	}
}

func TestFindTracesChatClock(t *testing.T) {
	start := time.Date(2027, 1, 2, 1, 49, 41, 0, time.UTC)
	rows := []chstore.TraceRow{{TraceID: "t1", RootName: "Loan.Apply", ServiceName: "loan-service", StartTime: start.UnixNano(), DurationMs: 10}}
	p := findTracesPlan{Service: "loan-service", Limit: 5, WindowS: 3600}
	out := findTracesChatPayload(p, chstore.TraceFilter{}, rows, false, start.Add(-time.Hour), start, 1)
	tr, _ := out["traces"].([]ftRow)
	if len(tr) != 1 || tr[0].StartISO != "2027-01-02T01:49:41Z" || out["root_op_is"] == nil {
		t.Fatalf("%+v", out)
	}
	if old := findTracesPayload(p, chstore.TraceFilter{}, rows, false, start.Add(-time.Hour), start); old["root_op_is"] != nil || old["traces"].([]ftRow)[0].StartISO != "" {
		t.Fatal("dış istemcinin gövdesi değişti")
	}
}

func TestChatReadHintsDefault(t *testing.T) {
	if h := chatReadHintsFrom(context.Background()); h.serviceSort != "" || h.pastWindow != 0 {
		t.Fatal(h)
	}
}

// Kuyruk kıyası aynı toplamı geriden okur ve hazır satır yazar.
func TestFlowCompare(t *testing.T) {
	prev := []mfTopic{{Destination: "stock.daily", Consumers: []mfParty{{Service: "risk", Spans: 700, P95Ms: 1540, AvgMs: 400, ErrPct: 0}}}}
	cur := []mfTopic{{Destination: "stock.daily", Consumers: []mfParty{{Service: "risk", Spans: 685, P95Ms: 1304, AvgMs: 380, ErrPct: 1.5}}, Producers: []mfParty{{Service: "orders", Spans: 9, P95Ms: 2}}}}
	got := flowCompareTR(prev, cur)
	if len(got) != 2 || got[0] != "stock.daily, tüketici risk: p95 1540,0 → 1304,0 ms, ortalama 400,0 → 380,0 ms, 700 → 685 mesaj, hata %0 → %1,50" || !strings.Contains(got[1], "kayıt yok") {
		t.Errorf("%q", got)
	}
	if flowBaseline(WithFlowBaseline(context.Background(), 24*time.Hour)) != 24*time.Hour || flowBaseline(WithFlowBaseline(context.Background(), 0)) != 0 {
		t.Error("kayma bağlamdan geçer")
	}
}

func TestDashboardGuide(t *testing.T) {
	a, ok := GuideForV2("", "dashboard nasıl oluşturuluyor", "", "")
	if !ok || !strings.Contains(strings.Join(a.Steps, " "), "Panel ekle") {
		t.Errorf("%+v", a)
	}
}

// Sohbette yol tarifi aracı ek konuları (dashboards) tanır; dış istemci eski tabloda.
func TestProductGuideToolChatTopics(t *testing.T) {
	h := productGuideTool(Deps{}).Handler
	arg := json.RawMessage(`{"question":"dashboard nasıl oluşturuluyor"}`)
	topic := func(ctx context.Context) string {
		out, err := h(ctx, arg)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	if got := topic(WithChatReads(context.Background())); !strings.Contains(got, `"topic":"dashboards"`) {
		t.Errorf("sohbet konusu: %s", got)
	}
	if got := topic(context.Background()); strings.Contains(got, `"topic":"dashboards"`) {
		t.Errorf("dış istemci değişmemeli: %s", got)
	}
}
