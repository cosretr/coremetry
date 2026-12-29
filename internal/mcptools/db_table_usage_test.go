package mcptools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestNormalizeDBTableArgs(t *testing.T) {
	for _, c := range []struct {
		name        string
		in          dbTableUsageArgs
		table, sys  string
		rangeS, lim int
		wantErr     bool
	}{
		{"varsayılan", dbTableUsageArgs{Table: " ORDERS ", DBSystem: "Oracle"}, "ORDERS", "oracle", 3600, 20, false},
		{"tavan", dbTableUsageArgs{Table: "APP.ORDERS", RangeS: 999999, Limit: 900}, "APP.ORDERS", "", 86400, 100, false},
		{"taban", dbTableUsageArgs{Table: "O", RangeS: 5}, "O", "", 300, 20, false},
		{"boş", dbTableUsageArgs{Table: " . "}, "", "", 0, 0, true},
		{"sorgu metni", dbTableUsageArgs{Table: "SELECT 1; DROP"}, "", "", 0, 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			q, r, l, err := normalizeDBTableArgs(c.in)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v", err)
			}
			if q.Table != c.table || q.DBSystem != c.sys || r != c.rangeS || l != c.lim {
				t.Errorf("%+v range=%d limit=%d", q, r, l)
			}
		})
	}
}

func TestDBTableEnvelope(t *testing.T) {
	q := chstore.DBTableUsageQuery{Table: "ORDERS", DBSystem: "oracle"}
	u := chstore.DBTableUsage{
		Apps: []chstore.DBTableApp{
			{Service: "svc-a", DBSystem: "oracle", DBName: "db1", Calls: 200, Errors: 2, TotalMs: 300, Statements: 1,
				Connections: []chstore.DBTableConnection{{ConnectionString: "oracle:thin:@db:1521/x", User: "app", DBName: "db1", SampledSpans: 3}}},
			{Service: "svc-b", DBSystem: "oracle", DBName: "db1", Calls: 10, TotalMs: 10, Statements: 1},
		},
		Statements: []chstore.DBTableStatement{{Hash: "1", Statement: "SELECT ? FROM ORDERS", Calls: 210, Services: []string{"svc-a", "svc-b"}}},
	}
	b, _ := json.Marshal(dbTableEnvelope(q, 3600, 20, u))
	for _, need := range []string{`"total_call_count":210`, `"db_connection_string":"oracle:thin:@db:1521/x"`, `"db_user":"app"`, `"avg_ms":1.5`, `"has_more":false`, `"connections":[]`, "empty connections"} {
		if !strings.Contains(string(b), need) {
			t.Errorf("zarfta yok: %s\n%s", need, b)
		}
	}
	one := dbTableEnvelope(q, 3600, 1, u)
	if one["has_more"] != true || one["application_count"] != 2 || one["total_call_count"] != uint64(210) {
		t.Errorf("kırpılan liste toplamı değiştirdi: %+v", one)
	}
	if e, _ := json.Marshal(dbTableEnvelope(q, 3600, 20, chstore.DBTableUsage{})); !strings.Contains(string(e), "not proof") || !strings.Contains(string(e), `"applications":[]`) {
		t.Errorf("boş sonuç: %s", e)
	}
}
