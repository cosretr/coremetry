package provider

// tool_source_test.go — v0.10.2495 (loop-first audit dilim 1, A): araç
// çağrısının KAYNAĞI (yapılandırılmış / metinden / yok) ve finish_reason,
// tamponlu (parseOpenAIToolsChat) ve akan (StreamOpenAITools) yolda aynı
// okunur. Anthropic stop_reason aynı adlara çevrilir.

import (
	"context"
	"encoding/json"
	"testing"
)

type sourceCase struct {
	name       string
	content    string
	toolCalls  []map[string]any
	finish     string
	wantSource string
	wantFinish string
	wantCalls  int
}

func sourceCases() []sourceCase {
	call := []map[string]any{{"id": "c1", "type": "function", "function": map[string]any{"name": "query_logs", "arguments": `{"service":"checkout"}`}}}
	return []sourceCase{
		{"yapılandırılmış", "", call, "tool_calls", ToolSourceStructured, "tool_calls", 1},
		{"metinden", `<tool_call>{"name":"query_logs","arguments":{"service":"checkout"}}</tool_call>`, nil, "stop", ToolSourceText, "stop", 1},
		{"çağrı yok", "checkout p95 1830 ms.", nil, "stop", ToolSourceNone, "stop", 0},
		{"kesik cevap", "checkout p95 1830 ms ve", nil, "length", ToolSourceNone, FinishLength, 0},
		{"kesik argüman", "", []map[string]any{{"id": "c1", "type": "function", "function": map[string]any{"name": "query_logs", "arguments": `{"serv`}}}, "length", ToolSourceStructured, FinishLength, 1},
		{"finish yok", "tamam.", nil, "", ToolSourceNone, "", 0},
	}
}

func TestToolCallSourceBuffered(t *testing.T) {
	for _, tc := range sourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			msg := map[string]any{"content": tc.content}
			if tc.toolCalls != nil {
				msg["tool_calls"] = tc.toolCalls
			}
			choice := map[string]any{"message": msg}
			if tc.finish != "" {
				choice["finish_reason"] = tc.finish
			}
			body, _ := json.Marshal(map[string]any{"choices": []any{choice}})
			got, err := parseOpenAIToolsChat(body, labelOpenAI, offeredTextCalls(toolReq()))
			if err != nil {
				t.Fatal(err)
			}
			if got.ToolCallSource() != tc.wantSource || got.FinishReason != tc.wantFinish || len(got.ToolCalls) != tc.wantCalls {
				t.Fatalf("kaynak %q finish %q çağrı %d; beklenen %q %q %d", got.ToolCallSource(), got.FinishReason, len(got.ToolCalls), tc.wantSource, tc.wantFinish, tc.wantCalls)
			}
			if got.Truncated() != (tc.wantFinish == FinishLength) {
				t.Fatalf("Truncated %v", got.Truncated())
			}
		})
	}
}

func TestToolCallSourceStream(t *testing.T) {
	for _, tc := range sourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			var chunks []string
			for _, p := range splitRunes(tc.content, 6) {
				b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": p}}}})
				chunks = append(chunks, string(b))
			}
			for i, c := range tc.toolCalls {
				fn := c["function"].(map[string]any)
				b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{
					"index": i, "id": c["id"], "type": "function", "function": map[string]any{"name": fn["name"], "arguments": fn["arguments"]}}}}}}})
				chunks = append(chunks, string(b))
			}
			if tc.finish != "" {
				b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": tc.finish}}})
				chunks = append(chunks, string(b))
			}
			// Bazı sunucular son parçada finish_reason:null yollar — son boş-olmayan kalır.
			chunks = append(chunks, `{"choices":[{"delta":{},"finish_reason":null}]}`, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2}}`, "[DONE]")
			srv := sseServer(t, chunks, nil)
			r := &gateRec{}
			got, err := StreamOpenAITools(context.Background(), Config{BaseURL: srv.URL, HTTPClient: srv.Client()}, toolReq(), r.sink)
			if err != nil {
				t.Fatal(err)
			}
			if got.ToolCallSource() != tc.wantSource || got.FinishReason != tc.wantFinish || len(got.ToolCalls) != tc.wantCalls {
				t.Fatalf("kaynak %q finish %q çağrı %d; beklenen %q %q %d", got.ToolCallSource(), got.FinishReason, len(got.ToolCalls), tc.wantSource, tc.wantFinish, tc.wantCalls)
			}
		})
	}
}

func TestAnthropicFinishReason(t *testing.T) {
	for in, want := range map[string]string{"max_tokens": FinishLength, "end_turn": "stop", "stop_sequence": "stop", "tool_use": "tool_calls", "": "", "pause_turn": "pause_turn"} {
		if got := anthropicFinishReason(in); got != want {
			t.Fatalf("%q → %q, beklenen %q", in, got, want)
		}
	}
	got, err := parseAnthropicToolsChat([]byte(`{"content":[{"type":"text","text":"yarım"}],"stop_reason":"max_tokens","usage":{}}`))
	if err != nil || !got.Truncated() || got.ToolCallSource() != ToolSourceNone {
		t.Fatalf("anthropic: %+v err=%v", got, err)
	}
}
