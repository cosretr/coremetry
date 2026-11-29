package api

// chat_external_approval_test.go — v0.10.2494 (cosre-convergence-audit C7,
// K5 a): dış MCP aracı salt-okur değilse onaya bağlı. Saf plan + kanca,
// annotations okuması, PUT doğrulaması ve uçtan uca üç yol: onay verilemeyen
// oturum (v1 / viewer) yürütmez; v2 editor onay kartı alır ve devamda araç
// TEK kez yürür; ayar kapalıyken istek baytı, tüm araçlar salt-okur sayılan
// açık koşuyla birebir aynı.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcpclient"
)

func TestPlanExternalApproval(t *testing.T) {
	ext := []mcp.Tool{{Name: "trk__search"}, {Name: "trk__create_issue"}, {Name: "trk__list"}}
	ro := map[string]bool{"trk__search": true}
	allow := []string{"trk__list"}
	if g, b := planExternalApproval(false, ext, ro, allow, true); g != nil || b != nil {
		t.Fatalf("kapalı: plan boş olmalı: %v %v", g, b)
	}
	g, b := planExternalApproval(true, ext, ro, allow, true)
	if len(g) != 1 || !g["trk__create_issue"] || b != nil {
		t.Fatalf("onay verilebilir: gated=%v blocked=%v", g, b)
	}
	g, b = planExternalApproval(true, ext, ro, allow, false)
	if g != nil || len(b) != 1 || !b["trk__create_issue"] {
		t.Fatalf("onay verilemez: gated=%v blocked=%v", g, b)
	}
	native := map[string]bool{addProblemNoteToolName: true}
	if m := mergeApprovalGated(native, nil); fmt.Sprintf("%p", m) != fmt.Sprintf("%p", native) {
		t.Fatal("ek yoksa aynı harita dönmeli")
	}
	if m := mergeApprovalGated(native, g); len(m) != 1 {
		t.Fatalf("birleştirme: %v", m)
	}
	if withExternalBlock(nil, nil) != nil {
		t.Fatal("blocked boşken kanca nil kalmalı")
	}
	h := withExternalBlock(nil, map[string]bool{"trk__create_issue": true})
	if h(context.Background(), "trk__create_issue", nil) != agenttools.ApprovalDeny || h(context.Background(), "get_service_health", nil) != agenttools.ApprovalAllow {
		t.Fatal("kanca: blocked DENY, diğerleri ALLOW")
	}
}

func TestExternalApprovalCanAsk(t *testing.T) {
	on := chstore.AIToolApproval{Enabled: true}
	for _, c := range []struct {
		cfg      chstore.AIToolApproval
		v2, eval bool
		role     string
		want     bool
	}{
		{on, true, false, auth.RoleEditor, true},
		{on, true, false, auth.RoleAdmin, true},
		{on, true, false, auth.RoleViewer, false},
		{on, false, false, auth.RoleAdmin, false},
		{on, true, true, auth.RoleAdmin, false},
		{chstore.AIToolApproval{}, true, false, auth.RoleAdmin, false},
		{chstore.AIToolApproval{Enabled: true, ApproverMinRole: "admin"}, true, false, auth.RoleEditor, false},
	} {
		if got := externalApprovalCanAsk(c.cfg, c.v2, c.eval, c.role); got != c.want {
			t.Errorf("%+v → %v, want %v", c, got, c.want)
		}
	}
}

func TestExecutorApprovalDenyDoesNotRun(t *testing.T) {
	ran := false
	h := mcp.ToolHandler(func(context.Context, json.RawMessage) (any, error) { ran = true; return "ok", nil })
	x := agenttools.NewExecutor(map[string]mcp.ToolHandler{"trk__create_issue": h}, map[string]bool{"trk__create_issue": true},
		agenttools.Hooks{Approve: withExternalBlock(nil, map[string]bool{"trk__create_issue": true})})
	oc := x.Call(context.Background(), "trk__create_issue", json.RawMessage(`{}`))
	if ran || oc.Executed || oc.Kind != agenttools.KindApprovalUnavailable || !strings.Contains(oc.Content, "approval_unavailable") {
		t.Fatalf("DENY yürütmemeli: ran=%v %+v", ran, oc)
	}
}

func TestToolDefReadsReadOnlyHint(t *testing.T) {
	var defs []mcpclient.ToolDef
	_ = json.Unmarshal([]byte(`[{"name":"a","annotations":{"readOnlyHint":true}},{"name":"b","annotations":{"readOnlyHint":false}},{"name":"c"}]`), &defs)
	got := externalAnnotatedReadOnly([]mcpclient.PrefixedTool{{Name: "s__a", Def: defs[0]}, {Name: "s__b", Def: defs[1]}, {Name: "s__c", Def: defs[2]}})
	if len(got) != 1 || !got["s__a"] {
		t.Fatalf("readOnlyHint: %v", got)
	}
}

