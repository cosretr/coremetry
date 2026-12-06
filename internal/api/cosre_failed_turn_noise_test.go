package api

// replay dilim 2 (v0.10.2581) — gürültü üretecinin saf parçaları ve uçtan
// uca gürültülü kol. Spec kararı 3: gürültü başka turların GERÇEK kayıtlı
// sonuçlarından, sabit tohumla; elle yazılmış satır yok.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// noisePoolRows — n başka tur; her biri iki araç (biri hedefle aynı ad).
func noisePoolRows(n int) []chstore.CosreInteraction {
	var rows []chstore.CosreInteraction
	for i := 0; i < n; i++ {
		rows = append(rows, chstore.CosreInteraction{ExchangeID: fmt.Sprintf("o%02d", i), ConversationID: fmt.Sprintf("oc%02d", i),
			Tools: []chstore.CosreTool{
				{Name: "compare_periods", OK: true, Output: fmt.Sprintf(`{"service":"svc-%02d","p95_ms":%d}`, i, 100+i)},
				{Name: "list_services", OK: true, Output: fmt.Sprintf(`{"services":["svc-%02d"]}`, i)},
			}})
	}
	return rows
}

func TestReplayNoisePoolOf(t *testing.T) {
	rows := []chstore.CosreInteraction{
		{ExchangeID: "b", Tools: []chstore.CosreTool{{Name: "x", OK: true, Output: "B1"}, {Name: "y", OK: false, Error: "boom"}, {Name: "z", OK: true, Output: "  "}}},
		{ExchangeID: "a", Tools: []chstore.CosreTool{{Name: "x", OK: true, Output: "A1"}, {Name: "y", OK: true, Output: "A2"}}},
		{ExchangeID: "b", Tools: []chstore.CosreTool{{Name: "x", OK: true, Output: "B1"}}}, // aynı satır ikinci kez
		{ExchangeID: "", Tools: []chstore.CosreTool{{Name: "x", OK: true, Output: "anon"}}},
	}
	got := replayNoisePoolOf(rows)
	var res []string
	for _, it := range got {
		res = append(res, it.ExchangeID+":"+it.Result)
	}
	if want := []string{"a:A1", "a:A2", "b:B1"}; !reflect.DeepEqual(res, want) {
		t.Fatalf("havuz %v, beklenen %v", res, want)
	}
	// Okuma sırası değişse de havuz aynı.
	rev := []chstore.CosreInteraction{rows[1], rows[0]}
	if !reflect.DeepEqual(replayNoisePoolOf(rev), got) {
		t.Fatal("havuz okuma sırasına bağlı olmamalı")
	}
}

func TestReplayNoiseSeedOf(t *testing.T) {
	for _, tc := range []struct {
		in      int64
		want    int64
		wantErr bool
	}{{0, replayNoiseSeedDefault, false}, {7, 7, false}, {-1, 0, true}} {
		got, err := replayNoiseSeedOf(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("seed %d → %d %v", tc.in, got, err)
		}
	}
}

func TestReplayNoiseCompose(t *testing.T) {
	got := string(replayNoiseCompose(`{"a": 1}`, []string{"düz metin", `[2]`}))
	if got != `[{"a":1},"düz metin",[2]]` {
		t.Fatalf("birleşim: %s", got)
	}
	if !json.Valid([]byte(got)) {
		t.Fatal("geçerli JSON olmalı")
	}
}

