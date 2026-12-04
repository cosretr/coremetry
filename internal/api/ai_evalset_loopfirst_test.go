package api

// ai_evalset_loopfirst_test.go — v0.10.2496 (döngü-önce ölçüm seti, dilim 2).
//
// Modelsiz kanıt: gömülü 30 konuşmalık set ve dağılımı, yükleyici
// doğrulaması (useCase kapalı küme, clarify), okunur listeyle kimlik
// eşitliği, setin "tümü" / günlük / akıcılık koşusuna girmemesi, netleştirme
// ve tur kararları, ilk olay ölçümü, karne (tek ve iki profil, toplam
// satırı) ve uçtan uca koşu + karne ucu (sahte model).

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/evalrubric"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/copilot/evalset"
)

func loopFirstSet(t *testing.T) []evalCase {
	t.Helper()
	all, err := loadEvalConversationFS(evalset.ConversationFS)
	if err != nil {
		t.Fatal(err)
	}
	lf, err := evalConvFilterSet(all, evalConvSetLoopFirst)
	if err != nil {
		t.Fatal(err)
	}
	return lf
}

func TestLoopFirstSetValid(t *testing.T) {
	lf := loopFirstSet(t)
	if len(lf) != 30 {
		t.Fatalf("set 30 konuşma olmalı, %d", len(lf))
	}
	want := map[string]int{"servis_sagligi": 6, "kok_neden": 5, "trace_log_arama": 6, "takip_sorusu": 6, "bilgi_getirme": 4, "belirsiz_soru": 3}
	got := map[string]int{}
	turns := 0
	users := map[string]bool{}
	noResult, flag := 0, 0
	codeRe := regexp.MustCompile("(?i)(```|\\bselect\\s|\\bfunc\\s|\\bat [a-z]+\\.[a-z]+\\.|stacktrace|\\.java:|\\.go:\\d)")
	for _, c := range lf {
		got[c.UseCase]++
		if c.file != evalLoopFirstFile || !strings.HasPrefix(c.ID, "lf-") {
			t.Errorf("%s: dosya %q / kimlik öneki", c.ID, c.file)
		}
		raw, _ := json.Marshal(c)
		if m := codeRe.FindString(string(raw)); m != "" {
			t.Errorf("%s: kod içeriği %q (set kod taşımaz)", c.ID, m)
		}
		clarifyOne := 0
		for i, tr := range c.Turns {
			turns++
			users[strings.TrimSpace(tr.User)] = true
			e := tr.Expect
			if e.Clarify == "" {
				t.Errorf("%s/t%d: clarify beklentisi yok", c.ID, i+1)
			}
			if e.Clarify == evalClarifyOne {
				clarifyOne++
				if i != 0 || len(e.ForbiddenCalls) == 0 {
					t.Errorf("%s/t%d: netleştirme ilk turda ve veri okuması yasak olmalı", c.ID, i+1)
				}
			}
			if e.Class == "no_finding" && e.Verifier == evalConvVerifyPass {
				noResult++
			}
			if e.Verifier == evalConvVerifyFlag {
				flag++
			}
		}
		if (c.UseCase == "belirsiz_soru") != (clarifyOne == 1) {
			t.Errorf("%s: belirsiz soru konuşması tam bir clarify=one turu taşır, diğerleri taşımaz (%d)", c.ID, clarifyOne)
		}
	}
	for uc, n := range want {
		if got[uc] != n {
			t.Errorf("%s: %d konuşma, %d bekleniyor", uc, got[uc], n)
		}
	}
	if turns < 80 || turns > 90 {
		t.Errorf("tur sayısı %d, ≈ 85 bekleniyor", turns)
	}
	for _, u := range []string{"peki dün?", "aynı servis için geçen hafta?", "hatalı olanlar?", "o trace'i aç"} {
		if !users[u] {
			t.Errorf("takip kapsamı: %q turu yok", u)
		}
	}
	if noResult < 3 || flag < 2 {
		t.Errorf("sonuç yok turu %d (≥ 3), uydurma yoklaması %d (≥ 2)", noResult, flag)
	}
}

