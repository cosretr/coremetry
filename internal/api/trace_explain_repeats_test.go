package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const msNs = int64(1e6)

func repSpan(id, parent, svc, name string, startMs, durMs int64) chstore.SpanRow {
	return chstore.SpanRow{SpanID: id, ParentSpanID: parent, ServiceName: svc, Name: name, Kind: "client",
		StartTime: startMs * msNs, EndTime: (startMs + durMs) * msNs, DurationMs: float64(durMs)}
}

// 2.338 span'lik sağlıklı trace'te model 1.000 çağrıyı "471" sandı ve
// yavaşlığı önbelleğe bağladı.
func bulkTrace(n int) []chstore.SpanRow {
	out := []chstore.SpanRow{repSpan("root", "", "bulk", "POST /process", 0, int64(n)*14)}
	for i := 0; i < n; i++ {
		at := int64(i) * 14
		out = append(out, repSpan(fmt.Sprintf("s%d", i), "root", "bulk", "SELECT ACCOUNTS", at, 5),
			repSpan(fmt.Sprintf("c%d", i), "root", "bulk", "limit/Check", at+5, 7),
			repSpan(fmt.Sprintf("v%d", i), fmt.Sprintf("c%d", i), "limit", "Check", at+6, 4))
	}
	return out
}

func TestTraceRepeatsBlock(t *testing.T) {
	got := traceRepeatsBlock(bulkTrace(1000))
	for _, want := range []string{"limit/Check", "1000 kez", "art arda", "%50", "SELECT ACCOUNTS", "%36"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q yok:\n%s", want, got)
		}
	}
	if strings.Index(got, "limit/Check") > strings.Index(got, "SELECT ACCOUNTS") {
		t.Error("büyük pay önce gelmeli")
	}
	par := []chstore.SpanRow{repSpan("root", "", "a", "GET /", 0, 100)}
	for i := 0; i < 20; i++ {
		par = append(par, repSpan(fmt.Sprintf("p%d", i), "root", "a", "call", 0, 50))
	}
	if got := traceRepeatsBlock(par); !strings.Contains(got, "kısmen paralel") || !strings.Contains(got, "%50") {
		t.Errorf("paralel çağrı iki kez sayıldı: %s", got)
	}
	few := []chstore.SpanRow{repSpan("root", "", "a", "GET /", 0, 1000)}
	for i := 0; i < 50; i++ {
		few = append(few, repSpan(fmt.Sprintf("f%d", i), "root", "a", "call", int64(i)*3, 1))
	}
	for name, in := range map[string][]chstore.SpanRow{"boş": nil, "payı küçük": few, "az tekrar": bulkTrace(5)} {
		if got := traceRepeatsBlock(in); got != "" {
			t.Errorf("%s: blok yazılmamalı: %s", name, got)
		}
	}
}

func TestFitTraceSpansCountsWholeTrace(t *testing.T) {
	all := bulkTrace(1000)
	compact, _ := fitTraceSpans(all[:800], traceSiblingTotals(all), map[string]bool{"root": true}, 1, 1<<20)
	if len(compact) > 6 {
		t.Errorf("tek satıra inen çağrıların altı da inmeli, %d satır kaldı", len(compact))
	}
	n := 0
	for _, l := range compact {
		if strings.HasPrefix(l.Same, "×1000 ") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("sayım bütün trace'ten olmalı: %+v", compact)
	}
}

func TestPrevalenceSingleCallClaimsNothing(t *testing.T) {
	got := tracePrevalenceLine(&traceEvPrevalence{Kind: tracePrevError, Service: "a", Op: "b", Errors: 1, Calls: 1})
	if strings.Contains(got, "tekil") || !strings.Contains(got, "kıyaslanacak") {
		t.Error(got)
	}
}

func BenchmarkTraceRepeats(b *testing.B) {
	in := bulkTrace(5000)
	for b.Loop() {
		_ = traceRepeatsBlock(in)
	}
}
