package api

// ai_settings_tool_check_test.go — v0.10.2504: "Araç çağrısını sına".
// Sahte openai-uyumlu model ucu her karar sınıfını üretir; istek ürünün kendi
// sağlayıcı istemcisinden geçer (kayıtlı anahtar + başlık uca ulaşır). Yanıt
// ve audit satırı anahtarı, başlık değerini ve uç adresini taşımaz. Anahtar,
// başlık ve adlar uydurmadır.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

const (
	toolCheckFakeKey    = "Vq3-Lm8xTz1Rw6pYd0Kb"
	toolCheckFakeHeader = "Hx9-Gn2cJs7Uf4eQa5Wo"
)

// toolCheckLLM — senaryoya göre cevap veren sahte uç; gelen istekleri saklar.
type toolCheckLLM struct {
	mu       sync.Mutex
	scenario string
	bodies   []map[string]any
	apiKeys  []string
	auths    []string
	routes   []string
	srv      *httptest.Server
}

func toolCheckCall(args string) map[string]any {
	return map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": toolCheckToolName, "arguments": args}}
}

func newToolCheckLLM(t *testing.T, scenario string) *toolCheckLLM {
	t.Helper()
	l := &toolCheckLLM{scenario: scenario}
	l.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		l.mu.Lock()
		l.bodies = append(l.bodies, body)
		l.apiKeys = append(l.apiKeys, r.Header.Get("api-key"))
		l.auths = append(l.auths, r.Header.Get("Authorization"))
		l.routes = append(l.routes, r.Header.Get("x-route"))
		l.mu.Unlock()
		lowBudget := body["max_tokens"] == float64(toolCheckLowBudget)
		two := strings.Contains(string(raw), "payments")
		reply := func(msg map[string]any, finish string, prompt, completion int) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": msg, "finish_reason": finish}},
				"usage":   map[string]any{"prompt_tokens": prompt, "completion_tokens": completion}})
		}
		good := `{"service":"checkout","range_s":1800}`
		switch l.scenario {
		case "works", "works_single":
			switch {
			case lowBudget: // düşük bütçe: düşünme + kesik argüman
				reply(map[string]any{"content": nil, "reasoning": "önce servisi bulmalıyım", "tool_calls": []any{toolCheckCall(`{"service":"che`)}}, "length", 320, toolCheckLowBudget)
			case two && l.scenario == "works":
				reply(map[string]any{"content": nil, "reasoning": "iki servis var", "tool_calls": []any{toolCheckCall(good),
					map[string]any{"id": "call_2", "type": "function", "function": map[string]any{"name": toolCheckToolName, "arguments": `{"service":"payments","range_s":1800}`}}}}, "tool_calls", 330, 90)
			default:
				reply(map[string]any{"content": nil, "reasoning": "hata oranı için aracı çağırmalıyım", "tool_calls": []any{toolCheckCall(good)}}, "tool_calls", 320, 60)
			}
		case "tools_rejected":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"\"auto\" tool choice requires --enable-auto-tool-choice; request to `+l.srv.URL+`/chat/completions with key `+toolCheckFakeKey+` header `+toolCheckFakeHeader+`"}}`)
		case "tools_dropped":
			reply(map[string]any{"content": "checkout hata oranı yaklaşık yüzde 2."}, "stop", 58, 14)
		case "text_embedded":
			reply(map[string]any{"content": `<tool_call>{"name":"` + toolCheckToolName + `","arguments":` + good + `}</tool_call>`}, "stop", 320, 30)
		case "thinking_budget":
			reply(map[string]any{"content": nil, "reasoning": strings.Repeat("düşünüyorum ", 400)}, "length", 320, 4096)
		case "plain_text":
			reply(map[string]any{"content": "checkout hata oranı yaklaşık yüzde 2."}, "stop", 320, 14)
		case "bad_args":
			reply(map[string]any{"content": nil, "tool_calls": []any{toolCheckCall(`service=checkout`)}}, "tool_calls", 320, 20)
		case "unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"invalid api key `+toolCheckFakeKey+`"}`)
		}
	}))
	t.Cleanup(l.srv.Close)
	return l
}

