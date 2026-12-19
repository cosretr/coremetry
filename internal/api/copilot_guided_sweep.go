package api

// copilot_guided_sweep.go — v0.10.1276 (CoSRE adım 7): guided servis-sağlık
// demetinin TARAMA yarısı (mcptools.ReadServiceSweep tüketicisi).
//
//   - emitGuidedCompositeResult — bileşik aracın step-result'ı (bölüm başına
//     kanıt çipi, attachStepEvidenceList) + sohbet içi blokları (ev_block →
//     withBlockSeq; serbest döngünün ToolResultBlocks yoluyla aynı).
//   - modelin okuduğu "TARAMA:" bloğu: renderSweepBriefTR (service_health_brief.go).
//   - mergeSweepVerdict — servis HÜKMÜ + tarama bulguları → kötüsü (SAF).

import (
	"fmt"
	"strings"

	"github.com/cilcenk/coremetry/internal/healthverdict"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// emitGuidedCompositeResult — guided adımın bileşik sonucu: step-result (çip
// listesi) + blokları. Kimlik yoksa (sarmalanmamış emit) hiçbir şey yayınlanmaz.
func emitGuidedCompositeResult(emit func(string, any), i int, tool, content string) {
	if i <= 0 {
		return
	}
	emitStepEvidence(emit, i, tool, content, nil)
	scratch := map[string]any{"i": i}
	evs := attachStepEvidenceList(scratch, tool, content)
	for _, b := range mcptools.ToolResultBlocks(tool, content, evs) {
		emit("ev_block", b)
	}
}

// sweepSectionLineTR — bölümün tek satırı; boş bölüm "bakıldı, veri yok".
func sweepSectionLineTR(sec mcptools.SweepSection) string {
	label := map[string]string{
		"red": "servis RED", "problems": "açık problemler", "ops": "operasyonlar", "functions": "fonksiyonlar",
		"pods": "pod'lar", "jvm": "JVM", "logs": "sorunluların logları", "code": "kod fonksiyonları (örneklem)", "patterns": "log desenleri",
		"corroborate": "gecikme doğrulaması (ham span)", // v0.10.1299
	}[sec.Name]
	if label == "" {
		label = sec.Name
	}
	state := ""
	switch sec.State {
	case "empty":
		state = "bakıldı, veri yok — "
	case "error", "timeout", "degraded":
		state = "OKUNAMADI (" + sec.State + ", okunamadı ≠ yok) — "
	case "skipped":
		state = "atlandı — "
	case "partial":
		state = "kısmi — "
	}
	line := fmt.Sprintf("- %s: %s%s", label, state, sec.Summary)
	if sec.Note != "" {
		line += " [not: " + sec.Note + "]"
	}
	return line + "\n"
}

// sweepSpanKindTR — SAF (v0.10.1391): operasyon bulgusunun span türü eki.
// Giden çağrı (CLIENT/PRODUCER) açıkça söylenir: anlatım servisin GİDEN gRPC
// çağrısını servisin gelen trafiği sanmasın.
func sweepSpanKindTR(k string) string {
	switch k {
	case "":
		return ""
	case "CLIENT", "PRODUCER":
		return " (giden çağrı · " + k + ")"
	case "SERVER", "CONSUMER":
		return " (gelen · " + k + ")"
	}
	return " (" + k + ")"
}

// mergeSweepVerdict — SAF: servis hükmü + tarama bulguları. Etiket ikisinin
// KÖTÜSÜ; tarama kötüyse önerilen adım taramanınki. İlk 3 bulgu gerekçeye
// "tarama:" önekiyle eklenir. Tarama okunamadıysa (ok=false) hüküm aynen.
func mergeSweepVerdict(label string, reasons []string, next string, sw mcptools.SweepResult, ok bool) (string, []string, string) {
	if !ok || len(sw.Findings) == 0 {
		return label, reasons, next
	}
	worst := healthverdict.LevelOK
	for _, f := range sw.Findings {
		if healthverdict.LevelRank(f.Level) < healthverdict.LevelRank(worst) {
			worst = f.Level
		}
	}
	out := append([]string(nil), reasons...)
	if fl := healthverdict.LabelForLevel(worst); worst != healthverdict.LevelOK && healthverdict.LabelRank(fl) > healthverdict.LabelRank(label) {
		if label == healthverdict.LabelNoData || label == healthverdict.LabelHealthy {
			// "baseline içinde" / "span okunamadı" gerekçesi tarama bulgusuyla çelişir.
			out = nil
		}
		label = fl
		if sw.Verdict.Next != "" {
			next = sw.Verdict.Next
		}
	}
	for i, f := range sw.Findings {
		if i >= 3 {
			break
		}
		out = append(out, fmt.Sprintf("tarama: %s %s — %s", mcptools.SweepFindingLabelTR(f.Kind, f.SpanKind), f.Name, strings.Join(f.Reasons, ", ")))
	}
	return label, out, next
}
