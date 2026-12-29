package collectorcfg

import (
	"slices"
	"strings"
	"testing"
)

func TestStalePositions(t *testing.T) {
	builtIn := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	render := func(text string, h Host, channels ...string) []byte {
		t.Helper()
		b, _, err := Render(Input{Cfg: mustCfg(t, text), Host: h, Channels: channels})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	here := Host{Name: "APP-01", ID: "guid-1", OSType: "windows"}
	both := []string{"windowseventlog/application", "windowseventlog/system"}
	now := render(builtIn, here)
	for _, c := range []struct {
		name       string
		prev, next []byte
		want       []string
	}{
		{"restart", now, now, nil},
		{"another setting", render(builtIn+"service_name: shop\n", here), now, nil},
		{"no config yet", nil, now, both},
		{"config damaged", []byte("\x00\x00"), now, both},
		{"back from collector.path or an older agent", render(sample, here), now, both},
		{"to collector.path", now, render(sample, here), nil},
		{"System was switched off", render(builtIn, here, "Application"), now, both[1:]},
		{"System is switched off", now, render(builtIn, here, "Application"), []string{EventsReceiver}}, // its selected events are read from then on
		{"cloned, new id", render(builtIn, Host{Name: "APP-01", ID: "guid-0"}), now, both},
		{"cloned, same id", render(builtIn, Host{Name: "TEMPLATE", ID: "guid-1"}), now, both},
		{"id not readable this time", now, render(builtIn, Host{Name: "app-01"}), nil},
	} {
		if got := StalePositions(c.prev, c.next); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
