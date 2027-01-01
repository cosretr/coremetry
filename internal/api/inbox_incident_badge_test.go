// v0.9.571 regresyon testi — incident satırında durum rozeti TEK kez.
//
// Operator-reported: "open open iki defa yazan kayıtlar var."
//
// Başlık satırı v0.9.255'ten beri paylaşılan StatusBadge basıyor ve
// incidentToInbox `Status: inc.Status` set ediyor. DetailLine'ın
// incident dalı ise KENDİ rozetini basmaya devam ediyordu — aynı durum
// iki kez, üstelik iki FARKLI tonda (başlıkta amber, detayda kırmızı),
// sanki iki ayrı şey söylüyorlarmış gibi.
//
// Bu testin işi ikisinin AYNI kaynaktan beslendiğini sabitlemek: eğer
// incidentToInbox bir gün Status'ü set etmeyi bırakırsa, başlık rozeti
// sessizce kaybolur ve detaydakini de sildiğimiz için durum HİÇ
// görünmez olur.
package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestIncidentInboxItemCarriesStatus(t *testing.T) {
	for _, st := range []string{"open", "acknowledged", "resolved"} {
		it := incidentToInbox(chstore.Incident{ID: "i1", Status: st, Severity: "critical"})
		if it.Status != st {
			t.Errorf("incidentToInbox Status=%q, beklenen %q — paylaşılan başlık "+
				"rozeti bu alandan besleniyor; boş kalırsa durum HİÇ görünmez",
				it.Status, st)
		}
		if it.Incident == nil || it.Incident.Status != st {
			t.Errorf("Incident.Status=%v, beklenen %q", it.Incident, st)
		}
	}
}
