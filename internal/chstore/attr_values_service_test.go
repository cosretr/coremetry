package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestServiceAttrValuesSQL(t *testing.T) {
	abs := AttrWindow{From: time.Unix(1000, 0), To: time.Unix(2000, 0)}
	rel := AttrWindow{Since: 6 * time.Hour}
	cases := []struct {
		name, key, like string
		w               AttrWindow
		expr, when      string
		args            []any
	}{
		{"tipli kolon", "http.route", "", rel, "toString(http_route) AS v", "time >= now() - toIntervalSecond(?)",
			[]any{"cart", int64(21600), 50}},
		{"operasyon adı", "name", "", rel, "toString(name) AS v", "toIntervalSecond(?)",
			[]any{"cart", int64(21600), 50}},
		{"span özniteliği, mutlak pencere, arama", "url.path", "%pay%", abs,
			"toString(attr_values[indexOf(attr_keys, ?)]) AS v", "time >= ? AND time <= ? AND v != '' AND v ILIKE ?",
			[]any{"url.path", "cart", abs.From, abs.To, "%pay%", 50}},
		{"kaynak özniteliği", "resource.os.type", "", rel, "toString(res_values[indexOf(res_keys, ?)]) AS v", "toIntervalSecond(?)",
			[]any{"os.type", "cart", int64(21600), 50}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sql, args := serviceAttrValuesSQL("cart", tc.key, tc.like, tc.w, 50, false)
			for _, want := range []string{
				tc.expr, tc.when,
				"service_name = ?", // birincil anahtar: okuma o servisin satırlarında kalır
				"LIMIT 200000", "max_rows_to_read = 20000000", "read_overflow_mode = 'break'", "max_execution_time",
			} {
				if !strings.Contains(sql, want) {
					t.Errorf("SQL'de %q yok:\n%s", want, sql)
				}
			}
			if strings.Contains(sql, "ILIKE") != (tc.like != "") {
				t.Errorf("ILIKE yalnız aramada olmalı:\n%s", sql)
			}
			if n := strings.Count(sql, "?"); n != len(args) || len(args) != len(tc.args) {
				t.Fatalf("bağ sayısı: SQL %d, args %v, beklenen %v", n, args, tc.args)
			}
			for i := range args {
				if args[i] != tc.args[i] {
					t.Errorf("arg %d = %v, beklenen %v", i, args[i], tc.args[i])
				}
			}
		})
	}
}
