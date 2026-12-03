package chstore

import "testing"

// v0.10.2535 (chat-improvement dilim 4) — negativeClaim: alan yok / boş /
// bilinmeyen = shadow (varsayılan); yazılı off / on okunur.
func TestCosreNegClaimParse(t *testing.T) {
	if d := DefaultCosreConversation(); d.NegativeClaim != CosreNegClaimShadow {
		t.Fatalf("varsayılan %q", d.NegativeClaim)
	}
	for blob, want := range map[string]string{
		`{"defaultsRev":2,"state":true}`:                         CosreNegClaimShadow,
		`{"defaultsRev":2,"state":true,"negativeClaim":""}`:      CosreNegClaimShadow,
		`{"defaultsRev":2,"state":true,"negativeClaim":"maybe"}`: CosreNegClaimShadow,
		`{"defaultsRev":2,"state":true,"negativeClaim":"off"}`:   CosreNegClaimOff,
		`{"state":true,"negativeClaim":"on"}`:                    CosreNegClaimOn,
	} {
		got, ok := parseCosreConversation([]byte(blob))
		if !ok || got.NegativeClaim != want {
			t.Errorf("%s → %q, beklenen %q", blob, got.NegativeClaim, want)
		}
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	c := DefaultCosreConversation()
	c.NegativeClaim = ""
	SetCosreConversation(c)
	if got := CurrentCosreConversation().NegativeClaim; got != CosreNegClaimShadow {
		t.Errorf("boş değer varsayılana çekilmeli: %q", got)
	}
}
