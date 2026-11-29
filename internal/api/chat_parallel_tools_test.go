package api

// chat_parallel_tools_test.go — v0.10.2493 (cosre-convergence-audit C6).
// Sözleşme: ayar kapalıyken istek ve olay akışı bugünküyle bayt-aynı; açıkken
// çok çağrılı turda aynı baytlar ve aynı olay sırası, daha kısa duvar süresi;
// eşzamanlılık ≤ parallelToolsMax; tur içi aynı çağrının ikinci kopyası
// yürütülmez; panik ve iptal bugünkü yerden yükselir. -race ile koşar.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestParallelPlan(t *testing.T) {
	ok := func(k string) parallelCand { return parallelCand{Key: k, Eligible: true} }
	cases := []struct {
		name string
		in   []parallelCand
		want []int
	}{
		{"boş", nil, nil},
		{"tek çağrı sıralı", []parallelCand{ok("a")}, nil},
		{"iki uygun", []parallelCand{ok("a"), ok("b")}, []int{0, 1}},
		{"bir uygunsuz → tur sıralı", []parallelCand{ok("a"), {Key: "b"}, ok("c")}, nil},
		{"tur içi kopya ön-yürütülmez", []parallelCand{ok("a"), ok("b"), ok("a")}, []int{0, 1}},
		{"kopya düşünce tek kalırsa sıralı", []parallelCand{ok("a"), ok("a")}, nil},
		{"kayıt ve tekrar atlanır", []parallelCand{ok("a"), {Key: "b", Eligible: true, Served: true}, {Key: "c", Eligible: true, Repeated: true}, ok("d")}, []int{0, 3}},
	}
	for _, c := range cases {
		if got := parallelPlan(c.in); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParallelToolEligible(t *testing.T) {
	schemas := map[string]map[string]any{"get_service_health": {}, "set_context": {}, "get_context": {}, "add_problem_note": {},
		mcptools.SourceCodeToolName: {}, mcptools.PivotFromTraceName: {}, mcptools.ReadStoredResultToolName: {}}
	ext := map[string]bool{"wiki_ext": true}
	gated := map[string]bool{"add_problem_note": true}
	for name, want := range map[string]bool{
		"get_service_health": true, "set_context": false, "get_context": false, "add_problem_note": false,
		mcptools.SourceCodeToolName: false, mcptools.PivotFromTraceName: false, "wiki_ext": false, "uydurma": false,
		mcptools.ReadStoredResultToolName: false, // v0.10.2493 — C5 deposu sıralı döngüde yazılır
	} {
		if got := parallelToolEligible(name, schemas, ext, gated); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// ── birim: Executor üstünden ön-yürütme ───────────────────────────────────

func parallelUnit(t *testing.T, handlers map[string]mcp.ToolHandler) (*parallelTools, *agenttools.Executor) {
	t.Helper()
	byName := map[string]mcp.ToolHandler{}
	schemas := map[string]map[string]any{}
	for n, h := range handlers {
		byName[n], schemas[n] = h, map[string]any{"type": "object"}
	}
	p := newParallelTools(true, byName, schemas, nil, nil)
	return p, agenttools.NewExecutor(byName, nil, agenttools.Hooks{})
}

func callsOf(pairs ...string) []copilot.ToolCall {
	var out []copilot.ToolCall
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, copilot.ToolCall{ID: fmt.Sprintf("c%d", i/2), Name: pairs[i], Input: json.RawMessage(pairs[i+1])})
	}
	return out
}

func identityArgs(tc copilot.ToolCall) (json.RawMessage, mcptools.ScopeApplied) {
	return tc.Input, mcptools.ScopeApplied{}
}

// unitCall — döngünün yürütme satırlarının aynısı (withFuture → Call → realDuration).
func unitCall(pt *parallelTurn, ctx context.Context, exec *agenttools.Executor, k int, name string, cargs json.RawMessage) agenttools.Outcome {
	return pt.realDuration(k, exec.Call(pt.withFuture(ctx, k), name, cargs))
}

func TestParallelTurnPanicSurfacesAtCall(t *testing.T) {
	p, exec := parallelUnit(t, map[string]mcp.ToolHandler{
		"a": func(context.Context, json.RawMessage) (any, error) { panic("boom") },
		"b": func(context.Context, json.RawMessage) (any, error) { return "ok", nil },
	})
	run := callsOf("a", `{}`, "b", `{}`)
	pt := p.start(context.Background(), parallelTurnIn{Run: run, ArgsOf: identityArgs, Exec: exec})
	if pt == nil {
		t.Fatal("iki uygun çağrı → eşzamanlı tur beklenir")
	}
	defer pt.close()
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Fatalf("panik Call'dan yükselmeli, recover=%v", r)
			}
		}()
		unitCall(pt, context.Background(), exec, 0, "a", run[0].Input)
	}()
	if oc := unitCall(pt, context.Background(), exec, 1, "b", run[1].Input); !oc.Executed || oc.Content != `"ok"` {
		t.Fatalf("kardeş çağrı etkilenmemeli: %+v", oc)
	}
}

