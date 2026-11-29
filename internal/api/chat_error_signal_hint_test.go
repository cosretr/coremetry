package api

// v0.10.2494 (yakınsama audit'i K14 a) — "önce hata mesajını oku" ipucu
// gerçek döngüde modele gider; mesaj aracı önce çağrıldıysa gitmez; ayar
// kapalıyken sağlayıcıya giden her istek bayt bayt aynı.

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

func withErrorSignalHintSetting(t *testing.T, on bool, threshold float64) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := loopSettingsOff() // v0.10.2494 — diğer döngü ayarları açıkça kapalı
	c.ErrorSignalHint = on
	if threshold > 0 {
		c.ErrorSignalThreshold = threshold
	}
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// errorSignalRun — model önce (isteğe bağlı) log okur, sonra sağlık aracı
// %30 hata payı döndürür, sonra cevaplar.
func errorSignalRun(t *testing.T, on, readFirst bool) [][]byte {
	withErrorSignalHintSetting(t, on, 0)
	calls := [][2]string{{"get_service_health", `{"service":"checkout"}`}}
	if readFirst {
		calls = append([][2]string{{"query_logs", `{"service":"checkout"}`}}, calls...)
	}
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
		if n < len(calls) {
			return 200, toolCallMsg(calls[n])
		}
		return 200, answerMsg("checkout'ta hata payı yüksek.")
	})
	s, _ := splitServer(t, l, nil, false)
	chatLoopHandlerSeam = func(name string, _ mcp.ToolHandler) mcp.ToolHandler {
		return func(context.Context, json.RawMessage) (any, error) {
			if name == "query_logs" {
				return map[string]any{"rows": []any{map[string]any{"sev": "ERROR", "body": "upstream returned 503"}}, "total": 1}, nil
			}
			return map[string]any{"name": "checkout", "spanCount": 1000, "errorCount": 300}, nil
		}
	}
	postLoopChat(t, s, withCosreV2Loop(context.Background()), "u1", map[string]any{"messages": []map[string]any{
		{"role": "user", "text": "checkout nasıl?"}, {"role": "assistant", "text": "Siz sorunca baktım: checkout sağlıklı."},
		{"role": "user", "text": splitQuestion}}})
	return l.bodies()
}

func TestErrorSignalHintLoopOnAndOff(t *testing.T) {
	off := errorSignalRun(t, false, false)
	on := errorSignalRun(t, true, false)
	if len(off) != 2 || len(on) != 2 {
		t.Fatalf("2 model turu bekleniyordu: kapalı %d, açık %d", len(off), len(on))
	}
	for i, b := range off {
		if bytes.Contains(b, []byte("stuck_hint")) {
			t.Fatalf("kapalıyken %d. istekte ipucu var", i)
		}
	}
	prefix, _ := json.Marshal(`{"stuck_hint":` + mustJSON(t, agenttools.ErrorSignalUnreadHint) + `,`)
	enc := bytes.Trim(prefix, `"`)
	if bytes.Count(on[1], enc) != 1 {
		t.Fatalf("sağlık sonucunda ipucu tek kez beklenirdi:\n%s", on[1])
	}
	for i := range on {
		if stripped := bytes.Replace(on[i], enc, []byte("{"), 1); !bytes.Equal(stripped, off[i]) {
			t.Fatalf("%d. istek ipucu dışında farklı:\nkapalı: %s\naçık:   %s", i, off[i], on[i])
		}
	}
	// Mesaj (log) önce okunduysa ipucu yok.
	read := errorSignalRun(t, true, true)
	if len(read) != 3 || !bytes.Contains(read[2], []byte("upstream returned 503")) || !bytes.Contains(read[2], []byte(`errorCount`)) {
		t.Fatalf("log + sağlık + cevap turu bekleniyordu: %d tur", len(read))
	}
	for i, b := range read {
		if bytes.Contains(b, []byte("stuck_hint")) {
			t.Fatalf("log okunduktan sonra %d. istekte ipucu var", i)
		}
	}
}

