package api

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// tempo_tag_scope.go — etiket DEĞERİ listesinin seçili servise daraltılması.
//
// v0.10.2635 — operator-reported: Grafana Tempo aramasında Service Name
// seçilince Span Name listesinde yalnız o servisin değil BÜTÜN span adları
// geliyor.
//
// Kök neden: Grafana değer listesini isterken diğer süzgeçleri TraceQL olarak
// `q` parametresinde yollar (`/api/v2/search/tag/name/values?q={resource.
// service.name="x"}`); uç `q`'yu hiç okumuyordu.
//
// Kapsam: yalnız servis eşitliği daraltır (`=` ve yalın seçenekli `=~
// "a|b"`); span adları operation_summary_5m'den (servis ORDER BY önekinde),
// diğer öznitelik değerleri ham örneklemeden servis süzgeciyle okunur.
// Tanınmayan her ifade daraltmaz: liste eksik değil fazla kalır.

// tempoQueryServices — SAF: q'daki servis eşitliğinin değerleri (sıralı,
// tekil). Daraltma çıkarılamıyorsa nil. Grafana'nın üç yazımı tanınır:
// `resource.service.name="a"`, `resource.service.name=~"a|b"` ve çoklu seçimde
// `(resource.service.name="a" || resource.service.name="b")`.
func tempoQueryServices(q string) []string {
	q = strings.TrimSpace(q)
	q = strings.TrimSuffix(strings.TrimPrefix(q, "{"), "}")
	if strings.TrimSpace(q) == "" || len(splitTopLevel(q, "||")) > 1 {
		return nil // üst düzey VEYA: tek servise daraltmak sonucu eksiltirdi
	}
	for _, part := range splitTopLevel(q, "&&") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "(") && strings.HasSuffix(part, ")") {
			var all []string
			anyService, usable := false, true
			for _, alt := range splitTopLevel(part[1:len(part)-1], "||") {
				vals, isService := tempoServiceClause(alt)
				anyService = anyService || isService
				usable = usable && isService && vals != nil
				all = append(all, vals...)
			}
			if !anyService {
				continue
			}
			if !usable {
				return nil // grup servis dışı bir seçenek de taşıyor
			}
			return tempoSortedCopy(all)
		}
		if vals, isService := tempoServiceClause(part); isService {
			return vals
		}
	}
	return nil
}

// tempoServiceClause — SAF: tek karşılaştırma. isService = anahtar servis adı;
// vals = eşitliğin değer(ler)i, kullanılamayan işleçte (!=, !~, gerçek regex) nil.
func tempoServiceClause(part string) (vals []string, isService bool) {
	part = strings.TrimSpace(part)
	i := strings.IndexAny(part, "=!<>")
	if i < 0 {
		return nil, false
	}
	switch strings.TrimSpace(part[:i]) {
	case "resource.service.name", ".service.name", "service.name":
	default:
		return nil, false
	}
	rest := part[i:]
	regex := strings.HasPrefix(rest, "=~")
	if !regex && !strings.HasPrefix(rest, "=") {
		return nil, true
	}
	val := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rest, "="), "~"))
	if u, err := strconv.Unquote(val); err == nil {
		val = u
	} else {
		val = strings.Trim(val, `"`)
	}
	if regex {
		return tempoPlainAlternatives(val), true
	}
	if val == "" {
		return nil, true
	}
	return []string{val}, true
}

// tempoPlainAlternatives — SAF: "a|b|c" biçimindeki yalın seçenek listesi.
// Gerçek bir düzenli ifade (joker, grup, çapa) içeriyorsa nil.
func tempoPlainAlternatives(re string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(re); i++ {
		c := re[i]
		switch {
		case c == '\\' && i+1 < len(re):
			i++
			cur.WriteByte(re[i])
		case c == '|':
			out = append(out, cur.String())
			cur.Reset()
		case strings.IndexByte(`*+?()[]{}^$`, c) >= 0:
			return nil
		default:
			cur.WriteByte(c)
		}
	}
	out = tempoSortedCopy(append(out, cur.String()))
	if len(out) == 0 {
		return nil
	}
	return out
}

// tempoServiceIn — SAF: "service_name IN (?, ?)" parçası ve argümanları.
func tempoServiceIn(services []string) (string, []any) {
	args := make([]any, len(services))
	for i, s := range services {
		args[i] = s
	}
	return "service_name IN (" + strings.TrimSuffix(strings.Repeat("?, ", len(services)), ", ") + ")", args
}

// tempoScopedNamesSQL — SAF: seçili servis(ler)in span adları, MV'den.
func tempoScopedNamesSQL(services []string) (string, []any) {
	in, args := tempoServiceIn(services)
	return fmt.Sprintf(`SELECT DISTINCT name FROM operation_summary_5m
		WHERE %s AND time_bucket >= now() - INTERVAL 24 HOUR
		ORDER BY name LIMIT %d SETTINGS max_execution_time = 5`, in, tempoTagValueMax), args
}

// tempoTagScopeKey — SAF: önbellek anahtarının servis parçası (tüm girdiler).
func tempoTagScopeKey(services []string) string {
	s := append([]string(nil), services...)
	sort.Strings(s)
	return fnvStr(strings.Join(s, "\x00"))
}
