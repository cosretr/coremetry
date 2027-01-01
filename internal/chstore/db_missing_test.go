package chstore

import "testing"

func TestDBMissingObject(t *testing.T) {
	const ora = "ORA-00942: table or view does not exist"
	for _, c := range []struct{ typ, msg, stmt, kind, obj string }{
		{"java.sql.SQLSyntaxErrorException", ora, "SELECT * FROM shop.orders WHERE id = :1", "table ORA-00942", "SHOP.ORDERS"},
		{"java.sql.SQLSyntaxErrorException", ora + "\n\nhttps://docs.oracle.com/error-help/db/ora-00942/", "", "table ORA-00942", ""},
		{"java.sql.SQLSyntaxErrorException", `ORA-00942: table or view "SHOP"."ORDERS" does not exist`, "", "table ORA-00942", "SHOP.ORDERS"},
		// İki tablodan hangisi yok bilinmez: ad uydurulmaz.
		{"java.sql.SQLSyntaxErrorException", ora, "SELECT 1 FROM orders o JOIN items i ON 1=1", "table ORA-00942", ""},
		{"org.springframework.jdbc.BadSqlGrammarException", "PreparedStatementCallback; bad SQL grammar [select 1 from x]; nested exception is java.sql.SQLSyntaxErrorException: " + ora, "", "table ORA-00942", ""},
		{"java.sql.SQLSyntaxErrorException", `ORA-00904: "O"."STATUS": invalid identifier`, "SELECT o.status FROM orders o", "column ORA-00904", "O.STATUS"},
		{"java.sql.SQLException", "ORA-06550: line 1, column 7:\nPLS-00201: identifier 'PKG.RUN' must be declared", "", "procedure PLS-00201", "PKG.RUN"},
		{"Oracle.ManagedDataAccess.Client.OracleException", ora, "INSERT INTO audit_log VALUES (1)", "table ORA-00942", "AUDIT_LOG"},
		{"Microsoft.Data.SqlClient.SqlException", "Invalid object name 'dbo.Orders'.", "", "table Invalid object name", "dbo.Orders"},
		{"org.postgresql.util.PSQLException", `ERROR: relation "orders" does not exist`, "", "table relation", "orders"},
		// Virgüllü FROM da iki tablodur; DUAL sayılmaz.
		{"java.sql.SQLSyntaxErrorException", ora, "SELECT 1 FROM orders o, items i WHERE o.id=i.oid", "table ORA-00942", ""},
		{"java.sql.SQLSyntaxErrorException", ora, "INSERT INTO audit_log SELECT 1 FROM dual", "table ORA-00942", "AUDIT_LOG"},
		{"org.postgresql.util.PSQLException", `ERROR: relation "orders" already exists`, "", "", ""},
		{"Microsoft.Data.SqlClient.SqlException", "Invalid column name 'status'.", "", "column Invalid column name", "status"},
		// Oracle sürücüsü: sonuç kümesinde olmayan etiket; sorgu çalışmıştır.
		{"java.sql.SQLException", "Invalid column name", "SELECT 1 FROM orders", "", ""},
		{"java.sql.SQLException", "ORA-17006: Invalid column name", "", "", ""},
		{"jakarta.servlet.ServletException", "Request processing failed: org.springframework.web.client.HttpServerErrorException: 500 " + ora, "", "", ""},
		// Çağrılan servisin hatası bu servisin sorgusu değildir.
		{"org.springframework.web.client.HttpServerErrorException", "500: " + ora, "", "", ""},
		{"java.sql.SQLException", "ORA-00001: unique constraint violated", "INSERT INTO orders", "", ""},
	} {
		kind, obj, ok := DBMissingObject(c.typ, c.msg, c.stmt)
		if kind != c.kind || obj != c.obj || ok != (c.kind != "") {
			t.Errorf("%s %q: %q %q %v, istenen %q %q", c.typ, c.msg, kind, obj, ok, c.kind, c.obj)
		}
	}
}

func TestDBMissingPriorityAndHeadline(t *testing.T) {
	hit := func(trace string, entry bool) ExcGroup {
		g := ExcGroup{Service: "orders", Count: 1, Requests: 1, Traces: []string{trace}, Kind: "table ORA-00942", Object: "ORDERS", FirstNs: 1, LastNs: 1}
		if entry {
			g.EntryRequests, g.EntryTraces = 1, g.Traces
		}
		return g
	}
	for _, c := range []struct {
		name string
		hits []ExcGroup
		want string
	}{
		{"bir istek düştü", []ExcGroup{hit("a", false), hit("a", true)}, "P2"},
		{"istekler düşüyor", []ExcGroup{hit("a", true), hit("b", true)}, "P1"},
		{"iki yutulan, bir düşen", []ExcGroup{hit("a", false), hit("b", false), hit("c", true)}, "P2"},
		{"uygulama hatayı yutuyor", []ExcGroup{hit("a", false), hit("b", false), hit("c", false)}, "P2"},
	} {
		f, _ := SummarizeAppOOM("orders", c.hits, 0)
		sev := "warning"
		if DBMissingSevere(f) {
			sev = "critical"
		}
		p := Problem{RuleID: RuleDBMissing, Metric: DBMissingMetric, Service: "orders", Severity: sev, Value: 400, Threshold: 2, Status: "open", Description: DBMissingSentence(f)}
		if got, _ := computePriority(p, 0, DefaultProblemPriority()); got != c.want {
			t.Errorf("%s: %s", c.name, got)
		}
		if _, m := dbMissingHeadline(p); m.K != "h.dbMissingObj" || m.A["obj"] != "ORDERS" || m.A["code"] != "ORA-00942" {
			t.Errorf("%s: %+v (%s)", c.name, m, p.Description)
		}
	}
}
