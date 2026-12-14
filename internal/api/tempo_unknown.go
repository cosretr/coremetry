package api

import (
	"net/http"
	"strings"
)

// v0.10.2634 — kayıtlı olmayan /tempo/* yolu ASLA HTML dönmez.
//
// Operator-reported (2026-12-14): Grafana'da Tempo datasource sorgusu
// "invalid character '<' looking for beginning of value" verdi. Kayıtlı
// olmayan /tempo/* yolu mux'ta "/" kalıbına, yani SPA'ya düşüyor ve 200 +
// index.html alıyordu (spaHandler'ın HTML'e düşmeme istisnası yalnız /api/ ve
// /v1/ içindi). Grafana'nın arka ucu 200 gövdesini JSON diye çözer; HTML
// gelince hata hangi yolun eksik olduğunu söylemez. Artık 404 + JSON:
// Grafana durumu ve gövdeyi gösterir.

// tempoUnknownMessage — SAF: desteklenmeyen Tempo yolu için okunur açıklama.
// İngilizce: metni Grafana kullanıcısı görür.
func tempoUnknownMessage(method, path string) string {
	if strings.HasPrefix(path, "/tempo/api/metrics/") {
		return "TraceQL metrics queries are not supported by the Coremetry Tempo-compatible API (" + method + " " + path + ")"
	}
	return "not found in the Coremetry Tempo-compatible API: " + method + " " + path +
		" (datasource URL must end with /tempo)"
}

// tempoUnknown — "/tempo/" kalıbının işleyicisi; daha özel kalıpların
// (GET /tempo/api/search …) eşleşmediği her istek buraya düşer.
func tempoUnknown(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSONError(w, http.StatusNotFound, tempoUnknownMessage(r.Method, r.URL.Path))
}
