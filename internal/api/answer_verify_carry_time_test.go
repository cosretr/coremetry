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
