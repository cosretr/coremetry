package chstore

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/cilcenk/coremetry/internal/config"
)

// v0.10.2717 — saatlik saklama temizliği hiçbir kurulumda çalışmıyordu: küme
// kipinde çıplak adı (part'ı olmayan sarmalayıcı) tek düğümde arıyor, tek
// düğümde de partition değerini tırnaksız gömüyordu. Yol gerçekten silmeye
// başladığı için yanlış silmeye karşı korumalar da burada sabitlenir.

type retentionRows struct {
	driver.Rows
	data [][]any
	i    int
}

func (r *retentionRows) Next() bool   { r.i++; return r.i <= len(r.data) }
func (r *retentionRows) Close() error { return nil }
func (r *retentionRows) Err() error   { return nil }
func (r *retentionRows) Scan(dest ...any) error {
	for i, d := range dest {
		reflect.ValueOf(d).Elem().Set(reflect.ValueOf(r.data[r.i-1][i]))
	}
	return nil
}

type retentionStrRow struct {
	driver.Row
	v string
}

func (r retentionStrRow) Scan(dest ...any) error { *(dest[0].(*string)) = r.v; return nil }

type retentionConn struct {
	driver.Conn
	engine      string // çıplak adın motoru; "" = şekil sorgusu hata verir
	settings    [][]any
	settingsErr error
	parts       [][]any
	partArgs    [][]any
	partSQL     []string
	exec        []string
}

func (c *retentionConn) QueryRow(context.Context, string, ...any) driver.Row {
	return retentionStrRow{v: "apm"}
}

func (c *retentionConn) Query(_ context.Context, q string, args ...any) (driver.Rows, error) {
	switch {
	case strings.Contains(q, "system_settings"):
		return &retentionRows{data: c.settings}, c.settingsErr
	case strings.Contains(q, "system.parts"):
		c.partSQL, c.partArgs = append(c.partSQL, q), append(c.partArgs, args)
		return &retentionRows{data: c.parts}, nil
	case strings.Contains(q, "hostName(), engine"):
		if c.engine == "" {
			return nil, errors.New("timeout")
		}
		return &retentionRows{data: [][]any{{"h1", c.engine}}}, nil
	}
	return emptyRepeatRows{}, nil
}

func (c *retentionConn) Exec(_ context.Context, q string, _ ...any) error {
	c.exec = append(c.exec, q)
	return nil
}

func retentionStore(c *retentionConn, cluster string) *Store {
	s := &Store{conn: c}
	s.cfg.ClusterName = cluster
	s.ret = config.RetentionConfig{SpansDays: 30, LogsDays: 30, MetricsDays: 30}
	return s
}

func dayID(daysAgo int) string { return time.Now().UTC().AddDate(0, 0, -daysAgo).Format("20060102") }

func TestDropOldPartitionsReachesTheStoredTable(t *testing.T) {
	old := dayID(40)
	for _, tc := range []struct{ name, cluster, engine, table, src, sql string }{
		{"küme", "c1", "Distributed", "spans_local", "clusterAllReplicas('c1', system.parts)",
			"ALTER TABLE `spans_local` ON CLUSTER `c1` DROP PARTITION ID '" + old + "'"},
		{"küme, çıplak ad veriyi taşıyor", "c1", "MergeTree", "spans", "clusterAllReplicas('c1', system.parts)",
			"ALTER TABLE `spans` ON CLUSTER `c1` DROP PARTITION ID '" + old + "'"},
		{"tek düğüm", "", "MergeTree", "spans", "FROM system.parts",
			"ALTER TABLE `spans` DROP PARTITION ID '" + old + "'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &retentionConn{engine: tc.engine, parts: [][]any{{old, uint64(5), uint64(9)}}}
			if err := retentionStore(c, tc.cluster).dropOldPartitions(context.Background(), "spans", 30, false); err != nil {
				t.Fatal(err)
			}
			if len(c.partSQL) != 1 || !strings.Contains(c.partSQL[0], tc.src) || c.partArgs[0][0] != "apm" || c.partArgs[0][1] != tc.table {
				t.Fatalf("tarama yanlış yerde: %v %v", c.partSQL, c.partArgs)
			}
			if !reflect.DeepEqual(c.exec, []string{tc.sql}) {
				t.Fatalf("silme: %q\nbeklenen: %q", c.exec, tc.sql)
			}
		})
	}
}

func TestDropOldPartitionsKeepsOnDoubt(t *testing.T) {
	t.Run("part üst verisi eski ama adı yeni", func(t *testing.T) {
		c := &retentionConn{engine: "Distributed", parts: [][]any{
			{dayID(0), uint64(1), uint64(1)}, {dayID(29), uint64(1), uint64(1)}, {"all", uint64(1), uint64(1)}}}
		if err := retentionStore(c, "c1").dropOldPartitions(context.Background(), "spans", 30, false); err != nil {
			t.Fatal(err)
		}
		if len(c.exec) != 0 {
			t.Fatalf("yeni ya da tanınmayan partition silindi: %q", c.exec)
		}
	})
	t.Run("tablonun şekli okunamadı", func(t *testing.T) {
		c := &retentionConn{parts: [][]any{{dayID(40), uint64(1), uint64(1)}}}
		if err := retentionStore(c, "c1").dropOldPartitions(context.Background(), "spans", 30, false); err == nil || len(c.exec) != 0 {
			t.Fatalf("err=%v exec=%q", err, c.exec)
		}
	})
	t.Run("ayar okunamadı", func(t *testing.T) {
		c := &retentionConn{engine: "Distributed", settingsErr: errors.New("timeout"), parts: [][]any{{dayID(40), uint64(1), uint64(1)}}}
		if err := retentionStore(c, "c1").EnforceRetention(context.Background()); err == nil || len(c.exec) != 0 {
			t.Fatalf("varsayılan süreyle sildi: err=%v exec=%q", err, c.exec)
		}
	})
	t.Run("uzatılmış saklama varsayılana dönmez", func(t *testing.T) {
		c := &retentionConn{engine: "Distributed", settings: [][]any{{"retention.spans", "90d"}, {"retention.logs", "bozuk"}},
			parts: [][]any{{dayID(40), uint64(1), uint64(1)}}}
		if err := retentionStore(c, "c1").EnforceRetention(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(c.exec) == 0 {
			t.Fatal("30 günlük metrik partition'ı düşmeliydi")
		}
		for _, q := range c.exec {
			for _, tbl := range []string{"`spans_local`", "`logs_local`", "`exemplars_local`", "`span_links"} {
				if strings.Contains(q, tbl) {
					t.Errorf("silinmemeliydi: %s", q)
				}
			}
		}
	})
}

func TestPartitionExpired(t *testing.T) {
	cut := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for id, want := range map[string]bool{
		"20261209": true, "20261210": false, "20261225": false, "19700101": true,
		"202611": true, "202612": false,
		"": false, "all": false, "2026-12-01": false, "99999999": false, "1f3a9c0d": false,
	} {
		if got := partitionExpired(id, cut); got != want {
			t.Errorf("%q: %v, beklenen %v", id, got, want)
		}
	}
}

func TestDropLimitHint(t *testing.T) {
	if dropLimitHint(errors.New("code: 60")) != "" || dropLimitHint(nil) != "" {
		t.Error("ilgisiz hata")
	}
	if dropLimitHint(errors.New("code: 359, max_[table/partition]_size_to_drop; max_partition_size_to_drop")) == "" {
		t.Error("sınır hatası açıklanmalı")
	}
}
