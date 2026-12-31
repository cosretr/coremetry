package api

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// hostFleet — CPU'ya göre azalan; en düşük CPU'lu `silent` tanesi susmuş.
func hostFleet(n, silent int) []chstore.HostRow {
	rows := make([]chstore.HostRow, n)
	for i := range rows {
		rows[i] = chstore.HostRow{Host: fmt.Sprintf("host-%04d", i), Services: []string{fmt.Sprintf("svc-%d", i)},
			CPUPct: float64(n-i) / float64(n) * 100, Up: i < n-silent, LastSeen: int64(n - i)}
	}
	return rows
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

// Rolling güncellemede eski pod kesik listeyi yazar: anahtar ayrı.
func TestHostListKeysAreVersioned(t *testing.T) {
	src := &fakeHostSource{name: "vm"}
	to := stackT0
	if k := hostsListKey(src, to, to); k[:9] != "hosts:v3:" {
		t.Fatal(k)
	}
	if hostsListKey(src, to, to) == hostAttentionKey(src, to, to) {
		t.Fatal("slots collide")
	}
}

// Operatör 2026-12-27: "sınırı kaldır". Hiçbir satır düşmez, sıra korunur.
func TestHostListKeepsEveryHost(t *testing.T) {
	rows := hostFleet(12_000, 300)
	got := newHostList(rows, []string{hostsGapOlder})
	if got.Total != 12_000 || len(got.Hosts) != 12_000 || got.Truncated || !slices.Equal(got.Gaps, []string{hostsGapOlder}) {
		t.Fatalf("total=%d shown=%d truncated=%v gaps=%v", got.Total, len(got.Hosts), got.Truncated, got.Gaps)
	}
	if last := got.Hosts[11_999]; last.Up || last.Host != "host-11999" {
		t.Fatalf("susmuş host sonda durmalı: %+v", last)
	}
	if !newHostList(rows, []string{hostsGapSeries}).Truncated {
		t.Fatal("okuma tavanı söylenmeli")
	}
}

// Liste 1 MB'ı aşarsa Redis'e yazılmaz ve her açılış bütün okumayı bekler.
// Gerçeğe yakın gürültü: ad, ondalık ve zaman her satırda farklı.
func TestHostListOfTenThousandFitsTheSharedCache(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	rows := make([]chstore.HostRow, 10_000)
	for i, h := range podNames(len(rows)) {
		rows[i] = chstore.HostRow{Host: h, Services: []string{fmt.Sprintf("customer-service-%04d", r.Intn(1500))}, HasCPU: true, Up: true,
			CPUPct: r.Float64() * 100, MemBytes: r.Float64() * 4e9, MemPct: r.Float64() * 100, MemLimitBytes: 4e9, MemLimitKind: chstore.HostLimitHeap,
			LastSeen: stackT0.UnixNano() - r.Int63n(int64(5*time.Minute))}
	}
	kinds := HostKinds{}
	for i, r := range rows {
		c := fmt.Sprintf("cluster-%02d", i%20)
		kinds.Hosts = append(kinds.Hosts, HostKind{Host: r.Host, PodMatches: 1, Middleware: []string{middlewareJBoss},
			Pod: &HostPodRef{ClusterID: c, Cluster: c, Namespace: r.Services[0], Name: r.Host, Node: fmt.Sprintf("worker-%d-%d", i%20, i%97)}})
	}
	for what, v := range map[string]any{"liste": hostListAttempt{At: stackT0, List: newHostList(rows, nil)}, "tür": kinds} {
		body, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		env, err := encodeEnvelope(body, "", stackT0)
		if err != nil {
			t.Fatalf("%s: %d KB gövde paylaşılan önbelleğe sığmadı: %v", what, len(body)>>10, err)
		}
		t.Logf("%s: gövde %d KB, Redis'te %d KB", what, len(body)>>10, len(env)>>10)
	}
}

// Üstlenilmiş Problem sürer: listeden yalnız çözülenler dışlanır.
func TestHostProblemsFilterKeepsAcknowledged(t *testing.T) {
	f := hostProblemsFilter()
	if f.Status != "" || !slices.Equal(f.NotStatuses, []string{"resolved"}) {
		t.Errorf("Status=%q NotStatuses=%v", f.Status, f.NotStatuses)
	}
	if f.SubjectKind != chstore.ProblemKindService || f.Limit != hostProblemsCap {
		t.Errorf("özne ve tavan korunmalı: %+v", f)
	}
}
