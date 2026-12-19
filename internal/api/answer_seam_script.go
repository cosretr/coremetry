package api

// answer_seam_script.go — QA 2026-12-19 (tune koşusu, textcalls_off q02):
// Qwen sınıfı model Türkçe cevabın ortasına Çince belirteç bırakıyor
// ("iki BFF'in de当前 image tag'i", "el sıkışması来源ı"). Mevcut dil / yazı
// denetimi YOK (yalnız istemdeki "Türkçe yaz" kuralı); doğrulayıcı (answer_verify)
// yalnız sayı / ad / link denetler.
//
// Seçim (en ucuz sağlam yol, karar 6 ile tutarlı — cümle silinmez): cevap
// dikişinde SAF tarama; Latin yazılı (TR/EN) cevapta kanıtta geçmeyen CJK
// (Han / Hiragana / Katakana / Hangul) koşusu varsa metin DEĞİŞMEZ, sona tek
// dipnot satırı eklenir (dayanaksız "yok" dipnotu emsali). Ek model çağrısı /
// yeniden üretim yok (dil kapısı olmadığı için tek-atış yeniden üretim bu
// sürümde eklenmedi). Model ayrımı yok: her model aynı SAF karardan geçer.

import (
	"strings"
	"unicode"
)

const (
	// foreignScriptMaxShare — CJK harflerinin tüm harflere oranı bunu aşarsa
	// cevap zaten o dilde (kullanıcı öyle sordu / kanıt öyle): işaret yok.
	foreignScriptMaxShare = 0.3
	foreignScriptMaxRuns  = 4
	foreignScriptRunRunes = 16
	foreignScriptNotePre  = "_Not: cevapta modelin ürettiği yabancı yazı parçaları var ("
	foreignScriptNoteTail = ") — anlam kayması olabilir; metin değiştirilmedi._"
)

func foreignScriptRune(r rune) bool {
	return r == 'ー' || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) // ー: uzatma işareti (Common yazısı)
}

// foreignScriptRuns — SAF: Latin yazılı cevaptaki CJK koşuları (tekil, ≤4);
// kanıt metinlerinden ya da kullanıcının sorusundan birinde aynen geçen koşu
// sayılmaz (alıntılanan log / exception mesajı ya da kullanıcının yazdığı
// metin modelin uydurması değildir).
func foreignScriptRuns(text string, evidence []string) []string {
	letters, foreign := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if foreignScriptRune(r) {
				foreign++
			}
		}
	}
	if foreign == 0 || float64(foreign) > foreignScriptMaxShare*float64(letters) {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	rs := []rune(text)
	for i := 0; i < len(rs); {
		if !foreignScriptRune(rs[i]) {
			i++
			continue
		}
		j := i
		for j < len(rs) && foreignScriptRune(rs[j]) {
			j++
		}
		run := string(rs[i:j])
		i = j
		if seen[run] || inAnyText(run, evidence) {
			continue
		}
		seen[run] = true
		if len(out) < foreignScriptMaxRuns {
			out = append(out, run)
		}
	}
	return out
}

func inAnyText(s string, texts []string) bool {
	for _, t := range texts {
		if strings.Contains(t, s) {
			return true
		}
	}
	return false
}

// withForeignScriptNote — SAF: sona tek dipnot paragrafı (zaten varsa aynen).
func withForeignScriptNote(text string, runs []string) string {
	if len(runs) == 0 {
		return text
	}
	q := make([]string, len(runs))
	for i, r := range runs {
		q[i] = "«" + clipRunes(r, foreignScriptRunRunes) + "»"
	}
	note := foreignScriptNotePre + strings.Join(q, ", ") + foreignScriptNoteTail
	t := strings.TrimRight(text, " \t\n")
	if strings.HasSuffix(t, note) {
		return text
	}
	if t == "" {
		return note
	}
	return t + "\n\n" + note
}
