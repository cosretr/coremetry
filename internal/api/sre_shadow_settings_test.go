package api

// sre_shadow_settings_test.go — v0.10.2493 (gölge kaydı): sre_agent.shadowVerdict
// ve messageTerms mevcut PUT /api/settings/sre üzerinden; audit ayrıntısında;
// gövdede yoksa saklı değer korunur; terim listesi sınırlı.

import (
	"context"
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
	// Açık false kapatır. v0.10.2494: varsayılan açık olduğundan false blobda
	// AÇIKÇA yazılır; GET ve boot yüklemesi kapalı okur.
	if w := sreDo(mux, "PUT", "/api/settings/sre", `{"shadowVerdict":false}`, auth.RoleAdmin); w.Code != 200 {
		t.Fatalf("PUT = %d", w.Code)
	}
	<-s.auditQ
	if sre.CurrentSettings().ShadowVerdictOn() || !strings.Contains(string(st.settings[sre.SettingsKey]), `"shadowVerdict":false`) {
		t.Fatalf("false kapatır ve blobda yazılır: %s", st.settings[sre.SettingsKey])
	}
	if w := sreDo(mux, "GET", "/api/settings/sre", "", auth.RoleAdmin); !strings.Contains(w.Body.String(), `"shadowVerdict":false`) {
		t.Fatalf("GET açık kapalıyı vermeli: %s", w.Body)
	}
	sre.SetSettings(sre.DefaultSettings())
	if err := sre.LoadSettings(context.Background(), st); err != nil || sre.CurrentSettings().ShadowVerdictOn() {
		t.Fatalf("boot yüklemesi açık kapalıyı düşürdü: %v", err)
	}
	// Form alanı göndermezse (eski form) saklı false korunur.
	if w := sreDo(mux, "PUT", "/api/settings/sre", `{"enabled":true}`, auth.RoleAdmin); w.Code != 200 {
		t.Fatalf("PUT = %d", w.Code)
	}
	<-s.auditQ
	if sre.CurrentSettings().ShadowVerdictOn() {
		t.Fatal("alan yoksa saklı false korunmalı")
	}
	// Alanı hiç taşımayan blob (v0.10.2493 ve önceki kapalı biçim) → AÇIK.
	st.settings[sre.SettingsKey] = []byte(`{"maxPerTick":2,"messageTerms":{"businessRule":["bakiye yetersiz"]}}`)
	if err := sre.LoadSettings(context.Background(), st); err != nil || !sre.CurrentSettings().ShadowVerdictOn() {
		t.Fatalf("alan yok → açık beklenirdi: %v", err)
	}
	if !sre.NormalizeSettings(sre.DefaultSettings()).ShadowVerdictOn() {
		t.Fatal("v0.10.2494: varsayılan açık")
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

// v0.10.2494 — gölge kaydı varsayılan açık; Problem sayfasının okuduğu
// GET /api/problems/{id}/investigation yanıtı gölgeli ve gölgesiz kayıtta
// bayt bayt aynı (bildirim özeti ve sohbet bloğu: sre.TestShadowNeverReachesConsumers).
func TestProblemInvestigationHidesShadow(t *testing.T) {
	_, mux, st := newSRETestEnv(t)
	base := sre.Investigation{ProblemID: "p1", Service: "pay", State: sre.StateDone, Kind: sre.KindAuto,
		Hypotheses: []sre.Hypothesis{{Kind: "deploy", Score: 0.7, Band: "high"}}}
	put := func(row string, inv sre.Investigation) string { // ayrı satır: yanıt önbelleği karışmasın
		t.Helper()
		body, err := sre.Encode(inv)
		if err != nil {
			t.Fatal(err)
		}
		_ = st.PutSREInvestigation(context.Background(), row, inv.State, body, 1)
		w := sreDo(mux, "GET", "/api/problems/"+row+"/investigation", "", auth.RoleViewer)
		if w.Code != 200 {
			t.Fatalf("GET = %d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	off := put("p-off", base)
	n := 2
	withShadow := base
	withShadow.ShadowVerdict = true
	withShadow.Shadow = &sre.Shadow{MessageClass: sre.ClassInfra, MessagesInspected: &n, CappedBand: "medium", CapReason: "x"}
	on := put("p-on", withShadow)
	if strings.Contains(on, `"shadow`) || on != off {
		t.Fatalf("Problem sayfası yanıtı gölgeyle değişti:\noff %s\non  %s", off, on)
	}
}