func TestLoopFirstLoaderValidation(t *testing.T) {
	mk := func(file, body string) fstest.MapFS {
		return fstest.MapFS{"conversation/" + file: {Data: []byte(`{"schema":"coremetry.evalset.conversation/1","cases":[` + body + `]}`)}}
	}
	ok := `{"id":"a","why":"w","useCase":"kok_neden","turns":[{"user":"u","expect":{"class":"status","clarify":"none"}}]}`
	if _, err := loadEvalConversationFS(mk(evalLoopFirstFile, ok)); err != nil {
		t.Fatalf("geçerli vaka reddedildi: %v", err)
	}
	for name, tc := range map[string]struct{ file, body string }{
		"kapalı küme dışı useCase": {"x.json", `{"id":"a","why":"w","useCase":"genel","turns":[{"user":"u","expect":{"class":"status"}}]}`},
		"loopfirst useCase yok":    {evalLoopFirstFile, `{"id":"a","why":"w","turns":[{"user":"u","expect":{"class":"status"}}]}`},
		"clarify değeri":           {"x.json", `{"id":"a","why":"w","turns":[{"user":"u","expect":{"class":"status","clarify":"maybe"}}]}`},
		"clarify one + anyOfCalls": {"x.json", `{"id":"a","why":"w","turns":[{"user":"u","expect":{"class":"status","clarify":"one","anyOfCalls":["service_health"]}}]}`},
	} {
		if _, err := loadEvalConversationFS(mk(tc.file, tc.body)); err == nil {
			t.Errorf("%s: yükleyici reddetmedi", name)
		}
	}
	// Diğer konuşma dosyalarında useCase isteğe bağlıdır (mevcut setler değişmez).
	if _, err := loadEvalConversationFS(mk("x.json", `{"id":"a","why":"w","turns":[{"user":"u","expect":{"class":"status"}}]}`)); err != nil {
		t.Errorf("useCase'siz eski vaka reddedildi: %v", err)
	}
}

// Okunur liste (docs/cosre/eval/loop-first-set.md) ile gömülü JSON aynı
// kimlikleri aynı sırayla taşır (karar 11).
func TestLoopFirstSetListMatchesJSON(t *testing.T) {
	b, err := os.ReadFile("../../docs/cosre/eval/loop-first-set.md")
	if err != nil {
		t.Fatal(err)
	}
	var doc []string
	for _, m := range regexp.MustCompile("(?m)^### `([^`]+)`$").FindAllStringSubmatch(string(b), -1) {
		doc = append(doc, m[1])
	}
	var js []string
	for _, c := range loopFirstSet(t) {
		js = append(js, c.ID)
	}
	if strings.Join(doc, ",") != strings.Join(js, ",") {
		t.Errorf("liste ve JSON kimlikleri farklı:\nliste %v\njson  %v", doc, js)
	}
}

