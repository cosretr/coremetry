package api

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/nsglob"
	"github.com/cilcenk/coremetry/internal/runtimesig"
	"github.com/cilcenk/coremetry/internal/secretref"
	"github.com/cilcenk/coremetry/internal/thanos"
)

// /clusters yüzeyinin ince handler'ları (v0.8.576, audit:
// docs/audit/thanos-multicluster-metrics-audit.md §5-6). Veri yolu
// internal/thanos'ta; burada yalnız cache anahtarı + rol kapısı +
// settings CRUD var (api.go-growth-minimal, hosts.go emsali).
//
// Fan-out İSTEMCİDE: /clusters sayfası cluster başına ayrı istek
// atar (audit §6) — her cluster kendi serveCached slotunda yaşar,
// yavaş/bozuk cluster diğerlerinin HIT'ini süründürmez ve backend'e
// errgroup girmez (v0.8.532 dersi).

// clusterCfgDigest hashes the config inputs that CHANGE the query
// result (URL + namespace filter) into the cache key, so an admin
// edit takes effect on the next request instead of hiding behind
// the 60s TTL. Token deliberately excluded: a rotated token yields
// the same data. (Hard constraint: cache key hashes ALL inputs.)
func clusterCfgDigest(c thanos.ClusterConfig) string {
	h := fnv.New64a()
	h.Write([]byte(c.URL))
	h.Write([]byte{0})
	h.Write([]byte(c.NamespaceFilter))
	return fmt.Sprintf("%x", h.Sum64())
}

// thanosMaxWindow — /clusters trend uçlarının pencere TAVANI.
//
// v0.9.1370 (operatör-bildirimi: "Infrastructure'da hangi aralığı
// seçersem seçeyim hep aynı zamanı gösteriyor — 6 saate kadar takip
// ediyor, 6 saat ve üstünde son 6 saati gösteriyor") — tavan 6h'ten
// 24h'e çıktı.
//
// Eski 6h bir ÖLÇÜME değil, KOPYAYA dayanıyordu: v0.8.576'da ilk Thanos
// rotalarıyla birlikte "hosts clampHostWindow simetriği" notuyla
// geldi. clampHostWindow ise ClickHouse tarafının koruması ve gerekçesi
// kendi yorumunda yazılı — "envanter sorusu 'şu an nerede ne koşuyor',
// arkeoloji değil". O gerekçe bir ENVANTER sorgusu için doğru; amacı
// tarih göstermek olan bir TREND grafiği için değil. Thanos'ta ne
// timeout, ne runbook kaydı, ne de bir operatör olayı bu tavanı
// gerekçelendiriyordu (arandı, bulunamadı).
//
// Nokta bütçesi tavanı DÜŞÜRÜYOR, yükseltmiyor (thanos.stepForWindow):
// ≤6h→60s = 360 nokta/seri iken ≤24h→300s = 288 nokta/seri. Merdivenin
// 24h ve 7g basamakları bugüne dek ERİŞİLEMEZDİ; fonksiyonun kendi
// yorumu da "tüm trend uçları ≤6h clamp'li" diyerek bunu itiraf
// ediyordu.
//
// DÜRÜST OLARAK BİLİNMEYEN: yanıt boyutu düşse de Thanos pencere
// boyunca HAM örnek tarar (doQuery max_source_resolution GEÇMİYOR),
// yani 24h ≈ 4× tarama. Ölçemediğimiz için tavan 24h'te tutuldu, 7g
// açılmadı. Emniyet: handler başına 10s deadline, 60s cache ve v0.9.363'ten
// beri GÖRÜNÜR hata — aşırı yük sessiz yanlış grafik değil, okunabilir
// bir hata üretir. Bugünkü davranış ise sessiz yalan: seçici ölü.
// Sıradaki adım (ayrı sürüm, ölçüm gerektirir): geniş pencerede
// max_source_resolution ile downsample'lı blokları kullanmak.
//
// v0.10.531 (operatör kararı 2026-09-07: "tavanı 30 güne çıkaralım"):
// tavan 30g. Ham tarama endişesi query_range'e `max_source_resolution=auto`
// ile karşılandı (thanos/client.go doQueryWith): auto = step/5, yani ≤24h
// pencerede (step ≤300s → ≤60s) yine HAM blok, 7g'de (1800s → 360s) ve
// 30g'de (7200s → 1440s) 5 dk downsample'lı blok — varsa; yoksa Thanos
// ham bloğa düşer. Nokta bütçesi stepForWindow'da: 30g → 7200s = 360
// nokta/seri. Kaynağın retention'ı kısaysa grafik yalnız tutulan kısmı
// gösterir; bu, tavanın değil kaynağın sınırıdır.
const thanosMaxWindow = 30 * 24 * time.Hour

