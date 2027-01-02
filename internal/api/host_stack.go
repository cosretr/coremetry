package api

// host_stack.go — sunucu sayfası, gelen metriğe göre (operatör onayı
// 2026-12-25; docs/frontend/mockups/windows-sunucu-metrikleri.html).
//
//	GET /api/hosts/stack?host=     — tek sunucu: IIS (site / havuz), disk, ağ,
//	                                 Windows sayaçları + sunucunun kendi servis
//	                                 adı. Gelmeyen ailenin bölümü yanıtta
//	                                 yoktur (ayar yok).
//	GET /api/hosts/attention       — liste: tür (iis / windows) + dikkat
//	                                 (durmuş havuz, dolu disk).
//
// Kaynak metricSource seam'i (CH ya da VM, /hosts'un geri kalanıyla aynı).
// Maliyet: önce varlık yoklaması; tek sunucu ≤ 14 QueryMetric (4 paralel),
// Windows'ta disk gecikmesi için 2 daha, ≤ 6 sa, ≤ 60 nokta; Windows sayaçları kapalıysa servis adı için ≤ 3 okuma daha. Liste 15 dk pencere, 5 dk adım; disk yalnız Windows
// sunucuları için okunur (≤ hostAttentionHostCap ad).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func init() { registerRoutesExtra("host-stack", (*Server).registerHostStackRoutes) }

func (s *Server) registerHostStackRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts/stack", s.getHostStack)
	mux.HandleFunc("GET /api/hosts/attention", s.getHostAttention)
}

// Ajanın gönderdiği adlar. Birden çok yazım: adı `_count` ile biten sayaç
// VM'de `…_count_total` olur ve `%` birimi `_percent` eki alır; ikisini de
// seam'in ad kuralı üretmez (vmetrics/names.go "Known cost").
var (
	iisPoolState   = []string{"iis.application_pool.state"}
	iisPoolUptime  = []string{"iis.application_pool.uptime"}
	iisQueueCount  = []string{"iis.request.queue.count"}
	iisQueueAge    = []string{"iis.request.queue.age.max"}
	iisRejected    = []string{"iis.request.rejected"}
	iisRequests    = []string{"iis.request.count", "iis_request_count_total"}
	iisConnections = []string{"iis.connection.active"}
	iisNetwork     = []string{"iis.network.io"}
	hostFilesystem = []string{"system.filesystem.usage"}
	hostDiskIO     = []string{"system.disk.io"}
	hostNetIO      = []string{"system.network.io"}
	winProcQueue   = []string{"windows.system.processor_queue_length"}
	winCommitted   = []string{"windows.memory.committed"}
	winPageFile    = []string{"windows.paging_file.usage", "windows_paging_file_usage_percent"}
)

const (
	hostStackParallel    = 4
	hostStackItemCap     = 200 // site / havuz / disk satır tavanı
	hostAttentionHostCap = 500
	hostAttentionWindow  = 15 * time.Minute
	hostAttentionStep    = 300
	hostDiskWarnPct      = 85.0
)

// IISSite — bir sitenin son değerleri. nil = o sayaç gelmedi (0 değil).
type IISSite struct {
	Name           string   `json:"name"`
	RequestsPerSec *float64 `json:"requestsPerSec"`
	GetPerSec      *float64 `json:"getPerSec"`
	PostPerSec     *float64 `json:"postPerSec"`
	Connections    *float64 `json:"connections"`
	SentPerSec     *float64 `json:"sentPerSec"`
	RecvPerSec     *float64 `json:"recvPerSec"`
}

// IISPool — bir uygulama havuzunun son durumu.
type IISPool struct {
	Name  string `json:"name"`
	State string `json:"state"` // running | idle | starting | stopping | stopped | unknown
	// SinceSec — bu durumda geçen süre; SinceAtLeast: değişim pencereden
	// önce, süre alt sınırdır.
	SinceSec     *int64   `json:"sinceSec"`
	SinceAtLeast bool     `json:"sinceAtLeast"`
	Queue        *float64 `json:"queue"`
	OldestMs     *float64 `json:"oldestMs"`
	Rejected     *float64 `json:"rejected"` // penceredeki toplam
}

// HostIIS — IIS bölümü.
type HostIIS struct {
	Sites          []IISSite                  `json:"sites"`
	Pools          []IISPool                  `json:"pools"`
	Requests       []chstore.SpanMetricSeries `json:"requests"`       // site, /sn
	Connections    []chstore.SpanMetricSeries `json:"connections"`    // site
	RejectedPerMin []chstore.SpanMetricSeries `json:"rejectedPerMin"` // havuz, /dk
	Queue          []chstore.SpanMetricSeries `json:"queue"`          // havuz, bekleyen istek
	Network        []chstore.SpanMetricSeries `json:"network"`        // sent | received, bayt/sn
}

