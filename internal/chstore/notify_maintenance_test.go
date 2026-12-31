package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestMaintenanceNoticeVerdict(t *testing.T) {
	now := time.Date(2027, 1, 5, 2, 0, 0, 0, time.UTC)
	m := MaintenanceNotice{ProblemID: "p", HeldAt: now.Add(-time.Hour).UnixNano()}
	recent := MaintenanceNotice{ProblemID: "p", HeldAt: now.Add(-time.Minute).UnixNano()}
	at := func(status string, resolvedAgo time.Duration) *Problem {
		p := &Problem{ID: "p", Status: status}
		if status == "resolved" {
			r := now.Add(-resolvedAgo).UnixNano()
			p.ResolvedAt = &r
		}
		return p
	}
	for _, c := range []struct {
		name     string
		m        MaintenanceNotice
		p        *Problem
		silenced bool
		want     string
	}{
		{"açık, pencere sürüyor", m, at("open", 0), true, MaintenanceNoticeWait},
		{"açık, pencere bitti", m, at("open", 0), false, MaintenanceNoticeSend},
		{"üstlenildi", m, at("acknowledged", 0), false, MaintenanceNoticeDrop},
		{"üstlenildi, pencere sürüyor (geri alınabilir)", m, at("acknowledged", 0), true, MaintenanceNoticeWait},
		{"pencerede kapandı", m, at("resolved", time.Minute), true, MaintenanceNoticeDrop},
		{"önceki açılışın kapanışı okundu", recent, at("resolved", 2*time.Minute), false, MaintenanceNoticeWait},
		{"eski kapanış, okuma artık kesin", m, at("resolved", 2*time.Hour), false, MaintenanceNoticeDrop},
		{"satır henüz görünmüyor", recent, nil, false, MaintenanceNoticeWait},
		{"satır yok", m, nil, false, MaintenanceNoticeDrop},
	} {
		if got := MaintenanceNoticeVerdict(c.m, c.p, c.silenced, now); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMaintenanceEscalationVerdict(t *testing.T) {
	now := time.Date(2027, 1, 5, 2, 0, 0, 0, time.UTC)
	old := MaintenanceNotice{ProblemID: "p", HeldAt: now.Add(-time.Hour).UnixNano(), Escalated: true}
	recent := MaintenanceNotice{ProblemID: "p", HeldAt: now.Add(-time.Minute).UnixNano(), Escalated: true}
	open, ack := &Problem{ID: "p", Status: "open"}, &Problem{ID: "p", Status: "acknowledged"}
	for _, c := range []struct {
		name     string
		m        MaintenanceNotice
		p        *Problem
		priority string
		silenced bool
		want     string
	}{
		{"hâlâ P1", old, open, "P1", false, MaintenanceNoticeSend},
		{"pencere sürüyor", old, open, "P1", true, MaintenanceNoticeWait},
		{"pencerede indi, yine çıkabilir", old, open, "P2", true, MaintenanceNoticeWait},
		{"önceliği düştü", old, open, "P2", false, MaintenanceNoticeDrop},
		{"satır yükselmeden önceki olabilir", recent, open, "P2", false, MaintenanceNoticeWait},
		{"üstlenildi", old, ack, "P1", false, MaintenanceNoticeDrop},
		{"satır yok", old, nil, "", false, MaintenanceNoticeDrop},
	} {
		if got := MaintenanceEscalationVerdict(c.m, c.p, c.priority, c.silenced, now); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Atlanmadan ÖNCEKİ gönderim sayılmaz: aynı kimliğin önceki açılışına ait
// olabilir (ölümcül exception, küme Problem'i).
func TestMaintenanceNoticeNotified(t *testing.T) {
	m := MaintenanceNotice{ProblemID: "p", HeldAt: 200}
	for last, want := range map[int64]bool{0: false, 100: false, 199: false, 200: true, 250: true} {
		if m.Notified(last) != want {
			t.Errorf("son gönderim %d: want %v", last, want)
		}
	}
}

func TestMaintenanceNoticeRowAndSQL(t *testing.T) {
	m := MaintenanceNotice{ProblemID: "r:svc-a", HeldAt: 2}
	v, err := maintenanceNoticeRow(m, "pending")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := maintenanceNoticeFromRow(v.ID, v.OwnerID, v.Name, v.Page, v.QueryString); !ok || got != m {
		t.Fatalf("gidiş dönüş: %+v %v", got, ok)
	}
	for name, bad := range map[string][3]string{
		"kullanıcı satırı": {v.ID, "u1", "pending"}, "mezar taşı": {v.ID, "", ""}, "başka kimlik": {"nmw:x", "", "pending"},
		"başka açılış": {"nmw:r:svc-a:3", "", "pending"},
	} {
		if _, ok := maintenanceNoticeFromRow(bad[0], bad[1], bad[2], v.Page, v.QueryString); ok {
			t.Errorf("%s kabul edildi", name)
		}
	}
	if _, ok := systemSavedViewPages[NotifyMaintenancePage]; !ok {
		t.Error("sistem sayfası kayıtlı değil: /api/views yazabilir")
	}
	// Yeni türler: v1.0.25'in "nmw:" listesine girmez, biçimi Problem'inkini değiştirmez.
	if v.ID != "nmw:r:svc-a:2" || v.QueryString != `{"problemId":"r:svc-a","heldAt":2}` {
		t.Errorf("Problem kaydının v1.0.25 biçimi değişti: %s %s", v.ID, v.QueryString)
	}
	for _, kind := range []string{NotifyKindIncident, NotifyKindException} {
		km := MaintenanceNotice{ProblemID: "x:y", HeldAt: 2, Kind: kind}
		kv, _ := maintenanceNoticeRow(km, "pending")
		if strings.HasPrefix(kv.ID, "nmw:") || !strings.HasPrefix(kv.ID, "nmx:") {
			t.Errorf("%s: eski pod bu kaydı Problem sanır: %s", kind, kv.ID)
		}
		if got, ok := maintenanceNoticeFromRow(kv.ID, "", kv.Name, kv.Page, kv.QueryString); !ok || got != km {
			t.Errorf("%s gidiş dönüş: %+v %v", kind, got, ok)
		}
	}
	p1 := MaintenanceNotice{ProblemID: "exception-group:ora:aa:p1", HeldAt: 2, Kind: NotifyKindException}
	low := p1
	low.Lowered = true
	lv, _ := maintenanceNoticeRow(low, "pending")
	if got, ok := maintenanceNoticeFromRow(lv.ID, "", lv.Name, lv.Page, lv.QueryString); !ok || got != low || lv.ID != maintenanceNoticeID(p1) {
		t.Fatalf("Lowered aynı satırın üstüne yazılır: %+v", lv)
	}
	// Yükselme: v1.0.26+ kimliği tutmadığı için okumaz (açılış sanıp göndermez).
	esc := MaintenanceNotice{ProblemID: "r:svc-a", HeldAt: 2, Escalated: true}
	ev, _ := maintenanceNoticeRow(esc, "pending")
	if got, ok := maintenanceNoticeFromRow(ev.ID, "", ev.Name, ev.Page, ev.QueryString); !ok || got != esc || ev.ID != "nmx:escalation:r:svc-a:2" {
		t.Fatalf("yükselme gidiş dönüş: %+v %v", ev, ok)
	}
	unknown, _ := maintenanceNoticeRow(MaintenanceNotice{ProblemID: "x", HeldAt: 2, Kind: "ileride"}, "pending")
	if _, ok := maintenanceNoticeFromRow(unknown.ID, "", unknown.Name, unknown.Page, unknown.QueryString); ok {
		t.Error("bilinmeyen tür kabul edildi")
	}
	for _, q := range []string{maintenanceNoticeListSQL, maintenanceSweepListSQL} {
		if !strings.Contains(q, "(startsWith(id, 'nmw:') OR startsWith(id, 'nmx:'))") {
			t.Errorf("iki önek de okunmalı: %s", q)
		}
	}
	q, args := lastProblemSendsSQL([]string{"a", "b"}, time.Unix(0, 5))
	if strings.Count(q, "?") != len(args) || strings.Count(maintenanceNoticeListSQL, "?") != 2 {
		t.Fatal("yer tutucu sayısı")
	}
	for _, want := range []string{"toDateTime64(?, 9, 'UTC')", "ok = 1", "'watcher'", "'incident'", "'exception'", "'policy'", "LIMIT ?", "max_execution_time"} {
		if !strings.Contains(q, want) {
			t.Errorf("sorgu %q içermiyor", want)
		}
	}
}

// Süpürme yalnız sonuçlanmış eski kayıtları siler: bekleyen ya da birleşmemiş
// "pending" sürümü duran kimlik listelenmez.
func TestMaintenanceNoticeSweepSQL(t *testing.T) {
	for _, want := range []string{"page = ?", "HAVING max(name) = '' AND max(version) < ?", "LIMIT ?", "max_execution_time"} {
		if !strings.Contains(maintenanceSweepListSQL, want) {
			t.Errorf("liste %q içermiyor", want)
		}
	}
	if strings.Contains(maintenanceSweepListSQL, "FINAL") {
		t.Error("FINAL birleşmemiş bekleyen sürümü gizler")
	}
	if want := "DELETE WHERE page = ? AND name = '' AND version < ? AND id IN (?)"; !strings.HasSuffix(maintenanceSweepDeleteSQL, want) {
		t.Errorf("silme yüklemi: %s", maintenanceSweepDeleteSQL)
	}
}