// clampThanosWindow — tavanı uygulayan TEK gövde.
//
// AYNALI KURAL TEK GÖVDE İSTER: bu kural sekiz handler'da satır satır
// kopyalanmıştı ve istemcide de üç kopyası var. Kopyalar "sürüklenmez"
// diye bir garanti yok — tavan bir yerde değişip başka yerde kalsaydı
// aynı sayfanın iki paneli farklı pencere gösterirdi.
//
// SPAN kelepçelenir, ÇAPA DEĞİL: dönen aralık her zaman `to`da biter.
// Operatör geçmişte bir pencere seçtiyse o pencerenin SON 24 saatini
// görür — "şimdinin son 24 saati"ne kaydırılmaz.
func clampThanosWindow(from, to time.Time) (time.Time, time.Time, bool) {
	if to.Sub(from) > thanosMaxWindow {
		return to.Add(-thanosMaxWindow), to, true
	}
	return from, to, false
}

// getClusterPods — GET /api/clusters/pods?cluster=<name>[&namespace=|&pod=|&podRe=]. Anlık
// (namespace, pod) CPU+memory; Thanos'a cluster başına 4 sabit
// sorgu (pod başına asla). TTL 60s (hosts konvansiyonu; tipik 30s
// scrape'in bir tur gecikmesi kabul edilir).
func (s *Server) getClusterPods(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("cluster"))
	if name == "" {
		http.Error(w, "cluster query param required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	// podRe — v0.9.536: servis sekmelerinin hedefli seçicisi. Boş = tüm
	// cluster (eski davranış, /clusters). Uzunluk tavanı: değer PromQL'e
	// gömülür ve cache anahtarına girer; serbest uzunluk ikisini de
	// kötüye açar. Regex geçerliliğini Thanos denetler (bozuk regex o
	// cluster için sorgu hatası olarak döner — sessiz yutulmaz).
	podRe := strings.TrimSpace(r.URL.Query().Get("podRe"))
	if len(podRe) > 512 {
		http.Error(w, "podRe too long (max 512)", http.StatusBadRequest)
		return
	}
	// v0.10.2192 — namespace: namespace detayının KAPSAMLI envanteri
	// (PodMetricsInNamespace). Cluster-geneli faz / node / limit sorguları
	// 1000-seri tavanında kırpılıp detayı "0/180 çalışıyor" bırakıyordu.
	namespace := strings.TrimSpace(r.URL.Query().Get("namespace"))
	if len(namespace) > 253 {
		http.Error(w, "namespace too long", http.StatusBadRequest)
		return
	}
	if !nsglob.Valid(namespace) {
		writeJSONError(w, http.StatusBadRequest, "namespace pattern needs at least 2 characters")
		return
	}
	// pod: tek pod, tam ad (pod sayfası); ilk 500 listesine bağlı değildir.
	pod := strings.TrimSpace(r.URL.Query().Get("pod"))
	if len(pod) > 253 {
		writeJSONError(w, http.StatusBadRequest, "pod too long")
		return
	}
	// Cache anahtarı TÜM girdileri taşır (ev kuralı) — podRe + namespace + pod dahil.
	// fnv digest'i: regex ham hâliyle Redis anahtarına girmesin.
	ph := fnv.New64a()
	ph.Write([]byte(podRe))
	ph.Write([]byte{0})
	ph.Write([]byte(namespace))
	if pod != "" {
		ph.Write([]byte{0})
		ph.Write([]byte(pod))
	}
	key := fmt.Sprintf("cluster-pods:%s:%s:%x", name, clusterCfgDigest(cfg), ph.Sum64())
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		// v0.9.539 — envanter deadline'ı 10s → 6s (operatör: 20+
		// cluster'da 20-30 sn bekleme). Sağlıklı bir Thanos, v0.9.536
		// hedefli seçicisiyle 8 sorguyu saniyenin altında yanıtlıyor;
		// 10s YALNIZ tıkanmış bir node'un beklemesini uzatıyordu.
		// İstemcideki retry:false ile birlikte en kötü hâl 20s → 6s.
		// Tıkanan cluster hata olarak GÖRÜNÜR (podErrors), sessizce
		// "pod yok" sayılmaz — v0.9.363 sözleşmesi.
		qctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		var rows []thanos.PodRow
		var truncated bool
		var err error
		if pod != "" {
			rows, err = s.thanos.PodMetricsNamed(qctx, cfg, pod)
		} else if namespace != "" {
			rows, truncated, err = s.thanos.PodMetricsInNamespace(qctx, cfg, namespace)
		} else {
			rows, truncated, err = s.thanos.PodMetrics(qctx, cfg, podRe)
		}
		if err != nil {
			return nil, err
		}
		// v0.10.2193 (Entity S0) — pod → servis / node tek çözümleyiciden
		// (entity.Resolver.Paths; entity_seen_5m runs kenarları). qctx: CH
		// zenginleştirmesi handler deadline'ının içinde kalır (v0.9.19).
		s.attachPodPaths(qctx, cfg, rows)
		return map[string]any{"cluster": name, "pods": rows, "count": len(rows),
			"truncated": truncated}, nil
	})
}

