package opamp

import (
	"encoding/json"
	"os"
	"testing"
)

// Windows ajanının (hostagent/, ayrı Go modülü) gönderdiği kimlik. Dosya iki
// tarafta da okunur: ajanın TestDescriptionContract'ı "tam olarak bunu
// gönderiyorum" der, bu test sunucunun onu uyarısız eşlediğini.
func TestWindowsAgentDescriptionContract(t *testing.T) {
	b, err := os.ReadFile("../../hostagent/internal/opampclient/testdata/description.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Identifying    map[string]string `json:"identifying"`
		NonIdentifying map[string]string `json:"non_identifying"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	uid, err := ParseInstanceUIDText(d.Identifying[AttrInstanceID])
	if err != nil || !uid.V7() {
		t.Fatalf("uid: %v", err)
	}
	row, issues := MapDescription(uid, Description{Identifying: d.Identifying, NonIdentifying: d.NonIdentifying})
	if len(issues) != 0 {
		t.Fatalf("sözleşme uyarıları: %+v", issues)
	}
	if row.AgentKind != "windows-agent" || row.Env != "prep" || row.Fleet != "web" || row.HostName != "app-host-01" || row.HostID == "" ||
		row.Packages["otelcol"] != "0.167.0" || row.Packages["coremetry-windows-agent"] != "1.2.3" {
		t.Fatalf("satır: %+v", row)
	}
}
