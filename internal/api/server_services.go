package api

// server_services.go — sunucunun KENDİ servisi (operatör 2026-12-25: "Windows'ta
// kurulu ajandan gelen bütün veriyi servis kısmında görmek isterim").
//
//	GET /api/services/{name}/servers?to=   — bu ad en az bir ajanlı sunucunun
//	                                         kendi servisiyse o sunucular.
//
// Ajan sunucudan topladığı veriyi service.name = agent.yaml service_name (yoksa
// bilgisayar adı) ile gönderir; trace'i olmayan bu servis span'den türeyen hiçbir
// listede yoktu. Aynı eşleme üç yeri besler: servis sayfasının "Sunucu" sekmesi,
// /services satırları (span'li servislerin ARDINDAN) ve servis adı araması.
//
// KARAR: kaynak öznitelik service.name + host.name çifti, ad benzerliği değil.
// Metrikler yalnız sunucuyu okuyan alıcıların ürettikleri: windows.* (ajanın
// sayaçları), iis.* ve system.filesystem.usage. system.cpu / memory / network /
// disk BİLEREK yok: Node, Python ve Java kitaplıkları onları uygulamanın kendi
// service.name'iyle de basar, sıradan servis sunucu sanılırdı.
//
// MALİYET: filo için TEK okuma, 60 sn önbellek, bütün servis sayfaları ortak
// kullanır: ≤ 3 MetricExists + ≤ 3 anlık okuma (serverLookback pencerede seri
// başına tek nokta; cevap büyükse parçalı). Ajanı olmayan kurulumda metrikler
// yoktur, sorgu atılmaz. Filo okuması kesildiyse sekme servise ayrıca sorar, /services ilk 1000'i ekler.
// Pencere sayfa aralığı değil, bitişinden geriye 6 saattir: grafikte yakınlaştırınca
// sekme kaybolmaz. Sekme ve /services aynı bitişi okur.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/cilcenk/coremetry/internal/acache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func init() { registerRoutesExtra("server-services", (*Server).registerServerServiceRoutes) }

func (s *Server) registerServerServiceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/services/{name}/servers", s.getServiceServers)
}

const (
	serverLookback     = 6 * time.Hour
	serverLookbackStep = 900
	serverServicesTTL  = 60 * time.Second
	serverServicesErr  = 15 * time.Second
	serverServicesLoad = 20 * time.Second // refreshKey ile aynı bütçe
	serverLiveSlack    = 15 * time.Minute // bitişi bundan yeni aralık = canlı eşleme
	serverPairCap      = 10000            // (servis, sunucu) çifti
	serviceServersCap  = 200              // sekmenin sunucu seçicisi
	serverRowsCap      = 2000             // /services'e eklenen satır
)

// serverMetrics — yalnız sunucu alıcılarının ürettiği aileler (dosya başı).
var serverMetrics = []struct {
	names  []string
	filter []chstore.FilterExpr
}{
	{names: winProcQueue},
	{names: iisPoolState},
	{names: hostFilesystem, filter: []chstore.FilterExpr{{Key: "state", Op: "=", Values: []string{"used"}}}},
}

// ServerService — bir servis adı ve onu kendi adı olarak kullanan sunucular.
type ServerService struct {
	Service string   `json:"service"`
	Hosts   []string `json:"hosts"`
	Envs    []string `json:"envs,omitempty"`
}

// serverFleet — bir okumanın eşlemesi. Cut: depo cevabı satır / seri tavanında
// kesti, listede olmayan sunucu ya da servis olabilir.
type serverFleet struct {
	Services []ServerService `json:"services"`
	Cut      bool            `json:"cut,omitempty"`
}

// ServiceServers — GET /api/services/{name}/servers. Total > len(Hosts) ya da
// More = liste kesik; More: Total alt sınırdır.
type ServiceServers struct {
	Service string   `json:"service"`
	Hosts   []string `json:"hosts"`
	Total   int      `json:"total"`
	More    bool     `json:"more,omitempty"`
}

