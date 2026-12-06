package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// v0.10.2602 — sorudan çözülen pencere döngü-önce aracının range_s'ine
// modelin yazdığı süreye rağmen iner (saat 14–16, saat 15:30 → 5400 sn).
func TestApplyScreenContextQuestionWindowWins(t *testing.T) {
	var schema map[string]any
	for _, tl := range mcptools.LoopFirstNewTools(func(string) mcp.ToolHandler {
		return func(context.Context, json.RawMessage) (any, error) { return nil, nil }
	}) {
		if tl.Name == mcptools.LFServiceHealthName {
			schema = tl.InputSchema
		}
	}
	if schema == nil {
		t.Fatal("service_health şeması yok")
	}
	now := time.Unix(1_796_301_000, 0)
	run := func(sc toolScreenScope, in string) map[string]any {
		out, _ := applyScreenContext(mcptools.LFServiceHealthName, json.RawMessage(in), schema, sc, now)
		m := map[string]any{}
		_ = json.Unmarshal(out, &m)
		return m
	}
	q := toolScreenScope{ArgFill: true, RangeS: 5400, AnchorTo: now, WindowSlot: "14:00–15:30"}
	if m := run(q, `{"service":"orders","range_s":7200}`); m["range_s"] != float64(5400) {
		t.Errorf("sorunun penceresi kazanmalı: %v", m)
	}
	if m := run(q, `{"service":"orders"}`); m["range_s"] != float64(5400) {
		t.Errorf("pencere verilmediyse de doldurulur: %v", m)
	}
	plain := toolScreenScope{ArgFill: true, RangeS: 3600, AnchorTo: now}
	if m := run(plain, `{"service":"orders","range_s":7200}`); m["range_s"] != float64(7200) {
		t.Errorf("sorudan pencere yoksa modelin süresi kalır: %v", m)
	}
}

// v0.10.2602 — ChatDetail araç seçimini ölçer: denenen (hata dönen) beklenen
// araç yeter; başka yüzeyde başarı şartı kalır.
func TestScoreEvalAgentCaseDetailCountsTriedCall(t *testing.T) {
	c := evalCase{ID: "d", Surface: evalDetailSurface}
	c.Expect.ExpectedTools = []string{"query_traces"}
	o := evalAgentOutcome{Answer: "Bu serviste tenant.id yok.", Route: loopFirstRoute,
		Tools: []chstore.CosreTool{{Name: mcptools.FindTracesName, Args: `{"filters":[{"key":"tenant.id","value":"t-042"}]}`, OK: false}}}
	if fails, _ := scoreEvalAgentCase(c, o, evalAgentStats{}, ""); len(fails) != 0 {
		t.Errorf("ChatDetail: denenen find_traces beklentiyi karşılamalı: %v", fails)
	}
	c.Surface = "ChatLoop"
	if fails, _ := scoreEvalAgentCase(c, o, evalAgentStats{}, ""); len(fails) == 0 {
		t.Error("ChatLoop: başarısız çağrı beklentiyi karşılamamalı")
	}
}
