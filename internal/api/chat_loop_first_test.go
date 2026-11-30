package api

// chat_loop_first_test.go — v0.10.2497 (loop-first audit dilim 3): döngü-önce
// tur kipi. Kitle, karar, turun listesi (tavan), modelsiz kalıplar, kayıt ve
// "kapalıyken bayt aynı" kanıtı (mevcut altınlara ek).

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func setLoopFirst(t *testing.T, mode string, teams ...string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.LoopFirst, c.LoopFirstTeams = mode, teams
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

func TestLoopFirstInScope(t *testing.T) {
	team := func(v string) func() string { return func() string { return v } }
	never := func() string { t.Fatal("takım yalnız team kitlesinde okunmalı"); return "" }
	for _, tc := range []struct {
		name, setting string
		teams         []string
		role          string
		userTeam      func() string
		want          bool
	}{
		{"off", chstore.CosreLoopFirstOff, []string{"platform"}, auth.RoleAdmin, never, false},
		{"boş değer", "", nil, auth.RoleAdmin, never, false},
		{"bilinmeyen değer", "everyone", nil, auth.RoleAdmin, never, false},
		{"admin kitlesi, admin", chstore.CosreLoopFirstAdmin, nil, auth.RoleAdmin, never, true},
		{"admin kitlesi, editor", chstore.CosreLoopFirstAdmin, nil, auth.RoleEditor, never, false},
		{"all, viewer", chstore.CosreLoopFirstAll, nil, auth.RoleViewer, never, true},
		{"team, boş liste = kimse (admin dahil)", chstore.CosreLoopFirstTeam, nil, auth.RoleAdmin, never, false},
		{"team, üye (harf duyarsız)", chstore.CosreLoopFirstTeam, []string{"Platform"}, auth.RoleViewer, team("platform"), true},
		{"team, başka takım", chstore.CosreLoopFirstTeam, []string{"platform"}, auth.RoleViewer, team("payments"), false},
		{"team, takımsız kullanıcı", chstore.CosreLoopFirstTeam, []string{"platform"}, auth.RoleAdmin, team(""), false},
	} {
		if got := loopFirstInScope(tc.setting, tc.teams, tc.role, tc.userTeam); got != tc.want {
			t.Errorf("%s: %v, beklenen %v", tc.name, got, tc.want)
		}
	}
}

func TestDecideLoopFirst(t *testing.T) {
	in := loopFirstInputs{Setting: chstore.CosreLoopFirstAll, V2State: true}
	if !decideLoopFirst(in).On {
		t.Fatal("v2 + durum + kitle → açık olmalı")
	}
	off := in
	off.V2State = false
	if decideLoopFirst(off).On {
		t.Error("v1 ya da durum kapalıyken kip uygulanmaz")
	}
	blocked := in
	blocked.Blocked = true
	if decideLoopFirst(blocked).On {
		t.Error("Derin / kod turu / panel / onay devamı kipe girmez")
	}
	forced := loopFirstInputs{Setting: chstore.CosreLoopFirstOff, Forced: true, V2State: true}
	if d := decideLoopFirst(forced); !d.On || !d.Forced {
		t.Error("değerlendirme zorlaması canlı ayar off iken de kipi açar")
	}
	forced.Blocked = true
	if decideLoopFirst(forced).On {
		t.Error("zorlama bugünkü kataloğu koruyan tur türünü ezmez")
	}
}

// Değerlendirme koşusu zorlaması yalnız konuşma kipinde; tek turlu vaka ve
// zorlamasız koşu canlı ayarı (off) okur (v0.10.2510: tek turlu vaka artık
// kapıyla dışarıda tutulmaz, ayarı okur).
func TestLoopFirstEvalOverride(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	v2 := withCosreV2Loop(context.Background())
	claims := &auth.Claims{UserID: "u-lf", Role: auth.RoleViewer}
	conv := &chatEvalMode{Conversation: &evalConvTurn{State: &chatContextState{}, LoopFirst: true}}
	if !s.chatLoopFirstTurn(v2, claims, conv, false).On {
		t.Error("konuşma kipi + loopFirst zorlaması → açık")
	}
	if s.chatLoopFirstTurn(v2, claims, &chatEvalMode{Conversation: &evalConvTurn{State: &chatContextState{}}}, false).On {
		t.Error("zorlamasız konuşma turu canlı ayarı (off) okur")
	}
	if s.chatLoopFirstTurn(v2, claims, &chatEvalMode{}, false).On {
		t.Error("tek turlu değerlendirme canlı ayarı (off) okur")
	}
	if s.chatLoopFirstTurn(context.Background(), claims, conv, false).On {
		t.Error("v2 işareti yokken kip uygulanmaz")
	}
}

func lfSpecNames(specs []copilot.ToolSpec) []string {
	out := make([]string, 0, len(specs))
	for _, sp := range specs {
		out = append(out, sp.Name)
	}
	return out
}

// Turun listesi: tavan içindeyse aynen; yardımcı yer değiştirerek girer;
// çağrılmış araç düşmez; dış araç sayılmaz; araç eklenmez.
func TestLoopFirstOfferCeiling(t *testing.T) {
	base := loopFirstSpecs(loopFirstTestCatalog(t), true)
	if got := loopFirstOffer(base, nil, nil); !reflect.DeepEqual(got, base) {
		t.Fatalf("12 araç tavanın içinde: liste aynen kalmalı, %v", lfSpecNames(got))
	}
	helper := copilot.ToolSpec{Name: mcptools.ReadStoredResultToolName, Description: "yardımcı", InputSchema: map[string]any{"type": "object"}}
	with := append(append([]copilot.ToolSpec{}, base...), helper)
	got := lfSpecNames(loopFirstOffer(with, nil, nil))
	if len(got) != mcptools.LoopFirstMaxTools || containsString(got, "search_knowledge") || !containsString(got, helper.Name) {
		t.Fatalf("yardımcı kalır, kalma önceliğinin sonundaki araç düşer: %v", got)
	}
	called := []copilot.ChatMessage{{Role: "assistant", ToolCalls: []copilot.ToolCall{{ID: "1", Name: "search_knowledge"}}}}
	got = lfSpecNames(loopFirstOffer(with, called, nil))
	if len(got) != mcptools.LoopFirstMaxTools || !containsString(got, "search_knowledge") || containsString(got, mcptools.LFDependenciesName) {
		t.Fatalf("çağrılmış araç kalır, sıradaki düşer: %v", got)
	}
	ext := copilot.ToolSpec{Name: "trk__create_issue", Description: "dış", InputSchema: map[string]any{"type": "object"}}
	withExt := append(append([]copilot.ToolSpec{}, base...), ext)
	if got := loopFirstOffer(withExt, nil, map[string]bool{ext.Name: true}); len(got) != len(withExt) {
		t.Fatalf("dış araç tavana sayılmaz ve düşmez: %v", lfSpecNames(got))
	}
	for _, n := range lfSpecNames(loopFirstOffer(with, nil, nil)) {
		if !containsString(lfSpecNames(with), n) {
			t.Fatalf("plan araç ekleyemez: %s", n)
		}
	}
	if !reflect.DeepEqual(append([]string{}, loopFirstKeepOrder...), sortedLike(loopFirstKeepOrder, mcptools.LoopFirstOrder())) {
		t.Fatalf("kalma önceliği tablonun 12 aracını tam bir kez taşımalı: %v", loopFirstKeepOrder)
	}
}

// sortedLike — keep sırasını, want kümesiyle aynı elemanları taşıyorsa aynen döndürür.
func sortedLike(keep, want []string) []string {
	if len(keep) != len(want) {
		return nil
	}
	seen := map[string]bool{}
	for _, k := range keep {
		if !containsString(want, k) || seen[k] {
			return nil
		}
		seen[k] = true
	}
	return append([]string{}, keep...)
}

// Kip kapalıyken plan adımı kimliktir (zincir bayt aynı).
func TestLoopFirstPlanIsIdentityWhenOff(t *testing.T) {
	specs := loopFirstSpecs(loopFirstTestCatalog(t), false)
	p := stepPlan{Specs: specs, SystemAddendum: "ek"}
	for _, in := range []stepInput{{Specs: specs}, {Specs: specs, V2: &v2LoopPlan{}}} {
		if got := loopFirstPlan(in, p); !reflect.DeepEqual(got.Specs, p.Specs) || got.SystemAddendum != p.SystemAddendum || got.Ctx != nil {
			t.Fatalf("kip kapalı: plan aynen kalmalı")
		}
	}
	if (loopFirstTurn{}).step(map[string]bool{"x": true}, nil) != nil {
		t.Fatal("kapalı turun plan işareti nil olmalı")
	}
}

func TestLoopFirstPastedID(t *testing.T) {
	isReq := func(s string) bool { return s == "REQ-20261129-0001" }
	for _, tc := range []struct {
		msg  string
		kind lfIDKind
		id   string
		ok   bool
	}{
		{" 0123456789ABCDEF0123456789abcdef \n", lfIDTrace, "0123456789abcdef0123456789abcdef", true},
		{"0123456789abcdef", lfIDSpan, "0123456789abcdef", true},
		{"REQ-20261129-0001", lfIDRequest, "REQ-20261129-0001", true},
		{"trace 0123456789abcdef0123456789abcdef neden yavaş?", "", "", false},
		{"0123456789abcdef0123456789abcdeg", "", "", false},
		{"checkout", "", "", false},
		{"", "", "", false},
	} {
		kind, id, ok := loopFirstPastedID(tc.msg, isReq)
		if kind != tc.kind || id != tc.id || ok != tc.ok {
			t.Errorf("%q → %q %q %v; beklenen %q %q %v", tc.msg, kind, id, ok, tc.kind, tc.id, tc.ok)
		}
	}
}

// Kayıt: yüzey rotası loop_first, loop_stop künyesinin sonunda loop_first=1;
// kip kapalı turun künyesi anahtarı taşımaz.
func TestLoopFirstRecord(t *testing.T) {
	x := &chatExchange{route: "service_health"}
	x.noteLoopFirst()
	if x.route != loopFirstRoute {
		t.Fatalf("rota %q, beklenen %q", x.route, loopFirstRoute)
	}
	d := cosrelearn.LoopStopDetail(x.loopShape)
	if !strings.HasSuffix(d, " loop_first=1") || !cosrelearn.ParseLoopStopDetail(d).LoopFirst {
		t.Fatalf("künye: %q", d)
	}
	if d := cosrelearn.LoopStopDetail(cosrelearn.LoopShape{Stop: "answered", Rounds: 2}); strings.Contains(d, "loop_first") {
		t.Fatalf("kip kapalı turun künyesi değişmemeli: %q", d)
	}
	(*chatExchange)(nil).noteLoopFirst() // nil alıcı no-op
}

// ── gerçek handler, sahte model ─────────────────────────────────────────

type lfRun struct {
	bodies [][]byte
	stream string
	tools  *fakeTools
}

// lfV2Exchange — v2 ucunda bir alışveriş; ilk model çağrısı (varsa) verilen
// aracı çağırır, ikincisi cevap yazar.
func lfV2Exchange(t *testing.T, role, question string, call *[2]string) lfRun {
	t.Helper()
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
		if n == 0 && call != nil {
			return 200, toolCallMsg(*call)
		}
		return 200, answerMsg("checkout p95 1830 ms.")
	})
	s, _ := splitServer(t, l, nil, false)
	setCosreV2(t, s, true)
	ft := &fakeTools{}
	ft.install(t)
	raw, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "text": question}}})
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: role}))
	w := serveV2(s, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	return lfRun{bodies: l.bodies(), stream: lfStreamMask.ReplaceAllString(normalizeChatStream(w.Body.String()), "$1X"), tools: ft}
}

