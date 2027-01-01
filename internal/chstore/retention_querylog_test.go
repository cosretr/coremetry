package chstore

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// v1.0.57 — query_log aylardır birikmişti (operatör-raporlu, 2027-01-01).
func TestQueryLogCutoff(t *testing.T) {
	for now, want := range map[string]string{
		"2027-01-01T00:00:00Z": "2026-12-01", "2027-01-31T23:59:59Z": "2026-12-01",
		"2027-03-31T12:00:00Z": "2027-02-01", "2026-12-15T12:00:00Z": "2026-11-01",
	} {
		n, _ := time.Parse(time.RFC3339, now)
		if got := queryLogCutoff(n).Format("2006-01-02"); got != want {
			t.Errorf("%s: %s, beklenen %s", now, got, want)
		}
	}
}

func TestQueryLogRetentionKeepsTwoMonths(t *testing.T) {
	n := time.Now().UTC()
	month := func(ago int) string {
		return time.Date(n.Year(), n.Month()-time.Month(ago), 1, 0, 0, 0, 0, time.UTC).Format("200601")
	}
	c := &retentionConn{}
	for _, id := range []string{month(4), month(2), month(1), month(0), "all"} {
		c.parts = append(c.parts, []any{id, uint64(1), uint64(1)})
	}
	retentionStore(c, "c1").enforceQueryLogRetention(context.Background())
	sql := func(id string) string {
		return "ALTER TABLE system.query_log ON CLUSTER `c1` DROP PARTITION ID '" + id + "' SETTINGS max_partition_size_to_drop = 0"
	}
	if want := []string{sql(month(4)), sql(month(2))}; !reflect.DeepEqual(c.exec, want) {
		t.Fatalf("silme: %q\nbeklenen: %q", c.exec, want)
	}
	if len(c.partArgs) != 1 || c.partArgs[0][0] != "system" || c.partArgs[0][1] != "query_log" || !strings.Contains(c.partSQL[0], "clusterAllReplicas('c1', system.parts)") {
		t.Fatalf("tarama: %v %v", c.partSQL, c.partArgs)
	}
}

func TestQueryLogHint(t *testing.T) {
	if queryLogHint(nil) != "" || queryLogHint(errors.New("timeout")) != "" {
		t.Error("ilgisiz hata")
	}
	if queryLogHint(errors.New("code: 497, message: u: Not enough privileges.")) == "" {
		t.Error("yetki hatası açıklanmalı")
	}
}
