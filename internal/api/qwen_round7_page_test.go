package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func r7Offered(string) bool { return true }

// Sayfanın kuyruğu, veritabanı ve pod'u sorunun öznesidir.
func TestPageFocusPlan(t *testing.T) {
	queue := pageFocus(&agentctx.PageContext{Page: "topic", Topic: "stock.daily · kafka · (default)"})
	if queue == nil || queue.Kind != focusQueue || queue.Name != "stock.daily" {
		t.Fatalf("kuyruk: %+v", queue)
	}
	db := pageFocus(&agentctx.PageContext{Page: "database", Database: "oracle://db-1/STOCK"})
	if db == nil || db.Kind != focusDatabase || db.ID != "oracle://db-1/STOCK" {
		t.Fatalf("veritabanı: %+v", db)
	}
	for _, c := range []struct {
		name, q, service, baseline string
		focus                      *chatFocus
		tool, want                 string
	}{
		{"kuyruk sorunu", "bu kuyrukta sorun var mi", "", "", queue, mcptools.MessagingFlowName, `"topic":"stock.daily"`},
		{"konuşma servise kaymış kuyruk", "düne göre daha mı yavaş bu kuyruk", "orders", "yesterday", queue, mcptools.MessagingFlowName, `"topic":"stock.daily"`},
		{"kuyruk filosu", "kuyruklarda sorun var mı", "", "", queue, messagingHealthTool, ""},
		{"servis adı yazıldı", "orders nasıl", "orders", "", queue, "", ""},
		{"veritabanı düne göre", "düne göre nasil burasi", "", "yesterday", db, dbHealthToolName, `"database":"oracle://db-1/STOCK"`},
		{"yol tarifi", "bu kuyruğu nasıl eklerim", "", "", queue, "", ""},
	} {
		tool, args, ok := subjectPrefetchPlan(subjectPrefetchIn{Question: c.q, Service: c.service, Baseline: c.baseline, PageFocus: c.focus, RangeS: 3600, Offered: r7Offered})
		if ok != (c.tool != "") || tool != c.tool || !strings.Contains(string(args), c.want) {
			t.Errorf("%s: %q %s ok=%v", c.name, tool, args, ok)
		}
	}
	tool, args, ok := subjectPrefetchPlan(subjectPrefetchIn{Question: "belleği niye yüksek bunun", Pod: "orders-7c9f-x2k4p", PodService: "orders", Offered: r7Offered})
	if !ok || tool != mcptools.LFServiceHealthName || !strings.Contains(string(args), `"aspect":"pods"`) {
		t.Errorf("pod: %q %s", tool, args)
	}
}

func TestFlowBaselineShift(t *testing.T) {
	for base, want := range map[string]time.Duration{"yesterday": 24 * time.Hour, "last_week": 168 * time.Hour, "previous": time.Hour, "deploy": 0, "": 0} {
		if got := flowBaselineShift(base, 3600); got != want {
			t.Errorf("%q: %s", base, got)
		}
	}
}

// Endpoint sayfasında kıyas ve hata sorusu endpoint'in sorusudur.
func TestPageEndpointMention(t *testing.T) {
	ctx := withPageEndpoint(context.Background(), &agentctx.PageContext{Page: "endpoint", Service: "edge-api", Operation: "/api/v1/orders"})
	for q, base := range map[string]string{"dune göre nasil": "yesterday", "hangi hatalar var": "", "en sik hangi hata mesaji var burda": ""} {
		if got := pageEndpointMention(ctx, q, base, nil); got != "/api/v1/orders edge-api" {
			t.Errorf("%q: %q", q, got)
		}
	}
	for _, q := range []string{"orders-api nasıl", "bu endpointi nasıl eklerim", "teşekkürler", "tüm servislerde hata var mı"} {
		if got := pageEndpointMention(ctx, q, "", nil); got != "" {
			t.Errorf("%q sayfaya çekilmemeli: %q", q, got)
		}
	}
	if got := pageEndpointMention(withPageEndpoint(context.Background(), &agentctx.PageContext{Page: "service", Operation: "/x"}), "hangi hatalar var", "", nil); got != "" {
		t.Errorf("servis sayfası: %q", got)
	}
}

