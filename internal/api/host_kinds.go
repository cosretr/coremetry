package api

// host_kinds.go — /hosts "Tür" ve "Sunucu · küme" kolonları (operatör
// 2026-12-25: "Podların da sunucularında metrikleri olsun. Windows Jboss rhel
// ne işe o gözüksün").
//
//	GET /api/hosts/kinds?from=&to=
//
// Yalnız BİLDİRİLEN değer: os.type / os.description, JBoss'un kendi başlatma
// komutu ya da webengine.name, pod için entity modeli. Host ADINDAN işletim
// sistemi ya da ürün çıkarılmaz; bilinmeyen alan yanıtta yoktur, sayfa "—"
// yazar. Node satırları burada değil: sayfa /api/clusters/nodes'u okur
// (Clusters ile aynı önbellek yuvası).
//
// Neden /api/hosts/attention genişletilmedi: o uç tek sorgu hatasında bütün
// yanıtı düşürür; Thanos / entity / OpAMP okuması dikkat sütununu kırmamalı.
// Burada her bölümün kendi süresi var, düşen bölüm `missing`e yazılır ve
// yanıt yine 200 döner.
//
// Maliyet (liste yuvası sıcakken, 60 sn'de bir): metrik ≤ 11 QueryMetric
// (tipik 5: bellek 1 + JVM 1 + JBoss 3), 4 paralel, HER ZAMAN son 5 dk
// (aralıkla büyümez, v0.10.2710 dersi) ve host başına 1 seri; pod dizini
// bellekte / Redis'te, yoksa entity_seen_5m (LIMIT 5000); OpAMP tek CH okuması.
//
// Cluster geneli `{__name__=~"(jboss|wildfly)_.+"}` Thanos sorgusu BİLEREK
// yok: maliyeti ölçülmedi, ölçülmemiş yük açılışa girmez (docs/DECISIONS.md).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/entity/wlkind"
)

func init() { registerRoutesExtra("host-kinds", (*Server).registerHostKindsRoutes) }

func (s *Server) registerHostKindsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts/kinds", s.getHostKinds)
}

const (
	hostKindsPodBudget    = 2 * time.Second
	hostKindsMetricBudget = 3 * time.Second
	hostKindsAgentBudget  = 2 * time.Second
	hostKindsStep         = 300
	middlewareJBoss       = "jboss"
	// hostnameMax — Kubernetes pod'un hostname'ini 63 karakterde keser.
	hostnameMax = 63
)

// JBoss / WildFly / EAP kanıtı: standalone.sh / domain.sh'in verdiği süreç
// adı, jboss-modules.jar ya da yalnız bu betiklerin koyduğu -D anahtarları.
// `-Dorg.jboss.logging.provider` gibi kitaplık anahtarları kanıt DEĞİL (Spring
// uygulamaları da kullanır).
const (
	jbossCommandRe = `.*(-D\[(Standalone|Server:)|jboss-modules\.jar|org\.jboss\.boot\.log\.file|jboss\.home\.dir).*`
	jbossEngineRe  = `(?i).*(jboss|wildfly).*`
)

// HostPodRef — host adının tek kesin pod karşılığı.
type HostPodRef struct {
	ClusterID string `json:"clusterId"`
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Node      string `json:"node,omitempty"`
}

// HostKind — bir satırın bildirilen kimliği; boş alan = bilinmiyor.
type HostKind struct {
	Host   string `json:"host"`
	OSType string `json:"osType,omitempty"`
	OSText string `json:"osText,omitempty"`
	// PodMatches — bu adı taşıyan pod sayısı; Pod yalnız tek ve kesin eşleşmede dolar.
	PodMatches int         `json:"podMatches,omitempty"`
	Pod        *HostPodRef `json:"pod,omitempty"`
	Middleware []string    `json:"middleware,omitempty"`
}

// HostKindsGap — okunamayan bölüm.
type HostKindsGap struct {
	Source  string `json:"source"` // pods | os | jboss | agents
	Cluster string `json:"cluster,omitempty"`
	Reason  string `json:"reason"` // timeout | error
}

// HostKinds — GET /api/hosts/kinds.
type HostKinds struct {
	Hosts   []HostKind     `json:"hosts"`
	Missing []HostKindsGap `json:"missing"`
}

