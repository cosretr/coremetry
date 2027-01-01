package chstore

import (
	"errors"
	"slices"
	"testing"
)

// 2027-01-01 — okunamayan bölüm adıyla listeye girer; boş bölüm girmez.
func TestNoteSection(t *testing.T) {
	var failed []string
	if noteSection(&failed, "test", "callers", nil) || failed != nil {
		t.Errorf("hata yokken: %v", failed)
	}
	if !noteSection(&failed, "test", "prior", errors.New("timeout")) || !slices.Equal(failed, []string{"prior"}) {
		t.Errorf("hata varken: %v", failed)
	}
}
