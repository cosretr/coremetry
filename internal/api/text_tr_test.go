package api

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTrNum(t *testing.T) {
	for in, want := range map[float64]string{5.9: "5,9", 310: "310", 0.04: "0", 12.25: "12,2"} {
		if got := trNum(in); got != want {
			t.Errorf("trNum(%v) = %q, want %q", in, got, want)
		}
	}
}

// Tavan rune sınırında kesilir ve notla biter (eski log-spike pinin taşınmış hâli).
func TestCapBytesRunes(t *testing.T) {
	if got := capBytesRunes("kısa", 4096); got != "kısa" {
		t.Fatalf("kısa metin değişti: %q", got)
	}
	big := capBytesRunes(strings.Repeat("ğ", 3000), 4096)
	if len(big) > 4096 || !utf8.ValidString(big) || !strings.HasSuffix(big, "(kanıt kısaltıldı)") {
		t.Fatalf("tavan: %d B valid=%v", len(big), utf8.ValidString(big))
	}
}