// getClusterPodDetail — GET /api/clusters/pods/detail?cluster=&
// namespace=&pod=&from=&to=. Tek pod'un dakika-bucket'lı trendi
// (drawer yolu). Pencere clampThanosWindow ile kelepçelenir.
func (s *Server) getClusterPodDetail(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	namespace := strings.TrimSpace(q.Get("namespace"))
	pod := strings.TrimSpace(q.Get("pod"))
	if name == "" || namespace == "" || pod == "" {
		http.Error(w, "cluster, namespace, pod query params required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	// v0.10.2182 (Clusters S13) — restarts=1: restart dikey işaretleri için +1
	// range sorgusu (yalnız istemci restart>0 bildiğinde ister).
	withRestarts := q.Get("restarts") == "1"
	key := fmt.Sprintf("cluster-pod-detail:%s:%s:%s:%s:%s:%t",
		name, namespace, pod, clusterCfgDigest(cfg), cacheBucket(from, to), withRestarts)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		trend, err := s.thanos.PodTrend(qctx, cfg, namespace, pod, from, to)
		if err != nil {
			return nil, err
		}
		out := map[string]any{
			"cluster": name, "namespace": namespace, "pod": pod,
			"trend": trend, "rateWindowSec": thanos.PodTrendRateWindowSec(from, to),
		}
		if withRestarts {
			// Seri yoksa alan yok; okuma düştüyse restartsFailed söyler, grafik işaretsiz çizilir.
			marks, err := s.thanos.PodRestartMarkers(qctx, cfg, namespace, pod, from, to)
			if err != nil {
				out["restartsFailed"] = true
			} else if len(marks) > 0 {
				out["restarts"] = marks
			}
		}
		return out, nil
	})
}

// getClusterNamespaces — GET /api/clusters/namespaces?cluster=<name>.
// Namespace rollup'ı (v0.8.588) — pod topk kesmesinden bağımsız TAM
// toplamlar; digest'e nsFilter dahil (sorgular ondan etkilenir).
func (s *Server) getClusterNamespaces(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("cluster"))
	if name == "" {
		http.Error(w, "cluster query param required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	key := fmt.Sprintf("cluster-namespaces:%s:%s", name, clusterCfgDigest(cfg))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		rows, err := s.thanos.NamespaceMetrics(qctx, cfg)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "namespaces": rows, "count": len(rows)}, nil
	})
}

// getClusterDeployments — GET /api/clusters/deployments?cluster=X&
// namespace=Y (v0.9.22). Namespace içi iş yükü rollup'u; iskelet
// getClusterNamespaces'in aynısı, PromQL yerine Go-tarafı owner
// join'i (fallback zincirli — probe gerektirmez).
func (s *Server) getClusterDeployments(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	namespace := strings.TrimSpace(q.Get("namespace"))
	if name == "" || namespace == "" {
		http.Error(w, "cluster and namespace query params required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	key := fmt.Sprintf("cluster-deployments:%s:%s:%s", name, namespace, clusterCfgDigest(cfg))
	// v0.10.2367 — Thanos hatası 504/502 + kısa neden, 15 sn olumsuz önbellek
	// (cluster_deployments_errors.go); başarı yine 60 sn cache.
	s.serveClusterDeployments(w, r, key, name, namespace, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		rows, err := s.thanos.DeploymentMetrics(qctx, cfg, namespace)
		if err != nil {
			return nil, err
		}
		// v0.10.2191 — iş yükü → servis entity grafiğinden (best-effort).
		s.attachWorkloadServices(qctx, cfg, namespace, rows)
		return map[string]any{
			"cluster": name, "namespace": namespace,
			"deployments": rows, "count": len(rows),
		}, nil
	})
}

// getClusterNamespaceDetail — GET /api/clusters/namespaces/detail?
// cluster=&namespace=&from=&to=. Tek namespace'in dakika-bucket'lı
// toplam trendi (v0.9.2) — pods/detail'in birebir aynası.
func (s *Server) getClusterNamespaceDetail(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	namespace := strings.TrimSpace(q.Get("namespace"))
	if name == "" || namespace == "" {
		http.Error(w, "cluster and namespace query params required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	key := fmt.Sprintf("cluster-ns-detail:%s:%s:%s:%s",
		name, namespace, clusterCfgDigest(cfg), cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		trend, err := s.thanos.NamespaceTrend(qctx, cfg, namespace, from, to)
		if err != nil {
			return nil, err
		}
		// v0.10.2176 (Clusters S8, plan §9.3) — namespace detayının anlık
		// alanları (istek / limit, son 24 sa restart, pod bekleme sebebi);
		// best-effort, kendi süre tavanıyla, hata dönmez.
		sum := s.thanos.NamespaceSummary(qctx, cfg, namespace)
		return map[string]any{"cluster": name, "namespace": namespace, "trend": trend, "summary": sum}, nil
	})
}

// getClusterNamespacePodsTrend — GET /api/clusters/namespaces/
// pods-trend?cluster=&namespace=&from=&to= (v0.9.3). Multi-pod
// grafik verisi: pod başına dakika-bucket seriler (top-10 ortalama
// CPU'ya göre, sunucu tarafında kesilir; totalPods "top 10 of N"
// etiketi için).
func (s *Server) getClusterNamespacePodsTrend(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	namespace := strings.TrimSpace(q.Get("namespace"))
	if name == "" || namespace == "" {
		http.Error(w, "cluster and namespace query params required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	// v0.10.287 (D2) — istemci piksel bütçesi basamağa snap (120/240/480);
	// yoksa 480 = merdiven aynen. Anahtara girer.
	mdp := thanos.TrendMaxDataPointsRung(parseInt(q.Get("maxDataPoints"), 0))
	key := fmt.Sprintf("cluster-ns-pods-trend:%s:%s:%s:%s:mdp=%d",
		name, namespace, clusterCfgDigest(cfg), cacheBucket(from, to), mdp)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		pods, total, err := s.thanos.NamespacePodsTrend(qctx, cfg, namespace, from, to, mdp)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"cluster": name, "namespace": namespace,
			"pods": pods, "totalPods": total,
		}, nil
	})
}

