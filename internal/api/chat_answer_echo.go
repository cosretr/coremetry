package api

// chat_answer_echo.go — QA 2026-12-19: sunucunun cevaba eklediği satırlar
// modelin metninde yankılanırsa ikinci kez basılmaz.
//
// Canlı örnek (araçsız devam turu): model önceki cevabın biçimini kopyaladı —
// "mobile-bff için son 1 saate baktım." varsayım cümlesi ve "⚠ Kaynak: hiçbir
// telemetri aracı çağrılmadı …" künyesi modelin kendi metnindeydi; sunucu
// künyeyi yine ekledi ve satır iki kez göründü. Varsayım cümlesinin önekte
// zaten olması (HasPrefix) yalnız tam aynı cümleyi yakalıyordu.
//
// Kök: künye (loopSourceNoteTR), varsayım cümlesi (withAssumeClause) ve
// doğrulama dipnotu sunucunundur ama model metni bunları süzmeden taşıyordu.
// Şimdi döngünün cevap metninden bu satırlar ayıklanır; sunucu kendi
// kopyasını bir kez ekler. Ayrıca varsayım cümlesi servisi zaten andığında
// ensureNamed'in "`svc`: " öneki düşer ("X için son 1 saate baktım.\n\n`X`:
// Evet." → "X için son 1 saate baktım.\n\nEvet.").

import (
	"strings"
	"unicode/utf8"
)

// assumeClauseMaxRunes — varsayım cümlesi yankısının en uzun hâli.
const assumeClauseMaxRunes = 120

// stripServerEchoes — SAF: model metnindeki sunucu satırları (⚠ Kaynak
// künyesi, † doğrulama dipnotu, baştaki "… baktım." varsayım cümlesi)
// paragraf olarak atılır. Başka değişiklik yok; geriye bir şey kalmazsa aynen.
func stripServerEchoes(text string) string {
	if !strings.Contains(text, "⚠ Kaynak:") && !strings.Contains(text, verifyFootnotePrefix) && !strings.Contains(text, " baktım.") {
		return text
	}
	paras := strings.Split(text, "\n\n")
	out := make([]string, 0, len(paras))
	changed := false
	for _, p := range paras {
		t := strings.TrimSpace(p)
		if strings.HasPrefix(t, "⚠ Kaynak:") || strings.HasPrefix(t, verifyFootnotePrefix) ||
			(len(out) == 0 && isAssumeClauseEcho(t)) {
			changed = true
			continue
		}
		out = append(out, p)
	}
	if !changed || len(out) == 0 {
		return text // yalnız yankıdan ibaret metin aynen (boş cevap yolu ayrı)
	}
	return strings.TrimSpace(strings.Join(out, "\n\n"))
}

// isAssumeClauseEcho — SAF: tek cümlelik "<servis> için <pencere> baktım." /
// "Son 1 saate baktım." paragrafı (assumeClauseTR biçimi).
func isAssumeClauseEcho(p string) bool {
	if !strings.HasSuffix(p, " baktım.") || strings.Contains(p, "\n") || utf8.RuneCountInString(p) > assumeClauseMaxRunes {
		return false
	}
	return !strings.ContainsAny(strings.TrimSuffix(p, "."), ".!?:")
}

// dropNamedPrefix — SAF: varsayım cümlesi servisi andıysa cevabın başındaki
// "`svc`: " / "`svc`:\n\n" öneki (ensureAnswerNamesService) düşer; servis
// iki kez söylenmez. Cümle servis anmıyorsa ya da önek başka bir adsa aynen.
func dropNamedPrefix(text, clause string) string {
	svc, _, ok := strings.Cut(clause, " için ")
	if !ok || svc == "" || strings.ContainsAny(svc, " \n") {
		return text
	}
	head := strings.TrimLeft(text, " \t\r\n")
	for _, pre := range []string{"`" + svc + "`:\n\n", "`" + svc + "`: "} {
		if rest, ok := strings.CutPrefix(head, pre); ok && strings.TrimSpace(rest) != "" {
			if pre[len(pre)-1] == ' ' {
				return upperFirstTR(rest)
			}
			return rest
		}
	}
	return text
}
