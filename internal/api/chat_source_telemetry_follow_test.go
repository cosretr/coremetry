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
		{map[string]any{"tool": opPrefetchTool, "ok": true}, true},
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

// Prod dışa aktarımı 2026-12-15: servis incelenirken sorulan devam sorusu
// yüklü, ilgisiz bir belgeden cevaplandı.
func TestTelemetryContinuesSkipsLooseDocs(t *testing.T) {
	now := time.Now()
	at := now.Add(-4 * time.Minute).UnixNano()
	for q, want := range map[string]bool{
		"servisin gittiği endpoint ve tablolar neler?": true,
		"depolamaya fazla yüklenmesinden dolayı yani":  true,
		"yoğun işlemler kaynaklı yani":                 true,
		"envanterde bu servis kimin":                   false, // kaynağı adıyla anıyor
		"dokümanda bu servis nasıl anlatılıyor":        false,
		"commarea nedir":                               false, // tanım sorusu
		"bu servise nasıl erişim alabilirim":           false, // nasıl yapılır
	} {
		if got := telemetryContinues(q, at, now); got != want {
			t.Errorf("%q: got %v want %v", q, got, want)
		}
	}
	if telemetryContinues("servisin gittiği tablolar neler", 0, now) ||
		telemetryContinues("servisin gittiği tablolar neler", now.Add(-telemetryFollowTTL-time.Minute).UnixNano(), now) {
		t.Error("telemetri turu yoksa ya da eskiyse belge araması aynen")
	}
	if (*chatContextState)(nil).telemetryTurn(nil) {
		t.Error("nil durum: belge araması aynen")
	}
}

// Araçsız cevap (önceki verinin tablosu) telemetri konuşmasını bitirmez;
// belge kaynağı ve genel bilgi cevabı bitirir.
func TestFinalizeKeepsTelemetryMarkOnToollessAnswer(t *testing.T) {
	at := time.Now().Add(-time.Minute).UnixNano()
	run := func(ctx ChatContext, events func(*chatStateTurn)) int64 {
		st := &chatContextState{ctx: ctx}
		turn := &chatStateTurn{st: st, answered: true}
		events(turn)
		turn.finalize()
		return st.ctx.TelemetryAt
	}
	if got := run(ChatContext{TelemetryAt: at}, func(t *chatStateTurn) {
		t.noteEvent("step-result", map[string]any{"tool": "bağlam", "ok": true, "context": true})
		t.noteEvent("answer", map[string]any{"text": "| p99 | 195 ms |", "sources": []any{}})
	}); got != at {
		t.Errorf("araçsız cevap işareti korumalı: %d", got)
	}
	if got := run(ChatContext{TelemetryAt: at}, func(t *chatStateTurn) {
		t.noteEvent("answer", map[string]any{"text": "x", "sources": []map[string]any{{"doc": "belge"}}})
	}); got != 0 {
		t.Errorf("belgeden gelen cevap işareti silmeli: %d", got)
	}
	if got := run(ChatContext{TelemetryAt: at, GeneralAt: at}, func(*chatStateTurn) {}); got != 0 {
		t.Errorf("genel bilgi cevabı işareti silmeli: %d", got)
	}
}

// İki çağrı yeri de konuşma durumunu geçirir.
func TestLooseDocTierGatedByTelemetryTurn(t *testing.T) {
	for _, f := range []string{"chat_loop_first.go", "copilot_chat.go"} {
		if !strings.Contains(readSrc(t, f), "s.ragChatAnswer(ctx, emit, req.Messages, req.Context.Service, cst.telemetryTurn(req.Messages))") {
			t.Errorf("%s: gevşek belge kademesi telemetri devamını bilmeli", f)
		}
	}
}
