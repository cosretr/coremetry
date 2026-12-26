package chstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/ClickHouse/clickhouse-go/v2/lib/proto"
)

// Prod öz-telemetrisi (v0.10.2700 sonrası): worker "code 241 … maximum:
// 7.45 GiB: While executing FillingRightJoinSide", ~630 kez. Düşen kova
// yeniden denenmiyordu.

type memConn struct {
	driver.Conn
	fail func(n int, q string) error
	qs   []string
	args [][]any
	// her Exec'in son tarihi var mıydı (yoksa sürücü 30 sn'de keser)
	deadlines []bool
}

func (c *memConn) Exec(ctx context.Context, q string, args ...any) error {
	_, ok := ctx.Deadline()
	c.deadlines = append(c.deadlines, ok)
	c.qs, c.args = append(c.qs, q), append(c.args, args)
	if c.fail == nil {
		return nil
	}
	return c.fail(len(c.qs)-1, q)
}

var topoJoinWriters = []struct {
	name, target, keyCol string
	run                  func(*Store, time.Time) error
}{
	{"servis kenarı", "topology_edges_5m", "parent_service", func(s *Store, b time.Time) error { return s.WriteTopologyBucket(context.Background(), b) }},
	{"operasyon kenarı", "topology_op_edges_5m", "parent_service", func(s *Store, b time.Time) error { return s.WriteTopologyOpBucket(context.Background(), b) }},
	{"çağıranlar", "service_callers_5m", "caller_service", func(s *Store, b time.Time) error { return s.WriteServiceCallersBucket(context.Background(), b) }},
}

// joinQs — yalnız öz-birleştirme ifadeleri (servis kovasının altyapı
// geçişleri JOIN'siz ve parçalanmaz).
func (c *memConn) joinQs() (qs []string, args [][]any) {
	for i, q := range c.qs {
		if strings.Contains(q, "GLOBAL INNER JOIN") {
			qs, args = append(qs, q), append(args, c.args[i])
		}
	}
	return qs, args
}

func TestTopoJoinRetriesInPartsOn241(t *testing.T) {
	closed := time.Now().Add(-time.Hour).Truncate(5 * time.Minute)
	live := time.Now().Truncate(5 * time.Minute)
	oom := fmt.Errorf("exec: %w", &proto.Exception{Code: 241, Message: "Query memory limit exceeded"})
	whole := func(err error) func(int, string) error {
		return func(_ int, q string) error {
			if strings.Contains(q, "GLOBAL INNER JOIN") && !strings.Contains(q, "cityHash64(service_name)") {
				return err
			}
			return nil
		}
	}
	for _, w := range topoJoinWriters {
		for _, tc := range []struct {
			name    string
			bucket  time.Time
			fail    func(int, string) error
			joins   int
			wantErr bool
		}{
			{"sağlıklı: tek sorgu", closed, nil, 1, false},
			{"241 + kapanmış kova: parçalı", closed, whole(oom), 1 + topoRetryParts, false},
			{"241 + süren kova: yineleme yok", live, whole(oom), 1, true},
			{"zaman aşımı: yineleme yok", closed, whole(context.DeadlineExceeded), 1, true},
			{"parça da düşerse hata döner, diğerleri yazılır", closed, func(_ int, q string) error {
				if strings.Contains(q, "GLOBAL INNER JOIN") && !strings.Contains(q, "% 4 = 2") {
					return oom
				}
				return nil
			}, 1 + topoRetryParts, true},
		} {
			t.Run(w.name+"/"+tc.name, func(t *testing.T) {
				c := &memConn{fail: tc.fail}
				err := w.run(&Store{conn: c}, tc.bucket)
				if (err != nil) != tc.wantErr {
					t.Fatalf("err=%v, hata beklendi mi: %v", err, tc.wantErr)
				}
				for i, d := range c.deadlines {
					if want := tc.bucket.Equal(closed); d != want {
						t.Errorf("ifade %d: uzun süre %v, beklenen %v (yalnız kapanmış kova)", i, d, want)
					}
				}
				qs, args := c.joinQs()
				if len(qs) != tc.joins {
					t.Fatalf("%d JOIN sorgusu, beklenen %d", len(qs), tc.joins)
				}
				if strings.Contains(qs[0], "cityHash64(service_name)") {
					t.Error("ilk deneme parçasız olmalı")
				}
				for i, q := range qs {
					if n := strings.Count(q, "?"); n != len(args[i]) {
						t.Errorf("sorgu %d: %d yer tutucu, %d arg", i, n, len(args[i]))
					}
					if i == 0 {
						continue
					}
					cond := fmt.Sprintf("AND cityHash64(service_name) %% %d = %d", topoRetryParts, i-1)
					_, right, _ := strings.Cut(q, "GLOBAL INNER JOIN")
					right, _, _ = strings.Cut(right, ") AS p")
					if strings.Count(q, cond) != 1 || !strings.Contains(right, cond) {
						t.Errorf("parça %d koşulu (%q) sağ tarafta tam bir kez olmalı:\n%s", i, cond, right)
					}
				}
			})
		}
	}
}

