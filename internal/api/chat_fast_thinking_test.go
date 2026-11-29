package api

// chat_fast_thinking_test.go — v0.10.2499: basit turda kısa düşünme
// (cosre_conversation.fastThinking, varsayılan AÇIK).
//
//   - karar tablosu SAF (fastThinkingTurn);
//   - ayar kapalı / tur basit değil → ctx AYNI değer (kimlik), künye yok;
//   - gerçek handler + sahte model ucu: ayar açık + basit soru + düşünme
//     anahtarı olan profil → döngünün her model isteği enable_thinking=false,
//     künye ` fast_thinking=1` ile BİTER; ayar kapalı → gövdeler düşünme açık
//     ve künyede anahtar yok; anahtarsız profil → ayar açık / kapalı HAM istek
//     gövdeleri bayt bayt aynı, künye ` fast_thinking=0`; araştırma sınıfı
//     soru → düşünme bugünkü gibi.
//
// "Ayar kapalıyken önceki ile aynı" kanıtının sabitlenmiş yarısı
// TestToolTransportParity'dir: loopSettingsOff tabanı (bu ayar dahil kapalı)
// ile v0.10.2493 altın özetleri değişmeden geçer.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
)

func TestFastThinkingTurn(t *testing.T) {
	simple := fastThinkIn{Tier: complexitySimple, Route: wouldRouteFast}
	cases := []struct {
		name string
		on   bool
		in   fastThinkIn
		want bool
	}{
		{"basit + ayar açık", true, simple, true},
		{"ayar kapalı", false, simple, false},
		{"Derin", true, fastThinkIn{Deep: true, Tier: complexitySimple, Route: wouldRouteFast}, false},
		{"Problem kapsamı", true, fastThinkIn{ProblemScope: true, Tier: complexitySimple, Route: wouldRouteFast}, false},
		{"araştırma yönü", true, fastThinkIn{Tier: complexitySimple, Route: wouldRouteInvestigation}, false},
		{"orta kademe", true, fastThinkIn{Tier: complexityMedium, Route: wouldRouteFast}, false},
		{"karmaşık kademe", true, fastThinkIn{Tier: complexityComplex, Route: wouldRouteFast}, false},
		{"kademe bilinmiyor", true, fastThinkIn{Route: wouldRouteFast}, false},
	}
	for _, c := range cases {
		if got := fastThinkingTurn(c.on, c.in); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}

// Karar yokken ctx'in KENDİSİ döner: aşağı akışta hiçbir şey değişemez.
func TestFastThinkingOffLeavesCtxUntouched(t *testing.T) {
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	type k struct{}
	ctx := context.WithValue(context.Background(), k{}, 1)
	s := &Server{}
	simple := fastThinkIn{Tier: complexitySimple, Route: wouldRouteFast}

	off := chstore.DefaultCosreConversation()
	off.FastThinking = false
	chstore.SetCosreConversation(off)
	x := &chatExchange{}
	if got := s.chatFastThinking(ctx, x, simple); got != ctx || x.loopShape.FastThinking != "" {
		t.Fatalf("ayar kapalı: ctx değişti ya da künye yazıldı (%q)", x.loopShape.FastThinking)
	}
	if got := fastThinkingRoundCtx(ctx); got != ctx {
		t.Fatal("karar yokken model turu ctx'i değişti")
	}

	chstore.SetCosreConversation(chstore.DefaultCosreConversation()) // varsayılan AÇIK
	if got := s.chatFastThinking(ctx, x, fastThinkIn{Tier: complexitySimple, Route: wouldRouteInvestigation}); got != ctx || x.loopShape.FastThinking != "" {
		t.Fatal("araştırma sınıfı tur işaretlendi")
	}
	got := s.chatFastThinking(ctx, x, simple)
	if got == ctx || fastThinkingRoundCtx(got) == got {
		t.Fatal("basit tur işaretlenmedi")
	}
	if x.loopShape.FastThinking != "0" { // copilot yok → anahtar yok
		t.Fatalf("künye: %q", x.loopShape.FastThinking)
	}
}

// runFastThinkingTurn — gerçek handler (v1 uç, döngü yoklaması); dönüş: modele
// giden HAM istek gövdeleri + loop_stop künyesi.
func runFastThinkingTurn(t *testing.T, question string, thinkingSwitch, deep bool) ([][]byte, string) {
	t.Helper()
	llm := newTransportLLM(t, false,
		transportStep{msg: map[string]any{"content": "", "tool_calls": []any{map[string]any{"id": "call_1", "type": "function",
			"function": map[string]any{"name": "get_service_health", "arguments": `{"service":"orders-api"}`}}}}, finish: "tool_calls"},
		transportStep{msg: answerMsg("orders-api hata oranı %0,4."), finish: "stop"})
	s, _ := newLoopTestServer(t, &loopLLM{srv: llm.srv}, "u-golden")
	s.copilot.SetProfiles([]copilot.ModelProfile{{ID: "profil-a", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL,
		APIKey: "test-key", Model: "model-a", LocalOnly: true, ThinkingSwitch: thinkingSwitch}}, "profil-a", nil)
	ft := &fakeTools{}
	ft.install(t)
	body := map[string]any{"messages": []map[string]any{{"role": "user", "text": question}}}
	if deep {
		body["context"] = map[string]any{"deep": true}
	}
	r := chatGoldenRequest("/api/copilot/chat", body, true)
	var detail string
	chatEvalModeFrom(r.Context()).Sink = func(o evalAgentOutcome) { detail = o.LoopStop }
	w := httptest.NewRecorder()
	s.copilotChat(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	llm.mu.Lock()
	defer llm.mu.Unlock()
	if len(llm.raw) == 0 {
		t.Fatal("model çağrısı yok")
	}
	return append([][]byte(nil), llm.raw...), detail
}

// thinkingFlags — her istek gövdesinin chat_template_kwargs.enable_thinking
// değeri: "true" | "false" | "" (alan yok).
func thinkingFlags(t *testing.T, raws [][]byte) []string {
	t.Helper()
	var out []string
	for _, raw := range raws {
		var b struct {
			K *struct {
				E *bool `json:"enable_thinking"`
			} `json:"chat_template_kwargs"`
		}
		if err := json.Unmarshal(raw, &b); err != nil {
			t.Fatal(err)
		}
		switch {
		case b.K == nil || b.K.E == nil:
			out = append(out, "")
		case *b.K.E:
			out = append(out, "true")
		default:
			out = append(out, "false")
		}
	}
	return out
}

func allFlags(fs []string, want string) bool {
	for _, f := range fs {
		if f != want {
			return false
		}
	}
	return len(fs) > 0
}

const (
	fastThinkSimpleQ = "orders-api servisinin son 30 dakikadaki hata oranı"
	fastThinkInvestQ = "orders-api neden yavaş?"
)

func TestFastThinkingRequestsEndToEnd(t *testing.T) {
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	set := func(on bool) {
		c := loopSettingsOff() // yönlendirici / katalog bugünkü yol; yalnız bu ayar oynar
		c.FastThinking = on
		chstore.SetCosreConversation(c)
	}

	// Sınıflandırıcılar bu soruları gerçekten böyle ayırıyor (yeni liste yok).
	if chatWouldRoute(fastThinkSimpleQ) != wouldRouteFast || complexityFromCue(chatLoopCue(fastThinkSimpleQ)) != complexitySimple {
		t.Fatalf("basit soru basit sınıflanmadı: route=%s tier=%s", chatWouldRoute(fastThinkSimpleQ), complexityFromCue(chatLoopCue(fastThinkSimpleQ)))
	}
	if chatWouldRoute(fastThinkInvestQ) != wouldRouteInvestigation {
		t.Fatal("araştırma sorusu fast sınıflandı")
	}

	// 1) Ayar AÇIK + basit soru + anahtarlı profil → her döngü isteği düşünme kapalı.
	set(true)
	raws, d := runFastThinkingTurn(t, fastThinkSimpleQ, true, false)
	if fs := thinkingFlags(t, raws); len(fs) < 2 || !allFlags(fs, "false") {
		t.Fatalf("açık + basit: enable_thinking=%v, hepsi false olmalı", fs)
	}
	if !strings.HasSuffix(d, " fast_thinking=1") || cosrelearn.ParseLoopStopDetail(d).FastThinking != "1" {
		t.Fatalf("künye fast_thinking=1 ile bitmeli: %q", d)
	}

	// 2) Ayar KAPALI, aynı soru ve profil → düşünme bugünkü gibi (açık), künyede anahtar yok.
	set(false)
	rawsOff, dOff := runFastThinkingTurn(t, fastThinkSimpleQ, true, false)
	if fs := thinkingFlags(t, rawsOff); !allFlags(fs, "true") {
		t.Fatalf("kapalı: enable_thinking=%v, hepsi true olmalı (yüzey varsayılanı)", fs)
	}
	if strings.Contains(dOff, "fast_thinking") {
		t.Fatalf("kapalı: künyede anahtar var: %q", dOff)
	}
	if d != dOff+" fast_thinking=1" {
		t.Fatalf("künye yalnız SONA eklenen anahtarla ayrılmalı:\n açık   %q\n kapalı %q", d, dOff)
	}

	// 3) Araştırma sınıfı soru ve Derin tur, ayar AÇIK → düşünme bugünkü gibi.
	set(true)
	for name, run := range map[string]func() ([][]byte, string){
		"araştırma": func() ([][]byte, string) { return runFastThinkingTurn(t, fastThinkInvestQ, true, false) },
		"Derin":     func() ([][]byte, string) { return runFastThinkingTurn(t, fastThinkSimpleQ, true, true) },
	} {
		ri, di := run()
		if fs := thinkingFlags(t, ri); !allFlags(fs, "true") || strings.Contains(di, "fast_thinking") {
			t.Fatalf("%s: enable_thinking=%v künye=%q — dokunulmamalıydı", name, fs, di)
		}
	}

	// 4) Anahtarsız profil: ayar açık / kapalı HAM gövdeler bayt bayt aynı.
	set(true)
	rawsOnNo, dNo := runFastThinkingTurn(t, fastThinkSimpleQ, false, false)
	set(false)
	rawsOffNo, _ := runFastThinkingTurn(t, fastThinkSimpleQ, false, false)
	if len(rawsOnNo) != len(rawsOffNo) {
		t.Fatalf("istek sayısı farklı: %d vs %d", len(rawsOnNo), len(rawsOffNo))
	}
	for i := range rawsOnNo {
		if !bytes.Equal(maskTransportBody(rawsOnNo[i]), maskTransportBody(rawsOffNo[i])) {
			t.Fatalf("anahtarsız profilde istek %d değişti:\n%s\n---\n%s", i, rawsOnNo[i], rawsOffNo[i])
		}
	}
	if fs := thinkingFlags(t, rawsOnNo); !allFlags(fs, "") {
		t.Fatalf("anahtarsız profilde düşünme alanı gönderildi: %v", fs)
	}
	if !strings.HasSuffix(dNo, " fast_thinking=0") {
		t.Fatalf("anahtarsız profil künyesi fast_thinking=0 ile bitmeli: %q", dNo)
	}
}

// maskTransportBody — duvar saati alanları maskeli gövde (transportBodyMasks).
func maskTransportBody(raw []byte) []byte {
	s := string(raw)
	for _, re := range transportBodyMasks {
		s = re.ReplaceAllString(s, "T")
	}
	return []byte(s)
}

// PUT / GET üç durum: alan yok = açık; yazılı false saklanır ve ayrı audit satırı.
func TestFastThinkingSettingPut(t *testing.T) {
	cur := chstore.DefaultCosreConversation()
	if !cur.FastThinking {
		t.Fatal("varsayılan açık olmalı")
	}
	f := false
	out, err := mergeCosreConversationPut(cur, cosreConversationPut{FastThinking: &f})
	if err != nil || out.FastThinking {
		t.Fatalf("PUT false: %+v err=%v", out.FastThinking, err)
	}
	// Başka alanın PUT'u bu alanı korur.
	on := true
	out2, err := mergeCosreConversationPut(out, cosreConversationPut{StuckHint: &on})
	if err != nil || out2.FastThinking {
		t.Fatalf("başka alanın PUT'u kapalı değeri korumalı: %+v err=%v", out2.FastThinking, err)
	}
	raw, _ := json.Marshal(out2)
	if !strings.Contains(string(raw), `"fastThinking":false`) {
		t.Fatalf("kapalı değer blobda açıkça yazılmalı: %s", raw)
	}
}
