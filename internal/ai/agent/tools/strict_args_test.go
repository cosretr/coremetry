package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestStrictArgsNamesUnsupportedField(t *testing.T) {
	ran := 0
	h := func(context.Context, json.RawMessage) (any, error) { ran++; return map[string]any{"ok": true}, nil }
	schema := map[string]map[string]any{"db": {"type": "object", "properties": map[string]any{"database": map[string]any{"type": "string"}, "range_s": map[string]any{"type": "integer"}}}}
	newX := func() *Executor {
		return NewExecutor(map[string]Handler{"db": h, "ext": h}, map[string]bool{"ext": true}, Hooks{}).WithSchemas(schema)
	}
	strict := WithStrictArgs(context.Background(), true)
	bad := json.RawMessage(`{"database":"docs","at_iso":"2026-12-31T18:00:00Z"}`)
	oc := newX().Call(strict, "db", bad)
	if oc.Executed || oc.Kind != KindBadArgs || ran != 0 || !strings.Contains(oc.Content, "at_iso") || !strings.Contains(oc.Content, "range_s") {
		t.Fatalf("%+v", oc)
	}
	for name, c := range map[string]struct {
		ctx  context.Context
		tool string
		args string
	}{
		"v1 ve sunucu çağrısı": {context.Background(), "db", string(bad)},
		"kapalı":               {WithStrictArgs(context.Background(), false), "db", string(bad)},
		"dış araç":             {strict, "ext", `{"x":1}`},
		"null alan":            {strict, "db", `{"database":"docs","at_iso":null}`},
		"geçerli":              {strict, "db", `{"database":"docs","range_s":"3600"}`},
		"boş":                  {strict, "db", ``},
	} {
		if oc := newX().Call(c.ctx, c.tool, json.RawMessage(c.args)); !oc.Executed {
			t.Errorf("%s koşmadı: %s", name, oc.Content)
		}
	}
}
