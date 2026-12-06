package chstore

import "testing"

// v0.10.2600 — loopFirstTraceFollowUp: alan yok, boş ya da bilinmeyen = on;
// yazılı "off" saklanır ve kapalı okunur.
func TestCosreConversationLoopFirstTraceFUField(t *testing.T) {
	if DefaultCosreConversation().LoopFirstTraceFU != CosreArgFillOn {
		t.Fatalf("varsayılan %q, want on", DefaultCosreConversation().LoopFirstTraceFU)
	}
	for _, tc := range []struct{ raw, want string }{
		{`{"state":true}`, CosreArgFillOn},
		{`{"loopFirstTraceFollowUp":"off"}`, CosreArgFillOff},
		{`{"loopFirstTraceFollowUp":"on"}`, CosreArgFillOn},
		{`{"loopFirstTraceFollowUp":"bogus"}`, CosreArgFillOn},
	} {
		c, ok := parseCosreConversation([]byte(tc.raw))
		if !ok || c.LoopFirstTraceFU != tc.want {
			t.Errorf("%s → %q, want %q", tc.raw, c.LoopFirstTraceFU, tc.want)
		}
	}
}
