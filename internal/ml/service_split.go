package ml

// service_split.go — tek cevaba sığmayan servis × le okumasının bölmesi. Yeni
// motor (problemdetect) ve servis yanıt süresi dedektörü ortak kullanır. Bölme
// VM'in taradığı ham örneği artırmaz: her seri tam bir parçada okunur.

import (
	"fmt"
	"slices"
	"strings"
)

// SvcCut — adları ikiye ayıran yüklem: Pos'uncu karakter Set'te mi. İki yarı
// her adı tam bir kez kapsar; listede olmayan ad da birine düşer.
type SvcCut struct {
	Pos int
	Set string
}

func (c SvcCut) Has(s string) bool {
	return len(s) > c.Pos && strings.IndexByte(c.Set, s[c.Pos]) >= 0
}

func (c SvcCut) Regex(in bool) string {
	if in {
		return fmt.Sprintf(".{%d}[%s].*", c.Pos, c.Set)
	}
	return fmt.Sprintf(".{0,%d}|.{%d}[^%s].*", c.Pos, c.Pos, c.Set)
}

// SvcCutMatchers — part'ıncı parçanın eşleyicileri (parça sayısı 1<<len(cuts)).
func SvcCutMatchers(label string, cuts []SvcCut, part int) []string {
	var out []string
	for i, c := range cuts {
		out = append(out, mRe(label, c.Regex(part&(1<<i) == 0)))
	}
	return out
}

// BestSvcCut — adları en dengeli bölen karakter konumu. Var olan bölmelerin en
// büyük parçasına bakılır.
func BestSvcCut(names []string, cuts []SvcCut) (SvcCut, bool) {
	groups := map[int][]string{}
	for _, s := range names {
		k := 0
		for i, c := range cuts {
			if !c.Has(s) {
				k |= 1 << i
			}
		}
		groups[k] = append(groups[k], s)
	}
	big := groups[0]
	for k := range 1 << len(cuts) {
		if len(groups[k]) > len(big) {
			big = groups[k]
		}
	}
	best, score := SvcCut{}, len(big)
	for pos := range 32 {
		n := map[byte]int{}
		for _, s := range big {
			if len(s) > pos && alnum(s[pos]) {
				n[s[pos]]++
			}
		}
		chars := make([]byte, 0, len(n))
		for c := range n {
			chars = append(chars, c)
		}
		slices.SortFunc(chars, func(a, b byte) int {
			if n[a] != n[b] {
				return n[b] - n[a]
			}
			return int(a) - int(b)
		})
		set, in := []byte{}, 0
		for _, c := range chars {
			if 2*(in+n[c]) <= len(big) || in == 0 {
				set, in = append(set, c), in+n[c]
			}
		}
		if worst := max(in, len(big)-in); len(set) > 0 && worst < score {
			slices.Sort(set)
			best, score = SvcCut{pos, string(set)}, worst
		}
	}
	return best, score < len(big)
}

func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
