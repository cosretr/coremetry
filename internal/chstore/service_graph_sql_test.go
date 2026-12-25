package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// TestServiceGraphSQLClauseOrder — "Syntax error: failed at position 781
// (LIMIT) (line 14, col 3): LIMIT 20" (sre) ve ikizi "LIMIT 500" (api, kök
// neden kenarları): LIMIT, SETTINGS'ten SONRA ekleniyordu. topN'li her çağrı
// düşüyor, topN'siz (LIMIT'siz) çağrı geçtiği için fark edilmiyordu.
func TestServiceGraphSQLClauseOrder(t *testing.T) {
	for _, one := range []bool{false, true} {
		for _, topN := range []int{0, 20, 300, 500} {
			q := serviceGraphSQL(one, topN)
			limit := fmt.Sprintf("LIMIT %d", topN)
			iOrder, iLimit, iSet := strings.Index(q, "ORDER BY"), strings.Index(q, "LIMIT"), strings.Index(q, "SETTINGS")
			if iSet < 0 || iOrder < 0 || iSet < iOrder {
				t.Fatalf("one=%v topN=%d: ORDER BY / SETTINGS sırası bozuk:\n%s", one, topN, q)
			}
			if topN == 0 {
				if iLimit >= 0 {
					t.Errorf("topN=0 tavansızdır, LIMIT basıldı:\n%s", q)
				}
			} else if !strings.Contains(q, limit) || iLimit < iOrder || iLimit > iSet {
				t.Errorf("one=%v topN=%d: %q, ORDER BY ile SETTINGS arasında olmalı:\n%s", one, topN, limit, q)
			}
			if i := strings.Index(q, "SETTINGS"); strings.Contains(q[i:], "\n") {
				t.Errorf("SETTINGS son satır olmalı, arkasında metin var:\n%s", q[i:])
			}
			want := 2
			if one {
				want = 4
			}
			if n := strings.Count(q, "?"); n != want {
				t.Errorf("one=%v: %d yer tutucu, beklenen %d", one, n, want)
			}
		}
	}
}

// graphConn — gönderilen metni ve arg sayısını yakalar; boş sonuç döner.
type graphConn struct {
	driver.Conn
	qs    []string
	nargs []int
}

type emptyRows struct{ driver.Rows }

func (emptyRows) Next() bool   { return false }
func (emptyRows) Close() error { return nil }
func (emptyRows) Err() error   { return nil }

func (c *graphConn) Query(_ context.Context, q string, args ...any) (driver.Rows, error) {
	c.qs, c.nargs = append(c.qs, q), append(c.nargs, len(args))
	return emptyRows{}, nil
}

// TestGetServiceGraphTopNSendsValidSQL — kablolama: Store metodu saf
// kurucunun metnini gönderir ve arg sayısı yer tutucuya eşittir.
func TestGetServiceGraphTopNSendsValidSQL(t *testing.T) {
	for _, svc := range []string{"", "checkout"} {
		c := &graphConn{}
		s := &Store{conn: c}
		now := time.Unix(1_700_000_000, 0).UTC()
		if _, err := s.GetServiceGraphTopN(context.Background(), svc, 0, now.Add(-time.Hour), now, 20); err != nil {
			t.Fatal(err)
		}
		if len(c.qs) != 1 || c.qs[0] != serviceGraphSQL(svc != "", 20) {
			t.Fatalf("svc=%q: beklenen kurucu metni gönderilmedi: %q", svc, c.qs)
		}
		if n := strings.Count(c.qs[0], "?"); n != c.nargs[0] {
			t.Errorf("svc=%q: %d yer tutucu, %d arg", svc, n, c.nargs[0])
		}
	}
}
