package api

// chat_plain_answer.go — kısa cevap sınıflarında (durum, hata, kıyas) başlık
// satırı kalmaz. Gerçek model doğru veriyi kalın başlıklı rapor düzeninde
// yazıyordu (2027-01-01). Metin silinmez, yalnız başlık işareti düşer.

import (
	"context"
	"regexp"
	"strings"
)

var (
	headingLineRe = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.+?)\s*#*\s*$`)
	boldLineRe    = regexp.MustCompile(`^\s*(?:\*\*|__)([^*_]{2,80}?):?(?:\*\*|__):?\s*$`)
)

// plainHeadings — SAF: "## Hatalar" ve tek başına "**Hatalar**" → "Hatalar:".
// Kod çitinin içi aynen.
func plainHeadings(text string) string {
	if !strings.Contains(text, "#") && !strings.Contains(text, "**") && !strings.Contains(text, "__") {
		return text
	}
	lines, fence := strings.Split(text, "\n"), false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if fence {
			continue
		}
		m := headingLineRe.FindStringSubmatch(l)
		if m == nil {
			m = boldLineRe.FindStringSubmatch(l)
		}
		if m != nil {
			lines[i] = strings.TrimRight(strings.Trim(m[1], "*_ "), ":") + ":"
		}
	}
	return strings.Join(lines, "\n")
}

// plainShortAnswer — turun sınıfı kısa cevapsa başlıkları düzler.
func plainShortAnswer(ctx context.Context, text string) string {
	t := answerStyleFrom(ctx)
	if t == nil || !t.on {
		return text
	}
	switch class, _ := t.snapshot(); class {
	case classStatus, classErrorHunt, classCompare:
		return plainHeadings(text)
	}
	return text
}