func newToolCheckEnv(t *testing.T, llm *toolCheckLLM, textToolCalls string) (*Server, *http.ServeMux) {
	t.Helper()
	c, _ := cache.NewNoop()
	cop := copilot.New(copilot.ProviderOpenAI, toolCheckFakeKey, "model-a")
	cop.Configure(copilot.ProviderOpenAI, toolCheckFakeKey, "model-a", llm.srv.URL, false, true)
	cop.SetProfiles([]copilot.ModelProfile{{ID: "profil-a", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: toolCheckFakeKey,
		Model: "model-a", Headers: map[string]string{"x-route": toolCheckFakeHeader}, TextToolCalls: textToolCalls}}, "profil-a", nil)
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), copilot: cop, auditQ: make(chan chstore.AuditEntry, 16)}
	return s, s.buildMux()
}

const toolCheckPath = "/api/settings/ai/profiles/profil-a/tool-check"

type toolCheckResp struct {
	Profile string `json:"profile"`
	Probes  []struct {
		ID               string `json:"id"`
		Status           int    `json:"status"`
		Ms               *int64 `json:"ms"`
		FinishReason     string `json:"finishReason"`
		Source           string `json:"source"`
		Calls            int    `json:"calls"`
		ArgsValid        bool   `json:"argsValid"`
		ReasoningLen     int    `json:"reasoningLen"`
		PromptTokens     int    `json:"promptTokens"`
		CompletionTokens int    `json:"completionTokens"`
		Error            string `json:"error"`
		Detail           string `json:"detail"`
		Skipped          bool   `json:"skipped"`
	} `json:"probes"`
	Verdict     string `json:"verdict"`
	Instruction string `json:"instruction"`
}

// assertNoSecret — metin anahtarı, başlık değerini, uç adresini ya da host'unu taşımaz.
func assertNoSecret(t *testing.T, what, text, srvURL string) {
	t.Helper()
	u, _ := url.Parse(srvURL)
	for _, sec := range []string{toolCheckFakeKey, toolCheckFakeHeader, srvURL, u.Host} {
		if strings.Contains(text, sec) {
			t.Fatalf("%s gizli değer taşıyor (%q): %s", what, sec, text)
		}
	}
}

