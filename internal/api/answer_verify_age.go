package api

// answer_verify_age.go — QA 2026-12-20: göreli yaş iddiası ("son rollout
// 12,7 saat önce", "~12 saat önce release …") doğrulayıcıda "†" alıyordu.
// Kanıt yaşı ya "11sa 56dk önce" biçiminde (fmtAgoTR) ya da mutlak damga
// (ISO / epoch) olarak taşıyor; sayı denetimi "12" ya da "12,7"yi kanıtta
// aramıyordu ve bulamıyordu. Şimdi "N saat/dakika/gün önce" iddiası, kanıtın
// göreli yaşlarından ya da (turun anı − kanıt damgası) farkından biriyle
// yuvarlama payı içinde tutuyorsa doğrulanır; tutmuyorsa normal sayı
// denetimine kalır (uydurma yaş yine işaretlenir).

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// verifyAgeClaimRe — cevaptaki yaş iddiası: [~|yaklaşık] N[,M] birim önce.
var verifyAgeClaimRe = regexp.MustCompile(`(?i)(~\s*|yaklaşık\s+|yaklasik\s+)?(\d+(?:[.,]\d+)?)\s*(saat|sa|dakika|dk|gün|gun)\s+önce`)

// verifyAgeEvidenceRe — kanıttaki fmtAgoTR yaşı: "11sa 56dk önce", "2gün 3sa önce", "45dk önce".
var verifyAgeEvidenceRe = regexp.MustCompile(`((?:\d+\s*(?:gün|saat|sa|dakika|dk|sn)\s*)+)önce`)

var verifyAgePartRe = regexp.MustCompile(`(\d+)\s*(gün|saat|sa|dakika|dk|sn)`)

// verifyAgeSlack — kanıt anı ile cevap anı arasındaki kayma payı.
const verifyAgeSlack = 2 * time.Minute

func verifyAgeUnit(u string) float64 {
	switch strings.ToLower(u) {
	case "saat", "sa":
		return 3600
	case "dakika", "dk":
		return 60
	case "gün", "gun":
		return 86400
	case "sn":
		return 1
	}
	return 0
}

// verifyEvidenceAges — SAF: kanıt metnindeki göreli yaşlar (saniye).
func verifyEvidenceAges(text string) []float64 {
	var out []float64
	for _, m := range verifyAgeEvidenceRe.FindAllStringSubmatch(text, -1) {
		var s float64
		for _, p := range verifyAgePartRe.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.Atoi(p[1])
			s += float64(n) * verifyAgeUnit(p[2])
		}
		if s > 0 {
			out = append(out, s)
		}
	}
	return out
}

// verifyAgeClaims — SAF: kanıtla tutan yaş iddiaları doğrulanır ve metinden
// maskelenir; tutmayanlar metinde kalır (sayı denetimi işaretler).
func verifyAgeClaims(text string, p *verifyPrepared) ([]verifyClaim, string) {
	if len(p.ages) == 0 && (p.now.IsZero() || len(p.instants) == 0) {
		return nil, text
	}
	var claims []verifyClaim
	out := verifyAgeClaimRe.ReplaceAllStringFunc(text, func(m string) string {
		sm := verifyAgeClaimRe.FindStringSubmatch(m)
		raw := strings.ReplaceAll(sm[2], ",", ".")
		v, err := strconv.ParseFloat(raw, 64)
		unit := verifyAgeUnit(sm[3])
		if err != nil || unit == 0 {
			return m
		}
		half := 0.5
		if i := strings.IndexByte(raw, '.'); i >= 0 {
			half = 0.5 * math.Pow(10, -float64(len(raw)-i-1))
		}
		if sm[1] != "" { // yaklaşık işareti: en az yarım birim
			half = math.Max(half, 0.5)
		}
		claim, tol := v*unit, half*unit+verifyAgeSlack.Seconds()
		if !p.ageHolds(claim, tol) {
			return m
		}
		claims = append(claims, verifyClaim{Kind: verifyKindDuration, Text: strings.TrimSpace(sm[2] + " " + sm[3]), Status: verifyVerified})
		return " "
	})
	return claims, out
}

// ageHolds — iddia (saniye) kanıt yaşlarından biriyle ya da turun anı −
// kanıt damgası farkıyla tol içinde tutuyor mu.
func (p *verifyPrepared) ageHolds(claim, tol float64) bool {
	for _, a := range p.ages {
		if math.Abs(a-claim) <= tol {
			return true
		}
	}
	if p.now.IsZero() {
		return false
	}
	for _, t := range p.instants {
		if d := p.now.Sub(t).Seconds(); d > 0 && math.Abs(d-claim) <= tol {
			return true
		}
	}
	return false
}
