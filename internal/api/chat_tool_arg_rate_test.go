package api

// chat_tool_arg_rate_test.go — v0.10.2553: şema doğrulaması (warn) gözlemi
// turun loop_stop künyesine sayılır (arg_checked / arg_bad / arg_bad_tools).

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcp"
)

func TestChatToolArgObserverCountsIntoLoopShape(t *testing.T) {
	x := newChatExchange("ex-arg", "soru", false, time.Now())
	o := &chatToolArgObserver{mode: "warn"}
	o.attach(x)
	bad := []mcp.ArgIssue{{Path: "limit", Rule: "type"}}
	o.observe("query_logs", "warn", nil)
	o.observe("query_traces", "warn", bad)
	o.observe("query_traces", "warn", bad)
	o.observe("query_logs", "warn", bad)
	x.mu.Lock()
	x.loopRan = true
	x.loopShape.Stop = "stop"
	d := cosrelearn.LoopStopDetail(x.loopShape)
	x.mu.Unlock()
	if !strings.Contains(d, "arg_checked=4 arg_bad=3") || !strings.Contains(d, "arg_bad_tools=query_traces+query_logs") {
		t.Fatalf("künye: %q", d)
	}
	// Bağsız gözlemci (istisna takibi yolu) ve nil gözlemci paniklemez.
	(&chatToolArgObserver{mode: "warn"}).observe("query_logs", "warn", bad)
	var nilObs *chatToolArgObserver
	nilObs.attach(x)
}
