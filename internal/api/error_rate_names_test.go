package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// TestErrorRateNamesInCoSREEvidence — S4 (2026-12-19, D1 a): CoSRE'ye giden
// metrik satırları oranı kaynağıyla adlandırır; çıplak "error=" / "hata %"
// span payını metrik 5xx'ten ayırmıyordu (canlı tur r3/h1, r2↔r3 c1).
func TestErrorRateNamesInCoSREEvidence(t *testing.T) {
	snap := renderServiceSnapshot(&aiServiceContext{Service: "checkout", RangeS: 3600,
		Current: aiRED{Spans: 1000, ErrorRate: 4.94, ErrorCount: 49}, Baseline: aiRED{Spans: 1000, ErrorRate: 4.51}})
	if !strings.Contains(snap, mcptools.ErrNameSpanTR+"=4.94%") || !strings.Contains(snap, mcptools.ErrNameSpanTR+"=4.51%") || strings.Contains(snap, "error=") {
		t.Fatalf("servis RED satırı span payını adlandırmalı:\n%s", snap)
	}
	if !strings.Contains(verdictErrSourceNoteTR, mcptools.ErrNameSpanTR) || !strings.Contains(verdictErrSourceNoteTR, mcptools.ErrNameMetricTR) {
		t.Fatalf("HÜKÜM notu iki adı taşımalı: %q", verdictErrSourceNoteTR)
	}
	// FE kataloğu aynı sözcükleri taşır (err.name.metric / err.name.span).
	if mcptools.ErrNameMetricTR != "hata oranı (5xx, metrik)" || mcptools.ErrNameSpanTR != "hatalı span payı (4xx dahil)" {
		t.Fatal("ad değişti: FE i18n kataloğunu (err.name.*) da güncelle")
	}
}
