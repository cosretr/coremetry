package api

// replay dilim 1 — adım 3: başarısız turun yeniden koşusu. Saf parçalar
// (istek sınırları, profil sırası + yerel kapı, gerekçe → geçme kuralı,
// kayıplı bayrağı, kayıtlı çağrılar, özet) tablo testli; uç yerel olmayan
// profilde koşu açmadan reddeder.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
)

func TestReplayRequestBounds(t *testing.T) {
	many := make([]string, replayTurnsMax+1)
	for i := range many {
		many[i] = "x" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	for _, c := range []struct {
		name    string
		ids     []string
		repeats int
		wantIDs []string
		wantRep int
		wantErr string
	}{
		{"varsayılan tekrar 3", []string{"a"}, 0, []string{"a"}, 3, ""},
		{"tekrar 1", []string{"a"}, 1, []string{"a"}, 1, ""},
		{"tekrar 4 red", []string{"a"}, 4, nil, 0, "repeats"},
		{"negatif tekrar red", []string{"a"}, -1, nil, 0, "repeats"},
		{"boşlar atılır, tekil", []string{" a ", "", "b", "a"}, 2, []string{"a", "b"}, 2, ""},
		{"boş liste red", []string{"", " "}, 1, nil, 0, "exchangeIds"},
		{"tavan aşımı red", many, 1, nil, 0, "en çok"},
		{"uzun kimlik red", []string{strings.Repeat("z", aiFeedbackMaxIDLen+1)}, 1, nil, 0, "uzun"},
	} {
		ids, rep, err := replayNormRequest(c.ids, c.repeats)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: hata %v (beklenen %q)", c.name, err, c.wantErr)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(ids, c.wantIDs) || rep != c.wantRep {
			t.Errorf("%s: %v %d %v", c.name, ids, rep, err)
		}
	}
}

func TestReplayProfilesAndLocalGate(t *testing.T) {
	local := func(id string) copilot.ModelProfile {
		return copilot.ModelProfile{ID: id, Provider: copilot.ProviderOpenAI, BaseURL: "http://10.0.0.5:8000/v1", LocalOnly: true}
	}
	cloud := func(id string) copilot.ModelProfile {
		return copilot.ModelProfile{ID: id, Provider: copilot.ProviderAnthropic}
	}
	for _, c := range []struct {
		name     string
		profiles []copilot.ModelProfile
		def      string
		want     []string
		nonLocal []string
	}{
		{"varsayılan önce, diğerleri sırayla", []copilot.ModelProfile{local("b"), local("a"), local("c")}, "a", []string{"a", "b", "c"}, nil},
		{"varsayılan yoksa sıra aynen", []copilot.ModelProfile{local("b"), local("a")}, "gone", []string{"b", "a"}, nil},
		{"tek bulut profil, hiç ulaşılmasa da red", []copilot.ModelProfile{local("a"), cloud("z")}, "a", []string{"a", "z"}, []string{"z"}},
		{"profil yok", nil, "", nil, []string{"(profil kümesi boş)"}},
	} {
		got := replayProfileOrder(c.profiles, c.def)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: sıra %v", c.name, got)
		}
		if bad := replayNonLocalProfiles(c.profiles, c.def); !reflect.DeepEqual(bad, c.nonLocal) {
			t.Errorf("%s: yerel olmayan %v (beklenen %v)", c.name, bad, c.nonLocal)
		}
	}
}

