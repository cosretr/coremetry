package chstore

import "testing"

// v0.10.2533 (chat-improvement dilim 6) — linkCheck: alan yok / boş /
// bilinmeyen = on; yazılı off her kuşakta okunur; SetCosreConversation boş
// değeri varsayılana çeker.
func TestCosreLinkCheckParse(t *testing.T) {
	if d := DefaultCosreConversation(); d.LinkCheck != CosreLinkCheckOn {
		t.Fatalf("varsayılan %q", d.LinkCheck)
	}
	for blob, want := range map[string]string{
		`{"defaultsRev":2,"state":true}`:                     CosreLinkCheckOn,
		`{"defaultsRev":2,"state":true,"linkCheck":""}`:      CosreLinkCheckOn,
		`{"defaultsRev":2,"state":true,"linkCheck":"maybe"}`: CosreLinkCheckOn,
		`{"defaultsRev":2,"state":true,"linkCheck":"off"}`:   CosreLinkCheckOff,
		`{"state":true,"linkCheck":"off"}`:                   CosreLinkCheckOff, // kuşak listesinde değil: eski blobda da okunur
	} {
		got, ok := parseCosreConversation([]byte(blob))
		if !ok || got.LinkCheck != want {
			t.Errorf("%s → %q, beklenen %q", blob, got.LinkCheck, want)
		}
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	c := DefaultCosreConversation()
	c.LinkCheck = ""
	SetCosreConversation(c)
	if got := CurrentCosreConversation().LinkCheck; got != CosreLinkCheckOn {
		t.Errorf("boş değer varsayılana çekilmeli: %q", got)
	}
}
