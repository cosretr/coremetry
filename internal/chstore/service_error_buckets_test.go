package chstore

import (
	"strings"
	"testing"
)

func TestServiceErrorBucketsSQL_Shape(t *testing.T) {
	for _, env := range []bool{false, true} {
		q := serviceErrorBucketsSQL(env)
		for _, want := range []string{"time_bucket >= ?", "time_bucket < ?", "LIMIT 300", "max_execution_time", "countIfMerge(error_count_state)"} {
			if !strings.Contains(q, want) {
				t.Errorf("env=%v: %q yok", env, want)
			}
		}
		mv := "FROM service_summary_5m"
		if env {
			mv = "FROM service_env_summary_5m"
		}
		if !strings.Contains(q, mv) || (env && !strings.Contains(q, "deploy_env = ?")) {
			t.Errorf("env=%v: MV / ortam süzgeci yanlış:\n%s", env, q)
		}
	}
}
