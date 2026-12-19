package chstore

import (
	"regexp"
	"strings"
)

// problem_ai_summary.go — Problem AI özetinin iki korkuluğu (denetim
// 2026-12-19 S3, B4).
//
//  1. ÖLÇÜ DEĞİŞİNCE ÖZET DÜŞER. ML servis satırı açıkken ölçüsünü değiştirir
//     (ml/group_live: p50 → error_rate), satırın geri kalanı — AISummary dahil —
//     taşınır. Özet tek yazımlık olduğundan (explainer yalnız BOŞ özeti doldurur)
//     error_rate Problem'i "p50 latency 242.6 ms (threshold 135 ms)" anlatıyordu.
//     SetProblemMeasure ölçü adı değişince özeti boşaltır; explainer sonraki
//     tikte yeni ölçüyle yeniden üretir. Kayıtlı satır silinmez.
//  2. İSTEM BLOK ADI KULLANICIYA GİTMEZ. Model sistem isteminin iç blok adlarını
//     ("KÖK-NEDEN HİPOTEZİ bloğu", "SORUŞTURMA listesi") cevaba taşıyabiliyor:
//     "Girdide KÖK-NEDEN HİPOTEZİ bloğu bulunmuyor". SanitizeAISummary o
//     cümleleri düşürür; üretimde yazmadan önce ve satır okunurken
//     (scanProblemRow — eski satırlar; UI, MCP, istem hepsi buradan okur)
//     uygulanır. Satır silinmez; süzülmüş özet, satır bir sonraki bütün-satır
//     yazımında (ReplacingMergeTree) olduğu gibi geri yazılır. (Problem'e
//     MarshalJSON eklenmedi: evalset şekil denetimi Marshaler'ı opak sayar.)

// SetProblemMeasure — açık Problem'in ölçüsünü tazeler; ölçü ADI değiştiyse
// eski ölçüyü anlatan AI özeti boşaltılır (yeniden üretilsin).
func SetProblemMeasure(q *Problem, value, threshold float64, metric string) {
	if q.Metric != "" && metric != q.Metric {
		q.AISummary, q.AISummaryAt = "", 0
	}
	q.Value, q.Threshold, q.Metric = value, threshold, metric
}

// aiSummaryLeakRe — istem iç blok adlarına atıf yapan cümle. Blok adları
// systemProblem (copilot/prompts.go) ve buildProblemPrompt'un başlıkları;
// "girdide" modelin istemi kendi girdisi diye anmasıdır — operatör o girdiyi
// görmez. (\b ASCII sınırıdır: "girdiği" gibi Türkçe ekler eşleşmesin diye
// yalnız "girdide(ki)" alınır.)
var aiSummaryLeakRe = regexp.MustCompile(`KÖK-NEDEN HİPOTEZİ|Kök-neden hipotezi bloğu|SORUŞTURMA (listesi|bloğu)|Correlated evidence|\b[Gg]irdide(ki)?\b|\bblo(k|ğu|ğunda)\s+(yok|bulunmuyor|bulunmamaktadır|mevcut değil)`)

// aiSummaryHeaders — özet biçiminin bölüm başlıkları (systemProblem ÇIKTI
// FORMATI); sızıntılı cümle düşerken başlık kalır.
var aiSummaryHeaders = []string{"Olası neden:", "Kanıt:", "İlk kontroller:"}

// SanitizeAISummary — SAF: istem blok adına atıf yapan cümleleri düşürür.
// Sızıntı yoksa girdi bayt bayt aynı döner.
func SanitizeAISummary(s string) string {
	if s == "" || !aiSummaryLeakRe.MatchString(s) {
		return s
	}
	lines := strings.Split(s, "\n")
	out := lines[:0]
	for _, ln := range lines {
		if !aiSummaryLeakRe.MatchString(ln) {
			out = append(out, ln)
			continue
		}
		head, body := splitSummaryLine(ln)
		kept := make([]string, 0, 4)
		for _, sent := range splitSentences(body) {
			if !aiSummaryLeakRe.MatchString(sent) {
				kept = append(kept, sent)
			}
		}
		rest := strings.TrimSpace(strings.Join(kept, " "))
		switch {
		case rest != "":
			out = append(out, head+rest)
		case isSummaryHeader(strings.TrimSpace(head)):
			out = append(out, strings.TrimRight(head, " "))
		}
		// Yalnız sızıntıdan ibaret madde satırı tümden düşer.
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// splitSummaryLine — satırı (önek, gövde) ikiye ayırır: önek bölüm başlığı
// ("Olası neden: ") ya da madde işareti ("- ", "1. ").
func splitSummaryLine(ln string) (string, string) {
	trim := strings.TrimLeft(ln, " \t")
	indent := ln[:len(ln)-len(trim)]
	for _, h := range aiSummaryHeaders {
		if strings.HasPrefix(trim, h) {
			return indent + h + " ", strings.TrimSpace(trim[len(h):])
		}
	}
	if m := summaryBulletRe.FindString(trim); m != "" {
		return indent + m, trim[len(m):]
	}
	return indent, trim
}

var summaryBulletRe = regexp.MustCompile(`^(?:[-*•]\s+|\d+[.)]\s+)`)

func isSummaryHeader(h string) bool {
	for _, x := range aiSummaryHeaders {
		if h == x {
			return true
		}
	}
	return false
}

// splitSentences — ". ", "! ", "? ", "; " sonrasında böler; ayırıcı cümlede
// kalır. Ondalık sayı ("1.33") bölünmez (ardından boşluk yok).
func splitSentences(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s)-1; i++ {
		switch s[i] {
		case '.', '!', '?', ';':
			if s[i+1] == ' ' {
				out = append(out, strings.TrimSpace(s[start:i+1]))
				start = i + 1
			}
		}
	}
	if t := strings.TrimSpace(s[start:]); t != "" {
		out = append(out, t)
	}
	return out
}
