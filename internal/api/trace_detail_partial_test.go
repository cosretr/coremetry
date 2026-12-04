package api

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2544 — Operator-reported: çok büyük trace kısmi açılır. Yanıt
// `partial` künyesini taşır, analysis.totals MV'den gelir (kırpılmış
// kümeden hesaplanmaz), bundle truncated.spans'i spanCapped'ten okur.
func TestTraceDetailPayloadPartialShape(t *testing.T) {
	spans := []chstore.SpanRow{
		{TraceID: "t1", SpanID: "r", ServiceName: "batch-job", StartTime: 1, EndTime: 100},
		{TraceID: "t1", SpanID: "c", ParentSpanID: "r", ServiceName: "batch-job", StartTime: 2, EndTime: 3},
		{TraceID: "t1", SpanID: "e", ParentSpanID: "gone", ServiceName: "batch-job", StartTime: 90, EndTime: 91, StatusCode: "error"},
	}
	tot := &chstore.TraceTotals{Spans: 813929, Errors: 12, StartNs: 1, EndNs: 7_078_000_000_001, DurationMs: 7_078_000}
	p := &chstore.TraceDetailPartial{Total: 813929, Shown: 3, ErrorsShown: 1, Reason: chstore.TracePartialTooLarge, FirstN: chstore.TracePartialFirstN, Totals: tot}
	f := &fakeTraceDetailDeps{primary: spans, partial: p}
	old := traceDetailDepsSeam
	traceDetailDepsSeam = f.deps
	defer func() { traceDetailDepsSeam = old }()

	out, got, err := (&Server{}).traceDetailPayload(context.Background(), "t1", time.Time{})
	if err != nil || len(got) != 3 {
		t.Fatalf("err=%v len=%d", err, len(got))
	}
	if out["spanCapped"] != true || out["spanTotal"] != uint64(813929) {
		t.Errorf("spanCapped/spanTotal: %v %v", out["spanCapped"], out["spanTotal"])
	}
	an := out["analysis"].(chstore.TraceAnalysis)
	if !an.Truncated || an.Totals == nil || an.Totals.Spans != 813929 || an.Totals.Errors != 12 || an.Totals.DurationMs != 7_078_000 {
		t.Errorf("analysis totals MV'den gelmeli: %+v", an.Totals)
	}
	// Yetim (ebeveyni kırpılmış) span ağaca kök olarak girer, şelaleyi bozmaz.
	if an.OrphanCount != 1 || len(an.Nodes) != 3 {
		t.Errorf("orphan=%d nodes=%d", an.OrphanCount, len(an.Nodes))
	}
	b, _ := json.Marshal(out)
	for _, want := range []string{`"partial":{"total":813929,"shown":3,"errorsShown":1,"reason":"too_large","firstN":5000,"totals":{`, `"totals":{"spans":813929,"errors":12`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("gövde %s taşımalı", want)
		}
	}
	if !bundleTruncation(bundleTruncationInput{SpanCapped: out["spanCapped"] == true}).Spans {
		t.Error("kiosk bundle truncated.spans")
	}
}

// Tam trace'te gövde v0.10.2542 ile aynı alanlar: partial / totals YOK.
func TestTraceDetailPayloadFullUnchanged(t *testing.T) {
	sp := []chstore.SpanRow{{TraceID: "t1", SpanID: "s1", StartTime: 1, EndTime: 2}}
	f := &fakeTraceDetailDeps{primary: sp}
	old := traceDetailDepsSeam
	traceDetailDepsSeam = f.deps
	defer func() { traceDetailDepsSeam = old }()
	out, _, err := (&Server{}).traceDetailPayload(context.Background(), "t1", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := out["partial"]; ok {
		t.Error("tam trace partial taşımamalı")
	}
	if _, ok := out["spanCapped"]; ok {
		t.Error("tam trace spanCapped taşımamalı")
	}
	b, _ := json.Marshal(out["analysis"])
	if strings.Contains(string(b), `"totals"`) {
		t.Error("tam trace analysis.totals taşımamalı (bayt aynı)")
	}
}

// Cache anahtarları sürüm atladı: eski gövde kısmi trace'i bilmezdi.
func TestTraceCacheKeysBumped(t *testing.T) {
	r, _ := os.ReadFile("trace_routes.go")
	if !strings.Contains(string(r), `return "trace:v8:" + id`) {
		t.Error("trace detay anahtarı v7")
	}
	if !strings.HasPrefix(traceBundleKey("x", 1, 1, 0), "trace-bundle:v6:") {
		t.Error("bundle anahtarı v6")
	}
}

// Açıklama girdisi kısmi olduğunu bilir; tam trace'te kanıt bayt aynı.
func TestTraceExplainPartialLine(t *testing.T) {
	if traceExplainPartialLine(nil) != "" {
		t.Fatal("tam trace: boş")
	}
	l := traceExplainPartialLine(&chstore.TraceDetailPartial{Total: 813929, Shown: 5500, ErrorsShown: 500, FirstN: 5000})
	for _, want := range []string{"KISMİ TRACE", "813929", "ilk 5000", "5500 span", "500 hata"} {
		if !strings.Contains(l, want) {
			t.Errorf("%q taşımalı: %s", want, l)
		}
	}
	if !strings.Contains(traceExplainPartialLine(&chstore.TraceDetailPartial{FirstN: 5000}), "toplam bilinmiyor") {
		t.Error("toplam yoksa bilinmiyor")
	}
	src, _ := os.ReadFile("explain_trace_input.go")
	if !strings.Contains(string(src), "traceExplainPartialLine(res.Partial) + chainBlock") || !strings.Contains(string(src), "totalSpans = int(p.Total)") {
		t.Error("açıklama girdisi künyeyi ve MV toplamını kullanmalı")
	}
}
