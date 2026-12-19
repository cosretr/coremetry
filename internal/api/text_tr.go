package api

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// text_tr.go — model kanıt paketlerinin ortak Türkçe biçimleyicileri.
// 2026-12-19 (Denetim S13/S14/S15) — POST /api/copilot/explain-log-spike
// silinince copilot_explain_log_spike.go'dan taşındı; çağıranları log satırı,
// log açıklaması, uç / operasyon özetleri.

// trNum — Türkçe ondalık (virgül), tam sayıda ondalıksız, en çok 1 basamak.
func trNum(v float64) string {
	s := fmt.Sprintf("%.1f", v)
	s = strings.TrimSuffix(s, ".0")
	return strings.Replace(s, ".", ",", 1)
}

// capBytesRunes — bayt tavanı, UTF-8 rune sınırında.
func capBytesRunes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	const note = "\n…(kanıt kısaltıldı)"
	cut := max - len(note)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + note
}

// orDash — boş değer "—" (v0.10.1780; "?" operatöre "bilinmiyor mu, yok mu"
// sorusu doğuruyordu: endpoint seç belirsizleştirme tablosu cluster/namespace).
// 2026-12-19 — explain_service_charts.go silinince buraya taşındı.
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
