package api

// chat_stuck_hint_test.go — v0.10.2493 (yakınsama audit'i C4): tıkanma ipucu
// gerçek sohbet döngüsünde modele gider, döngü sürer; ayar kapalıyken
// sağlayıcıya giden her istek bayt bayt aynı.

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcp"
)

func withStuckHintSetting(t *testing.T, on bool) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := chstore.DefaultCosreConversation()
	c.StuckHint = on
	c.LoopFirst = chstore.CosreLoopFirstOff // v0.10.2497 — senaryonun modeli bugünkü kataloğun araçlarını çağırır
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// stuckRun — model aynı aracı iki farklı argümanla çağırır, ikisi de boş
// döner (sourcestate empty), sonra cevaplar.
func stuckRun(t *testing.T, on bool) [][]byte {
	withStuckHintSetting(t, on)
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
		switch n {
		case 0:
			return 200, toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
		case 1:
			return 200, toolCallMsg([2]string{"compare_periods", `{"service":"payments"}`})
		}
		return 200, answerMsg("Bu pencerede veri yok.")
	})
	s, _ := splitServer(t, l, nil, false)
	chatLoopHandlerSeam = func(_ string, _ mcp.ToolHandler) mcp.ToolHandler {
		return func(context.Context, json.RawMessage) (any, error) {
			return map[string]any{"sources": []any{map[string]any{"source": "traces", "backend": "clickhouse", "state": "empty", "returned": 0}}}, nil
		}
	}
	postLoopChat(t, s, withCosreV2Loop(context.Background()), "u1", map[string]any{"messages": []map[string]any{
		{"role": "user", "text": "checkout nasıl?"}, {"role": "assistant", "text": "Siz sorunca baktım: checkout sağlıklı."},
		{"role": "user", "text": splitQuestion}}})
	return l.bodies()
}

func TestStuckHintLoopOnAndOff(t *testing.T) {
	loopFirstOff(t) // v0.10.2497 — döngü-önce varsayılan açık; bu test yönlendiriciyi / bugünkü kataloğu sınar
	off := stuckRun(t, false)
	on := stuckRun(t, true)
	if len(off) != 3 || len(on) != 3 {
		t.Fatalf("3 model turu bekleniyordu: kapalı %d, açık %d (ipucu döngüyü durdurmamalı)", len(off), len(on))
	}
	for i, b := range off {
		if bytes.Contains(b, []byte("stuck_hint")) {
			t.Fatalf("kapalıyken %d. istekte ipucu var", i)
		}
	}
	if bytes.Contains(on[1], []byte("stuck_hint")) {
		t.Fatal("ilk boş sonuçta ipucu verilmemeli")
	}
	hint := agenttools.StuckHintText([]string{agenttools.StuckSameResult, agenttools.StuckEmptyStreak})
	prefix, _ := json.Marshal(`{"stuck_hint":` + mustJSON(t, hint) + `,`)
	enc := bytes.Trim(prefix, `"`)
	if bytes.Count(on[2], enc) != 1 {
		t.Fatalf("ikinci boş sonuçta iki nedenli ipucu tek kez beklenirdi:\n%s", on[2])
	}
	// Açık koşu ipucu çıkarılınca kapalı koşuyla bayt bayt aynı: ayar yalnız
	// ipucunu ekler, başka hiçbir baytı değiştirmez.
	for i := range on {
		stripped := bytes.Replace(on[i], enc, []byte("{"), 1)
		if !bytes.Equal(stripped, off[i]) {
			t.Fatalf("%d. istek ipucu dışında farklı:\nkapalı: %s\naçık:   %s", i, off[i], on[i])
		}
	}
}

// PUT birleştirmesi: stuckHint tek başına geçerli istek; diğer alanlar korunur.
func TestCosreConversationPutStuckHint(t *testing.T) {
	cur := loopSettingsOff()
	on := true
	got, err := mergeCosreConversationPut(cur, cosreConversationPut{StuckHint: &on})
	if err != nil || !got.StuckHint {
		t.Fatalf("stuckHint açılamadı: %+v %v", got, err)
	}
	got.StuckHint = false
	if !reflect.DeepEqual(got, cur) {
		t.Fatalf("başka alan değişti: %+v", got)
	}
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{}); err == nil || !strings.Contains(err.Error(), "stuckHint") {
		t.Fatalf("boş istek hatası stuckHint'i saymıyor: %v", err)
	}
}

func TestChatStuckHintGateAndMark(t *testing.T) {
	withStuckHintSetting(t, true)
	if newChatStuckHint(context.Background(), nil) != nil {
		t.Fatal("v2 olmayan istekte açık olmamalı")
	}
	withStuckHintSetting(t, false)
	h := newChatStuckHint(withCosreV2Loop(context.Background()), nil)
	if h != nil {
		t.Fatal("ayar kapalıyken nil beklenirdi")
	}
	ev := chatStopEvent(stopRoundCap, 2, 3, 0)
	before := mustJSON(t, ev)
	if got := mustJSON(t, h.mark(ev)); got != before {
		t.Fatalf("kapalıyken stop olayı değişti: %s", got)
	}
	if got := h.annotate("a", nil, `[]`, false, `[]`); got != `[]` {
		t.Fatalf("kapalıyken içerik değişti: %s", got)
	}
	base := func(string, any) {}
	if reflect.ValueOf(h.wrapEmit(base)).Pointer() != reflect.ValueOf(base).Pointer() {
		t.Fatal("kapalıyken emit sarmalandı")
	}

	withStuckHintSetting(t, true)
	h = newChatStuckHint(withCosreV2Loop(context.Background()), nil)
	if h == nil {
		t.Fatal("açıkken nil")
	}
	if got := h.annotate("a", json.RawMessage(`{"i":1}`), `[]`, false, `[]`); got != `[]` {
		t.Fatalf("ilk boş sonuçta ipucu: %s", got)
	}
	if got := h.annotate("b", json.RawMessage(`{"i":1}`), `[]`, false, `[]`); !strings.Contains(got, agenttools.StuckEmptyStreakHint) {
		t.Fatalf("art arda boşta ipucu yok: %s", got)
	}
	var seen []string
	wrapped := h.wrapEmit(func(kind string, v any) {
		if m, ok := v.(map[string]any); ok && m["stuck"] != nil {
			seen = append(seen, kind)
		}
		if kind == chatStopEventKind {
			ev = v.(map[string]any)
		}
	})
	wrapped("step-result", map[string]any{"i": 1})
	wrapped(chatStopEventKind, chatStopEvent(stopRoundCap, 2, 2, 0))
	if !reflect.DeepEqual(seen, []string{chatStopEventKind}) || !reflect.DeepEqual(ev["stuck"], []string{agenttools.StuckEmptyStreak}) {
		t.Fatalf("stop olayı stuck: %v (olaylar %v)", ev["stuck"], seen)
	}
	// stop olayı → loop_stop künyesi.
	x := &chatExchange{root: "xr"}
	x.noteStopEvent(ev)
	sig := loopStopSignals(x)
	if len(sig) != 1 || !strings.Contains(sig[0].Detail, " stuck=empty_streak") {
		t.Fatalf("loop_stop künyesi: %+v", sig)
	}
	if got := cosrelearn.ParseLoopStopDetail(sig[0].Detail).Stuck; got != agenttools.StuckEmptyStreak {
		t.Fatalf("künye geri okunamadı: %v", got)
	}
}
