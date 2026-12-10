package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/aisurface"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// v0.10.2623 — önceki tur telemetriden cevaplandıysa devam sorusu kaynak sormaz.

func TestTelemetryFollows(t *testing.T) {
	now := time.Now()
	opts := []string{srcTelemetry, srcExcel}
	if !telemetryFollows(now.Add(-2*time.Minute).UnixNano(), now, opts) {
		t.Fatal("2 dk önceki telemetri cevabı devam sayılmalı")
	}
	if telemetryFollows(now.Add(-telemetryFollowTTL-time.Minute).UnixNano(), now, opts) {
		t.Fatal("pencere dışı işaret devam sayılmamalı")
	}
	if telemetryFollows(0, now, opts) || telemetryFollows(now.UnixNano(), now, []string{srcExcel, srcWiki}) {
		t.Fatal("işaret yokken ya da telemetri seçenek değilken devam yok")
	}
}

func TestTelemetryStep(t *testing.T) {
	no := false
	cases := []struct {
		payload map[string]any
		want    bool
	}{
		{map[string]any{"tool": mcptools.LFServiceHealthName, "preview": "ok"}, true},
		{map[string]any{"tool": mcptools.SearchLogsV2Name, "ok": &no}, false},
		{map[string]any{"tool": mcptools.FindTracesName, "error": "needs_scope"}, false},
		{map[string]any{"tool": "resolve_entity"}, false},
		{map[string]any{"tool": "search_knowledge"}, false},
		{map[string]any{"tool": clarifyReplyTool}, false},
	}
	for _, c := range cases {
		if got := telemetryStep(c.payload); got != c.want {
			t.Fatalf("%v: got %v want %v", c.payload, got, c.want)
		}
	}
}

// Akış: envanterle eşleşen soru, telemetri turunun hemen ardından gelirse
// sorulmaz ve telemetriye gider; öteki kaynaklar çip olarak kalır. İşaret
// eskiyse eski davranış (soru).
func TestSourceAskSkippedAfterTelemetryTurn(t *testing.T) {
	const q = "Ledger sunucuları hangi ortamda"
	rg := newEntityDocRig(t)
	rg.putChatCtx(t, ChatContext{TelemetryAt: time.Now().Add(-time.Minute).UnixNano()})
	fr := rg.post(t, q)
	r := lastRow(t, rg.rows())
	if r.Tier == aisurface.TierClarify || strings.Contains(lastAnswerText(fr), "Bunu nerede arayayım") {
		t.Fatalf("telemetri devamında kaynak sorulmamalı: tier=%q cevap=%q", r.Tier, lastAnswerText(fr))
	}
	if m := replyTool(r); m["reply"] != srcTelemetry || m["remembered"] != "true" {
		t.Fatalf("devam kaydı: %v", m)
	}
	if rg.pending(t) != nil {
		t.Fatalf("bekleyen soru kalmamalı: %+v", rg.pending(t))
	}

	old := newEntityDocRig(t)
	old.putChatCtx(t, ChatContext{TelemetryAt: time.Now().Add(-telemetryFollowTTL - time.Minute).UnixNano()})
	fr = old.post(t, q)
	if r := lastRow(t, old.rows()); r.Tier != aisurface.TierClarify || !strings.Contains(lastAnswerText(fr), "Bunu nerede arayayım") {
		t.Fatalf("eski işaret soruyu engellememeli: tier=%q cevap=%q", r.Tier, lastAnswerText(fr))
	}
}

// Tur sonu: başarılı telemetri okuması işareti yazar; telemetrisiz cevap siler.
func TestFinalizeMarksTelemetryTurn(t *testing.T) {
	st := &chatContextState{}
	turn := &chatStateTurn{st: st}
	turn.noteEvent("step-result", map[string]any{"tool": mcptools.LFTeamOverviewName, "ok": true, "preview": "4 servis"})
	turn.finalize()
	if st.ctx.TelemetryAt == 0 || !st.dirty {
		t.Fatalf("telemetri turu işaretlenmeli: %+v", st.ctx)
	}
	next := &chatStateTurn{st: st, answered: true}
	next.noteEvent("step-result", map[string]any{"tool": "search_knowledge", "ok": true})
	next.finalize()
	if st.ctx.TelemetryAt != 0 {
		t.Fatalf("telemetrisiz cevap işareti silmeli: %d", st.ctx.TelemetryAt)
	}
}
