package api

// ai_evalset_agent_path_test.go — v0.10.2510: tek turlu ajan vakası (ChatLoop)
// kullanıcının turunun gittiği yoldan koşar. Canlı loopFirst = all → vaka
// döngü-önce koşar ve eşleme tablosuyla puanlanır; off → klasik, bugünkü
// sonuç; koşu isteğindeki "classicPath": true her vakayı klasik yola sabitler.
// Üretim (evm nil) kararı değişmez.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// pathScript — klasik yolda compare_periods, döngü-önce yolda karşılığı
// compare_windows çağrılır (sunulan kataloğa bakarak); sonra cevap.
func pathScript(n int, body map[string]any) map[string]any {
	if n == 0 {
		if hasName(llmToolNamesBody(body), "compare_windows") {
			return toolCallMsg([2]string{"compare_windows", `{"service":"checkout"}`})
		}
		return toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
	}
	return answerMsg("checkout p95 1830 ms; dünden yüksek.")
}

func llmToolNamesBody(body map[string]any) []string {
	var out []string
	tools, _ := body["tools"].([]any)
	for _, t := range tools {
		m, _ := t.(map[string]any)
		fn, _ := m["function"].(map[string]any)
		if n, ok := fn["name"].(string); ok {
			out = append(out, n)
		}
	}
	return out
}

func pathCase() evalCase {
	return agentCase("a-path", evalExpect{ExpectedTools: []string{"compare_periods"}, ExpectTier: "loop", MustContain: []string{"1830"}})
}

func pathAgent(s *Server, classic bool) evalAgentFn {
	return s.evalsetServerAgent(&evalJob{row: chstore.EvalRun{ID: "ev-p"}, userID: "u1", userEmail: "u1@example.test", userRole: auth.RoleAdmin, classicPath: classic})
}

func newPathServer(t *testing.T) *Server {
	t.Helper()
	s, _ := newLoopTestServer(t, newLoopLLM(t, pathScript), "u1")
	s.copilot.SetIntentClassify(copilot.IntentOff)
	(&fakeTools{}).install(t)
	return s
}

// Canlı ayar all → vaka döngü-önce koşar; beklenen klasik araç
// (compare_periods) döngü-önce karşılığıyla (compare_windows) karşılanır.
func TestEvalAgentFollowsLiveLoopFirstAll(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	out := runEvalsetCase(fullCtx(), nil, pathAgent(newPathServer(t), false), pathCase())
	if out.LoopPath != evalPathLoopFirst || out.Agent == nil || out.Agent.Route != loopFirstRoute {
		t.Fatalf("vaka döngü-önce koşmalı: path=%q iz=%+v skip=%q", out.LoopPath, out.Agent, out.SkipReason)
	}
	if out.Skipped || len(out.Fails) != 0 {
		t.Fatalf("eşlemeyle geçmeli: fails=%v skip=%q", out.Fails, out.SkipReason)
	}
	if len(out.Agent.Steps) != 1 || out.Agent.Steps[0].Tool != "compare_windows" {
		t.Fatalf("döngü-önce aracı çağrılmalı: %+v", out.Agent.Steps)
	}
}

// Canlı ayar off → klasik yol, bugünkü sonuç (klasik araç adıyla geçer).
func TestEvalAgentFollowsLiveLoopFirstOff(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	out := runEvalsetCase(fullCtx(), nil, pathAgent(newPathServer(t), false), pathCase())
	if out.LoopPath != evalPathLegacy || out.Agent == nil || out.Agent.Route == loopFirstRoute {
		t.Fatalf("vaka klasik koşmalı: path=%q iz=%+v", out.LoopPath, out.Agent)
	}
	if out.Skipped || len(out.Fails) != 0 || out.Agent.Tier != "loop" || out.Agent.Steps[0].Tool != "compare_periods" {
		t.Fatalf("klasik sonuç: fails=%v iz=%+v", out.Fails, out.Agent)
	}
}

// "classicPath": true → canlı ayar all iken bile klasik yol.
func TestEvalAgentClassicPathForced(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	out := runEvalsetCase(fullCtx(), nil, pathAgent(newPathServer(t), true), pathCase())
	if out.LoopPath != evalPathLegacy || out.Skipped || len(out.Fails) != 0 || out.Agent.Steps[0].Tool != "compare_periods" {
		t.Fatalf("zorlanan klasik yol: path=%q fails=%v iz=%+v", out.LoopPath, out.Fails, out.Agent)
	}
}

