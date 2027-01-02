package mcptools

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Bulgu 83: etki yalnız doğrudan çağıranlar değildir; onları çağıranlar ayrı
// halkadır. Okunamadı / yok ayrı yazılır.
func TestBlastSecondRing(t *testing.T) {
	caller := func(s string, n uint64) chstore.BlastRadiusCaller {
		return chstore.BlastRadiusCaller{Service: s, Calls: n}
	}
	direct := chstore.BlastRadius{Service: "ledger", Callers: []chstore.BlastRadiusCaller{caller("gateway", 9), caller("loan", 5)}}
	rings := map[string]chstore.BlastRadius{
		"gateway": {Callers: []chstore.BlastRadiusCaller{caller("mobile-bff", 100), caller("loan", 3), caller("ledger", 1)}},
		"loan":    {Callers: []chstore.BlastRadiusCaller{caller("gateway", 7), caller("batch", 2), caller("mobile-bff", 1)}},
	}
	var asked []string
	read := func(_ context.Context, svcs []string, _, _ time.Time) (map[string]chstore.BlastRadius, error) {
		asked = svcs
		return rings, nil
	}
	body := map[string]any{}
	addSecondRing(context.Background(), body, direct, time.Time{}, time.Time{}, read)
	want := []indirectCallerRow{{Service: "mobile-bff", Via: []string{"gateway", "loan"}, Calls: 101}, {Service: "batch", Via: []string{"loan"}, Calls: 2}}
	if got := body["indirect_callers"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("ikinci halka: %+v", got)
	}
	if !reflect.DeepEqual(asked, []string{"gateway", "loan"}) || body["indirect_callers_total"] != 2 {
		t.Errorf("sorulan %v, toplam %v", asked, body["indirect_callers_total"])
	}
	if n, _ := body["impact_note"].(string); !strings.Contains(n, "cascading_callers") {
		t.Errorf("kaskad 0'ın anlamı yazılmalı: %q", n)
	}

	body = map[string]any{}
	addSecondRing(context.Background(), body, direct, time.Time{}, time.Time{}, func(context.Context, []string, time.Time, time.Time) (map[string]chstore.BlastRadius, error) {
		return nil, errors.New("timeout")
	})
	if n, _ := body["indirect_callers_note"].(string); body["indirect_callers"] != nil || !strings.Contains(n, "okunamadı") {
		t.Errorf("okunamayan halka yok sayılmamalı: %+v", body)
	}

	body = map[string]any{}
	addSecondRing(context.Background(), body, direct, time.Time{}, time.Time{}, func(context.Context, []string, time.Time, time.Time) (map[string]chstore.BlastRadius, error) {
		return map[string]chstore.BlastRadius{}, nil
	})
	if n, _ := body["indirect_callers_note"].(string); !strings.Contains(n, "görülmedi") {
		t.Errorf("boş halka: %+v", body)
	}

	body, asked = map[string]any{}, nil
	addSecondRing(context.Background(), body, chstore.BlastRadius{Service: "edge"}, time.Time{}, time.Time{}, read)
	if len(body) != 0 || asked != nil {
		t.Errorf("çağıranı olmayan serviste ikinci okuma yok: %+v", body)
	}

	many := chstore.BlastRadius{}
	for i := 0; i < 30; i++ {
		many.Callers = append(many.Callers, caller("svc-"+string(rune('a'+i)), uint64(i+1)))
	}
	body = map[string]any{}
	addSecondRing(context.Background(), body, direct, time.Time{}, time.Time{}, func(context.Context, []string, time.Time, time.Time) (map[string]chstore.BlastRadius, error) {
		return map[string]chstore.BlastRadius{"gateway": many}, nil
	})
	if rows := body["indirect_callers"].([]indirectCallerRow); len(rows) != indirectCallerMax || rows[0].Calls != 30 || body["indirect_callers_total"] != 30 {
		t.Errorf("satır tavanı: %d, toplam %v", len(rows), body["indirect_callers_total"])
	}
}
