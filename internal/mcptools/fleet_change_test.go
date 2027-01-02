package mcptools

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestWorseByError(t *testing.T) {
	c := func(n string, base, cur, rate float64) chstore.ChangedService {
		return chstore.ChangedService{Service: n, BaselineErr: base, CurrentErr: cur, BaselineRate: rate, CurrentRate: rate}
	}
	got := worseByError([]chstore.ChangedService{
		c("azalan", 0.05, 0.01, 1), c("ikinci", 0.02, 0.033, 1), c("birinci", 0.02, 0.05, 1), c("seyrek", 0, 0.9, 0.001), c("aynı", 0.02, 0.021, 1),
	}, 21600, 86400)
	if len(got) != 2 || got[0].Service != "birinci" || got[1].Service != "ikinci" {
		t.Errorf("%+v", got)
	}
}
