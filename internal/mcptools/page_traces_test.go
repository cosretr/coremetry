package mcptools

import (
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestPageTracesScope(t *testing.T) {
	if _, err := planFindTraces(findTracesArgs{}, true); !errors.Is(err, errFindTracesNoScope) {
		t.Errorf("kapsamsız arama istemeye devam etmeli: %v", err)
	}
	if _, err := planFindTraces(findTracesArgs{pageScoped: true}, true); err != nil {
		t.Errorf("sayfa okuması takımsız koşmalı: %v", err)
	}
	rows := []chstore.TraceRow{{ServiceName: "a", RootName: "GET /x"}, {ServiceName: "a", RootName: "GET /y", HasError: true}, {ServiceName: "b", RootName: "GET /x"}}
	c := traceCommonOf(rows)
	if c.Of != 3 || c.Service != "a" || c.ServiceN != 2 || c.RootOp != "GET /x" || c.RootOpN != 2 || c.Errors != 1 {
		t.Errorf("ortak sayım: %+v", c)
	}
	out := addPageTraces(map[string]any{}, &pageTraces{NotApplied: []string{"arama: x"}}, rows, 10)
	if out["page_filters_not_applied"] == nil || out["common"] == nil {
		t.Errorf("sayfa ekleri: %v", out)
	}
}
