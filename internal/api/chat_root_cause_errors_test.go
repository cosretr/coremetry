package api

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// QA 2026-12-19 — hata soran kök-neden sorusu hata dağılımını (hatalı
// operasyon / baskın sınıf / aşağı hedef) taşır; yavaşlık sorusu taşımaz.
func TestRootCauseErrorAsk(t *testing.T) {
	for q, want := range map[string]bool{
		"orders-api hatalarının kök nedeni ne?":   true,
		"orders-api hata oranı neden yüksek?":     true,
		"orders-api neden error veriyor?":         true,
		"orders-api neden yavaş?":                 false,
		"orders-api neden bu kadar uzun sürüyor?": false,
	} {
		if got := rootCauseErrorAsk(normalizeGuidedMsg(q)); got != want {
			t.Errorf("rootCauseErrorAsk(%q)=%v, want %v", q, got, want)
		}
	}
}

func TestRootCauseErrorEvidenceTR(t *testing.T) {
	pct := 12.5
	rep := mcptools.ServiceHealthReport{
		ErrorOps: mcptools.HROps{Status: mcptools.HRStatusOK, Source: "trace", Rows: []mcptools.HROp{
			{Operation: "POST /orders", Errors: 40, ErrorPct: &pct, Dominant: "http=422", DominantPct: 90, SampleTrace: "0123456789abcdef0123456789abcdef"},
		}},
		Technical: mcptools.HRTech{Status: mcptools.HRStatusOK, Source: "trace",
			HTTPStatus:       []mcptools.HRCount{{Value: "422", Errors: 36, SharePct: 90}},
			Downstream:       []mcptools.HRDown{{Target: "content-api", Source: "topology", ErrorPct: 9.5}},
			DownstreamStatus: "ok"},
	}
	got := rootCauseErrorEvidenceTR(rep, nil)
	for _, w := range []string{"HATA DAĞILIMI", "POST /orders: 40 hata", "baskın http=422", "HTTP: 422 36", "content-api hata %9.5", "4xx"} {
		if !strings.Contains(got, w) {
			t.Errorf("kanıt %q taşımalı:\n%s", w, got)
		}
	}
	if !strings.Contains(mcptools.RenderServiceHealthReportTR(rep), mcptools.RenderErrorSectionsTR(rep)) {
		t.Error("hata bölümleri tam raporla bayt bayt aynı olmalı")
	}
	if bad := rootCauseErrorEvidenceTR(rep, errors.New("timeout")); !strings.Contains(bad, "OKUNAMADI") || strings.Contains(bad, "POST /orders") {
		t.Errorf("okuma hatası OKUNAMADI demeli, veri yazmamalı: %s", bad)
	}
}

// Kök-neden demetinde HÜKÜM satırı yok: anlatım hüküm kelimesi / ÖNERİLEN ADIM uydurmaz.
func TestRootCauseNarrationRuleNoVerdict(t *testing.T) {
	for _, w := range []string{"HÜKÜM satırı YOK", "Sağlıklı / Dikkat / Sorunlu", "'ÖNERİLEN ADIM' satırı yazma", "kesin sebep için yeterli kanıt yok"} {
		if !strings.Contains(rootCauseNarrationRuleTR, w) {
			t.Errorf("kural %q taşımalı", w)
		}
	}
	src, err := os.ReadFile("copilot_guided.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	i := strings.Index(body, "func (s *Server) guidedRootCauseBundle(")
	fn := body[i : i+strings.Index(body[i:], "\nfunc ")]
	for _, w := range []string{"b.WriteString(rootCauseNarrationRuleTR)", "s.guidedRootCauseErrorStep(ctx, emit, &b, service, env, from, to)"} {
		if !strings.Contains(fn, w) {
			t.Errorf("kök-neden demeti %q taşımalı", w)
		}
	}
	if !strings.Contains(body, "rootCauseErrorAsk(qn))") {
		t.Error("kök-neden çağrısı errAsk'i rootCauseErrorAsk ile geçmeli")
	}
}