// HostDisk — bir dosya sistemi.
type HostDisk struct {
	Name       string  `json:"name"`
	UsedPct    float64 `json:"usedPct"`
	FreeBytes  float64 `json:"freeBytes"`
	TotalBytes float64 `json:"totalBytes"`
	// ReadMs / WriteMs — son 15 dk'nın ortalaması, yalnız Windows. nil = ölçü
	// yok ya da o yönde işlem olmadı.
	ReadMs  *float64 `json:"readMs,omitempty"`
	WriteMs *float64 `json:"writeMs,omitempty"`
}

// HostWindows — Windows sayaçları.
type HostWindows struct {
	ProcessorQueue []chstore.SpanMetricSeries `json:"processorQueue"`
	PageFilePct    []chstore.SpanMetricSeries `json:"pageFilePct"`
	CommittedBytes []chstore.SpanMetricSeries `json:"committedBytes"`
}

// HostStack — GET /api/hosts/stack.
type HostStack struct {
	Host     string                     `json:"host"`
	Service  string                     `json:"service,omitempty"` // sunucunun kendi servis adı; olay günlüğü bu adla okunur
	Kind     string                     `json:"kind"`              // iis | windows | ""
	IIS      *HostIIS                   `json:"iis,omitempty"`
	Windows  *HostWindows               `json:"windows,omitempty"`
	Disks    []HostDisk                 `json:"disks"`
	DiskUsed []chstore.SpanMetricSeries `json:"diskUsed"` // disk, doluluk yüzdesi
	DiskIO   []chstore.SpanMetricSeries `json:"diskIO"`   // read | write, bayt/sn
	Network  []chstore.SpanMetricSeries `json:"network"`  // receive | transmit, bayt/sn
	OSText   string                     `json:"osText,omitempty"`
	// AgentVersion — sunucuya kurulu Coremetry ajanının sürümü; kayıt yoksa boş.
	AgentVersion string        `json:"agentVersion,omitempty"`
	Pod          *HostStackPod `json:"pod,omitempty"`
	// Failed — okunamayan aileler (iis | disks | diskIO | network | windows |
	// diskLatency). Boş bölüm "yok" demektir, buradaki "bilinmiyor".
	Failed []string `json:"failed,omitempty"`
}

// HostAttentionItem — listedeki tek uyarı.
type HostAttentionItem struct {
	Kind string  `json:"kind"` // pool_stopped | disk_full | service_failed
	Name string  `json:"name"`
	Pct  float64 `json:"pct,omitempty"`
}

// HostAttention — listedeki bir sunucunun türü ve uyarıları.
type HostAttention struct {
	Host  string              `json:"host"`
	Kind  string              `json:"kind"`
	Items []HostAttentionItem `json:"items"`
	// DiskRead — bu sunucunun disk doluluğu okundu. false = disk "temiz" değil,
	// bilinmiyor (metrik gelmedi ya da hostAttentionHostCap'in dışında kaldı).
	DiskRead bool `json:"diskRead"`
	// TopDisk / TopDiskPct — en dolu disk (eşik altında olsa da); DiskRead iken dolar.
	TopDisk    string  `json:"topDisk,omitempty"`
	TopDiskPct float64 `json:"topDiskPct,omitempty"`
	// ServicesUnread — Windows servisleri okunamadı: Items'ta duran servis
	// olmaması "hepsi çalışıyor" demek değildir.
	ServicesUnread bool `json:"servicesUnread,omitempty"`
}

func (s *Server) getHostStack(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	if host == "" {
		http.Error(w, `{"error":"host required"}`, http.StatusBadRequest)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	ids := s.entityClusterIDs() // pod kanıtı kayıtlı cluster'larda aranır
	slices.Sort(ids)
	key := fmt.Sprintf("hosts-stack6:%s:%s:%s:%s", src.Name(), host, fnvStr(ids...), cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		st, err := buildHostStack(ctx, src, host, from, to)
		if err != nil {
			return nil, err
		}
		s.addHostIdentity(ctx, src, st, to)
		if len(st.Failed) > 0 {
			return uncacheable(st), nil
		}
		return st, nil
	})
}

const hostAttentionTTL = 60 * time.Second

// hostAttentionKey — "v3": satır en dolu diski de taşır.
func hostAttentionKey(src metricSource, from, to time.Time) string {
	return "hosts-attention:v3:" + src.Name() + ":" + cacheBucket(from, to)
}

