package chstore

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Services "Problem" sütunu: en yüksek açık öncelik aynı anlık görüntüden.
func TestOpenProblemCountsFromSnapshotWorstPriority(t *testing.T) {
	now := time.Now().UnixNano()
	recent := now - int64(10*time.Minute)
	snap := NewOpenProblems([]Problem{
		// critical + 3× eşik → P1
		{ID: "a1", RuleID: "r1", Service: "checkout", Severity: "critical", Status: "open", Value: 30, Threshold: 10, Comparator: ">", StartedAt: recent},
		// warning, ihlal küçük → P3
		{ID: "a2", RuleID: "r2", Service: "checkout", Severity: "warning", Status: "open", Value: 11, Threshold: 10, Comparator: ">", StartedAt: recent},
		// critical, küçük ihlal, taze → P2
		{ID: "b1", RuleID: "r3", Service: "login-api", Severity: "critical", Status: "acknowledged", Value: 11, Threshold: 10, Comparator: ">", StartedAt: recent},
		{ID: "c1", RuleID: "r4", Service: "web-bff", Severity: "info", Status: "open", StartedAt: recent},
	})
	got := OpenProblemCountsFromSnapshot(snap, DefaultProblemPriority(), now)
	if c := got["checkout"]; c.Critical != 1 || c.Warning != 1 || c.Total() != 2 || c.WorstPriority != "P1" {
		t.Fatalf("checkout = %+v", c)
	}
	if c := got["login-api"]; c.Total() != 1 || c.WorstPriority != "P2" {
		t.Fatalf("login-api = %+v", c)
	}
	if c := got["web-bff"]; c.Info != 1 || c.WorstPriority != "P3" {
		t.Fatalf("web-bff = %+v", c)
	}
	if _, ok := got["payments"]; ok {
		t.Fatal("açık Problem'i olmayan servis haritada olmamalı")
	}
	if len(OpenProblemCountsFromSnapshot(nil, DefaultProblemPriority(), now)) != 0 {
		t.Fatal("nil anlık görüntü boş harita vermeli")
	}
}

func TestProblemPriorityRank(t *testing.T) {
	if !(ProblemPriorityRank("P1") < ProblemPriorityRank("P2") && ProblemPriorityRank("P2") < ProblemPriorityRank("P3") && ProblemPriorityRank("P3") < ProblemPriorityRank("")) {
		t.Fatal("sıra P1 < P2 < P3 < boş olmalı")
	}
}

func TestServiceDisplayFiltersExclude(t *testing.T) {
	sql, args := ServiceDisplayFilters{ExcludeServices: []string{"checkout", "login-api"}}.having("s", "e", "p")
	if sql != " HAVING service_name NOT IN (?,?)" || len(args) != 2 || args[0] != "checkout" {
		t.Fatalf("sql=%q args=%v", sql, args)
	}
	if (ServiceDisplayFilters{ExcludeServices: []string{"x"}}).Active() {
		t.Fatal("dışlama kullanıcı süzgeci değil, Active() false kalmalı")
	}
	sql, args = ServiceDisplayFilters{ErrorsOnly: true, MinSpans: 5, ExcludeServices: []string{"x"}}.having("s", "e", "p")
	if sql != " HAVING e > 0 AND s >= ? AND service_name NOT IN (?)" || len(args) != 2 || args[1] != "x" {
		t.Fatalf("sql=%q args=%v", sql, args)
	}
}

// SQL metni sınırlı: zaman penceresi, LIMIT, max_execution_time, LIMIT BY.
func TestServicesLastDeploySQLBounded(t *testing.T) {
	for name, sql := range map[string]string{
		"workloads": servicesWorkloadsSQL(3),
		"v1":        latestRolloutsForWorkloadsSQL(2),
		"v2":        latestRolloutsV2ForWorkloadsSQL(2),
	} {
		for _, want := range []string{"toDateTime64(?, 3, 'UTC')", " BY ", "LIMIT 1000 SETTINGS max_execution_time = 10"} {
			if !strings.Contains(sql, want) {
				t.Errorf("%s: %q yok:\n%s", name, want, sql)
			}
		}
	}
	if got := strings.Count(servicesWorkloadsSQL(3), "?"); got != 5 {
		t.Errorf("workloads yer tutucu = %d, 5 bekleniyor", got)
	}
	if !strings.Contains(latestRolloutsForWorkloadsSQL(2), "LIMIT 1 BY cluster_id, namespace, workload") ||
		strings.Count(latestRolloutsForWorkloadsSQL(2), "(?, ?, ?)") != 2 {
		t.Error("v1: iş yükü başına tek satır ve iki demet beklenir")
	}
	if !strings.Contains(latestRolloutsV2ForWorkloadsSQL(1), "FROM rollout_events FINAL") ||
		!strings.Contains(latestRolloutsForWorkloadsSQL(1), "FROM workload_rollouts FINAL") {
		t.Error("kaynak tabloları yanlış")
	}
}

// Açık Problem sayıları dar okumadan: öncelik girdileri var, geniş metin yok,
// kolon sayısı tam okuma ile aynı (scanProblemRow pozisyonel), sorgu sınırlı.
func TestOpenProblemCountsSQLNarrow(t *testing.T) {
	for _, c := range []problemCols{{}, {Comparator: true, Kind: true}} {
		q := openProblemCountsSQL(c)
		for _, want := range []string{"FROM problems FINAL", "status IN ('open', 'acknowledged')", "LIMIT 50000", "max_execution_time = 5", "description", "threshold"} {
			if !strings.Contains(q, want) {
				t.Fatalf("sorguda %q yok: %s", want, q)
			}
		}
		for _, bad := range []string{"ai_summary", "rule_name", "assignee", " pod"} {
			if strings.Contains(q, bad) {
				t.Fatalf("dar okuma %q taşımamalı: %s", bad, q)
			}
		}
		sel := q[strings.Index(q, "SELECT")+6 : strings.Index(q, "FROM")]
		full := problemSelectExprFor(c)
		if a, b := strings.Count(sel, ","), strings.Count(full, ","); a != b {
			t.Fatalf("kolon sayısı %d ≠ tam okuma %d", a+1, b+1)
		}
	}
}

// İnceleme bulgusu (2026-12-18): servis başına tavan × servis sayısı toplam
// LIMIT'i aşmaz — alfabede önde çok iş yüklü servisler sondakileri boş
// bırakamaz.
func TestServicesWorkloadsPerServiceFitsTotal(t *testing.T) {
	for _, n := range []int{1, 3, 20, 50, 100, 500} {
		per := servicesWorkloadsPerService(n)
		if per < 1 || per > ServiceWorkloadsMax || per*n > ServicesLastDeployMaxKeys {
			t.Fatalf("n=%d per=%d: 1..%d ve per×n ≤ %d olmalı", n, per, ServiceWorkloadsMax, ServicesLastDeployMaxKeys)
		}
		if want := fmt.Sprintf("LIMIT %d BY service_name", per); !strings.Contains(servicesWorkloadsSQL(n), want) {
			t.Fatalf("n=%d: %q yok", n, want)
		}
	}
	if !strings.Contains(servicesWorkloadsSQL(3), "ORDER BY service_name, max(bucket) DESC") {
		t.Fatal("servis içinde en son etkin iş yükü önce sıralanmalı")
	}
}
