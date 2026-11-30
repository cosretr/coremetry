package api

// ai_evalset_team_test.go — v0.10.2513: "servislerim" vakaları koşunun
// gerçek takımıyla koşar (istekteki takım ya da kurulumdan deterministik
// seçim), beklentiler evalBindCase ikamesiyle eşlenir; koşu başına düşünme
// seçimi yalnız sohbet döngüsü çağrılarına iner, üretim ctx'i aynen.
// Adlar sentetik (team-alpha, svc-a1 …).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

func teamMDs() map[string]chstore.ServiceMetadata {
	return map[string]chstore.ServiceMetadata{
		"svc-a1": {Service: "svc-a1", OwnerTeam: "team-beta"},
		"svc-a2": {Service: "svc-a2", OwnerTeam: "team-beta"},
		"svc-b1": {Service: "svc-b1", OwnerTeam: "team-alpha"},
		"svc-b2": {Service: "svc-b2", SRETeam: "team-alpha"}, // sreTeam de sahiplik (TeamServiceNames birleşimi)
		"svc-c1": {Service: "svc-c1", OwnerTeam: "team-gamma"},
		"svc-c2": {Service: "svc-c2", OwnerTeam: "team-gamma"},
		"svc-c3": {Service: "svc-c3", OwnerTeam: "team-gamma"},
	}
}

func TestEvalPickRunTeam(t *testing.T) {
	ta := chstore.TeamAliases{}
	cases := []struct {
		name     string
		live     []string
		want     string
		wantSvcs []string
	}{
		// gamma'nın 3 servisi var ama yalnız biri trafikli: trafikli servis sayılır.
		{"en çok trafikli servis; eşitlikte ada göre", []string{"svc-a1", "svc-a2", "svc-b1", "svc-b2", "svc-c1"}, "team-alpha", []string{"svc-b1", "svc-b2"}},
		{"çoğunluk adı yener", []string{"svc-a1", "svc-a2", "svc-b1", "svc-c1"}, "team-beta", []string{"svc-a1", "svc-a2"}},
		{"sahipsiz trafik sayılmaz", []string{"svc-x", "svc-c2"}, "team-gamma", []string{"svc-c2"}},
		{"uygun takım yok", []string{"svc-x"}, "", nil},
		{"trafik yok", nil, "", nil},
	}
	for _, c := range cases {
		got := evalPickRunTeam(ta, teamMDs(), c.live)
		if got.Team != c.want || strings.Join(got.Services, ",") != strings.Join(c.wantSvcs, ",") || !got.Auto {
			t.Errorf("%s: %+v", c.name, got)
		}
		if (c.want == "") != (got.Reason == evalNoTeamReason) {
			t.Errorf("%s: gerekçe %q", c.name, got.Reason)
		}
	}
}

func teamFixtureCase() evalCase {
	return evalCase{ID: "my-svc", Surface: evalAgentLoopSurface, Mode: evalModeAgent, Why: "w", UserTeam: "fixture-team",
		User: "fixture-team takımında fixture-svc hata veriyor mu?",
		Expect: evalExpect{ServicesInScope: true, AnyOfTools: []string{"list_my_services"},
			MustContain: []string{"fixture-team", "fixture-svc"}, KnownEntities: []string{"fixture-svc"}}}
}