func TestReplayGradableReasons(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want []string
	}{
		{[]string{cosrelearn.FailReask}, nil},
		{[]string{cosrelearn.FailReask, cosrelearn.FailComplaint}, nil},
		{[]string{cosrelearn.FailReask, cosrelearn.FailRoundCap}, []string{cosrelearn.FailRoundCap}},
		{[]string{cosrelearn.FailToolError, cosrelearn.FailTimeout, cosrelearn.FailRoundCap, cosrelearn.FailCtxOverflow,
			cosrelearn.FailVerifyMismatch, cosrelearn.FailProviderError, cosrelearn.FailError, cosrelearn.FailEmpty,
			cosrelearn.FailClarifyOnly, cosrelearn.FailTruncated, cosrelearn.FailEmptyTurn, cosrelearn.FailDeadline},
			[]string{cosrelearn.FailToolError, cosrelearn.FailTimeout, cosrelearn.FailRoundCap, cosrelearn.FailCtxOverflow,
				cosrelearn.FailVerifyMismatch, cosrelearn.FailProviderError, cosrelearn.FailError, cosrelearn.FailEmpty,
				cosrelearn.FailClarifyOnly, cosrelearn.FailTruncated, cosrelearn.FailEmptyTurn, cosrelearn.FailDeadline}},
	} {
		if got := replayGradable(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v → %v (beklenen %v)", c.in, got, c.want)
		}
	}
	// Her gerekçe ya derecelendirilebilir ya da açıkça derecelendirilemez:
	// yeni bir kod eklenirse bu test kırılır (sessizce "geçti" sayılmasın).
	for _, r := range cosrelearn.FailReasons {
		if replayGradable([]string{r}) == nil && r != cosrelearn.FailReask && r != cosrelearn.FailComplaint {
			t.Errorf("%s ne derecelendirilebilir ne de bilinçli dışarıda", r)
		}
	}
}

// Gözlenen gerekçeler canlı dedektörle aynı kuraldan: tur satırı
// (TurnFailReasons) + loop_stop künyesi + doğrulayıcı uyuşmazlığı.
func TestReplayObservedReasons(t *testing.T) {
	loopStop := func(stop string) string {
		return cosrelearn.LoopStopDetail(cosrelearn.LoopShape{Stop: stop})
	}
	for _, c := range []struct {
		name     string
		o        evalAgentOutcome
		mismatch int
		want     []string
	}{
		{"temiz", evalAgentOutcome{Status: "ok", Answer: "cevap", Tier: "loop"}, 0, nil},
		{"araç hatası", evalAgentOutcome{Status: "ok", Answer: "x", Tools: []chstore.CosreTool{{Name: "a", Error: "boom"}}}, 0, []string{cosrelearn.FailToolError}},
		{"atlanan araç hata değil", evalAgentOutcome{Status: "ok", Answer: "x", Tools: []chstore.CosreTool{{Name: "a", Error: "skipped"}}}, 0, nil},
		{"araç zaman aşımı", evalAgentOutcome{Status: "ok", Answer: "x", Tools: []chstore.CosreTool{{Name: "a", Error: "context deadline exceeded"}}}, 0, []string{cosrelearn.FailTimeout}},
		{"bağlam taşması", evalAgentOutcome{Status: "error", ErrMsg: "maximum context length exceeded"}, 0, []string{cosrelearn.FailCtxOverflow}},
		{"sağlayıcı", evalAgentOutcome{Status: "error", ErrMsg: "openai status 503"}, 0, []string{cosrelearn.FailProviderError}},
		{"genel hata", evalAgentOutcome{Status: "error", ErrMsg: "boom", Answer: "x"}, 0, []string{cosrelearn.FailError}},
		{"boş cevap", evalAgentOutcome{Status: "ok"}, 0, []string{cosrelearn.FailEmpty}},
		{"netleştirme", evalAgentOutcome{Status: "ok", Answer: "hangisi?", Tier: "clarify"}, 0, []string{cosrelearn.FailClarifyOnly}},
		{"tur tavanı", evalAgentOutcome{Status: "ok", Answer: "x", LoopStop: loopStop("round_cap")}, 0, []string{cosrelearn.FailRoundCap}},
		{"kesik", evalAgentOutcome{Status: "ok", Answer: "x", LoopStop: loopStop("truncated")}, 0, []string{cosrelearn.FailTruncated}},
		{"metinsiz", evalAgentOutcome{Status: "ok", Answer: "x", LoopStop: loopStop("empty")}, 0, []string{cosrelearn.FailEmptyTurn}},
		{"süre tavanı", evalAgentOutcome{Status: "ok", Answer: "x", LoopStop: loopStop("deadline")}, 0, []string{cosrelearn.FailDeadline}},
		{"doğrulayıcı", evalAgentOutcome{Status: "ok", Answer: "x"}, 2, []string{cosrelearn.FailVerifyMismatch}},
	} {
		if got := replayObservedReasons(c.o, c.mismatch); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v (beklenen %v)", c.name, got, c.want)
		}
	}
}

