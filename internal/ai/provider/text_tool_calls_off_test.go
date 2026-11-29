package provider

// text_tool_calls_off_test.go — v0.10.2495 (loop-first audit dilim 1):
// profil textToolCalls = "off" → ChatRequest.TextToolCallsOff. Sözleşme:
// tamponlu ve akan yolda metinden çağrı ayrıştırması koşmaz; akış kapısının
// satır muhafızı uygulanmaz (çağrı biçimli satır tutulmadan akar), commit
// beklemesi ve diğer bekletmeler kalır; yapılandırılmış çağrı aynen okunur.
// Varsayılan (false) bugünkü yol. Ayrıca toolTransport = v2'nin nesne
// arguments kabulü (LenientToolArgs) yalnız işaretliyken.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const textCallContent = "<tool_call>{\"name\":\"query_logs\",\"arguments\":{\"service\":\"checkout\"}}</tool_call>"

func TestTextToolCallsOffBuffered(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": textCallContent}, "finish_reason": "stop"}}})
	on := toolReq()
	got, err := parseOpenAIToolsChatReq(body, labelOpenAI, on)
	if err != nil || got.ToolCallSource() != ToolSourceText {
		t.Fatalf("varsayılan yol metinden ayrıştırmalı: %+v err=%v", got, err)
	}
	off := toolReq()
	off.TextToolCallsOff = true
	got, err = parseOpenAIToolsChatReq(body, labelOpenAI, off)
	if err != nil || got.ToolCallSource() != ToolSourceNone || got.Text != textCallContent {
		t.Fatalf("off: ayrıştırma koşmamalı, metin aynen: %+v err=%v", got, err)
	}
	if offeredTextCalls(off) != nil {
		t.Fatal("off: sunulan ad listesi nil olmalı (satır muhafızı kapalı)")
	}
	// Yapılandırılmış çağrı off'ta da okunur.
	sb, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "", "tool_calls": []any{map[string]any{
		"id": "c1", "type": "function", "function": map[string]any{"name": "query_logs", "arguments": `{"service":"checkout"}`}}}}}}})
	got, err = parseOpenAIToolsChatReq(sb, labelOpenAI, off)
	if err != nil || got.ToolCallSource() != ToolSourceStructured {
		t.Fatalf("off: yapılandırılmış çağrı: %+v err=%v", got, err)
	}
}

func TestTextToolCallsOffStream(t *testing.T) {
	// Çağrı biçimli satır + commit eşiğini aşan düz metin.
	content := textCallContent + "\n" + longProse(4)
	var chunks []string
	for _, p := range splitRunes(content, 5) {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": p}}}})
		chunks = append(chunks, string(b))
	}
	chunks = append(chunks, "[DONE]")
	run := func(off bool) (ChatResponse, *gateRec) {
		srv := sseServer(t, chunks, nil)
		req := toolReq()
		req.TextToolCallsOff = off
		r := &gateRec{}
		resp, err := StreamOpenAITools(context.Background(), Config{BaseURL: srv.URL, HTTPClient: srv.Client()}, req, r.sink)
		if err != nil {
			t.Fatal(err)
		}
		return resp, r
	}
	resp, r := run(false)
	if resp.ToolCallSource() != ToolSourceText || r.anyText("<tool_call>") {
		t.Fatalf("varsayılan: metinden çağrı + satır muhafızı bekleniyordu (%s, %+v)", resp.ToolCallSource(), r.deltas)
	}
	resp, r = run(true)
	if resp.ToolCallSource() != ToolSourceNone || len(resp.ToolCalls) != 0 {
		t.Fatalf("off: ayrıştırma koştu: %+v", resp)
	}
	if !r.anyText("<tool_call>") || r.visible() != resp.Text {
		t.Fatalf("off: satır muhafızı uygulandı ya da akış ≠ metin (%q vs %q)", r.visible(), resp.Text)
	}
}

// Satır muhafızı off'ta yok, commit beklemesi kalır: kısa önsöz + yapılandırılmış
// çağrı yine hiç görünmez.
func TestTextToolCallsOffKeepsCommitHold(t *testing.T) {
	g := newToolTurnGate((&gateRec{}).sink, true, offeredTextCalls(ChatRequest{Tools: []ToolSpec{{Name: "x"}}, TextToolCallsOff: true}))
	if g.textCalls != nil || !g.guard || g.committed {
		t.Fatalf("kapı: textCalls=%v guard=%v committed=%v", g.textCalls, g.guard, g.committed)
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
