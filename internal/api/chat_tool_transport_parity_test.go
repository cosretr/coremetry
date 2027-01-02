package api

// chat_tool_transport_parity_test.go — v0.10.2495 (docs/cosre/loop-first-audit.md
// dilim 1): araç taşıma ölçümü ve toolTransport=v1 için "bayt aynı" kanıtı.
//
// Taban v0.10.2493 üzerinde kaydedildi (testdata/chat_transport/*.golden):
// her senaryoda modele giden İSTEK GÖVDELERİNİN sha256'sı ve istemcinin
// gördüğü akış (normalizeChatStream). Senaryolar dilim 1'in dokunduğu
// durumları kapsar: yapılandırılmış çağrı, finish_reason=length ile kesilmiş
// argüman, boş final metin, nesne olarak gelen arguments, metne gömülü çağrı;
// her biri tamponlu (JSON) ve akan (SSE) uçta. Ayar varsayılanı (v1) ile bu
// dosyalar DEĞİŞMEMELİDİR.
//
// Yenileme (yalnız taban bilerek değişince): go test ./internal/api -run TestToolTransportParity -update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// transportStep — sahte modelin bir turu: mesaj + finish_reason.
type transportStep struct {
	msg    map[string]any
	finish string
}

// transportLLM — tamponlu ya da akan cevap veren sahte openai-uyumlu uç;
// her isteğin HAM gövdesini saklar.
type transportLLM struct {
	mu    sync.Mutex
	raw   [][]byte
	steps []transportStep
	srv   *httptest.Server
}

func newTransportLLM(t *testing.T, sse bool, steps ...transportStep) *transportLLM {
	t.Helper()
	l := &transportLLM{steps: steps}
	l.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || strings.HasSuffix(r.URL.Path, "/api/show") {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		l.mu.Lock()
		n := len(l.raw)
		l.raw = append(l.raw, raw)
		l.mu.Unlock()
		st := transportStep{msg: answerMsg("son cevap."), finish: "stop"}
		if n < len(l.steps) {
			st = l.steps[n]
		}
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if stream, _ := body["stream"].(bool); stream && sse {
			writeTransportSSE(w, st)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": st.msg, "finish_reason": st.finish}},
			"usage":   map[string]any{"prompt_tokens": 11, "completion_tokens": 7},
		})
	}))
	t.Cleanup(l.srv.Close)
	return l
}

// writeTransportSSE — mesajı parçalı SSE olarak yazar (içerik 7 rune'luk
// parçalar, her araç çağrısı ad + argüman ikiye bölünmüş).
func writeTransportSSE(w http.ResponseWriter, st transportStep) {
	w.Header().Set("Content-Type", "text/event-stream")
	fl, _ := w.(http.Flusher)
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if fl != nil {
			fl.Flush()
		}
	}
	if c, _ := st.msg["content"].(string); c != "" {
		for _, p := range splitRunesN(c, 7) {
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": p}}}})
		}
	}
	tcs, _ := st.msg["tool_calls"].([]any)
	for i, x := range tcs {
		tc, _ := x.(map[string]any)
		fn, _ := tc["function"].(map[string]any)
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": i, "id": tc["id"], "type": "function", "function": map[string]any{"name": fn["name"], "arguments": ""}}}}}}})
		args := fn["arguments"]
		if s, ok := args.(string); ok && len(s) > 2 {
			h := len(s) / 2
			for _, part := range []string{s[:h], s[h:]} {
				send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{
					"index": i, "function": map[string]any{"arguments": part}}}}}}})
			}
		} else if args != nil {
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{
				"index": i, "function": map[string]any{"arguments": args}}}}}}})
		}
	}
	send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": st.finish}}})
	send(map[string]any{"choices": []any{}, "usage": map[string]any{"prompt_tokens": 11, "completion_tokens": 7}})
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func splitRunesN(s string, n int) []string {
	r := []rune(s)
	var out []string
	for len(r) > n {
		out = append(out, string(r[:n]))
		r = r[n:]
	}
	if len(r) > 0 {
		out = append(out, string(r))
	}
	return out
}

