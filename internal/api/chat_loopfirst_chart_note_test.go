package api

import (
	"strings"
	"testing"
)

// v0.10.2551 — kanıttaki grafik çitini SUNUCU yazar; lfSplitCharts onu sökerken modele
// "model burada grafik çizmeye çalıştı" notunu bırakıyordu (model öyle bir şey yapmadı).
func TestLfSplitChartsLeavesNeutralNote(t *testing.T) {
	fence := chartFence(guidedChartSpec{Title: "svc-01 · error_rate", Service: "svc-01", Agg: "error_rate", RangeS: 3600})
	text, charts := lfSplitCharts("Hata oranı yükseliyor.\n\n" + fence + "\n\nDevamı.")
	if len(charts) != 1 {
		t.Fatalf("sunucu grafiği ayrılmalıydı: %d", len(charts))
	}
	if strings.Contains(text, "Model burada") || strings.Contains(text, "```chart") {
		t.Fatalf("modele giden kanıtta yanıltıcı not ya da çit kaldı:\n%s", text)
	}
	if !strings.Contains(text, lfServerChartNoteTR) || !strings.Contains(text, "Devamı.") {
		t.Fatalf("tarafsız not ve kalan metin bekleniyordu:\n%s", text)
	}
	// Modelin kendi yazdığı çit için eski not AYNEN (stripModelChartFences değişmedi).
	if out, n := stripModelChartFences("x\n```chart\n{}\n```\ny"); n != 1 || !strings.Contains(out, modelChartFenceNoteTR) {
		t.Fatalf("model çiti notu değişmemeliydi: %q", out)
	}
}