func TestEvalTeamMapCase(t *testing.T) {
	team := evalRunTeam{Team: "team-alpha", Services: []string{"svc-b1", "svc-b2"}}

	// Takım adı + bindService: ikisi de ikameyle eşlenir (takım önce, servis sonra).
	c := teamFixtureCase()
	c.BindService = "fixture-svc"
	got, bound, skip := evalTeamMapCase(c, team)
	if skip != "" || bound != "svc-b1" || got.UserTeam != "team-alpha" {
		t.Fatalf("eşleme: bound=%q skip=%q %+v", bound, skip, got)
	}
	if got.User != "team-alpha takımında svc-b1 hata veriyor mu?" || strings.Join(got.Expect.MustContain, ",") != "team-alpha,svc-b1" {
		t.Fatalf("soru / beklenti eşlenmedi: %q %v", got.User, got.Expect.MustContain)
	}
	if !evalNameIn("team-alpha", got.Expect.KnownEntities) || !evalNameIn("svc-b1", got.Expect.KnownEntities) {
		t.Fatalf("bilinen adlar: %v", got.Expect.KnownEntities)
	}
	// Puanlama tarafı aynı eşlemeyi kurar (runEvalAgentCase: RunTeam → BoundTo).
	if again := evalBindCase(evalTeamBindCase(c, "team-alpha"), c.BindService, bound); again.User != got.User ||
		strings.Join(again.Expect.MustContain, ",") != strings.Join(got.Expect.MustContain, ",") {
		t.Fatalf("puanlama eşlemesi farklı: %+v", again)
	}

	// bindService zaten takımın trafikli servisi → bağlama yok.
	c2 := teamFixtureCase()
	c2.BindService = "svc-b2"
	if _, b, s := evalTeamMapCase(c2, team); b != "" || s != "" {
		t.Fatalf("takımın servisi yeniden bağlandı: %q %q", b, s)
	}
	// Takımın trafikli servisi yok → bindService eşlenemez → adlı gerekçeyle atla.
	if _, _, s := evalTeamMapCase(c, evalRunTeam{Team: "team-alpha"}); !strings.Contains(s, "beklenti eşlenemedi") || !strings.Contains(s, "fixture-svc") {
		t.Fatalf("eşlenemeyen beklenti atlanmalı: %q", s)
	}
	// bindService yok: servis eşlemesi gerekmez, takım yine eşlenir.
	if g, b, s := evalTeamMapCase(teamFixtureCase(), evalRunTeam{Team: "team-alpha"}); s != "" || b != "" || g.UserTeam != "team-alpha" {
		t.Fatalf("bindService'siz vaka: %q %q %+v", b, s, g)
	}
	// Takım yok → koşunun gerekçesi.
	if _, _, s := evalTeamMapCase(c, evalRunTeam{Auto: true, Reason: evalNoTeamReason}); s != evalNoTeamReason {
		t.Fatalf("takımsız gerekçe: %q", s)
	}
	// "Servislerim" olmayan vakaya dokunulmaz.
	plain := teamFixtureCase()
	plain.Expect.ServicesInScope = false
	if g := evalTeamBindCase(plain, "team-alpha"); g.UserTeam != "fixture-team" || g.User != plain.User {
		t.Fatalf("kapsam beklentisiz vaka eşlendi: %+v", g)
	}
}

// setTeamSource — takım kaynağı dikişi (depo yerine sabit katalog + trafik).
func setTeamSource(t *testing.T, mds map[string]chstore.ServiceMetadata, live []string) *int {
	t.Helper()
	prev := evalRunTeamSourceSeam
	n := new(int)
	evalRunTeamSourceSeam = func(context.Context, *Server) (chstore.TeamAliases, map[string]chstore.ServiceMetadata, []string, error) {
		*n++
		return chstore.TeamAliases{}, mds, live, nil
	}
	t.Cleanup(func() { evalRunTeamSourceSeam = prev })
	return n
}

func runTeamEval(t *testing.T, body string, mds map[string]chstore.ServiceMetadata, live []string) (evalRunSummary, evalCaseResult, int, []chstore.AuditEntry) {
	t.Helper()
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	c := teamFixtureCase()
	c.User, c.Expect.MustContain, c.Expect.ExpectTier = "Dünle kıyasla?", nil, "loop" // serbest döngüye ulaşan soru (guided problem okuması depo ister)
	h, llm, _ := newAgentEvalHarness(t, func(int, map[string]any) map[string]any { return answerMsg("Servisleriniz sağlıklı.") }, []evalCase{c})
	reads := setTeamSource(t, mds, live)
	drainAudit(h.s)
	run, cases := runAgentEval(t, h, body)
	if len(cases) != 1 {
		t.Fatalf("vaka: %+v run=%+v", cases, run)
	}
	if *reads != 1 {
		t.Fatalf("takım kaynağı %d kez okundu (koşu başına bir)", *reads)
	}
	return run, cases[0], len(llm.calls()), drainAudit(h.s)
}

