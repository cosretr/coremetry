package chstore

// cosre_tool_transport_settings_test.go — v0.10.2495: toolTransport blob alanı.
// Blob yok / alan yok / bilinmeyen değer = v1; v2 okunur; Set geçersizi v1'e çeker.

import "testing"

func TestCosreConversationToolTransport(t *testing.T) {
	for raw, want := range map[string]string{
		``:                         CosreToolTransportV1,
		`{"state":true}`:           CosreToolTransportV1,
		`{"toolTransport":"v2"}`:   CosreToolTransportV2,
		`{"toolTransport":"v1"}`:   CosreToolTransportV1,
		`{"toolTransport":"jank"}`: CosreToolTransportV1,
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.ToolTransport != want {
			t.Errorf("%q → %q (ok=%v), want %q", raw, c.ToolTransport, ok, want)
		}
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	SetCosreConversation(CosreConversation{ToolTransport: "x"})
	if CurrentCosreConversation().ToolTransport != CosreToolTransportV1 {
		t.Fatal("Set geçersiz kipi v1'e çekmeli")
	}
}