type hostCluster struct{ ID, Name, digest string }

// hostKindsDeps — bölümlerin kaynakları (testte sahte).
type hostKindsDeps struct {
	src      metricSource
	clusters []hostCluster
	pods     func(ctx context.Context, clusterID string) ([]entity.ResolvedPod, error)
	agents   func(ctx context.Context) ([]chstore.HostOS, error)
}

func (s *Server) getHostKinds(w http.ResponseWriter, r *http.Request) {
	from, to := parseFromTo(r, time.Hour)
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var clusters []hostCluster
	for _, c := range s.thanosEnabledClusters() {
		clusters = append(clusters, hostCluster{ID: c.EffectiveID(), Name: c.Name, digest: clusterCfgDigest(c)})
	}
	s.serveCached(w, r, hostKindsKey(src.Name(), clusters, from, to), 60*time.Second, func(ctx context.Context) (any, error) {
		body, _, err := s.cachedJSON(ctx, hostsListKey(src, from, to), hostsListTTL, false, func(ctx context.Context) (any, error) {
			return s.readHosts(ctx, src, from, to)
		})
		if err != nil {
			return nil, err
		}
		var rows []struct {
			Host string `json:"host"`
		}
		if err := json.Unmarshal(body, &rows); err != nil {
			return nil, fmt.Errorf("host kinds list: %w", err)
		}
		hosts := make([]string, len(rows))
		for i, row := range rows {
			hosts[i] = row.Host
		}
		deps := hostKindsDeps{src: src, clusters: clusters}
		if s.thanos != nil {
			res := s.entityResolver()
			deps.pods = func(ctx context.Context, cid string) ([]entity.ResolvedPod, error) {
				return res.Pods(ctx, cid, entity.PodQuery{}, to)
			}
		}
		if s.store != nil {
			deps.agents = s.store.OpampHostOS
		}
		return buildHostKinds(ctx, deps, hosts, to), nil
	})
}

// hostKindsKey — SAF: kaynak, pencere ve cluster kümesi (sıradan bağımsız).
func hostKindsKey(source string, clusters []hostCluster, from, to time.Time) string {
	parts := make([]string, len(clusters))
	for i, c := range clusters {
		parts[i] = c.ID + "\x01" + c.Name + "\x01" + c.digest
	}
	sort.Strings(parts)
	return fmt.Sprintf("hosts-kinds:%s:%s:%s", source, cacheBucket(from, to), fnvStr(parts...))
}

// buildHostKinds — bölümler paralel; düşen bölüm yalnız kendi alanını boş
// bırakır, yanıtı kırmaz.
func buildHostKinds(ctx context.Context, d hostKindsDeps, hosts []string, to time.Time) *HostKinds {
	if to.IsZero() {
		to = time.Now()
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		out   = &HostKinds{Hosts: []HostKind{}, Missing: []HostKindsGap{}}
		pods  *hostPodIndex
		osAt  map[string]chstore.HostOS
		jboss map[string]bool
		agent = map[string]chstore.HostOS{}
	)
	gap := func(source, cluster string, err error) {
		reason := "error"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "timeout"
		}
		mu.Lock()
		out.Missing = append(out.Missing, HostKindsGap{Source: source, Cluster: cluster, Reason: reason})
		mu.Unlock()
	}
	section := func(budget time.Duration, fn func(ctx context.Context)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sctx, cancel := context.WithTimeout(ctx, budget)
			defer cancel()
			fn(sctx)
		}()
	}
	if d.pods != nil {
		section(hostKindsPodBudget, func(ctx context.Context) {
			pods = readHostPods(ctx, d, func(c hostCluster, err error) { gap("pods", c.Name, err) })
		})
	}
	if d.agents != nil {
		section(hostKindsAgentBudget, func(ctx context.Context) {
			rows, err := d.agents(ctx)
			if err != nil {
				gap("agents", "", err)
				return
			}
			for _, h := range rows {
				agent[h.Host] = h
			}
		})
	}
	section(hostKindsMetricBudget, func(ctx context.Context) {
		var osErr, jbErr error
		osAt, jboss, osErr, jbErr = readHostAttrs(ctx, d.src, to)
		if osErr != nil {
			gap("os", "", osErr)
		}
		if jbErr != nil {
			gap("jboss", "", jbErr)
		}
	})
	wg.Wait()

	for _, h := range hosts {
		k := HostKind{Host: h, OSType: osAt[h].Type, OSText: osAt[h].Text}
		// Ajanın kaydı sürüm metnini taşır; metrikteki metin çoğu zaman çekirdek dizgisidir.
		if a, ok := agent[h]; ok && (k.OSType == "" || a.Type == "" || strings.EqualFold(a.Type, k.OSType)) {
			if a.Type != "" {
				k.OSType = a.Type
			}
			if a.Text != "" {
				k.OSText = a.Text
			}
		}
		k.PodMatches, k.Pod = pods.match(h)
		if jboss[h] {
			k.Middleware = []string{middlewareJBoss}
		}
		if k.OSType != "" || k.OSText != "" || k.PodMatches > 0 || len(k.Middleware) > 0 {
			out.Hosts = append(out.Hosts, k)
		}
	}
	sort.Slice(out.Missing, func(i, j int) bool {
		a, b := out.Missing[i], out.Missing[j]
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.Cluster < b.Cluster
	})
	return out
}

