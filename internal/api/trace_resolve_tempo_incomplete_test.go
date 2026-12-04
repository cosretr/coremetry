package api

import (
	"os"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2552 — operator-reported: ~843 bin span'lik trace için Tempo 4 span döndürdü ve sayfa
// o 4 span'i gösterdi. Tempo, ClickHouse'un bildiğinden az span getirdiyse ClickHouse okunur.
func TestTempoLooksIncomplete(t *testing.T) {
	cases := []struct {
		name    string
		tempoN  int
		chTotal uint64
		want    bool
	}{
		{"Tempo 4, ClickHouse 842617 → eksik", 4, 842617, true},
		{"eşit → Tempo yeter", 21, 21, false},
		{"ClickHouse örneklemiş (daha az) → Tempo kalır", 62, 40, false},
		{"ClickHouse trace'i bilmiyor → Tempo kalır", 62, 0, false},
	}
	for _, c := range cases {
		if got := tempoLooksIncomplete(c.tempoN, c.chTotal); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestTraceReadKnownSpans(t *testing.T) {
	full := chstore.TraceRead{Spans: make([]chstore.SpanRow, 21)}
	if n := traceReadKnownSpans(full); n != 21 {
		t.Errorf("tam okuma: %d", n)
	}
	partial := chstore.TraceRead{Spans: make([]chstore.SpanRow, 5021), Partial: &chstore.TraceDetailPartial{Total: 842617, Shown: 5021}}
	if n := traceReadKnownSpans(partial); n != 842617 {
		t.Errorf("kısmi okuma toplamı temsil etmeli: %d", n)
	}
	if n := traceReadKnownSpans(chstore.TraceRead{}); n != 0 {
		t.Errorf("boş okuma: %d", n)
	}
}

// Kaynak pini: Tempo sonucu kullanılmadan ÖNCE eksiklik denetimi koşar; denetim düşerse
// Tempo yolu aynen sürer.
func TestTempoFirstChecksCompleteness(t *testing.T) {
	src, err := os.ReadFile("trace_resolve.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "case len(tspans) > 0:")
	j := strings.Index(s, "chstore.TrimTraceSpans(tspans)")
	if i < 0 || j < 0 || !strings.Contains(s[i:j], "s.clickHouseIfMoreComplete(ctx, id, hint, len(tspans))") {
		t.Fatal("Tempo dalı, sonucu kullanmadan önce clickHouseIfMoreComplete çağırmalı")
	}
}
