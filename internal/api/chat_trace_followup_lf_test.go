package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// v0.10.2600 — trace takibi döngü-önce kararı (spec-trace-followup-loop-first.md).
func TestLFTraceFollowUpTurn(t *testing.T) {
	const tid = "4bf92f3577b34da6a3ce929d0e0e4736"
	page := &agentctx.PageContext{Page: "trace", Path: "/trace", TraceID: tid}
	cases := []struct {
		name             string
		on               bool
		explain, subject string
		page             *agentctx.PageContext
		want             bool
	}{
		{"açıklamalı trace takibi", true, "önceki açıklama", "trace:" + tid, nil, true},
		{"açıklamasız, sayfa aynı trace", true, "", "trace:" + tid, page, true},
		{"ayar kapalı", false, "önceki açıklama", "trace:" + tid, page, false},
		{"exception öznesi", true, "önceki açıklama", "exception:abc", nil, false},
		{"özne yok", true, "önceki açıklama", "", page, false},
		{"açıklamasız, başka trace sayfası", true, "", "trace:" + tid, &agentctx.PageContext{Page: "trace", TraceID: "0123456789abcdef0123456789abcdef"}, false},
	}
	for _, c := range cases {
		if got := lfTraceFollowUpTurn(c.on, c.explain, c.subject, c.page); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if !loopFirstPanelBlocked(true, false) || loopFirstPanelBlocked(true, true) || loopFirstPanelBlocked(false, false) {
		t.Error("panel bloğu: trace takibinde kalkar, diğer panel bağlamında kalır")
	}
}

// v0.10.2600 — uçtan uca: trace panelinde sorulan takip döngü-önce turudur
// (guided pod sağlığına gitmez); istem önceki açıklamayı ve trace kimliğini
// taşır; model explain_trace'i çağırır. Ayar kapalıyken döngü-önce kataloğu
// sunulmaz (bugünkü akış).
func TestTraceFollowUpRunsLoopFirst(t *testing.T) {
	const tid = "4bf92f3577b34da6a3ce929d0e0e4736"
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeOff)
	run := func(on string) lfRun {
		prev := chstore.CurrentCosreConversation()
		c := prev
		c.LoopFirstTraceFU = on
		chstore.SetCosreConversation(c)
		defer chstore.SetCosreConversation(prev)
		l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
			if n == 0 {
				return 200, toolCallMsg([2]string{mcptools.ExplainTraceName, `{"trace_id":"` + tid + `"}`})
			}
			return 200, answerMsg("payments:8080 çağrısı 5 s'de zaman aşımına düştü.")
		})
		s, _ := splitServer(t, l, nil, false)
		setCosreV2(t, s, true)
		ft := &fakeTools{}
		ft.install(t)
		raw, _ := json.Marshal(map[string]any{
			"messages": []map[string]any{{"role": "user", "text": "hangi poda erişimde sorun yaşanıyor?"}},
			"context": map[string]any{
				"explain": "orders · POST /api/orders · 5,02 s · hata. Kritik yol: orders → payments (CLIENT, 5,00 s, Read timed out).",
				"subject": "trace:" + tid,
				"page":    map[string]any{"page": "trace", "path": "/trace", "traceId": tid},
			},
		})
		r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
		r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}))
		w := serveV2(s, r)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return lfRun{bodies: l.bodies(), stream: w.Body.String(), tools: ft}
	}

	on := run(chstore.CosreArgFillOn)
	if len(on.bodies) == 0 {
		t.Fatal("takip modele gitmeli (guided cevaplamamalı)")
	}
	offered := lfOfferedTools(t, on.bodies[0])
	for _, n := range offered {
		if !mcptools.IsLoopFirstTool(n) && n != mcptools.ReadStoredResultToolName && n != mcptools.SourceCodeToolName && n != "search_code" {
			t.Errorf("döngü-önce trace takibinde tablo dışı araç: %s", n)
		}
	}
	if !bytes.Contains(on.bodies[0], []byte(tid)) || !bytes.Contains(on.bodies[0], []byte("Read timed out")) {
		t.Error("istem trace kimliğini ve önceki açıklamayı taşımalı")
	}
	if len(lfCallsOf(on.tools, mcptools.ExplainTraceName)) != 1 {
		t.Errorf("explain_trace yürümeliydi: %+v", on.tools.snapshot())
	}

	off := run(chstore.CosreArgFillOff)
	if len(off.bodies) == 0 {
		t.Fatal("kapalıyken de takip eski serbest döngüye gider")
	}
	classic := false
	for _, n := range lfOfferedTools(t, off.bodies[0]) {
		if !mcptools.IsLoopFirstTool(n) {
			classic = true
		}
	}
	if !classic {
		t.Error("ayar kapalıyken klasik takip kataloğu sunulmalı")
	}
}

// v0.10.2600 — prod varsayılanı skill kipi "server": trace takibi turunda
// explain_trace ve search_logs sorunun sinyalinden bağımsız sunulur.
func TestTraceFollowUpSkillServerKeepsTraceTools(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeServer)
	const tid = "4bf92f3577b34da6a3ce929d0e0e4736"
	l := newSplitLLM(t, func(string, int, map[string]any) (int, map[string]any) {
		return 200, answerMsg("payments:8080 zaman aşımı.")
	})
	s, _ := splitServer(t, l, nil, false)
	setCosreV2(t, s, true)
	(&fakeTools{}).install(t)
	raw, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "user", "text": "hangi poda erişimde sorun yaşanıyor?"}},
		"context": map[string]any{"explain": "orders → payments Read timed out.", "subject": "trace:" + tid,
			"page": map[string]any{"page": "trace", "path": "/trace", "traceId": tid}},
	})
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}))
	if w := serveV2(s, r); w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	bodies := l.bodies()
	if len(bodies) == 0 {
		t.Fatal("model çağrılmadı")
	}
	offered := lfOfferedTools(t, bodies[0])
	for _, n := range []string{mcptools.ExplainTraceName, mcptools.SearchLogsV2Name} {
		if !containsString(offered, n) {
			t.Errorf("skill server kipinde %s sunulmadı: %v", n, offered)
		}
	}
}