func TestChatErrorSignalHintGateAndMark(t *testing.T) {
	withErrorSignalHintSetting(t, true, 0)
	if newChatErrorSignalHint(context.Background(), nil) != nil {
		t.Fatal("v2 olmayan istekte açık olmamalı")
	}
	withErrorSignalHintSetting(t, false, 0)
	h := newChatErrorSignalHint(withCosreV2Loop(context.Background()), nil)
	if h != nil {
		t.Fatal("ayar kapalıyken nil beklenirdi")
	}
	sig := `{"spanCount":10,"errorCount":5}`
	if got := h.annotate("get_service_health", sig, false, sig); got != sig {
		t.Fatalf("kapalıyken içerik değişti: %s", got)
	}
	ev := chatStopEvent(stopRoundCap, 2, 3, 0)
	before := mustJSON(t, ev)
	if mustJSON(t, h.mark(ev)) != before {
		t.Fatal("kapalıyken stop olayı değişti")
	}
	base := func(string, any) {}
	if reflect.ValueOf(h.wrapEmit(base)).Pointer() != reflect.ValueOf(base).Pointer() {
		t.Fatal("kapalıyken emit sarmalandı")
	}

	withErrorSignalHintSetting(t, true, 0.6)
	h = newChatErrorSignalHint(withCosreV2Loop(context.Background()), nil)
	if got := h.annotate("get_service_health", sig, false, sig); got != sig {
		t.Fatalf("eşik 0.6 iken %%50 tetiklememeli: %s", got)
	}
	withErrorSignalHintSetting(t, true, 0)
	h = newChatErrorSignalHint(withCosreV2Loop(context.Background()), nil)
	if got := h.annotate("get_service_health", sig, false, sig); !strings.Contains(got, agenttools.ErrorSignalUnreadHint) {
		t.Fatalf("ipucu yok: %s", got)
	}
	// Tıkanma nedeni korunur, error_signal_unread eklenir; künyeye geçer.
	ev = chatStopEvent(stopRoundCap, 2, 2, 0)
	ev["stuck"] = []string{agenttools.StuckEmptyStreak}
	ev = h.mark(ev)
	if !reflect.DeepEqual(ev["stuck"], []string{agenttools.StuckEmptyStreak, agenttools.StuckErrorSignalUnread}) {
		t.Fatalf("stop olayı stuck: %v", ev["stuck"])
	}
	x := &chatExchange{root: "xr"}
	x.noteStopEvent(ev)
	sigs := loopStopSignals(x)
	if len(sigs) != 1 || !strings.Contains(sigs[0].Detail, " stuck=empty_streak+error_signal_unread") {
		t.Fatalf("loop_stop künyesi: %+v", sigs)
	}
	if got := cosrelearn.ParseLoopStopDetail(sigs[0].Detail).Stuck; got != "empty_streak+error_signal_unread" {
		t.Fatalf("künye geri okunamadı: %v", got)
	}
}

// PUT: errorSignalHint tek başına geçerli; eşik (0,1] doğrulanır; diğer alanlar korunur.
func TestCosreConversationPutErrorSignal(t *testing.T) {
	if d := chstore.DefaultCosreConversation(); !d.ErrorSignalHint || d.ErrorSignalThreshold != agenttools.ErrorSignalDefaultThreshold {
		t.Fatalf("varsayılan (v0.10.2494): açık, eşik 0.10: %+v", d)
	}
	cur := loopSettingsOff() // açıkça kapalı taban
	on := true
	got, err := mergeCosreConversationPut(cur, cosreConversationPut{ErrorSignalHint: &on})
	if err != nil || !got.ErrorSignalHint {
		t.Fatalf("errorSignalHint açılamadı: %+v %v", got, err)
	}
	got.ErrorSignalHint = false
	if !reflect.DeepEqual(got, cur) {
		t.Fatalf("başka alan değişti: %+v", got)
	}
	th := 0.25
	if got, err := mergeCosreConversationPut(cur, cosreConversationPut{ErrorSignalThreshold: &th}); err != nil || got.ErrorSignalThreshold != 0.25 {
		t.Fatalf("eşik yazılamadı: %+v %v", got, err)
	}
	for _, bad := range []float64{0, -0.1, 1.5} {
		if _, err := mergeCosreConversationPut(cur, cosreConversationPut{ErrorSignalThreshold: &bad}); err == nil {
			t.Fatalf("geçersiz eşik %v kabul edildi", bad)
		}
	}
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{}); err == nil || !strings.Contains(err.Error(), "errorSignalHint") {
		t.Fatalf("boş istek hatası errorSignalHint'i saymıyor: %v", err)
	}
}
