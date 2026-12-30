package chstore

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Servis düzeyi ölçülerin satır artışı uç nokta serilerini tabandan düşürmez:
// tavan ölçü başınadır. Tazelik koşulu yalnız istenince ve argümanlarıyla gelir.
func TestMLBaselineSQL(t *testing.T) {
	plain, fresh := mlBaselineSQL(0), mlBaselineSQL(2)
	for _, q := range []string{plain, fresh} {
		if !strings.Contains(q, "LIMIT 20000 BY multiIf(startsWith(part, '*|'), part, startsWith(part, 'metric_'), splitByChar('#', part)[1], '')") || !strings.Contains(q, "max_execution_time") {
			t.Errorf("tavan: %s", q)
		}
	}
	const cond = "AND (part NOT IN (?) OR bucket >= ?)"
	if strings.Contains(plain, cond) || strings.Count(fresh, cond) != 2 || strings.Count(plain, "?") != 8 || strings.Count(fresh, "?") != 12 {
		t.Errorf("tazelik koşulu:\n%s\n%s", plain, fresh)
	}
}

// İşaret bir kez yazılır, sonra hep aynı kova okunur.
func TestMLFullSince(t *testing.T) {
	var qs []string
	var app [][]any
	s := &Store{conn: episodeFakeConn{queries: &qs, appended: &app}}
	first := time.Unix(1_800_000_000, 0)
	read := func(v map[string][]byte, at time.Time) time.Time {
		t.Helper()
		got, err := s.MLFullSince(WithSettingsSnapshot(context.Background(), NewSettingsSnapshot(v)), MLSvcRTFullSinceKey, at)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(nil, first); !got.Equal(first) || len(app) != 1 {
		t.Fatalf("ilk okuma: %v, %d yazım", got, len(app))
	}
	saved := map[string][]byte{app[0][0].(string): []byte(app[0][1].(string))}
	if got := read(saved, first.Add(24*time.Hour)); !got.Equal(first) || len(app) != 1 {
		t.Fatalf("sonraki okuma: %v, %d yazım", got, len(app))
	}
}