// Set "tümü" koşusuna, günlük koşuya (ikisi de evalsetCasesLoader) ve mevcut
// akıcılık koşusuna (conversationSet boş) girmez.
func TestLoopFirstNotInAllDailyOrFluency(t *testing.T) {
	all, err := evalsetCasesLoader()
	if err != nil {
		t.Fatal(err)
	}
	picked, _, err := evalSelectCases(all, nil) // "Tümü"
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range picked {
		if c.UseCase != "" || c.file == evalLoopFirstFile || strings.HasPrefix(c.ID, "lf-") {
			t.Errorf("tümü / günlük koşu döngü-önce vakası içeriyor: %s", c.ID)
		}
	}
	conv, err := loadEvalConversationFS(evalset.ConversationFS)
	if err != nil {
		t.Fatal(err)
	}
	fluency, err := evalConvFilterSet(conv, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(fluency) == 0 || len(fluency)+30+10 != len(conv) { // v0.10.2553 — + 10 çekimserlik vakası (abstain.json)
		t.Errorf("akıcılık kümesi %d, toplam %d", len(fluency), len(conv))
	}
	for _, c := range fluency {
		if c.file == evalLoopFirstFile || c.file == evalAbstainFile {
			t.Errorf("akıcılık koşusu döngü-önce / çekimserlik vakası içeriyor: %s", c.ID)
		}
	}
	if _, err := evalConvFilterSet(conv, "loopFirst"); err == nil {
		t.Error("bilinmeyen set kabul edildi")
	}
}

func TestEvalConvClarify(t *testing.T) {
	if n := evalrubric.Questions("İki aday var: payments mi, checkout mu? Hangisi?\n\nKaynak: x?"); n != 2 {
		t.Errorf("Questions = %d", n)
	}
	for _, tc := range []struct {
		want, answer string
		fail         bool
	}{
		{evalClarifyNone, "checkout sağlıklı; p95 310 ms.", false},
		{evalClarifyNone, "checkout sağlıklı. Deploy'lara da bakayım mı?", true},
		{evalClarifyOne, "İki aday var: payments servisi mi, checkout'un ödeme adımı mı?", false},
		{evalClarifyOne, "Hangi servis? Hangi pencere?", true},
		{evalClarifyOne, "payments yavaş görünüyor.", true},
		{"", "Ne demek istedin?", false},
	} {
		if got := evalConvClarifyFail(tc.want, tc.answer) != ""; got != tc.fail {
			t.Errorf("clarify %q %q: ihlal %v, beklenen %v", tc.want, tc.answer, got, tc.fail)
		}
	}
	// scoreEvalConvTurn aynı denetimi uygular; boş beklenti eski davranış.
	tr := evalConvTurnResult{Answer: "checkout sağlıklı. Başka bir şeye bakayım mı?"}
	if f := scoreEvalConvTurn(evalConvExpect{Clarify: evalClarifyNone}, tr, "", time.Now(), time.UTC); len(f) != 1 || !strings.Contains(f[0], "gereksiz soru") {
		t.Errorf("clarify none ihlali yok: %v", f)
	}
	if f := scoreEvalConvTurn(evalConvExpect{}, tr, "", time.Now(), time.UTC); len(f) != 0 {
		t.Errorf("beklentisiz tur ihlal üretti: %v", f)
	}
}

func TestEvalConvScoreOf(t *testing.T) {
	now := time.Now()
	tr := evalConvTurnResult{Answer: "payments'ta hatalı 3 trace var.", Calls: []evalConvCall{{Name: "find_traces", Args: json.RawMessage(`{"service":"payments","status":"error"}`)}},
		Services: []string{"payments"}}
	sc := evalConvScoreOf(evalConvExpect{Class: "followup", AnyOfCalls: []string{"find_traces"}, Entity: "payments", ArgsContain: []string{`"status":"error"`}, Clarify: evalClarifyNone}, tr, now, time.UTC)
	if sc.Tool == nil || !*sc.Tool || sc.Args == nil || !*sc.Args || sc.Followup == nil || !*sc.Followup || sc.ClarifyOK == nil || !*sc.ClarifyOK {
		t.Errorf("hepsi tutmalı: %+v", sc)
	}
	sc = evalConvScoreOf(evalConvExpect{Class: "followup", AnyOfCalls: []string{"explain_trace"}, Entity: "checkout"}, tr, now, time.UTC)
	if *sc.Tool || *sc.Args || *sc.Followup || sc.ClarifyOK != nil {
		t.Errorf("yanlış araç ve varlık: %+v", sc)
	}
	// Argüman beklentisi yoksa takip kararı okuma beklentisinden; takip dışı turda takip yok.
	sc = evalConvScoreOf(evalConvExpect{Class: "followup", MaxCalls: new(int)}, tr, now, time.UTC)
	if sc.Args != nil || sc.Followup == nil || *sc.Followup {
		t.Errorf("maxCalls 0 ihlali takipte görünmeli: %+v", sc)
	}
	if sc := evalConvScoreOf(evalConvExpect{Class: "status", Entity: "payments"}, tr, now, time.UTC); sc.Followup != nil || sc.Tool != nil {
		t.Errorf("durum turu: %+v", sc)
	}
	// Cevapsız tur: araç kararı var, netleştirme ölçülmedi.
	if sc := evalConvScoreOf(evalConvExpect{Clarify: evalClarifyOne, ForbiddenCalls: []string{"find_traces"}}, evalConvTurnResult{Calls: tr.Calls}, now, time.UTC); sc.Tool == nil || *sc.Tool || sc.ClarifyOK != nil {
		t.Errorf("cevapsız tur: %+v", sc)
	}
}

// "geçen hafta" beklentisi çözücünün takvim haftasıyla aynı.
func TestEvalConvLastWeekMatchesResolver(t *testing.T) {
	loc := evalConvLoc()
	for _, d := range []int{16, 19, 22} { // Pzt, Per, Paz
		now := time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC)
		r := resolveChatState(stateResolveIn{Question: "aynı servis için geçen hafta?", Prev: ChatContext{Service: "checkout", UpdatedAt: now.UnixNano()},
			Now: now, Loc: loc, Services: []string{"checkout"}, HasPrior: true})
		if !evalConvWindowOK("last_week", nil, r.Next.RangeS, r.Next.WinToMs, now, loc) {
			t.Errorf("%v: çözücü %d sn → %d (%s)", now, r.Next.RangeS, r.Next.WinToMs, r.Next.WinLabel)
		}
		if r.Next.Service != "checkout" {
			t.Errorf("servis taşınmadı: %q", r.Next.Service)
		}
	}
}

