package api

// chat_explain_cards_test.go — v0.10.1407 (Tek CoSRE adım 4). Operatör:
// "Trace ve exception üzerinden çalışan Ask CoSRE açıklamaları güzel ama
// sanki ayrı drawer hissi, CoSRE bütünselliğine uymuyor."
//
// 2026-12-19 (S15, D8 a) — charts / log-spike sohbet turu kaldırıldı (üreticisi
// yoktu); aşağıdaki pinlerden yalnız blok sıralayıcı kısmı yaşıyor (HTTP
// uçları da 2026-12-19 Denetim S13/S14/S15 kararıyla silindi; arşiv kartları
// charts_signals / log_spike bloklarını çizmeye devam eder).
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
	"testing"

	"github.com/cilcenk/coremetry/internal/ai/agent/blocks"
)

// withBlockSeq — iki kart bloğu sohbetin TEK sıralayıcısından geçer.
func TestWithBlockSeqExplainCards(t *testing.T) {
	var seq blocks.Sequencer
	var got []map[string]any
	emit := withBlockSeq(func(k string, v any) {
		if k == "block" {
			got = append(got, v.(map[string]any))
		}
	}, &seq)
	emit(blocks.TypeChartsSignals, map[string]any{"service": "orders-api"})
	emit(blocks.TypeLogSpike, map[string]any{"service": "checkout"})
	if len(got) != 2 || got[0]["type"] != "charts_signals" || got[1]["type"] != "log_spike" || got[1]["seq"] != 2 {
		t.Fatalf("bloklar %v", got)
	}
}

// 2026-12-19 (S15, D8 a) — charts / log-spike açıklama turu kalktı (`?ai=`
// kodeğinde üreticisi yoktu): niyet reddedilir, arşiv künyesi düşer (mesaj
// düz metin kalır). HTTP uçları da 2026-12-19'da silindi (S13/S14/S15).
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
