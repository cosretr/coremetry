package healthverdict

import "testing"

func TestErrorRising(t *testing.T) {
	cases := []struct {
		cur, base RED
		want      bool
	}{
		{RED{Spans: 1000, ErrorRate: 3}, RED{Spans: 1000, ErrorRate: 1}, true},
		{RED{Spans: 1000, ErrorRate: 2}, RED{Spans: 1000, ErrorRate: 1}, true},
		{RED{Spans: 1000, ErrorRate: 1.5}, RED{Spans: 1000, ErrorRate: 1}, false},
		{RED{Spans: 1000, ErrorRate: 1}, RED{Spans: 1000, ErrorRate: 8}, false},
		{RED{Spans: 0}, RED{Spans: 1000, ErrorRate: 1}, false},
		{RED{Spans: 1000, ErrorRate: 50}, RED{}, false},
		{RED{Spans: VolumeFloor, ErrorRate: 50}, RED{Spans: 1000, ErrorRate: 1}, false}, // hacim tabanı (cari)
		{RED{Spans: 1000, ErrorRate: 50}, RED{Spans: VolumeFloor, ErrorRate: 1}, false}, // hacim tabanı (baseline)
	}
	for i, c := range cases {
		if got := ErrorRising(c.cur, c.base); got != c.want {
			t.Errorf("%d: got %v want %v", i, got, c.want)
		}
	}
}
