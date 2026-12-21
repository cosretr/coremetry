package api

// chat_pair_compare.go — CoSRE canlı soru turu (2026-12-19, c2): "account-service
// ile ledger-service'ten hangisi daha yavaş?" family_health kanıtından "ledger
// daha yavaş: p99 370 ms vs 360 ms" cevabı aldı. %3'lük p99 farkı anlamlı bir
// fark değildir. İki servisli kıyasta kanıt artık iki servisin p50, p99 ve
// hata oranını VE farkın anlamlı olup olmadığını söyleyen deterministik
// satırları taşır; anlatım kuralı "anlamlı değil" denen ölçüde "daha yavaş"
// demeyi yasaklar.
//
// EŞİK (tek kaynak healthverdict, yalnız OKUNUR): gecikme farkı anlamlı ⇔
// göreli fark ≥ LatWarnRel (%25) VE mutlak fark ≥ LatWarnDeltaMs (50 ms) —
// servis hükmünün gecikme uyarı kolu (pencere vs taban) ile aynı iki kapı.
// Hata oranı farkı anlamlı ⇔ ≥ ErrWarnPt (1 puan). Göreli fark hızlı olanın
// değerine göre hesaplanır.

import (
	"fmt"
	"math"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
)

// pairLatencyMeaningful — SAF: iki gecikme değeri arasındaki fark anlamlı mı.
func pairLatencyMeaningful(a, b float64) bool {
	lo, hi := math.Min(a, b), math.Max(a, b)
	if lo <= 0 {
		return hi >= healthverdict.LatWarnDeltaMs
	}
	return hi-lo >= healthverdict.LatWarnDeltaMs && (hi-lo)/lo >= healthverdict.LatWarnRel
}

// pairPctTR — SAF: Türkçe ondalık virgüllü yüzde ("%2,8").
func pairPctTR(v float64) string {
	return "%" + strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1)
}

// trDec2Pct — SAF: iki ondalıklı Türkçe yüzde ("%1,95").
func trDec2Pct(v float64) string {
	return "%" + strings.Replace(fmt.Sprintf("%.2f", v), ".", ",", 1)
}

// pairMinSpans — kıyasın örnek tabanı (iki tarafta da): healthverdict.VolumeFloor
// (satır hükmünün hacim tabanı, 100 span). Altında ne gecikme ne hata oranı
// kıyaslanır.
const pairMinSpans = healthverdict.VolumeFloor

// pairNamedInQuestion — SAF: soru ailenin İKİ servisini de ADIYLA anıyor mu
// (ön ek ailesi "x bff'ler" ikiye çözüldüyse kıyas bloğu yok).
func pairNamedInQuestion(question string, family []string) bool {
	if len(family) != 2 {
		return false
	}
	return len(extractServiceEntities(normalizeGuidedMsg(question), family)) == 2
}

// pairLatencyLineTR — SAF: tek yüzdelik için kıyas satırı. Bir taraf 0 / yok
// ise satır "okunamadı" der ve hüküm vermez (meaningful=false).
func pairLatencyLineTR(label string, a, b chstore.ServiceSummary, av, bv float64) (string, bool) {
	if av <= 0 || bv <= 0 {
		return fmt.Sprintf("- %s: okunamadı (bir tarafta değer yok) — bu yüzdelikte kıyas yapma", label), false
	}
	ok := pairLatencyMeaningful(av, bv)
	lo, hi := math.Min(av, bv), math.Max(av, bv)
	diff := hi - lo
	head := fmt.Sprintf("- %s: %s %.0f ms, %s %.0f ms — fark %.0f ms (%s)", label, a.Name, av, b.Name, bv, diff, pairPctTR(diff/lo*100))
	if !ok {
		return head + " — anlamlı değil", false
	}
	slow := a.Name
	if bv > av {
		slow = b.Name
	}
	return head + " — ANLAMLI: " + slow + " daha yavaş", true
}

// renderPairCompareTR — SAF: iki servisli kıyasın deterministik bloğu.
func renderPairCompareTR(a, b chstore.ServiceSummary) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "İKİ SERVİS KIYASI (%s vs %s; eşik: gecikmede ≥%%%.0f VE ≥%.0f ms, hata oranında ≥%.0f puan; örnek tabanı her tarafta ≥%d span):\n",
		a.Name, b.Name, healthverdict.LatWarnRel*100, healthverdict.LatWarnDeltaMs, healthverdict.ErrWarnPt, pairMinSpans)
	if a.SpanCount < pairMinSpans || b.SpanCount < pairMinSpans {
		fmt.Fprintf(&sb, "- örnek az (%s %d span, %s %d span), kıyas yapılmadı.\n", a.Name, a.SpanCount, b.Name, b.SpanCount)
		sb.WriteString("SONUÇ: örnek az; hiçbir servise \"daha yavaş\" ya da \"daha hatalı\" DEME, sayıları ver ve örneğin az olduğunu söyle.\n")
		return sb.String()
	}
	p50, ok50 := pairLatencyLineTR("p50", a, b, a.P50Ms, b.P50Ms)
	p99, ok99 := pairLatencyLineTR("p99", a, b, a.P99Ms, b.P99Ms)
	sb.WriteString(p50 + "\n" + p99 + "\n")
	ed := math.Abs(a.ErrorRate - b.ErrorRate)
	errLine := fmt.Sprintf("- hata oranı: %s %s, %s %s — fark %s puan", a.Name, trDec2Pct(a.ErrorRate), b.Name, trDec2Pct(b.ErrorRate),
		strings.Replace(fmt.Sprintf("%.2f", ed), ".", ",", 1))
	if ed >= healthverdict.ErrWarnPt {
		worse := a.Name
		if b.ErrorRate > a.ErrorRate {
			worse = b.Name
		}
		errLine += " — ANLAMLI: " + worse + " daha hatalı"
	} else {
		errLine += " — anlamlı değil"
	}
	sb.WriteString(errLine + "\n")
	if !ok50 && !ok99 {
		sb.WriteString("SONUÇ: gecikmede anlamlı bir fark yok. Cevap \"anlamlı bir fark yok\" olmalı, sayılarla; hiçbir servise \"daha yavaş\" DEME.\n")
	} else {
		sb.WriteString("KURAL: yalnız ANLAMLI denen yüzdelikte \"daha yavaş\" de; \"anlamlı değil\" denen ölçüde fark yok de.\n")
	}
	return sb.String()
}

// pairChartAgg — SAF (2026-12-21): iki servis kıyasının grafik ölçüsü. p99
// farkı anlamlıysa (pairLatencyMeaningful) "p99", değilse "error_rate".
func pairChartAgg(a, b chstore.ServiceSummary) string {
	if a.P99Ms > 0 && b.P99Ms > 0 && pairLatencyMeaningful(a.P99Ms, b.P99Ms) {
		return "p99"
	}
	return "error_rate"
}