// Parça ekseni hedefin dedup anahtarında olmak ZORUNDA: değilse aynı satır
// iki parçada yarım toplamla yazılır ve ReplacingMergeTree birini siler.
func TestTopoRetryPartAxisIsInDedupKey(t *testing.T) {
	b, err := os.ReadFile("store.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range topoJoinWriters {
		src := string(b)
		i := strings.Index(src, "CREATE TABLE IF NOT EXISTS "+w.target+" ")
		if i < 0 {
			t.Fatalf("%s DDL'i bulunamadı", w.target)
		}
		src = src[i:]
		src = src[strings.Index(src, "ORDER BY ("):]
		if key := src[:strings.Index(src, ")")]; !strings.Contains(key, w.keyCol) {
			t.Errorf("%s: %s dedup anahtarında yok: %s", w.target, w.keyCol, key)
		}
		c := &memConn{}
		if err := w.run(&Store{conn: c}, time.Now().Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		q, _ := c.joinQs()
		if f := strings.Join(strings.Fields(q[0]), " "); !strings.Contains(f, "p.service_name AS "+w.keyCol) {
			t.Errorf("%s: %s sağ tarafın servisinden gelmiyor", w.name, w.keyCol)
		}
	}
}

// Çağıranlar geçişi v0.9.1190'ın disiplinine bağlı kalmalı: eski üçlü (tek
// kova, 4e9 eşik) spill ateşlenemeden 7.45 GiB tavanına çarpıyordu.
func TestServiceCallersSharesTopoMemSettings(t *testing.T) {
	c := &memConn{}
	s := &Store{conn: c}
	if err := s.WriteServiceCallersBucket(context.Background(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	q := c.qs[0]
	if !strings.Contains(q, s.topoJoinMemSettings()) {
		t.Errorf("ortak bellek ayarları yok:\n%s", q[strings.Index(q, "SETTINGS"):])
	}
	if strings.Contains(q, "quantileExact(") || strings.Count(q, "quantilesExact(0.5, 0.95, 0.99)(c.duration)[") != 3 {
		t.Error("üç yüzdelik TEK quantilesExact durumundan okunmalı")
	}
}

func TestIsMemoryLimitErr(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{&proto.Exception{Code: 241}, true},
		{fmt.Errorf("sar: %w", &proto.Exception{Code: 241}), true},
		{errors.New("code: 241, message: Query memory limit exceeded"), true},
		{&proto.Exception{Code: 159}, false},
		{context.DeadlineExceeded, false},
		{errors.New("read tcp: i/o timeout"), false},
	} {
		if got := isMemoryLimitErr(tc.err); got != tc.want {
			t.Errorf("%v: %v, beklenen %v", tc.err, got, tc.want)
		}
	}
}
