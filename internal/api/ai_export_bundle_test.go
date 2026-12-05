package api

import "testing"

func TestAIExportDays(t *testing.T) {
	for in, want := range map[string]int{"": 30, "x": 30, "0": 30, "-3": 30, "7": 7, "30": 30, "90": 90, "365": 90} {
		if got := aiExportDays(in); got != want {
			t.Errorf("aiExportDays(%q)=%d, want %d", in, got, want)
		}
	}
}