func TestReplayNoiseFor(t *testing.T) {
	target := chstore.CosreInteraction{ExchangeID: "t1", ConversationID: "c1"}
	calls := []evalRecordedCall{
		{Name: "compare_periods", Args: json.RawMessage(`{"service":"checkout"}`), Result: `{"p95_ms":1830}`},
		{Name: "get_logs", Err: "zaman aşımı"},
		{Name: "list_services", Result: `{"services":["checkout"]}`},
		{Name: "search_traces", Result: `{"traces":[]}`},
		{Name: "compare_periods", Result: `{"p95_ms":1700}`},
	}
	orig := append([]evalRecordedCall{}, calls...)
	rows := noisePoolRows(12)
	// Hedef turun kendisi ve aynı konuşmanın turu havuzda: asla seçilmemeli.
	rows = append(rows,
		chstore.CosreInteraction{ExchangeID: "t1", ConversationID: "c1", Tools: []chstore.CosreTool{{Name: "compare_periods", OK: true, Output: `{"self":true}`}}},
		chstore.CosreInteraction{ExchangeID: "t0", ConversationID: "c1", Tools: []chstore.CosreTool{{Name: "compare_periods", OK: true, Output: `{"sameconv":true}`}}},
	)
	pool := replayNoisePoolOf(rows)
	origin := map[string]string{} // sonuç → tur
	for _, it := range pool {
		origin[it.Result] = it.ExchangeID
	}

	a, na := replayNoiseFor(target, calls, pool, 42, 1)
	b, nb := replayNoiseFor(target, calls, pool, 42, 1)
	if !reflect.DeepEqual(a, b) || na != nb {
		t.Fatal("aynı tohum aynı gürültüyü vermeli")
	}
	if !reflect.DeepEqual(calls, orig) {
		t.Fatal("girdi değişmemeli")
	}
	if na == 0 || na > replayNoisePerTurn {
		t.Fatalf("parça sayısı %d (1..%d)", na, replayNoisePerTurn)
	}
	differs := false
	for seed := int64(1); seed <= 5 && !differs; seed++ {
		c, _ := replayNoiseFor(target, calls, pool, 42+seed, 1)
		differs = !reflect.DeepEqual(a, c)
	}
	if !differs {
		t.Fatal("farklı tohum farklı gürültü seçebilmeli")
	}
	if r2, _ := replayNoiseFor(target, calls, pool, 42, 2); reflect.DeepEqual(a, r2) {
		t.Fatal("tekrar no akışa girmeli")
	}

	total, seen := 0, map[string]bool{}
	for i, c := range a {
		if c.Name != calls[i].Name || c.Result != calls[i].Result || c.Err != calls[i].Err || string(c.Args) != string(calls[i].Args) {
			t.Fatalf("kayıtlı çağrı değişti: %+v", c)
		}
		if c.Err != "" && len(c.Noise) > 0 {
			t.Fatal("hatalı çağrı gürültü taşımaz")
		}
		if len(c.Noise) > replayNoisePerCall {
			t.Fatalf("çağrı başına tavan: %d", len(c.Noise))
		}
		if n := utf8.RuneCount(replayNoiseCompose(c.Result, c.Noise)); n > replayNoiseBudgetRunes {
			t.Fatalf("boy tavanı aşıldı: %d", n)
		}
		for _, n := range c.Noise {
			src, ok := origin[n]
			if !ok {
				t.Fatalf("havuzda olmayan (elle yazılmış) parça: %q", n)
			}
			if src == "t1" || src == "t0" {
				t.Fatalf("hedef tur ya da aynı konuşma seçildi: %s", src)
			}
			if seen[n] {
				t.Fatalf("aynı parça iki kez: %q", n)
			}
			seen[n] = true
			total++
		}
	}
	if total != na {
		t.Fatalf("sayı %d, dönen %d", total, na)
	}
	// Aynı araç önce: havuzda yeterli compare_periods var, ilk çağrının gürültüsü hep o araçtan.
	for _, n := range a[0].Noise {
		if !strings.Contains(n, `"p95_ms"`) {
			t.Fatalf("aynı araç tercih edilmeli: %q", n)
		}
	}
}

// Boy sınırı: tavana dayanmış kayıtlı sonuç gürültüsüz; büyük parça sığmazsa
// atlanır (kırpılmaz), küçük parça seçilir.
func TestReplayNoiseForSizeBounds(t *testing.T) {
	big := strings.Repeat("ş", replayNoiseBudgetRunes-10)
	pool := replayNoisePoolOf([]chstore.CosreInteraction{
		{ExchangeID: "o1", Tools: []chstore.CosreTool{{Name: "x", OK: true, Output: strings.Repeat("a", replayNoiseBudgetRunes/2)}}},
		{ExchangeID: "o2", Tools: []chstore.CosreTool{{Name: "x", OK: true, Output: `{"k":1}`}}},
	})
	target := chstore.CosreInteraction{ExchangeID: "t"}
	full, n := replayNoiseFor(target, []evalRecordedCall{{Name: "x", Result: big}}, pool, 1, 1)
	if n != 0 || len(full[0].Noise) != 0 {
		t.Fatalf("tavandaki sonuç gürültü almamalı: %v", full[0].Noise)
	}
	mid := strings.Repeat("b", replayNoiseBudgetRunes/2+10)
	got, n := replayNoiseFor(target, []evalRecordedCall{{Name: "x", Result: mid}}, pool, 1, 1)
	if n != 1 || !reflect.DeepEqual(got[0].Noise, []string{`{"k":1}`}) {
		t.Fatalf("sığan küçük parça seçilmeli, büyük atlanmalı: %v", got[0].Noise)
	}
	if empty, n := replayNoiseFor(target, []evalRecordedCall{{Name: "x", Result: "r"}}, nil, 1, 1); n != 0 || len(empty[0].Noise) != 0 {
		t.Fatal("boş havuz gürültü vermez")
	}
}