func (s *Server) getServiceServers(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeJSONError(w, http.StatusBadRequest, "service required")
		return
	}
	to := parseTime(r.URL.Query().Get("to"))
	if to.IsZero() {
		to = time.Now()
	}
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	s.serveCached(w, r, "service-servers:"+serverServicesKey(src, name, to), serverServicesTTL, func(ctx context.Context) (any, error) {
		all, err := s.serverServicesAt(ctx, src, "", to)
		if err != nil {
			return nil, err
		}
		if all.Cut {
			// Kesik filo okumasında bu servisin sunucuları eksik olabilir (hiç
			// görünmüyor olması gerekmez): bu servise ayrıca sorulur.
			if all, err = s.serverServicesAt(ctx, src, name, to); err != nil {
				return nil, err
			}
		}
		return serviceServersOf(all, name), nil
	})
}

// serviceServersOf — SAF: tek servisin sunucuları; yoksa boş liste.
func serviceServersOf(all serverFleet, name string) ServiceServers {
	out := ServiceServers{Service: name, Hosts: []string{}}
	for _, sv := range all.Services {
		if sv.Service == name {
			out.Total, out.More = len(sv.Hosts), all.Cut
			out.Hosts = sv.Hosts[:min(len(sv.Hosts), serviceServersCap)]
		}
	}
	return out
}

// metricServiceKey — servis özniteliğinin bu kaynaktaki yazımı: CH'de kolon,
// VM'de operatörün etiket eşlemesi (yoksa service_name).
func metricServiceKey(src metricSource) string {
	if vm, ok := src.(interface{ MetricLabelMap() vmetrics.LabelMap }); ok {
		return redFamilySvcLabel(vm.MetricLabelMap().Normalized())
	}
	return "service.name"
}

// metricEnvKeys — ortam özniteliği: ajanın yazdığı ad, VM'de varsa eşlenen etiket de.
func metricEnvKeys(src metricSource) []string {
	keys := []string{"deployment.environment.name"}
	if vm, ok := src.(interface{ MetricLabelMap() vmetrics.LabelMap }); ok {
		if l := vm.MetricLabelMap().Normalized().Env; l != "" && l != "deployment_environment_name" {
			keys = append(keys, l)
		}
	}
	return keys
}

// serverServicesKey — SAF: önbellek anahtarı, bütün girdiler. service "" = filo.
func serverServicesKey(src metricSource, service string, to time.Time) string {
	return "server-services:" + src.Name() + ":" + fnvStr(service, metricServiceKey(src), strings.Join(metricEnvKeys(src), ",")) +
		":" + cacheBucket(to.Add(-serverLookback), to)
}

// serverServicesAt — filo eşlemesi, önbellekli (L1 + Redis + singleflight).
func (s *Server) serverServicesAt(ctx context.Context, src metricSource, service string, to time.Time) (serverFleet, error) {
	var out serverFleet
	body, _, err := s.cachedJSON(ctx, serverServicesKey(src, service, to), serverServicesTTL, false, func(ctx context.Context) (any, error) {
		return buildServerServices(ctx, src, service, to)
	})
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return serverFleet{}, fmt.Errorf("server services: %w", err)
	}
	return out, nil
}

