package provider

// text_tool_calls_off_test.go — v0.10.2495, üç değer v0.10.2499: profil
// textToolCalls → ChatRequest.TextToolCallsOff / TextToolCallsGuard.
//   - "" (otomatik, varsayılan): ayrıştırıcı sessiz emniyet ağı; akış kapısının
//     satır muhafızı YOK; metinden çağrı gelirse yayınlanan metin geri alınır.
//   - "on": ayrıştırıcı + satır muhafızı (v0.10.2495 öncesi yol).
//   - "off": ikisi de yok; çağrı biçimli satır metin olarak akar.
//
// Commit beklemesi üç kipte de kalır; yapılandırılmış çağrı aynen okunur. Ayrıca toolTransport = v2'nin nesne
// arguments kabulü (LenientToolArgs) yalnız işaretliyken.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const textCallContent = "<tool_call>{\"name\":\"query_logs\",\"arguments\":{\"service\":\"checkout\"}}</tool_call>"

// textCallModes — v0.10.2499: profil textToolCalls üç değeri (istek bayrakları).
var textCallModes = []struct {
	name       string
	off, guard bool
}{{"auto", false, false}, {"on", false, true}, {"off", true, false}}

func TestTextToolCallsModesBuffered(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": textCallContent}, "finish_reason": "stop"}}})
	sb, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "", "tool_calls": []any{map[string]any{
		"id": "c1", "type": "function", "function": map[string]any{"name": "query_logs", "arguments": `{"service":"checkout"}`}}}}}}})
	for _, m := range textCallModes {
		req := toolReq()
		req.TextToolCallsOff, req.TextToolCallsGuard = m.off, m.guard
		got, err := parseOpenAIToolsChatReq(body, labelOpenAI, req)
		if err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if m.off {
			if got.ToolCallSource() != ToolSourceNone || got.Text != textCallContent || offeredTextCalls(req) != nil {
				t.Fatalf("off: ayrıştırma koşmamalı, metin aynen: %+v", got)
			}
		} else if got.ToolCallSource() != ToolSourceText || len(got.ToolCalls) != 1 || got.ToolCalls[0].Name != "query_logs" {
			t.Fatalf("%s: metinden ayrıştırmalı (emniyet ağı): %+v", m.name, got)
		}
		// Satır muhafızı adları yalnız "on"da dolu.
		if (streamGuardCalls(req) != nil) != m.guard {
			t.Fatalf("%s: streamGuardCalls=%v", m.name, streamGuardCalls(req))
		}
		// Yapılandırılmış çağrı üç kipte de okunur.
		got, err = parseOpenAIToolsChatReq(sb, labelOpenAI, req)
		if err != nil || got.ToolCallSource() != ToolSourceStructured {
			t.Fatalf("%s: yapılandırılmış çağrı: %+v err=%v", m.name, got, err)
		}
	}
}

func TestTextToolCallsModesStream(t *testing.T) {
	// Çağrı biçimli satır + commit eşiğini aşan düz metin.
	content := textCallContent + "\n" + longProse(4)
	var chunks []string
	for _, p := range splitRunes(content, 5) {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": p}}}})
		chunks = append(chunks, string(b))
	}
	chunks = append(chunks, "[DONE]")
	run := func(off, guard bool) (ChatResponse, *gateRec) {
		srv := sseServer(t, chunks, nil)
		req := toolReq()
		req.TextToolCallsOff, req.TextToolCallsGuard = off, guard
		r := &gateRec{}
		resp, err := StreamOpenAITools(context.Background(), Config{BaseURL: srv.URL, HTTPClient: srv.Client()}, req, r.sink)
		if err != nil {
			t.Fatal(err)
		}
		return resp, r
	}
	// on — eski yol: çağrı satırı tutulur, hiç yayınlanmaz.
	resp, r := run(false, true)
	if resp.ToolCallSource() != ToolSourceText || r.anyText("<tool_call>") || r.visible() != "" {
		t.Fatalf("on: metinden çağrı + satır muhafızı bekleniyordu (%s, %+v)", resp.ToolCallSource(), r.deltas)
	}
	// auto (varsayılan) — satır TUTULMAZ (yayınlanır), ayrıştırıcı tur sonunda
	// çağrıyı bulur ve yayınlanan metin mevcut Reset uzlaştırmasıyla geri alınır.
	resp, r = run(false, false)
	if resp.ToolCallSource() != ToolSourceText || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "query_logs" {
		t.Fatalf("auto: emniyet ağı çağrıyı ayrıştırmalı: %+v", resp)
	}
	if !r.anyText("<tool_call>") {
		t.Fatalf("auto: satır muhafızı uygulandı (çağrı satırı hiç akmadı): %+v", r.deltas)
	}
	if last := r.deltas[len(r.deltas)-1]; !last.Reset || last.Text != "" || r.visible() != "" {
		t.Fatalf("auto: yayınlanan metin geri alınmadı (son=%+v, görünen=%q)", last, r.visible())
	}
	// off — ne ayrıştırma ne muhafız: metin aynen akar.
	resp, r = run(true, false)
	if resp.ToolCallSource() != ToolSourceNone || len(resp.ToolCalls) != 0 {
		t.Fatalf("off: ayrıştırma koştu: %+v", resp)
	}
	if !r.anyText("<tool_call>") || r.visible() != resp.Text {
		t.Fatalf("off: satır muhafızı uygulandı ya da akış ≠ metin (%q vs %q)", r.visible(), resp.Text)
	}
}