// Kayıt kümesi gürültülü çağrıyı [kayıt, gürültü...] olarak döner ve sayar.
func TestRecordedSetServesNoise(t *testing.T) {
	set := newEvalRecordedSet([]evalRecordedCall{{Name: "x", Result: `{"r":1}`, Noise: []string{`{"o":2}`}}, {Name: "y", Result: "düz"}})
	c, ok := set.take("x", nil)
	if !ok {
		t.Fatal("eşleşmeli")
	}
	res, err := evalReplayResult(c)
	if err != nil || string(res.(json.RawMessage)) != `[{"r":1},{"o":2}]` {
		t.Fatalf("gürültülü sonuç: %v %v", res, err)
	}
	c2, _ := set.take("y", nil)
	if res, _ := evalReplayResult(c2); res != "düz" {
		t.Fatalf("gürültüsüz sonuç aynen: %v", res)
	}
	if set.noiseServed() != 1 {
		t.Fatalf("sayılan gürültü %d", set.noiseServed())
	}
}

func TestReplaySummaryNoiseArm(t *testing.T) {
	mk := func(id, verdict string, noisy bool, calls, miss, noise int) evalCaseResult {
		return evalCaseResult{ID: id, ProfileID: "a", Replay: &evalReplayCase{ExchangeID: "t1", Verdict: verdict, Calls: calls, Divergences: miss,
			Noisy: noisy, Seed: map[bool]int64{true: 9}[noisy], Noise: noise}}
	}
	s := evalReplaySummaryOf([]evalCaseResult{
		mk("t1#1", replayPass, false, 2, 0, 0),
		mk("t1#2", replayPass, false, 2, 0, 0),
		mk("t1#1~noise", replayPass, true, 2, 0, 2),
		mk("t1#2~noise", replayFail, true, 4, 1, 3),
	})
	if s.Pass != 2 || s.Fail != 0 || s.Calls != 4 || s.Divergences != 0 {
		t.Fatalf("gürültüsüz kol: %+v", s)
	}
	n := s.Noise
	if n == nil || n.Seed != 9 || n.Pass != 1 || n.Fail != 1 || n.Calls != 6 || n.Divergences != 1 || n.Noise != 5 || n.DivergenceRate != 1.0/6 {
		t.Fatalf("gürültülü kol: %+v", n)
	}
	if len(s.Turns) != 1 || s.Turns[0].Verdict != replayPass || s.Turns[0].Runs != 2 || s.Turns[0].Noise == nil ||
		s.Turns[0].Noise.Verdict != replayFail || s.Turns[0].Noise.Runs != 2 || s.Turns[0].Noise.Noise != 5 {
		t.Fatalf("tur satırı: %+v / %+v", s.Turns, s.Turns[0].Noise)
	}
	if clean := evalReplaySummaryOf([]evalCaseResult{mk("t1#1", replayPass, false, 1, 0, 0)}); clean.Noise != nil || clean.Turns[0].Noise != nil {
		t.Fatal("gürültüsüz koşuda gürültü kolu yok")
	}
}

