package mcptools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// histScopeStore — Histogram'a giden süzgeci yakalayan sahte depo.
type histScopeStore struct {
	logstore.Store
	got logstore.Filter
}

func (s *histScopeStore) Backend() string { return "clickhouse" }

func (s *histScopeStore) Histogram(_ context.Context, f logstore.Filter, _ int, _ string) ([]logstore.LogSeries, error) {
	s.got = f
	return nil, nil
}

// QA 2026-12-20 — takım kapsamı (services[]) histograma iner; eskiden araç
// services almadığı için takım aramasının yanındaki histogram TÜM servisleri
// sayıyordu (62 satıra karşı 251) ve büyük kurulumda zaman aşımına düşüyordu.
func TestGetLogHistogramCarriesServiceSet(t *testing.T) {
	st := &histScopeStore{}
	tool := getLogHistogramTool(Deps{LogStore: st})
	if _, ok := tool.InputSchema["properties"].(map[string]any)["services"]; !ok {
		t.Fatal("şemada services yok — user_scope enjekte edemez")
	}
	raw, _ := json.Marshal(map[string]any{"services": []string{"svc-b", "svc-a"}, "range_s": 10800})
	out, err := tool.Handler(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if st.got.Service != "" || len(st.got.Services) != 2 {
		t.Fatalf("küme süzgece inmedi: %+v", st.got)
	}
	if m, _ := out.(map[string]any); m["services_count"] != 2 {
		t.Fatalf("kapsam yankısı yok: %v", m)
	}
	raw, _ = json.Marshal(map[string]any{"service": "svc-a", "services": []string{"svc-b", "svc-c"}})
	if _, err := tool.Handler(context.Background(), raw); err != nil || st.got.Service != "svc-a" || len(st.got.Services) != 0 {
		t.Fatalf("tek servis kümeyi ezmeli: %+v %v", st.got, err)
	}
}
