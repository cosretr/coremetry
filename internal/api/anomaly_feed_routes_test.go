package api

// anomaly_feed_routes_test.go — v0.10.2080: /api/anomalies/events zarfının
// sayaçları listeyle aynı kümeyi sayar (ML satırları dahil, legacyId ile
// düşen eski satır hariç). Kesik listede eski tablonun SQL sayımı + listedeki
// ML satırları.

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestFeedStatusTotals(t *testing.T) {
	rows := []chstore.AnomalyEvent{
		{ID: "m1", Kind: "ml:new_template", Status: "active"},
		{ID: "a1", Kind: "trace_op", Status: "active"},
		{ID: "a2", Kind: "log_pattern", Status: "cleared"},
	}
	cases := []struct {
		name         string
		limit        int
		sqlA, sqlC   uint64
		wantA, wantC uint64
	}{
		{"kesik değil: satırlardan", 10, 99, 99, 2, 1},
		{"kesik: SQL + ML satırları", 3, 7, 5, 8, 5},
	}
	for _, c := range cases {
		a, cl := feedStatusTotals(rows, c.limit, c.sqlA, c.sqlC)
		if a != c.wantA || cl != c.wantC {
			t.Fatalf("%s: got %d/%d want %d/%d", c.name, a, cl, c.wantA, c.wantC)
		}
	}
}

// v0.10.2720 — servis SQL süzgecine ve anahtara girer; başlangıç penceresi hiç
// verilmez (aralıktan önce başlayıp süren anomali düşerdi).
func TestAnomalyFeedQueryService(t *testing.T) {
	all, allKey := anomalyFeedQuery(url.Values{})
	if all.Services != nil || allKey != "anomaly:events:v3:since=24h0m0s:limit=200" {
		t.Fatalf("süzgeçsiz istek değişti: %+v %s", all, allKey)
	}
	f, key := anomalyFeedQuery(url.Values{"service": {" katalog "}, "since": {"169h"}})
	if !slices.Equal(f.Services, []string{"katalog"}) || f.SinceNs != int64(169*time.Hour) {
		t.Fatalf("süzgeç: %+v", f)
	}
	if f.FromNs != 0 || f.ToNs != 0 {
		t.Fatalf("başlangıç penceresi süren anomaliyi düşürür: %+v", f)
	}
	_, other := anomalyFeedQuery(url.Values{"service": {"katalog-worker"}, "since": {"169h"}})
	_, shorter := anomalyFeedQuery(url.Values{"service": {"katalog"}})
	if key == other || key == shorter || key == allKey {
		t.Fatalf("anahtar girdileri ayırmıyor: %s %s %s", key, other, shorter)
	}
}
