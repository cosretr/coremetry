package api

// v0.10.2634 (CoSRE A3) — the negative-claim check in shadow flagged 8 of 24
// production turns as `logs:none`. In all eight the model said "no log record
// tied to these trace ids", and the server had made exactly that read in the
// same turn: the guided bundle reaches the loop as ONE plain-text result, so
// the log read inside it was not counted as a source. These tests feed the
// REAL renderer output to the source reader, so a wording change in
// chat_trace_drill.go breaks here instead of silently flagging again.

import (
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/internal/logstore"
)

func TestNegTextLogSourcesFromDrillBundle(t *testing.T) {
	ids := []string{"0af7651916cd43dd8448eb211c80319c", "4bf92f3577b34da6a3ce929d0e0e4736"}
	full := make([]*logstore.LogRecord, 0, traceDrillLogsLimit)
	for i := 0; i < traceDrillLogsLimit; i++ {
		full = append(full, &logstore.LogRecord{Timestamp: int64(1_800_000_000+i) * 1e9, SeverityText: "ERROR",
			Body: "payment declined", ServiceName: "checkout-api", TraceID: ids[i%2]})
	}
	const claim = "İkisinin de bu trace id'sine bağlı log kaydı yok."
	if got := negClaimFind(claim); got != negKindLogs {
		t.Fatalf("negClaimFind(%q) = %q, want %q", claim, got, negKindLogs)
	}
	for _, c := range []struct {
		name    string
		logs    string // the log section the server rendered
		state   string // expected state of the log source ("" = no log source)
		flagged bool
		reason  string
	}{
		{"read, nothing tied to the traces", renderTraceDrillLogsTR(false, &logstore.Page{}, nil, ids), negClean, false, ""},
		{"read failed", renderTraceDrillLogsTR(false, nil, errors.New("dial tcp: i/o timeout"), ids), negError, true, negError},
		{"no log store", renderTraceDrillLogsTR(true, nil, nil, ids), negError, true, negError},
		{"read hit the record cap", renderTraceDrillLogsTR(false, &logstore.Page{Logs: full}, nil, ids), negTruncated, true, negTruncated},
		{"bundle without a log read", "", "", true, negNone},
	} {
		bundle := "SERVER span GET /orders/{id} — 898 ms\n" + c.logs
		srcs := negSourcesOf(guidedEscTool, bundle, false)
		var logSrc []negSource
		for _, s := range srcs {
			if s.Kind == negKindLogs {
				logSrc = append(logSrc, s)
			}
		}
		switch {
		case c.state == "" && len(logSrc) != 0:
			t.Errorf("%s: unexpected log source %+v", c.name, logSrc)
		case c.state != "" && (len(logSrc) != 1 || logSrc[0].State != c.state):
			t.Errorf("%s: log sources %+v, want one in state %q", c.name, logSrc, c.state)
		}
		v := negClaimJudge(negKindLogs, srcs)
		if v.Flagged != c.flagged || v.Reason != c.reason {
			t.Errorf("%s: verdict %+v, want flagged=%v reason=%q", c.name, v, c.flagged, c.reason)
		}
	}
}

func TestEvalEvidenceMode(t *testing.T) {
	for _, c := range []struct{ run, kase, want string }{
		{"", "", ""},
		{"", "on", "on"},
		{"on", "", "on"},
		{"shadow", "on", "shadow"},
		{"off", "shadow", "off"},
	} {
		if got := evalEvidenceMode(c.run, c.kase); got != c.want {
			t.Errorf("evalEvidenceMode(%q, %q) = %q, want %q", c.run, c.kase, got, c.want)
		}
	}
}