// getClusterAlerts — GET /api/clusters/alerts?cluster=X (v0.9.36).
// Firing-alerts paneli; ALERTS metriği (cluster-wide, ns filtresine
// tabi değil). serveCached 60s.
func (s *Server) getClusterAlerts(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("cluster"))
	if name == "" {
		http.Error(w, "cluster query param required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	h := fnv.New64a()
	h.Write([]byte(cfg.URL))
	key := fmt.Sprintf("cluster-alerts:%s:%x", name, h.Sum64())
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		alerts, err := s.thanos.FiringAlerts(qctx, cfg)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "alerts": alerts, "count": len(alerts)}, nil
	})
}

// getClusterResourceTrend — GET /api/clusters/resource-trend?
// cluster=X&metric=cpu|mem&byNode=0|1&from=&to= (v0.9.35). Overview
// CPU/Mem area chart'ları; network-trend'in metrik-parametreli hali.
func (s *Server) getClusterResourceTrend(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	if name == "" {
		http.Error(w, "cluster query param required", http.StatusBadRequest)
		return
	}
	metric := "cpu"
	if q.Get("metric") == "mem" {
		metric = "mem"
	}
	byNode := q.Get("byNode") == "1"
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	// v0.10.142 — node=<instance host|node adı>: tek node, topk yok (entity
	// sayfası); anahtar node'u taşır.
	// nodeName = aynı node'un öteki adı (cluster_node_page.go nodeHosts).
	node := strings.TrimSpace(q.Get("node"))
	hosts := nodeHosts(node, q)
	key := fmt.Sprintf("cluster-res-trend:%s:%s:%t:%s:%s:%s",
		name, metric, byNode, strings.Join(hosts, "|"), clusterCfgDigest(cfg), cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		var series []thanos.NamedSeries
		var err error
		if node != "" {
			series, err = s.thanos.NodeResourceTrend(qctx, cfg, metric, hosts, from, to)
		} else {
			series, err = s.thanos.ResourceTrend(qctx, cfg, metric, byNode, from, to)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "metric": metric, "byNode": byNode, "series": series}, nil
	})
}