func (s *Server) getHostAttention(w http.ResponseWriter, r *http.Request) {
	from, to := parseFromTo(r, time.Hour)
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	s.serveCached(w, r, hostAttentionKey(src, from, to), hostAttentionTTL, hostAttentionRead(src, to))
}

// hostAttentionRead — dikkat listesinin okuması (sayfa ve sohbet ortak yuva).
func hostAttentionRead(src metricSource, to time.Time) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		rows, err := buildHostAttention(ctx, src, to)
		if err == nil && slices.ContainsFunc(rows, func(a HostAttention) bool { return a.ServicesUnread }) {
			return uncacheable(rows), nil
		}
		return rows, err
	}
}

// hostStackReader — tek kaynağın anahtar yazımı + sorgu kısayolu.
type hostStackReader struct {
	src      metricSource
	hostKey  string
	svcKey   string
	resource string // kaynak özniteliği öneki: CH "resource.", VM ""
	from, to time.Time
	step     int
}

// newHostStackReader — VM'de host etiketi hosts_system_metric.go'nun
// çözümünden gelir (instance'a düşen kurulumlar aynı adı kullanır).
func newHostStackReader(ctx context.Context, src metricSource, from, to time.Time, step int) (*hostStackReader, error) {
	rd := &hostStackReader{src: src, hostKey: "host.name", svcKey: metricServiceKey(src), from: from, to: to, step: step}
	if src.Name() == metricSourceCH {
		rd.resource, rd.hostKey = "resource.", "resource.host.name"
		return rd, nil
	}
	plan, err := hostSysPlanFor(ctx, src)
	for _, l := range []string{plan.MemUse.Host, plan.CPU.Host} {
		if l != "" {
			rd.hostKey = l
			return rd, nil
		}
	}
	return rd, err // etiket çözülemediyse host.name varsayılmaz
}