// buildServerServices — service "" = filo, değilse yalnız o servis.
func buildServerServices(ctx context.Context, src metricSource, service string, to time.Time) (serverFleet, error) {
	rec := &vmetrics.ResultRecorder{}
	ctx = vmetrics.WithResultRecorder(ctx, rec)
	rd, err := newHostStackReader(ctx, src, to.Add(-serverLookback), to, serverLookbackStep)
	if err != nil {
		return serverFleet{}, err
	}
	groupBy := append([]string{rd.svcKey, rd.hostKey}, metricEnvKeys(src)...)
	sets := make([][]chstore.SpanMetricSeries, len(serverMetrics))
	cut := make([]bool, len(serverMetrics))
	g, gctx := errgroup.WithContext(ctx)
	for i, m := range serverMetrics {
		filters := slices.Clone(m.filter)
		if service != "" {
			filters = append(filters, chstore.FilterExpr{Key: rd.svcKey, Op: "=", Values: []string{service}})
		}
		g.Go(func() error {
			// Yalnız kimin var olduğu gerekir: seri başına tek nokta.
			out, err := rd.queryLatest(gctx, m.names, groupBy, filters)
			if err != nil && len(out) == 0 {
				return fmt.Errorf("server services %s: %w", m.names[0], err)
			}
			sets[i], cut[i] = out, err != nil // satır + hata: gelenler tam, liste eksik
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return serverFleet{}, err
	}
	return serverFleet{Services: foldServerServices(sets...), Cut: slices.Contains(cut, true) || serverReadCut(rec.Records(), sets)}, nil
}

// serverReadCut — SAF: VM cevabı seri tavanında (hostsSeriesCap) ya da
// CH cevabı satır tavanında kesildi mi.
func serverReadCut(recs []vmetrics.ResultRecord, sets [][]chstore.SpanMetricSeries) bool {
	for _, r := range recs {
		if r.Truncated {
			return true
		}
	}
	for _, set := range sets {
		rows := 0
		for _, ser := range set {
			rows += len(ser.Points)
		}
		if rows >= chstore.SpanMetricRowCap {
			return true
		}
	}
	return false
}

// ownServiceName — SAF: "" = ad gönderilmemiş (alıcının ürettiği yer tutucu dahil).
func ownServiceName(n string) string {
	if n == "unknown" || strings.HasPrefix(n, "unknown_service") {
		return ""
	}
	return n
}

// foldServerServices — SAF: GroupKey [servis, sunucu, ortam…] → servis başına
// sunucular; adlar sıralı.
func foldServerServices(sets ...[]chstore.SpanMetricSeries) []ServerService {
	type acc struct{ hosts, envs map[string]bool }
	at := map[string]*acc{}
	pairs := 0
	for _, set := range sets {
		for _, ser := range set {
			svc, host := ownServiceName(groupKeyAt(ser, 0)), groupKeyAt(ser, 1)
			if svc == "" || host == "" || len(ser.Points) == 0 {
				continue
			}
			a := at[svc]
			if a == nil {
				a = &acc{map[string]bool{}, map[string]bool{}}
				at[svc] = a
			}
			if !a.hosts[host] {
				if pairs >= serverPairCap {
					continue
				}
				pairs++
				a.hosts[host] = true
			}
			for i := 2; i < len(ser.GroupKey); i++ {
				if e := ser.GroupKey[i]; e != "" {
					a.envs[e] = true
					break
				}
			}
		}
	}
	out := make([]ServerService, 0, len(at))
	for svc, a := range at {
		if len(a.hosts) > 0 {
			out = append(out, ServerService{Service: svc, Hosts: sortedKeys(a.hosts), Envs: sortedKeys(a.envs)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Service < out[j].Service })
	return out
}

// serverServicesMemo — canlı eşlemenin süreç içi kopyası (known_services.go
// deseni): liste ve ad araması her tuşta okur. Okuma HER ZAMAN arkada: çağıran
// eldeki kopyayı alır, metrik deposu yavaşken seçici ve liste beklemez (süreç
// açılınca ilk okuma bitene kadar boş). Hata eski kopyayı korur ve 15 sn
// yeniden denenmez.
var serverServicesMemo struct {
	mu      sync.Mutex
	store   *chstore.Store
	rows    []ServerService
	loading bool
	exp     time.Time
}

// serverServicesLive — şu anki eşleme (paylaşılan dilim: DEĞİŞTİRME).
func (s *Server) serverServicesLive() []ServerService {
	if s == nil || s.store == nil {
		return nil
	}
	m := &serverServicesMemo
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.store != s.store {
		m.store, m.rows, m.loading, m.exp = s.store, nil, false, time.Time{}
	}
	if m.loading || time.Now().Before(m.exp) {
		return m.rows
	}
	m.loading = true
	go func() {
		all, err := s.serverServicesDetached(time.Now())
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.store != s.store {
			return
		}
		m.loading = false
		if err != nil {
			log.Printf("[server-services] %v", err)
			m.exp = time.Now().Add(serverServicesErr)
			return
		}
		m.rows, m.exp = all.Services, time.Now().Add(serverServicesTTL)
	}()
	return m.rows
}

// serverServicesDetached — isteğin bağlamından bağımsız filo okuması. Aynı
// singleflight'ı sekmenin isteği de paylaşır: kısa süre sınırı konmaz, yoksa
// sekme o sınırla düşer.
func (s *Server) serverServicesDetached(to time.Time) (serverFleet, error) {
	ctx, cancel := context.WithTimeout(chstore.WithQueryTag(context.Background(), "server-services"), serverServicesLoad)
	defer cancel()
	return s.serverServicesAt(ctx, s.metricSource(), "", to)
}

// serverServicesUntil — bitişi `to` olan aralığın eşlemesi (/services satırları).
// Geçmiş aralık sekmeyle aynı anahtardan okunur; liste en çok serverPastWait
// bekler, okuma arkada sürer ve sonraki istek önbellekten alır.
func (s *Server) serverServicesUntil(ctx context.Context, to time.Time) []ServerService {
	if s == nil || s.store == nil {
		return nil
	}
	if to.IsZero() || time.Since(to) < serverLiveSlack {
		return s.serverServicesLive()
	}
	done := make(chan []ServerService, 1)
	go func() {
		all, err := s.serverServicesDetached(to)
		if err != nil {
			log.Printf("[server-services] geçmiş aralık: %v", err)
		}
		done <- all.Services
	}()
	wait := time.NewTimer(serverPastWait)
	defer wait.Stop()
	select {
	case rows := <-done:
		return rows
	case <-ctx.Done():
	case <-wait.C:
		log.Printf("[server-services] geçmiş aralık %s içinde okunamadı, liste sunucusuz döndü", serverPastWait)
	}
	return nil
}

// serverPastWait — geçmiş aralıkta listenin sunucu eşlemesine ayırdığı süre.
var serverPastWait = 2 * time.Second

func serverServiceNames(all []ServerService) []string {
	out := make([]string, len(all))
	for i, sv := range all {
		out[i] = sv.Service
	}
	return out
}

// withServerNames — SAF: alt-dize sonuçlarının ardına sunucu servisleri
// (sıralı harf eşleşmelerinden ÖNCE). Sayfa doluysa yalnız tam adı yazılan
// sunucu servisi başa girer (son satırın yerine); total sığmayanları da sayar.
// all = aynı aramanın kesilmemiş span'li adları, yalnız sayfa kesikken okunur:
// orada da olan ad iki kez sayılmaz.
func withServerNames(servers []string, q string, limit int, names []string, total int, all func() []string) ([]string, int) {
	var extra []string
	exact := ""
	for _, n := range servers {
		if (q != "" && !acache.MatchName(n, q)) || slices.Contains(names, n) {
			continue
		}
		extra = append(extra, n)
		if n == q || (exact == "" && strings.EqualFold(n, q)) {
			exact = n
		}
	}
	if len(extra) == 0 {
		return names, total
	}
	counted := map[string]bool{}
	if total > len(names) {
		for _, n := range all() {
			counted[n] = true
		}
	}
	for _, n := range extra {
		if !counted[n] {
			total++
		}
	}
	if room := limit - len(names); room > 0 {
		return append(slices.Clone(names), extra[:min(len(extra), room)]...), total
	}
	if exact == "" || limit < 1 {
		return names, total
	}
	return append([]string{exact}, names[:limit-1]...), total
}

// ── /services ────────────────────────────────────────────────────────────

// serverRowsQuery — listenin süzgeçleri ve sayfası.
type serverRowsQuery struct {
	Since         time.Duration
	From, To      time.Time
	Name          string
	ServiceIn     []string
	Filtered      bool
	Cluster, Env  string
	Display       chstore.ServiceDisplayFilters
	UseMV         bool
	Limit, Offset int
	WithTotal     bool
	NoServers     bool          // önceki pencereyle kıyas sırası: span'i olmayanın farkı yok
	Fails         *readFailures // okunamayan bölümler (nil olabilir)
}

// serverRows — SAF: süzgeçlerden geçen sunucu servisleri → satır, ad sırası.
// Span süzgeci (errorsOnly / minSpans / minP99) ve cluster süzgeci açıkken yok:
// bu satırların span'i, sunucunun Kubernetes cluster'ı yoktur. Ortamını
// bildirmeyen sunucu ortam süzgecinde de görünür.
func serverRows(all []ServerService, q serverRowsQuery) []chstore.ServiceSummary {
	if q.NoServers || q.Cluster != "" || q.Display.ErrorsOnly || q.Display.MinSpans > 0 || q.Display.MinP99Ms > 0 {
		return nil
	}
	allow := servicesMetricOnlyAllow(q.ServiceIn, q.Filtered)
	name := strings.TrimSpace(q.Name)
	var out []chstore.ServiceSummary
	for _, sv := range all {
		if (name != "" && !acache.MatchName(sv.Service, name)) || (allow != nil && !allow[sv.Service]) {
			continue
		}
		if q.Env != "" && len(sv.Envs) > 0 && !slices.Contains(sv.Envs, q.Env) {
			continue
		}
		if out = append(out, chstore.ServiceSummary{Name: sv.Service, MetricOnly: true, ServerOnly: true}); len(out) == serverRowsCap {
			break
		}
	}
	return out
}

// rowsOutside — SAF: have içinde adı olmayan satırlar.
func rowsOutside(have, rows []chstore.ServiceSummary) []chstore.ServiceSummary {
	in := make(map[string]bool, len(have))
	for _, h := range have {
		in[h.Name] = true
	}
	var out []chstore.ServiceSummary
	for _, r := range rows {
		if !in[r.Name] {
			out = append(out, r)
		}
	}
	return out
}

// unmeasuredServers — SAF: istek metriği olmayan sunucu satırları. Ölçüsü olan
// ad metrik-yalnız servis olarak eklenir (servicesMetricOnlyRows).
func unmeasuredServers(rows []chstore.ServiceSummary, rank map[string]serviceMetricRankEntry) []chstore.ServiceSummary {
	return slices.DeleteFunc(rows, func(r chstore.ServiceSummary) bool { return rank[r.Name].Requests > 0 })
}

// serverTailPage — SAF: span'li servislerin sayfası + ardından gelen sunucu
// satırları. spanTotal = span'li servis sayısı; < 0 bilinmiyor (ham yol): kuyruk
// son span sayfasına bütünüyle eklenir, sayfalanmaz.
func serverTailPage(page []chstore.ServiceSummary, hasMore bool, spanTotal int, tail []chstore.ServiceSummary, offset, limit int) ([]chstore.ServiceSummary, bool) {
	if hasMore || len(tail) == 0 {
		return page, hasMore
	}
	past := len(page) == 0 && offset > 0 // span sayfaları bitti
	if spanTotal < 0 {
		if past {
			return page, false
		}
		return append(slices.Clone(page), tail...), false
	}
	if past {
		tail = tail[min(max(offset-spanTotal, 0), len(tail)):]
	}
	n := min(max(limit-len(page), 0), len(tail))
	return append(slices.Clone(page), tail[:n]...), n < len(tail)
}

// servicesPageWithServers — span sırasıyla gelen sayfaya sunucu servislerini
// ekler. total yalnız istenince ve MV yolunda (eski sözleşme), sunucular dahil.
// Ek maliyet yalnız ajanlı kurulumda: sunucu adlarının pencerede span'i var mı
// (service_name IN, birincil anahtar öneki). Okunamazsa sayfa eskisi gibi döner.
func (s *Server) servicesPageWithServers(ctx context.Context, page []chstore.ServiceSummary, hasMore bool, q serverRowsQuery) ([]chstore.ServiceSummary, bool, *int) {
	tail := serverRows(s.serverServicesUntil(ctx, q.To), q)
	if len(tail) > 0 {
		withSpans, err := s.serverRowsWithSpans(ctx, tail, q)
		if q.Fails.note("servers", err) { // span'li adlar okunamadı
			tail = nil
		} else {
			tail = rowsOutside(withSpans, tail)
		}
	}
	spanTotal := -1
	var total *int
	if q.UseMV && (q.WithTotal || (len(tail) > 0 && len(page) == 0 && q.Offset > 0)) {
		if n, err := s.store.CountServicesEnvAgg(ctx, q.From, q.To, q.Name, q.ServiceIn, q.Cluster, q.Env); err == nil {
			spanTotal = n
			if q.WithTotal {
				n += len(tail)
				total = &n
			}
		}
	}
	if q.UseMV && spanTotal < 0 {
		spanTotal = q.Offset + len(page) // hasMore=false iken kesin; dolu sayfada kullanılmaz
	}
	page, hasMore = serverTailPage(page, hasMore, spanTotal, tail, q.Offset, q.Limit)
	return page, hasMore, total
}

func (s *Server) serverRowsWithSpans(ctx context.Context, rows []chstore.ServiceSummary, q serverRowsQuery) ([]chstore.ServiceSummary, error) {
	names := make([]string, len(rows))
	for i := range rows {
		names[i] = rows[i].Name
	}
	if q.UseMV {
		return s.store.GetServicesEnvAggFiltered(ctx, q.From, q.To, "", names, "spanCount", "desc", len(names), 0, chstore.ServiceDisplayFilters{}, q.Cluster, q.Env)
	}
	return s.store.GetServicesQuery(ctx, chstore.ServicesQuery{
		Since: q.Since, From: q.From, To: q.To, ServiceIn: names, Limit: len(names), Cluster: q.Cluster, Env: q.Env,
	})
}
