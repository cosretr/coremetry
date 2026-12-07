package mcptools

import (
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

func TestPromoteScopeFilters(t *testing.T) {
	svc, ns, rest := promoteScopeFilters("", "", []SearchFilter{
		{Key: "service.name", Op: "eq", Value: "orders-api"},
		{Key: "k8s.namespace.name", Values: []string{"shop"}, Op: "in"},
		{Key: "url.full", Op: "eq", Value: "https://pay.example.test/x"},
	})
	if svc != "orders-api" || ns != "shop" || len(rest) != 1 || rest[0].Key != "url.full" {
		t.Fatalf("got %q %q %+v", svc, ns, rest)
	}
	// Çok değerli ya da eşitlik dışı süzgeç ve çakışan argüman süzgeç olarak kalır.
	svc, _, rest = promoteScopeFilters("payments", "", []SearchFilter{
		{Key: "service.name", Op: "eq", Value: "orders-api"},
		{Key: "service.name", Op: "in", Values: []string{"a", "b"}},
		{Key: "service.name", Op: "ne", Value: "c"},
	})
	if svc != "payments" || len(rest) != 3 {
		t.Fatalf("got %q %+v", svc, rest)
	}
}

func TestClampUnscopedSearch(t *testing.T) {
	cases := []struct {
		in             int
		search, scoped bool
		want           int
	}{
		{86400, true, false, 3600},
		{0, true, false, 3600},
		{1800, true, false, 1800},
		{86400, true, true, 86400},
		{86400, false, false, 86400},
	}
	for _, c := range cases {
		g := clampUnscopedSearch(searchGate{RangeS: c.in}, c.search, c.scoped)
		if g.RangeS != c.want || (g.RangeS != c.in) != (g.Reason != "") {
			t.Errorf("%+v → %+v", c, g)
		}
	}
}

func TestSearchGateNoScopeIsBadArgs(t *testing.T) {
	_, err := applySearchGate(3600, 20, []chstore.FilterExpr{{Key: "url.full", Op: "=", Values: []string{"x"}}}, false, false, true)
	var se *SearchError
	if !errors.As(err, &se) || mcp.ClassifyToolError(err).Error != mcp.ToolErrBadArgs {
		t.Fatalf("got %v", err)
	}
}
