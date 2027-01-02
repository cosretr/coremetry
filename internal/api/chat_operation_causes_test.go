package api

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestErrCausesTR(t *testing.T) {
	causes := []chstore.TraceErrorCause{{Service: "account", Name: "SELECT", Message: "available balance below requested amount", Traces: 11, TraceID: "t1"}, {Service: "cash", Name: "Dispense", Message: "cassette jam", Traces: 9, TraceID: "t2"}}
	out := errCausesTR(chstore.TraceErrorCauseSet{Causes: causes, Read: 20, Elsewhere: 2}, 22, nil)
	for _, w := range []string{"Hatalı 20 trace", "11/20: account", "amount → iş kuralı reddi (örnek t1)", "9/20: cash · Dispense: cassette jam → iş kuralı reddi DEĞİL", "HEPSİNİ payıyla yaz", "2 trace'te hata bu operasyonda değil"} {
		if !strings.Contains(out, w) {
			t.Errorf("%q yok:\n%s", w, out)
		}
	}
	if out := errCausesTR(chstore.TraceErrorCauseSet{Causes: causes[:1], Read: 11}, 12, nil); strings.Contains(out, "Birden çok") || !strings.Contains(out, "1 trace'in hatalı adımı okunamadı") {
		t.Errorf("tek neden / eksik okuma:\n%s", out)
	}
	if out := errCausesTR(chstore.TraceErrorCauseSet{}, 5, errors.New("x")); !strings.Contains(out, "OKUNAMADI") {
		t.Errorf("okunamayan neden söylenmeli: %q", out)
	}
	many := make([]chstore.TraceErrorCause, 8)
	for i := range many {
		many[i] = chstore.TraceErrorCause{Service: "s", Name: string(rune('a' + i)), Traces: 1}
	}
	if out := errCausesTR(chstore.TraceErrorCauseSet{Causes: many, Read: 8}, 8, nil); !strings.Contains(out, "diğer 3 neden: 3 trace") {
		t.Errorf("kesilen nedenler sayılmalı:\n%s", out)
	}
}

func TestLocalizeToolUnixNs(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2027, 1, 2, 14, 0, 0, 0, time.UTC)
	at := time.Date(2027, 1, 1, 10, 21, 46, 0, time.UTC).UnixNano()
	in := `{"events":[{"id":"a","started_at_unix_ns":` + itoa64(at) + `}],"time_ms":1798828966000}`
	out := localizeToolUnixNs(in, now, loc)
	if !strings.Contains(out, `"started_at_local":"1 Ocak 13:21","started_at_unix_ns":`+itoa64(at)) || !strings.Contains(out, `"time_ms":1798828966000`) {
		t.Errorf("yerel saat yazılmalı, sayı kalmalı: %s", out)
	}
	if localizeToolUnixNs(in, now, nil) != in {
		t.Error("dilim bilinmiyorsa bayt aynı kalmalı")
	}
}