// İstekteki takım vakanın kullanıcı takımı olur: sohbetin kapsam çözümü o takımı
// görür (depo yok → no_services, gerekçe takımı adlandırır).
func TestEvalTeamFromRequest(t *testing.T) {
	run, c, calls, audit := runTeamEval(t, `{"surfaces":["ChatLoop"],"team":"team-gamma"}`, teamMDs(), []string{"svc-a1", "svc-c1"})
	if run.Team != "team-gamma" || run.TeamAuto || run.TeamNote != "" {
		t.Fatalf("özet: %+v", run.evalRunSetup)
	}
	if !c.Skipped || !strings.Contains(c.SkipReason, `takım "team-gamma" kapsam vermedi`) || calls == 0 {
		t.Fatalf("vaka istekteki takımla koşmadı: calls=%d %+v", calls, c)
	}
	if !auditHas(audit, `team="team-gamma"(request)`) {
		t.Fatalf("audit: %+v", audit)
	}
}

func TestEvalTeamAutomatic(t *testing.T) {
	run, c, _, audit := runTeamEval(t, `{"surfaces":["ChatLoop"]}`, teamMDs(), []string{"svc-a1", "svc-a2", "svc-b1", "svc-b2", "svc-c1"})
	if run.Team != "team-alpha" || !run.TeamAuto {
		t.Fatalf("otomatik seçim: %+v", run.evalRunSetup)
	}
	if !strings.Contains(c.SkipReason, `takım "team-alpha"`) {
		t.Fatalf("vaka seçilen takımla koşmadı: %+v", c)
	}
	if !auditHas(audit, `team="team-alpha"(auto)`) {
		t.Fatalf("audit: %+v", audit)
	}
}

func TestEvalTeamNoneQualifies(t *testing.T) {
	run, c, calls, _ := runTeamEval(t, `{"surfaces":["ChatLoop"]}`, teamMDs(), []string{"svc-unowned"})
	if run.Team != "" || run.TeamNote != evalNoTeamReason {
		t.Fatalf("özet: %+v", run.evalRunSetup)
	}
	if !c.Skipped || c.SkipReason != evalNoTeamReason || calls != 0 {
		t.Fatalf("takım yokken vaka gerekçeyle atlanmalı, model çağrılmamalı: calls=%d %+v", calls, c)
	}
	if rep := evalRunReport(run, []evalCaseResult{c}, nil, nil); !strings.Contains(rep, "- Servislerim takımı: yok — "+evalNoTeamReason) {
		t.Fatalf("rapor:\n%s", rep)
	}
}

func auditHas(es []chstore.AuditEntry, sub string) bool {
	for _, e := range es {
		if e.Action == "ai.evalset.run" && strings.Contains(e.Details, sub) {
			return true
		}
	}
	return false
}