// getClusterDeployTrend — GET /api/clusters/deploy-trend?cluster=X&
// ns=Y&deploy=Z&metric=cpu|mem&byPod=0|1&from=&to= (v0.9.50, handoff
// §8). Servis → Infrastructure sekmesinin CPU/Mem area grafiği;
// resource-trend'in deployment-kapsamlı aynası.
func (s *Server) getClusterDeployTrend(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	ns := strings.TrimSpace(q.Get("ns"))
	deploy := strings.TrimSpace(q.Get("deploy"))
	if name == "" || ns == "" || deploy == "" {
		http.Error(w, "cluster, ns and deploy query params required", http.StatusBadRequest)
		return
	}
	// v0.9.546 — netin/netout eklendi. Beyaz liste ŞART: değer cache
	// anahtarına giriyor, serbest bırakmak kardinaliteyi patlatır
	// (v0.8.270 sınıfı) ve PromQL'e bilinmeyen dal sokar.
	metric := "cpu"
	switch q.Get("metric") {
	case "mem", "netin", "netout":
		metric = q.Get("metric")
	}
	byPod := q.Get("byPod") == "1"
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	mdp := thanos.TrendMaxDataPointsRung(parseInt(q.Get("maxDataPoints"), 0)) // v0.10.287 (D2)
	key := fmt.Sprintf("cluster-deploy-trend:%s:%s:%s:%s:%t:%s:%s:mdp=%d",
		name, ns, deploy, metric, byPod, clusterCfgDigest(cfg), cacheBucket(from, to), mdp)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		series, total, err := s.thanos.DeployTrend(qctx, cfg, ns, deploy, metric, byPod, from, to, mdp)
		if err != nil {
			return nil, err
		}
		// totalSeries (v0.9.539) — kesme öncesi pod sayısı; UI "N / M pod"
		// rozetini bununla çizer. Kesme yoksa gönderilmez (omitempty
		// sözleşmesi: rozet yalnız gerçekten kesildiğinde çıksın).
		out := map[string]any{"cluster": name, "namespace": ns, "deployment": deploy,
			"metric": metric, "byPod": byPod, "series": series}
		if total > len(series) {
			out["totalSeries"] = total
		}
		return out, nil
	})
}

// getClusterHaproxyTrend — GET /api/clusters/haproxy-trend?cluster=X&
// ns=Y&kind=2xx|5xx|latency (v0.9.534). Servis→Infrastructure "Router /
// HAProxy" bölümü: namespace'in route'larına router gözünden trend.
// deploy-trend'in aynası — deployment GEREKMEZ (namespace-kapsamlı),
// bu yüzden deployment'ı türetilemeyen serviste de çalışır (ns yeter).
func (s *Server) getClusterHaproxyTrend(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	ns := strings.TrimSpace(q.Get("ns"))
	if name == "" || ns == "" {
		http.Error(w, "cluster and ns query params required", http.StatusBadRequest)
		return
	}
	kind := q.Get("kind")
	switch kind {
	case "2xx", "5xx", "latency":
	default:
		// Serbest değer cache anahtarına girer — kardinalite sınırlı
		// kalsın (v0.8.270 sınıfı): bilinmeyen tür reddedilir.
		http.Error(w, "kind must be 2xx, 5xx or latency", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	key := fmt.Sprintf("cluster-haproxy-trend:%s:%s:%s:%s:%s",
		name, ns, kind, clusterCfgDigest(cfg), cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		series, err := s.thanos.HaproxyTrend(qctx, cfg, ns, kind, from, to)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "namespace": ns, "kind": kind,
			"series": series}, nil
	})
}

// getClusterJMXMetrics — GET /api/clusters/jmx-metrics?cluster=X&ns=Y&
// deploy=Z (v0.9.144, auto-discovery). Servisin o cluster'da taşıdığı
// jvm_/jboss_ metrik ADLARINI döner (boş = JMX yok). Service→Infrastructure
// sekmesi bununla panel listesini keşfeder.
// v0.10.2517 — wildfly_ adları da; `resolved`: keşfedilen adların runtimesig
// RuntimeJVM eşlemesiyle çözülen heap / heap limiti / GC kaynakları
// (runtimesig.ResolveJMX; bilinmeyen ad eşlenmez). Trace › Metrics okur.
func (s *Server) getClusterJMXMetrics(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	ns := strings.TrimSpace(q.Get("ns"))
	deploy := strings.TrimSpace(q.Get("deploy"))
	if name == "" || ns == "" || deploy == "" {
		http.Error(w, "cluster, ns and deploy query params required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	key := fmt.Sprintf("cluster-jmx-metrics:%s:%s:%s:%s", name, ns, deploy, clusterCfgDigest(cfg))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		names, err := s.thanos.JMXMetricNames(qctx, cfg, ns, deploy)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "namespace": ns, "deployment": deploy, "metrics": names,
			"resolved": runtimesig.ResolveJMX(names)}, nil
	})
}

