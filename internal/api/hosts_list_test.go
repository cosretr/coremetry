package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// hostFleet — 2.500 host, CPU'ya göre azalan; en düşük CPU'lu 300'ü susmuş
// (susan süreç CPU 0 bırakır: eski kesme önce onları atıyordu).
func hostFleet(n, silent int) []chstore.HostRow {
	rows := make([]chstore.HostRow, n)
	for i := range rows {
		rows[i] = chstore.HostRow{Host: fmt.Sprintf("host-%04d", i), Services: []string{fmt.Sprintf("svc-%d", i)},
			CPUPct: float64(n-i) / float64(n) * 100, Up: i < n-silent, LastSeen: int64(n - i)}
	}
	return rows
}

func TestHostListKeepsSilentAndAttention(t *testing.T) {
	rows := hostFleet(2500, 300)
	keep := &hostKeep{own: map[string]bool{"host-2150": true}, services: map[string]bool{"svc-2100": true}}
	got := newHostList(rows, nil, 2000, func() *hostKeep { return keep })
	if got.Total != 2500 || !got.Truncated || len(got.Hosts) != 2000 || len(got.Gaps) != 0 {
		t.Fatalf("total=%d truncated=%v shown=%d gaps=%v", got.Total, got.Truncated, len(got.Hosts), got.Gaps)
	}
	silent, by := 0, map[string]bool{}
	for _, r := range got.Hosts {
		by[r.Host] = true
		if !r.Up {
			silent++
		}
	}
	if silent != 300 || !by["host-2150"] || !by["host-2100"] {
		t.Fatalf("silent=%d own=%v service=%v", silent, by["host-2150"], by["host-2100"])
	}
	if !slices.IsSortedFunc(got.Hosts, func(a, b chstore.HostRow) int { return int(b.LastSeen - a.LastSeen) }) {
		t.Fatal("order must stay CPU desc")
	}
}

