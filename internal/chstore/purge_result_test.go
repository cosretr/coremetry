package chstore

import (
	"encoding/json"
	"strings"
	"testing"
)

// v0.10.2628 — operator-reported: Settings › Danger zone "Purge telemetry
// data" answered "Cannot read properties of null (reading 'length')". A purge
// in which no table truncated left TablesPurged nil → JSON `null`. The result
// must always carry a list, also when only errors were recorded.
func TestPurgeResultTablesPurgedIsNeverNull(t *testing.T) {
	res := newPurgeResult()
	res.Errors = append(res.Errors, "spans: timeout")
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, `"tablesPurged":[]`) || strings.Contains(got, "null") {
		t.Fatalf("tablesPurged boş liste olmalı, null değil: %s", got)
	}
	res.TablesPurged = append(res.TablesPurged, "logs")
	if b, _ := json.Marshal(res); !strings.Contains(string(b), `"tablesPurged":["logs"]`) {
		t.Fatalf("başarılı tablo listede olmalı: %s", b)
	}
}
