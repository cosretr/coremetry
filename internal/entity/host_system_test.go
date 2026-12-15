package entity

import (
	"context"
	"testing"
	"time"
)

// Windows ajanı Faz 1 — yalnız host metriği basan host adayı / terfisi.

func TestMergeSystemHostCands(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cands := map[string]*HostCand{
		"node-a-01": {Name: "node-a-01", Services: map[string]int64{"checkout-api": 5}, ClusterValues: map[string]int64{}, Spans: 5, First: now.Add(-time.Hour), Last: now},
	}
	rows := []SystemHostRow{
		{Name: "win-host-01", Service: "unknown", First: now.Add(-10 * time.Minute), Last: now},
		{Name: "node-a-01", Service: "unknown", First: now.Add(-2 * time.Hour), Last: now.Add(-time.Minute)},
		{Name: "worker-node-3", Service: "unknown", Last: now},                    // KSM node'u
		{Name: "orders-db-0", Service: "unknown", Last: now},                      // KSM pod'u
		{Name: "collector-agent-7d9f8b6c5d-x2x9z", Service: "unknown", Last: now}, // pod şekilli
		{Name: "", Service: "unknown", Last: now},
	}
	MergeSystemHostCands(cands, rows, map[string]bool{"orders-db-0": true}, map[string]bool{"worker-node-3": true})
	if len(cands) != 2 {
		t.Fatalf("adaylar: %v", cands)
	}
	w := cands["win-host-01"]
	if w == nil || w.Spans != 0 || len(w.Services) != 0 || !w.MetricServices["unknown"] || hostSource(w) != SourceHostMetrics {
		t.Fatalf("win-host-01: %+v", w)
	}
	n := cands["node-a-01"]
	if n.Spans != 5 || !n.First.Equal(now.Add(-2*time.Hour)) || !n.Last.Equal(now) || hostSource(n) != SourceSpan {
		t.Fatalf("node-a-01: %+v", n)
	}
	keys := systemHostProofKeys(cands, []string{"win-host-01"})
	if len(keys) != 1 || keys[0] != (HostKey{Name: "win-host-01", Service: "unknown"}) {
		t.Fatalf("anahtarlar: %v", keys)
	}
}

type fakeSysHosts struct {
	rows      []SystemHostRow
	proofs    map[string]HostProof
	reads, pn int
}

func (f *fakeSysHosts) EntitySystemHosts(ctx context.Context, since, until time.Time) ([]SystemHostRow, error) {
	f.reads++
	return f.rows, nil
}

func (f *fakeSysHosts) EntitySystemHostProof(ctx context.Context, keys []HostKey, since, hoursFrom time.Time) ([]HostProof, error) {
	f.pn++
	var out []HostProof
	for _, k := range keys {
		if p, ok := f.proofs[k.Name]; ok {
			p.Name = k.Name
			out = append(out, p)
		}
	}
	return out, nil
}

