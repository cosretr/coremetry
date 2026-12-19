package api

// chat_explain_cards_test.go — v0.10.1407 (Tek CoSRE adım 4). Operatör:
// "Trace ve exception üzerinden çalışan Ask CoSRE açıklamaları güzel ama
// sanki ayrı drawer hissi, CoSRE bütünselliğine uymuyor."
//
// 2026-12-19 (S15, D8 a) — charts / log-spike sohbet turu kaldırıldı (üreticisi
// yoktu); aşağıdaki pinlerden yalnız HTTP ve blok sıralayıcı kısmı yaşıyor.
// Eski pinler:
//   - düğme ↔ sohbet TEK önbellek satırı: HTTP üretir → sohbet cached:true,
//     sıfır LLM, saklanan exchangeId (ve ters yön) — charts'ın v0.9.1031
//     "önbelleksiz" duruşu bilerek tersine döndü (anahtar tüm sinyalleri
//     hash'ler);
//   - cevap ölçülmüş kanıtın tipli bloğunu (charts_signals / log_spike)
//     cevaptan ÖNCE taşır, künyenin renderer'ı "charts" / "log-spike";
//   - kanıt-önce sözleşme: model düşerse `error` değil, blok + dürüst satır;
//     log-spike kanıtı okunamazsa LLM hiç çağrılmaz;
//   - withBlockSeq iki blok türünü sohbetin sıralayıcısına bağlar;
//   - niyet / arşiv: log-spike filo geneli (boş kimlik) geçerli, renderer
//     beyaz listesi kartları tanır.
//
// Sentetik adlar: orders-api, checkout, db.example.test.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/agent/blocks"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

var (
	xcFrom = xrT0.Add(-time.Hour)
	xcTo   = xrT0
)

func xcLogSpikeSeam(t *testing.T, res mcptools.LogSpikeResult) *int {
	t.Helper()
	n := 0
	logSpikeRunSeam = func(context.Context, mcptools.LogSpikeRequest) (mcptools.LogSpikeResult, error) {
		n++
		return res, nil
	}
	t.Cleanup(func() { logSpikeRunSeam = nil })
	return &n
}

func xcLogSpikeHTTP(s *Server) *httptest.ResponseRecorder {
	body, _ := json.Marshal(logSpikeExplainBody{Service: "checkout", Env: "prod", Query: "timeout", Level: "all", Mode: "auto",
		FromNs: xcFrom.UnixNano(), ToNs: xcTo.UnixNano()})
	return xrPost("/api/copilot/explain-log-spike", string(body), nil, (*Server).copilotExplainLogSpike, s)
}

// Log artışı kanıtı okunamadı → LLM yok, dürüst gövde (HTTP).
// Geçersiz argüman → HTTP 400 JSON (v0.10.1284 gövdesi), sohbette dürüst cevap.
func TestExplainLogSpikeUnexplainedAndBadArgs(t *testing.T) {
	p := newDefProvider(t, "x")
	s := xrServer(t, p)
	var bad mcptools.LogSpikeResult
	_ = json.Unmarshal([]byte(`{"tool":"explain_log_spike","error":{"code":"backend_error","message":"ES zaman aşımı"}}`), &bad)
	xcLogSpikeSeam(t, bad)
	var body map[string]any
	_ = json.Unmarshal(xcLogSpikeHTTP(s).Body.Bytes(), &body)
	if body["explanation"] != "" || body["error"] != "ES zaman aşımı" || p.requests() != 0 {
		t.Fatalf("HTTP gövdesi %v calls=%d", body, p.requests())
	}

	w := xrPost("/x", `{"mode":"auto","fromNs":2,"toNs":1}`, nil, (*Server).copilotExplainLogSpike, s)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "fromNs/toNs geçersiz") {
		t.Fatalf("400 bekleniyor: %d %s", w.Code, w.Body.String())
	}
}

// withBlockSeq — iki kart bloğu sohbetin TEK sıralayıcısından geçer.
func TestWithBlockSeqExplainCards(t *testing.T) {
	var seq blocks.Sequencer
	var got []map[string]any
	emit := withBlockSeq(func(k string, v any) {
		if k == "block" {
			got = append(got, v.(map[string]any))
		}
	}, &seq)
	emit(blocks.TypeChartsSignals, chartsSignalsBlockPayload{Service: "orders-api"})
	emit(blocks.TypeLogSpike, logSpikeBlockPayload{Service: "checkout"})
	if len(got) != 2 || got[0]["type"] != "charts_signals" || got[1]["type"] != "log_spike" || got[1]["seq"] != 2 {
		t.Fatalf("bloklar %v", got)
	}
}

// 2026-12-19 (S15, D8 a) — charts / log-spike açıklama turu kalktı (`?ai=`
// kodeğinde üreticisi yoktu): niyet reddedilir, arşiv künyesi düşer (mesaj
// düz metin kalır). HTTP uçları ayrı karar (rapor: Ö5 adayı).
func TestNormalizeExplainAskCardKindsRemoved(t *testing.T) {
	for _, in := range []chatExplainAsk{
		{Kind: "log-spike", Subject: "log-spike:*:1000:2000:sel:::all"},
		{Kind: "charts", Subject: "charts:orders-api:1000:2000:all"},
		{Kind: "span", Subject: "span:0af7651916cd43dd8448eb211c80319c:b7ad6b7169203331"},
		{Kind: "incident", ID: "inc-7"},
	} {
		if got, ok := normalizeExplainAsk(&in); ok {
			t.Errorf("%s kabul edildi: %+v", in.Kind, got)
		}
	}
	out := sanitizeChatMessages([]aiChatMessage{
		{Role: "assistant", Text: "grafik", Explain: &chatExplainMeta{Kind: "charts", ID: "orders-api", Subject: "charts:orders-api:1000:2000:err", Renderer: "charts"}},
	})
	if len(out) != 1 || out[0].Explain != nil || out[0].Text != "grafik" {
		t.Fatalf("arşiv: mesaj kalmalı, künye düşmeli: %+v", out)
	}
}
