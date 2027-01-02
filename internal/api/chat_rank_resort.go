package api

// chat_rank_resort.go — modelin yazdığı sıralama tablosunun sırası.
//
// "En çok hata veren servisler" cevabında tablo 325, 168, 83, 92, 125 sırasıyla
// geldi. Araç okunduğunda tabloyu sunucu yazar (chat_rank_tail.go); model
// tabloyu kendisi yazarsa satırlar sorulan ölçüye göre yeniden dizilir ve
// numaralanır. Değerlere dokunulmaz; sayısı okunamayan tek satır varsa tablo aynen kalır.

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	rankTableSepRe = regexp.MustCompile(`^\s*\|?\s*:?-{2,}`)
	rankCountHead  = regexp.MustCompile(`^(hata adedi|hata sayısı|hata|hatalar|hatalı istek|errors?)$`)
	rankRateHead   = regexp.MustCompile(`^(hata oranı|oran|hata %|error rate)$`)
)

func rankCells(line string) []string {
	cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(strings.ReplaceAll(cells[i], "*", ""))
	}
	return cells
}

// rankNumber — SAF: "1.234" → 1234, "%2,80" → 2.8.
func rankNumber(s string, rate bool) (float64, bool) {
	s = strings.Trim(strings.TrimSpace(s), "% ")
	if rate {
		s = strings.ReplaceAll(s, ",", ".")
	} else {
		s = strings.NewReplacer(".", "", ",", "", " ", "").Replace(s)
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// resortRankTables — SAF: soru hata sıralamasıysa numaralı tablolar azalan
// dizilir; aksi hâlde metin aynen.
func resortRankTables(question, text string) string {
	toks := guidedTokens(normalizeGuidedMsg(question))
	if !strings.Contains(text, "|") || !hasTok(toks, "en") || !worstErrorWord(toks) {
		return text
	}
	byRate := tokenHasPrefix(toks, "oran", "yüzde")
	lines := strings.Split(text, "\n")
	for i := 0; i+2 < len(lines); i++ {
		if !strings.Contains(lines[i], "|") || !rankTableSepRe.MatchString(lines[i+1]) {
			continue
		}
		head := rankCells(lines[i])
		if h := normalizeGuidedMsg(head[0]); h != "sıra" && h != "#" {
			continue
		}
		col := -1
		for c, h := range head {
			h = normalizeGuidedMsg(h)
			if byRate && rankRateHead.MatchString(h) || !byRate && rankCountHead.MatchString(h) {
				col = c
				break
			}
		}
		end := i + 2
		for end < len(lines) && strings.Contains(lines[end], "|") {
			end++
		}
		if col > 0 {
			sortRankRows(lines[i+2:end], col, byRate)
		}
		i = end - 1
	}
	return strings.Join(lines, "\n")
}

func sortRankRows(rows []string, col int, rate bool) {
	type row struct {
		line string
		v    float64
	}
	list := make([]row, 0, len(rows))
	for n, l := range rows {
		cells := rankCells(l)
		if len(cells) <= col || strings.TrimSuffix(cells[0], ".") != strconv.Itoa(n+1) {
			return
		}
		v, ok := rankNumber(cells[col], rate)
		if !ok {
			return
		}
		list = append(list, row{l, v})
	}
	if sort.SliceIsSorted(list, func(a, b int) bool { return list[a].v > list[b].v }) {
		return
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].v > list[b].v })
	for n, r := range list {
		old := strings.TrimSuffix(rankCells(r.line)[0], ".")
		rows[n] = strings.Replace(r.line, old, strconv.Itoa(n+1), 1)
	}
}
