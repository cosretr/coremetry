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

func TestFormatWindows(t *testing.T) {
	if got := FormatWindows("Windows Server 2022 Standard", "21H2", "20348", 2340, true); got != "Windows Server 2022 Standard 21H2 (build 20348.2340)" {
		t.Error(got)
	}
	if got := FormatWindows("Windows Server 2016 Standard", "", "14393", 0, false); got != "Windows Server 2016 Standard (build 14393)" {
		t.Error(got)
	}
	if got := FormatWindows("", "", "", 0, false); got != "Windows" {
		t.Error(got)
	}
}

func TestHostInfo(t *testing.T) {
	id, err := HostID()
	if err != nil && !errors.Is(err, ErrUnsupported) || err == nil && id == "" {
		t.Fatalf("host id %q: %v", id, err)
	}
	if OSDescription() == "" {
		t.Fatal("empty os description")
	}
}