// getClusterJMXTrend — GET /api/clusters/jmx-trend?cluster=X&ns=Y&deploy=Z&
// metric=<jvm_*|jboss_*|wildfly_*>&byPod=0|1&from=&to=[&lk=&lv=] (v0.9.140, auto-discovery
// v0.9.144). Keşfedilen bir JMX metriğinin trendi; metric HAM ad ama
// ValidJMXMetric (^(jvm|jboss)_[a-z0-9_]+$) ile enjeksiyona karşı kapılı.
func (s *Server) getClusterJMXTrend(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	ns := strings.TrimSpace(q.Get("ns"))
	deploy := strings.TrimSpace(q.Get("deploy"))
	if name == "" || ns == "" || deploy == "" {
		http.Error(w, "cluster, ns and deploy query params required", http.StatusBadRequest)
		return
	}
	metric := strings.TrimSpace(q.Get("metric"))
	if !thanos.ValidJMXMetric(metric) {
		http.Error(w, "invalid jmx metric", http.StatusBadRequest)
		return
	}
	byPod := q.Get("byPod") == "1"
	// ?pod= — Grafana $pod (v0.9.149): dolu ise sorgu o tek pod'a daralır
	// (label değeri jmxTrendQuery'de escapeLabelValue ile kaçışlanır).
	pod := strings.TrimSpace(q.Get("pod"))
	// v0.10.2517 — ?lk=&lv= tek etiket süzgeci (runtimesig kaynağının tanımı,
	// ör. area=heap). Anahtar Prometheus yazımına çevrilip kalkandan geçer.
	lf := thanos.JMXLabelFilter{Key: thanos.PromLabelKey(strings.TrimSpace(q.Get("lk"))), Value: q.Get("lv")}
	if lf.Key != "" && !thanos.ValidJMXLabel(lf.Key) {
		http.Error(w, "invalid label filter", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	key := fmt.Sprintf("cluster-jmx-trend:%s:%s:%s:%s:%t:%s:%s=%s:%s:%s",
		name, ns, deploy, metric, byPod, pod, lf.Key, lf.Value, clusterCfgDigest(cfg), cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		series, total, err := s.thanos.JMXTrend(qctx, cfg, ns, deploy, metric, byPod, pod, lf, from, to)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "namespace": ns, "deployment": deploy,
			"metric": metric, "byPod": byPod, "pod": pod, "series": series,
			"seriesTotal": total}, nil
	})
}

// getClusterNetworkTrend — GET /api/clusters/network-trend?cluster=
// &from=&to= (v0.9.9). Overview throughput grafiği: cluster toplam
// in/out, dakika bucket'lı; pods/detail sözleşmesinin aynası.
func (s *Server) getClusterNetworkTrend(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("cluster"))
	if name == "" {
		http.Error(w, "cluster query param required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	key := fmt.Sprintf("cluster-net-trend:%s:%s:%s",
		name, clusterCfgDigest(cfg), cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		trend, err := s.thanos.NetworkTrend(qctx, cfg, from, to)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "trend": trend}, nil
	})
}

// getClusterSummary — GET /api/clusters/summary?cluster=<name>.
// Genel görünüm kartı (v0.8.586): skaler sayımlar, topk'li vektör
// yok. Digest'e nsFilter DAHİL (pod sayısı ondan etkilenir).
func (s *Server) getClusterSummary(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("cluster"))
	if name == "" {
		http.Error(w, "cluster query param required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	key := fmt.Sprintf("cluster-summary:%s:%s", name, clusterCfgDigest(cfg))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		sum, err := s.thanos.Summary(qctx, cfg)
		if err != nil {
			return sum, err
		}
		// v0.10.912 — KPI "kaç gün" çipleri (cluster_capacity_forecast.go).
		out := clusterSummaryWithForecast{ClusterSummary: sum}
		out.CPUForecast, out.MemForecast = s.clusterCapacityForecasts(ctx, cfg, sum)
		return out, nil
	})
}

// getClusterNodes — GET /api/clusters/nodes?cluster=<name>. Anlık
// node CPU/memory (v0.8.583). v0.10.2168 (Clusters S3): satır ayrıca
// kapasite / ayrılabilir / istek-limit toplamı / Ready + baskı koşulu /
// kube_node_info sürüm etiketleri taşır — hepsi best-effort (alan yoksa
// boş). Bu blok thanos.NodeMetrics'in SONUNDA, kendi 3 sn tavanıyla
// koşar (internal/thanos/node_capacity.go): aşağıdaki 10 sn ctx'i aşamaz,
// mevcut alanları geciktiremez.
// getClusterPods'un birebir paraleli; digest'e namespaceFilter
// GİRMEZ (node sorgularını etkilemiyor) → sade URL digest'i, yani
// clusterCfgDigest yerine yalnız URL hash'lenir.
func (s *Server) getClusterNodes(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		http.Error(w, "no thanos clusters configured", http.StatusNotFound)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("cluster"))
	if name == "" {
		http.Error(w, "cluster query param required", http.StatusBadRequest)
		return
	}
	cfg, ok := s.thanos.ClusterByRef(name)
	if !ok {
		http.Error(w, "unknown or disabled cluster", http.StatusNotFound)
		return
	}
	h := fnv.New64a()
	h.Write([]byte(cfg.URL))
	key := fmt.Sprintf("cluster-nodes:%s:%x", name, h.Sum64())
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		rows, err := s.thanos.NodeMetrics(qctx, cfg)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cluster": name, "nodes": rows, "count": len(rows)}, nil
	})
}

