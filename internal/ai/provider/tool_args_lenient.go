package provider

// tool_args_lenient.go — v0.10.2495 (loop-first audit dilim 1, düzeltme 3;
// cosre_conversation.toolTransport = v2): tamponlu yol `function.arguments`
// alanını NESNE olarak da kabul eder. Akış yolu bunu v0.10.1273'ten beri
// yapıyor (tools_stream.go feedToolCall: dize değilse ham bayt); tamponlu yol
// aynı yanıtı "cannot unmarshal object" hatasıyla bitiriyordu.
//
// Nesne gelirse Input = nesnenin ham baytı; Raw yeniden oynatma için
// arguments DİZEYE çevrilmiş olarak saklanır (openai şeması dize ister; akış
// yolunun sentezlediği gövdeyle aynı şekil). Diğer alanlar (Gemini
// extra_content) Raw'da aynen kalır.

import (
	"bytes"
	"encoding/json"
	"errors"
)

// decodeToolCallLenient — SAF: tek tool_call öğesi → ToolCall.
func decodeToolCallLenient(rawCall json.RawMessage) (ToolCall, error) {
	var tc struct {
		ID       string `json:"id"`
		Function struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"function"`
	}
	if err := json.Unmarshal(rawCall, &tc); err != nil {
		return ToolCall{}, err
	}
	args := bytes.TrimSpace(tc.Function.Arguments)
	raw := rawCall
	var input string
	switch {
	case len(args) == 0 || string(args) == "null":
		input = ""
	case args[0] == '"':
		if err := json.Unmarshal(args, &input); err != nil {
			return ToolCall{}, err
		}
	case args[0] == '{':
		input = string(args)
		raw = rawWithStringArgs(rawCall, input)
	default:
		return ToolCall{}, errors.New("function.arguments ne dize ne nesne")
	}
	if input == "" {
		input = "{}"
	}
	return ToolCall{ID: tc.ID, Name: tc.Function.Name, Input: json.RawMessage(input), Raw: raw}, nil
}

// rawWithStringArgs — ham öğenin function.arguments alanını dizeye çevirir;
// çözülemezse ham öğe aynen.
func rawWithStringArgs(rawCall json.RawMessage, args string) json.RawMessage {
	var top map[string]json.RawMessage
	if json.Unmarshal(rawCall, &top) != nil {
		return rawCall
	}
	var fn map[string]json.RawMessage
	if json.Unmarshal(top["function"], &fn) != nil {
		return rawCall
	}
	s, _ := json.Marshal(args)
	fn["arguments"] = s
	fb, err := json.Marshal(fn)
	if err != nil {
		return rawCall
	}
	top["function"] = fb
	out, err := json.Marshal(top)
	if err != nil {
		return rawCall
	}
	return out
}
