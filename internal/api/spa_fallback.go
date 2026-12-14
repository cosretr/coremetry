package api

import (
	"net/http"
	"strings"
)

// spa_fallback.go — SPA'nın index.html geri düşüşü kime verilmez.
//
// v0.10.2635 — operator-reported: Grafana (12.4) Tempo datasource sorguları
// "invalid character '<' looking for beginning of value" ve "proto:
// TraceByIDResponse: wiretype end group for non-group" verdi; ikisi de 200
// dönen gövdenin HTML olduğunu söyler. v0.10.2634 yalnız /tempo/ önekini
// kapatmıştı; datasource URL'i başka bir yola bakıyorsa (/Tempo, bir arayüz
// yolu …) istek yine SPA'ya düşüp index.html alıyordu.
//
// Kural: index.html yalnız HTML kabul eden isteğe verilir. İstek açıkça başka
// bir tür istiyorsa (Accept: application/json, application/protobuf) bu bir
// tarayıcı gezintisi değil, bir API istemcisidir: 404 + JSON alır.

// spaAcceptsHTML — SAF: boş Accept, */* ve text/html HTML kabul eder
// (tarayıcı gezintisi, curl, sağlık yoklaması); yalnız başka türler sayan
// istek etmez.
func spaAcceptsHTML(accept string) bool {
	a := strings.ToLower(strings.TrimSpace(accept))
	return a == "" || strings.Contains(a, "text/html") || strings.Contains(a, "application/xhtml") ||
		strings.Contains(a, "*/*")
}

// spaAPIPath — SAF: JSON konuşan önekler; bunlar hiçbir Accept ile HTML almaz.
func spaAPIPath(p string) bool {
	return strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/v1/")
}

// spaRefuseHTML — index.html verilmeyecekse cevabı yazar ve true döner.
func spaRefuseHTML(w http.ResponseWriter, r *http.Request) bool {
	if spaAPIPath(r.URL.Path) {
		http.NotFound(w, r)
		return true
	}
	if spaAcceptsHTML(r.Header.Get("Accept")) {
		return false
	}
	w.Header().Set("Cache-Control", spaCacheNever)
	writeJSONError(w, http.StatusNotFound, "no API at "+r.Method+" "+r.URL.Path+
		": this path serves the Coremetry web UI (Grafana Tempo datasource URL must end with /tempo)")
	return true
}