// getClusterSources — GET /api/clusters/sources. ENABLED cluster
// adları (viewer+): /clusters sayfasının fan-out listesi. Settings
// GET'i admin-only olduğundan bu dar, secret'sız uç ayrı; bellek-içi
// snapshot'tan okur, cache gerekmez.
func (s *Server) getClusterSources(w http.ResponseWriter, r *http.Request) {
	var snap thanos.Snapshot
	if s.thanos != nil {
		snap = s.thanos.Snapshot()
	}
	writeJSON(w, clusterSourcesPayload(snap))
}

// clusterSourceEntry — v0.10.956 — Rollouts v2 P1.3 (docs/rollouts/v2-audit.md
// §3.2): viewer yüzeylerinin pairGroup / argoSuffix'i görebileceği tek yer
// (settings GET admin-only). `clusters` öğeleri düz ad olduğundan alan
// oraya EKLENEMEZ; şekli bozmamak için yanına paralel `entries` dizisi.
// Bilerek YOK: url, apiServerUrls, token/tokenRef — viewer'a altyapı adresi
// ve secret referansı gitmez. id var: v2 okuyucuları EffectiveID ile
// anahtarlar (audit §1.3 risk 5), ad değişse de kimlik kalır.
type clusterSourceEntry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PairGroup  string `json:"pairGroup,omitempty"`
	ArgoSuffix string `json:"argoSuffix,omitempty"`
}

// clusterSourcesPayload — v0.10.956 — saf (thanos_handlers_test.go). Yalnız
// etkin kayıtlar; boşken iki dizi de [] (null değil — FE .map()'liyor).
func clusterSourcesPayload(snap thanos.Snapshot) map[string]any {
	names := []string{}
	entries := []clusterSourceEntry{}
	for _, c := range snap.Clusters {
		if !c.Enabled {
			continue
		}
		names = append(names, c.Name)
		entries = append(entries, clusterSourceEntry{ID: c.ID, Name: c.Name, PairGroup: c.PairGroup, ArgoSuffix: c.ArgoSuffix})
	}
	return map[string]any{"clusters": names, "entries": entries}
}

// getThanosSettings returns the masked cluster list (per-cluster
// hasToken; tokens never round-trip — tempo contract).
func (s *Server) getThanosSettings(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil {
		writeJSON(w, thanos.Snapshot{})
		return
	}
	writeJSON(w, s.thanos.Snapshot())
}

// putThanosSettings replaces the WHOLE cluster list atomically
// (custom_roles whole-blob convention). Per-cluster empty token
// preserves the stored one, matched by cluster NAME — so editing a
// URL or the namespace filter doesn't force a token re-paste.
func (s *Server) putThanosSettings(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil {
		http.Error(w, "thanos service not available", http.StatusServiceUnavailable)
		return
	}
	var in thanos.Settings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	cur := s.thanos.CurrentSettings()
	seen := map[string]bool{}
	for i := range in.Clusters {
		c := &in.Clusters[i]
		c.Name = strings.TrimSpace(c.Name)
		c.URL = strings.TrimSpace(c.URL)
		c.AuthType = strings.TrimSpace(c.AuthType)
		// v0.10.128 — kimlik/eşleme alanları (cluster_identity.go).
		c.ID = strings.TrimSpace(c.ID)
		c.ThanosLabelName = strings.TrimSpace(c.ThanosLabelName)
		c.ThanosLabelValue = strings.TrimSpace(c.ThanosLabelValue)
		c.SpanClusterValue = strings.TrimSpace(c.SpanClusterValue)
		c.TokenRef = strings.TrimSpace(c.TokenRef) // v0.10.272
		if c.TokenRef != "" && !secretref.Valid(c.TokenRef) {
			http.Error(w, "cluster "+c.Name+": "+secretref.InvalidMessage, http.StatusBadRequest)
			return
		}
		if c.Name == "" {
			http.Error(w, "cluster name required", http.StatusBadRequest)
			return
		}
		if seen[c.Name] {
			http.Error(w, "duplicate cluster name: "+c.Name, http.StatusBadRequest)
			return
		}
		seen[c.Name] = true
		if c.Enabled && c.URL == "" {
			http.Error(w, "url required for enabled cluster "+c.Name, http.StatusBadRequest)
			return
		}
		switch c.AuthType {
		case "", "none", "bearer":
			// ok
		default:
			http.Error(w, "authType must be one of: none, bearer", http.StatusBadRequest)
			return
		}
	}
	// v0.10.128 — ID sunucu sahipli + saklı token birleştirmesi (ada VE
	// id'ye göre: yeniden adlandırma token'ı düşürmez).
	// v0.10.956 — Rollouts v2 alanlarının doğrulaması da burada, tek yerde:
	// apiServerUrls normalise (NormalizeAPIServerURL), argoSuffix/pairGroup
	// biçimi, cluster'lar arası tekillik ve eski istemci gövdesinin saklı
	// değerleri koruması (carryRolloutFields). detect ve assign-span-cluster
	// yazıcıları aynı Reconcile'dan geçer; hata blob'a dokunmadan 400.
	in, err := thanos.ReconcileClusterSettings(in, cur)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// v0.10.140 — YENİ kayıt, etiket boş, kaynak manual değil → oluşturma
	// anında best-effort algıla (5 s/cluster; belirsizlik/hata sessizce
	// atlanır, UI "Detect label" ile tekrar deneyebilir).
	in = s.autoDetectNewClusterLabels(r.Context(), in, cur)
	// Kaydetme istemci kopsa da tamamlanır (inceleme: algılama I/O'su
	// r.Context()'i tüketip SavePersisted'ı yarıda bırakabilirdi).
	if err := s.thanos.SavePersisted(context.WithoutCancel(r.Context()), s.store, in); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.publishConfigReload(r.Context(), "thanos")
	s.cacheInvalidate(context.WithoutCancel(r.Context()), "thanos:span-clusters") // span değeri sahipleri değişmiş olabilir
	s.thanos.ResetLabelChecks(context.WithoutCancel(r.Context()), s.store)
	go s.thanos.LabelCheckTickPersist(context.WithoutCancel(r.Context()), s.store) // v0.10.140 — kayıt sonrası taze denetim
	snap := s.thanos.Snapshot()
	s.audit(r, "settings.thanos.update", "settings", "thanos_clusters", thanosSettingsAuditDetails(snap))
	writeJSON(w, snap)
}

