package api

// chat_read_values.go — bu turda OKUNAN ölçümler sonraki turun kanıtıdır.
//
// Grounded yalnız modelin cevaba yazdığı değerleri taşıyordu; araçtan okunup
// cevaba girmeyen değer ("peki p95 kaçtı?") sonraki turda kanıtsız sayılıyordu.
// Burada yalnız sayılar taşınır, metin ve kimlik taşınmaz.

import (
	"regexp"
	"strings"
)

const (
	readValuesMax = 160
	readValuesTop = 64 * 1024 // gövdenin taranan başı
)

// readValueRe — bağımsız sayı; kimlik, sürüm ve tarih parçası değil.
var readValueRe = regexp.MustCompile(`(^|[\s"':=(>,\[%])(%?\d{1,12}(?:[.,]\d{1,9})*(?:\s?(?:ms|sn|dk|s|%))?)($|[\s"')\],;}<]|[.](?:\s|$))`)

// readValuesOf — SAF: araç gövdesindeki farklı ölçümler (geliş sırası).
func readValuesOf(have []string, content string) []string {
	if len(content) > readValuesTop {
		content = content[:readValuesTop]
	}
	seen := make(map[string]bool, len(have))
	for _, v := range have {
		seen[v] = true
	}
	for len(have) < readValuesMax {
		m := readValueRe.FindStringSubmatchIndex(content)
		if m == nil {
			break
		}
		v := strings.TrimSpace(content[m[4]:m[5]])
		content = content[m[5]:] // kapanış ayracı sıradaki sayının açılışı olabilir
		if !seen[v] && v != "0" {
			seen[v] = true
			have = append(have, v)
		}
	}
	return have
}
