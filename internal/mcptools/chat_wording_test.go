package mcptools

import (
	"strings"
	"testing"
)

func TestChatRowsAreRounded(t *testing.T) {
	r := roundOperationRow(OperationHealthRow{ErrorRatePct: 15.150713907985194, AvgMs: 371.51508425039657, P50Ms: 9.1289, P99Ms: 1200.49, ReqPerMin: 0.0333})
	if r.ErrorRatePct != 15.2 || r.AvgMs != 372 || r.P50Ms != 9.1 || r.P99Ms != 1200 || r.ReqPerMin != 0.033 {
		t.Fatalf("%+v", r)
	}
	if r = roundOperationRow(OperationHealthRow{ErrorRatePct: 0.004}); r.ErrorRatePct == 0 {
		t.Fatal("sıfırdan büyük oran sıfıra yuvarlanmaz")
	}
}

func TestLogPatternsChatNote(t *testing.T) {
	got := logPatternsChatNote(3600, 1800, 2)
	if strings.Contains(got, "say so") || strings.Contains(got, "not the requested") || !strings.Contains(got, "son 30 dakika") || !strings.Contains(got, "breakdown=log_patterns") {
		t.Fatal(got)
	}
	if got = logPatternsChatNote(1800, 1800, 0); !strings.Contains(got, "yeni ya da artan desen yok") {
		t.Fatal(got)
	}
}
