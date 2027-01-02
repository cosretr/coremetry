package trword

import "testing"

func TestRestore(t *testing.T) {
	for in, want := range map[string]string{
		"neden yavas":                 "neden yavaş",
		"dune gore nasil?":            "düne göre nasıl?",
		"tamam tesekkurler":           "tamam teşekkürler",
		"hatasi var mi, kac tane":     "hatası var mi, kaç tane",
		"takimimin hatalari":          "takımımın hataları",
		"bugun'den beri":              "bugün'den beri",
		"zaten türkçe yavaş nasıl":    "zaten türkçe yavaş nasıl",
		"account active unique image": "account active unique image",
		"nedne yavas bu":              "neden yavaş bu",
		"ne zmn olmus":                "ne zaman olmus",
		"":                            "",
	} {
		if got := Restore(in); got != want {
			t.Errorf("Restore(%q) = %q, want %q", in, got, want)
		}
	}
}

// Ad, yol, konu ve kod parçası sözlüğe girmez.
func TestRestoreLeavesIdentifiers(t *testing.T) {
	for _, in := range []string{"yavas-service", "dun.topic", "takim_db", "/api/ornek", "nasil2", "order-takim", "gun=3"} {
		if got := Restore(in); got != in {
			t.Errorf("Restore(%q) = %q, aynen kalmalı", in, got)
		}
	}
}