func TestEvalRunSetupReportLines(t *testing.T) {
	cases := []struct {
		setup evalRunSetup
		want  []string
	}{
		{evalRunSetup{Team: "team-alpha", TeamAuto: true, Thinking: "on"}, []string{
			"- Servislerim takımı: team-alpha (otomatik seçildi: son 1 saatte en çok trafikli servise sahip takım)",
			"- Düşünme (sohbet döngüsü vakaları): açık (koşu seçimi)"}},
		{evalRunSetup{Team: "team-beta", Thinking: "off"}, []string{
			"- Servislerim takımı: team-beta (istekte verildi)", "- Düşünme (sohbet döngüsü vakaları): kapalı (koşu seçimi)"}},
		{evalRunSetup{}, []string{"- Düşünme (sohbet döngüsü vakaları): canlı davranış"}},
	}
	for _, c := range cases {
		rep := evalRunReport(evalRunSummary{ID: "ev-1", evalRunSetup: c.setup}, nil, nil, nil)
		for _, w := range c.want {
			if !strings.Contains(rep, w+"\n") {
				t.Errorf("%+v: %q yok:\n%s", c.setup, w, rep)
			}
		}
	}
	// Akıcılık raporu / karne: seçimsiz koşuda satır yok (altın dosya bayt aynı).
	if got := evalRunSetupLines(evalRunSummary{}, false); got != "" {
		t.Fatalf("seçimsiz satır: %q", got)
	}
	// Özet blobu CH satırından geri okunur.
	blob, _ := json.Marshal(evalRunSummaryBlob{evalRunSetup: evalRunSetup{Team: "team-alpha", TeamAuto: true, Thinking: "off"}})
	sum := evalSummaryFromRow(chstore.EvalRun{ID: "ev-2", Summary: string(blob)}, time.Now(), false)
	if sum.Team != "team-alpha" || !sum.TeamAuto || sum.Thinking != "off" {
		t.Fatalf("blob geri okuma: %+v", sum.evalRunSetup)
	}
}

// ── düşünme seçimi ────────────────────────────────────────────────────────

// runThinkingEval — anahtarlı / anahtarsız profille tek ajan vakası; dönüş:
// döngü (araçlı) model isteklerinin enable_thinking bayrakları + ham gövdeler.
func runThinkingEval(t *testing.T, thinking string, sw bool) ([]string, [][]byte, evalRunSummary, []chstore.AuditEntry) {
	t.Helper()
	c := agentCase("think", evalExpect{AnyOfTools: []string{"get_service_health"}, MaxToolCalls: intp(6), ExpectTier: "loop"})
	c.User = fastThinkSimpleQ // basit tur: canlı fastThinking açıkken kısaltma devreye girer
	h, llm, _ := newAgentEvalHarness(t, func(n int, _ map[string]any) map[string]any {
		if n == 0 {
			return toolCallMsg([2]string{"get_service_health", `{"service":"orders-api"}`})
		}
		return answerMsg("orders-api hata oranı %0,4.")
	}, []evalCase{c})
	h.s.copilot.SetProfiles([]copilot.ModelProfile{{ID: "profil-a", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL,
		APIKey: "test-key", Model: "model-a", LocalOnly: true, ThinkingSwitch: sw}}, "profil-a", nil)
	drainAudit(h.s)
	body := `{"surfaces":["ChatLoop"]}`
	if thinking != "" {
		body = `{"surfaces":["ChatLoop"],"thinking":"` + thinking + `"}`
	}
	run, _ := runAgentEval(t, h, body)
	var raws [][]byte
	for _, b := range llm.calls() {
		if _, loop := b["tools"]; !loop {
			continue // yalnız döngünün model turları
		}
		raw, _ := json.Marshal(b)
		raws = append(raws, raw)
	}
	if len(raws) == 0 {
		t.Fatal("döngü model çağrısı yok")
	}
	return thinkingFlags(t, raws), raws, run, drainAudit(h.s)
}