func TestParallelTurnCancelAndSiblingFailure(t *testing.T) {
	block := make(chan struct{})
	p, exec := parallelUnit(t, map[string]mcp.ToolHandler{
		"fail": func(context.Context, json.RawMessage) (any, error) { return nil, errors.New("kırık") },
		"slow": func(ctx context.Context, _ json.RawMessage) (any, error) {
			select {
			case <-block:
				return "geç", nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	run := callsOf("fail", `{}`, "slow", `{}`)
	pt := p.start(ctx, parallelTurnIn{Run: run, ArgsOf: identityArgs, Exec: exec})
	if oc := unitCall(pt, ctx, exec, 0, "fail", run[0].Input); oc.Kind != agenttools.KindError {
		t.Fatalf("hata sonucu: %+v", oc)
	}
	cancel() // alışveriş iptali: kalan çağrı bugünkü gibi handler'a ulaşmadan cancelled
	if oc := unitCall(pt, ctx, exec, 1, "slow", run[1].Input); oc.Kind != agenttools.KindCancelled || oc.Executed {
		t.Fatalf("iptal: %+v", oc)
	}
	pt.close() // iptal edilen handler beklenir; goroutine taşmaz
	close(block)
}

func TestParallelTurnMismatchedArgsRunSynchronously(t *testing.T) {
	var mu sync.Mutex
	got := map[string]int{}
	h := func(_ context.Context, raw json.RawMessage) (any, error) {
		mu.Lock()
		got[string(raw)]++
		mu.Unlock()
		return string(raw), nil
	}
	p, exec := parallelUnit(t, map[string]mcp.ToolHandler{"a": h, "b": h})
	run := callsOf("a", `{"x":1}`, "b", `{"x":2}`)
	pt := p.start(context.Background(), parallelTurnIn{Run: run, ArgsOf: identityArgs, Exec: exec})
	// Executor handler'a başka baytla ulaşırsa ön sonuç kullanılmaz, handler o baytla koşar.
	if oc := unitCall(pt, context.Background(), exec, 0, "a", json.RawMessage(`{"x":9}`)); oc.Content != `"{\"x\":9}"` {
		t.Fatalf("eşleşmeyen argüman: %+v", oc)
	}
	pt.close()
	if got[`{"x":9}`] != 1 {
		t.Fatalf("eşzamanlı yol: %v", got)
	}
}

// ── uçtan uca: gerçek döngü, sahte sağlayıcı, uyuyan sahte araçlar ────────

const parallelSleep = 150 * time.Millisecond

type sleepyTools struct {
	mu       sync.Mutex
	started  []string
	inFlight int
	peak     int
}

func (st *sleepyTools) install(t *testing.T) {
	t.Helper()
	chatLoopHandlerSeam = func(name string, _ mcp.ToolHandler) mcp.ToolHandler {
		return func(ctx context.Context, raw json.RawMessage) (any, error) {
			var args map[string]any
			_ = json.Unmarshal(raw, &args)
			st.mu.Lock()
			st.started = append(st.started, fmt.Sprintf("%s:%v", name, args["service"]))
			st.inFlight++
			st.peak = max(st.peak, st.inFlight)
			st.mu.Unlock()
			defer func() { st.mu.Lock(); st.inFlight--; st.mu.Unlock() }()
			select {
			case <-time.After(parallelSleep):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return map[string]any{"rows": []string{name + " satır"}, "service": args["service"],
				"source": map[string]any{"source": "traces", "backend": "clickhouse", "state": "ok"}}, nil
		}
	}
	t.Cleanup(func() { chatLoopHandlerSeam = nil })
}

func setParallelTools(t *testing.T, on bool) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := loopSettingsOff() // v0.10.2494 — diğer döngü ayarları açıkça kapalı
	c.ParallelTools = on
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

type parallelRun struct {
	sse    string
	bodies [][]byte
	wall   time.Duration
	tools  *sleepyTools
}

func runParallelLoop(t *testing.T, on bool, reply func(int) (int, any)) parallelRun {
	t.Helper()
	noRetryPause(t)
	setParallelTools(t, on)
	llm := newBudgetLLM(t, 0, reply)
	s, _ := newLoopTestServer(t, &loopLLM{srv: llm.srv}, "u-golden")
	st := &sleepyTools{}
	st.install(t)
	w := httptest.NewRecorder()
	t0 := time.Now()
	s.copilotChat(w, chatGoldenRequest("/api/copilot/chat", chatGoldenLoopBody(), true))
	return parallelRun{sse: w.Body.String(), bodies: llm.bodies(), wall: time.Since(t0), tools: st}
}

// süre alanları (ölçüm) ve rastgele callId dışında akış bayt bayt karşılaştırılır.
var (
	parallelTimingRe = regexp.MustCompile(`"(durationMs|[a-zA-Z]*Ms|[a-z_]*_ms)":\d+`)
	parallelCallIDRe = regexp.MustCompile(`"callId":"[0-9a-f]+"`)
)

func normTiming(s string) string {
	return parallelCallIDRe.ReplaceAllString(parallelTimingRe.ReplaceAllString(s, `"$1":0`), `"callId":"-"`)
}

func fourCallTurn(n int) (int, any) {
	if n == 0 {
		return 200, toolCallMsg(
			[2]string{"compare_periods", `{"service":"svc-a"}`},
			[2]string{"get_service_health", `{"service":"svc-b"}`},
			[2]string{"compare_periods", `{"service":"svc-c"}`},
			[2]string{"get_service_health", `{"service":"svc-d"}`})
	}
	return 200, answerMsg("**Bulgu** — svc-a yavaş.")
}

func TestParallelToolsSameBytesSameOrderShorterWall(t *testing.T) {
	off := runParallelLoop(t, false, fourCallTurn)
	on := runParallelLoop(t, true, fourCallTurn)
	if len(off.bodies) != 2 || len(on.bodies) != len(off.bodies) {
		t.Fatalf("istek sayısı: off %d / on %d", len(off.bodies), len(on.bodies))
	}
	for i := range off.bodies {
		if string(off.bodies[i]) != string(on.bodies[i]) {
			t.Fatalf("sağlayıcı isteği %d farklı:\noff %s\non  %s", i, off.bodies[i], on.bodies[i])
		}
	}
	if a, b := normTiming(off.sse), normTiming(on.sse); a != b {
		t.Fatalf("olay akışı farklı:\noff %s\non  %s", a, b)
	}
	if got := strings.Join(off.tools.started, ","); got != "compare_periods:svc-a,get_service_health:svc-b,compare_periods:svc-c,get_service_health:svc-d" {
		t.Fatalf("kapalı: başlama sırası %s", got)
	}
	if off.tools.peak != 1 || on.tools.peak != 4 {
		t.Fatalf("eşzamanlılık: off %d / on %d", off.tools.peak, on.tools.peak)
	}
	if len(on.tools.started) != 4 {
		t.Fatalf("açık: %d çağrı (her biri bir kez)", len(on.tools.started))
	}
	if on.wall >= off.wall-2*parallelSleep {
		t.Fatalf("duvar süresi kısalmadı: off %v / on %v", off.wall, on.wall)
	}
	t.Logf("duvar: off %v / on %v; açık başlama sırası %v", off.wall, on.wall, on.tools.started)
}

func sixCallTurnWithDup(n int) (int, any) {
	if n == 0 {
		return 200, toolCallMsg(
			[2]string{"compare_periods", `{"service":"svc-a"}`},
			[2]string{"get_service_health", `{"service":"svc-b"}`},
			[2]string{"compare_periods", `{"service":"svc-a"}`}, // tur içi kopya
			[2]string{"get_service_health", `{"service":"svc-c"}`},
			[2]string{"compare_periods", `{"service":"svc-d"}`},
			[2]string{"get_service_health", `{"service":"svc-e"}`})
	}
	return 200, answerMsg("**Bulgu** — svc-a yavaş.")
}

// Tavan 4 ve tekrar muhafızı: kopya yürütülmez, beş çağrı ≤4 eşzamanlı.
func TestParallelToolsCapAndRepeatGuard(t *testing.T) {
	off := runParallelLoop(t, false, sixCallTurnWithDup)
	on := runParallelLoop(t, true, sixCallTurnWithDup)
	for i := range off.bodies {
		if i >= len(on.bodies) || string(off.bodies[i]) != string(on.bodies[i]) {
			t.Fatalf("sağlayıcı isteği %d farklı", i)
		}
	}
	if a, b := normTiming(off.sse), normTiming(on.sse); a != b {
		t.Fatalf("olay akışı farklı:\noff %s\non  %s", a, b)
	}
	if len(off.tools.started) != 5 || len(on.tools.started) != 5 {
		t.Fatalf("yürüyen çağrı: off %d / on %d (kopya yürümemeli)", len(off.tools.started), len(on.tools.started))
	}
	if on.tools.peak != parallelToolsMax {
		t.Fatalf("tavan: peak %d", on.tools.peak)
	}
	if !strings.Contains(on.sse, `"served":"`+servedFromCache+`"`) {
		t.Fatal("kopya önbellekten karşılanmalı (bugünkü gibi)")
	}
}

// PUT birleştirmesi: yalnız parallelTools gövdesi geçerli, diğer alanlar korunur.
func TestCosreConversationPutParallelTools(t *testing.T) {
	cur := chstore.DefaultCosreConversation()
	on := true
	got, err := mergeCosreConversationPut(cur, cosreConversationPut{ParallelTools: &on})
	if err != nil || !got.ParallelTools || got.Flow != cur.Flow || got.Verification != cur.Verification {
		t.Fatalf("birleştirme: %+v err=%v", got, err)
	}
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{}); err == nil || !strings.Contains(err.Error(), "parallelTools") {
		t.Fatalf("boş gövde hatası parallelTools'u anmalı: %v", err)
	}
}

// Varsayılan kapalı (blob yok → ayar okuması false).
// v0.10.2494 — varsayılan AÇIK; açıkça kapalı ayar kapalı sayılır.
func TestParallelToolsDefaultOn(t *testing.T) {
	if !chstore.DefaultCosreConversation().ParallelTools {
		t.Fatal("v0.10.2494: varsayılan açık olmalı")
	}
	withLoopSettingsOff(t)
	if parallelToolsOn(nil) {
		t.Fatal("açıkça kapalı ayar açık sayıldı")
	}
}

// ── birleşik: parallelTools + stuckHint + storedResults ───────────────────

// combinedRun — stuckHint ve storedResults AÇIK; parallelTools verilen değer.
// Tur 0: büyük sonuç (kırpılır, saklanır) + üç boş sonuç (tıkanma ipucu);
// tur 1: notun ref'iyle read_stored_result + bir boş çağrı; tur 2: cevap.
func combinedRun(t *testing.T, parallel bool) ([][]byte, *sleepyTools) {
	return combinedRunWith(t, func(c *chstore.CosreConversation) {
		c.StuckHint, c.StoredResults, c.ParallelTools = true, true, parallel
	}, false)
}

// combinedRunWith — combinedRun senaryosu, ayarlar set ile (taban: tüm döngü
// anahtarları AÇIKÇA kapalı, araç açıklaması v1). errSignal: tur 1'deki svc-d
// sağlık sonucu %30 hata payı döndürür (hata sinyali ipucu tetiklenir).
func combinedRunWith(t *testing.T, set func(*chstore.CosreConversation), errSignal bool) ([][]byte, *sleepyTools) {
	t.Helper()
	noRetryPause(t)
	prev := chstore.CurrentCosreConversation()
	c := loopSettingsOff() // v0.10.2497 — araç taşıma v1, döngü-önce off ve istem v1 de açıkça
	set(&c)
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	big := bigToolJSON(2500)
	l := newSplitLLM(t, func(_ string, n int, body map[string]any) (int, map[string]any) {
		switch n {
		case 0:
			return 200, toolCallMsg(
				[2]string{"compare_periods", `{"service":"svc-big"}`},
				[2]string{"compare_periods", `{"service":"svc-a"}`},
				[2]string{"get_service_health", `{"service":"svc-b"}`},
				[2]string{"compare_periods", `{"service":"svc-c"}`})
		case 1:
			raw, _ := json.Marshal(body)
			var wb wireBody
			_ = json.Unmarshal(raw, &wb)
			for _, m := range wb.Messages {
				if g := storedNoteRe.FindStringSubmatch(m.Content); m.Role == "tool" && g != nil {
					return 200, toolCallMsg(
						[2]string{mcptools.ReadStoredResultToolName, fmt.Sprintf(`{"ref":%q,"offset":%s}`, g[1], g[3])},
						[2]string{"get_service_health", `{"service":"svc-d"}`})
				}
			}
			return 200, answerMsg("ref yok")
		}
		return 200, answerMsg("Bu pencerede veri yok.")
	})
	s, _ := splitServer(t, l, nil, false)
	st := &sleepyTools{}
	chatLoopHandlerSeam = func(name string, h mcp.ToolHandler) mcp.ToolHandler {
		if name == mcptools.ReadStoredResultToolName {
			return h
		}
		return func(ctx context.Context, raw json.RawMessage) (any, error) {
			var args map[string]any
			_ = json.Unmarshal(raw, &args)
			st.mu.Lock()
			st.started = append(st.started, fmt.Sprintf("%s:%v", name, args["service"]))
			st.inFlight++
			st.peak = max(st.peak, st.inFlight)
			st.mu.Unlock()
			defer func() { st.mu.Lock(); st.inFlight--; st.mu.Unlock() }()
			time.Sleep(20 * time.Millisecond)
			if args["service"] == "svc-big" {
				return json.RawMessage(big), nil
			}
			if errSignal && args["service"] == "svc-d" {
				return map[string]any{"name": "svc-d", "spanCount": 1000, "errorCount": 300}, nil
			}
			return map[string]any{"sources": []any{map[string]any{"source": "traces", "backend": "clickhouse", "state": "empty", "returned": 0}}}, nil
		}
	}
	t.Cleanup(func() { chatLoopHandlerSeam = nil })
	postLoopChat(t, s, withCosreV2Loop(context.Background()), "u1", map[string]any{"messages": []map[string]any{
		{"role": "user", "text": "checkout nasıl?"}, {"role": "assistant", "text": "Siz sorunca baktım: checkout sağlıklı."},
		{"role": "user", "text": splitQuestion}}})
	return l.bodies(), st
}

// Üç ayar birlikte açıkken eşzamanlı koşu sıralı koşuyla bayt bayt aynı:
// tıkanma ipucu, saklama ve tekrar muhafızı model çağrı sırasıyla uygulanır.
func TestParallelToolsWithStuckHintAndStoredResultsSameBytes(t *testing.T) {
	loopFirstOff(t) // v0.10.2497 — döngü-önce varsayılan açık; bu test yönlendiriciyi / bugünkü kataloğu sınar
	seq, seqTools := combinedRun(t, false)
	par, parTools := combinedRun(t, true)
	if len(seq) != 3 || len(par) != 3 {
		t.Fatalf("3 model turu bekleniyordu: sıralı %d, eşzamanlı %d", len(seq), len(par))
	}
	if !strings.Contains(string(seq[1]), "stuck_hint") || !strings.Contains(string(seq[1]), "tam sonuç saklandı") {
		t.Fatal("senaryo boş: ipucu ya da saklama notu yok")
	}
	paged := false
	for _, m := range parseWire(t, seq[2]).Messages {
		var p storedPage
		if m.Role == "tool" && json.Unmarshal([]byte(m.Content), &p) == nil && p.Returned > 0 {
			paged = true
		}
	}
	if !paged {
		t.Fatal("senaryo boş: read_stored_result sayfası yok")
	}
	for i := range seq {
		if string(seq[i]) != string(par[i]) {
			t.Fatalf("sağlayıcı isteği %d farklı:\nsıralı    %s\neşzamanlı %s", i, seq[i], par[i])
		}
	}
	if seqTools.peak != 1 || parTools.peak < 2 {
		t.Fatalf("eşzamanlılık: sıralı %d / eşzamanlı %d", seqTools.peak, parTools.peak)
	}
}

// v0.10.2494 — birleşik: çit + tıkanma ipucu + saklanan sonuç + hata sinyali
// ipucu açıkken eşzamanlı koşu sıralı koşuyla bayt bayt aynı; notların hepsi
// çitin İÇİNDE. Hepsi kapalıyken eşzamanlılık anahtarı da isteği değiştirmez
// ve istekte hiçbir not / çit izi yoktur (kapalı taban).
func TestCombinedLoopSettingsSameBytes(t *testing.T) {
	loopFirstOff(t) // v0.10.2497 — döngü-önce varsayılan açık; bu test yönlendiriciyi / bugünkü kataloğu sınar
	allOn := func(parallel bool) func(*chstore.CosreConversation) {
		return func(c *chstore.CosreConversation) {
			c.ToolResultFence, c.StuckHint, c.StoredResults, c.ErrorSignalHint, c.ParallelTools = true, true, true, true, parallel
		}
	}
	seq, _ := combinedRunWith(t, allOn(false), true)
	par, parTools := combinedRunWith(t, allOn(true), true)
	if len(seq) != 3 || len(par) != 3 {
		t.Fatalf("3 model turu bekleniyordu: sıralı %d, eşzamanlı %d", len(seq), len(par))
	}
	for _, want := range []string{"stuck_hint", "tam sonuç saklandı", fenceMarker} {
		if !strings.Contains(string(seq[1]), want) {
			t.Fatalf("senaryo boş: tur 1 isteğinde %q yok:\n%s", want, seq[1])
		}
	}
	errHint, _ := json.Marshal(agenttools.ErrorSignalUnreadHint)
	if !strings.Contains(string(seq[2]), strings.Trim(string(errHint), `"`)) {
		t.Fatalf("senaryo boş: tur 2 isteğinde hata sinyali ipucu yok:\n%s", seq[2])
	}
	for _, m := range parseWire(t, seq[2]).Messages {
		if m.Role == "tool" && !strings.HasPrefix(m.Content, fenceMarker) {
			t.Fatalf("çitsiz araç sonucu (not çitin dışında kalmış olabilir): %.200s", m.Content)
		}
	}
	for i := range seq {
		if string(seq[i]) != string(par[i]) {
			t.Fatalf("sağlayıcı isteği %d farklı:\nsıralı    %s\neşzamanlı %s", i, seq[i], par[i])
		}
	}
	if parTools.peak < 2 {
		t.Fatalf("eşzamanlılık yok: %d", parTools.peak)
	}
	off := func(parallel bool) func(*chstore.CosreConversation) {
		return func(c *chstore.CosreConversation) { c.ParallelTools = parallel }
	}
	base, _ := combinedRunWith(t, off(false), true)
	offPar, _ := combinedRunWith(t, off(true), true)
	if len(base) != len(offPar) {
		t.Fatalf("kapalı istek sayısı: %d / %d", len(base), len(offPar))
	}
	for i := range base {
		if string(base[i]) != string(offPar[i]) {
			t.Fatalf("kapalı taban istek %d farklı:\n%s\n%s", i, base[i], offPar[i])
		}
		for _, bad := range []string{"stuck_hint", fenceMarker, "tam sonuç saklandı"} {
			if strings.Contains(string(base[i]), bad) {
				t.Fatalf("kapalı tabanda %q var (istek %d)", bad, i)
			}
		}
	}
}

// fenceMarker — çitli araç sonucunun başı (copilot.FenceToolResult).
var fenceMarker = copilot.ToolResultFenceHeader