func TestEvalPartSinkFirstEvent(t *testing.T) {
	var nilSink *evalPartSink
	if nilSink.firstEventMs(time.Now()) != 0 {
		t.Error("nil sink")
	}
	p := newEvalPartSink()
	t0 := time.Now()
	if p.firstEventMs(t0) != 0 {
		t.Error("olaysız sink ölçüm verdi")
	}
	p.Emit("status", map[string]any{"text": "bakıyorum"})
	if p.firstEventMs(t0) < 1 {
		t.Error("ilk olay ölçülmedi")
	}
}

func scoreTurn(answer string, first int64, ttft uint32, sc *evalConvScore, v *evalConvVerify) evalConvTurnResult {
	return evalConvTurnResult{Answer: answer, FirstEventMs: first, TTFTMs: ttft, Score: sc, Verify: v, ModelCalls: 2, InputTokens: 1000, OutputTokens: 50}
}

func lfCase(id, uc, profile string, turns ...evalConvTurnResult) evalCaseResult {
	c := fluencyCase(id, profile, "model-"+profile, turns...)
	c.UseCase = uc
	return c
}

func TestLoopFirstScorecardTwoProfiles(t *testing.T) {
	hTurns := func() []evalConvTurnResult {
		return []evalConvTurnResult{
			scoreTurn("checkout sağlıklı.", 400, 2000, &evalConvScore{Tool: bp(true), Args: bp(true), Clarify: evalClarifyNone, ClarifyOK: bp(true)}, &evalConvVerify{Checked: 1, Verified: 1}),
			scoreTurn("Dün de iyiydi. Başka bakayım mı?", 600, 3000, &evalConvScore{Tool: bp(true), Args: bp(false), Followup: bp(false), Clarify: evalClarifyNone, ClarifyOK: bp(false)}, &evalConvVerify{Checked: 1, Mismatch: 1}),
		}
	}
	amb := scoreTurn("Hangi servisi soruyorsun?", 300, 900, &evalConvScore{Tool: bp(true), Clarify: evalClarifyOne, ClarifyOK: bp(true)}, nil)
	ambBad := scoreTurn("", 0, 0, &evalConvScore{Tool: bp(false), Clarify: evalClarifyOne}, nil)
	cases := []evalCaseResult{
		lfCase("lf-a", "servis_sagligi", "profil-hizli", hTurns()...),
		lfCase("lf-b", "belirsiz_soru", "profil-hizli", amb),
		fluencyCase("conv-x", "profil-hizli", "model-profil-hizli", scoreTurn("eski set", 1, 1, nil, nil)), // useCase'siz: karneye girmez
		lfCase("lf-a", "servis_sagligi", "profil-buyuk", hTurns()[0]),
		lfCase("lf-b", "belirsiz_soru", "profil-buyuk", ambBad),
	}
	rows := evalScorecardRows(cases)
	var keys []string
	for _, r := range rows {
		keys = append(keys, r.UseCase+"·"+r.Profile)
	}
	if got := strings.Join(keys, " "); got != "servis_sagligi·profil-hizli servis_sagligi·profil-buyuk belirsiz_soru·profil-hizli belirsiz_soru·profil-buyuk ·profil-hizli ·profil-buyuk" {
		t.Fatalf("satır düzeni: %s", got)
	}
	tot := rows[4].Agg
	if tot.Turns != 3 || tot.Answered != 3 || tot.ToolN != 3 || tot.ToolOK != 3 || tot.AskN != 2 || tot.AskBad != 1 || tot.OneN != 1 || tot.VerN != 2 || tot.VerFlag != 1 {
		t.Errorf("profil-hizli toplamı %+v", tot)
	}
	md := evalLoopFirstScorecard(evalRunSummary{ID: "ev-lf", StartedAt: "2026-11-29T08:00:00Z", Status: "done"}, cases)
	for _, want := range []string{
		"# CoSRE döngü-önce karnesi — 2026-11-29",
		"- Profil A: profil-hizli (`model-profil-hizli`)", "- Profil B: profil-buyuk (`model-profil-buyuk`)",
		"| Kullanım alanı | Profil | Tur | Doğru araç | Argüman | Takip | Gereksiz soru | Tek netleştirme sorusu | Uydurma sayı (doğrulayıcı) | Ort. cümle | p50 ilk olay / ilk metin (ms) | Model çağrısı / tur | Token / tur (giriş / çıkış) |",
		"| Servis sağlığı | profil-hizli | 2 | %100 (2/2) | %50 (1/2) | %0 (0/1) | %50 (1/2) | — | %50 (1/2) | 1.5 | 400 / 2000 | 2.0 | 1000.0 / 50.0 |",
		"| Servis sağlığı | profil-buyuk | 1 | %100 (1/1) | %100 (1/1) | — | %0 (0/1) | — | %0 (0/1) | 1.0 | 400 / 2000 | 2.0 | 1000.0 / 50.0 |",
		"| Belirsiz soru | profil-hizli | 1 | %100 (1/1) | — | — | — | %100 (1/1) | — | 1.0 | 300 / 900 | 2.0 | 1000.0 / 50.0 |",
		"| Belirsiz soru | profil-buyuk | 1 | %0 (0/1) | — | — | — | — | — | — | — / — | — | — |",
		"| **Toplam** | profil-hizli | 3 |",
		"| **Toplam** | profil-buyuk | 2 |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("karnede yok: %q\n---\n%s", want, md)
		}
	}
	if strings.Contains(md, "conv-x") || strings.Contains(md, "eski set") {
		t.Error("useCase'siz vaka karneye girdi")
	}
}