func TestEvalRunThinkingReachesProvider(t *testing.T) {
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	set := func(fast bool) {
		c := loopSettingsOff()
		c.FastThinking = fast
		chstore.SetCosreConversation(c)
	}

	// fastThinking kapalı: "" = canlı (araştırma yüzeyi açık); off / on koşu seçimi.
	set(false)
	if fs, _, run, _ := runThinkingEval(t, "", true); !allFlags(fs, "true") || run.Thinking != "" {
		t.Fatalf(`"": %v %q`, fs, run.Thinking)
	}
	fs, _, run, audit := runThinkingEval(t, "off", true)
	if !allFlags(fs, "false") || run.Thinking != "off" || !auditHas(audit, " thinking=off") {
		t.Fatalf("off: %v %q %+v", fs, run.Thinking, audit)
	}
	if rep := evalRunReport(run, nil, nil, nil); !strings.Contains(rep, "- Düşünme (sohbet döngüsü vakaları): kapalı (koşu seçimi)\n") {
		t.Fatalf("rapor:\n%s", rep)
	}

	// fastThinking açık + basit tur: "" = kısaltma (kapalı); "on" kısaltmayı yener.
	set(true)
	if fs, _, _, _ := runThinkingEval(t, "", true); !allFlags(fs, "false") {
		t.Fatalf(`"" + fastThinking: %v`, fs)
	}
	if fs, _, run, audit := runThinkingEval(t, "on", true); !allFlags(fs, "true") || run.Thinking != "on" || !auditHas(audit, " thinking=on") {
		t.Fatalf("on + fastThinking: %v %q", fs, run.Thinking)
	}

	// Anahtarsız profil: seçim ne olursa olsun gövde bayt aynı, düşünme alanı yok.
	set(false)
	_, base, _, _ := runThinkingEval(t, "", false)
	for _, m := range []string{"on", "off"} {
		fs, raws, _, _ := runThinkingEval(t, m, false)
		if !allFlags(fs, "") || len(raws) != len(base) {
			t.Fatalf("anahtarsız %s: %v", m, fs)
		}
		for i := range raws {
			if string(maskTransportBody(raws[i])) != string(maskTransportBody(base[i])) {
				t.Fatalf("anahtarsız profilde %s isteği değişti:\n%s\n---\n%s", m, raws[i], base[i])
			}
		}
	}
}

func TestEvalRunThinkingValidation(t *testing.T) {
	h, _, _ := newAgentEvalHarness(t, func(int, map[string]any) map[string]any { return answerMsg("x") }, []evalCase{agentCase("v", evalExpect{})})
	for _, body := range []string{`{"thinking":"inherit"}`, `{"thinking":"ON"}`, `{"team":"` + strings.Repeat("x", requestUserTeamMax+1) + `"}`} {
		if w := h.do(t, "POST", "/api/ai/evalset/runs", body, "admin"); w.Code != 400 {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
}

// Açıklama / niyet vakaları koşu seçimini okumaz: seçimi ctx'e yalnız sohbet
// döngüsü koşucuları (tek turlu ajan vakası, konuşma turu) yazar; açıklama
// vakasının yolu (runEvalPlanCase) üretim yüzeyinin kipinde kalır. Yüzey
// düzeyindeki kapı copilot.TestEvalThinkingOverride'da (explain/intent + on → kapalı).
func TestEvalThinkingOnlyChatLoopRunners(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	var users []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "copilot.WithEvalThinking(") {
			users = append(users, f)
		}
	}
	if strings.Join(users, ",") != "ai_evalset_agent.go,ai_evalset_conversation.go" {
		t.Fatalf("düşünme seçimini ctx'e yazan dosyalar: %v", users)
	}
}

// Üretim eşitliği (api tarafı): seçimsiz ctx'te chatFastThinking bugünkü gibi
// işaretler; seçimli ctx'te kısaltma uygulanmaz ve künye yazılmaz.
func TestChatFastThinkingEvalOverride(t *testing.T) {
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	chstore.SetCosreConversation(chstore.DefaultCosreConversation()) // fastThinking açık
	s := &Server{}
	simple := fastThinkIn{Tier: complexitySimple, Route: wouldRouteFast}
	x := &chatExchange{}
	if got := s.chatFastThinking(context.Background(), x, simple); fastThinkingRoundCtx(got) == got || x.loopShape.FastThinking != "0" {
		t.Fatal("seçimsiz ctx: basit tur bugünkü gibi işaretlenmeli")
	}
	for _, m := range []string{"on", "off"} {
		ctx := copilot.WithEvalThinking(context.Background(), m)
		x := &chatExchange{}
		if got := s.chatFastThinking(ctx, x, simple); got != ctx || x.loopShape.FastThinking != "" {
			t.Fatalf("%s: kısaltma uygulandı ya da künye yazıldı (%q)", m, x.loopShape.FastThinking)
		}
	}
}
