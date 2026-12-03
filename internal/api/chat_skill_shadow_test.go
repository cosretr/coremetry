package api

// v0.10.2494 (cosre-convergence-audit C9 gölge) — gölge kaydı: açıkken künye
// ve ıska yazılır, katalog ve sağlayıcı isteği iki durumda da bayt aynı;
// kapalıyken yardımcı nil ve künye değişmez.

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func withSkillShadowSetting(t *testing.T, on bool) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := chstore.DefaultCosreConversation()
	c.SkillShadow = on
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// skillShadowRun — model seçim dışı bir log aracını çağırır, sonra cevaplar.
func skillShadowRun(t *testing.T, on bool) [][]byte {
	withSkillShadowSetting(t, on)
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
		if n == 0 {
			return 200, toolCallMsg([2]string{"log_patterns", `{"service":"checkout"}`})
		}
		return 200, answerMsg("Desen yok.")
	})
	s, _ := splitServer(t, l, nil, false)
	chatLoopHandlerSeam = func(_ string, _ mcp.ToolHandler) mcp.ToolHandler {
		return func(context.Context, json.RawMessage) (any, error) { return map[string]any{"patterns": []any{}}, nil }
	}
	postLoopChat(t, s, withCosreV2Loop(context.Background()), "u1", map[string]any{"messages": []map[string]any{
		{"role": "user", "text": "checkout nasıl?"}, {"role": "assistant", "text": "Siz sorunca baktım: checkout sağlıklı."},
		{"role": "user", "text": splitQuestion}}})
	return l.bodies()
}

func TestSkillShadowLoopBytesIdentical(t *testing.T) {
	off := skillShadowRun(t, false)
	on := skillShadowRun(t, true)
	if len(off) != 2 || len(on) != 2 {
		t.Fatalf("2 model turu bekleniyordu: kapalı %d, açık %d", len(off), len(on))
	}
	for i := range off {
		if !bytes.Equal(off[i], on[i]) {
			t.Fatalf("%d. istek gölge açıkken farklı (katalog / istek değişmemeli):\nkapalı: %s\naçık:   %s", i, off[i], on[i])
		}
	}
}

func TestSkillShadowGateRecordAndOff(t *testing.T) {
	specs := []copilot.ToolSpec{
		{Name: "get_service_health", Description: "a", InputSchema: map[string]any{"type": "object"}},
		{Name: "log_patterns", Description: "bb", InputSchema: map[string]any{"type": "object"}},
		{Name: "get_trace", Description: "ccc", InputSchema: map[string]any{"type": "object"}},
		{Name: "ext__tool", Description: "d", InputSchema: map[string]any{"type": "object"}},
	}
	in := skillSelectIn{Question: "payments loglarında timeout var mı"}

	withSkillShadowSetting(t, true)
	if newChatSkillShadow(context.Background(), nil, nil, in, specs) != nil {
		t.Fatal("v2 olmayan istekte açık olmamalı")
	}
	withSkillShadowSetting(t, false)
	h := newChatSkillShadow(withCosreV2Loop(context.Background()), nil, nil, in, specs)
	if h != nil {
		t.Fatal("ayar kapalıyken nil beklenirdi")
	}
	h.noteCall("get_trace") // nil alıcı: panik yok
	base := func(string, any) {}
	if reflect.ValueOf(h.wrapEmit(base)).Pointer() != reflect.ValueOf(base).Pointer() {
		t.Fatal("kapalıyken emit sarmalandı")
	}
	x := &chatExchange{root: "xr"}
	x.noteStopEvent(chatStopEvent(stopRoundCap, 2, 3, 0))
	offDetail := loopStopSignals(x)[0].Detail
	if strings.Contains(offDetail, "skills=") {
		t.Fatalf("kapalıyken künyede gölge alanı: %s", offDetail)
	}

	withSkillShadowSetting(t, true)
	x = &chatExchange{root: "xr"}
	h = newChatSkillShadow(withCosreV2Loop(context.Background()), nil, x, in, specs)
	if h == nil {
		t.Fatal("açıkken nil")
	}
	r := h.record()
	// logs seçildi: get_service_health (çekirdek) + log_patterns + kayıtsız ext__tool kalır, get_trace düşer.
	if !reflect.DeepEqual(r.Skills, []string{mcptools.SkillLogs}) || r.WouldTools != 3 || r.TodayTools != 4 || r.Route != wouldRouteFast {
		t.Fatalf("kayıt: %+v", r)
	}
	var want mcptools.CatalogSize
	for _, sp := range []copilot.ToolSpec{specs[0], specs[1], specs[3]} {
		want.Add(sp.Description, sp.InputSchema)
	}
	if r.WouldBytes != want.Bytes() {
		t.Fatalf("would_bytes %d, beklenen %d (CatalogSize tanımı)", r.WouldBytes, want.Bytes())
	}
	h.noteCall("log_patterns")
	h.noteCall("ext__tool")
	h.noteCall("get_trace")
	h.noteCall("get_trace")
	var kinds []string
	wrapped := h.wrapEmit(func(kind string, v any) { kinds = append(kinds, kind) })
	ev := chatStopEvent(stopRoundCap, 2, 3, 0)
	before := mustJSON(t, ev)
	wrapped(chatStopEventKind, ev)
	if mustJSON(t, ev) != before || !reflect.DeepEqual(kinds, []string{chatStopEventKind}) {
		t.Fatal("stop olayı değişmeden iletilmeli (tel sözleşmesi)")
	}
	x.noteStopEvent(ev)
	d := loopStopSignals(x)[0].Detail
	// v0.10.2532 — sıra: gölge sayaçları önce, listeler (skills misses) sonda.
	if !strings.HasPrefix(d, offDetail+" would_tools=3 ") || !strings.HasSuffix(d, " route=fast skills=logs misses=get_trace") {
		t.Fatalf("künye: %s", d)
	}
	got := cosrelearn.ParseLoopStopDetail(d)
	if got.Skills != "logs" || got.Misses != "get_trace" || got.Route != "fast" || got.WouldTools != 3 || got.WouldBytes != want.Bytes() {
		t.Fatalf("künye geri okunamadı: %+v", got)
	}
}

// loop_stop'un kapalı skill kümesi mcptools kaydının aynası.
func TestLoopSkillsKnownMirrorsRegistry(t *testing.T) {
	want := map[string]bool{}
	for _, n := range mcptools.SkillNames() {
		want[n] = true
	}
	if got := cosrelearn.LoopSkillsKnown(); !reflect.DeepEqual(got, want) {
		t.Fatalf("cosrelearn.loopSkillsKnown %v ≠ mcptools.Skills %v", got, want)
	}
}

// PUT: skillShadow tek başına geçerli; diğer alanlar korunur.
func TestCosreConversationPutSkillShadow(t *testing.T) {
	cur := loopSettingsOff()
	on := true
	got, err := mergeCosreConversationPut(cur, cosreConversationPut{SkillShadow: &on})
	if err != nil || !got.SkillShadow {
		t.Fatalf("skillShadow açılamadı: %+v %v", got, err)
	}
	got.SkillShadow = false
	if !reflect.DeepEqual(got, cur) {
		t.Fatalf("başka alan değişti: %+v", got)
	}
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{}); err == nil || !strings.Contains(err.Error(), "skillShadow") {
		t.Fatalf("boş istek hatası skillShadow'u saymıyor: %v", err)
	}
}
