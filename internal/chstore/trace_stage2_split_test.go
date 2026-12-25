package chstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// stage2Conn — gönderilen metni ve arg'ları yakalar.
type stage2Conn struct {
	driver.Conn
	maxIDs int // bundan çok id'li sorgu 241 ile düşer (akış sırasında)
	qs     []string
	nargs  []int
	ids    map[string]bool
}

type stage2Rows struct {
	driver.Rows
	err error
}

func (r stage2Rows) Next() bool   { return false }
func (r stage2Rows) Close() error { return nil }
func (r stage2Rows) Err() error   { return r.err }

func (c *stage2Conn) Query(_ context.Context, q string, args ...any) (driver.Rows, error) {
	c.qs, c.nargs = append(c.qs, q), append(c.nargs, len(args))
	nIDs := len(args) - 4 // from, to, limit, offset
	if nIDs > c.maxIDs {
		return stage2Rows{err: errors.New("code: 241, message: Query memory limit exceeded")}, nil
	}
	for _, a := range args[:nIDs] {
		c.ids[a.(string)] = true
	}
	return stage2Rows{}, nil
}

// TestTraceStage2SplitRebuildsPlaceholders — "have no arg for param ? at last
// 3000 positions" (api): servis + Errors listesi 6000 aday taşır; stage 2
// 241 alınca liste ikiye bölünür, ama SQL 6000 `?` ile kalıp 3000 arg'a
// bağlanıyordu. Bellek hatasının kurtarma yolu sürücüde düşüyordu.
func TestTraceStage2SplitRebuildsPlaceholders(t *testing.T) {
	stage2 := func(n int) string {
		return "SELECT 1 FROM trace_summary_5m WHERE trace_id IN (" + chPlaceholders(n) +
			") AND time_bucket >= ? AND time_bucket < ? LIMIT ? OFFSET ?"
	}
	ids := make([]any, traceStage2MaxIDs)
	for i := range ids {
		ids[i] = fmt.Sprintf("t%d", i)
	}
	now := time.Unix(1_700_000_000, 0).UTC()
	f := TraceFilter{From: now.Add(-time.Hour), To: now, Limit: 50}
	// 2000: iki kademe bölünme (6000 → 3000 → 1500).
	c := &stage2Conn{maxIDs: 2000, ids: map[string]bool{}}
	s := &Store{conn: c}
	if _, _, err := s.runTraceStage2(context.Background(), f, stage2, ids, time.Time{}, time.Time{}, 51); err != nil {
		t.Fatal(err)
	}
	for i, q := range c.qs {
		if n := strings.Count(q, "?"); n != c.nargs[i] {
			t.Errorf("sorgu %d: %d yer tutucu, %d arg", i, n, c.nargs[i])
		}
	}
	if len(c.qs) != 7 {
		t.Errorf("1 + 2 + 4 sorgu beklenirdi, %d", len(c.qs))
	}
	if len(c.ids) != len(ids) {
		t.Errorf("%d / %d aday okundu — bölünme id düşürüyor", len(c.ids), len(ids))
	}
}
