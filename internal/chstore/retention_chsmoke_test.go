//go:build chsmoke

package chstore

import (
	"context"
	"testing"
)

// TestCHSmokeRetentionDrop — v0.10.2717. Saklama temizliği gerçek ClickHouse'ta:
// ufkun altındaki gün düşer, içindeki gün kalır. part'ın max_time üst verisinin
// bu sürümde doğru dolduğunu da kanıtlar (dolmasaydı eski gün düşmezdi).
func TestCHSmokeRetentionDrop(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	const tbl = "retention_smoke"
	for _, q := range []string{
		"DROP TABLE IF EXISTS " + tbl,
		"CREATE TABLE " + tbl + " (time DateTime64(9), v UInt64) ENGINE = MergeTree PARTITION BY toDate(time) ORDER BY time",
		"INSERT INTO " + tbl + " SELECT now64(9) - toIntervalDay(d), d FROM (SELECT arrayJoin([0, 1, 28, 33, 60]) AS d)",
	} {
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	t.Cleanup(func() { _ = st.conn.Exec(ctx, "DROP TABLE IF EXISTS "+tbl) })
	if err := st.dropOldPartitions(ctx, tbl, 30, false); err != nil {
		t.Fatal(err)
	}
	var left []uint64
	if err := st.conn.QueryRow(ctx, "SELECT groupArray(v) FROM (SELECT v FROM "+tbl+" ORDER BY v LIMIT 10)").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if len(left) != 3 || left[0] != 0 || left[1] != 1 || left[2] != 28 {
		t.Fatalf("kalan günler %v, beklenen [0 1 28]", left)
	}
}
