package api

// Span → profil bağlantısı: en dar eşleşme kazanır (span, trace, pencere).

import (
	"os"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func spanFixtureRows(t *testing.T) []*chstore.Profile {
	t.Helper()
	b, err := os.ReadFile("../jfrconv/testdata/java-agent-2.10.0-span.multipart")
	if err != nil {
		t.Fatal(err)
	}
	bd, _, _ := strings.Cut(string(b), "\r")
	k := &profileSink{}
	if w := post(testIngest(k).pyroscope, ingestURL("orders.api{}", "jfr"), "multipart/form-data; boundary="+strings.TrimPrefix(bd, "--"), b); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return k.rows
}

func TestSpanHotspotsNarrowestMatch(t *testing.T) {
	rows := spanFixtureRows(t)
	const traceA = "00000000000000110000000000000022"
	for _, c := range []struct {
		name, span, trace, match string
		seen, hidden             []string
	}{
		{"kendi örnekleri", "00000000000000a1", traceA, "span", []string{"siparis"}, []string{"odeme", "arkaplan"}},
		{"büyük harfli kimlik", "00000000000000A1", traceA, "span", []string{"siparis"}, []string{"odeme"}},
		{"alt span: isteğin tamamı", "00000000000000ff", traceA, "trace", []string{"siparis"}, []string{"odeme", "arkaplan"}},
		{"örneksiz istek: pencere", "00000000000000ff", "ff", "window", []string{"siparis", "odeme", "arkaplan"}, nil},
		{"kimlik verilmedi: pencere", "", "", "window", []string{"siparis", "odeme", "arkaplan"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, err := spanHotspots(func(fn func(chstore.ProfilePayload) error) error {
				for _, p := range rows {
					if err := fn(chstore.ProfilePayload{Bytes: p.PprofData}); err != nil {
						return err
					}
				}
				// Etiketsiz bir profil: dar eşleşmede sayılmaz.
				return fn(chstore.ProfilePayload{Bytes: goPprof(t)})
			}, c.span, c.trace, 100)
			if err != nil {
				t.Fatal(err)
			}
			wantUsed := 1
			if c.match == "window" {
				wantUsed = 2
			}
			if res.Match != c.match || res.ProfilesUsed != wantUsed || res.TotalSamples == 0 {
				t.Fatalf("eşleşme %s, %d profil, %d örnek", res.Match, res.ProfilesUsed, res.TotalSamples)
			}
			names := ""
			for _, h := range res.Hotspots {
				names += h.Name + "\n"
			}
			for _, m := range c.seen {
				if !strings.Contains(names, "Istek."+m) {
					t.Errorf("%s görünmüyor", m)
				}
			}
			for _, m := range c.hidden {
				if strings.Contains(names, "Istek."+m) {
					t.Errorf("başka işin metodu göründü: %s", m)
				}
			}
		})
	}
}
