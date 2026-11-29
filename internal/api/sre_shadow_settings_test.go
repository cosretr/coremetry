package api

// sre_shadow_settings_test.go — v0.10.2493 (gölge kaydı): sre_agent.shadowVerdict
// ve messageTerms mevcut PUT /api/settings/sre üzerinden; audit ayrıntısında;
// gövdede yoksa saklı değer korunur; terim listesi sınırlı.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/sre"
)

func TestSRESettingsShadowVerdictPut(t *testing.T) {
	s, mux, st := newSRETestEnv(t)
	body := `{"shadowVerdict":true,"messageTerms":{"businessRule":["  Bakiye  YETERSIZ ","bakiye yetersiz"],"technicalFault":["timeout"],"infra":[]}}`
	if w := sreDo(mux, "PUT", "/api/settings/sre", body, auth.RoleAdmin); w.Code != 200 {
		t.Fatalf("admin PUT = %d %s", w.Code, w.Body)
	}
	a := <-s.auditQ
	var det map[string]any
	_ = json.Unmarshal([]byte(a.Details), &det)
	if a.Action != "settings.sre_agent.update" || det["shadowVerdict"] != true || det["messageTerms"] != true {
		t.Fatalf("audit ayrıntısı: %+v", a)
	}
	c := sre.CurrentSettings()
	if !c.ShadowVerdictOn() || len(c.Terms().BusinessRule) != 1 || c.Terms().BusinessRule[0] != "bakiye yetersiz" {
		t.Fatalf("yayınlanan ayar: %+v", c.Terms())
	}
	// Gövdede alan yok → saklı değer korunur (form bu alanları göndermiyor).
	if w := sreDo(mux, "PUT", "/api/settings/sre", `{"enabled":true}`, auth.RoleAdmin); w.Code != 200 {
		t.Fatalf("PUT = %d", w.Code)
	}
	<-s.auditQ
	if c := sre.CurrentSettings(); !c.ShadowVerdictOn() || c.MessageTerms == nil {
		t.Fatalf("alan yoksa korunmalı: %+v", c)
	}
	// Açık false kapatır; blobda false yazılmaz.
	if w := sreDo(mux, "PUT", "/api/settings/sre", `{"shadowVerdict":false}`, auth.RoleAdmin); w.Code != 200 {
		t.Fatalf("PUT = %d", w.Code)
	}
	<-s.auditQ
	if sre.CurrentSettings().ShadowVerdictOn() || strings.Contains(string(st.settings[sre.SettingsKey]), "shadowVerdict") {
		t.Fatalf("false kapatır, blobda yazılmaz: %s", st.settings[sre.SettingsKey])
	}
	// Sınır: liste başına ≤64 terim, terim 2–64 karakter → 400, ayar değişmez.
	many := make([]string, 65)
	for i := range many {
		many[i] = fmt.Sprintf(`"term-%d"`, i)
	}
	for _, bad := range []string{
		`{"messageTerms":{"infra":[` + strings.Join(many, ",") + `]}}`,
		`{"messageTerms":{"infra":["x"]}}`,
		`{"messageTerms":{"infra":["` + strings.Repeat("a", 65) + `"]}}`,
	} {
		if w := sreDo(mux, "PUT", "/api/settings/sre", bad, auth.RoleAdmin); w.Code != http.StatusBadRequest {
			t.Fatalf("sınır dışı 400 olmalı: %d %s", w.Code, bad[:40])
		}
	}
	if len(sre.CurrentSettings().Terms().BusinessRule) != 1 {
		t.Fatal("reddedilen PUT ayarı değiştirmemeli")
	}
}
