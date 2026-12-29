package api

// Sunucu sayfası, gelen metriğe göre (operatör 2026-12-25).

import (
	"context"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var stackT0 = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// minuteSer — dakikada bir nokta.
func minuteSer(vals []float64, keys ...string) chstore.SpanMetricSeries {
	s := chstore.SpanMetricSeries{GroupKey: keys}
	for i, v := range vals {
		s.Points = append(s.Points, pt(stackT0.Add(time.Duration(i)*time.Minute), v))
	}
	return s
}

func TestUptimeSeconds(t *testing.T) {
	for _, tc := range []struct {
		name string
		vals []float64
		want int64
		ok   bool
	}{
		{"saniye", []float64{600, 660, 720}, 720, true},
		{"milisaniye", []float64{600_000, 660_000, 720_000}, 720, true},
		{"yeniden başladı: ölçü son artıştan", []float64{9000, 9060, 5}, 5, true},
		{"tek nokta", []float64{600}, 0, false},
		{"artmıyor", []float64{600, 600}, 0, false},
	} {
		if got, ok := uptimeSeconds(minuteSer(tc.vals).Points); got != tc.want || ok != tc.ok {
			t.Errorf("%s: %d %v, want %d %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestStateSince(t *testing.T) {
	for _, tc := range []struct {
		name    string
		vals    []float64
		sec     int64
		atLeast bool
	}{
		{"pencerede durdu", []float64{3, 3, 5, 5, 5}, 120, false},
		{"hep durmuş: alt sınır", []float64{5, 5, 5}, 120, true},
		{"duruyor → durdu ayrı durum", []float64{3, 6, 5}, 0, false},
	} {
		if sec, al := stateSince(minuteSer(tc.vals).Points); sec != tc.sec || al != tc.atLeast {
			t.Errorf("%s: %d %v", tc.name, sec, al)
		}
	}
}

func stackSource() *fakeSysSource {
	exists := map[string]bool{chstore.HostSysMemUse: true, "iis_request_count_total": true, "windows_paging_file_usage_percent": true}
	for _, set := range [][]string{iisPoolState, iisPoolUptime, iisQueueCount, iisQueueAge, iisRejected, iisConnections, iisNetwork, hostFilesystem, hostDiskIO, hostNetIO, winProcQueue, winCommitted} {
		exists[set[0]] = true
	}
	return &fakeSysSource{
		fakeHostSource: &fakeHostSource{name: "vm", exists: exists},
		keys:           map[string][]string{chstore.HostSysMemUse: {"host_name", "state"}},
	}
}

func TestBuildHostStackIIS(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := stackSource()
	data := map[string][]chstore.SpanMetricSeries{
		"iis.application_pool.state":  {minuteSer([]float64{3, 5, 5}, "pay"), minuteSer([]float64{3, 3, 3}, "orders"), minuteSer([]float64{3}, "_Total")},
		"iis.application_pool.uptime": {minuteSer([]float64{60, 120, 180}, "orders"), minuteSer([]float64{60, 120, 180}, "pay")},
		"iis.request.rejected":        {minuteSer([]float64{0, 1, 0.5}, "pay")},
		"iis.request.queue.count":     {minuteSer([]float64{2}, "orders")},
		"iis_request_count_total":     {minuteSer([]float64{3, 4}, "orders-site", "get"), minuteSer([]float64{1, 2}, "orders-site", "post"), minuteSer([]float64{0, 1}, "orders-site", "head"), minuteSer([]float64{9, 9}, "_Total", "get")},
		"iis.network.io":              {minuteSer([]float64{100}, "orders-site", "sent"), minuteSer([]float64{40}, "orders-site", "received")},
		"system.filesystem.usage":     {minuteSer([]float64{88}, "E:", "used"), minuteSer([]float64{12}, "E:", "free"), minuteSer([]float64{10}, "C:", "used"), minuteSer([]float64{90}, "C:", "free")},
	}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) { return data[q.Name], nil }
	st, err := buildHostStack(context.Background(), lockedSource{src, make(chan struct{}, 1)}, "win-01", stackT0.Add(-time.Hour), stackT0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "iis" || st.IIS == nil || st.Windows != nil {
		t.Fatalf("kind %q iis %v windows %v", st.Kind, st.IIS != nil, st.Windows != nil)
	}
	pools := st.IIS.Pools
	if len(pools) != 2 || pools[0].Name != "pay" || pools[0].State != "stopped" || pools[1].State != "running" {
		t.Fatalf("pools %+v", pools)
	}
	if p := pools[0]; *p.SinceSec != 60 || p.SinceAtLeast || *p.Rejected != 90 || p.Queue != nil {
		t.Errorf("pay since=%d atLeast=%v rejected=%v queue=%v", *p.SinceSec, p.SinceAtLeast, *p.Rejected, p.Queue)
	}
	if p := pools[1]; *p.SinceSec != 180 || *p.Queue != 2 || p.Rejected != nil {
		t.Errorf("orders %+v", p)
	}
	if len(st.IIS.Sites) != 1 {
		t.Fatalf("sites %+v", st.IIS.Sites)
	}
	if s := st.IIS.Sites[0]; *s.RequestsPerSec != 7 || *s.GetPerSec != 4 || *s.PostPerSec != 2 || s.Connections != nil || *s.SentPerSec != 100 || *s.RecvPerSec != 40 {
		t.Errorf("site %+v", s)
	}
	if r := st.IIS.Requests; len(r) != 1 || r[0].Points[1].Value != 7 {
		t.Errorf("requests %+v", r)
	}
	if r := st.IIS.RejectedPerMin; len(r) != 1 || r[0].Points[1].Value != 60 {
		t.Errorf("rejected %+v", r)
	}
	if q := st.IIS.Queue; len(q) != 1 || q[0].GroupKey[0] != "orders" || q[0].Points[0].Value != 2 {
		t.Errorf("queue %+v", q)
	}
	if len(st.Disks) != 2 || st.Disks[0].Name != "E:" || st.Disks[0].UsedPct != 88 {
		t.Errorf("disks %+v", st.Disks)
	}
	for _, f := range src.filters {
		want := 1
		if f.Name == "system.filesystem.usage" {
			want = 2 // sahte dosya sistemleri dışarıda
		}
		if len(f.Filters) != want || f.Filters[0].Key != "host_name" || f.Filters[0].Values[0] != "win-01" || !f.PlainSeries {
			t.Errorf("%s: filters %+v plain %v", f.Name, f.Filters, f.PlainSeries)
		}
	}
}

// Sökülen disk ve silinen havuz, aralığın başındaki değeriyle "şu an" sayılmaz.
func TestBuildHostStackDropsEndedSeries(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := stackSource()
	old := func(v float64, keys ...string) chstore.SpanMetricSeries {
		return chstore.SpanMetricSeries{GroupKey: keys, Points: []chstore.SpanMetricPoint{pt(stackT0.Add(-40*time.Minute), v)}}
	}
	data := map[string][]chstore.SpanMetricSeries{
		"iis.application_pool.state": {old(5, "legacy"), minuteSer([]float64{3}, "orders")},
		"iis.request.rejected":       {old(1, "legacy")},
		"iis_request_count_total":    {old(4, "legacy-site", "get"), minuteSer([]float64{3}, "orders-site", "get")},
		"system.filesystem.usage":    {old(97, "E:", "used"), old(3, "E:", "free"), minuteSer([]float64{10}, "C:", "used"), minuteSer([]float64{90}, "C:", "free")},
	}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) { return data[q.Name], nil }
	st, err := buildHostStack(context.Background(), lockedSource{src, make(chan struct{}, 1)}, "win-01", stackT0.Add(-time.Hour), stackT0)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Disks) != 1 || st.Disks[0].Name != "C:" {
		t.Errorf("diskler %+v", st.Disks)
	}
	if p := st.IIS.Pools; len(p) != 1 || p[0].Name != "orders" {
		t.Errorf("havuzlar %+v", p)
	}
	if s := st.IIS.Sites; len(s) != 1 || s[0].Name != "orders-site" {
		t.Errorf("siteler %+v", s)
	}
	if len(st.IIS.Requests) != 2 {
		t.Errorf("grafik aralığın tamamını çizer: %+v", st.IIS.Requests)
	}
}

// slowSource — tek metrik ctx bitene dek cevap vermez.
type slowSource struct {
	lockedSource
	slow string
}

func (s slowSource) QueryMetric(ctx context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
	if q.Name == s.slow {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.lockedSource.QueryMetric(ctx, q)
}

func TestBuildHostStackBudget(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := stackSource()
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if q.Name == "system.filesystem.usage" {
			return []chstore.SpanMetricSeries{minuteSer([]float64{10}, "/", "used"), minuteSer([]float64{90}, "/", "free")}, nil
		}
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := buildHostStackWithin(ctx, 200*time.Millisecond, slowSource{lockedSource{src, make(chan struct{}, 1)}, "system.network.io"}, "h", stackT0.Add(-time.Hour), stackT0)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil || len(st.Disks) != 1 || len(st.Failed) != 1 || st.Failed[0] != "network" {
		t.Fatalf("yavaş aile ötekileri bekletmemeli: %+v (%v)", st, ctx.Err())
	}
}

// IIS metriği depoda var ama bu sunucudan gelmiyor → bölüm yok.
func TestBuildHostStackWithoutIIS(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := stackSource()
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		switch q.Name {
		case "windows.system.processor_queue_length":
			return []chstore.SpanMetricSeries{minuteSer([]float64{3}, "branch-web")}, nil
		case "windows.memory.committed":
			return []chstore.SpanMetricSeries{minuteSer([]float64{8e9}, "branch-web")}, nil
		}
		return nil, nil
	}
	st, err := buildHostStack(context.Background(), lockedSource{src, make(chan struct{}, 1)}, "win-02", stackT0.Add(-time.Hour), stackT0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "windows" || st.IIS != nil || st.Windows == nil || st.Disks == nil || st.DiskIO == nil {
		t.Fatalf("%+v", st)
	}
	if st.Service != "branch-web" || len(st.Windows.ProcessorQueue) != 1 { // olay günlüğü bu adla okunur
		t.Errorf("servis %q, kuyruk %+v", st.Service, st.Windows.ProcessorQueue)
	}
	if c := st.Windows.CommittedBytes; len(c) != 1 || c[0].Points[0].Value != 8e9 {
		t.Errorf("ayrılan bellek %+v", c)
	}
}

// Windows sayaçları uzaktan kapatılmış: sunucu yine Windows, servis adı disk
// metriğinden; olay günlüğü bu adla okunur. Linux diskinde ne tür ne ek okuma.
func TestBuildHostStackPerfCountersOff(t *testing.T) {
	for _, tc := range []struct {
		mount, kind, service string
	}{{"C:", "windows", "branch-web"}, {"/", "", ""}} {
		resetHostSysPlans()
		src := stackSource()
		src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
			if q.Name != "system.filesystem.usage" {
				return nil, nil
			}
			if q.GroupBy[0] == "mountpoint" {
				return []chstore.SpanMetricSeries{minuteSer([]float64{10}, tc.mount, "used"), minuteSer([]float64{90}, tc.mount, "free")}, nil
			}
			return []chstore.SpanMetricSeries{minuteSer([]float64{10}, "branch-web")}, nil
		}
		st, err := buildHostStack(context.Background(), lockedSource{src, make(chan struct{}, 1)}, "win-03", stackT0.Add(-time.Hour), stackT0)
		if err != nil {
			t.Fatal(err)
		}
		if st.Kind != tc.kind || st.Service != tc.service || st.Windows != nil {
			t.Errorf("%s: tür %q servis %q", tc.mount, st.Kind, st.Service)
		}
	}
	resetHostSysPlans()
}

func TestBuildHostAttention(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := stackSource()
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		switch q.Name {
		case "iis.application_pool.state":
			return []chstore.SpanMetricSeries{minuteSer([]float64{5}, "web-01", "pay"), minuteSer([]float64{2}, "web-01", "orders")}, nil
		case "windows.system.processor_queue_length":
			return []chstore.SpanMetricSeries{minuteSer([]float64{1}, "web-01"), minuteSer([]float64{1}, "batch-01")}, nil
		case "system.filesystem.usage":
			if q.Filters[0].Op != "IN" || len(q.Filters[0].Values) != 2 {
				t.Errorf("disk sorgusu daraltılmamış: %+v", q.Filters)
			}
			return []chstore.SpanMetricSeries{minuteSer([]float64{88}, "batch-01", "E:", "used"), minuteSer([]float64{12}, "batch-01", "E:", "free")}, nil
		}
		return nil, nil
	}
	got, err := buildHostAttention(context.Background(), src, stackT0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Host != "batch-01" || got[0].Kind != "windows" || got[1].Kind != "iis" {
		t.Fatalf("%+v", got)
	}
	if it := got[0].Items; len(it) != 1 || it[0].Kind != "disk_full" || it[0].Pct != 88 {
		t.Errorf("batch-01 %+v", it)
	}
	if it := got[1].Items; len(it) != 1 || it[0].Kind != "pool_stopped" || it[0].Name != "pay" {
		t.Errorf("web-01 %+v", it)
	}
	// Diski okunmayan sunucu "temiz" sayılmaz.
	if !got[0].DiskRead || got[1].DiskRead {
		t.Errorf("diskRead: %v %v", got[0].DiskRead, got[1].DiskRead)
	}
}

// Windows sunucusu yoksa disk hiç sorulmaz.
func TestBuildHostAttentionNoWindowsSkipsDisks(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := stackSource()
	src.queryFn = func(chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) { return nil, nil }
	got, err := buildHostAttention(context.Background(), src, stackT0)
	if err != nil || len(got) != 0 || got == nil {
		t.Fatalf("%v %v", got, err)
	}
	for _, f := range src.filters {
		if f.Name == "system.filesystem.usage" {
			t.Error("disk sorgulandı")
		}
	}
}

func TestHostStackReaderKeysOnClickHouse(t *testing.T) {
	src := &fakeHostSource{name: metricSourceCH}
	rd, err := newHostStackReader(context.Background(), src, stackT0, stackT0, 60)
	if err != nil || rd.hostKey != "resource.host.name" || rd.resource != "resource." {
		t.Fatalf("%+v %v", rd, err)
	}
}

// lockedSource — sahte kaynak eşzamanlı çağrıya hazır değil.
type lockedSource struct {
	*fakeSysSource
	sem chan struct{}
}

func (l lockedSource) MetricExists(ctx context.Context, n string) (bool, error) {
	l.sem <- struct{}{}
	defer func() { <-l.sem }()
	return l.fakeSysSource.MetricExists(ctx, n)
}

func (l lockedSource) QueryMetric(ctx context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
	l.sem <- struct{}{}
	defer func() { <-l.sem }()
	return l.fakeSysSource.QueryMetric(ctx, q)
}

// Disk doluluğu grafiği: tablodaki disklerin yüzdesi, eksik an boşluk.
func TestFoldDiskUsed(t *testing.T) {
	fs := []chstore.SpanMetricSeries{
		minuteSer([]float64{80, 90, 95}, "C:", "used"), minuteSer([]float64{20, 10}, "C:", "free"),
		minuteSer([]float64{1, 1}, "D:", "used"), minuteSer([]float64{3, 1}, "D:", "free"),
		minuteSer([]float64{5}, "X:", "used"), minuteSer([]float64{5}, "X:", "free"), // tabloda yok
	}
	got := foldDiskUsed(fs, []HostDisk{{Name: "C:"}, {Name: "D:"}, {Name: "E:"}})
	if len(got) != 2 || got[0].GroupKey[0] != "C:" || got[1].GroupKey[0] != "D:" {
		t.Fatalf("seriler: %+v", got)
	}
	if p := got[0].Points; len(p) != 2 || p[0].Value != 80 || p[1].Value != 90 || p[0].Time >= p[1].Time {
		t.Errorf("C: %+v", p)
	}
	if p := got[1].Points; len(p) != 2 || p[0].Value != 25 || p[1].Value != 50 {
		t.Errorf("D: %+v", p)
	}
}
