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
	q, args := lastProblemSendsSQL([]string{"a", "b"}, time.Unix(0, 5))
	if strings.Count(q, "?") != len(args) || strings.Count(maintenanceNoticeListSQL, "?") != 2 {
		t.Fatal("yer tutucu sayısı")
	}
	for _, want := range []string{"toDateTime64(?, 9, 'UTC')", "ok = 1", "'watcher'", "'policy'", "LIMIT ?", "max_execution_time"} {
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