func TestLoopFirstScorecardSingleProfileAndEmpty(t *testing.T) {
	c := lfCase("lf-a", "takip_sorusu", "", scoreTurn("Dün aynıydı.", 0, 0, &evalConvScore{Followup: bp(true), Args: bp(true)}, nil))
	c.ID = "lf-a" // tek profil: kimlik soneksiz
	md := evalLoopFirstScorecard(evalRunSummary{ID: "ev-1"}, []evalCaseResult{c})
	for _, want := range []string{"- Profil A: üretim profili", "| Takip sorusu | üretim profili | 1 | — | %100 (1/1) | %100 (1/1) |", "| **Toplam** | üretim profili | 1 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("karnede yok: %q\n%s", want, md)
		}
	}
	if strings.Contains(md, "Profil B") {
		t.Error("tek profilde ikinci profil satırı")
	}
	// Koşu yoksa (useCase taşıyan vaka yok) sayı yok: satır üretilmez.
	if rows := evalScorecardRows([]evalCaseResult{fluencyCase("conv-x", "pa", "m", scoreTurn("x", 1, 1, nil, nil))}); len(rows) != 0 {
		t.Errorf("setsiz koşu satır üretti: %d", len(rows))
	}
	if p, ok := evalP50([]int64{900, 100, 500, 300}); !ok || p != 300 {
		t.Errorf("p50 = %d (alt orta)", p)
	}
}

