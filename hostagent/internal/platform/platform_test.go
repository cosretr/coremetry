package platform

import (
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func TestResolveIIS(t *testing.T) {
	boom := errors.New("scm")
	cases := []struct {
		mode      string
		installed bool
		err       error
		want      bool
	}{
		{config.IISAuto, true, nil, true},
		{config.IISAuto, false, nil, false},
		{config.IISAuto, true, boom, false},
		{config.IISOn, false, boom, true},
		{config.IISOff, true, nil, false},
	}
	for _, c := range cases {
		if got := ResolveIIS(c.mode, c.installed, c.err); got != c.want {
			t.Errorf("%+v → %v", c, got)
		}
	}
	if _, err := IISInstalled(); err != nil && !errors.Is(err, ErrUnsupported) {
		t.Fatalf("probe: %v", err)
	}
}
