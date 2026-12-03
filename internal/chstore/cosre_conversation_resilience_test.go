package chstore

import "testing"

// v0.10.2534 (chat-improvement dilim 5) — toolRetry / deadlineSummary: alan
// yok, boş ya da bilinmeyen = on; yazılı "off" saklanır ve kapalı okunur.
func TestCosreConversationResilienceFields(t *testing.T) {
	for _, tc := range []struct {
		raw        string
		retry, sum string
	}{
		{`{"state":true}`, CosreArgFillOn, CosreArgFillOn},
		{`{"toolRetry":"off","deadlineSummary":"off"}`, CosreArgFillOff, CosreArgFillOff},
		{`{"toolRetry":"bogus","deadlineSummary":""}`, CosreArgFillOn, CosreArgFillOn},
		{`{"toolRetry":"on","deadlineSummary":"off"}`, CosreArgFillOn, CosreArgFillOff},
	} {
		c, ok := parseCosreConversation([]byte(tc.raw))
		if !ok || c.ToolRetry != tc.retry || c.DeadlineSummary != tc.sum {
			t.Errorf("%s → toolRetry=%q deadlineSummary=%q", tc.raw, c.ToolRetry, c.DeadlineSummary)
		}
	}
}