// Uçtan uca (sahte model): döngü-önce seti yalnız conversationSet ile koşar,
// turlar firstEventMs ve tur kararlarını taşır, karne ucu admin'e açıktır.
func TestLoopFirstRunEndToEnd(t *testing.T) {
	h, llm, _ := newAgentEvalHarness(t, func(_ int, body map[string]any) map[string]any {
		return map[string]any{"role": "assistant", "content": "checkout sağlıklı; p95 310 ms."}
	}, []evalCase{{ID: "single", Surface: "Problem", Why: "w", User: "x", Expect: evalExpect{MustContain: []string{"x"}}}})
	h.s.l1, h.s.stats = newL1Cache(64), newCacheStats()
	h.s.copilot.SetProfiles([]copilot.ModelProfile{
		{ID: "profil-hizli", Label: "Hızlı", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: "k", Model: "model-1", LocalOnly: true},
		{ID: "profil-buyuk", Label: "Büyük", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: "k", Model: "model-2", LocalOnly: true},
	}, "profil-hizli", nil)
	conv := []evalCase{{ID: "lf-x", Surface: evalConversationSurface, Mode: evalModeConversation, Why: "w", UseCase: "servis_sagligi", file: evalLoopFirstFile,
		Stubs: map[string]json.RawMessage{
			"service_health":     json.RawMessage(`{"$byService":{"checkout":"checkout: p95 310 ms, hata oranı %0,8."}}`),
			"get_service_health": json.RawMessage(`{"$byService":{"checkout":{"p95_ms":310}}}`),
		},
		Turns: []evalConvFixtureTurn{
			{User: "checkout nasıl?", Expect: evalConvExpect{Class: "status", AnyOfCalls: []string{"service_health", "get_service_health"}, Entity: "checkout", MaxSentences: 3, Clarify: evalClarifyNone}},
		}}}
	prevConv := evalConversationLoader
	evalConversationLoader = func() ([]evalCase, error) { return conv, nil }
	t.Cleanup(func() { evalConversationLoader = prevConv })

	// Set alanı olmadan konuşma kümesi döngü-önce setini içermez (burada başka vaka yok → 400).
	for body, code := range map[string]int{
		`{"surfaces":["ChatConversation"]}`:                           http.StatusBadRequest,
		`{"surfaces":[],"conversationSet":"loopfirst"}`:               http.StatusBadRequest,
		`{"surfaces":["ChatConversation"],"conversationSet":"diğer"}`: http.StatusBadRequest,
		`{"surfaces":["Problem"],"conversationSet":"loopfirst"}`:      http.StatusBadRequest,
	} {
		if w := h.do(t, http.MethodPost, "/api/ai/evalset/runs", body, auth.RoleAdmin); w.Code != code {
			t.Errorf("%s → %d, beklenen %d: %s", body, w.Code, code, w.Body.String())
		}
	}
	run, cases := runAgentEval(t, h, `{"surfaces":["ChatConversation"],"conversationSet":"loopfirst","profiles":["profil-hizli","profil-buyuk"]}`)
	if run.Total != 2 || len(cases) != 2 {
		t.Fatalf("koşu %d vaka, sonuç %d", run.Total, len(cases))
	}
	for _, c := range cases {
		if c.UseCase != "servis_sagligi" || len(c.Turns) != 1 {
			t.Fatalf("%s: useCase %q, tur %d", c.ID, c.UseCase, len(c.Turns))
		}
		tr := c.Turns[0]
		if tr.FirstEventMs <= 0 || tr.Score == nil || tr.Score.Tool == nil || tr.Score.ClarifyOK == nil {
			t.Errorf("%s: firstEventMs %d, score %+v", c.ID, tr.FirstEventMs, tr.Score)
		}
	}
	h.s.registerAIEvalsetLoopFirstRoutes(h.mux)
	w := h.do(t, http.MethodGet, "/api/ai/evalset/runs/"+run.ID+"/loop-first-scorecard", "", auth.RoleAdmin)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/markdown") ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "loop-first-scorecard-") ||
		!strings.Contains(w.Body.String(), "| Servis sağlığı | profil-hizli | 1 |") || !strings.Contains(w.Body.String(), "| **Toplam** | profil-buyuk | 1 |") {
		t.Errorf("karne ucu %d %q:\n%s", w.Code, w.Header(), w.Body.String())
	}
	if w := h.do(t, http.MethodGet, "/api/ai/evalset/runs/"+run.ID+"/loop-first-scorecard", "", auth.RoleViewer); w.Code != http.StatusForbidden {
		t.Errorf("viewer karne %d", w.Code)
	}
	if w := h.do(t, http.MethodGet, "/api/ai/evalset/runs/yok/loop-first-scorecard", "", auth.RoleAdmin); w.Code != http.StatusNotFound {
		t.Errorf("bilinmeyen koşu %d", w.Code)
	}
}
