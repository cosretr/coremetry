package mcptools

import (
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2571 (operatör 2026-12-05: "Bir servis için HTTP status code veya
// HTTP Response code veya HTTP code gibi farklı attribute'lar olabilir") —
// tipli http_status kolonu ingest'te yalnız iki OTel adından dolar
// (otlp/semconv.go: http.response.status_code, http.status_code). Kodu özel
// adla yazan servis ("http.code", "response.code", "responseCode") o kolonda
// 0 kalır ve http_status araması onu kaçırırdı. find_traces kapsamın anahtar
// kataloğundan HTTP koduna benzeyen anahtarları bulur ve kodu tipli kolon
// VEYA bu anahtarlardan birinde arar. Ad uydurulmaz: yalnız katalogda olan.

// httpStatusKeyMax — OR grubuna giren özel anahtar tavanı.
const httpStatusKeyMax = 6

// httpStatusKeyExclude — HTTP kelimesini taşıyan ama kod olmayan anahtarlar
// (durum metni / nedeni, yöntem, rota, boyut…) ve gRPC durumu.
var httpStatusKeyExclude = []string{"text", "reason", "phrase", "message", "msg", "method", "route", "url",
	"target", "path", "body", "size", "length", "header", "duration", "time", "grpc", "rpc", "class", "family"}

// httpStatusAttrKey — SAF: anahtar HTTP durum kodunu taşıyor gibi mi.
// Kural: (http | response | resp) VE (status | code); tipli kolonun iki
// kaynağı hariç (kolon zaten arar). Yalnız "status_code" gibi HTTP'siz ad
// BİLEREK dışarıda: iş durum kodu da olabilir.
func httpStatusAttrKey(key string) bool {
	k := strings.ToLower(stripAttrScope(key))
	if k == "http.response.status_code" || k == "http.status_code" {
		return false
	}
	if !(strings.Contains(k, "http") || strings.Contains(k, "resp")) {
		return false
	}
	if !(strings.Contains(k, "status") || strings.Contains(k, "code")) {
		return false
	}
	for _, x := range httpStatusKeyExclude {
		if strings.Contains(k, x) {
			return false
		}
	}
	return true
}

// httpStatusAttrKeys — SAF: katalogdan HTTP kodu anahtarları (tekil, sıralı, ≤ tavan).
func httpStatusAttrKeys(catalog []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range catalog {
		if httpStatusAttrKey(k) && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	if len(out) > httpStatusKeyMax {
		out = out[:httpStatusKeyMax]
	}
	return out
}

// httpStatusLeaf — SAF: normalize değer ("500" | "5xx") → anahtar üzerinde
// TEK yaprak. Okuyucu iç içe grubu bir seviyede keser (chstore
// buildGroupFragment), o yüzden sınıf iki yapraklı aralık değil tek regex:
// "5xx" → ^(?:5\d\d)$ (toString ile tipli kolon ve String attribute aynı).
func httpStatusLeaf(key, norm string) chstore.FilterExpr {
	if len(norm) == 3 && strings.HasSuffix(norm, "xx") {
		return chstore.FilterExpr{Key: key, Op: "=~", Values: []string{norm[:1] + `\d\d`}}
	}
	return chstore.FilterExpr{Key: key, Op: "=", Values: []string{norm}}
}

// httpStatusGroup — SAF: tipli kolon VEYA özel anahtarlardan biri (düz OR).
func httpStatusGroup(norm string, keys []string) chstore.FilterGroup {
	g := chstore.FilterGroup{Join: "OR", Filters: []chstore.FilterExpr{httpStatusLeaf(qtHTTPStatusKey, norm)}}
	for _, k := range keys {
		g.Filters = append(g.Filters, httpStatusLeaf(k, norm))
	}
	return g
}