func TestCosreConversationPutExternalApproval(t *testing.T) {
	cur := chstore.DefaultCosreConversation()
	if cur.ExternalToolApproval || len(cur.ExternalReadOnlyTools) != 0 {
		t.Fatal("varsayılan kapalı / boş liste")
	}
	on := true
	l := []string{" trk__search ", "trk__search", "trk__list"}
	got, err := mergeCosreConversationPut(cur, cosreConversationPut{ExtApproval: &on, ExtReadOnly: &l})
	if err != nil || !got.ExternalToolApproval || strings.Join(got.ExternalReadOnlyTools, ",") != "trk__search,trk__list" {
		t.Fatalf("birleştirme: %+v %v", got, err)
	}
	for _, bad := range [][]string{{"search"}, {"__x"}, {"trk__"}, {"trk__a b"}, {strings.Repeat("a", 127) + "__b"}} {
		if _, err := mergeCosreConversationPut(cur, cosreConversationPut{ExtReadOnly: &bad}); err == nil {
			t.Errorf("geçersiz ad kabul edildi: %q", bad)
		}
	}
	many := make([]string, chstore.ExternalReadOnlyToolsMax+1)
	for i := range many {
		many[i] = fmt.Sprintf("s__t%d", i)
	}
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{ExtReadOnly: &many}); err == nil {
		t.Error("tavan aşıldı ama kabul edildi")
	}
}

// ── uçtan uca ─────────────────────────────────────────────────────────────

// newFakeExtMCP — iki araçlı dış sunucu: search (readOnlyHint) + create_issue
// (ek açıklama yok). Dönen fonksiyon araç adına göre çağrı sayısı.
func newFakeExtMCP(t *testing.T) (*httptest.Server, func(string) int) {
	t.Helper()
	var mu sync.Mutex
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var env struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if env.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch env.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "trk"}}
		case "tools/list":
			result = map[string]any{"tools": []any{
				map[string]any{"name": "search", "description": "ara", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": true}},
				map[string]any{"name": "create_issue", "description": "issue aç", "inputSchema": map[string]any{"type": "object"}},
			}}
		case "tools/call":
			var p struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(env.Params, &p)
			mu.Lock()
			calls[p.Name]++
			mu.Unlock()
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": p.Name + " tamam"}}}
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *env.ID,
				"error": map[string]any{"code": -32601, "message": "method not found: " + env.Method}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *env.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv, func(n string) int { mu.Lock(); defer mu.Unlock(); return calls[n] }
}

func withExtMCP(t *testing.T, s *Server) func(string) int {
	t.Helper()
	srv, calls := newFakeExtMCP(t)
	mc := mcpclient.NewService()
	mc.Configure(mcpclient.Settings{Servers: []mcpclient.ServerConfig{{Name: "trk", Transport: "http", URL: srv.URL, Enabled: true}}})
	t.Cleanup(mc.Close)
	if len(mc.Registry().Tools(context.Background())) != 2 {
		t.Fatal("kurgu: dış katalog")
	}
	s.mcpClient = mc
	return calls
}

func setExternalApproval(t *testing.T, on bool, allow ...string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.ExternalToolApproval, c.ExternalReadOnlyTools = on, allow
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

type extRun struct {
	stream string
	bodies [][]byte
	calls  func(string) int
}

// runExtLoop — v1 sohbet (onay akışı yalnız v2'de → onay verilemez oturum).
func runExtLoop(t *testing.T, on bool, allow ...string) extRun {
	t.Helper()
	noRetryPause(t)
	setExternalApproval(t, on, allow...)
	llm := newLoopLLM(t, func(n int, _ map[string]any) map[string]any {
		if n == 0 {
			return toolCallMsg([2]string{"trk__search", `{"q":"x"}`}, [2]string{"trk__create_issue", `{"title":"t"}`})
		}
		return answerMsg("**Bulgu** — tamam.")
	})
	s, _ := newLoopTestServer(t, llm, "u-ed")
	s.copilot.SetIntentClassify(copilot.IntentOff)
	calls := withExtMCP(t, s)
	_, stream := scPost(t, s, "u-ed", auth.RoleEditor, map[string]any{"messages": []map[string]any{{"role": "user", "text": "issue aç"}}})
	var bodies [][]byte
	for _, c := range llm.calls() {
		b, _ := json.Marshal(c)
		bodies = append(bodies, b)
	}
	return extRun{stream: stream, bodies: bodies, calls: calls}
}

func TestExternalApprovalOffSameBytesOnBlocks(t *testing.T) {
	off := runExtLoop(t, false)
	if off.calls("search") != 1 || off.calls("create_issue") != 1 {
		t.Fatalf("kapalı: iki dış araç da bugünkü gibi yürür: %d/%d", off.calls("search"), off.calls("create_issue"))
	}
	allRO := runExtLoop(t, true, "trk__create_issue") // açık, ama her araç salt-okur (ipucu + liste)
	if len(off.bodies) != 2 || len(allRO.bodies) != 2 {
		t.Fatalf("istek sayısı off %d / açık-liste %d", len(off.bodies), len(allRO.bodies))
	}
	for i := range off.bodies {
		if !bytes.Equal(off.bodies[i], allRO.bodies[i]) {
			t.Fatalf("istek %d: kapalı ile açık+salt-okur farklı:\noff %s\non  %s", i, off.bodies[i], allRO.bodies[i])
		}
	}
	if strings.Contains(off.stream, "approval_unavailable") {
		t.Fatal("kapalı akışta onay izi var")
	}

	on := runExtLoop(t, true)
	if on.calls("search") != 1 || on.calls("create_issue") != 0 {
		t.Fatalf("açık, onay verilemez: salt-okur yürür, diğeri YÜRÜMEZ: %d/%d", on.calls("search"), on.calls("create_issue"))
	}
	if !bytes.Contains(on.bodies[1], []byte(`approval_unavailable`)) {
		t.Fatal("model approval_unavailable sonucunu görmeli")
	}
	if !strings.Contains(on.stream, `"reason":"approval_unavailable"`) {
		t.Fatalf("adım skipped / approval_unavailable çizilmeli: %s", on.stream)
	}
}

// postV2Ext — v2 sohbet; ans boşsa onay devamı yok.
func postV2Ext(t *testing.T, s *Server, role string, ans *approvalAnswer) []map[string]any {
	t.Helper()
	body := map[string]any{"messages": []map[string]any{{"role": "user", "text": "issue aç"}, {"role": "assistant", "text": ""}}}
	if ans != nil {
		body["approvals"] = []approvalAnswer{*ans}
	} else {
		body["messages"] = []map[string]any{{"role": "user", "text": "issue aç"}}
	}
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u-ed", Email: "u-ed@example.test", Role: role}))
	w := httptest.NewRecorder()
	s.copilotChatWith(w, r, v2ChatSink)
	var parts []map[string]any
	sc := bufio.NewScanner(strings.NewReader(w.Body.String()))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var p map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &p) == nil {
			parts = append(parts, p)
		}
	}
	return parts
}

