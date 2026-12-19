package api

// service_health_parity_test.go — 2026-12-19 (AI girişleri denetimi S13, D2 a).
// Arama sonucu ✨ servis sağlığı (sohbet açıklama turu, `?ai=service-health:…`)
// ile guided "X nasıl" AYNI girdide aynı HÜKÜM seviyesini ve aynı servis hata
// oranını vermeli. Eşlik taban hüküm düzeyinde: guided ayrıca taramayı
// (mergeSweepVerdict) birleştirir, arama ✨ taramayı koşmaz.
//
// Sentetik adlar: orders-api.

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/copilot"
)

func TestServiceHealthExplainVerdictParity(t *testing.T) {
	p := newDefProvider(t, "**Sorunlu:** hata oranı %6.00.")
	s := xrServer(t, p)
	from, to := xrT0.Add(-time.Hour), xrT0
	ask := chatExplainAsk{Kind: "service-health", ID: "orders-api",
		Subject: formatAiSubject(aiSubject{Kind: "service-health", ID: "orders-api", From: from, To: to})}
	var evs []xtEvent
	if h, ok := s.chatExplainTurn(context.Background(), xtRecorder(&evs), &ask, time.UTC); !h || !ok {
		t.Fatalf("tur işlenmedi: %s", xtKinds(evs))
	}
	sys, user := p.lastMessages(t)
	if sys != copilot.SystemPromptServiceHealth() || !strings.Contains(sys, "HÜKÜM") {
		t.Fatal("servis sağlığı istemi HÜKÜM satırını kullanmayı söylemeli")
	}

	// Guided'ın girdisi: aynı okuma (readServiceREDPair), aynı açık problem
	// tavanı, aynı hatalı trace süzgeci → serviceHealthVerdict.
	st := xrStore{}
	cur, base, curErr, _ := readServiceREDPair(context.Background(), st, "orders-api", from, to)
	probs, _ := st.ListProblems(context.Background(), guidedProblemFilter("orders-api", "", serviceVerdictProblemCap))
	rows, _, _, _ := st.GetTraces(context.Background(), serviceVerdictErrTraceFilter("orders-api", "", from, to))
	vl, vr, vn := serviceHealthVerdict(cur, base, curErr, openProblemsOf(probs), len(rows))
	guided := renderServiceHealthVerdictTR(vl, vr, vn)

	if !strings.HasPrefix(user, guided) {
		t.Fatalf("arama ✨ girdisi guided HÜKÜM'üyle başlamalı.\nguided: %q\nuser:   %q", guided, head(user))
	}
	if vl != "Sorunlu" {
		t.Fatalf("seviye %q, Sorunlu bekleniyor (cari %%6, önceki %%1)", vl)
	}
	if !strings.Contains(user, "SERVİS HATA ORANI (span, 4xx dahil): %6.00 (önceki pencere %1.00)") {
		t.Fatalf("servis hata oranı satırı yok: %q", head(user))
	}
}

// Guided "X nasıl" demeti aynı yardımcıları çağırır (kaynak pini): okuma
// buildServiceContext → readServiceREDPair, trace süzgeci ve problem tavanı ortak.
func TestServiceHealthGuidedUsesSharedVerdictInputs(t *testing.T) {
	for file, wants := range map[string][]string{
		"copilot_aianalyze.go": {"readServiceREDPair(ctx, s.store, service, from, to)"},
		"copilot_guided.go": {"serviceVerdictErrTraceFilter(service, env, from, to)",
			"guidedProblemFilter(service, env, serviceVerdictProblemCap)",
			"serviceHealthVerdict(cx.Current, cx.Baseline, cx.curErr, openN, errTraces)"},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wants {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s: %q yok — arama ✨ ile guided HÜKÜM'ü ayrışır", file, w)
			}
		}
	}
}