func TestSyncHostsSystemOnly(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now := t0
	st := newMemStore()
	seen := &errSeen{} // span yok
	sys := &fakeSysHosts{
		rows: []SystemHostRow{
			{Name: "win-host-01", Service: "unknown", First: t0.Add(-10 * time.Minute), Last: t0},
			{Name: "win-host-02", Service: "unknown", First: t0.Add(-10 * time.Minute), Last: t0},
		},
		proofs: map[string]HostProof{
			"win-host-01": {FirstSeen: t0.Add(-30 * time.Hour), Hours: 25},
			"win-host-02": {FirstSeen: t0.Add(-3 * time.Hour), Hours: 3}, // henüz 24 saat değil
		},
	}
	kv := newMemKV()
	sy := NewSyncer(&fakeSource{}, st, func() Resolved { return Resolved{} })
	sy.now = func() time.Time { return now }
	sy.SetSeenReader(seen)
	sy.SetHostProof(&fakeProof{})
	sy.SetSystemHosts(sys)
	sy.SetLive(kv)

	sy.Tick(context.Background())
	open := st.open[HostClusterID]
	if _, ok := open["host:win-host-01"]; !ok {
		t.Fatalf("metrik kanıtlı host kalıcı olmalı: %v", open)
	}
	if _, ok := open["host:win-host-02"]; ok {
		t.Fatal("24 saati dolmamış ad kalıcı olmamalı")
	}
	if e := st.ents[HostClusterID]["host:win-host-01"]; e.Source != SourceHostMetrics {
		t.Fatalf("kaynak: %+v", e)
	}
	for id := range open {
		if id != "host:win-host-01" {
			t.Fatalf("metrik kolu runs ya da başka satır açmamalı: %s", id)
		}
	}
	snap, err := DecodeLive(kv.m[LiveKey(HostClusterID)])
	if err != nil || len(snap.Hosts) != 2 || !snap.Hosts[0].Stable || snap.Hosts[1].Stable || snap.Hosts[0].Source != SourceHostMetrics {
		t.Fatalf("canlı blob: %+v err=%v", snap.Hosts, err)
	}
	// Kadans: HostEvery dolmadan ikinci okuma yok; canlı blob önbellekten.
	now = t0.Add(time.Minute)
	sy.Tick(context.Background())
	if sys.reads != 1 || sys.pn != 1 {
		t.Fatalf("kadans: reads=%d proofs=%d", sys.reads, sys.pn)
	}
	snap, _ = DecodeLive(kv.m[LiveKey(HostClusterID)])
	if len(snap.Hosts) != 2 {
		t.Fatalf("önbellekten canlı blob: %+v", snap.Hosts)
	}
	// TTL dolunca (okuma başarısız sayılmaz; kaynak boş döner) aday düşer.
	sys.rows = nil
	now = t0.Add(HostEvery)
	sy.Tick(context.Background())
	snap, _ = DecodeLive(kv.m[LiveKey(HostClusterID)])
	if sys.reads != 2 || len(snap.Hosts) != 0 {
		t.Fatalf("boş okuma sonrası: reads=%d hosts=%+v", sys.reads, snap.Hosts)
	}
}

// fakeVMSysHosts — metrik kolu (VM) aynı zamanda system.* okuyucusu.
type fakeVMSysHosts struct {
	fakeSysHosts
	primary bool
}

func (f *fakeVMSysHosts) EntityMetricPairs(context.Context) (MetricSnapshot, error) {
	return MetricSnapshot{}, nil
}
func (f *fakeVMSysHosts) SystemHostsPrimary() bool { return f.primary }

// VM birincilken system.* okuması VM'den, ClickHouse okunmaz (iki kaynak
// birleşmez); kaynak değişince önceki sonuç atılır ve yeni kaynak okunur.
func TestSyncHostsSystemSourcePicksVMWhenPrimary(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now := t0
	ch := &fakeSysHosts{rows: []SystemHostRow{{Name: "ch-host", Service: "unknown", First: t0, Last: t0}}}
	vm := &fakeVMSysHosts{primary: true, fakeSysHosts: fakeSysHosts{rows: []SystemHostRow{{Name: "win-host-01", First: t0, Last: t0}}}}
	kv := newMemKV()
	sy := NewSyncer(&fakeSource{}, newMemStore(), func() Resolved { return Resolved{} })
	sy.now = func() time.Time { return now }
	sy.SetSeenReader(&errSeen{})
	sy.SetHostProof(&fakeProof{})
	sy.SetSystemHosts(ch)
	sy.SetMetricSource(vm)
	sy.SetLive(kv)

	sy.Tick(context.Background())
	snap, _ := DecodeLive(kv.m[LiveKey(HostClusterID)])
	if vm.reads != 1 || ch.reads != 0 || len(snap.Hosts) != 1 || snap.Hosts[0].Name != "win-host-01" {
		t.Fatalf("VM birincil: vm=%d ch=%d hosts=%+v", vm.reads, ch.reads, snap.Hosts)
	}
	vm.primary = false
	now = t0.Add(time.Minute) // kadans dolmadı ama kaynak değişti
	sy.Tick(context.Background())
	snap, _ = DecodeLive(kv.m[LiveKey(HostClusterID)])
	if ch.reads != 1 || len(snap.Hosts) != 1 || snap.Hosts[0].Name != "ch-host" {
		t.Fatalf("CH'ye dönüş: ch=%d hosts=%+v", ch.reads, snap.Hosts)
	}
}