// hostPodIndex — host adı → o hostname'i taşıyan pod'lar. nil = okunmadı.
type hostPodIndex struct {
	byHost map[string][]HostPodRef
	// partial — bir cluster okunamadı: oradaki aynı adlı pod görülmemiş olabilir.
	partial bool
}

// podHostname — kubelet'in pod'a verdiği hostname: adın ilk 63 karakteri,
// sondaki "-" / "." atılmış (truncatePodHostnameIfNeeded).
func podHostname(pod string) string {
	if len(pod) <= hostnameMax {
		return pod
	}
	return strings.TrimRight(pod[:hostnameMax], "-.")
}

// readHostPods — cluster başına tek geçiş; yavaş ya da hatalı cluster yalnız
// kendi pod'larını düşürür.
func readHostPods(ctx context.Context, d hostKindsDeps, failed func(c hostCluster, err error)) *hostPodIndex {
	idx := &hostPodIndex{byHost: map[string][]HostPodRef{}}
	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(hostStackParallel)
	for _, c := range d.clusters {
		g.Go(func() error {
			rows, err := d.pods(ctx, c.ID)
			if err != nil {
				failed(c, err)
			}
			mu.Lock()
			defer mu.Unlock()
			idx.partial = idx.partial || err != nil
			for _, p := range rows {
				ref := HostPodRef{ClusterID: c.ID, Cluster: c.Name, Namespace: p.Namespace, Name: p.Name, Node: p.Node}
				idx.byHost[p.Name] = append(idx.byHost[p.Name], ref)
				if h := podHostname(p.Name); h != p.Name {
					idx.byHost[h] = append(idx.byHost[h], ref)
				}
			}
			return nil
		})
	}
	_ = g.Wait() // işler hata döndürmez; cluster hatası failed'a yazıldı
	return idx
}

// match — SAF: adı taşıyan pod sayısı ve tek kesin eşleşmenin yeri. Birden çok
// eşleşmede ya da eksik dizinde sıra numaralı ad (StatefulSet, öteki
// cluster'da da olabilir) için yer yazılmaz.
func (i *hostPodIndex) match(host string) (int, *HostPodRef) {
	if i == nil {
		return 0, nil
	}
	refs := i.byHost[host]
	if len(refs) != 1 {
		return len(refs), nil
	}
	if kind, _, ok := wlkind.FromPod(refs[0].Name); i.partial && (!ok || kind == wlkind.StatefulSet) {
		return 1, nil
	}
	return 1, &refs[0]
}

