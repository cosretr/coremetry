package chstore

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Paketin süzdüğü her sütun tablonun DDL'inde olmalı: yanlış ad DumpAIExportTable'da
// "missing" olur, dosya sessizce BOŞ çıkar.
func TestTriageExportTablesColumnsExist(t *testing.T) {
	b, err := os.ReadFile("store.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, tb := range TriageExportTables {
		i := strings.Index(src, "CREATE TABLE IF NOT EXISTS "+tb.Name+" (")
		if i < 0 {
			t.Errorf("%s: DDL bulunamadı", tb.Name)
			continue
		}
		ddl := src[i:]
		ddl = ddl[:strings.Index(ddl, "ORDER BY")]
		if !regexp.MustCompile(`(?m)^\s*` + tb.TimeCol + `\s+DateTime64\(9\)`).MatchString(ddl) {
			t.Errorf("%s.%s DDL'de yok", tb.Name, tb.TimeCol)
		}
		if !tb.Final || !strings.Contains(ddl, "ReplacingMergeTree") {
			t.Errorf("%s: RMT tablosu FINAL okunmalı", tb.Name)
		}
		if q, ok := aiExportSelectSQL(tb, []AIExportColumn{{tb.TimeCol, "DateTime64(9)"}}); !ok || !strings.Contains(q, tb.Name+" FINAL WHERE") {
			t.Errorf("%s: sorgu kurulamadı: %s", tb.Name, q)
		}
	}
}