// thanosSettingsAuditDetails — PUT'un audit ayrıntısı (saf; v0.10.956'da
// handler'dan ayrıldı, thanos_handlers_test.go pinler).
// Token'lar audit_log'a girmez (tempo sözleşmesi) — adlar +
// enabled bayrakları operatörün "kim ne zaman hangi cluster'ı
// ekledi/kapattı" sorusuna yeter.
// v0.10.956 — Rollouts v2 P1.3: `rollouts` = alan taşıyan kayıtların
// apiServerUrls / argoSuffix / pairGroup SON hâli ("dest_server eşlemesini
// kim değiştirdi" sorusu). Adresler secret değil; audit admin-only.
func thanosSettingsAuditDetails(snap thanos.Snapshot) string {
	type rolloutFields struct {
		Name          string   `json:"name"`
		APIServerURLs []string `json:"apiServerUrls,omitempty"`
		ArgoSuffix    string   `json:"argoSuffix,omitempty"`
		PairGroup     string   `json:"pairGroup,omitempty"`
	}
	names := make([]string, 0, len(snap.Clusters))
	var rollouts []rolloutFields
	for _, c := range snap.Clusters {
		state := "off"
		if c.Enabled {
			state = "on"
		}
		names = append(names, c.Name+"("+state+")")
		if len(c.APIServerURLs) > 0 || c.ArgoSuffix != "" || c.PairGroup != "" {
			rollouts = append(rollouts, rolloutFields{Name: c.Name, APIServerURLs: c.APIServerURLs, ArgoSuffix: c.ArgoSuffix, PairGroup: c.PairGroup})
		}
	}
	// Kubernetes API erişimi: yalnız açık/kapalı, kimliğin kaynağı ve TLS
	// denetimi; token da referansın kendisi de yazılmaz.
	type kubeAccess struct {
		Name     string `json:"name"`
		Enabled  bool   `json:"enabled"`
		Auth     string `json:"auth"` // stored | reference | none
		Insecure bool   `json:"insecure,omitempty"`
	}
	var kube []kubeAccess
	for _, c := range snap.Clusters {
		k := kubeAccess{Name: c.Name, Enabled: c.KubeAPIEnabled, Auth: "none", Insecure: c.KubeAPIInsecure}
		switch {
		case c.KubeAPITokenRef != "":
			k.Auth = "reference"
		case c.KubeAPIHasToken:
			k.Auth = "stored"
		}
		if k.Enabled || k.Auth != "none" {
			kube = append(kube, k)
		}
	}
	m := map[string]any{"clusters": names, "count": len(names)}
	if len(kube) > 0 {
		m["kubeApi"] = kube
	}
	if len(rollouts) > 0 {
		m["rollouts"] = rollouts
	}
	details, _ := json.Marshal(m)
	return string(details)
}
