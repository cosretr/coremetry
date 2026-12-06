package api

import (
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// v0.10.2585 — özel aralık mutlak pencereyle okunur; yoksa since + şimdi.
func TestSinceWindow(t *testing.T) {
	from := time.Date(2026, 12, 6, 0, 34, 0, 0, time.UTC)
	to := from.Add(11 * time.Minute)
	r := httptest.NewRequest("GET", "/x?since=1h&from="+strconv.FormatInt(from.UnixNano(), 10)+"&to="+strconv.FormatInt(to.UnixNano(), 10), nil)
	since, end := sinceWindow(r, 15*time.Minute)
	if since != 11*time.Minute || !end.Equal(to) {
		t.Fatalf("mutlak pencere: since=%v end=%v", since, end)
	}
	if f, tt := spanOf(since, end); !f.Equal(from) || !tt.Equal(to) {
		t.Fatalf("spanOf: %v %v", f, tt)
	}
	for _, q := range []string{"/x?since=2h", "/x?since=2h&from=5&to=3", "/x?since=2h&from=5"} {
		since, end := sinceWindow(httptest.NewRequest("GET", q, nil), 15*time.Minute)
		if since != 2*time.Hour || !end.IsZero() {
			t.Errorf("%s: since=%v end=%v (eski davranış bekleniyordu)", q, since, end)
		}
	}
	if since, _ := sinceWindow(httptest.NewRequest("GET", "/x", nil), 15*time.Minute); since != 15*time.Minute {
		t.Errorf("varsayılan: %v", since)
	}
}
