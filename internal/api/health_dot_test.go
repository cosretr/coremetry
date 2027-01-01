package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Nokta yalnız açık Problem'den, listede yazan öncelikle (2027-01-01): P1 →
// kırmızı. Şiddet ve hata oranı girdi değil: kritik ama P2 olan Problem sarıdır.
func TestProblemHealth(t *testing.T) {
	cases := []struct {
		c         chstore.OpenProblemCounts
		want, why string
	}{
		{chstore.OpenProblemCounts{}, "green", ""},
		{chstore.OpenProblemCounts{Info: 1, WorstPriority: "P3"}, "yellow", "1 open, highest P3"},
		{chstore.OpenProblemCounts{Critical: 1, Info: 1, WorstPriority: "P2"}, "yellow", "2 open, highest P2"},
		{chstore.OpenProblemCounts{Critical: 1, Warning: 3, WorstPriority: "P1"}, "red", "4 open, highest P1"},
	}
	for _, tc := range cases {
		got, why := problemHealth(tc.c)
		if got != tc.want || why != tc.why {
			t.Errorf("%+v → %q/%q, want %q/%q", tc.c, got, why, tc.want, tc.why)
		}
	}
}
