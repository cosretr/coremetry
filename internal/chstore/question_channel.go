package chstore

// question_channel.go — v0.10.2540 (operatör 2026-12-04): bildirimi alan
// ekiplerin sorular için katılacağı sohbet kanalının linki
// (notify_policy.questionChannelUrl). Doğrulama SAF ve iki yerde koşar:
// PUT kapısı (ValidateNotifyPolicy, hata operatöre döner) ve okuma tarafı
// (NormalizeNotifyPolicy, bozuk kayıt "" olur — bildirime asla girmez).

import (
	"fmt"
	"net/url"
	"strings"
)

// QuestionChannelURLMax — makul tavan (Zoom katılım linkleri ~100 karakter).
const QuestionChannelURLMax = 512

// questionURLForbidden — RFC 3986'da çıplak yeri olmayan ve kanal
// biçimlerini (HTML özniteliği, Slack <url|metin>, markdown [](url))
// bozabilecek karakterler. Boşluk ve denetim karakterleri ayrıca reddedilir.
const questionURLForbidden = "<>\"`{}|\\^"

// ValidateQuestionChannelURL — SAF: "" geçer; aksi halde http(s) şemalı,
// host'lu mutlak URL, en çok QuestionChannelURLMax karakter, boşluk /
// denetim karakteri / questionURLForbidden yok. javascript:, data:, mailto:
// ve göreli yollar reddedilir.
func ValidateQuestionChannelURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if len(s) > QuestionChannelURLMax {
		return fmt.Errorf("questionChannelUrl: at most %d characters", QuestionChannelURLMax)
	}
	for _, r := range s {
		if r <= 0x20 || r == 0x7f || strings.ContainsRune(questionURLForbidden, r) {
			return fmt.Errorf("questionChannelUrl: invalid character %q", r)
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("questionChannelUrl: %v", err)
	}
	if sc := strings.ToLower(u.Scheme); sc != "http" && sc != "https" {
		return fmt.Errorf("questionChannelUrl must be an absolute http(s) URL")
	}
	if u.Host == "" || u.Opaque != "" {
		return fmt.Errorf("questionChannelUrl must be an absolute http(s) URL")
	}
	return nil
}