// lfStreamMask — değerlendirme işareti taşımayan alışverişin koşudan koşuya
// değişen iki alanı: rastgele alışveriş kimliği ve durumun yazım anı.
var lfStreamMask = regexp.MustCompile(`("exchangeId":|"updatedAt":)("[0-9a-f]+"|\d+)`)

func lfCallsOf(ft *fakeTools, name string) []fakeToolCall {
	var out []fakeToolCall
	for _, c := range ft.snapshot() {
		if c.name == name {
			out = append(out, c)
		}
	}
	return out
}

func lfDigests(bodies [][]byte) []string {
	out := make([]string, 0, len(bodies))
	for _, b := range bodies {
		out = append(out, transportBodyDigest(b))
	}
	return out
}

func lfOfferedTools(t *testing.T, body []byte) []string {
	t.Helper()
	var b struct {
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(b.Tools))
	for _, tl := range b.Tools {
		out = append(out, tl.Function.Name)
	}
	return out
}

const lfLoopQuestion = "checkout için dün ile bugünü yorumla"

// Kapalıyken bayt aynı. Taban: döngü ayarlarının hepsi AÇIKÇA kapalı
// (loopSettingsOff; v0.10.2497'den beri varsayılan açık olduğu için taban
// varsayılan değildir). Yalnız kitle ayarı değişen ama çağıranı kapsamayan
// durumlar (off + dolu takım listesi, admin kitlesi + viewer, team kitlesi +
// boş liste) modele giden her istek gövdesini ve istemci akışını aynı bırakır.
// Kitle içindeki çağıran farklı bir katalog görür (testin ısırdığının kanıtı).
func TestLoopFirstOffIsByteIdentical(t *testing.T) {
	withLoopSettingsOff(t)
	call := &[2]string{"compare_periods", `{"service":"checkout"}`}
	base := lfV2Exchange(t, auth.RoleViewer, lfLoopQuestion, call)
	if len(base.bodies) == 0 {
		t.Fatal("taban alışveriş modele ulaşmadı")
	}
	for name, set := range map[string]func(){
		"off, dolu takım listesi": func() { setLoopFirst(t, chstore.CosreLoopFirstOff, "platform") },
		"admin kitlesi, viewer":   func() { setLoopFirst(t, chstore.CosreLoopFirstAdmin) },
		"team kitlesi, boş":       func() { setLoopFirst(t, chstore.CosreLoopFirstTeam) },
	} {
		set()
		got := lfV2Exchange(t, auth.RoleViewer, lfLoopQuestion, call)
		if !reflect.DeepEqual(lfDigests(got.bodies), lfDigests(base.bodies)) {
			t.Errorf("%s: istek gövdeleri tabandan farklı (%d / %d gövde)", name, len(got.bodies), len(base.bodies))
		}
		if got.stream != base.stream {
			t.Errorf("%s: istemci akışı tabandan farklı", name)
		}
	}
	setLoopFirst(t, chstore.CosreLoopFirstAdmin)
	on := lfV2Exchange(t, auth.RoleAdmin, lfLoopQuestion, &[2]string{mcptools.LFCompareWindowsName, `{"service":"checkout","baseline":"yesterday"}`})
	if len(on.bodies) == 0 || reflect.DeepEqual(lfOfferedTools(t, on.bodies[0]), lfOfferedTools(t, base.bodies[0])) {
		t.Fatal("kitle içindeki admin döngü-önce kataloğunu görmeliydi")
	}
}

