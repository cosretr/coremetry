package copilot

// code_answer.go — "Kodu da incele" cevabının kod parçaları (operatör,
// 2026-12-17: "Kod incelemesinde kod bloğunu ve tavsiye edilen iyileştirmeyi de
// göstersin"). Model "Kod bulgusu"nda dosya:satır yazar, kodun kendisini SUNUCU
// okuduğu pencereden ekler (devops FindingQuote); "Önerilen düzeltme" bloğu
// modelindir. Çitli bloklar bölüm ayrıştırmasından önce metinden kaldırılır ki
// kodun içindeki bir satır başlık sanılmasın. FE ikizi lib/codeAnswer.ts.

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	tnFixRe       = regexp.MustCompile(`(?im)^[ \t]*(?:[*_#>-]+[ \t]*)*önerilen[ \t]+düzeltme[ \t]*(?:\*\*|__)?[ \t]*:[ \t]*(?:\*\*|__)?`)
	fenceTokenRe  = regexp.MustCompile("\x00F(\\d+)\x00")
	codeHeadRes   = []*regexp.Regexp{tnKararRe, tcLogsRe, tcRefsRe, tnFixRe, tnNextRe}
	codeNoQuoteRe = regexp.MustCompile(`(?i)çözülemedi`)
)

func isFenceLine(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "```") }

// liftFences — SAF: çitli bloklar kendi satırında bir jetona döner; gövdeler
// (çit satırları dahil) sırayla döner. Kapanmamış çit metnin sonuna kadardır.
func liftFences(s string) (string, []string) {
	if !strings.Contains(s, "```") {
		return s, nil
	}
	lines := strings.Split(s, "\n")
	var out, blocks []string
	for i := 0; i < len(lines); i++ {
		if !isFenceLine(lines[i]) {
			out = append(out, lines[i])
			continue
		}
		j := i + 1
		for j < len(lines) && !isFenceLine(lines[j]) {
			j++
		}
		end := min(j+1, len(lines))
		out = append(out, "\x00F"+strconv.Itoa(len(blocks))+"\x00")
		blocks = append(blocks, strings.Join(lines[i:end], "\n"))
		i = end - 1
	}
	return strings.Join(out, "\n"), blocks
}

// splitFences — SAF: bölüm metni → (düzyazı, ilk kod bloğu).
func splitFences(part string, blocks []string) (prose, block string) {
	for _, m := range fenceTokenRe.FindAllStringSubmatch(part, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n < len(blocks) && block == "" {
			block = blocks[n]
		}
	}
	return tnFlat(fenceTokenRe.ReplaceAllString(part, "")), block
}

// unliftFlat — kod bölümü dışındaki jeton: içerik düz metin olarak geri döner
// (bilgi atılmaz; çit satırları düşer).
func unliftFlat(s string, blocks []string) string {
	if len(blocks) == 0 {
		return s
	}
	return fenceTokenRe.ReplaceAllStringFunc(s, func(t string) string {
		n, err := strconv.Atoi(fenceTokenRe.FindStringSubmatch(t)[1])
		if err != nil || n >= len(blocks) {
			return ""
		}
		var keep []string
		for _, l := range strings.Split(blocks[n], "\n") {
			if !isFenceLine(l) {
				keep = append(keep, l)
			}
		}
		return strings.Join(strings.Fields(strings.Join(keep, " ")), " ")
	})
}

// WithFindingQuote — SAF: "Kod bulgusu" bölümünün altına kaynağın kendisini
// koyar. quote, bulgunun düzyazısından kod bloğu kurar ("" → cevap aynen).
// Modelin bu bölüme yazdığı blok düşer: alıntı kaynaktan gelir.
func WithFindingQuote(answer string, quote func(finding string) string) string {
	if !tnCodeRe.MatchString(answer) {
		return answer
	}
	text, blocks := liftFences(answer)
	m := tnCodeRe.FindStringIndex(text)
	if m == nil {
		return answer
	}
	end := len(text)
	for _, re := range codeHeadRes {
		if h := re.FindStringIndex(text[m[1]:]); h != nil && m[1]+h[0] < end {
			end = m[1] + h[0]
		}
	}
	prose := strings.TrimSpace(fenceTokenRe.ReplaceAllString(text[m[1]:end], ""))
	if prose == "" || codeNoQuoteRe.MatchString(prose) {
		return answer
	}
	q := quote(prose)
	if q == "" {
		return answer
	}
	out := text[:m[1]] + " " + prose + "\n" + q + "\n"
	if rest := strings.TrimLeft(text[end:], "\n"); rest != "" {
		out += rest
	}
	out = fenceTokenRe.ReplaceAllStringFunc(out, func(t string) string {
		n, err := strconv.Atoi(fenceTokenRe.FindStringSubmatch(t)[1])
		if err != nil || n >= len(blocks) {
			return ""
		}
		return blocks[n]
	})
	return strings.TrimRight(out, "\n")
}
