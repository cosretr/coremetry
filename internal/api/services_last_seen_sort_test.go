package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2631 — operatör bildirimi: Services listesinde sıralama genel olarak
// bozuk, her sütun sıralanabilmeli. "Last seen" tıklanamıyordu; elle verilen
// ?sort=lastSeen sessizce hacme göre sıralıyordu. Bu test sıra kuralını pinler.
func TestServicesLastSeenOrder(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	uni := []chstore.ServiceSummary{{Name: "busy"}, {Name: "gone"}, {Name: "unknown"}, {Name: "fresh"}, {Name: "tie"}, {Name: "zero"}}
	seen := map[string]chstore.ServiceSeen{
		"busy":  {LastSeen: t0.Add(-time.Minute)},
		"gone":  {LastSeen: t0.Add(-48 * time.Hour)},
		"fresh": {LastSeen: t0},
		"tie":   {LastSeen: t0.Add(-time.Minute)},
		"zero":  {},
		"other": {LastSeen: t0}, // evren dışı: listeye girmez
	}
	names := func(rows []chstore.ServiceSummary) string {
		var out []string
		for _, r := range rows {
			out = append(out, r.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(servicesLastSeenOrder(uni, seen, "desc")); got != "fresh,busy,tie,gone,unknown,zero" {
		t.Errorf("desc: %s", got)
	}
	if got := names(servicesLastSeenOrder(uni, seen, "asc")); got != "gone,busy,tie,fresh,unknown,zero" {
		t.Errorf("asc (bilinmeyen yine sonda): %s", got)
	}
	if got := names(servicesLastSeenOrder(uni, nil, "desc")); got != names(uni) {
		t.Errorf("anlık görüntü boşsa evren sırası: %s", got)
	}
	if uni[0].Name != "busy" || len(uni) != 6 {
		t.Error("evren yerinde değişmemeli")
	}
}
