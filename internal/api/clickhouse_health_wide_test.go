package api

import (
	"errors"
	"strings"
	"testing"
)

func wideQueries(cluster string) map[string]string {
	return map[string]string{
		"slowCount": chSlowCountSQL(cluster), "slowList": chSlowListSQL(cluster), "parts": chPartHotspotsSQL(cluster),
		"mutCount": chMutationsSQL(cluster, "count()", "LIMIT 1"), "lagCount": chReplicationLagSQL(cluster, "count()", "LIMIT 1"),
		"mergeCount": chMergeCountSQL(cluster),
	}
}

// Kutuların sayısı bütün düğümlerden gelir ve listelerin LIMIT'i değildir.
func TestCHHealthWideQueries(t *testing.T) {
	for name, q := range wideQueries("c1") {
		for _, want := range []string{"clusterAllReplicas('c1', system.", "LIMIT", "max_execution_time"} {
			if !strings.Contains(q, want) {
				t.Errorf("%s: %q yok", name, want)
			}
		}
		if strings.HasSuffix(name, "Count") && (!strings.Contains(q, "count()") || strings.Contains(q, "LIMIT 20")) {
			t.Errorf("%s: sayı LIMIT'li listeden gelemez: %s", name, q)
		}
	}
	if q := chPartHotspotsSQL(""); !strings.Contains(q, "ORDER BY max_pp DESC") || !strings.Contains(q, "GROUP BY host, database, table, partition") {
		t.Errorf("parça baskısı tek bölümde ölçülür: %s", q)
	}
}

func TestMeasuredTotal(t *testing.T) {
	if got := measuredTotal(0, nil); !got.Measured || got.Value != 0 {
		t.Errorf("ölçülmüş sıfır: %+v", got)
	}
	if got := measuredTotal(3, errors.New("kapalı")); got.Measured || got.Error != "kapalı" {
		t.Errorf("okunamayan sayı sıfır gibi görünemez: %+v", got)
	}
}
