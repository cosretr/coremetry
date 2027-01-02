package chstore

import (
	"strings"
	"testing"
)

func TestFoldTraceErrorCauses(t *testing.T) {
	rows := []traceErrorSpan{
		// giriş boş mesajlı, neden en derinde
		{"t1", "a", "", "gw", "POST /w", "", 1}, {"t1", "b", "a", "atm", "Withdraw", "dispense fault", 2}, {"t1", "c", "b", "cash", "Dispense", "cassette jam", 3},
		{"t2", "a", "", "gw", "POST /w", "", 1}, {"t2", "b", "a", "atm", "Withdraw", "dispense fault", 2}, {"t2", "c", "b", "cash", "Dispense", "cassette jam", 3},
		// yan kolda sonra başlayan mesajsız hata nedeni gölgelemez
		{"t3", "a", "", "gw", "POST /w", "insufficient funds", 1}, {"t3", "b", "a", "acc", "SELECT", "balance below", 2}, {"t3", "d", "a", "log", "publish", "", 9},
	}
	got, read := foldTraceErrorCauses(rows)
	if read != 3 || len(got) != 2 || got[0].Message != "cassette jam" || got[0].Traces != 2 || got[0].Service != "cash" || got[1].Message != "balance below" {
		t.Fatalf("nedenler: %+v (okunan %d)", got, read)
	}
	if got, read := foldTraceErrorCauses(nil); len(got) != 0 || read != 0 {
		t.Errorf("boş girdi: %+v %d", got, read)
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
