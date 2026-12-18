package api

import (
	"strconv"
	"testing"
	"time"
)

// operation_names_test.go — /api/operation-names penceresi (operatör
// 2026-12-18, /traces Operation kutusu). Penceresiz anahtar eski biçimde
// kalır; pencere anahtarda 5 dk kovaya yuvarlı; yarım pencere = penceresiz.
func TestOperationNamesWindowParse(t *testing.T) {
	ns := func(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }
	a := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	b := a.Add(3 * time.Hour)
	cases := []struct {
		name     string
		from, to string
		want     bool
	}{
		{"both", ns(a), ns(b), true},
		{"none", "", "", false},
		{"only from", ns(a), "", false},
		{"only to", "", ns(b), false},
		{"reversed", ns(b), ns(a), false},
		{"equal", ns(a), ns(a), false},
		{"garbage", "x", ns(b), false},
	}
	for _, c := range cases {
		f, to, ok := operationNamesWindow(c.from, c.to)
		if ok != c.want {
			t.Errorf("%s: windowed=%v want %v", c.name, ok, c.want)
		}
		if ok && (!f.Equal(a) || !to.Equal(b)) {
			t.Errorf("%s: got %v..%v", c.name, f, to)
		}
	}
}

func TestOperationNamesKey(t *testing.T) {
	a := time.Date(2026, 12, 18, 9, 1, 0, 0, time.UTC)
	b := a.Add(3 * time.Hour)
	if got, want := operationNamesKey("login-api", "post", 200, 0, time.Time{}, time.Time{}, false),
		"op-names:svc=login-api:q=post:limit=200:offset=0"; got != want {
		t.Fatalf("un-windowed key changed: %q", got)
	}
	w := operationNamesKey("login-api", "post", 200, 0, a, b, true)
	if w == operationNamesKey("login-api", "post", 200, 0, time.Time{}, time.Time{}, false) {
		t.Fatal("windowed key must differ from un-windowed")
	}
	// Same 5-minute buckets → same key; another bucket → another key.
	if w != operationNamesKey("login-api", "post", 200, 0, a.Add(2*time.Minute), b.Add(time.Minute), true) {
		t.Error("window inside the same 5-minute buckets must share the key")
	}
	if w == operationNamesKey("login-api", "post", 200, 0, a.Add(-24*time.Hour), b, true) {
		t.Error("a different window must change the key")
	}
	for _, other := range []string{
		operationNamesKey("checkout", "post", 200, 0, a, b, true),
		operationNamesKey("login-api", "get", 200, 0, a, b, true),
		operationNamesKey("login-api", "post", 100, 0, a, b, true),
		operationNamesKey("login-api", "post", 200, 200, a, b, true),
	} {
		if other == w {
			t.Errorf("input missing from key: %q", other)
		}
	}
}
