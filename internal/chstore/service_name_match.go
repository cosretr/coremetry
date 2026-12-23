package chstore

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// service_name_match.go — v0.10.2685: servis adı eşleşmesinin TEK kuralı.
//
//	"overview"   → alt-dize (büyük/küçük harf duyarsız)
//	"shop*"      → joker, adın tamamı (* herhangi dizi, ? tek karakter)
//	"shpbff"     → sıralı harf (OpenShift konsolu gibi): harfler adda bu
//	               sırayla geçiyorsa; her zaman alt-dize sonuçlarından SONRA
//
// Seçici (acache / bellekteki ad kümesi) ve /services listesi (CH) aynı
// kuralı kullanır; seçicinin bulduğu adı liste de bulur.

const (
	// serviceFuzzyMinRunes — iki harf neredeyse her ada uyar (gürültü).
	serviceFuzzyMinRunes = 3
	serviceFuzzyMaxRunes = 64
)

// ServiceNameFuzzyPattern — SAF: sıralı harf eşleşmesinin joker hali
// ("abc" → "*a*b*c*"). Boşluklar atlanır. Joker içeren, çok kısa ya da çok
// uzun sorguda "" (sıralı harf eşleşmesi yok).
func ServiceNameFuzzyPattern(q string) string {
	if strings.ContainsAny(q, "*?") {
		return ""
	}
	q = stripSpaces(q)
	if n := utf8.RuneCountInString(q); n < serviceFuzzyMinRunes || n > serviceFuzzyMaxRunes {
		return ""
	}
	var b strings.Builder
	for _, r := range q {
		b.WriteByte('*')
		b.WriteRune(r)
	}
	b.WriteByte('*')
	return b.String()
}

func stripSpaces(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// serviceNameLike — joker kalıbı → ILIKE argümanı. `_` ve `%` addaki gerçek
// karakterlerdir (kaçırılır), joker değil.
var serviceNameLike = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `*`, `%`, `?`, `_`)

// serviceNameCond — /services listesinin ad koşulu (sayım, MV ve ham yol
// aynı koşulu kullanır; ayrışırsa sayfa sayısı satırlarla tutmaz).
func serviceNameCond(match string) (cond string, arg any) {
	if strings.ContainsAny(match, "*?") {
		return "service_name ILIKE ?", serviceNameLike.Replace(match)
	}
	return "positionCaseInsensitive(service_name, ?) > 0", match
}

// SortServiceNamesByFuzzy — SAF: sıralı harf eşleşmelerini en DAR pencereye
// göre dizer ("shpbff": shop-bff, shop-overview-bff'ten önce); eşitlikte
// gelen sıra (acache: sıklık) korunur.
func SortServiceNamesByFuzzy(names []string, q string) {
	needle := []rune(strings.ToLower(stripSpaces(q)))
	span := make(map[string]int, len(names))
	for _, n := range names {
		span[n] = fuzzySpan([]rune(strings.ToLower(n)), needle)
	}
	sort.SliceStable(names, func(a, b int) bool { return span[names[a]] < span[names[b]] })
}

// fuzzySpan — needle'ı sırayla içeren en kısa pencerenin boyu; yoksa çok büyük.
func fuzzySpan(name, needle []rune) int {
	best := 1 << 30
	if len(needle) == 0 {
		return best
	}
	for i := range name {
		if name[i] != needle[0] {
			continue
		}
		k := 0
		for j := i; j < len(name) && k < len(needle); j++ {
			if name[j] == needle[k] {
				k++
			}
			if k == len(needle) {
				best = min(best, j-i+1)
			}
		}
	}
	return best
}
