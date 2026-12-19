package api

import (
	"testing"
	"time"
)

// QA 2026-12-19 (tur 5b) — önceki turda doğrulanan saat sonraki turda
// "† bulunamadı" alıyordu (deploy "20:57", pencere başı "22:52"); model doğru
// saati geri aldı. Taşınan değerler saat ve tarihi de kapsar.
func TestVerifyCarriedClockGrounds(t *testing.T) {
	ist, _ := time.LoadLocation("Europe/Istanbul")
	turn1 := verifyAnswer(verifyTierLoop, "Son deploy bugün 20:57'de, pencere 22:52–23:52.",
		verifyEvidence{Texts: []string{`{"deployed_at":"2026-12-19T20:57:24+03:00","window_local":"22:52–23:52 (Europe/Istanbul)"}`}, Loc: ist}, nil)
	var carried []string
	for _, c := range turn1.Claims {
		if c.Kind == verifyKindTime && (c.Status == verifyVerified || c.Status == verifyDerived) {
			carried = append(carried, c.Text)
		}
	}
	if len(carried) == 0 {
		t.Fatalf("ilk turda saat doğrulanmadı: %+v", turn1.Claims)
	}
	turn2 := verifyAnswer(verifyTierLoop, "Deploy 20:57'de olmuş; konuştuğumuz pencere 22:52'de başlıyor.",
		verifyEvidence{Texts: []string{"deploy_impact: p99 3137 ms → 1672 ms"}, Loc: ist}, nil)
	if len(turn2.mismatches()) == 0 {
		t.Fatal("kanıtsız ikinci tur saatleri işaretlemeliydi (önkoşul)")
	}
	turn2 = verifyAnswer(verifyTierLoop, "Deploy 20:57'de olmuş; konuştuğumuz pencere 22:52'de başlıyor.",
		verifyEvidence{Texts: []string{"deploy_impact: p99 3137 ms → 1672 ms", joinLines(carried)}, Loc: ist}, nil)
	if m := turn2.mismatches(); len(m) > 0 {
		t.Fatalf("taşınan saat kanıt sayılmadı: %+v", m)
	}
	// Uydurma saat taşınan değerlerle de işaretlenir.
	turn3 := verifyAnswer(verifyTierLoop, "Deploy 18:19'da olmuş.",
		verifyEvidence{Texts: []string{joinLines(carried)}, Loc: ist}, nil)
	if len(turn3.mismatches()) == 0 {
		t.Fatal("uydurma saat işaretlenmeliydi")
	}
}

func TestVerifyShortDurationForms(t *testing.T) {
	r := verifyAnswer(verifyTierLoop, "Problem yaklaşık 2 saat 38 dakika önce açılmış.",
		verifyEvidence{Texts: []string{"P-1 açık, açılış 2sa 38dk önce"}}, nil)
	if m := r.mismatches(); len(m) > 0 {
		t.Fatalf("2sa 38dk ↔ 2 saat 38 dakika eşleşmedi: %+v", m)
	}
}

func joinLines(s []string) string {
	out := ""
	for _, x := range s {
		out += x + "\n"
	}
	return out
}

// Tur 5c: kanıt 392.59 / 628.59 / 2104.54, cevap ondalığı atmış.
func TestVerifyTruncatedNumber(t *testing.T) {
	ev := verifyEvidence{Texts: []string{`"p50_ms":628.59072, "max_ms":2104.537248, eşik 392.59 ms`}}
	r := verifyAnswer(verifyTierLoop, "p50 628 ms, maks 2.104 ms, eşik 392 ms.", ev, nil)
	if m := r.mismatches(); len(m) > 0 {
		t.Fatalf("kesilmiş sayı tutmadı: %+v", m)
	}
	if m := verifyAnswer(verifyTierLoop, "p50 640 ms.", ev, nil).mismatches(); len(m) == 0 {
		t.Fatal("uzak sayı işaretlenmeliydi")
	}
}

// Tur 5c: "19.12 00:05 → 20.12 00:05" pencere etiketi tarih, sayı değil.
func TestVerifyDayMonthWithClock(t *testing.T) {
	ist, _ := time.LoadLocation("Europe/Istanbul")
	from := time.Date(2026, 12, 19, 0, 5, 0, 0, ist)
	ev := verifyEvidence{Texts: []string{"pencere"}, Numbers: []float64{86400}, Times: []time.Time{from, from.Add(24 * time.Hour)}, Loc: ist}
	r := verifyAnswer(verifyTierLoop, "Son 24 saat (19.12 00:05 → 20.12 00:05) sakin.", ev, nil)
	if m := r.mismatches(); len(m) > 0 {
		t.Fatalf("gün.ay + saat yanlış işaretlendi: %+v", m)
	}
}