// Hata mesajları sayılarıyla, çoktan aza; kıyas adı ve yüzde doğru.
func TestOperationEvidenceWording(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	at := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	got := opErrMessagesTR(chstore.ErrorProfile{From: at, To: at.Add(time.Hour), TotalErrors: 127, Rows: []chstore.ErrorProfileRow{
		{Messages: []chstore.ErrorMessageCount{{Message: "fraud block", Count: 58}}},
		{Messages: []chstore.ErrorMessageCount{{Message: "insufficient funds", Count: 69}}}}}, loc, 3600)
	if i, j := strings.Index(got, `"insufficient funds" 69`), strings.Index(got, `"fraud block" 58`); i < 0 || j < i || !strings.Contains(got, "12:00") {
		t.Errorf("mesajlar: %s", got)
	}
	p := &opPrefetch{Operation: "op", loc: loc, prevLabel: "dün aynı saatler", RangeS: 3600, From: at, To: at.Add(time.Hour)}
	p.Current = chstore.OpRED{Measured: true, Calls: 797, Errors: 126, P99Ms: 1061}
	p.Previous = chstore.OpRED{Measured: true, Calls: 1423, Errors: 237, P99Ms: 1237}
	sum := p.summary()
	if !strings.Contains(sum, "Çağrı 797 (dün aynı saatler 1423") || !strings.Contains(sum, "%15,8 (önce %16,7)") {
		t.Errorf("özet: %s", sum)
	}
	h := &opHistory{StepS: 1800, From: at, To: at.Add(20 * time.Hour)}
	for i := 0; i < 40; i++ {
		h.Points = append(h.Points, chstore.OpREDPoint{Start: at.Add(time.Duration(i) * 30 * time.Minute), Calls: 1000, Errors: 183, P99Ms: 100})
	}
	if on := h.onsetText(loc); !strings.Contains(on, "ortanca %18,3") {
		t.Errorf("yüzde işareti: %s", on)
	}
	if s := h.short(loc); strings.Count(s, "\n- ") != opHistoryShown || !strings.Contains(s, "daha eski 28 dilim") {
		t.Errorf("seyir: %s", s)
	}
	if d := withPrevLabel("x; önceki eşit pencereye göre.", "dün aynı saatler"); d != "x; dün aynı saatler ile kıyas." {
		t.Error(d)
	}
}

// Tavana dayanan okuma pencerenin en yavaşını bilemez.
func TestDrillLabelsSayTheSample(t *testing.T) {
	full := make([]chstore.TraceRow, opTraceLimit)
	if opTracesComplete([][]chstore.TraceRow{nil, full}, []bool{true, true}) || !opTracesComplete([][]chstore.TraceRow{full, full[:3]}, []bool{true, true}) {
		t.Error("tamlık yalnız bütün trace'lerin okumasına bakar")
	}
	in := []drillCandidate{{Label: "en yavaş"}, {Label: "en yavaş hatalı"}}
	out := sampledDrillLabels(in)
	if out[0].Label != "örneklerin en yavaşı" || out[1].Label != "örneklerin en yavaş hatalısı" || in[0].Label != "en yavaş" {
		t.Errorf("%+v", out)
	}
}

// Not, araç gövdesinin ham JSON'u değil düz satırlarıdır.
func TestProblemNoteIsProse(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"tool": "compare_windows", "evidence": "KISACA: orders p99 1,5 sn → 1,4 sn.\nYorum: farkı söyle.\nCevap kuralı: sayıları yaz.\n- Pencere 1: 100 span"})
	got := problemNoteText("compare_windows", string(body))
	if got != "CoSRE bulgusu (compare_windows): KISACA: orders p99 1,5 sn → 1,4 sn. - Pencere 1: 100 span" {
		t.Error(got)
	}
	if got := problemNoteText("x", `{"a":1}`); !strings.Contains(got, `{"a":1}`) {
		t.Error("düz satırı olmayan gövde kaybolmaz: " + got)
	}
}

func TestLivePresetWindow(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	live := &agentctx.PageContext{TimeRange: &agentctx.PageRange{Preset: "1h"}}
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	if !livePresetWindow(live, 3600, ago(3*time.Minute), now) {
		t.Error("son 1 saat canlıdır")
	}
	if livePresetWindow(live, 7200, ago(3*time.Minute), now) || livePresetWindow(live, 3600, ago(5*time.Hour), now) ||
		livePresetWindow(&agentctx.PageContext{TimeRange: &agentctx.PageRange{Preset: "custom"}}, 3600, ago(3*time.Minute), now) {
		t.Error("seçilmiş geçmiş pencere canlı sayılmaz")
	}
}