func TestHostListCap(t *testing.T) {
	names := func(rows []chstore.HostRow) string {
		s := ""
		for _, r := range rows {
			s += r.Host[len("host-000"):]
		}
		return s
	}
	own := func(h ...string) *hostKeep {
		k := &hostKeep{own: map[string]bool{}}
		for _, x := range h {
			k.own[x] = true
		}
		return k
	}
	for _, c := range []struct {
		name      string
		n, silent int
		limit     int
		keep      *hostKeep
		want      string
	}{
		{"fits", 5, 2, 5, nil, "01234"},
		{"silent take at most half while others wait", 9, 5, 4, nil, "0145"},
		{"silent fill the room nobody needs", 9, 8, 4, nil, "0123"},
		{"most recently silent first", 9, 6, 4, nil, "0134"},
		{"own problem before silent", 9, 2, 3, own("host-0006", "host-0005"), "567"},
		{"own problems alone exceed the cap", 6, 0, 2, own("host-0003", "host-0004", "host-0005"), "34"},
	} {
		if got := names(capHostRows(hostFleet(c.n, c.silent), c.keep, c.limit)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestMarkBatchHosts(t *testing.T) {
	isBatch := func(s string) bool { return strings.Contains(s, "-batch") }
	rows := []chstore.HostRow{
		{Host: "job", Services: []string{"shop-batch"}},
		{Host: "mixed", Services: []string{"shop-batch", "shop-web"}},
		{Host: "web", Services: []string{"shop-web"}},
		{Host: "none"},
		{Host: "machine", Services: []string{"shop-batch"}, HostLevel: true},
		{Host: "pod-with-system", Services: []string{"shop-batch"}, HostLevel: true, App: &chstore.HostAppUsage{}},
	}
	markBatchHosts(rows, isBatch)
	for i, want := range []bool{true, false, false, false, false, true} {
		if rows[i].Batch != want {
			t.Errorf("%s: batch=%v, want %v", rows[i].Host, rows[i].Batch, want)
		}
	}
}

// Biten batch pod'ları, çalışan ve gerçekten susmuş host'ların yerini almaz.
func TestHostListEndedBatchLast(t *testing.T) {
	rows := hostFleet(9, 5) // 4..8 susmuş
	for i := 5; i < 9; i++ {
		rows[i].Batch = true
	}
	got := ""
	for _, r := range capHostRows(rows, nil, 6) {
		got += r.Host[len("host-000"):]
	}
	if got != "012345" {
		t.Errorf("%s", got)
	}
}

func TestHostListGaps(t *testing.T) {
	never := func() *hostKeep { t.Fatal("attention is read only when rows must go"); return nil }
	for _, c := range []struct {
		gaps      []string
		n, limit  int
		truncated bool
		want      []string
	}{
		{nil, 3, 5, false, nil},
		{[]string{hostsGapSeries}, 3, 5, true, []string{hostsGapSeries}},
		{[]string{hostsGapOlder}, 3, 5, false, []string{hostsGapOlder}},
		{[]string{hostsGapOlder}, 6, 5, true, []string{hostsGapOlder, hostsGapKeep}},
	} {
		keep := never
		if c.n > c.limit {
			keep = func() *hostKeep { return nil }
		}
		got := newHostList(hostFleet(c.n, 0), c.gaps, c.limit, keep)
		if got.Truncated != c.truncated || !slices.Equal(got.Gaps, c.want) || got.Total != c.n {
			t.Errorf("%v n=%d: %+v", c.gaps, c.n, got)
		}
	}
}

func TestFoldHostKeep(t *testing.T) {
	k := foldHostKeep(
		[]HostAttention{{Host: "win-01", Items: []HostAttentionItem{{Kind: "disk_full"}}}, {Host: "win-02"}},
		&HostProblems{Items: []HostProblem{{Service: "orders", Pod: "orders-1"}, {Service: "billing"}}})
	if !k.own["win-01"] || k.own["win-02"] || !k.own["orders-1"] || k.services["orders"] || !k.services["billing"] {
		t.Fatalf("%+v", k)
	}
}

func TestFoldHostProblems(t *testing.T) {
	got := foldHostProblems([]chstore.Problem{
		{ID: "a", Service: "orders", RuleName: "Hata oranı", Severity: "critical", Description: "%5"},
		{ID: "runtime:gc:orders:orders-1", Service: "orders", RuleID: "runtime-gc"},
		{ID: "x"}, // ne servisi ne pod'u var: hiçbir satıra bağlanamaz
	}, 3)
	if !got.Truncated || len(got.Items) != 2 {
		t.Fatalf("%+v", got)
	}
	if a := got.Items[0]; a.Rule != "Hata oranı" || a.Pod != "" || a.Severity != "critical" || a.Description != "%5" {
		t.Fatalf("%+v", a)
	}
	if b := got.Items[1]; b.Pod != "orders-1" || b.Rule != "runtime-gc" {
		t.Fatalf("%+v", b)
	}
	if e := foldHostProblems(nil, 3); e.Items == nil || e.Truncated {
		t.Fatalf("empty must be [] and complete: %+v", e)
	}
}

// Rolling güncellemede eski pod dizi gövdeli yuvayı yazar: anahtar ayrı.
func TestHostListKeysAreVersioned(t *testing.T) {
	src := &fakeHostSource{name: "vm"}
	to := stackT0
	if k := hostsListKey(src, to, to); k[:9] != "hosts:v2:" {
		t.Fatal(k)
	}
	if hostsListKey(src, to, to) == hostAttentionKey(src, to, to) {
		t.Fatal("slots collide")
	}
}

// Liste beklemekten vazgeçer; okuma düşmez (aynı uçuşu bekleyen /hosts/attention
// hata almaz) ve hazır olan yarım yine kullanılır.
func TestKeepWithinDoesNotCancelSharedReads(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release, finished := make(chan struct{}), make(chan error, 1)
	slow := func(ctx context.Context) ([]HostAttention, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		finished <- ctx.Err()
		return nil, ctx.Err()
	}
	fast := func(context.Context) (*HostProblems, error) {
		return &HostProblems{Items: []HostProblem{{Pod: "orders-1", Service: "orders"}}}, nil
	}
	start := time.Now()
	k := keepWithin(ctx, 50*time.Millisecond, slow, fast)
	if k == nil || !k.own["orders-1"] {
		t.Fatalf("hazır olan yarım kullanılmadı: %+v", k)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("liste %s bekledi", d)
	}
	cancel() // istek bitti
	close(release)
	if err := <-finished; err != nil {
		t.Fatalf("paylaşılan okuma iptal edildi: %v", err)
	}
	bad := func(context.Context) (*HostProblems, error) { return nil, errors.New("down") }
	att := func(context.Context) ([]HostAttention, error) { panic("boom") }
	if k := keepWithin(context.Background(), time.Second, att, bad); k != nil {
		t.Fatalf("ikisi de okunamadı: %+v", k)
	}
}
