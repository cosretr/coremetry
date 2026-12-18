package chstore

import (
	"strings"
	"testing"
	"time"
)

// TestSlowQueriesWhereServiceFilter — 2026-12-18 (Databases tur 1, D1):
// /databases ?dbcaller= ifade kartlarına da uygulanır. Servis süzgeci iki
// yolda da yalnız doluyken eklenir; boşken yüklem eskisinin birebiri (önbellek
// ısıtması ve eski çağıranlar etkilenmez).
func TestSlowQueriesWhereServiceFilter(t *testing.T) {
	from := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	for _, c := range []struct {
		name string
		wc   func(svc string) whereClause
	}{
		{"mv", func(svc string) whereClause { return slowQueriesMVWhere(from, to, "oracle", "orders-db", svc) }},
		{"raw", func(svc string) whereClause { return slowQueriesRawWhere(from, to, "oracle", "orders-db", svc) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			bare, with := c.wc(""), c.wc("billing-api")
			if strings.Contains(bare.sql(), "service_name") {
				t.Fatalf("boş servis süzgeci yükleme girdi: %s", bare.sql())
			}
			if !strings.Contains(with.sql(), "service_name = ?") {
				t.Fatalf("servis yüklemi yok: %s", with.sql())
			}
			if len(with.args) != len(bare.args)+1 || with.args[len(with.args)-1] != "billing-api" {
				t.Fatalf("bağ sırası: %v", with.args)
			}
			if strings.Count(with.sql(), "?") != len(with.args) {
				t.Fatalf("yer tutucu / bağ sayısı ayrıştı: %s %v", with.sql(), with.args)
			}
		})
	}
}

// TestSlowQueriesMVServiceIsOrderByPrefix — servis süzgeci MV'de ucuz önek
// olmalı: db_statement_summary_5m ORDER BY (db_system, db_name,
// service_name, …). Sıra değişirse bu süzgeç sessizce tam tarama olur.
func TestSlowQueriesMVServiceIsOrderByPrefix(t *testing.T) {
	ddl := ""
	for _, q := range canonicalMVs() {
		if strings.Contains(q, "MATERIALIZED VIEW IF NOT EXISTS db_statement_summary_5m") {
			ddl = q
		}
	}
	if ddl == "" {
		t.Fatal("db_statement_summary_5m DDL bulunamadı")
	}
	if !strings.Contains(ddl, "ORDER BY (db_system, db_name, service_name, stmt_hash, time_bucket)") {
		t.Fatalf("ORDER BY değişti — servis süzgecinin maliyetini yeniden değerlendir:\n%s", ddl)
	}
}