// query — aday yazımlardan var olan İLKİ; hiçbiri yoksa nil.
func (rd *hostStackReader) query(ctx context.Context, names []string, agg string, groupBy []string, filters []chstore.FilterExpr) ([]chstore.SpanMetricSeries, error) {
	for _, name := range names {
		ok, err := rd.src.MetricExists(ctx, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		return rd.read(ctx, name, agg, groupBy, filters)
	}
	return nil, nil
}

// read — var olduğu bilinen metrik.
func (rd *hostStackReader) read(ctx context.Context, name, agg string, groupBy []string, filters []chstore.FilterExpr) ([]chstore.SpanMetricSeries, error) {
	return rd.src.QueryMetric(ctx, chstore.MetricQueryFilter{
		Name: name, Aggregation: agg, GroupBy: groupBy, Filters: filters, PlainSeries: true,
		From: rd.from, To: rd.to, StepSeconds: rd.step, MaxDataPoints: hostsMetricMaxPoints,
		MaxSeries: hostsSeriesCap,
	})
}

// latest — read'in yalnız SON değeri: seri başına tek nokta, cevap büyükse
// parçalı (hosts_latest.go). Bütün host'ları okuyan yollar bunu kullanır.
func (rd *hostStackReader) latest(ctx context.Context, name string, groupBy []string, filters []chstore.FilterExpr) ([]chstore.SpanMetricSeries, error) {
	src, ok := rd.src.(latestSource)
	if !ok { // ClickHouse
		return rd.read(ctx, name, "last", groupBy, filters)
	}
	out, err := src.QueryMetricLatest(ctx, vmetrics.LatestQuery{Filter: chstore.MetricQueryFilter{
		Name: name, Aggregation: "last", GroupBy: groupBy, Filters: filters, PlainSeries: true,
		From: rd.from, To: rd.to, MaxSeries: hostsLatestSeriesCap,
	}})
	if errors.Is(err, vmetrics.ErrPartial) { // gelen seriler doğru, eskisi gibi kullanılır
		log.Printf("[hosts] %s: %v", name, err)
		err = nil
	}
	return out, err
}

// queryLatest — query'nin son değer hâli: aday yazımlardan var olan ilki.
func (rd *hostStackReader) queryLatest(ctx context.Context, names []string, groupBy []string, filters []chstore.FilterExpr) ([]chstore.SpanMetricSeries, error) {
	for _, name := range names {
		if ok, err := rd.src.MetricExists(ctx, name); err != nil {
			return nil, err
		} else if ok {
			return rd.latest(ctx, name, groupBy, filters)
		}
	}
	return nil, nil
}

// hostStackBudget — sunucu sayfasının metrik okumalarına ayrılan toplam süre;
// yetişmeyen aile Failed'e yazılır, sayfa ötekilerle açılır.
const hostStackBudget = 10 * time.Second

func buildHostStack(ctx context.Context, src metricSource, host string, from, to time.Time) (*HostStack, error) {
	return buildHostStackWithin(ctx, hostStackBudget, src, host, from, to)
}

func buildHostStackWithin(ctx context.Context, budget time.Duration, src metricSource, host string, from, to time.Time) (*HostStack, error) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	from, to = chstore.ClampHostWindow(from, to)
	rd, err := newHostStackReader(ctx, src, from, to, hostsMetricStep(from, to))
	if err != nil {
		return nil, err
	}
	site, pool := rd.resource+"iis.site", rd.resource+"iis.application_pool"
	flt := []chstore.FilterExpr{{Key: rd.hostKey, Op: "=", Values: []string{host}}}

	var state, uptime, queue, age, rejected, requests, conns, siteNet, fs, disk, net, procQ, page, committed []chstore.SpanMetricSeries
	// Düşen okuma yalnız kendi ailesini boş bırakır; hepsi düşerse hata.
	var mu sync.Mutex
	var firstErr error
	failed, errs, reads := map[string]bool{}, 0, 0
	fail := func(family string, err error) {
		mu.Lock()
		defer mu.Unlock()
		failed[family] = true
		errs++
		if firstErr == nil {
			firstErr = err
		}
	}
	var g errgroup.Group
	g.SetLimit(hostStackParallel)
	for _, q := range []struct {
		family  string
		dst     *[]chstore.SpanMetricSeries
		names   []string
		agg     string
		groupBy []string
	}{
		{"iis", &state, iisPoolState, "last", []string{pool}},
		{"iis", &uptime, iisPoolUptime, "last", []string{pool}},
		{"iis", &queue, iisQueueCount, "last", []string{pool}},
		{"iis", &age, iisQueueAge, "last", []string{pool}},
		{"iis", &rejected, iisRejected, "rate", []string{pool}},
		{"iis", &requests, iisRequests, "rate", []string{site, "request"}},
		{"iis", &conns, iisConnections, "avg", []string{site}},
		{"iis", &siteNet, iisNetwork, "rate", []string{site, "direction"}},
		{"disks", &fs, hostFilesystem, "last", []string{"mountpoint", "state"}},
		{"diskIO", &disk, hostDiskIO, "rate", []string{"direction"}},
		{"network", &net, hostNetIO, "rate", []string{"direction"}},
		{"windows", &procQ, winProcQueue, "avg", []string{rd.svcKey}},
		{"windows", &page, winPageFile, "avg", []string{rd.svcKey}},
		{"windows", &committed, winCommitted, "avg", []string{rd.svcKey}},
	} {
		reads++
		g.Go(func() error {
			qf := flt
			if q.family == "disks" {
				qf = append(slices.Clone(flt), pseudoFS)
			}
			out, err := rd.query(ctx, q.names, q.agg, q.groupBy, qf)
			if err != nil {
				fail(q.family, fmt.Errorf("host stack %s: %w", q.names[0], err))
				return nil
			}
			*q.dst = out
			return nil
		})
	}
	_ = g.Wait() // hatalar fail'e yazıldı
	if errs == reads {
		return nil, firstErr
	}

	// "Şu an" satırları yalnız son hostAttentionWindow'da ölçülenlerden: sökülen
	// disk ya da silinen havuz, aralığın başındaki değeriyle güncelmiş gibi
	// durmaz. Grafikler aralığın tamamını çizer.
	live := func(set []chstore.SpanMetricSeries) []chstore.SpanMetricSeries {
		return liveSeries(set, to.Add(-hostAttentionWindow))
	}
	st := &HostStack{Host: host, Disks: foldHostDisks(live(fs)), DiskIO: nonNilSeries(disk), Network: nonNilSeries(net)}
	st.DiskUsed = foldDiskUsed(fs, st.Disks)
	if hasPoints(procQ) || hasPoints(page) || hasPoints(committed) {
		st.Kind, st.Service = "windows", latestService(procQ, page, committed)
		st.Windows = &HostWindows{ProcessorQueue: singleSeries(procQ), PageFilePct: singleSeries(page), CommittedBytes: singleSeries(committed)}
	} else if hasDriveLetter(foldHostDisks(fs)) {
		st.Kind = "windows"
	}
	if hasPoints(state) || hasPoints(requests) || hasPoints(conns) {
		st.Kind = "iis"
		st.IIS = &HostIIS{
			Sites:          foldIISSites(live(requests), live(conns), live(siteNet)),
			Pools:          foldIISPools(live(state), live(uptime), live(queue), live(age), live(rejected), rd.step),
			Requests:       sumSeriesBy(requests, 0),
			Connections:    sumSeriesBy(conns, 0),
			RejectedPerMin: scaleSeries(sumSeriesBy(rejected, 0), 60),
			Queue:          sumSeriesBy(queue, 0),
			Network:        sumSeriesBy(siteNet, 1),
		}
	}
	// Sayaçlar uzaktan kapatılmışsa ad öteki alıcılardan okunur: olay günlüğü
	// bu adla yazılmaya devam eder.
	for i := 0; i < len(serverMetrics) && st.Kind != "" && st.Service == ""; i++ {
		m := serverMetrics[i]
		out, err := rd.query(ctx, m.names, "last", []string{rd.svcKey}, append(slices.Clone(m.filter), flt...))
		if err != nil {
			break // ad bilinmiyorsa olay günlüğü host adıyla aranır
		}
		st.Service = latestService(out)
	}
	if hasDriveLetter(st.Disks) {
		if err := readDiskLatency(ctx, rd, flt, st.Disks); err != nil {
			fail("diskLatency", err)
		}
	}
	for f := range failed {
		st.Failed = append(st.Failed, f)
	}
	sort.Strings(st.Failed)
	return st, nil
}

