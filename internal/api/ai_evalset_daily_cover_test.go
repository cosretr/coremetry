package api

// ai_evalset_daily_cover_test.go — v0.10.2533 (chat-improvement dilim 2):
// günlük koşunun varsayılan yol kümeleri. Fikstür şeması (araç katalogda,
// argüman adı aracın InputSchema'sında, enum değeri kapalı kümede), küme
// sayısı pini, argüman ve araç kararı, koşu özeti sayımı, tavan kuralı ve
// günlük koşunun kümeleri gerçekten planlaması. Servis / pod adları uydurma.

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// slotToolCases — yuva tablosunun araç seçimi satırları (skills dolu). Dilim
// 8 satırları (göreli tarih, sorudan pod, öneri kabulü) slotContextCases'te.
func slotToolCases() []slotCase {
	var out []slotCase
	for _, c := range slotDetailCases {
		if len(c.skills) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// slotContextCases — yuva tablosunun dilim 8 satırları (pencere ya da sorudan
// pod beklentisi). Detay kümesine detail-c- önekiyle yalnız argümanı
// çalıştırma saatinden bağımsız olanlar girer (docs/cosre/eval/README.md);
// öneri kabulü satırları önceki asistan turu ister, tek turlu ajan vakası
// taşıyamaz.
func slotContextCases() []slotCase {
	var out []slotCase
	for _, c := range slotDetailCases {
		if c.win != "" || c.qpod != "" {
			out = append(out, c)
		}
	}
	return out
}

// Detay kümesinde geçebilecek uydurma adlar (gerçek şirket / servis adı yok).
var evalDetailSyntheticServices = map[string]bool{"kasa-api": true, "sepet-svc": true, "odeme-gw": true}

func TestEvalDetailFixturesSchema(t *testing.T) {
	all, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	cases := evalDetailCases(all)
	schemas := map[string]map[string]any{}
	for _, tl := range mcptools.V2ToolList(tfuAllDeps(), "full") {
		schemas[tl.Name] = tl.InputSchema
	}
	known := evalFixtureToolNames(t)
	seen := map[string]bool{}
	slotQs, ctxQs := map[string]bool{}, map[string]bool{}
	for _, c := range slotToolCases() {
		slotQs[c.q] = true
	}
	for _, c := range slotContextCases() {
		ctxQs[c.q] = true
	}
	for _, c := range cases {
		if seen[c.ID] || !strings.HasPrefix(c.ID, "detail-") {
			t.Errorf("%s: kimlik tekrar ya da öneksiz", c.ID)
		}
		seen[c.ID] = true
		checkAgentFixture(t, c, known)
		if c.file != "slots.json" || !evalAgentCase(c) || strings.TrimSpace(c.Why) == "" {
			t.Errorf("%s: detail/slots.json ajan vakası ve why zorunlu", c.ID)
		}
		// Yuva tablosu soruları + dilim 8 satırları (detail-c-) + v0.10.2531
		// argümanlarının ek vakaları (detail-x-).
		switch {
		case strings.HasPrefix(c.ID, "detail-c-"):
			if !ctxQs[c.User] {
				t.Errorf("%s: detail-c- sorusu yuva tablosunun dilim 8 satırı değil: %q", c.ID, c.User)
			}
		case strings.HasPrefix(c.ID, "detail-x-"):
			if slotQs[c.User] || ctxQs[c.User] {
				t.Errorf("%s: soru yuva tablosunda, detail-x- öneki yanlış: %q", c.ID, c.User)
			}
		case !slotQs[c.User]:
			t.Errorf("%s: detail- sorusu yuva tablosunun araç satırı değil: %q", c.ID, c.User)
		}
		if c.BindService != "" && !evalDetailSyntheticServices[c.BindService] {
			t.Errorf("%s: bindService %q uydurma ad listesinde değil", c.ID, c.BindService)
		}
		if c.Page != nil && c.Page.Pod != slotTestPod {
			t.Errorf("%s: page.pod %q", c.ID, c.Page.Pod)
		}
		for _, a := range c.Expect.ExpectArgs {
			if p, ok := a.Args["pod"]; ok && !evalDetailPodKnown(p) {
				t.Errorf("%s: pod %q uydurma pod değil", c.ID, p)
			}
		}
		if len(c.Expect.ExpectArgs) == 0 {
			t.Errorf("%s: expectArgs zorunlu", c.ID)
		}
		want := map[string]bool{}
		for _, n := range append(append([]string{}, c.Expect.ExpectedTools...), c.Expect.AnyOfTools...) {
			want[n] = true
		}
		for _, a := range c.Expect.ExpectArgs {
			if len(a.Tools) == 0 || len(a.Args) == 0 {
				t.Errorf("%s: expectArgs satırı boş: %+v", c.ID, a)
			}
			for _, tool := range a.Tools {
				if !want[tool] {
					t.Errorf("%s: expectArgs aracı %q expectedTools / anyOfTools'ta yok", c.ID, tool)
				}
				// v0.10.2599 — döngü-önce aracı: argüman ANLAMCA karşılanır
				// (evalLFArgMatches: window ↔ range_s, http_status ↔ breakdown=status).
				if mcptools.IsLoopFirstTool(tool) {
					continue
				}
				sch, ok := schemas[tool]
				if !ok {
					t.Errorf("%s: %q v2 kataloğunda yok", c.ID, tool)
					continue
				}
				props, _ := sch["properties"].(map[string]any)
				for arg, val := range a.Args {
					p, ok := props[arg].(map[string]any)
					if !ok {
						t.Errorf("%s: %s şemasında %q argümanı yok", c.ID, tool, arg)
						continue
					}
					if enum, ok := p["enum"].([]string); ok && !containsStr(enum, val) {
						t.Errorf("%s: %s.%s=%q enum dışı %v", c.ID, tool, arg, val, enum)
					}
				}
			}
		}
	}
}

// evalDetailPodKnown — beklenen pod yuva tablosunun uydurma pod'larından biri.
func evalDetailPodKnown(p string) bool {
	_, ok := slotTestEntity[p]
	return ok
}

// Küme sayısı pini: döngü-önce 31 konuşma / 88 tur, gerçek tohum 27, detay
// 57 (yuva tablosunun 33 araç sorusu + 15 dilim 8 satırı + 9 argüman vakası,
// gömülü kümede ChatDetail). Günlük koşuya eklenen toplam 114 vaka (86 + 27 +
// 57 = 170 tur); v0.10.2553 + 10 çekimserlik konuşması (tek tur) → 124 vaka /
// 180 tur. v0.10.2582: saate bağlı 7 tarih satırı sabit saatle (clock) girer →
// detay 64, dilim 8 satırlarının 22'si de kümede; 131 vaka / 187 tur.
func TestEvalDailyCoverCountsPinned(t *testing.T) {
	cover, err := evalDailyCoverCases()
	if err != nil {
		t.Fatal(err)
	}
	all, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	detailCases := evalDetailCases(all)
	extra, ctx := 0, 0
	for _, c := range detailCases {
		switch {
		case strings.HasPrefix(c.ID, "detail-x-"):
			extra++
		case strings.HasPrefix(c.ID, "detail-c-"):
			ctx++
		}
	}
	// Dilim 8: 22 satırın 22'si (7 göreli tarih + 8 sorudan pod + v0.10.2582
	// sabit saatle koşan 7 saate bağlı tarih satırı; chat_eval_clock.go).
	if len(detailCases) != 64 || extra != 9 || ctx != 22 || len(slotContextCases()) != 22 ||
		len(detailCases)-extra-ctx != len(slotToolCases()) {
		t.Fatalf("detay kümesi pinden kaydı: %d vaka, %d ek, %d dilim 8 (yuva tablosu %d)", len(detailCases), extra, ctx, len(slotToolCases()))
	}
	if n := len(all) - len(detailCases); n != 102 { // v0.10.2679: + trace-chain-app-stack-chain
		t.Fatalf("üst düzey küme %d, beklenen 102", n)
	}
	var conv, turns, real, abstain int
	for _, c := range cover {
		switch {
		case evalConvCase(c):
			conv++
			turns += len(c.Turns)
			switch c.file {
			case evalLoopFirstFile:
			case evalAbstainFile: // v0.10.2553
				abstain++
			default:
				t.Errorf("%s: döngü-önce / çekimserlik seti dışından konuşma (%s)", c.ID, c.file)
			}
		case c.real:
			real++
		default:
			t.Errorf("%s: beklenmeyen vaka", c.ID)
		}
	}
	// v0.10.2553 — + 10 çekimserlik konuşması (tek tur); 2027-01-01 — + veritabanı hatası vakası: 41 konuşma / 98 tur.
	if conv != 41 || abstain != 10 || turns != 98 || real != 27 || len(cover) != 68 {
		t.Fatalf("küme sayısı pinden kaydı: konuşma %d (çekimserlik %d) / tur %d, gerçek %d, toplam %d", conv, abstain, turns, real, len(cover))
	}
}

func TestEvalArgExpectFails(t *testing.T) {
	exp := []evalArgExpect{{Tools: []string{"query_logs"}, Args: map[string]string{"order": "oldest", "severity": "error"}}}
	call := func(name, args string) []evalLFCall { return []evalLFCall{{Name: name, Args: args}} }
	for _, tc := range []struct {
		name  string
		calls []evalLFCall
		lf    bool
		ok    bool
	}{
		{"tam", call("query_logs", `{"service":"kasa-api","order":"oldest","severity":"error"}`), false, true},
		{"harf ve boşluk", call("query_logs", `{"order":" Oldest","severity":"ERROR"}`), false, true},
		{"eksik argüman", call("query_logs", `{"order":"oldest"}`), false, false},
		{"yanlış değer", call("query_logs", `{"order":"newest","severity":"error"}`), false, false},
		{"başka araç", call("query_traces", `{"order":"oldest","severity":"error"}`), false, false},
		{"bozuk JSON", call("query_logs", `{"order":`), false, false},
		{"döngü-önce karşılığı aynı adla", call(mcptools.SearchLogsV2Name, `{"order":"oldest","severity":"error"}`), true, true},
		{"klasik yolda karşılık sayılmaz", call(mcptools.SearchLogsV2Name, `{"order":"oldest","severity":"error"}`), false, false},
		{"iki çağrıdan biri yeter", []evalLFCall{{Name: "query_logs", Args: `{}`}, {Name: "query_logs", Args: `{"order":"oldest","severity":"error"}`}}, false, true},
	} {
		fails := evalArgExpectFails(exp, tc.calls, tc.lf)
		if (len(fails) == 0) != tc.ok {
			t.Errorf("%s: fails=%v, tutmalı=%v", tc.name, fails, tc.ok)
		}
	}
	num := []evalArgExpect{{Tools: []string{"query_traces"}, Args: map[string]string{"http_status": "500"}}}
	if f := evalArgExpectFails(num, []evalLFCall{{Name: "query_traces", Args: `{"http_status":500}`}}, false); len(f) != 0 {
		t.Errorf("sayı olarak gelen http_status tutmalı: %v", f)
	}
	if f := evalArgExpectFails(num, nil, false); len(f) != 1 || !strings.Contains(f[0], "query_traces http_status=500") {
		t.Errorf("ihlal metni: %v", f)
	}
}

func TestEvalAgentToolScore(t *testing.T) {
	c := evalCase{Mode: evalModeAgent, Expect: evalExpect{
		ExpectedTools: []string{"query_traces"},
		ExpectArgs:    []evalArgExpect{{Tools: []string{"query_traces"}, Args: map[string]string{"http_status": "5xx"}}},
	}}
	step := func(name, args string, ok bool) chstore.CosreTool {
		return chstore.CosreTool{Name: name, Args: args, OK: ok}
	}
	b := func(sc *evalConvScore) (tool, args string) {
		f := func(p *bool) string {
			if p == nil {
				return "nil"
			}
			if *p {
				return "ok"
			}
			return "miss"
		}
		return f(sc.Tool), f(sc.Args)
	}
	for _, tc := range []struct {
		name       string
		o          evalAgentOutcome
		tool, args string
	}{
		{"araç ve argüman", evalAgentOutcome{Tools: []chstore.CosreTool{step("query_traces", `{"http_status":"5xx"}`, true)}}, "ok", "ok"},
		{"araç tuttu, argüman yok", evalAgentOutcome{Tools: []chstore.CosreTool{step("query_traces", `{}`, true)}}, "ok", "miss"},
		{"araç hata verdi, argüman doğru", evalAgentOutcome{Tools: []chstore.CosreTool{step("query_traces", `{"http_status":"5xx"}`, false)}}, "miss", "ok"},
		{"döngü-önce karşılığı", evalAgentOutcome{Route: loopFirstRoute, Tools: []chstore.CosreTool{step(mcptools.FindTracesName, `{"http_status":"5xx"}`, true)}}, "ok", "ok"},
		{"klasik yolda karşılık sayılmaz", evalAgentOutcome{Tools: []chstore.CosreTool{step(mcptools.FindTracesName, `{"http_status":"5xx"}`, true)}}, "miss", "miss"},
		{"çağrı yok", evalAgentOutcome{}, "miss", "miss"},
	} {
		tool, args := b(evalAgentToolScore(c, tc.o))
		if tool != tc.tool || args != tc.args {
			t.Errorf("%s: araç %s argüman %s, beklenen %s / %s", tc.name, tool, args, tc.tool, tc.args)
		}
	}
	if evalAgentToolScore(evalCase{Mode: evalModeAgent, Expect: evalExpect{RequireEvidence: true}}, evalAgentOutcome{}) != nil {
		t.Error("araç / argüman beklentisi olmayan vaka sayılmaz")
	}
	onlyTool := evalAgentToolScore(evalCase{Expect: evalExpect{AnyOfTools: []string{"query_logs", "query_traces"}}},
		evalAgentOutcome{Tools: []chstore.CosreTool{step("query_logs", `{}`, true)}})
	if tool, args := b(onlyTool); tool != "ok" || args != "nil" {
		t.Errorf("anyOfTools: %s / %s", tool, args)
	}
}

// Koşu özetinin sayımı ve satırdan geri okunması (summary JSON'u, yeni kolon yok).
func TestEvalPathScoreOf(t *testing.T) {
	yes, no := true, false
	cases := []evalCaseResult{
		{ID: "a", OK: true, LoopPath: evalPathLoopFirst, Mode: evalModeAgent, ToolScore: &evalConvScore{Tool: &yes, Args: &no}},
		{ID: "b", OK: false, LoopPath: evalPathLoopFirst, Mode: evalModeAgent, ToolScore: &evalConvScore{Tool: &no, Args: &no}},
		{ID: "c", OK: true, LoopPath: evalPathLegacy, Mode: evalModeAgent, ToolScore: &evalConvScore{Tool: &yes}},
		{ID: "d", OK: true, Mode: evalModeConversation, Turns: []evalConvTurnResult{
			{LoopPath: evalPathLoopFirst, Score: &evalConvScore{Tool: &yes, Args: &yes}},
			{LoopPath: evalPathLoopFirst, Score: &evalConvScore{Tool: &no}},
		}},
		{ID: "e", Skipped: true, LoopPath: evalPathLoopFirst, ToolScore: &evalConvScore{Tool: &yes}},
		{ID: "f", OK: true, Surface: "Problem"},
	}
	got := evalPathScoreOf(cases)
	want := evalPathScore{LoopFirstPass: 2, LoopFirstN: 3, ToolOK: 3, ToolN: 5, ArgsOK: 1, ArgsN: 3}
	if got == nil || *got != want {
		t.Fatalf("sayım %+v, beklenen %+v", got, want)
	}
	if evalPathScoreOf([]evalCaseResult{{ID: "x", OK: true, Surface: "Problem"}}) != nil {
		t.Fatal("ölçülen yokken nil")
	}
	job := &evalJob{row: chstore.EvalRun{ID: "ev-1", Status: evalStatusDone}, cases: cases}
	row := job.rowLocked(false)
	if sum := evalSummaryFromRow(row, time.Now(), false); sum.PathScore == nil || *sum.PathScore != want {
		t.Fatalf("satırdan okunan pathScore %+v", sum.PathScore)
	}
	b, _ := json.Marshal(want)
	if string(b) != `{"loopFirstPass":2,"loopFirstN":3,"toolOk":3,"toolN":5,"argsOk":1,"argsN":3}` {
		t.Fatalf("JSON biçimi (FE sözleşmesi): %s", b)
	}
}

func TestEvalDailyBudgetFor(t *testing.T) {
	single := []evalCase{{ID: "p", Surface: "Problem"}}
	if got := evalDailyBudgetFor(single); got != 30*time.Minute {
		t.Fatalf("ajansız plan: %s (operatör kararı 30 dk)", got)
	}
	cover, err := evalDailyCoverCases()
	if err != nil {
		t.Fatal(err)
	}
	if got := evalDailyBudgetFor(append(single, cover...)); got != evalRunDeadlineCap {
		t.Fatalf("varsayılan yol kümeleriyle tavan %s, beklenen elle koşunun tavanı %s", got, evalRunDeadlineCap)
	}
}

// Günlük koşu üç kümeyi gömülü kümenin ARDINA planlar; konuşma turları canlı
// döngü-önce ayarıyla (koşu zorlamasız) koşar.
func TestRunDailyEvalsetPlansCoverSets(t *testing.T) {
	h := newEvalHarness(t, false, evalTestCases())
	markEvalHarnessLocal(h, true)
	prevConv, prevSeed, prevCover := evalConversationLoader, evalRealSeedLoader, evalDailyCoverLoader
	t.Cleanup(func() {
		evalConversationLoader, evalRealSeedLoader, evalDailyCoverLoader = prevConv, prevSeed, prevCover
	})
	evalDailyCoverLoader = evalDailyCoverCases
	evalConversationLoader = func() ([]evalCase, error) {
		return []evalCase{
			{ID: "lf-1", Surface: "ChatConversation", Mode: evalModeConversation, file: evalLoopFirstFile},
			{ID: "fl-1", Surface: "ChatConversation", Mode: evalModeConversation, file: "fluency.json"},
		}, nil
	}
	evalRealSeedLoader = func() ([]evalCase, error) { return []evalCase{{ID: "real-1", Surface: "Problem", User: "x"}}, nil }
	var plan []evalCase
	var loopFirst bool
	prevRun := evalDailyPlanHook
	evalDailyPlanHook = func(j *evalJob) { plan, loopFirst = j.plan, j.loopFirst }
	t.Cleanup(func() { evalDailyPlanHook = prevRun })

	started, note, err := h.s.RunDailyEvalset(context.Background())
	if err != nil || !started {
		t.Fatalf("koşu başlamadı: %q %v", note, err)
	}
	var ids []string
	for _, c := range plan {
		ids = append(ids, c.ID)
	}
	if got := strings.Join(ids, ","); got != "p-ok,p-fail,i-ok,s-skip,lf-1,real-1" {
		t.Fatalf("plan sırası: %s", got)
	}
	if loopFirst {
		t.Fatal("günlük koşu döngü-önce kipini zorlamamalı (canlı ayar)")
	}
	if !plan[5].real {
		t.Fatal("tohum vakası gerçek soru işaretini taşımalı")
	}
}

// TestEvalDailyDryRunCalls — kuru koşu (sahte sağlayıcı): günlük koşunun
// gece model çağrısı önce (gömülü küme) / sonra (+ varsayılan yol kümeleri).
// Sahte model her çağrıya araçsız tek cevap verir: sayı ALT SINIRDIR (gerçek
// model araç çağırdıkça tur başına çağrı artar; tavan copilot_chat.go
// bütçesi). Hakem çağrısı sayılmaz: değerlendirme turu cosre_interactions'a
// yazmaz (chat_exchange.go chatEvalModeFrom dalı), gece hakemi
// (cosrelearn/grounding.go, günde 40) yalnız o tablodan örnekler.
// Uzun: yalnız COREMETRY_EVAL_DRYRUN=1 ile.
func TestEvalDailyDryRunCalls(t *testing.T) {
	if os.Getenv("COREMETRY_EVAL_DRYRUN") != "1" {
		t.Skip("COREMETRY_EVAL_DRYRUN=1 ile koşar")
	}
	all, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	var top []evalCase // v0.10.2532'nin gömülü kümesi (detay soruları yok)
	for _, c := range all {
		if c.Surface != evalDetailSurface {
			top = append(top, c)
		}
	}
	// Uydurma servis adları koşunun tek canlı hedefine bağlanır (prod'daki gibi;
	// testte katalog yok → sabit uydurma hedef).
	prevBind := evalBindTargetSeam
	evalBindTargetSeam = func(context.Context, *Server, []string) string { return "magaza-api" }
	t.Cleanup(func() { evalBindTargetSeam = prevBind })
	measure := func(withCover bool) (calls int, total, done uint32) {
		cases := top
		if withCover {
			cases = all
		}
		h, llm, _ := newAgentEvalHarness(t, func(int, map[string]any) map[string]any {
			return map[string]any{"content": "kasa-api son 1 saatte sağlıklı görünüyor."}
		}, cases)
		h.s.copilot.SetProfiles([]copilot.ModelProfile{{ID: "loc", Label: "Yerel", Provider: copilot.ProviderOpenAI,
			BaseURL: llm.srv.URL, Model: "yerel-model", LocalOnly: true}}, "loc", nil)
		h.s.meUsers.put("system", &chstore.User{ID: "system", Email: "system@example.test"}, time.Now())
		prev := evalDailyCoverLoader
		evalDailyCoverLoader = func() ([]evalCase, error) { return nil, nil }
		if withCover {
			evalDailyCoverLoader = evalDailyCoverCases
		}
		defer func() { evalDailyCoverLoader = prev }()
		started, note, err := h.s.RunDailyEvalset(context.Background())
		if err != nil || !started {
			t.Fatalf("koşu başlamadı: %q %v", note, err)
		}
		runs, _ := h.store.ListEvalRuns(context.Background(), 1)
		llm.mu.Lock()
		defer llm.mu.Unlock()
		t.Logf("koşu %s: %s pass=%d fail=%d skipped=%d %s", runs[0].ID, runs[0].Status, runs[0].Pass, runs[0].Fail, runs[0].Skipped, runs[0].Error)
		skips := map[string]int{}
		full, _ := h.store.GetEvalRun(context.Background(), runs[0].ID)
		for _, c := range evalCasesFromRow(*full) {
			if c.Skipped {
				r := c.SkipReason
				if len(r) > 60 {
					r = r[:60]
				}
				skips[r]++
			}
		}
		t.Logf("atlanan: %v · pathScore %+v", skips, evalSummaryFromRow(*full, time.Now(), false).PathScore)
		return len(llm.bodies), runs[0].Total, runs[0].Done
	}
	bc, bt, bd := measure(false)
	ac, at, ad := measure(true)
	t.Logf("kuru koşu model çağrısı: önce %d (vaka %d/%d) · sonra %d (vaka %d/%d) · ek %d", bc, bd, bt, ac, ad, at, ac-bc)
	// Araçsız sahte modelde ek yük tur başına bir çağrı: 86 konuşma turu + 27 + 64;
	// v0.10.2553 + 10 çekimserlik turu.
	if at != bt+131 || ac-bc != 187 {
		t.Fatalf("+131 vaka ve +187 çağrı bekleniyordu: vaka %d→%d, çağrı %d→%d", bt, at, bc, ac)
	}
}
