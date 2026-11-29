package chstore

import (
	"strings"
	"testing"
)

// Yeni görünüm ucu (entity_trio.go): öneke oturan, sınırlı okuma.
func TestPodSeenBucketsSQLBounded(t *testing.T) {
	for _, ns := range []bool{false, true} {
		sql := podSeenBucketsSQL(ns)
		for _, want := range []string{"FROM entity_seen_5m", "service_name IN (?)", "cluster IN (?)", "time_bucket >= toStartOfFiveMinute(?)", "time_bucket <= ?", "LIMIT 2000", "max_execution_time = 10"} {
			if !strings.Contains(sql, want) {
				t.Fatalf("ns=%v: %q yok:\n%s", ns, want, sql)
			}
		}
		if strings.Contains(sql, "FROM spans") {
			t.Fatal("ham spans okunmamalı")
		}
		if got := strings.Contains(sql, "k8s_namespace IN (?, '')"); got != ns {
			t.Fatalf("namespace koşulu ns=%v iken %v", ns, got)
		}
	}
}
