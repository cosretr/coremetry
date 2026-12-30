package api

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestFoldDiskLatency(t *testing.T) {
	disks := []HostDisk{{Name: "C:"}, {Name: "D:"}, {Name: "E:"}}
	spent := []chstore.SpanMetricSeries{
		minuteSer([]float64{9, 0.02, 0.04}, "C:", "read"), minuteSer([]float64{0, 0.3, 0.3}, "C:", "write"),
		minuteSer([]float64{0, 0, 0}, "D:", "read"),
	}
	ops := []chstore.SpanMetricSeries{
		minuteSer([]float64{1, 10, 20}, "C:", "read"), minuteSer([]float64{0, 50, 50}, "C:", "write"),
		minuteSer([]float64{0, 0, 0}, "D:", "read"), minuteSer([]float64{5}, "HarddiskVolume1", "read"),
	}
	// İlk dakika sınırdan eski: sayılmaz.
	foldDiskLatency(disks, spent, ops, stackT0.Add(time.Minute))
	if c := disks[0]; c.ReadMs == nil || *c.ReadMs < 1.99 || *c.ReadMs > 2.01 || c.WriteMs == nil || *c.WriteMs < 5.99 || *c.WriteMs > 6.01 {
		t.Errorf("C: %+v", c)
	}
	// Boşta disk ve hiç ölçüsü olmayan disk: 0 değil, bilinmiyor.
	for _, d := range disks[1:] {
		if d.ReadMs != nil || d.WriteMs != nil {
			t.Errorf("%s: gecikme uydurulmuş", d.Name)
		}
	}
}

func stackDiskSource(mount string, fail map[string]bool) *fakeSysSource {
	src := stackSource()
	src.exists["system.disk.operation_time"], src.exists["system.disk.operations"] = true, true
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if fail[q.Name] || fail["*"] {
			return nil, errors.New("down")
		}
		switch q.Name {
		case "system.filesystem.usage":
			return []chstore.SpanMetricSeries{minuteSer([]float64{71}, mount, "used"), minuteSer([]float64{29}, mount, "free")}, nil
		case "system.disk.operation_time":
			return []chstore.SpanMetricSeries{minuteSer([]float64{0.02}, mount, "read")}, nil
		case "system.disk.operations":
			return []chstore.SpanMetricSeries{minuteSer([]float64{10}, mount, "read")}, nil
		}
		return nil, nil
	}
	return src
}

// Düşen kaynak yalnız kendi alanını boş bırakır ve adı yanıtta yazar.
func TestBuildHostStackPartial(t *testing.T) {
	for _, tc := range []struct {
		name, mount string
		fail        map[string]bool
		failed      []string
		disks       int
		latency     bool
		err         bool
	}{
		{name: "hepsi geldi", mount: "C:", disks: 1, latency: true},
		{name: "IIS okunamadı", mount: "C:", fail: map[string]bool{"iis.application_pool.state": true}, failed: []string{"iis"}, disks: 1, latency: true},
		{name: "gecikme okunamadı", mount: "C:", fail: map[string]bool{"system.disk.operations": true}, failed: []string{"diskLatency"}, disks: 1},
		{name: "diskler okunamadı", mount: "C:", fail: map[string]bool{"system.filesystem.usage": true}, failed: []string{"disks"}},
		{name: "Linux: gecikme sorulmaz", mount: "/", fail: map[string]bool{"system.disk.operations": true}, disks: 1},
		{name: "hiçbiri okunamadı", mount: "C:", fail: map[string]bool{"*": true}, err: true},
	} {
		resetHostSysPlans()
		st, err := buildHostStack(context.Background(), lockedSource{stackDiskSource(tc.mount, tc.fail), make(chan struct{}, 1)}, "srv-01", stackT0.Add(-10*time.Minute), stackT0)
		if tc.err {
			if err == nil {
				t.Errorf("%s: hata bekleniyordu", tc.name)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !slices.Equal(st.Failed, tc.failed) || len(st.Disks) != tc.disks {
			t.Errorf("%s: failed %v disks %+v", tc.name, st.Failed, st.Disks)
		}
		if tc.disks > 0 && (st.Disks[0].ReadMs != nil) != tc.latency {
			t.Errorf("%s: gecikme %v", tc.name, st.Disks[0].ReadMs)
		}
	}
	resetHostSysPlans()
}

func TestReportsPodName(t *testing.T) {
	for _, tc := range []struct {
		label string
		want  bool
	}{{"shop-cart-0", true}, {"another-pod", false}, {"", false}} {
		src := &fakeHostSource{name: "vm", exists: map[string]bool{chstore.InstCPUSources[0]: true}}
		src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
			if q.GroupBy[0] != "k8s.pod.name" || q.Filters[0].Values[0] != "shop-cart-0" {
				t.Errorf("sorgu %+v", q)
			}
			return []chstore.SpanMetricSeries{minuteSer([]float64{1}, tc.label)}, nil
		}
		got, err := reportsPodName(context.Background(), src, "shop-cart-0", stackT0)
		if err != nil || got != tc.want {
			t.Errorf("%q: %v %v", tc.label, got, err)
		}
	}
}

func TestAddAgentRecord(t *testing.T) {
	rows := []chstore.HostOS{
		{Host: "win-01", Type: "windows", Text: "Windows Server 2022", AgentVersion: "1.0.26"},
		{Host: "vm-01", Type: "linux", Text: "Red Hat Enterprise Linux 8.9"}, // yalnız Collector
	}
	for host, want := range map[string][2]string{
		"win-01": {"Windows Server 2022", "1.0.26"}, "vm-01": {"Red Hat Enterprise Linux 8.9", ""}, "kayitsiz": {"", ""},
	} {
		st := &HostStack{Host: host}
		st.addAgentRecord(rows)
		if got := [2]string{st.OSText, st.AgentVersion}; got != want {
			t.Errorf("%s: %v, want %v", host, got, want)
		}
	}
}
