package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/logstore"
)

// Servis sorusunda desen satırı servisin KENDİ payını söyler; toplam tek başına
// yazılınca başka servisin artışı bu servise mal ediliyordu.
func TestLogPatternLineSaysServiceShare(t *testing.T) {
	p := anomaly.LogPatternAnomaly{Pattern: "Connection refused", Kind: "spike", CurrentCount: 44,
		BaselineCount: 4, Ratio: 11, Service: "batch-app",
		TopServices: []logstore.PatternServiceHit{{Service: "batch-app", Count: 38}, {Service: "bff", Count: 2}}}
	pats := []anomaly.LogPatternAnomaly{p}
	for name, out := range map[string]string{
		"sağlık":    renderLogErrorsEvidenceTR(nil, pats, "bff", 3600),
		"kök neden": renderLogPatternsTR(pats, "bff", 3600),
	} {
		if !strings.Contains(out, "bu serviste 2, bütün servislerde 44, en çok batch-app") {
			t.Errorf("%s: servisin payı yok: %q", name, out)
		}
	}
	if out := renderLogErrorsEvidenceTR(nil, pats, "", 3600); !strings.Contains(out, "Connection refused ×44 (batch-app, spike") {
		t.Errorf("servissiz soruda toplam ve servis adı kalmalı: %q", out)
	}
}
