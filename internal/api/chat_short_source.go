package api

// chat_short_source.go — v2 sohbetin kaynak cevapları (wiki, belge, tablo) kısa
// düz metindir; model alışkanlıkla rapor kalıbı yazarsa kalıbı sunucu soyar.
// İçerik cümlelerine dokunulmaz.

import (
	"context"
	"regexp"
	"strings"
)

var (
	shortSummaryRe = regexp.MustCompile(`(?i)^(?:\*\*\s*(?:özet|ozet|kısaca|tl;dr)\s*:?\s*\*\*\s*:?|(?:özet|kısaca|tl;dr)\s*:)\s*`)
	shortHeadingRe = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*#*$`)
	shortBoxRe     = regexp.MustCompile(`^>\s*\[![^\]\s]{2,12}\]\s*`)
)

// shortSourceText — v1'de yalnız kırpma (bayt bayt eski).
func shortSourceText(ctx context.Context, raw string) string {
	raw = strings.TrimSpace(raw)
	if !cosreV2Marked(ctx) {
		return raw
	}
	return dropReportShape(raw)
}

// dropReportShape — SAF: "**Özet:**" etiketi, ### başlık işareti ve > [!TIP]
// kutusu düz metne döner; kod bloğunun içi aynen kalır.
func dropReportShape(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	fence, box := false, false
	for i, ln := range lines {
		if strings.HasPrefix(strings.TrimSpace(ln), "```") {
			fence = !fence
		}
		if fence {
			out = append(out, ln)
			continue
		}
		if i == 0 {
			ln = shortSummaryRe.ReplaceAllString(ln, "")
		}
		if m := shortHeadingRe.FindStringSubmatch(ln); m != nil {
			ln = "**" + strings.Trim(m[1], "* ") + "**"
		}
		switch {
		case shortBoxRe.MatchString(ln):
			box = true
			if ln = shortBoxRe.ReplaceAllString(ln, ""); ln == "" {
				continue
			}
		case box && strings.HasPrefix(ln, ">"):
			ln = strings.TrimSpace(strings.TrimPrefix(ln, ">"))
		default:
			box = false
		}
		out = append(out, ln)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