func createIssueLLM(n int, w http.ResponseWriter) {
	sseToolCalls(w, [2]string{"trk__create_issue", `{"title":"t"}`})
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func TestExternalApprovalV2AskResumeAndViewer(t *testing.T) {
	setExternalApproval(t, true)

	t.Run("editor: onay kartı, araç yürümez", func(t *testing.T) {
		llm := newAPLLM(t, createIssueLLM)
		s := approvalLoopServer(t, llm)
		s.copilot.SetIntentClassify(copilot.IntentOff)
		calls := withExtMCP(t, s)
		parts := postV2Ext(t, s, auth.RoleEditor, nil)
		if calls("create_issue") != 0 {
			t.Fatal("onaysız yürüdü")
		}
		aps := partsOf(parts, "data-approval")
		if len(aps) != 1 || aps[0]["data"].(map[string]any)["tool"] != "trk__create_issue" {
			t.Fatalf("onay kartı: %+v", aps)
		}
	})

	t.Run("editor: onaylı devam araçta TEK yürütme", func(t *testing.T) {
		llm := newAPLLM(t, finalAnswerLLM)
		s := approvalLoopServer(t, llm)
		s.copilot.SetIntentClassify(copilot.IntentOff)
		calls := withExtMCP(t, s)
		args := json.RawMessage(`{"title":"t"}`)
		m, _, ok := signApprovalAsk(s.auth, askApprovalIn{Exchange: "x-1", StepN: 3, Tool: "trk__create_issue", Args: args, User: "u-ed",
			Budget: auth.ApprovalBudget{CallsLeft: 4, RoundsUsed: 1}, TTL: 300 * time.Second, Now: time.Now()})
		if !ok {
			t.Fatal("imza")
		}
		tok := m["approval"].(map[string]any)["token"].(string)
		postV2Ext(t, s, auth.RoleEditor, &approvalAnswer{StepID: "s3", Tool: "trk__create_issue", Args: args, Token: tok, Approved: true, ExchangeID: "x-1", StepBase: 3})
		if calls("create_issue") != 1 {
			t.Fatalf("onaylı devam: %d yürütme", calls("create_issue"))
		}
	})

	t.Run("viewer: kart yok, yürümez, approval_unavailable", func(t *testing.T) {
		llm := newAPLLM(t, func(n int, w http.ResponseWriter) {
			if n == 0 {
				createIssueLLM(n, w)
				return
			}
			finalAnswerLLM(n, w)
		})
		s := approvalLoopServer(t, llm)
		s.copilot.SetIntentClassify(copilot.IntentOff)
		calls := withExtMCP(t, s)
		parts := postV2Ext(t, s, auth.RoleViewer, nil)
		if calls("create_issue") != 0 || len(partsOf(parts, "data-approval")) != 0 {
			t.Fatalf("viewer: yürüme %d / kart %d", calls("create_issue"), len(partsOf(parts, "data-approval")))
		}
		outs := partsOf(parts, "tool-output-available")
		if len(outs) != 1 || outs[0]["output"].(map[string]any)["reason"] != "approval_unavailable" {
			t.Fatalf("viewer adımı: %+v", outs)
		}
		if b := llm.snapshot(); len(b) != 2 || !strings.Contains(b[1], "approval_unavailable") {
			t.Fatal("model approval_unavailable sonucunu görmeli")
		}
	})
}
