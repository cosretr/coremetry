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

// criticalSummaryTR — SAF: en büyük paylı adımın cümlesi ("" = adım yok).
func criticalSummaryTR(an traceToolAnalysis) string {
	for _, s := range an.CriticalPath {
		if !s.Top || s.SelfOnPathMs <= 0 {
			continue
		}
		ms := fmt.Sprintf("%s ms (toplamın %%%.0f'i)", dbMsTR(s.SelfOnPathMs), s.SharePct)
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
