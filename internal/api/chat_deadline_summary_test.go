package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func setDeadlineSummary(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.DeadlineSummary = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// v0.10.2533 (chat-improvement dilim 5) — süre özeti metni: araç başına tek
// satır (sonuç / hata sınıfı / kanıt linki) + dürüst tek cümle; yorum yok.
func TestChatDeadlineSummaryText(t *testing.T) {
	steps := []chatDeadlineStep{
		{Tool: "query_traces", OK: true, Preview: "{\n  \"service\": \"svc-a\",\n  \"p95_ms\": 1830\n}", Href: "/traces?service=svc-a"},
		{Tool: "query_logs", OK: false, Preview: `{"error":"backend_unavailable","retryable":true,"hint":"…"}`},
		{Tool: "get_trace", OK: true, Preview: "a`b"},
	}
	got := chatDeadlineSummaryText(5*time.Minute, steps)
	want := "Bu alışveriş 5 dakika tavanına dayandığı için cevap tamamlanmadı; aşağıda turda koşan araçların sonuçları var (model yorumu yok).\n" +
		"\n- **query_traces** — `{ \"service\": \"svc-a\", \"p95_ms\": 1830 }` · [aç](/traces?service=svc-a)" +
		"\n- **query_logs** — hata (backend_unavailable)" +
		"\n- **get_trace** — `a'b`"
	if got != want {
		t.Fatalf("özet:\n%s\nwant:\n%s", got, want)
	}
	// Tavan: en çok 8 satır, kalan sayı.
	many := make([]chatDeadlineStep, 11)
	for i := range many {
		many[i] = chatDeadlineStep{Tool: "list_services", OK: true, Preview: strings.Repeat("x", 400)}
	}
	got = chatDeadlineSummaryText(time.Minute, many)
	if strings.Count(got, "**list_services**") != chatDeadlineSummarySteps || !strings.Contains(got, "… ve 3 araç daha") {
		t.Fatalf("satır tavanı:\n%s", got)
	}
	if !strings.Contains(got, strings.Repeat("x", chatDeadlineSummaryLineRunes)+"…`") {
		t.Fatal("satır rune tavanında kırpılır")
	}
}

// v0.10.2628 — model boş döndüğünde (tavan turu ya da yeniden deneme sonrası)
// kullanıcı yalnız "Model boş cevap döndü" cümlesini görüyor, turda koşan
// okumalar cevaba dönmüyordu (prod eval: sekiz başarılı log okuması, boş cevap).
func TestChatDeadlineDigestForEmpty(t *testing.T) {
	const src = "\n\n_Kaynak: search_logs_"
	final := chatEmptyAnswerTR + src
	ran := &chatDeadlineDigest{steps: []chatDeadlineStep{
		{Tool: "search_logs", OK: true, Preview: `{"count":77,"has_more":true}`, Href: "/logs?q=x"},
		{Tool: "query_logs", OK: false, Preview: `{"error":"timeout"}`},
	}}
	for _, c := range []struct {
		name          string
		d             *chatDeadlineDigest
		honest, final string
	}{
		{"ayar kapalı (nil)", nil, chatEmptyAnswerTR, final},
		{"araç koşmadı", &chatDeadlineDigest{}, chatEmptyAnswerTR, final},
		{"model metni", ran, "", "servis sağlıklı" + src},
		{"kesik cevap cümlesi", ran, chatTruncatedAnswerTR, chatTruncatedAnswerTR + src},
	} {
		if got := c.d.forEmpty(c.honest, c.final); got != c.final {
			t.Errorf("%s: metin değişmemeli:\n%s", c.name, got)
		}
	}
	got := ran.forEmpty(chatEmptyAnswerTR, final)
	want := chatEmptySummaryHeadTR +
		"\n- **search_logs** — `{\"count\":77,\"has_more\":true}` · [aç](/logs?q=x)" +
		"\n- **query_logs** — hata (timeout)" + src
	if got != want {
		t.Fatalf("özet:\n%s\nwant:\n%s", got, want)
	}
}

// Gözlem + kapı: yalnız yürüyen çağrı satır olur; yalnız süre tavanı (iptal
// değil) ve en az bir araç sonucu varken cevap üretilir; kapalıyken nil.
func TestChatDeadlineDigestGate(t *testing.T) {
	v2 := withCosreV2Loop(context.Background())
	setDeadlineSummary(t, chstore.CosreArgFillOn)
	d := newChatDeadlineDigest(v2)
	var seen []string
	emit := d.wrapEmit(func(k string, v any) { b, _ := json.Marshal(v); seen = append(seen, k+string(b)) })
	if _, ok := d.answer(context.DeadlineExceeded, time.Minute); ok {
		t.Fatal("araç sonucu yokken özet yok (bugünkü hata cümlesi)")
	}
	emit("step-result", map[string]any{"i": 1, "tool": "query_logs", "ok": true, "preview": "{}"})
	emit("step-result", servedStepResult(2, "query_logs", "{}", servedFromCache))
	emit("step-result", map[string]any{"i": 3, "tool": "query_traces", "ok": false, "skipped": true, "preview": "x"})
	emit("step", map[string]any{"tool": "query_metrics"})
	if len(d.steps) != 1 || len(seen) != 4 {
		t.Fatalf("yalnız yürüyen çağrı: %+v; olaylar aynen geçer: %d", d.steps, len(seen))
	}
	if _, ok := d.answer(context.Canceled, time.Minute); ok {
		t.Fatal("kullanıcı iptali özet üretmez")
	}
	if _, ok := d.answer(errors.New("boom"), time.Minute); ok {
		t.Fatal("başka hata özet üretmez")
	}
	if txt, ok := d.answer(context.DeadlineExceeded, time.Minute); !ok || !strings.Contains(txt, "**query_logs**") {
		t.Fatalf("süre tavanı özet üretir: %q", txt)
	}
	// Kapı: off → nil; v2 işaretsiz → nil; varsayılan on.
	setDeadlineSummary(t, chstore.CosreArgFillOff)
	if newChatDeadlineDigest(v2) != nil {
		t.Fatal("deadlineSummary=off açık sayıldı")
	}
	setDeadlineSummary(t, chstore.CosreArgFillOn)
	if newChatDeadlineDigest(context.Background()) != nil {
		t.Fatal("v1 turunda özet yok")
	}
	if c := chstore.DefaultCosreConversation(); c.DeadlineSummary != chstore.CosreArgFillOn || c.ToolRetry != chstore.CosreArgFillOn {
		t.Fatal("varsayılan on")
	}
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.ToolRetry = chstore.CosreArgFillOff
	chstore.SetCosreConversation(c)
	if chatToolRetryOn() {
		t.Fatal("toolRetry=off açık sayıldı")
	}
	chstore.SetCosreConversation(prev)
	if !chatToolRetryOn() {
		t.Fatal("toolRetry varsayılan on")
	}
	var nilD *chatDeadlineDigest
	var nilSeen int
	nilD.wrapEmit(func(string, any) { nilSeen++ })("step-result", map[string]any{"tool": "x"})
	if _, ok := nilD.answer(context.DeadlineExceeded, time.Minute); ok || nilSeen != 1 {
		t.Fatal("nil özet: emit aynen, cevap yok")
	}
}

// deadlineRun — v2 alışverişi: ilk tur bir araç çağırır, araç süre tavanını
// (1 sn) aşar; sonraki model turu tavana dayanır.
func deadlineRun(t *testing.T) string {
	t.Helper()
	prevB := chstore.CurrentAILoopBudget()
	b := prevB
	b.MaxSeconds = 1
	chstore.SetAILoopBudget(b)
	t.Cleanup(func() { chstore.SetAILoopBudget(prevB) })
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
		if n == 0 {
			return 200, toolCallMsg([2]string{"query_logs", `{"service":"checkout"}`})
		}
		return 200, answerMsg("checkout p95 1830 ms.")
	})
	s, _ := splitServer(t, l, nil, false)
	setCosreV2(t, s, true)
	ft := &fakeTools{onCall: func(string) { time.Sleep(1200 * time.Millisecond) }}
	ft.install(t)
	raw, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "text": "checkout loglarında hata var mı"}}})
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}))
	w := serveV2(s, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if len(ft.snapshot()) != 1 {
		t.Fatalf("araç bir kez koşmalı: %d", len(ft.snapshot()))
	}
	return w.Body.String()
}

// Tel üstünde: on → hata yerine kanıt özeti cevap, stop=deadline aynen;
// off → bugünkü hata cümlesi, akışta özet izi yok.
func TestDeadlineSummaryWire(t *testing.T) {
	setDeadlineSummary(t, chstore.CosreArgFillOn)
	on := deadlineRun(t)
	if !strings.Contains(on, "tamamlanmadı") || !strings.Contains(on, "query_logs") || strings.Contains(on, "tavanına dayandı ve durduruldu") {
		t.Fatalf("on: özet cevap bekleniyordu:\n%s", on)
	}
	if !strings.Contains(on, `"reason":"deadline"`) {
		t.Fatalf("on: künyede stop=deadline kalmalı:\n%s", on)
	}
	setDeadlineSummary(t, chstore.CosreArgFillOff)
	off := deadlineRun(t)
	if strings.Contains(off, "tamamlanmadı") || !strings.Contains(off, "tavanına dayandı ve durduruldu") || !strings.Contains(off, `"reason":"deadline"`) {
		t.Fatalf("off: bugünkü hata cümlesi bekleniyordu:\n%s", off)
	}
}
