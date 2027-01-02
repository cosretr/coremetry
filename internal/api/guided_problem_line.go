package api

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// guided_problem_line.go — CoSRE problem kanıt satırının sayı ve sözcükleri
// (denetim 2026-12-19 S1, B5). Satır "değer 0.01% / eşik 0.01%" diyordu: ML
// terfi satırı error_rate'i 0–1 kesir saklıyor, satır kesrin yanına "%"
// koyuyordu (gerçek %1.33 / %0.5). Aynı satırda "warning / info" ve
// "critical + 2.7x threshold" İngilizce kalıyordu. Ölçek chstore.ProblemDisplay
// (ön yüzle aynı kural), sözcükler burada.

// problemValuePairTR — "değer %1.33 / eşik %0.50" ya da "değer 900.00 ms /
// eşik 500.00 ms". Yüzde, Türkçe yazımla önde.
func problemValuePairTR(p chstore.Problem) string {
	v, thr, unit := chstore.ProblemDisplay(p)
	if unit == "%" {
		return fmt.Sprintf("değer %%%.2f / eşik %%%.2f", v, thr)
	}
	return fmt.Sprintf("değer %.2f%s / eşik %.2f%s", v, unit, thr, unit)
}

// problemRuleNameTR — SAF: kural adındaki süre kalıpları Türkçe. Ham İngilizce
// ("sustained 10 min") modelde "10 dakikada bir" gibi yanlış çevriliyordu; kural
// adının gerisi kullanıcının verdiği addır, dokunulmaz.
func problemRuleNameTR(name string) string {
	name = ruleSustainedRe.ReplaceAllString(name, "$1 dk boyunca")
	name = ruleOverRe.ReplaceAllString(name, "$1 dk içinde")
	return ruleParenRe.ReplaceAllString(name, "($1 dk'lık ölçüm)")
}

var (
	ruleSustainedRe = regexp.MustCompile(`\bsustained (\d+) ?min\b`)
	ruleOverRe      = regexp.MustCompile(`\bover (\d+) ?min\b`)
	ruleParenRe     = regexp.MustCompile(`\((\d+) ?min\)`)
)

// problemRecordNoteTR — problem satırlarındaki değerin ne olduğu: kayıttaki
// değer şu anki ölçüm sanılıyordu ("p99 şu an 7,4 sn" denirken canlı p99 400 ms'ydi).
const problemRecordNoteTR = "(\"kayıttaki değer\" problem KAYDINDAKİ ölçümdür, şu anki ölçüm değildir; şimdiki durum yalnız \"şu an\" ile başlayan alandır. O alan yoksa ya da \"ölçülmedi\" diyorsa şu an ölçülmedi de; \"hâlâ sürüyor\" ya da \"düzeldi\" deme. " +
	mcptools.ProblemRuleSpanNoteTR + ")\n"

// severityTR — problem şiddeti Türkçe; tanınmayan değer olduğu gibi.
func severityTR(sev string) string {
	switch sev {
	case "critical":
		return "kritik"
	case "warning":
		return "uyarı"
	case "info", "":
		return "bilgi"
	}
	return sev
}

// priorityReasonTR — öncelik gerekçesinin Türkçesi, PriorityReasonMsg
// anahtarından. Yalnız kural-oranı ailesi (computePriorityMsg'in ortak
// dalları) çevrilir; tanınmayan anahtar ya da anahtarsız satır sunucunun
// ham metnini korur (uydurma çeviri yok).
func priorityReasonTR(p chstore.Problem) string {
	m := p.PriorityReasonMsg
	if m == nil {
		return p.PriorityReason
	}
	arg := func(k string) string {
		if v, ok := m.A[k]; ok {
			return fmt.Sprint(v)
		}
		return ""
	}
	switch m.K {
	case "prio.breach.critical", "prio.breach.warning":
		return severityTR(strings.TrimPrefix(m.K, "prio.breach.")) + " + eşiğin " + arg("r") + " katı"
	case "prio.totalLoss.critical", "prio.totalLoss.warning":
		return severityTR(strings.TrimPrefix(m.K, "prio.totalLoss.")) + " + tamamen kayıp (0/" + arg("thr") + ")"
	case "prio.stale":
		return "kritik, " + arg("h") + " saattir açık"
	case "prio.critical":
		return "kritik"
	case "prio.warnSteady":
		return "uyarı, sabit"
	case "prio.info":
		return "bilgi"
	}
	return p.PriorityReason
}

// problemClockSlackH — iki yaşın aynı sayılacağı fark (saat): öncelik
// zenginleştirmesi ile kanıt metni ayrı anlarda hesaplanır.
const problemClockSlackH = 0.2

// problemTwoClocksTR — SAF: "critical open 11.1h" gerçek şimdiye, satırın yaşı
// sorulan pencerenin sonuna göre hesaplanır. Geçmiş pencerede ikisi ayrışır;
// etiketsiz iki süre modele çelişki gibi görünüyordu. Ayrışmıyorsa aynen döner.
func problemTwoClocksTR(p chstore.Problem, asOf time.Time, ago, reason string) (string, string) {
	m := p.PriorityReasonMsg
	if m == nil || m.K != "prio.stale" || p.StartedAt <= 0 {
		return ago, reason
	}
	h, err := strconv.ParseFloat(fmt.Sprint(m.A["h"]), 64)
	if err != nil {
		return ago, reason
	}
	if d := h - float64(asOf.UnixNano()-p.StartedAt)/float64(time.Hour); d < problemClockSlackH && d > -problemClockSlackH {
		return ago, reason
	}
	if s, ok := strings.CutPrefix(ago, ", "); ok {
		ago = ", sorulan pencerenin sonundan " + s
	}
	return ago, strings.Replace(reason, "kritik, ", "kritik, şu an itibarıyla ", 1)
}
