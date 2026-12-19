package api

import (
	"fmt"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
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