// Uçtan uca: noise=true her turu iki kolda koşar; gürültülü kolda model
// BAŞKA turun kayıtlı sonucunu görür, gürültüsüz kolda görmez; tohum özete
// ve audit'e yazılır.
func TestFailedTurnReplayNoiseEndToEnd(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	h, llm, _ := newAgentEvalHarness(t, func(n int, body map[string]any) map[string]any {
		raw, _ := json.Marshal(body["messages"])
		if !strings.Contains(string(raw), `"tool"`) && !strings.Contains(string(raw), "tool_call_id") {
			return toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
		}
		return answerMsg("checkout p95 1830 ms.")
	}, nil)
	h.s.l1, h.s.stats = newL1Cache(64), newCacheStats()
	h.s.copilot.SetProfiles([]copilot.ModelProfile{
		{ID: "pa", Label: "A", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: "k", Model: "model-a", LocalOnly: true},
	}, "pa", nil)
	h.s.registerFailedTurnRoutes(h.mux)
	t0 := time.Now().Add(-time.Hour)
	st := &fakeReplayStore{
		turns: []chstore.CosreInteraction{{ExchangeID: "t1", ConversationID: "c1", Turn: 1, CreatedAt: t0, Status: "error", ErrorMsg: "boom",
			Question: "Dünle kıyasla?", Tools: []chstore.CosreTool{{Name: "compare_periods", Args: `{"service":"checkout"}`, OK: true, Output: `{"p95_ms":1830}`, Bytes: 15}}}},
		pool: []chstore.CosreInteraction{
			{ExchangeID: "o1", ConversationID: "oc1", Tools: []chstore.CosreTool{{Name: "compare_periods", OK: true, Output: `{"service":"svc-other","p95_ms":4242}`}}},
		},
	}
	prev := replayStoreFor
	replayStoreFor = func(*Server) replayStore { return st }
	t.Cleanup(func() { replayStoreFor = prev })
	drainAudit(h.s)

	w := h.do(t, http.MethodPost, "/api/ai/failed-turns/replay", `{"exchangeIds":["t1"],"repeats":1,"noise":true}`, auth.RoleAdmin)
	if w.Code != http.StatusAccepted {
		t.Fatalf("başlat %d: %s", w.Code, w.Body.String())
	}
	resp := decodeEval[struct {
		Run   evalRunSummary
		Noise struct{ Seed, Pool, Planned int64 }
	}](t, w)
	if resp.Run.Total != 2 || resp.Noise.Seed != replayNoiseSeedDefault || resp.Noise.Pool != 1 || resp.Noise.Planned != 1 {
		t.Fatalf("cevap: %+v", resp)
	}
	waitEvalIdle(t)
	w = h.do(t, http.MethodGet, "/api/ai/evalset/runs/"+resp.Run.ID, "", auth.RoleAdmin)
	det := decodeEval[struct {
		Run   evalRunSummary
		Cases []evalCaseResult
	}](t, w)
	rs := det.Run.Replay
	if rs == nil || rs.Pass != 1 || rs.Noise == nil || rs.Noise.Pass != 1 || rs.Noise.Seed != replayNoiseSeedDefault || rs.Noise.Noise != 1 || rs.Noise.Divergences != 0 {
		t.Fatalf("özet: %+v noise=%+v", rs, rs.Noise)
	}
	if len(rs.Turns) != 1 || rs.Turns[0].Noise == nil || rs.Turns[0].Noise.Verdict != replayPass {
		t.Fatalf("tur satırı: %+v", rs.Turns)
	}
	sawNoise := 0
	llm.mu.Lock()
	for _, body := range llm.bodies {
		raw, _ := json.Marshal(body["messages"])
		if strings.Contains(string(raw), "4242") {
			sawNoise++
		}
	}
	llm.mu.Unlock()
	if sawNoise == 0 {
		t.Fatal("gürültülü kolda başka turun sonucu modele gitmeli")
	}
	found := false
	for _, e := range drainAudit(h.s) {
		if e.Action == "ai.failed_turns.replay" && strings.Contains(e.Details, fmt.Sprintf("noise=on seed=%d pool=1 planned=1", replayNoiseSeedDefault)) {
			found = true
		}
	}
	if !found {
		t.Fatal("audit tohumu taşımalı")
	}
	if w := h.do(t, http.MethodPost, "/api/ai/failed-turns/replay", `{"exchangeIds":["t1"],"noise":true,"seed":-3}`, auth.RoleAdmin); w.Code != http.StatusBadRequest {
		t.Fatalf("negatif tohum: %d", w.Code)
	}
}