func TestToolCheckVerdicts(t *testing.T) {
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	chstore.SetCosreConversation(chstore.DefaultCosreConversation())
	for _, tc := range []struct {
		scenario, textToolCalls, verdict string
		requests                         int
	}{
		{"works", "", toolVerdictWorks, 3},
		{"works_single", "", toolVerdictWorks, 3},
		{"tools_rejected", "", toolVerdictRejected, 1},
		{"tools_dropped", "", toolVerdictDropped, 3},
		{"text_embedded", "", toolVerdictText, 3},
		{"text_embedded", copilot.TextToolCallsOff, toolVerdictText, 3}, // profil ayrıştırıcıyı kapatsa da görülür
		{"thinking_budget", "", toolVerdictThinking, 3},
		{"plain_text", "", toolVerdictPlain, 3},
		{"bad_args", "", toolVerdictBadArgs, 3},
		{"unauthorized", "", toolVerdictError, 1},
	} {
		t.Run(tc.scenario+"_"+tc.textToolCalls, func(t *testing.T) {
			llm := newToolCheckLLM(t, tc.scenario)
			s, mux := newToolCheckEnv(t, llm, tc.textToolCalls)
			w := rulesDo(mux, "POST", toolCheckPath, "", auth.RoleAdmin, "")
			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body)
			}
			if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
				t.Fatalf("Cache-Control %q", cc)
			}
			assertNoSecret(t, "yanıt", w.Body.String(), llm.srv.URL)
			var out toolCheckResp
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if out.Verdict != tc.verdict || out.Profile != "profil-a" || len(out.Probes) != 3 {
				t.Fatalf("karar %q (beklenen %q), satır %d: %s", out.Verdict, tc.verdict, len(out.Probes), w.Body)
			}
			want := toolVerdictInstructions[tc.verdict]
			if tc.scenario == "works_single" {
				want = toolVerdictWorksSingle
			}
			if out.Instruction != want || want == "" {
				t.Fatalf("talimat %q, beklenen %q", out.Instruction, want)
			}
			if out.Probes[0].ID != "single" || out.Probes[1].ID != "parallel" || out.Probes[2].ID != "low_budget" || out.Probes[0].Ms == nil {
				t.Fatalf("satırlar: %s", w.Body)
			}
			// Ürünün kendi istemcisi: kayıtlı anahtar ve başlık uca ulaştı, araç tanımı gövdede.
			llm.mu.Lock()
			n := len(llm.bodies)
			for i := range llm.bodies {
				// api-key: sağlayıcı istemcisinin kayıtlı anahtardan ürettiği ikiz başlık (ağ geçidi onu okur).
				if llm.apiKeys[i] != toolCheckFakeKey || llm.auths[i] != "Bearer "+toolCheckFakeKey || llm.routes[i] != toolCheckFakeHeader {
					t.Fatalf("istek %d kayıtlı başlık / anahtarla gitmedi", i)
				}
				tools, _ := llm.bodies[i]["tools"].([]any)
				if len(tools) != 1 || !strings.Contains(mustJSON(t, tools[0]), toolCheckToolName) {
					t.Fatalf("istek %d araç tanımı taşımıyor: %v", i, llm.bodies[i]["tools"])
				}
			}
			lastBudget := llm.bodies[n-1]["max_tokens"]
			llm.mu.Unlock()
			if n != tc.requests {
				t.Fatalf("%d istek, beklenen %d", n, tc.requests)
			}
			if skipped := out.Probes[1].Skipped && out.Probes[2].Skipped; skipped != (tc.requests == 1) {
				t.Fatalf("atlanan satırlar: %s", w.Body)
			}
			if tc.requests == 3 && lastBudget != float64(toolCheckLowBudget) {
				t.Fatalf("üçüncü tur düşük bütçeyle gitmeli: max_tokens=%v", lastBudget)
			}
			a := nextAudit(t, s)
			if a.Action != "settings.ai.profile.tool_check" || a.TargetKind != "settings" || a.TargetID != "profil-a" || a.Details != "" {
				t.Fatalf("audit yalnız profil kimliğini taşımalı: %+v", a)
			}
			if len(s.auditQ) != 0 {
				t.Fatalf("sınama başına tek audit: %d fazla", len(s.auditQ))
			}

			p := out.Probes
			switch tc.scenario {
			case "works":
				if p[0].Source != "struct" || !p[0].ArgsValid || p[0].FinishReason != "tool_calls" || p[0].ReasoningLen == 0 || p[0].PromptTokens != 320 || p[0].CompletionTokens != 60 {
					t.Fatalf("tek çağrı satırı: %+v", p[0])
				}
				if p[1].Calls != 2 || !p[1].ArgsValid {
					t.Fatalf("iki çağrı satırı: %+v", p[1])
				}
				if p[2].FinishReason != "length" || p[2].ArgsValid || p[2].Calls != 1 || p[2].ReasoningLen == 0 {
					t.Fatalf("düşük bütçe satırı kesilmeyi göstermeli: %+v", p[2])
				}
			case "tools_rejected":
				if p[0].Status != 400 || p[0].Error != copilot.ToolProbeErrHTTP || !strings.Contains(p[0].Detail, "enable-auto-tool-choice") || !strings.Contains(p[0].Detail, "•••") {
					t.Fatalf("red satırı: %+v", p[0])
				}
			case "text_embedded":
				if p[0].Source != "text" || !p[0].ArgsValid || p[0].Calls != 1 {
					t.Fatalf("metne gömülü satır: %+v", p[0])
				}
			case "thinking_budget":
				if p[0].FinishReason != "length" || p[0].ReasoningLen < 1000 || p[0].Source != "none" {
					t.Fatalf("düşünme satırı: %+v", p[0])
				}
			case "unauthorized":
				if p[0].Status != 401 || p[0].Detail == "" {
					t.Fatalf("yetki satırı: %+v", p[0])
				}
			}
		})
	}
}