// v1 ucu kipe hiç girmez: ayar all iken de istek gövdeleri aynı.
func TestLoopFirstDoesNotApplyOnV1(t *testing.T) {
	run := func() [][]byte {
		l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
			if n == 0 {
				return 200, toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
			}
			return 200, answerMsg("checkout p95 1830 ms.")
		})
		s, _ := splitServer(t, l, nil, false)
		splitPost(t, s)
		return l.bodies()
	}
	base := run()
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	if got := run(); len(base) == 0 || !reflect.DeepEqual(lfDigests(got), lfDigests(base)) {
		t.Fatalf("v1 ucunda istek gövdeleri değişti (%d / %d)", len(got), len(base))
	}
}

// Döngü-önce tur: guided'a oturacak soru modele gider; katalog tablonun
// araçlarıdır (yardımcı yer değiştirerek girer, toplam 12); yeni araç yürür.
func TestLoopFirstTurnOffersTheLoopFirstCatalogue(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeOff) // v0.10.2501 — skill'siz tur: 12 araçlık tablo (skill kipi chat_skill_mode_test.go'da)
	run := lfV2Exchange(t, auth.RoleViewer, "checkout sağlığı nasıl?", &[2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`})
	if len(run.bodies) != 2 {
		t.Fatalf("araç turu + cevap turu bekleniyordu: %d model çağrısı", len(run.bodies))
	}
	offered := lfOfferedTools(t, run.bodies[0])
	if len(offered) > mcptools.LoopFirstMaxTools {
		t.Fatalf("turda %d araç sunuldu, tavan %d: %v", len(offered), mcptools.LoopFirstMaxTools, offered)
	}
	for _, n := range offered {
		if !mcptools.IsLoopFirstTool(n) && n != mcptools.ReadStoredResultToolName {
			t.Errorf("döngü-önce turda tablo dışı araç sunuldu: %s", n)
		}
	}
	for _, n := range []string{"resolve_entity", mcptools.LFServiceHealthName, mcptools.FindTracesName, mcptools.ExplainTraceName} {
		if !containsString(offered, n) {
			t.Errorf("%s sunulmadı: %v", n, offered)
		}
	}
	if calls := lfCallsOf(run.tools, mcptools.LFServiceHealthName); len(calls) != 1 {
		t.Errorf("service_health bir kez yürümeliydi: %+v", run.tools.snapshot())
	}
	if !strings.Contains(run.stream, "checkout p95 1830 ms") {
		t.Errorf("cevap akışta yok")
	}
}

// Kalıp 4: mesajın tamamı trace kimliği → explain_trace model çağrılmadan
// koşar; modelin İLK çağrısı sonucu konuşmada bulur ve cevabı yazar.
func TestLoopFirstPastedTraceIDSkipsToolSelection(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	const tid = "0123456789abcdef0123456789abcdef"
	run := lfV2Exchange(t, auth.RoleViewer, tid, nil)
	if len(run.bodies) != 1 {
		t.Fatalf("tek model çağrısı (cevap) bekleniyordu: %d", len(run.bodies))
	}
	calls := lfCallsOf(run.tools, mcptools.ExplainTraceName)
	if len(calls) != 1 {
		t.Fatalf("explain_trace doğrudan bir kez koşmalıydı: %+v", run.tools.snapshot())
	}
	if got := calls[0].args["trace_id"]; got != tid {
		t.Errorf("kimlik sunucudan aynen gitmeli: %v", got)
	}
	if !bytes.Contains(run.bodies[0], []byte("loop-first-pasted-id")) {
		t.Error("ilk model çağrısı tohumlanan araç sonucunu taşımalı")
	}
	// Kip kapalıyken tohumlama koşmaz (aynı mesaj bugünkü guided trace rotasına gider).
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	if pr := s.runLoopFirstPastedID(context.Background(), func(string, any) {}, nil, loopFirstTurn{}, true, tid, nil); pr.ran {
		t.Error("kip kapalıyken doğrudan explain_trace koşmamalı")
	}
	if pr := s.runLoopFirstPastedID(context.Background(), func(string, any) {}, nil, loopFirstTurn{On: true}, false, tid, nil); pr.ran {
		t.Error("explain_trace bu turda sunulmuyorsa tohumlama koşmamalı")
	}
}

// Kalıp 1: "sayfayı aç" döngü-önce turda da modelsizdir.
func TestLoopFirstKeepsOpenPageModelFree(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	run := lfV2Exchange(t, auth.RoleViewer, "checkout sayfasını aç", nil)
	if len(run.bodies) != 0 {
		t.Fatalf("sayfa açma model çağırmamalı: %d çağrı", len(run.bodies))
	}
	if !strings.Contains(run.stream, "/service?name=checkout") {
		t.Errorf("cevap sayfa bağlantısını taşımalı")
	}
}

// Koşuya özel zorlama: evalset koşu isteğindeki "loopFirst": true canlı ayar
// off iken konuşma turunu döngü-önce kipinde koşturur (rota loop_first, katalog
// tablonun araçları); alan yokken aynı vaka bugünkü yoldan geçer. Canlı ayar
// değişmez.
func TestLoopFirstEvalRunOverride(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	stub, _ := json.Marshal(map[string]any{"service": "checkout", "error_rate_pct": 0.4})
	conv := []evalCase{{ID: "conv-lf-health", Surface: "ChatConversation", Mode: evalModeConversation, Why: "döngü-önce zorlaması", Catalog: []string{"checkout", "payments"},
		Stubs: map[string]json.RawMessage{mcptools.LFServiceHealthName: stub},
		Turns: []evalConvFixtureTurn{{User: "checkout sağlığı nasıl?"}}}}
	run := func(body string) (evalConvTurnResult, []string) {
		h, llm, _ := newAgentEvalHarness(t, func(n int, _ map[string]any) map[string]any {
			if n == 0 {
				return toolCallMsg([2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`})
			}
			return map[string]any{"role": "assistant", "content": "checkout hata oranı %0,4."}
		}, []evalCase{{ID: "single", Surface: "Problem", Why: "w", User: "x", Expect: evalExpect{MustContain: []string{"x"}}}})
		h.s.l1, h.s.stats = newL1Cache(64), newCacheStats()
		h.s.copilot.SetProfiles([]copilot.ModelProfile{
			{ID: "pa", Label: "A", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: "k", Model: "model-a", LocalOnly: true},
		}, "pa", nil)
		prev := evalConversationLoader
		evalConversationLoader = func() ([]evalCase, error) { return conv, nil }
		t.Cleanup(func() { evalConversationLoader = prev })
		r, cases := runAgentEval(t, h, body)
		if r.Status != "done" || len(cases) != 1 || len(cases[0].Turns) != 1 {
			t.Fatalf("koşu %s (%s): %d vaka: %+v", r.Status, r.Error, len(cases), cases)
		}
		var offered []string
		llm.mu.Lock()
		if len(llm.bodies) > 0 {
			raw, _ := json.Marshal(llm.bodies[0])
			offered = lfOfferedTools(t, raw)
		}
		llm.mu.Unlock()
		return cases[0].Turns[0], offered
	}
	on, offered := run(`{"surfaces":["ChatConversation"],"profiles":["pa"],"loopFirst":true}`)
	if on.Tier != "loop" || on.Route != loopFirstRoute {
		t.Fatalf("zorlanan tur: kademe %q rota %q (hata %q)", on.Tier, on.Route, on.Error)
	}
	if !containsString(offered, mcptools.LFServiceHealthName) || !containsString(offered, mcptools.LoadSkillToolName) || len(offered) > mcptools.SkillMaxTools {
		t.Fatalf("zorlanan turun kataloğu (canlı skill kipi: server): %v", offered)
	}
	// v0.10.2501 — koşu isteğindeki "skillMode" kipi yalnız o koşuda zorlar.
	if _, plain := run(`{"surfaces":["ChatConversation"],"profiles":["pa"],"loopFirst":true,"skillMode":"off"}`); containsString(plain, mcptools.LoadSkillToolName) || len(plain) > mcptools.LoopFirstMaxTools {
		t.Fatalf("skillMode=off zorlanan koşu 12 araçlık tabloyu görmeli: %v", plain)
	}
	if chstore.CurrentCosreConversation().SkillMode != chstore.CosreSkillModeServer {
		t.Fatal("koşu zorlaması canlı skill kipine dokunmamalı")
	}
	off, _ := run(`{"surfaces":["ChatConversation"],"profiles":["pa"]}`)
	if off.Route == loopFirstRoute {
		t.Fatalf("zorlamasız koşu canlı ayarı (off) okumalı: rota %q", off.Route)
	}
	if chstore.CurrentCosreConversation().LoopFirst != chstore.CosreLoopFirstOff {
		t.Fatal("koşu zorlaması canlı ayara dokunmamalı")
	}
}
