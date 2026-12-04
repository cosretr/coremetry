package chstore

// question_channel_test.go — v0.10.2540: soru kanalı linki doğrulama tablosu
// ve notify_policy blob'una bağlanışı (PUT kapısı + okuma normalize).

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateQuestionChannelURL(t *testing.T) {
	ok := []string{
		"",
		"   ",
		"https://zoom.example.test/launch/chat?jid=abc%40xmpp.example.test",
		"http://zoom.example.test/j/123",
		"HTTPS://zoom.example.test/j/123",
		"https://zoom.example.test/j/1?a=1&b='x'",
		"  https://zoom.example.test/j/1  ",
		"https://zoom.example.test:8443/path_(x)",
	}
	for _, s := range ok {
		if err := ValidateQuestionChannelURL(s); err != nil {
			t.Errorf("%q reddedildi: %v", s, err)
		}
	}
	bad := []string{
		"javascript:alert(1)",
		"JavaScript:alert(1)",
		"data:text/html,<b>x</b>",
		"mailto:team@example.test",
		"ftp://zoom.example.test/x",
		"zoom.example.test/j/1",
		"/settings",
		"https://",
		"https:zoom.example.test",
		"https://zoom.example.test/a b",
		"https://zoom.example.test/a\nb",
		"https://zoom.example.test/\"onmouseover=\"x",
		"https://zoom.example.test/<script>",
		"https://zoom.example.test/a|b",
		"https://zoom.example.test/a>b",
		"https://zoom.example.test/" + strings.Repeat("a", QuestionChannelURLMax),
	}
	for _, s := range bad {
		if ValidateQuestionChannelURL(s) == nil {
			t.Errorf("%q kabul edildi", s)
		}
	}
}

func TestNotifyPolicyQuestionChannelURL(t *testing.T) {
	p := DefaultNotifyPolicy()
	if p.QuestionChannelURL != "" {
		t.Fatal("varsayılan boş olmalı (bildirimler değişmez)")
	}
	p.QuestionChannelURL = "javascript:alert(1)"
	if ValidateNotifyPolicy(p) == nil {
		t.Fatal("PUT kapısı geçersiz linki reddetmeli")
	}
	p.QuestionChannelURL = " https://zoom.example.test/j/1 "
	if err := ValidateNotifyPolicy(p); err != nil {
		t.Fatalf("geçerli link reddedildi: %v", err)
	}
	if got := NormalizeNotifyPolicy(p).QuestionChannelURL; got != "https://zoom.example.test/j/1" {
		t.Fatalf("normalize kırpmalı: %q", got)
	}
	// Okuma tarafı: bozuk kayıt "" olur.
	d, err := decodeNotifyPolicy([]byte(`{"questionChannelUrl":"data:text/html,x"}`))
	if err != nil || d.QuestionChannelURL != "" {
		t.Fatalf("bozuk kayıt temizlenmeli: %+v %v", d.QuestionChannelURL, err)
	}
	// Boşken blob'a alan yazılmaz (omitempty — eski blob bayt bayt).
	raw, _ := json.Marshal(NormalizeNotifyPolicy(DefaultNotifyPolicy()))
	if strings.Contains(string(raw), "questionChannelUrl") {
		t.Fatalf("boş alan blob'a girmemeli: %s", raw)
	}
}
