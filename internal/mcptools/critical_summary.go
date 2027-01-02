package mcptools

// critical_summary.go — kritik yolun tek düz cümlesi (explain_trace).
//
// Sohbet turu 1 (2027-01-01): model kritik adımın alanlarını (servis, hedef,
// süre, mode=internal) yanlış okuyup servisin KENDİ içinde geçen süreyi
// çağırdığı servise yazdı. Sürenin sahibini sunucu cümleyle söyler.

import (
	"fmt"
	"strings"
)

// criticalOwnMs — SAF: payın (share_pct) hesaplandığı süre; tracechain
// PathStep.OwnNs ile aynı kural. Yol üstü süre zincire girmeyen çocukları da
// taşır: pay %69 iken yanına ondan büyük bir süre yazılıyordu.
func criticalOwnMs(s traceToolPathStep) float64 {
	if k := strings.ToLower(s.Kind); k != "client" && k != "producer" && s.SelfMs > 0 {
		return min(s.SelfMs, s.SelfOnPathMs)
	}
	return s.SelfOnPathMs
}

// withOwnPathMs — SAF: sohbette adımın süresi payının hesaplandığı süredir.
// Yol satırı 5.528 ms, cümle 4.889 ms (%81) yazıyordu; model ikisini karıştırdı.
func withOwnPathMs(an traceToolAnalysis) traceToolAnalysis {
	steps := make([]traceToolPathStep, len(an.CriticalPath))
	for i, s := range an.CriticalPath {
		s.SelfOnPathMs = criticalOwnMs(s)
		steps[i] = s
	}
	an.CriticalPath = steps
	return an
}

// criticalSummaryTR — SAF: en büyük paylı adımın cümlesi ("" = adım yok).
func criticalSummaryTR(an traceToolAnalysis) string {
	for _, s := range an.CriticalPath {
		if !s.Top || s.SelfOnPathMs <= 0 {
			continue
		}
		ms := fmt.Sprintf("%s ms (toplam sürenin %%%.0f kadarı)", dbMsTR(criticalOwnMs(s)), s.SharePct)
		target := truncateRunes(firstNonEmpty(s.Target, s.Peer, s.Name), 80)
		kind := strings.ToLower(s.Kind)
		switch {
		case an.CriticalPathTopExternalWait:
			return fmt.Sprintf("Sürenin en büyük parçası dış bekleme: %s, %s yanıtını %s bekledi.", s.Service, target, ms)
		case kind == "client" || kind == "producer":
			return fmt.Sprintf("Sürenin en büyük parçası bir çağrıda: %s, %s çağrısında %s geçirdi.", s.Service, target, ms)
		}
		return fmt.Sprintf("Sürenin en büyük parçası %s servisinin kendi içinde geçti: %s, %s. Bu bir alt çağrı beklemesi değil.", s.Service, truncateRunes(s.Name, 80), ms)
	}
	return ""
}
