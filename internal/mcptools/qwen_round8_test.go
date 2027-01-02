package mcptools

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// "Hangi servisler yavaşladı": yalnız p99'u artanlar, artışa göre.
func TestSlowedServices(t *testing.T) {
	got := slowedServices([]chstore.ChangedService{
		{Service: "busy-api", BaselineP99Ms: 100, CurrentP99Ms: 90, P99DeltaPct: -10, RateDeltaPct: 180, Reasons: []string{"rate 1/s → 3/s"}},
		{Service: "orders-api", BaselineP99Ms: 100, CurrentP99Ms: 150, P99DeltaPct: 50, Reasons: []string{"P99 100ms → 150ms"}},
		{Service: "new-api", CurrentP99Ms: 900, P99DeltaPct: 100, Reasons: []string{"P99 0ms → 900ms"}},
		{Service: "ledger-api", BaselineP99Ms: 100, CurrentP99Ms: 300, P99DeltaPct: 200, Reasons: []string{"P99 100ms → 300ms"}},
	})
	if len(got) != 2 || got[0].Service != "ledger-api" || got[1].Service != "orders-api" {
		t.Errorf("%+v", got)
	}
}
