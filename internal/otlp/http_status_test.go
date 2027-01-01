package otlp

import "testing"

func TestHTTPStatusCode(t *testing.T) {
	for in, want := range map[int64]uint16{0: 0, -1: 0, 200: 200, 503: 503, 999: 999, 1000: 0, 65535: 0, 65736: 0} {
		if got := httpStatusCode(in); got != want {
			t.Errorf("%d = %d, want %d", in, got, want)
		}
	}
}
