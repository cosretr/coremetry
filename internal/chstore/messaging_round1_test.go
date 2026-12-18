package chstore

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMsgKindSplitWeightedAndLimit — 2026-12-18 (Messaging tur 1, M1).
// Üretici / tüketici ayrımı (1) ana okuma gibi sampling ağırlığıyla okunur,
// (2) tavanı listedeki HER destination'ın iki kind satırını karşılar.
func TestMsgKindSplitWeightedAndLimit(t *testing.T) {
	want := "LIMIT " + strconv.Itoa(2*msgOverviewRowLimit) + "\n"
	if !strings.Contains(msgKindSplitSQL, want) {
		t.Errorf("ayrım tavanı 2 × msgOverviewRowLimit (%d) değil:\n%s", 2*msgOverviewRowLimit, msgKindSplitSQL)
	}
	for _, must := range []string{
		"WHERE time_bucket >= ? AND time_bucket < ?",
		"kind IN ('producer', 'consumer')",
		"max_execution_time",
	} {
		if !strings.Contains(msgKindSplitSQL, must) {
			t.Errorf("eksik: %q", must)
		}
	}

	prevMode := CurrentIngestSampling()
	prevMarkers := WeightedSinceMarkers()
	t.Cleanup(func() {
		SetIngestSampling(prevMode)
		setWeightedSince(prevMarkers)
	})
	on := prevMode
	on.Mode = SamplingModeOn
	SetIngestSampling(on)
	marker := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	setWeightedSince(map[string]time.Time{"messaging_caller_summary_5m": marker})

	got := (&Store{}).msgKindSplitQuery(marker.Add(24 * time.Hour))
	for _, frag := range []string{
		"sumMerge(w_span_count_state)",
		"sumIfMerge(w_error_count_state)",
		"quantilesTDigestWeightedMerge(0.5, 0.95, 0.99)(w_duration_q_state)",
	} {
		if !strings.Contains(got, frag) {
			t.Errorf("ağırlıklı ayrım %q içermiyor:\n%s", frag, got)
		}
	}
	if strings.Contains(got, "countMerge(span_count_state)") {
		t.Errorf("ham sayım kaldı:\n%s", got)
	}
}
