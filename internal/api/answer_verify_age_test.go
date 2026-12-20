package api

import (
	"testing"
	"time"
)

// QA 2026-12-20 — göreli yaş iddiası kanıtın yaşıyla ya da (turun anı −
// damga) farkıyla yuvarlama payında tutuyorsa "†" almaz; tutmayan yine alır.
func TestVerifyRelativeAgeClaims(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	now := time.Date(2026, 12, 20, 9, 39, 0, 0, loc)
	deploy := time.Date(2026, 12, 19, 20, 57, 0, 0, loc)
	rel := verifyEvidence{Texts: []string{"- svc-a → release.r1 (11sa 56dk önce)"}, Times: []time.Time{now.Add(-time.Hour), now}, Loc: loc}
	abs := verifyEvidence{Texts: []string{`{"rollouts":[{"at":"` + deploy.UTC().Format(time.RFC3339) + `"}]}`}, Times: []time.Time{now.Add(-3 * time.Hour), now}, Loc: loc}
	cases := []struct {
		name, answer string
		ev           verifyEvidence
		want         string
	}{
		{"fmtAgoTR yaşı, yaklaşık", "Üç serviste ~12 saat önce release.r1 deploy'u görünüyor.", rel, verifyVerified},
		{"mutlak damga, ondalık", "Son rollout 12,7 saat önce ve p99'u düşürmüş.", abs, verifyVerified},
		{"tutmayan yaş", "Son rollout 3 saat önce.", abs, verifyMismatch},
		{"ondalık payı dar", "Son rollout 12,2 saat önce.", abs, verifyMismatch},
	}
	for _, c := range cases {
		res := verifyAnswer(verifyTierLoop, c.answer, c.ev, nil)
		got := ""
		for _, cl := range res.Claims {
			if cl.Kind == verifyKindDuration || cl.Kind == verifyKindNumber {
				got = cl.Status
				if cl.Status == verifyMismatch {
					break
				}
			}
		}
		if got != c.want {
			t.Errorf("%s: %q → %+v", c.name, c.answer, res.Claims)
		}
	}
}
