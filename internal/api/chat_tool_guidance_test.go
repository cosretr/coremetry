package api

// chat_tool_guidance_test.go — v0.10.2493 (audit C3): toolDescriptions ayarı.
// v1 (varsayılan / açık v1) modele giden isteği BAYT AYNI bırakır; v2 yalnız
// yerli araçların açıklamasına iki satır ekler (ad, şema, sıra aynı).

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// guidanceRun — tek tur sohbet; modele giden İLK istek gövdesi.
func guidanceRun(t *testing.T, mode string, set bool) map[string]any {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	c := loopSettingsOff() // v0.10.2494 — taban v1, diğer döngü ayarları açıkça kapalı
	if set {
		c.ToolDescriptions = mode
	}
	chstore.SetCosreConversation(c)
	llm := newLoopLLM(t, func(int, map[string]any) map[string]any {
		return answerMsg("**Bulgu** — açık problem yok.")
	})
	s, _ := newLoopTestServer(t, llm, "u-a")
	postLoopChat(t, s, context.Background(), "u-a", traceDrawerBody("Açık problem var mı?", anchoredToMs(), "conv-guid-"+mode))
	calls := llm.calls()
	if len(calls) == 0 {
		t.Fatalf("%s: model çağrılmadı", mode)
	}
	return calls[0]
}

type reqTool struct {
	Name, Desc string
	Params     string
}

func reqTools(t *testing.T, req map[string]any) []reqTool {
	t.Helper()
	raw, _ := json.Marshal(req["tools"])
	var in []struct {
		Function struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	out := make([]reqTool, 0, len(in))
	for _, f := range in {
		out = append(out, reqTool{f.Function.Name, f.Function.Description, string(f.Function.Parameters)})
	}
	if len(out) == 0 {
		t.Fatal("istekte araç yok")
	}
	return out
}

func TestChatToolDescriptionsV1ByteIdentical(t *testing.T) {
	def := guidanceRun(t, "", false)
	v1 := guidanceRun(t, chstore.CosreToolDescV1, true)
	a, _ := json.Marshal(def)
	b, _ := json.Marshal(v1)
	if string(a) != string(b) {
		t.Fatalf("açık v1 isteği varsayılandan saptı:\ndef: %.400s\nv1:  %.400s", a, b)
	}
	// v1 açıklaması = bugünkü ChatDescriptionFor (rehber satırı yok).
	reg := map[string][]mcp.Tool{} // search_logs: v1 ve v2 aynı adı taşır
	for _, tl := range append(mcptools.ToolList((&Server{}).mcpDeps()), mcptools.V2OnlyTools((&Server{}).mcpDeps())...) {
		reg[tl.Name] = append(reg[tl.Name], tl)
	}
	for _, rt := range reqTools(t, v1) {
		if strings.Contains(rt.Desc, "\nUse when: ") || strings.Contains(rt.Desc, "\nNot for: ") {
			t.Errorf("v1 isteğinde rehber satırı: %s", rt.Name)
		}
		cands, ok := reg[rt.Name]
		match := !ok // dış / onay aracı kayıt defterinde yok
		for _, tl := range cands {
			match = match || rt.Desc == tl.ChatDescriptionFor(false) || rt.Desc == tl.ChatDescriptionFor(true)
		}
		if !match {
			t.Errorf("%s: v1 açıklaması ChatDescriptionFor değil: %q", rt.Name, rt.Desc)
		}
	}
}

func TestChatToolDescriptionsV2AppendsGuidance(t *testing.T) {
	v1 := reqTools(t, guidanceRun(t, chstore.CosreToolDescV1, true))
	v2 := reqTools(t, guidanceRun(t, chstore.CosreToolDescV2, true))
	if len(v1) != len(v2) {
		t.Fatalf("araç sayısı değişti: v1 %d, v2 %d", len(v1), len(v2))
	}
	guided := 0
	for i := range v1 {
		if v1[i].Name != v2[i].Name || v1[i].Params != v2[i].Params {
			t.Fatalf("#%d: ad/şema/sıra değişti: %s → %s", i, v1[i].Name, v2[i].Name)
		}
		if !strings.HasPrefix(v2[i].Desc, v1[i].Desc) {
			t.Errorf("%s: v2 açıklaması v1 ile başlamıyor", v1[i].Name)
			continue
		}
		tail := strings.TrimPrefix(v2[i].Desc, v1[i].Desc)
		if tail == "" {
			continue // dış MCP / onay aracı: rehber yok
		}
		guided++
		if !strings.HasPrefix(tail, "\nUse when: ") || !strings.Contains(tail, "\nNot for: ") {
			t.Errorf("%s: sabit biçim değil: %q", v1[i].Name, tail)
		}
	}
	if guided == 0 {
		t.Fatal("v2'de hiçbir araca rehber eklenmedi")
	}
}

func TestChatToolSpecDescription(t *testing.T) {
	tl := mcp.Tool{Name: "x", Description: "tam", ShortDescription: "kısa⟦ A|⟧", WhenToUse: "u⟦ f| s⟧.", WhenNot: "n."}
	if got := chatToolSpecDescription(tl, false, false); got != "kısa A" {
		t.Fatalf("v1 full = %q", got)
	}
	if got := chatToolSpecDescription(tl, true, true); got != "kısa\nUse when: u s.\nNot for: n." {
		t.Fatalf("v2 simple = %q", got)
	}
	if got := chatToolSpecDescription(mcp.Tool{Description: "d"}, false, true); got != "d" {
		t.Fatalf("rehbersiz v2 = %q", got)
	}
}

func TestMergeCosreConversationPutToolDescriptions(t *testing.T) {
	cur := chstore.DefaultCosreConversation()
	v2 := chstore.CosreToolDescV2
	got, err := mergeCosreConversationPut(cur, cosreConversationPut{ToolDesc: &v2})
	if err != nil || got.ToolDescriptions != v2 || got.Flow != cur.Flow || got.Verification != cur.Verification {
		t.Fatalf("v2: %+v %v", got, err)
	}
	bad := "v3"
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{ToolDesc: &bad}); err == nil {
		t.Fatal("geçersiz kip kabul edildi")
	}
}
