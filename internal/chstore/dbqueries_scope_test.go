package chstore

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// v0.10.2720 (H8) — sorgu kartı ortam ve cluster'a daralır.
func TestTopDBScope(t *testing.T) {
	for _, tc := range []struct {
		cluster, env, cond string
		args               []any
	}{
		{"", "", "", []any{}},
		{"", "uat", " AND deploy_env = ?", []any{"uat"}},
		{"c1", "", " AND CL = ?", []any{"c1"}},
		{"c1", "uat", " AND CL = ? AND deploy_env = ?", []any{"c1", "uat"}},
	} {
		cond, args := topDBScope("CL", tc.cluster, tc.env)
		if cond != tc.cond || !reflect.DeepEqual(args, tc.args) {
			t.Errorf("(%q, %q) = %q %v; beklenen %q %v", tc.cluster, tc.env, cond, args, tc.cond, tc.args)
		}
	}
	// Koşul sorguya gerçekten giriyor ve LIMIT bağı kapsamdan sonra geliyor.
	b, err := os.ReadFile("dbqueries.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{"db_statement != ''` + scopeCond + `", "append([]any{service, from, to}, scopeArgs...)\n	args = append(args, limit)"} {
		if !strings.Contains(src, want) {
			t.Errorf("GetTopDBQueries kapsamı bağlamıyor: %q", want)
		}
	}
}