// liveSeries — SAF: son noktası since'ten yeni seriler.
func liveSeries(set []chstore.SpanMetricSeries, since time.Time) []chstore.SpanMetricSeries {
	return slices.DeleteFunc(slices.Clone(set), func(ser chstore.SpanMetricSeries) bool {
		p, ok := latestPoint(ser)
		return !ok || p.Time < since.UnixNano()
	})
}

// hasDriveLetter — SAF: "C:" gibi bağlama noktası yalnız Windows'ta olur.
func hasDriveLetter(disks []HostDisk) bool {
	return slices.ContainsFunc(disks, func(d HostDisk) bool {
		if len(d.Name) < 2 || d.Name[1] != ':' {
			return false
		}
		c := d.Name[0] | 0x20
		return c >= 'a' && c <= 'z'
	})
}

func buildHostAttention(ctx context.Context, src metricSource, to time.Time) ([]HostAttention, error) {
	if to.IsZero() {
		to = time.Now()
	}
	rd, err := newHostStackReader(ctx, src, to.Add(-hostAttentionWindow), to, hostAttentionStep)
	if err != nil {
		return nil, err
	}
	// Biri okunamazsa hangi sunucunun eksik kaldığı bilinmez: yanıt hata olur,
	// sayfa Dikkat'i "okunamadı" yazar ve liste yine açılır.
	var state, sites, win []chstore.SpanMetricSeries
	var g errgroup.Group
	for _, q := range []struct {
		what    string
		dst     *[]chstore.SpanMetricSeries
		names   []string
		groupBy []string
	}{
		{"pools", &state, iisPoolState, []string{rd.hostKey, rd.resource + "iis.application_pool"}},
		{"sites", &sites, iisConnections, []string{rd.hostKey}},
		{"windows", &win, winProcQueue, []string{rd.hostKey}},
	} {
		g.Go(func() error {
			out, err := rd.queryLatest(ctx, q.names, q.groupBy, nil)
			if err != nil {
				return fmt.Errorf("host attention %s: %w", q.what, err)
			}
			*q.dst = out
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	hosts := map[string]bool{}
	for _, set := range [][]chstore.SpanMetricSeries{state, sites, win} {
		for _, ser := range set {
			if h := groupKeyAt(ser, 0); h != "" && len(ser.Points) > 0 {
				hosts[h] = true
			}
		}
	}
	var fs []chstore.SpanMetricSeries
	if len(hosts) > 0 {
		names := make([]string, 0, len(hosts))
		for h := range hosts {
			names = append(names, h)
		}
		sort.Strings(names)
		if len(names) > hostAttentionHostCap {
			names = names[:hostAttentionHostCap]
		}
		fs, err = rd.queryLatest(ctx, hostFilesystem, []string{rd.hostKey, "mountpoint", "state"},
			[]chstore.FilterExpr{{Key: rd.hostKey, Op: "IN", Values: names}})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil { // satırlar diskRead=false ile döner: "bilinmiyor"
			log.Printf("[hosts] attention: disks could not be read: %v", err)
			fs = nil
		}
	}
	out := foldHostAttention(state, sites, win, fs)
	out, err = addFailedServices(ctx, rd, out)
	if err != nil {
		log.Printf("[hosts] attention: Windows services could not be read: %v", err)
		for i := range out {
			out[i].ServicesUnread = out[i].Kind == "windows"
		}
	}
	return out, nil
}

// foldHostAttention — SAF: liste satırları, host adına göre sıralı.
func foldHostAttention(state, sites, win, fs []chstore.SpanMetricSeries) []HostAttention {
	at := map[string]*HostAttention{}
	mark := func(set []chstore.SpanMetricSeries, kind string) {
		for _, ser := range set {
			h := groupKeyAt(ser, 0)
			if h == "" || len(ser.Points) == 0 {
				continue
			}
			if at[h] == nil {
				at[h] = &HostAttention{Host: h, Items: []HostAttentionItem{}}
			}
			at[h].Kind = kind
		}
	}
	mark(win, "windows")
	mark(sites, "iis")
	mark(state, "iis")
	for _, ser := range state {
		p, ok := latestPoint(ser)
		name := groupKeyAt(ser, 1)
		if a := at[groupKeyAt(ser, 0)]; a != nil && ok && namedInstance(name) && iisStateName(p.Value) == "stopped" {
			a.Items = append(a.Items, HostAttentionItem{Kind: "pool_stopped", Name: name})
		}
	}
	byHost := map[string][]chstore.SpanMetricSeries{}
	for _, ser := range fs {
		if len(ser.GroupKey) < 3 {
			continue
		}
		h := ser.GroupKey[0]
		byHost[h] = append(byHost[h], chstore.SpanMetricSeries{GroupKey: ser.GroupKey[1:], Points: ser.Points})
	}
	out := make([]HostAttention, 0, len(at))
	for h, a := range at {
		sort.Slice(a.Items, func(i, j int) bool { return a.Items[i].Name < a.Items[j].Name })
		disks := foldHostDisks(byHost[h])
		a.DiskRead = len(disks) > 0
		for _, d := range disks {
			if d.UsedPct > a.TopDiskPct {
				a.TopDisk, a.TopDiskPct = d.Name, d.UsedPct
			}
			if d.UsedPct >= hostDiskWarnPct {
				a.Items = append(a.Items, HostAttentionItem{Kind: "disk_full", Name: d.Name, Pct: d.UsedPct})
			}
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

// iisStateName — SAF: IIS havuz durumu (sayaç 1..7). Initialized = havuz
// açık, istek gelmediği için çalışan süreç yok: arıza değil.
func iisStateName(v float64) string {
	switch int(v) {
	case 1:
		return "starting"
	case 2:
		return "idle"
	case 3:
		return "running"
	case 4, 6, 7:
		return "stopping"
	case 5:
		return "stopped"
	}
	return "unknown"
}

func namedInstance(n string) bool { return n != "" && n != "_Total" }

func hasPoints(set []chstore.SpanMetricSeries) bool {
	for _, ser := range set {
		if len(ser.Points) > 0 {
			return true
		}
	}
	return false
}

// latestService — SAF: GroupKey [servis] serilerinden en son örneği gelenin adı
// (service_name değiştirilince eski ad pencerede bir süre daha görünür).
func latestService(sets ...[]chstore.SpanMetricSeries) string {
	name, at := "", int64(0)
	for _, set := range sets {
		for _, ser := range set {
			n := ownServiceName(groupKeyAt(ser, 0))
			if p, ok := latestPoint(ser); ok && n != "" && p.Time > at {
				name, at = n, p.Time
			}
		}
	}
	return name
}

// singleSeries — SAF: servis adına bölünmüş sunucu sayacını tek seriye indirir.
// Ad değişiminde iki ad aynı dilimde olabilir; sonraki yazar, toplanmaz.
func singleSeries(set []chstore.SpanMetricSeries) []chstore.SpanMetricSeries {
	at := map[int64]float64{}
	for _, ser := range set {
		for _, p := range ser.Points {
			at[p.Time] = p.Value
		}
	}
	if len(at) == 0 {
		return []chstore.SpanMetricSeries{}
	}
	out := chstore.SpanMetricSeries{GroupKey: []string{}, Points: make([]chstore.SpanMetricPoint, 0, len(at))}
	for t, v := range at {
		out.Points = append(out.Points, chstore.SpanMetricPoint{Time: t, Value: v})
	}
	sort.Slice(out.Points, func(i, j int) bool { return out.Points[i].Time < out.Points[j].Time })
	return []chstore.SpanMetricSeries{out}
}

// sumSeriesBy — SAF: serileri GroupKey[idx] üzerinde nokta nokta toplar.
// _Total ve adsız örnek düşer. Ad sırası.
func sumSeriesBy(set []chstore.SpanMetricSeries, idx int) []chstore.SpanMetricSeries {
	acc := map[string]map[int64]float64{}
	for _, ser := range set {
		if groupKeyAt(ser, 0) == "_Total" {
			continue
		}
		k := groupKeyAt(ser, idx)
		if !namedInstance(k) {
			continue
		}
		if acc[k] == nil {
			acc[k] = map[int64]float64{}
		}
		for _, p := range ser.Points {
			acc[k][p.Time] += p.Value
		}
	}
	out := make([]chstore.SpanMetricSeries, 0, len(acc))
	for k, pts := range acc {
		ser := chstore.SpanMetricSeries{GroupKey: []string{k}, Points: make([]chstore.SpanMetricPoint, 0, len(pts))}
		for t, v := range pts {
			ser.Points = append(ser.Points, chstore.SpanMetricPoint{Time: t, Value: v})
		}
		sort.Slice(ser.Points, func(i, j int) bool { return ser.Points[i].Time < ser.Points[j].Time })
		out = append(out, ser)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GroupKey[0] < out[j].GroupKey[0] })
	if len(out) > hostStackItemCap {
		out = out[:hostStackItemCap]
	}
	return out
}

func addTo(dst **float64, v float64) {
	if *dst == nil {
		*dst = new(float64)
	}
	**dst += v
}

// foldIISSites — SAF: site başına son değerler.
func foldIISSites(requests, conns, net []chstore.SpanMetricSeries) []IISSite {
	at := map[string]*IISSite{}
	each := func(set []chstore.SpanMetricSeries, fn func(s *IISSite, dim string, v float64)) {
		for _, ser := range set {
			n := groupKeyAt(ser, 0)
			p, ok := latestPoint(ser)
			if !ok || !namedInstance(n) {
				continue
			}
			if at[n] == nil {
				at[n] = &IISSite{Name: n}
			}
			fn(at[n], groupKeyAt(ser, 1), p.Value)
		}
	}
	each(requests, func(s *IISSite, method string, v float64) {
		addTo(&s.RequestsPerSec, v)
		switch method {
		case "get":
			addTo(&s.GetPerSec, v)
		case "post":
			addTo(&s.PostPerSec, v)
		}
	})
	each(conns, func(s *IISSite, _ string, v float64) { addTo(&s.Connections, v) })
	each(net, func(s *IISSite, dir string, v float64) {
		switch dir {
		case "sent":
			addTo(&s.SentPerSec, v)
		case "received":
			addTo(&s.RecvPerSec, v)
		}
	})
	out := make([]IISSite, 0, len(at))
	for _, s := range at {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > hostStackItemCap {
		out = out[:hostStackItemCap]
	}
	return out
}

// foldIISPools — SAF: havuz başına durum; durmuş havuz önce, sonra ad.
func foldIISPools(state, uptime, queue, age, rejected []chstore.SpanMetricSeries, step int) []IISPool {
	at := map[string]*IISPool{}
	each := func(set []chstore.SpanMetricSeries, fn func(p *IISPool, ser chstore.SpanMetricSeries, last float64)) {
		for _, ser := range set {
			n := groupKeyAt(ser, 0)
			p, ok := latestPoint(ser)
			if !ok || !namedInstance(n) {
				continue
			}
			if at[n] == nil {
				at[n] = &IISPool{Name: n, State: "unknown"}
			}
			fn(at[n], ser, p.Value)
		}
	}
	each(state, func(p *IISPool, ser chstore.SpanMetricSeries, last float64) {
		p.State = iisStateName(last)
		sec, atLeast := stateSince(ser.Points)
		p.SinceSec, p.SinceAtLeast = &sec, atLeast
	})
	each(uptime, func(p *IISPool, ser chstore.SpanMetricSeries, last float64) {
		if p.State != "running" && p.State != "idle" {
			return
		}
		if sec, ok := uptimeSeconds(ser.Points); ok {
			p.SinceSec, p.SinceAtLeast = &sec, false
		}
	})
	each(queue, func(p *IISPool, _ chstore.SpanMetricSeries, last float64) { p.Queue = &last })
	each(age, func(p *IISPool, _ chstore.SpanMetricSeries, last float64) { p.OldestMs = &last })
	each(rejected, func(p *IISPool, ser chstore.SpanMetricSeries, _ float64) {
		sum := 0.0
		for _, pt := range ser.Points {
			sum += pt.Value * float64(step)
		}
		p.Rejected = &sum
	})
	out := make([]IISPool, 0, len(at))
	for _, p := range at {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].State == "stopped", out[j].State == "stopped"; a != b {
			return a
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > hostStackItemCap {
		out = out[:hostStackItemCap]
	}
	return out
}

// stateSince — SAF: son durumun kaç saniyedir sürdüğü. Değişim pencerede
// yoksa atLeast=true (süre pencerenin başına kadardır).
func stateSince(pts []chstore.SpanMetricPoint) (sec int64, atLeast bool) {
	if len(pts) == 0 {
		return 0, true
	}
	last := pts[len(pts)-1]
	i := len(pts) - 1
	for i > 0 && iisStateName(pts[i-1].Value) == iisStateName(last.Value) {
		i--
	}
	return (last.Time - pts[i].Time) / int64(time.Second), i == 0
}

// uptimeSeconds — SAF: alıcı birimi ms diye bildirir, sayaç Windows'ta
// geçen SANİYEDİR. Birim varsayılmaz, artış hızından okunur: saniyede ~1
// artıyorsa saniye, ~1000 artıyorsa ms. Ölçülemiyorsa ok=false.
func uptimeSeconds(pts []chstore.SpanMetricPoint) (int64, bool) {
	for i := len(pts) - 1; i > 0; i-- {
		dt := float64(pts[i].Time-pts[i-1].Time) / float64(time.Second)
		dv := pts[i].Value - pts[i-1].Value
		if dt <= 0 || dv <= 0 {
			continue
		}
		last := pts[len(pts)-1].Value
		if dv/dt > 30 {
			last /= 1000
		}
		return int64(last), true
	}
	return 0, false
}

// foldHostDisks — SAF: GroupKey [bağlama noktası, durum] → disk; en dolu önce.
func foldHostDisks(fs []chstore.SpanMetricSeries) []HostDisk {
	type acc struct{ used, free, total float64 }
	at := map[string]*acc{}
	for _, ser := range fs {
		n := groupKeyAt(ser, 0)
		p, ok := latestPoint(ser)
		if !ok || n == "" {
			continue
		}
		if at[n] == nil {
			at[n] = &acc{}
		}
		at[n].total += p.Value
		switch groupKeyAt(ser, 1) {
		case "used":
			at[n].used += p.Value
		case "free":
			at[n].free += p.Value
		}
	}
	out := make([]HostDisk, 0, len(at))
	for n, a := range at {
		if a.used+a.free <= 0 {
			continue
		}
		out = append(out, HostDisk{Name: n, UsedPct: clampPct100(a.used / (a.used + a.free) * 100), FreeBytes: a.free, TotalBytes: a.total})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UsedPct != out[j].UsedPct {
			return out[i].UsedPct > out[j].UsedPct
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > hostStackItemCap {
		out = out[:hostStackItemCap]
	}
	return out
}

// hostDiskChartCap — grafikte en dolu bu kadar disk; tablo hepsini taşır.
const hostDiskChartCap = 12

// foldDiskUsed — SAF: disk başına doluluk yüzdesinin serisi (used / (used + free),
// foldHostDisks ile aynı hesap). Yalnız tablodaki diskler, en dolu önce; iki
// durumdan biri eksik olan an boşluk kalır.
func foldDiskUsed(fs []chstore.SpanMetricSeries, disks []HostDisk) []chstore.SpanMetricSeries {
	type acc struct {
		used, free       float64
		hasUsed, hasFree bool
	}
	at := map[string]map[int64]*acc{}
	for _, ser := range fs {
		n, state := groupKeyAt(ser, 0), groupKeyAt(ser, 1)
		if n == "" || state != "used" && state != "free" {
			continue
		}
		if at[n] == nil {
			at[n] = map[int64]*acc{}
		}
		for _, p := range ser.Points {
			a := at[n][p.Time]
			if a == nil {
				a = &acc{}
				at[n][p.Time] = a
			}
			if state == "used" {
				a.used, a.hasUsed = a.used+p.Value, true
			} else {
				a.free, a.hasFree = a.free+p.Value, true
			}
		}
	}
	out := []chstore.SpanMetricSeries{}
	for _, d := range disks[:min(len(disks), hostDiskChartCap)] {
		s := chstore.SpanMetricSeries{GroupKey: []string{d.Name}, Points: []chstore.SpanMetricPoint{}}
		for ts, a := range at[d.Name] {
			if a.hasUsed && a.hasFree && a.used+a.free > 0 {
				s.Points = append(s.Points, chstore.SpanMetricPoint{Time: ts, Value: clampPct100(a.used / (a.used + a.free) * 100)})
			}
		}
		if len(s.Points) == 0 {
			continue
		}
		sort.Slice(s.Points, func(i, j int) bool { return s.Points[i].Time < s.Points[j].Time })
		out = append(out, s)
	}
	return out
}