func TestChartsFollowTheQuestion(t *testing.T) {
	if !latencyOnlyAsk("düne göre daha mı yavaş bu") || latencyOnlyAsk("hata oranı ve p99 nasıl") {
		t.Error("gecikme sorusu")
	}
	if !podStateAsk("restart olmus mu hic") || podStateAsk("pod bellek grafiği çiz") || podStateAsk("podlar nasıl") {
		t.Error("pod durumu sorusu")
	}
	for _, off := range []bool{true, false} {
		lt := &lfTurn{noPodCharts: off}
		lt.add(lfOut{charts: []string{"c"}, route: guidedRoute{Intent: guidedPodHealth}})
		if charts, _ := lt.drainTo(func(string, any) {}, nil); (len(charts) == 0) != off {
			t.Errorf("noPodCharts=%v: %v", off, charts)
		}
	}
	if f := podHTTPChartFencesAt("orders", time.Unix(100, 0), time.Unix(3700, 0)); strings.Count(f, `"toNs":3700000000000`) != 2 {
		t.Error(f)
	}
}

// Kanıtta parantezli oranla yazılan bellek değeri ve taşınan ad işaretlenmez.
func TestVerifyAcceptsMiBWithShare(t *testing.T) {
	ev := verifyEvidence{Texts: []string{"- orders-7c9f: bellek 513 MiB (limitin %50'si)\nbilling-service"}}
	r := verifyAnswer(verifyTierGuided, "Bellek 513 MiB, limitin %50'si. `billing-service` çağırıyor.", ev, []string{"billing-service"})
	for _, c := range r.Claims {
		if c.Status == verifyMismatch {
			t.Errorf("işaretlendi: %+v", c)
		}
	}
}

type r7SlowStore struct {
	xrStore
	min *float64
}

func (r7SlowStore) ServiceWindowRED(_ context.Context, _ string, from, to time.Time) (chstore.ServiceWindowRED, error) {
	if to.Sub(from) == 15*time.Minute {
		return chstore.ServiceWindowRED{Spans: 50, P50Ms: 90, P95Ms: 900, P99Ms: 1600}, nil
	}
	return chstore.ServiceWindowRED{Spans: 80, P50Ms: 100, P95Ms: 4000, P99Ms: 7400}, nil
}

func (s r7SlowStore) GetTraces(_ context.Context, f chstore.TraceFilter) ([]chstore.TraceRow, uint64, bool, error) {
	*s.min = f.MinMs
	return []chstore.TraceRow{{TraceID: "t1", RootName: "GET /orders", DurationMs: 6900, SpanCount: 4}}, 1, false, nil
}

// Gecikme probleminin kanıtı güncel p99'u ve yavaş trace'leri taşır.
func TestLatencyProblemContext(t *testing.T) {
	var min float64
	explainStoreSeam = r7SlowStore{min: &min}
	t.Cleanup(func() { explainStoreSeam = nil })
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	got := (&Server{}).latencyProblemContext(context.Background(), "orders-api", now.Add(-3*time.Hour), now)
	for _, w := range []string{"p99 7400ms", "last 15 min (now): p50 90ms, p95 900ms, p99 1600ms", "GET /orders — 6900ms, 4 spans, trace t1"} {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok: %s", w, got)
		}
	}
	if min != 4000 {
		t.Errorf("süre süzgeci p95 olmalı: %v", min)
	}
	if !latencyMetricName("http_p99_ms") || !latencyMetricName("p99_latency") || latencyMetricName("error_rate") {
		t.Error("ölçü adı")
	}
}

func TestFleetSlowAsk(t *testing.T) {
	for q, want := range map[string]bool{"en yavas servis hangisi su an": true, "hangi servisler yavaş": true, "bu servis neden yavaş": false,
		"takımımda hangi servis yavaş": false, "hangi serviste hata var": false, "en yavaş dış servis hangisi": false} {
		if got := fleetSlowAsk(q); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
}

func TestProblemSlowFollowUp(t *testing.T) {
	for q, want := range map[string]bool{"neden yavaş peki": true, "bu problem neden açıldı": false, "tüm servisler neden yavaş": false} {
		if got := problemSlowFollowUp(q, "orders-api"); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
	if problemSlowFollowUp("neden yavaş peki", "") {
		t.Error("servis yokken okunmaz")
	}
}