// Otomatik kipte düz metin cevabı ilk commit eşiğinden sonra satır beklemeden
// akar: çağrı biçimiyle BAŞLAYAN ama çağrı olmayan satır ("[1] …") tutulmaz.
func TestTextToolCallsAutoNoLineHold(t *testing.T) {
	for _, m := range textCallModes[:2] {
		req := toolReq()
		req.TextToolCallsGuard = m.guard
		rec := &gateRec{}
		g := newToolTurnGate(rec.sink, true, streamGuardCalls(req))
		g.Content(longProse(4) + "\n")
		n := len(rec.deltas)
		g.Content("[1] yarım kalan satır")
		if held := len(rec.deltas) == n; held != m.guard {
			t.Fatalf("%s: satır tutuldu=%v, beklenen %v (%+v)", m.name, held, m.guard, rec.deltas[n:])
		}
	}
}

// Satır muhafızı off / auto'da yok, commit beklemesi kalır: kısa önsöz +
// yapılandırılmış çağrı yine hiç görünmez.
func TestTextToolCallsOffKeepsCommitHold(t *testing.T) {
	for _, off := range []bool{true, false} {
		g := newToolTurnGate((&gateRec{}).sink, true, streamGuardCalls(ChatRequest{Tools: []ToolSpec{{Name: "x"}}, TextToolCallsOff: off}))
		if g.textCalls != nil || !g.guard || g.committed {
			t.Fatalf("off=%v kapı: textCalls=%v guard=%v committed=%v", off, g.textCalls, g.guard, g.committed)
		}
	}
}

func TestLenientToolArgsBuffered(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"query_logs","arguments":{"service":"checkout"}},"extra_content":{"google":{"thought_signature":"sig"}}}]},"finish_reason":"tool_calls"}]}`)
	req := toolReq()
	if _, err := parseOpenAIToolsChatReq(body, labelOpenAI, req); err == nil {
		t.Fatal("varsayılan yol nesne arguments'ı reddetmeli (bugünkü davranış)")
	}
	req.LenientToolArgs = true
	got, err := parseOpenAIToolsChatReq(body, labelOpenAI, req)
	if err != nil || len(got.ToolCalls) != 1 || string(got.ToolCalls[0].Input) != `{"service":"checkout"}` {
		t.Fatalf("lenient: %+v err=%v", got, err)
	}
	raw := string(got.ToolCalls[0].Raw)
	if !strings.Contains(raw, `"arguments":"{\"service\":\"checkout\"}"`) || !strings.Contains(raw, "thought_signature") {
		t.Fatalf("Raw: %s", raw)
	}
	// Dize arguments lenient'te de aynı sonuç (Raw dahil).
	sb := []byte(`{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"query_logs","arguments":"{\"service\":\"checkout\"}"}}]}}]}`)
	a, _ := parseOpenAIToolsChatReq(sb, labelOpenAI, toolReq())
	b, err := parseOpenAIToolsChatReq(sb, labelOpenAI, req)
	if err != nil || string(a.ToolCalls[0].Input) != string(b.ToolCalls[0].Input) || string(a.ToolCalls[0].Raw) != string(b.ToolCalls[0].Raw) {
		t.Fatalf("dize arguments farklı çözüldü: %+v vs %+v", a.ToolCalls, b.ToolCalls)
	}
}
