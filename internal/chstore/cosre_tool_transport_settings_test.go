package chstore

// cosre_tool_transport_settings_test.go — v0.10.2495: toolTransport blob alanı.
// Blob yok / alan yok / bilinmeyen değer = varsayılan (v0.10.2497: v2); kuşağı
// damgalı blobda yazılı v1 okunur; Set geçersizi varsayılana çeker.

import "testing"

func TestCosreConversationToolTransport(t *testing.T) {
	for raw, want := range map[string]string{
		``:                                       CosreToolTransportV2,
		`{"state":true}`:                         CosreToolTransportV2,
		`{"toolTransport":"v2"}`:                 CosreToolTransportV2,
		`{"defaultsRev":1,"toolTransport":"v1"}`: CosreToolTransportV1,
		`{"defaultsRev":1,"toolTransport":"jank"}`: CosreToolTransportV2,
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.ToolTransport != want {
			t.Errorf("%q → %q (ok=%v), want %q", raw, c.ToolTransport, ok, want)
		}
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	SetCosreConversation(CosreConversation{ToolTransport: "x"})
	if CurrentCosreConversation().ToolTransport != CosreToolTransportV2 {
		t.Fatal("Set geçersiz kipi varsayılana (v2) çekmeli")
	}
}
