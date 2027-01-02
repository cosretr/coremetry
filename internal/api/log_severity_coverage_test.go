package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cosre/briefing"
	"github.com/cilcenk/coremetry/internal/logstore"
)

// v0.10.2665 — seviye ayarları (yalnız ek; boşken yerleşik prod biçimleri) ve
// "seviye bilinmiyor ≠ hata yok" sözleşmesi.

func TestMergeESSettingsSeverityFields(t *testing.T) {
	cur := logstore.ESSettings{
		Backend: "elasticsearch", Addresses: []string{"http://es-a:9200"},
		Fields: logstore.ESFieldMap{SeverityFields: "app.sev", SeverityNumScale: "logback", ErrorMarkerFields: "-"},
	}
	parse := func(body string) esSettingsInput {
		var in esSettingsInput
		if err := json.Unmarshal([]byte(body), &in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	// Anahtar yok → saklı korunur (eski form / API istemcisi).
	got, bad := mergeESSettings(parse(`{"backend":"elasticsearch","addresses":["http://es-a:9200"],"fields":{}}`), cur)
	if bad != "" || got.Fields.SeverityFields != "app.sev" || got.Fields.SeverityNumScale != "logback" || got.Fields.ErrorMarkerFields != "-" {
		t.Fatalf("saklı korunmalı: %+v %s", got.Fields, bad)
	}
	// Kanonik saklama: kırpma, .keyword atma, ölçek küçük harf, "-" önce.
	got, bad = mergeESSettings(parse(`{"backend":"elasticsearch","addresses":["http://es-a:9200"],"fields":{"severityFields":" Level , LogLevel.keyword ","severityNumScale":"Syslog","errorMarkerFields":"exc, -"}}`), cur)
	if bad != "" || got.Fields.SeverityFields != "Level,LogLevel" || got.Fields.SeverityNumScale != "syslog" || got.Fields.ErrorMarkerFields != "-,exc" {
		t.Fatalf("kanonik: %+v %s", got.Fields, bad)
	}
	// Boş dize temizler → yerleşikler.
	got, bad = mergeESSettings(parse(`{"backend":"elasticsearch","addresses":["http://es-a:9200"],"fields":{"severityFields":"","severityNumScale":"","errorMarkerFields":""}}`), cur)
	if bad != "" || got.Fields.SeverityFields != "" || got.Fields.SeverityNumScale != "" || got.Fields.ErrorMarkerFields != "" {
		t.Fatalf("temizle: %+v %s", got.Fields, bad)
	}
	for _, body := range []string{
		`{"backend":"elasticsearch","addresses":["http://es-a:9200"],"fields":{"severityFields":"le vel"}}`,
		`{"backend":"elasticsearch","addresses":["http://es-a:9200"],"fields":{"severityNumScale":"log4j"}}`,
		`{"backend":"elasticsearch","addresses":["http://es-a:9200"],"fields":{"errorMarkerFields":"a*"}}`,
	} {
		if _, bad := mergeESSettings(parse(body), cur); bad == "" {
			t.Errorf("400 bekleniyordu: %s", body)
		}
	}
}

func TestRenderTeamLogsTR_UnknownSeverity(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	share := 0.8
	o := teamLogsOutcome{State: teamLogsOK, Fields: []string{"labels.team"}, Values: []string{"team-a"},
		Res: &logstore.TeamLogsResult{UnknownSeverityShare: &share}}
	got := renderTeamLogsTR("team-a", o, now, nil)
	if strings.Contains(got, "hata seviyesinde log yok") || !strings.Contains(got, "%80'inde seviye bilgisi yok") {
		t.Errorf("çoğunluk seviyesizken \"log yok\" denmemeli: %s", got)
	}
	low := 0.2
	o.Res.UnknownSeverityShare = &low
	if got := renderTeamLogsTR("team-a", o, now, nil); !strings.Contains(got, "hata seviyesinde log yok") {
		t.Errorf("eşik altında eski cümle: %s", got)
	}
	o.Res.UnknownSeverityShare = nil
	if got := renderTeamLogsTR("team-a", o, now, nil); !strings.Contains(got, "hata seviyesinde log yok") {
		t.Errorf("ölçülmediyse eski cümle: %s", got)
	}
}

func TestRenderLogErrorsEvidenceTR_UnknownSeverity(t *testing.T) {
	mostlyUnknown := []logstore.LogSeries{
		{Name: "INFO", Points: []logstore.LogPoint{{T: 1, V: 20}}},
		{Name: "OTHER", Points: []logstore.LogPoint{{T: 1, V: 80}}},
	}
	if got := renderLogErrorsEvidenceTR(mostlyUnknown, nil, "svc-a", 3600); !strings.Contains(got, "%80'inde seviye bilgisi yok") {
		t.Errorf("not yok: %s", got)
	}
	withErr := append([]logstore.LogSeries{{Name: "ERROR", Points: []logstore.LogPoint{{T: 1, V: 5}}}}, mostlyUnknown...)
	if got := renderLogErrorsEvidenceTR(withErr, nil, "svc-a", 3600); strings.Contains(got, "seviye bilgisi yok") {
		t.Errorf("ERROR sayılabildiyse not olmamalı: %s", got)
	}
}

func TestBriefingLogsUnknown(t *testing.T) {
	th := briefing.Thresholds{LogMinCount: 20}
	if !briefingLogsUnknown(briefingLogs{State: teamLogsOK, UnknownSeverity: true}, th) {
		t.Error("seviyesiz + bulgu yok → kalem atlanır")
	}
	if briefingLogsUnknown(briefingLogs{State: teamLogsOK, UnknownSeverity: true, Cur: 50}, th) {
		t.Error("hata sayılabildi (taban üstü) → kalem normal akar")
	}
	if briefingLogsUnknown(briefingLogs{State: teamLogsOK}, th) {
		t.Error("seviye görünüyorsa atlanmaz")
	}
}