func TestReplayVerdict(t *testing.T) {
	for _, c := range []struct {
		name               string
		gradable, observed []string
		want               string
		recurred           []string
	}{
		{"tekrar etmedi", []string{"round_cap"}, nil, replayPass, nil},
		{"başka gerekçe geçmeyi bozmaz", []string{"round_cap"}, []string{"tool_error"}, replayPass, nil},
		{"tekrar etti", []string{"round_cap", "tool_error"}, []string{"tool_error"}, replayFail, []string{"tool_error"}},
		{"derecelendirilemez", nil, []string{"tool_error"}, replayNotGradable, nil},
	} {
		v, rec := replayVerdictOf(c.gradable, c.observed)
		if v != c.want || !reflect.DeepEqual(rec, c.recurred) {
			t.Errorf("%s: %s %v", c.name, v, rec)
		}
	}
}

func TestReplayLossy(t *testing.T) {
	long := strings.Repeat("x", 5000)
	for _, c := range []struct {
		name  string
		tools []chstore.CosreTool
		want  bool
	}{
		{"tam kayıt", []chstore.CosreTool{{OK: true, Output: "abc", Bytes: 3}}, false},
		{"eski 4 KiB önizleme", []chstore.CosreTool{{OK: true, Output: long[:4096], Bytes: 20000}}, true},
		{"model de kırpılmış gördü", []chstore.CosreTool{{OK: true, Output: long + "\n\n" + sprintfTruncNote(5000, 15000), Bytes: 20000}}, false},
		{"yeni tavanda kırpılmış", []chstore.CosreTool{{OK: true, Output: strings.Repeat("x", cosreToolOutputMax), Bytes: 90000}}, false},
		{"hatalı araç sayılmaz", []chstore.CosreTool{{OK: false, Error: "boom", Bytes: 9000}}, false},
		{"atlanan sayılmaz", []chstore.CosreTool{{OK: false, Error: "skipped", Bytes: 9000}}, false},
		{"bytes bilinmiyor", []chstore.CosreTool{{OK: true, Output: "abc"}}, false},
	} {
		if got := replayLossy(c.tools); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestReplayRecordedCalls(t *testing.T) {
	got := replayRecordedCalls([]chstore.CosreTool{
		{Name: "a", Args: `{"s":"x"}`, OK: true, Output: `{"r":1}`},
		{Name: "b", Args: `{}`, OK: false, Error: "skipped"},
		{Name: "c", Args: ``, OK: false, Error: "timeout"},
	})
	want := []evalRecordedCall{
		{Name: "a", Args: json.RawMessage(`{"s":"x"}`), Result: `{"r":1}`},
		{Name: "c", Err: "timeout"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if got := replayRecordedCalls(nil); got == nil {
		t.Fatal("araçsız tur da kayıt modunda koşar (boş, nil değil)")
	}
}

func TestReplayHistoryOf(t *testing.T) {
	t0 := time.Unix(1000, 0)
	target := chstore.CosreInteraction{ExchangeID: "t", ConversationID: "c", Turn: 3, CreatedAt: t0, Question: "şimdi?"}
	rows := []chstore.CosreInteraction{
		{ExchangeID: "late", ConversationID: "c", Turn: 4, CreatedAt: t0.Add(time.Minute), Question: "sonra", Answer: "x"},
		{ExchangeID: "p2", ConversationID: "c", Turn: 2, CreatedAt: t0.Add(-time.Minute), Question: "ikinci", Answer: ""},
		{ExchangeID: "p1", ConversationID: "c", Turn: 1, CreatedAt: t0.Add(-2 * time.Minute), Question: "ilk", Answer: "bir"},
		{ExchangeID: "o", ConversationID: "other", Turn: 1, CreatedAt: t0.Add(-time.Minute), Question: "yabancı", Answer: "y"},
		target,
	}
	got := replayHistoryOf(target, rows)
	want := []copilot.ChatMessage{{Role: "user", Text: "ilk"}, {Role: "assistant", Text: "bir"}, {Role: "user", Text: "ikinci"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if h := replayHistoryOf(chstore.CosreInteraction{ExchangeID: "solo"}, rows); len(h) != 0 {
		t.Fatalf("konuşmasız tur geçmişsiz: %+v", h)
	}
}

func TestReplaySummaryOf(t *testing.T) {
	mk := func(id, profile, verdict string, lossy bool, calls, miss int) evalCaseResult {
		return evalCaseResult{ID: id, ProfileID: profile, Replay: &evalReplayCase{ExchangeID: strings.Split(id, "#")[0], Verdict: verdict, Lossy: lossy, Calls: calls, Divergences: miss}}
	}
	cases := []evalCaseResult{
		mk("t1#1", "a", replayPass, false, 2, 0),
		mk("t1#2", "a", replayFail, false, 2, 1),
		mk("t2#1", "a", replayNotGradable, true, 1, 1),
		mk("t1#1", "b", replayPass, false, 3, 0),
		{ID: "other"}, // replay dışı vaka sayılmaz
	}
	s := evalReplaySummaryOf(cases)
	if s == nil || s.Pass != 2 || s.Fail != 1 || s.NotGradable != 1 || s.Lossy != 1 || s.Calls != 8 || s.Divergences != 2 {
		t.Fatalf("özet: %+v", s)
	}
	if s.DivergenceRate != 0.25 {
		t.Fatalf("ayrışma oranı %v", s.DivergenceRate)
	}
	if len(s.Turns) != 3 || s.Turns[0].ExchangeID != "t1" || s.Turns[0].Profile != "a" || s.Turns[0].Verdict != replayFail ||
		s.Turns[0].Runs != 2 || s.Turns[0].Pass != 1 || s.Turns[2].Profile != "b" || s.Turns[2].Verdict != replayPass || !s.Turns[1].Lossy {
		t.Fatalf("tur satırları: %+v", s.Turns)
	}
	if evalReplaySummaryOf([]evalCaseResult{{ID: "x"}}) != nil {
		t.Fatal("replay vakası yoksa özet nil")
	}
}

// Uç: yerel olmayan profil varken koşu AÇILMAZ (satır yok, modele istek yok),
// gerekçe profil adlarını söyler; istek sınırları 400.
func TestFailedTurnReplayRefusesNonLocal(t *testing.T) {
	h := newEvalHarness(t, false, nil)
	mux := http.NewServeMux()
	h.s.registerFailedTurnRoutes(mux)
	prev := replayStoreFor
	replayStoreFor = func(*Server) replayStore { return &fakeReplayStore{} }
	t.Cleanup(func() { replayStoreFor = prev })
	do := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/ai/failed-turns/replay", strings.NewReader(body))
		req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{UserID: "u1", Email: "a@x", Role: auth.RoleAdmin}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	w := do(`{"exchangeIds":["t1"]}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "big") || !strings.Contains(w.Body.String(), "small") {
		t.Fatalf("yerel olmayan profil: %d %s", w.Code, w.Body.String())
	}
	if n := len(h.store.savesCopy()); n != 0 || h.big.hits.Load()+h.small.hits.Load() != 0 {
		t.Fatalf("reddedilen koşu iz bıraktı: satır=%d istek=%d", n, h.big.hits.Load()+h.small.hits.Load())
	}
	markEvalHarnessLocal(h, true)
	if w := do(`{"exchangeIds":["t1"],"repeats":9}`); w.Code != http.StatusBadRequest {
		t.Fatalf("tekrar sınırı: %d", w.Code)
	}
	if w := do(`{"exchangeIds":[]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("boş liste: %d", w.Code)
	}
	if w := do(`{"exchangeIds":["missing"]}`); w.Code != http.StatusNotFound {
		t.Fatalf("bulunamayan tur: %d %s", w.Code, w.Body.String())
	}
	if n := len(h.store.savesCopy()); n != 0 {
		t.Fatalf("koşmayan istek %d satır yazdı", n)
	}
	// Admin olmayan: 403 (rol kapısı kayıt satırında).
	req := httptest.NewRequest(http.MethodPost, "/api/ai/failed-turns/replay", strings.NewReader(`{"exchangeIds":["t1"]}`))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{UserID: "u2", Role: auth.RoleEditor}))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("editor: %d", w.Code)
	}
}

type fakeReplayStore struct {
	turns []chstore.CosreInteraction
	pool  []chstore.CosreInteraction // replay dilim 2 — gürültü havuzu
}

func (f *fakeReplayStore) CosreReplayNoisePool(context.Context, time.Time, time.Time, int) ([]chstore.CosreInteraction, error) {
	return f.pool, nil
}

func (f *fakeReplayStore) CosreReplayTurns(_ context.Context, ids []string, _, _ time.Time) ([]chstore.CosreInteraction, error) {
	var out []chstore.CosreInteraction
	for _, r := range f.turns {
		for _, id := range ids {
			if r.ExchangeID == id {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

func (f *fakeReplayStore) CosreReplayConversations(context.Context, []string, time.Time, time.Time) ([]chstore.CosreInteraction, error) {
	return f.turns, nil
}

func (f *fakeReplayStore) ListCosreSignals(context.Context, time.Time, time.Time) ([]chstore.CosreSignal, error) {
	return nil, nil
}

// Uçtan uca: kayıtlı hatalı tur iki yerel profilde yeniden koşar; araç canlı
// koşucuya değil kayda gider, kaydı olmayan çağrı ayrışma sayılır, önceki tur
// geçmişte, gerekçe (error) tekrar etmez → iki koşu da geçer; koşu ai_eval_runs'a
// "replay" setiyle yazılır, audit satırı düşer.
func TestFailedTurnReplayEndToEnd(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	h, llm, ft := newAgentEvalHarness(t, func(n int, body map[string]any) map[string]any {
		raw, _ := json.Marshal(body["messages"])
		if !strings.Contains(string(raw), `"tool"`) && !strings.Contains(string(raw), "tool_call_id") {
			return toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`}, [2]string{"list_services", `{}`})
		}
		return answerMsg("checkout p95 1830 ms; dünden yüksek.")
	}, nil)
	h.s.l1, h.s.stats = newL1Cache(64), newCacheStats()
	h.s.copilot.SetProfiles([]copilot.ModelProfile{
		{ID: "pa", Label: "A", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: "k", Model: "model-a", LocalOnly: true},
		{ID: "pb", Label: "B", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: "k", Model: "model-b", LocalOnly: true},
	}, "pb", nil)
	h.s.registerFailedTurnRoutes(h.mux)
	t0 := time.Now().Add(-time.Hour)
	st := &fakeReplayStore{turns: []chstore.CosreInteraction{
		{ExchangeID: "p0", ConversationID: "c1", Turn: 1, CreatedAt: t0.Add(-time.Minute), Status: "ok", Question: "önceki soru", Answer: "önceki cevap"},
		{ExchangeID: "t1", ConversationID: "c1", Turn: 2, CreatedAt: t0, Status: "error", ErrorMsg: "boom", Question: "Dünle kıyasla?",
			Env: "uat", RangeS: 3600,
			// Üretimde kayıtlı argüman ekran kapsamı enjekte edilmiş hâlidir (step çipinin cargs'ı).
			Tools: []chstore.CosreTool{{Name: "compare_periods", Args: `{"service":"checkout","env":"uat","range_s":3600}`, OK: true, Output: `{"p95_ms":1830}`, Bytes: 15}}},
	}}
	prev := replayStoreFor
	replayStoreFor = func(*Server) replayStore { return st }
	t.Cleanup(func() { replayStoreFor = prev })
	drainAudit(h.s)

	w := h.do(t, http.MethodPost, "/api/ai/failed-turns/replay", `{"exchangeIds":["t1","nope"],"repeats":1}`, auth.RoleAdmin)
	if w.Code != http.StatusAccepted {
		t.Fatalf("başlat %d: %s", w.Code, w.Body.String())
	}
	resp := decodeEval[struct {
		Run     evalRunSummary
		Missing []string
	}](t, w)
	if len(resp.Missing) != 1 || resp.Missing[0] != "nope" || resp.Run.Total != 2 {
		t.Fatalf("cevap: %+v", resp)
	}
	waitEvalIdle(t)
	w = h.do(t, http.MethodGet, "/api/ai/evalset/runs/"+resp.Run.ID, "", auth.RoleAdmin)
	det := decodeEval[struct {
		Run   evalRunSummary
		Cases []evalCaseResult
	}](t, w)
	run := det.Run
	if run.Status != evalStatusDone || len(run.Surfaces) != 1 || run.Surfaces[0] != replaySurface || run.Pass != 2 {
		t.Fatalf("koşu: %+v", run)
	}
	rs := run.Replay
	if rs == nil || rs.Pass != 2 || rs.Fail != 0 || rs.NotGradable != 0 || rs.Calls != 4 || rs.Divergences != 2 || rs.DivergenceRate != 0.5 {
		t.Fatalf("replay özeti: %+v calls=%s", rs, func() string { b, _ := json.Marshal(det.Cases[0].Turns[0].Calls); return string(b) }())
	}
	if len(rs.Turns) != 2 || rs.Turns[0].Profile != "pb" || rs.Turns[1].Profile != "pa" || rs.Turns[0].ExchangeID != "t1" {
		t.Fatalf("varsayılan profil önce: %+v", rs.Turns)
	}
	for _, c := range det.Cases {
		if c.Replay == nil || c.Replay.Verdict != replayPass || !reflect.DeepEqual(c.Replay.Gradable, []string{cosrelearn.FailError}) {
			t.Fatalf("vaka: %+v", c.Replay)
		}
	}
	ft.mu.Lock()
	live := len(ft.calls)
	ft.mu.Unlock()
	if live != 0 {
		t.Fatalf("replay canlı araç koşucusuna gitti: %d", live)
	}
	sawHist, sawRecorded := false, false
	llm.mu.Lock()
	for _, body := range llm.bodies {
		raw, _ := json.Marshal(body["messages"])
		sawHist = sawHist || (strings.Contains(string(raw), "önceki soru") && strings.Contains(string(raw), "önceki cevap"))
		sawRecorded = sawRecorded || strings.Contains(string(raw), "1830")
	}
	llm.mu.Unlock()
	if !sawHist || !sawRecorded {
		t.Fatalf("geçmiş=%v kayıtlı sonuç modele gitti=%v", sawHist, sawRecorded)
	}
	found := false
	for _, e := range drainAudit(h.s) {
		if e.Action == "ai.failed_turns.replay" && strings.Contains(e.Details, "turns=1") && strings.Contains(e.Details, "profiles=pb,pa") {
			found = true
		}
	}
	if !found {
		t.Fatal("replay audit satırı yok")
	}
}
