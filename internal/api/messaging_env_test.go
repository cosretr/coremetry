package api

import "testing"

// TestMessagingCacheKey — 2026-12-19 (M12): env yokken anahtar bugünküyle
// (ve api.go ısıtma döngüsünün yazdığıyla) birebir; env anahtara girer.
func TestMessagingCacheKey(t *testing.T) {
	const b = "live:3h"
	if got := messagingCacheKey(b, "", false); got != "messaging:v2:"+b {
		t.Fatalf("env yok: %q", got)
	}
	if got := messagingCacheKey(b, "", true); got != "messaging:v2:cmp:"+b {
		t.Fatalf("env yok + kıyas: %q", got)
	}
	keys := map[string]bool{}
	for _, env := range []string{"", "east-1", "west-1"} {
		for _, cmp := range []bool{false, true} {
			k := messagingCacheKey(b, env, cmp)
			if keys[k] {
				t.Fatalf("çakışan anahtar %q", k)
			}
			keys[k] = true
		}
	}
}
