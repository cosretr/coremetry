// Package nsglob — namespace süzgecinde joker (v0.10.2690, operatör: "chat
// yazınca … tüm namespace'ler gelmiyor, illa bir tane seçmek gerekiyor").
// "chat*" / "*chat*" birden çok namespace'i seçer; '*' içermeyen değer tek
// namespace'tir ve eskisi gibi birebir eşleşir. SAF; pod envanteri (PromQL)
// ve kapsama listesi (bellek) aynı kuralı buradan okur.
package nsglob

import (
	"regexp"
	"strings"
)

// IsPattern — değer joker mi.
func IsPattern(s string) bool { return strings.Contains(s, "*") }

// Valid — joker en az iki harf taşır: tek başına "*" süzgeç değil, bütün
// cluster'ı "kapsamlı" sorguya sokardı.
func Valid(s string) bool {
	return !IsPattern(s) || len(strings.ReplaceAll(s, "*", "")) >= 2
}

// Regex — PromQL namespace=~ değeri (tam çapalı; '*' dışındaki her karakter
// kaçışlı). Kubernetes adları küçük harflidir, desen de küçültülür.
func Regex(s string) string {
	parts := strings.Split(strings.ToLower(s), "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return strings.Join(parts, ".*")
}

// Match — boş süzgeç her şeyi, jokersiz süzgeç yalnız aynı adı seçer.
func Match(filter, ns string) bool {
	if filter == "" || filter == ns {
		return true
	}
	if !IsPattern(filter) {
		return false
	}
	parts := strings.Split(strings.ToLower(filter), "*")
	ns = strings.ToLower(ns)
	first, last := parts[0], parts[len(parts)-1]
	if len(ns) < len(first)+len(last) || !strings.HasPrefix(ns, first) || !strings.HasSuffix(ns, last) {
		return false
	}
	rest := ns[len(first) : len(ns)-len(last)]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(rest, p)
		if i < 0 {
			return false
		}
		rest = rest[i+len(p):]
	}
	return true
}