// Uç kapalı (ağ hatası): karar error, satırda yalnız sınıf — adres sızmaz.
func TestToolCheckUnreachableNoLeak(t *testing.T) {
	llm := newToolCheckLLM(t, "works")
	s, mux := newToolCheckEnv(t, llm, "")
	srvURL := llm.srv.URL
	llm.srv.Close()
	w := rulesDo(mux, "POST", toolCheckPath, "", auth.RoleAdmin, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	assertNoSecret(t, "yanıt", w.Body.String(), srvURL)
	var out toolCheckResp
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Verdict != toolVerdictError || out.Probes[0].Status != 0 || out.Probes[0].Error != copilot.ToolProbeErrRequest || out.Probes[0].Detail != "" {
		t.Fatalf("ulaşılamayan uç: %s", w.Body)
	}
	_ = nextAudit(t, s)
}

func TestToolCheckRoleMatrixAndUnknownProfile(t *testing.T) {
	llm := newToolCheckLLM(t, "works")
	s, mux := newToolCheckEnv(t, llm, "")
	for role, want := range map[string]int{"": http.StatusUnauthorized, auth.RoleViewer: http.StatusForbidden, auth.RoleEditor: http.StatusForbidden} {
		if w := rulesDo(mux, "POST", toolCheckPath, "", role, ""); w.Code != want {
			t.Fatalf("rol %q → %d, beklenen %d", role, w.Code, want)
		}
	}
	if w := rulesDo(mux, "POST", "/api/settings/ai/profiles/yok/tool-check", "", auth.RoleAdmin, ""); w.Code != http.StatusNotFound {
		t.Fatalf("bilinmeyen profil → %d", w.Code)
	}
	llm.mu.Lock()
	n := len(llm.bodies)
	llm.mu.Unlock()
	if n != 0 || len(s.auditQ) != 0 {
		t.Fatalf("reddedilen istek modele gitmemeli ve audit yazmamalı: istek=%d audit=%d", n, len(s.auditQ))
	}
}

// Sezgiselin ön şartı: araç tanımı ulaştıysa istem, "ulaşmadı" eşiğinin
// belirgin üstündedir (en cömert tokenizer'da ~5 bayt/token varsayımıyla).
func TestToolCheckPromptFloorSeparates(t *testing.T) {
	floor := toolCheckPromptFloor(toolCheckSystem, toolCheckQuestion)
	spec := len(mustJSON(t, toolCheckTool().InputSchema)) + len(toolCheckTool().Description) + len(toolCheckToolName)
	if spec < 600 {
		t.Fatalf("araç tanımı %d bayt; eşik ayrımı için ≥ 600 olmalı", spec)
	}
	withTools := (len(toolCheckSystem) + len(toolCheckQuestion) + spec) / 5
	if withTools <= floor+20 {
		t.Fatalf("araçlı istem alt sınırı %d, eşik %d — ayrım yok", withTools, floor)
	}
}

func TestClassifyToolCheckTable(t *testing.T) {
	ok := copilot.ToolProbeResult{Status: 200, Source: "struct", Calls: 1, ArgsValid: true, FinishReason: "tool_calls", PromptTokens: 320}
	plain := copilot.ToolProbeResult{Status: 200, Source: "none", FinishReason: "stop", PromptTokens: 320}
	for _, c := range []struct {
		name string
		a, b copilot.ToolProbeResult
		want string
	}{
		{"çalışıyor", ok, ok, toolVerdictWorks},
		{"ilk tur düz metin, ikinci tur çağrı", plain, ok, toolVerdictWorks},
		{"sunucu 422", copilot.ToolProbeResult{Status: 422}, copilot.ToolProbeResult{}, toolVerdictRejected},
		{"sunucu 503", copilot.ToolProbeResult{Status: 503}, copilot.ToolProbeResult{}, toolVerdictError},
		{"cevap yok", copilot.ToolProbeResult{}, copilot.ToolProbeResult{}, toolVerdictError},
		{"kullanım yok → düz metin", copilot.ToolProbeResult{Status: 200, Source: "none", FinishReason: "stop"}, plain, toolVerdictPlain},
		{"kesik yapılandırılmış çağrı", copilot.ToolProbeResult{Status: 200, Source: "struct", Calls: 1, FinishReason: "length"}, plain, toolVerdictThinking},
	} {
		if got := classifyToolCheck(c.a, c.b, 125); got != c.want {
			t.Errorf("%s: %q, beklenen %q", c.name, got, c.want)
		}
	}
	for v, line := range toolVerdictInstructions {
		if strings.TrimSpace(line) == "" || strings.Contains(line, "\n") {
			t.Errorf("%s: talimat tek satır olmalı", v)
		}
	}
}