// readHostAttrs — os.type / os.description ve JBoss kanıtı; seri etiketinden,
// yalnız son hostsRecentWindow. Etiketi olmayan kurulumda sorgu boş döner.
func readHostAttrs(ctx context.Context, src metricSource, to time.Time) (osAt map[string]chstore.HostOS, jboss map[string]bool, osErr, jbErr error) {
	rd, err := newHostStackReader(ctx, src, to.Add(-hostsRecentWindow), to, hostKindsStep)
	if err != nil {
		return nil, nil, err, err
	}
	// Süreç metrikleri listede host.name ile gruplanır (hosts_metric.go).
	procHost := rd.resource + "host.name"
	carriers := append([]string{chstore.HostSysMemUse}, chstore.InstCPUSources...)
	present := make([]bool, len(carriers))
	probeErr := make([]error, len(carriers))
	var probe errgroup.Group
	probe.SetLimit(hostStackParallel)
	for i, name := range carriers {
		probe.Go(func() error {
			present[i], probeErr[i] = src.MetricExists(ctx, name)
			return nil
		})
	}
	_ = probe.Wait() // hatalar probeErr'de

	type read struct {
		name    string
		groupBy []string
		filter  []chstore.FilterExpr
		jboss   bool
		out     []chstore.SpanMetricSeries
		err     error
	}
	var reads []*read
	for i, name := range carriers {
		jvm := strings.Contains(name, "jvm.")
		if err := probeErr[i]; err != nil {
			osErr = err
			if jvm {
				jbErr = err
			}
			continue
		}
		if !present[i] {
			continue
		}
		host := procHost
		if name == chstore.HostSysMemUse {
			host = rd.hostKey
		}
		reads = append(reads, &read{name: name, groupBy: []string{host, rd.resource + "os.type", rd.resource + "os.description"}})
		if !jvm {
			continue
		}
		for _, f := range [][2]string{{"process.command_args", jbossCommandRe}, {"process.command_line", jbossCommandRe}, {"webengine.name", jbossEngineRe}} {
			reads = append(reads, &read{name: name, groupBy: []string{host}, jboss: true,
				filter: []chstore.FilterExpr{{Key: rd.resource + f[0], Op: "=~", Values: []string{f[1]}}}})
		}
	}
	var g errgroup.Group
	g.SetLimit(hostStackParallel)
	for _, q := range reads {
		g.Go(func() error {
			q.out, q.err = rd.read(ctx, q.name, "last", q.groupBy, q.filter)
			return nil
		})
	}
	_ = g.Wait() // her okuma hatasını kendi satırında taşır

	var osSets [][]chstore.SpanMetricSeries
	jboss = map[string]bool{}
	for _, q := range reads {
		switch {
		case q.err != nil && q.jboss:
			jbErr = q.err
		case q.err != nil:
			osErr = q.err
		case q.jboss:
			for _, ser := range q.out {
				if h := groupKeyAt(ser, 0); h != "" && len(ser.Points) > 0 {
					jboss[h] = true
				}
			}
		default:
			osSets = append(osSets, q.out)
		}
	}
	return foldHostOS(osSets), jboss, osErr, jbErr
}

// foldHostOS — SAF: GroupKey [host, os.type, os.description] → bildirilen
// değer, birebir. Sıra önceliktir (host düzeyi metrik önce). Aynı kümede iki
// farklı os.type bildiren ad (paylaşılan host.name) boş bırakılır: tahmin yok.
func foldHostOS(sets [][]chstore.SpanMetricSeries) map[string]chstore.HostOS {
	out := map[string]chstore.HostOS{}
	for _, set := range sets {
		types := map[string][]string{}
		texts := map[string]chstore.SpanMetricPoint{}
		at := map[string]chstore.HostOS{}
		for _, ser := range set {
			h, typ, text := groupKeyAt(ser, 0), groupKeyAt(ser, 1), groupKeyAt(ser, 2)
			p, ok := latestPoint(ser)
			if h == "" || !ok || (typ == "" && text == "") {
				continue
			}
			if typ != "" && !slices.Contains(types[h], typ) {
				types[h] = append(types[h], typ)
			}
			cur := at[h]
			cur.Host = h
			if typ != "" {
				cur.Type = typ
			}
			// En son bildirilen metin; eşitlikte alfabetik (kararlı).
			if last, seen := texts[h]; text != "" && (!seen || p.Time > last.Time || (p.Time == last.Time && text < cur.Text)) {
				cur.Text, texts[h] = text, p
			}
			at[h] = cur
		}
		for h, v := range at {
			if _, done := out[h]; !done && len(types[h]) < 2 {
				out[h] = v
			}
		}
	}
	return out
}
