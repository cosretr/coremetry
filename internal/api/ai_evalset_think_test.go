package api

import (
	"os"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot"
)

// v0.10.2509 — prod koşusu (2026-11-30): değerlendirme çağrıları "evalset-<Yüzey>"
// etiketi yüzünden "other" düşünme yüzeyinde (düşünme açık) koşuyordu; üretimde
// aynı istemler düşünmeden koşar. Vaka üretim yüzeyinin kipiyle koşmalı.
func TestEvalThinkSurfaceMatchesProduction(t *testing.T) {
	want := map[string]copilot.ThinkSurface{
		"IntentClassify":  copilot.ThinkIntent,
		"Problem":         copilot.ThinkExplain,
		"Exception":       copilot.ThinkExplain,
		"Anomaly":         copilot.ThinkExplain,
		"Incident":        copilot.ThinkExplain,
		"Runbook":         copilot.ThinkExplain,
		"SLOBurn":         copilot.ThinkExplain,
		"SlowQuery":       copilot.ThinkExplain,
		"CHQueryOptimize": copilot.ThinkExplain,
		"ServiceHealth":   copilot.ThinkExplain,
		"Trace":           copilot.ThinkTrace,
		"TraceNarrative":  copilot.ThinkTraceNarrative,
		"TraceChain":      copilot.ThinkTraceNarrative, // v0.10.2511
		"RCAVerdict":      copilot.ThinkInvestigation,
		"ChatLoop":        copilot.ThinkInvestigation,
		"ChatCodeResolve": copilot.ThinkInvestigation,
		"GeneralChat":     copilot.ThinkOther,
		"OffTopicGeneral": copilot.ThinkOther,
		"BilinmeyenYuzey": "",
	}
	for surface, w := range want {
		if got := evalThinkSurface(surface); got != w {
			t.Errorf("evalThinkSurface(%q) = %q, beklenen %q", surface, got, w)
		}
	}
	// Tablodaki her yüzey üretim etiketinin sınıfını alır (anlatım hariç: açık bildirim).
	for surface, label := range evalProductionLabels {
		if surface == "TraceNarrative" || surface == "TraceChain" {
			continue
		}
		if got, w := evalThinkSurface(surface), copilot.ClassifyThinkSurface(label); got != w {
			t.Errorf("%s: %q, üretim etiketi %q sınıfı %q", surface, got, label, w)
		}
	}
	// "evalset-" etiketi tek başına "other"a düşer: koşucu yüzeyi açıkça bildirmeli.
	if got := copilot.ClassifyThinkSurface(evalsetSurfacePrefix + "Problem"); got != copilot.ThinkOther {
		t.Fatalf("ön koşul değişti: evalset etiketi %q sınıfına düşüyor", got)
	}
	src, err := os.ReadFile("ai_evalset_runs.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "copilot.WithThinkingSurface(cctx, evalThinkSurface(c.Surface))") {
		t.Fatal("runEvalPlanCase vakayı üretim yüzeyinin düşünme kipiyle koşturmuyor")
	}
}
