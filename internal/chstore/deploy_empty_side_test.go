package chstore

import (
	"strings"
	"testing"
)

func TestDeployImpactEmptySides(t *testing.T) {
	busy := DeployImpactStats{Count: 50, RPS: 0.1, P99Ms: 324, ErrorRate: 0.2}
	for _, c := range []struct {
		name string
		im   DeployImpact
		want string
	}{
		{"öncesi boş", DeployImpact{After: busy}, "öncesinde trafik yok — kıyas yapılamaz; sonrası 50 span"},
		{"sonrası boş", DeployImpact{Before: busy}, "sonrasında trafik yok"},
		{"ikisi boş", DeployImpact{}, "öncesinde ve sonrasında trafik yok"},
		{"ikisi dolu", DeployImpact{Before: busy, After: busy}, ""},
	} {
		if got := c.im.NoComparisonTR(); got != c.want && (c.want == "" || !strings.HasPrefix(got, c.want)) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}
