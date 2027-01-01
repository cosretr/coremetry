package main

import (
	"os"
	"strings"
	"testing"
)

// COREMETRY_MODE=api süreci Problem motorunun kipini hiç okumuyordu: motor `on`
// iken liste eski satırları da gösteriyordu (2027-01-01). Yükleme worker bloğunun
// dışında kalmalı.
func TestProblemEngineModeLoadedInEveryRole(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, "store.LoadProblemEngine(ctx)") && !strings.HasPrefix(l, "\tstore.") && !strings.HasPrefix(l, "\tcfgRefresh.") {
			t.Errorf("iç blokta: %q", l)
		}
	}
	if n := strings.Count(string(b), "store.LoadProblemEngine(ctx)"); n != 2 {
		t.Errorf("%d yükleme, 2 bekleniyordu (açılış + yenileme)", n)
	}
}