// Koşu isteği: classicPath audit'e yazılır, özet yüzey başına yolu taşır;
// loopFirst ile birlikte 400.
func TestEvalRunClassicPathRequest(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	h, _, _ := newAgentEvalHarness(t, pathScript, []evalCase{pathCase()})
	if w := h.do(t, http.MethodPost, "/api/ai/evalset/runs", `{"classicPath":true,"loopFirst":true}`, auth.RoleAdmin); w.Code != http.StatusBadRequest {
		t.Fatalf("classicPath + loopFirst: %d", w.Code)
	}
	drainAudit(h.s)
	run, cases := runAgentEval(t, h, `{"classicPath":true}`)
	if len(cases) != 1 || cases[0].LoopPath != evalPathLegacy {
		t.Fatalf("vaka: %+v", cases)
	}
	found := false
	for _, e := range drainAudit(h.s) {
		found = found || (e.Action == "ai.evalset.run" && strings.Contains(e.Details, "classicPath=true"))
	}
	if !found {
		t.Error("koşu audit'i classicPath=true taşımalı")
	}
	run2, cases2 := runAgentEval(t, h, "")
	if len(cases2) != 1 || cases2[0].LoopPath != evalPathLoopFirst {
		t.Fatalf("zorlamasız koşu canlı ayarın (all) yolundan: %+v", cases2)
	}
	for _, r := range []struct {
		run  evalRunSummary
		want string
	}{{run, "klasik 1"}, {run2, "döngü-önce 1"}} {
		var ss *evalSurfaceSummary
		for i := range r.run.BySurface {
			if r.run.BySurface[i].Surface == evalAgentLoopSurface {
				ss = &r.run.BySurface[i]
			}
		}
		if ss == nil || !strings.Contains(evalPathSummary(ss.LoopPaths, "vaka"), r.want) {
			t.Errorf("yüzey yolu %q bekleniyordu: %+v", r.want, ss)
		}
	}
}

// Yüzeyde iki yol birden → yüzey özeti ve rapor "karışık" der.
func TestEvalSurfacePathsMixed(t *testing.T) {
	plan := []evalCase{{ID: "a", Surface: evalAgentLoopSurface}, {ID: "b", Surface: evalAgentLoopSurface}}
	res := []evalCaseResult{
		{ID: "a", Surface: evalAgentLoopSurface, OK: true, LoopPath: evalPathLoopFirst},
		{ID: "b", Surface: evalAgentLoopSurface, OK: true, LoopPath: evalPathLegacy},
	}
	ss := evalSurfaceSummaries(plan, res)
	if len(ss) != 1 || ss[0].LoopPaths == nil || !ss[0].LoopPaths.isMixed() {
		t.Fatalf("yüzey yolu karışık olmalı: %+v", ss)
	}
	rep := evalRunReport(evalRunSummary{ID: "r", BySurface: ss}, res, nil, nil)
	if !strings.Contains(rep, "  - "+evalAgentLoopSurface+": döngü-önce 1 · klasik 1 vaka — KARIŞIK") {
		t.Fatalf("rapor yüzey satırı:\n%s", rep)
	}
}

// Üretim eşitliği: evm nil iken karar, handler'ın blocked girdisiyle eski
// kararın aynısıdır (tek turlu değerlendirme kapısı hiç devreye girmez);
// değerlendirme işaretinin yeni kapıları nil'de kapalıdır.
func TestLoopFirstProductionDecisionUnchanged(t *testing.T) {
	var nilEM *chatEvalMode
	if nilEM.loopFirstBlocked() || nilEM.singleTurn() || nilEM.skipGuided() {
		t.Fatal("nil işarette değerlendirme kapıları kapalı olmalı")
	}
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	v2 := withCosreV2Loop(context.Background())
	for _, set := range []string{chstore.CosreLoopFirstOff, chstore.CosreLoopFirstAdmin, chstore.CosreLoopFirstAll, chstore.CosreLoopFirstTeam} {
		setLoopFirst(t, set)
		for _, role := range []string{auth.RoleAdmin, auth.RoleViewer} {
			for _, blocked := range []bool{false, true} {
				c := &auth.Claims{UserID: "u-lf", Role: role}
				got := s.chatLoopFirstTurn(v2, c, nil, blocked)
				// v0.10.2509'daki ifade: Blocked = blocked || evm.singleTurn(); nil'de singleTurn false.
				want := loopFirstTurn{}
				if set != chstore.CosreLoopFirstOff {
					want = decideLoopFirst(loopFirstInputs{Setting: set, V2State: chatStateOn(v2), Blocked: blocked, Role: role,
						UserTeam: func() string { var in userScopeInput; s.readUserScopeTeam(v2, &in, "u-lf"); return in.Team }})
				}
				if got != want {
					t.Errorf("%s/%s/blocked=%v: %+v, want %+v", set, role, blocked, got, want)
				}
			}
		}
	}
}

// Tek turlu vaka: canlı ayarı okur; classicPath kapatır; team kitlesinde
// vakanın fikstür takımı kapsamın kaynağıdır.
func TestLoopFirstSingleTurnEval(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	v2 := withCosreV2Loop(context.Background())
	c := &auth.Claims{UserID: "u-lf", Role: auth.RoleViewer}
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	if !s.chatLoopFirstTurn(v2, c, &chatEvalMode{}, false).On {
		t.Error("all → tek turlu vaka döngü-önce")
	}
	if s.chatLoopFirstTurn(v2, c, &chatEvalMode{ClassicPath: true}, false).On {
		t.Error("classicPath → klasik")
	}
	if s.chatLoopFirstTurn(v2, c, &chatEvalMode{}, true).On {
		t.Error("handler'ın blocked girdisi değerlendirmede de geçerli")
	}
	setLoopFirst(t, chstore.CosreLoopFirstTeam, "team-a")
	if !s.chatLoopFirstTurn(v2, c, &chatEvalMode{UserTeam: "team-a"}, false).On {
		t.Error("team kitlesi: fikstür takımı listede → döngü-önce")
	}
	if s.chatLoopFirstTurn(v2, c, &chatEvalMode{UserTeam: "team-b"}, false).On {
		t.Error("team kitlesi: fikstür takımı listede değil → klasik")
	}
}
