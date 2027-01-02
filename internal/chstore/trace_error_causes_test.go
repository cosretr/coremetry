package chstore

import (
	"strings"
	"testing"
)

func TestFoldTraceErrorCauses(t *testing.T) {
	sp := func(tr, id, parent, svc, name, msg string, at int64) traceErrorSpan {
		return traceErrorSpan{TraceID: tr, SpanID: id, ParentID: parent, Service: svc, Name: name, Message: msg, StartNs: at}
	}
	rows := []traceErrorSpan{
		// giriş boş mesajlı, neden zincirin dibinde
		sp("t1", "a", "", "gw", "POST /w", "", 1), sp("t1", "b", "a", "atm", "Withdraw", "dispense fault", 2), sp("t1", "c", "b", "cash", "Dispense", "cassette jam", 3),
		sp("t2", "a", "", "gw", "POST /w", "", 1), sp("t2", "b", "a", "atm", "Withdraw", "dispense fault", 2), sp("t2", "c", "b", "cash", "Dispense", "cassette jam", 3),
		// yan kolda sonra başlayan mesajsız hata nedeni gölgelemez
		sp("t3", "a", "", "gw", "POST /w", "insufficient funds", 1), sp("t3", "b", "a", "acc", "SELECT", "balance below", 2), sp("t3", "d", "a", "log", "publish", "", 9),
		// operasyonun kendisi hatalı değil: yutulan önbellek hatası neden sayılmaz
		sp("t4", "r", "a", "cache", "GET", "redis timeout", 2),
	}
	got := foldTraceErrorCauses(rows, TraceErrorOp{Services: []string{"gw"}, Name: "POST /w"})
	if c := got.Causes; got.Read != 3 || got.Elsewhere != 1 || len(c) != 2 || c[0].Message != "cassette jam" || c[0].Traces != 2 || c[0].Service != "cash" || c[1].Message != "balance below" {
		t.Fatalf("nedenler: %+v", got)
	}
	// Hata işleyicisinin sonradan düşen bildirimi asıl hatayı gizlemez; tekrar deneme ayrı hata değildir.
	two := foldTraceErrorCauses([]traceErrorSpan{sp("t", "a", "", "gw", "POST /w", "", 1), sp("t", "n", "a", "notify", "send", "smtp timeout", 60),
		sp("t", "c", "a", "cash", "Dispense", "cassette jam", 50), sp("t", "c2", "a", "cash", "Dispense", "cassette jam", 55)}, TraceErrorOp{Name: "POST /w"})
	if len(two.Causes) != 1 || two.Causes[0].Service != "cash" || two.Causes[0].Message != "cassette jam; aynı istekte ayrı hata: notify · send: smtp timeout" {
		t.Errorf("iki ayrı hata: %+v", two)
	}
	route := []traceErrorSpan{{TraceID: "t", SpanID: "a", Service: "gw", Name: "POST", Message: "x", Route: "/w"}}
	if got := foldTraceErrorCauses(route, TraceErrorOp{Services: []string{"gw"}, Route: "/w"}); got.Read != 1 {
		t.Errorf("rota eşleşmesi: %+v", got)
	}
	if got := foldTraceErrorCauses(nil, TraceErrorOp{}); len(got.Causes) != 0 || got.Read != 0 {
		t.Errorf("boş girdi: %+v", got)
	}
}

func TestTraceErrorCausesSQLIsBounded(t *testing.T) {
	q := traceErrorCausesSQL(3)
	for _, w := range []string{"time >= ? AND time <= ?", "trace_id IN (?,?,?)", "LIMIT 2000", "max_execution_time = 5"} {
		if !strings.Contains(q, w) {
			t.Errorf("sorgu %q taşımalı", w)
		}
	}
}