// transportBodyMasks — istek gövdesindeki oynak alanlar (duvar saati).
var transportBodyMasks = []*regexp.Regexp{
	regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2})?(\.\d+)?(Z|[+-]\d{2}:?\d{2})?( UTC)?`),
	regexp.MustCompile(`\b\d{2}:\d{2}(:\d{2})?\b`),
	regexp.MustCompile(`\b1[6-9]\d{8,17}\b`), // unix sn / ms / ns
}

// transportTodayRe — günün satırı (chat_today.go) her gün değişir; özetten
// çıkarılır, kalan gövde altınla bayt bayt kıyaslanır.
var transportTodayRe = regexp.MustCompile(`(?:\\n){2}BUGÜN: .*?bu saat farkını kullan\.`)

func transportBodyDigest(raw []byte) string {
	s := transportTodayRe.ReplaceAllString(string(raw), "")
	for _, re := range transportBodyMasks {
		s = re.ReplaceAllString(s, "T")
	}
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

type transportScenario struct {
	name  string
	steps []transportStep
}

func transportScenarios() []transportScenario {
	tool := func(args any) map[string]any {
		return map[string]any{"content": "", "tool_calls": []any{map[string]any{
			"id": "call_1", "type": "function",
			"function": map[string]any{"name": "get_service_health", "arguments": args}}}}
	}
	return []transportScenario{
		{"structured", []transportStep{{tool(`{"service":"orders-api"}`), "tool_calls"}, {answerMsg("orders-api p95 yükseldi."), "stop"}}},
		{"length_args", []transportStep{{tool(`{"service":"orde`), "length"}, {answerMsg("orders-api p95 yükseldi."), "stop"}}},
		{"length_final", []transportStep{{tool(`{"service":"orders-api"}`), "tool_calls"}, {answerMsg("orders-api p95 yükseldi ve hata oranı"), "length"}}},
		{"empty_final", []transportStep{{tool(`{"service":"orders-api"}`), "tool_calls"}, {answerMsg(""), "stop"}, {answerMsg("orders-api p95 yükseldi."), "stop"}}},
		{"object_args", []transportStep{{tool(map[string]any{"service": "orders-api"}), "tool_calls"}, {answerMsg("orders-api p95 yükseldi."), "stop"}}},
		{"text_call", []transportStep{{answerMsg(`<tool_call>{"name":"get_service_health","arguments":{"service":"orders-api"}}</tool_call>`), "stop"}, {answerMsg("orders-api p95 yükseldi."), "stop"}}},
	}
}

// runTransportScenario — gerçek handler; dönüş: golden metni.
func runTransportScenario(t *testing.T, sc transportScenario, sse, v2 bool) string {
	t.Helper()
	return runTransportScenarioSink(t, sc, sse, v2, nil)
}

// runTransportScenarioSink — sink != nil: eval işaretinin sonucu (loop_stop künyesi dahil).
func runTransportScenarioSink(t *testing.T, sc transportScenario, sse, v2 bool, sink func(evalAgentOutcome)) string {
	t.Helper()
	llm := newTransportLLM(t, sse, sc.steps...)
	s, _ := newLoopTestServer(t, &loopLLM{srv: llm.srv}, "u-golden")
	ft := &fakeTools{}
	ft.install(t)
	req := func(path string) *http.Request {
		r := chatGoldenRequest(path, chatGoldenLoopBody(), true)
		if sink != nil {
			em := chatEvalModeFrom(r.Context())
			em.Sink = sink
		}
		return r
	}
	var w *httptest.ResponseRecorder
	if v2 {
		setCosreV2(t, s, true)
		w = serveV2(s, req("/api/cosre/v2/chat"))
	} else {
		w = httptest.NewRecorder()
		s.copilotChat(w, req("/api/copilot/chat"))
	}
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var b strings.Builder
	llm.mu.Lock()
	for i, raw := range llm.raw {
		fmt.Fprintf(&b, "request %d %s\n", i, transportBodyDigest(raw))
	}
	llm.mu.Unlock()
	b.WriteString("--- stream\n")
	b.WriteString(normalizeChatStream(w.Body.String()))
	return b.String()
}

// TestToolTransportParity — v1 (varsayılan) altında istek gövdeleri ve akış
// v0.10.2493 tabanıyla bayt aynı.
func TestToolTransportParity(t *testing.T) {
	// v0.10.2494 yeni döngü ayarlarını varsayılan açık yaptı; altınlar v0.10.2493
	// davranışını (hepsi kapalı) sabitler.
	withLoopSettingsOff(t)
	for _, sc := range transportScenarios() {
		for _, sse := range []bool{false, true} {
			for _, v2 := range []bool{false, true} {
				name := fmt.Sprintf("%s_%s_%s", sc.name, map[bool]string{false: "json", true: "sse"}[sse], map[bool]string{false: "v1ui", true: "v2ui"}[v2])
				t.Run(name, func(t *testing.T) {
					got := runTransportScenario(t, sc, sse, v2)
					compareChatGolden(t, "../chat_transport/"+name+".golden", got)
				})
			}
		}
	}
}
