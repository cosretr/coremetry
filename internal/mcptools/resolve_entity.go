package mcptools

// resolve_entity.go — v0.10.469 (CoSRE Telemetry Agent Faz 2, F2-2; audit G3):
// serbest metin → {service, namespace, workload, pod} adayları. "shop-payment"
// bir namespace mi, workload mu, service.name öneki mi — TAHMİN ETME, kataloğa
// sor. Skorlu (tam > önek > alt-dize > jeton kapsaması > yazım hatası —
// NearNames'in aynı merdiveni, tür başına), çok-cluster farkındalıklı (aynı ad
// iki cluster'da iki aday; cevapta cluster söylenir).
//
// Katalog indeksi: servis adları (picker DISTINCT'i, ≤2000), namespace'ler ve
// workload'lar (entities FINAL, cluster başına ≤500) — süreç içi 60 s cache
// (guided servis-adı cache'inin ikizi). Pod'lar YALNIZ metin pod-şekilliyse
// (RS hash'i / sıra numarası soneki) ve alt-dize aramasıyla (≤50).
// Bayrak kapalıysa yalnız servis ekseni çalışır ve cevap bunu söyler.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/mcp"
)

// EntityCandidate — çözüm adayı.
type EntityCandidate struct {
	Kind      string `json:"kind"` // service | namespace | workload | pod
	Cluster   string `json:"cluster,omitempty"`
	ClusterID string `json:"cluster_id,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	WlKind    string `json:"workload_kind,omitempty"`
	ID        string `json:"id,omitempty"` // entity_id (servis için svc:<ad>)
	Score     int    `json:"score"`
	Match     string `json:"match"` // exact | prefix | substring | tokens | fuzzy
}

// EntityNeighbours — v0.10.2239 (Entity S4; plan §4): tek çözülen adayın
// yolu ve komşuları entity.Resolver'dan (ad öneki tahmini yok). Servis →
// iş yükleri (serves) + pod'lar (canlı dizin; geçmişte entity_seen_5m);
// iş yükü → servisler + pod'lar; pod → yol (iş yükü, servis, node, cluster).
type EntityNeighbours struct {
	Path          *EntityPathIDs `json:"path,omitempty"`
	Services      []string       `json:"services,omitempty"`
	Workloads     []string       `json:"workloads,omitempty"` // wl: id'leri
	Pods          []string       `json:"pods,omitempty"`      // pod: id'leri, ≤ EntityNeighbourPodsMax
	PodCount      int            `json:"pod_count"`
	PodsTruncated bool           `json:"pods_truncated,omitempty"`
	PodSource     string         `json:"pod_source,omitempty"` // live | mv | live+mv
	// v0.10.2240 (S5) — servis düzeyi calls kenarları (kalıcı katman,
	// topology_edges_5m'den): Calls = bu entity'nin çağırdıkları (svc →
	// svc/db/queue/ext; queue → tüketici servisler), CalledBy = onu
	// çağıranlar. entity id'leri, ≤ entity.MaxCallNeighbours.
	Calls          []string `json:"calls,omitempty"`
	CalledBy       []string `json:"called_by,omitempty"`
	CallsTruncated bool     `json:"calls_truncated,omitempty"`
	// v0.10.2260 (S6 parça 1) — K8s dışı host'lar: servis → onu koşturan
	// host'lar (host: id'leri), host → koştuğu servisler (Services alanı).
	Hosts []string `json:"hosts,omitempty"`
	Note  string   `json:"note,omitempty"`
}

// EntityPathIDs — pod → iş yükü → servis → namespace → node → cluster.
type EntityPathIDs struct {
	Pod       string `json:"pod,omitempty"`
	Workload  string `json:"workload,omitempty"`
	Service   string `json:"service,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Node      string `json:"node,omitempty"`
	Cluster   string `json:"cluster,omitempty"`
}

// EntityNeighbourPodsMax — cevapta listelenen pod id tavanı (sayı ayrı).
const EntityNeighbourPodsMax = 20

// EntityCatalogIndex — çözümün baktığı küme (SAF; test edilir).
type EntityCatalogIndex struct {
	Services   []string
	Namespaces []EntityCandidate // Kind=namespace, Cluster/ClusterID/Name
	Workloads  []EntityCandidate // Kind=workload, + Namespace/WlKind
	Pods       []EntityCandidate // yalnız pod-şekilli metinde doldurulur
	// Dependencies — v0.10.2240 (S5): database / queue / external entity'leri
	// (kalıcı katman, TopologyClusterID altında; tür başına ≤ 500).
	// v0.10.2260 (S6): kalıcı host'lar da (HostClusterID, ≤ 500).
	Dependencies []EntityCandidate
	// EntityLayer=false → yalnız servis ekseni (cevap ilan eder).
	EntityLayer bool
}

// scoreName — NearNames merdiveni tek ad için (0 = eşleşme yok).
func scoreName(q string, qt []string, name string) (int, string) {
	ln := strings.ToLower(name)
	switch {
	case ln == q:
		return 100, "exact"
	case strings.HasPrefix(ln, q):
		return 80, "prefix"
	case strings.Contains(ln, q):
		return 70, "substring"
	}
	nt := NameTokens(ln)
	matched := 0
	for _, t := range qt {
		for _, x := range nt {
			if x == t || (len(t) >= 3 && strings.HasPrefix(x, t)) {
				matched++
				break
			}
		}
	}
	score, match := 0, ""
	switch {
	case len(qt) > 0 && matched == len(qt):
		score, match = 60+matched, "tokens"
	case matched > 0 && matched*2 >= len(qt):
		score, match = 30+matched, "tokens"
	}
	if len(q) >= 4 && Levenshtein(q, ln) <= 2 && score < 50 {
		score, match = 50, "fuzzy"
	}
	// Adın ilk parçasında tek harf hatası: "acount" → "account-service". Tam ada
	// uzaklık soneki de sayardı. Aday olarak sunulur, kendiliğinden seçilmez.
	if len(qt) == 1 && len(q) >= 5 && len(nt) > 1 && score < 45 && Levenshtein(q, nt[0]) == 1 {
		score, match = 45, "fuzzy"
	}
	return score, match
}

// ResolveEntities — SAF: metin → skorlu adaylar (tür bağımsız sıralama;
// eşit skorda servis > namespace > workload > pod, sonra ad). Katman kuralı
// NearNames ile aynı: tam eş varsa yalnız tam eşler; ≥50 güçlü aday varsa
// zayıf kısmi kapsamalar düşer. max tavanı.
func ResolveEntities(text string, idx EntityCatalogIndex, max int) []EntityCandidate {
	q := strings.ToLower(strings.TrimSpace(text))
	if len(q) < 3 || max <= 0 {
		return nil
	}
	if ex := exactServiceTokens(q, idx.Services); len(ex) > 0 {
		if len(ex) > max {
			ex = ex[:max]
		}
		return ex
	}
	qt := NameTokens(q)
	var out []EntityCandidate
	add := func(c EntityCandidate) {
		s, m := scoreName(q, qt, c.Name)
		if s > 0 {
			c.Score, c.Match = s, m
			out = append(out, c)
		}
	}
	for _, s := range idx.Services {
		add(EntityCandidate{Kind: entity.TypeService, Name: s, ID: entity.ServiceID(s)})
	}
	for _, n := range idx.Namespaces {
		add(n)
	}
	for _, w := range idx.Workloads {
		add(w)
	}
	for _, p := range idx.Pods {
		add(p)
	}
	for _, d := range idx.Dependencies {
		add(d)
	}
	kindRank := map[string]int{entity.TypeService: 0, entity.TypeNamespace: 1, entity.TypeWorkload: 2, entity.TypePod: 3,
		entity.TypeDatabase: 4, entity.TypeQueue: 5, entity.TypeExternal: 6, entity.TypeHost: 7}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if kindRank[out[i].Kind] != kindRank[out[j].Kind] {
			return kindRank[out[i].Kind] < kindRank[out[j].Kind]
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Cluster < out[j].Cluster
	})
	if len(out) > 0 {
		switch {
		case out[0].Score >= 100:
			n := 0
			for n < len(out) && out[n].Score >= 100 {
				n++
			}
			out = out[:n]
		case out[0].Score >= 50:
			n := 0
			for n < len(out) && out[n].Score >= 50 {
				n++
			}
			out = out[:n]
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// exactServiceTokens — SAF, v0.10.1739 (operator-reported): çok jetonlu
// metinde (boşlukla ayrık; kesme eki "orders-api'nin" ve kenar noktalaması
// atılır) bütün bir jeton bir servis adına birebir eşitse (büyük/küçük harf
// duyarsız) çapa odur — önek / bulanık kardeşler arasında netleştirme yok.
// Birden çok tam ad → hepsi (metin sırasıyla). Tek jetonlu metin eski
// merdivende kalır (orada tam eş zaten yalnız tam eşleri döndürür).
func exactServiceTokens(q string, services []string) []EntityCandidate {
	fields := strings.Fields(q)
	if len(fields) < 2 || len(services) == 0 {
		return nil
	}
	byLower := make(map[string]string, len(services))
	for _, s := range services {
		if _, dup := byLower[strings.ToLower(s)]; !dup {
			byLower[strings.ToLower(s)] = s
		}
	}
	var out []EntityCandidate
	seen := map[string]bool{}
	for _, f := range fields {
		if i := strings.IndexAny(f, "'’"); i > 0 {
			f = f[:i]
		}
		f = strings.Trim(f, ".,;:!?()[]{}\"`")
		name, ok := byLower[f]
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, EntityCandidate{Kind: entity.TypeService, Name: name, ID: entity.ServiceID(name), Score: 100, Match: "exact"})
	}
	return out
}

// ResolvedOne — tek GÜÇLÜ aday varsa o (tam eş tek, ya da tek ≥50 aday); yoksa nil.
func ResolvedOne(cands []EntityCandidate) *EntityCandidate {
	if len(cands) == 1 && cands[0].Score >= 50 {
		c := cands[0]
		return &c
	}
	return nil
}

// mergeServiceTwins — SAF: aynı adlı servis ve Deployment iki ayrı aday değil,
// aynı şeyin iki yüzüdür; "hangisi?" sorusu cevapsız bir sorudur. Servis tam
// eşse aynı adlı workload adayları düşer (pod'ları servisin komşularında zaten
// gelir). Başka adlı ya da servissiz adaylara dokunmaz.
func mergeServiceTwins(cands []EntityCandidate) []EntityCandidate {
	svc := map[string]bool{}
	for _, c := range cands {
		if c.Kind == entity.TypeService && c.Match == "exact" {
			svc[strings.ToLower(c.Name)] = true
		}
	}
	if len(svc) == 0 {
		return cands
	}
	out := make([]EntityCandidate, 0, len(cands))
	for _, c := range cands {
		if c.Kind == entity.TypeWorkload && svc[strings.ToLower(c.Name)] {
			continue
		}
		out = append(out, c)
	}
	return out
}

// podShapedRe — Deployment pod'u (rs hash + 5 karakter) ya da StatefulSet
// sıra numarası soneki.
var podShapedRe = regexp.MustCompile(`(-[a-f0-9]{5,10}-[a-z0-9]{5}|-\d{1,3})$`)

func podShaped(text string) bool {
	return podShapedRe.MatchString(strings.ToLower(strings.TrimSpace(text)))
}

// ── katalog indeksi (60 s süreç içi cache) ─────────────────────
//
// Dışarıdan sıfırlayan yok (v0.10.2352: Settings → Entities PUT'unun çağırdığı
// sanılan ResetEntityIndexCache hiç bağlanmamıştı, silindi). Ayar değişimi
// anahtardan (bayrak + cluster kümesi) anında, gerisi TTL ile düşer.

const entityIndexTTL = 60 * time.Second

var entityIndexCache struct {
	sync.Mutex
	at  time.Time
	key string // v0.10.490 (Astra #7): cluster kümesi + bayrak; değişince cache düşer
	idx EntityCatalogIndex
}

// entityIndexKey — cluster id'leri (sıralı) + bayrak.
func entityIndexKey(d Deps) string {
	var ids []string
	if d.Clusters != nil {
		for _, c := range d.Clusters() {
			ids = append(ids, c.ID)
		}
	}
	sort.Strings(ids)
	return fmt.Sprintf("%v|%v|%s", entityLayerOn(d), d.MetricServiceNames != nil, strings.Join(ids, ",")) // v0.10.2451 — metrik kataloğu var mı
}

// loadEntityIndex — servisler + (bayrak açıksa) namespace/workload'lar; 60 s cache.
func loadEntityIndex(ctx context.Context, d Deps) (EntityCatalogIndex, error) {
	key := entityIndexKey(d)
	// v0.10.490 — kilit yükleme boyunca tutulur (tek uçuş): TTL dolunca
	// eşzamanlı turlar 2×N katalog sorgusunu yalnız bir kez öder.
	entityIndexCache.Lock()
	defer entityIndexCache.Unlock()
	if entityIndexCache.key == key && cacheNow().Sub(entityIndexCache.at) < entityIndexTTL && entityIndexCache.at.After(time.Time{}) {
		return entityIndexCache.idx, nil
	}
	idx := EntityCatalogIndex{EntityLayer: entityLayerOn(d)}
	if d.Store != nil {
		names, err := serviceCatalogue(ctx, d) // v0.10.2451 — span ∪ metrik servisleri
		if err != nil {
			return idx, err
		}
		idx.Services = names
	}
	if idx.EntityLayer && d.Store != nil {
		clusters, _ := clustersFor(d, "")
		for _, c := range clusters {
			nss, err := d.Store.EntityList(ctx, chstore.EntityListQuery{ClusterID: c.ID, Type: entity.TypeNamespace, Limit: 500})
			if err != nil {
				return idx, err
			}
			for _, r := range nss {
				idx.Namespaces = append(idx.Namespaces, EntityCandidate{Kind: entity.TypeNamespace, Cluster: c.Name, ClusterID: c.ID, Name: r.Name, ID: r.ID})
			}
			wls, err := d.Store.EntityList(ctx, chstore.EntityListQuery{ClusterID: c.ID, Type: entity.TypeWorkload, Limit: 500})
			if err != nil {
				return idx, err
			}
			for _, r := range wls {
				idx.Workloads = append(idx.Workloads, EntityCandidate{Kind: entity.TypeWorkload, Cluster: c.Name, ClusterID: c.ID, Namespace: r.Namespace, Name: r.Name, WlKind: r.Labels["kind"], ID: r.ID})
			}
		}
		// v0.10.2240 (S5) — yatay eksen: db / queue / ext (cluster'sız).
		for _, typ := range []string{entity.TypeDatabase, entity.TypeQueue, entity.TypeExternal} {
			deps, err := d.Store.EntityList(ctx, chstore.EntityListQuery{ClusterID: entity.TopologyClusterID, Type: typ, Limit: 500})
			if err != nil {
				return idx, err
			}
			for _, r := range deps {
				idx.Dependencies = append(idx.Dependencies, EntityCandidate{Kind: typ, Name: r.Name, ID: r.ID})
			}
		}
		// v0.10.2260 (S6) — K8s dışı host'lar (yalnız ≥ 24 sa kanıtlı, kalıcı).
		hosts, err := d.Store.EntityList(ctx, chstore.EntityListQuery{ClusterID: entity.HostClusterID, Type: entity.TypeHost, Limit: 500})
		if err != nil {
			return idx, err
		}
		for _, r := range hosts {
			idx.Dependencies = append(idx.Dependencies, EntityCandidate{Kind: entity.TypeHost, Name: r.Name, ID: r.ID})
		}
		// v0.10.2261 (S6 parça 2) — yalnız metrik basan servisler (span
		// kataloğunda yok; kalıcı katman, MetricClusterID, ≤ 500).
		msvcs, err := d.Store.EntityList(ctx, chstore.EntityListQuery{ClusterID: entity.MetricClusterID, Type: entity.TypeService, Limit: 500})
		if err != nil {
			return idx, err
		}
		have := make(map[string]bool, len(idx.Services))
		for _, n := range idx.Services {
			have[n] = true
		}
		for _, r := range msvcs {
			if !have[r.Name] {
				have[r.Name] = true
				idx.Services = append(idx.Services, r.Name)
			}
		}
	}
	entityIndexCache.at, entityIndexCache.key, entityIndexCache.idx = cacheNow(), key, idx
	return idx, nil
}

// loadPodCandidates — yalnız pod-şekilli metin; alt-dize (ILIKE), cluster başına ≤50.
func loadPodCandidates(ctx context.Context, d Deps, text, namespace string) ([]EntityCandidate, error) {
	var out []EntityCandidate
	clusters, _ := clustersFor(d, "")
	for _, c := range clusters {
		pods, err := readPods(ctx, d, c.ID, entity.PodQuery{Namespace: namespace, Search: text, Limit: 50})
		if err != nil {
			return nil, err
		}
		for _, p := range pods {
			out = append(out, EntityCandidate{Kind: entity.TypePod, Cluster: c.Name, ClusterID: c.ID, Namespace: p.Namespace, Name: p.Name, ID: p.ID})
		}
	}
	return out, nil
}

// ResolveEntityText — tool ve guided'ın ortak girişi: indeks + (gerekirse)
// pod adayları + saf çözüm. namespace verilirse namespace/workload/pod
// adayları ona daraltılır.
func ResolveEntityText(ctx context.Context, d Deps, text, cluster, namespace string) ([]EntityCandidate, EntityCatalogIndex, error) {
	idx, err := loadEntityIndex(ctx, d)
	if err != nil {
		return nil, idx, err
	}
	if idx.EntityLayer && podShaped(text) && d.Store != nil {
		pods, err := loadPodCandidates(ctx, d, strings.TrimSpace(text), namespace)
		if err != nil {
			return nil, idx, err
		}
		idx.Pods = pods
	}
	if cluster != "" || namespace != "" {
		keep := func(c EntityCandidate) bool {
			if cluster != "" && !strings.EqualFold(c.Cluster, cluster) && !strings.EqualFold(c.ClusterID, cluster) {
				return false
			}
			if namespace != "" && c.Kind != entity.TypeNamespace && !strings.EqualFold(c.Namespace, namespace) {
				return false
			}
			return true
		}
		filt := func(in []EntityCandidate) []EntityCandidate {
			out := in[:0:0]
			for _, c := range in {
				if keep(c) {
					out = append(out, c)
				}
			}
			return out
		}
		idx.Namespaces, idx.Workloads, idx.Pods = filt(idx.Namespaces), filt(idx.Workloads), filt(idx.Pods)
	}
	// v0.10.2334 (G) — konuşmanın eş adları katalog sıralamasından ÖNCE
	// (entity_alias.go; bağlamda yalnız o konuşmanın turunda bulunur).
	cands, _ := ApplyEntityAliases(text, idx, EntityAliasesFrom(ctx), ResolveEntities(text, idx, 12))
	return cands, idx, nil
}

// ─── resolve_entity tool ───────────────────────────────────────

type resolveEntityArgs struct {
	Text      string `json:"text"`
	Cluster   string `json:"cluster,omitempty"`
	Namespace string `json:"namespace,omitempty"`
}

func resolveEntityTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "resolve_entity",
		ShortDescription: "Metni {servis, namespace, workload, pod, db/kuyruk/dış/host} adaylarına çözer (skorlu, cluster'lı). Ad anılınca ÖNCE bunu çağır; tahmin etme.",
		WhenToUse:        "Turning a typed name into exact service, namespace, workload or pod candidates first.",
		WhenNot:          "Business codes or operation names; use resolve_business_code.",
		Description: "Resolve free text the operator typed (\"shop-payment\", \"shop namespace\", \"api-7d9f\") into catalogue candidates: OTel service.name values, Kubernetes namespaces, " +
			"workloads, (only when the text looks like a pod name) pods, the databases / queues / external endpoints seen in the service topology, and non-Kubernetes hosts — each scored (exact > prefix > substring > tokens > fuzzy) and tagged with cluster + namespace. " +
			"Call this FIRST whenever the operator names an entity in free text; never guess whether a string is a namespace, a workload or a service. " +
			"`resolved` is set only when exactly one strong candidate exists — proceed silently then; it then carries `neighbours`: the entity path (pod → workload → service → namespace → node → cluster) " +
			"and its neighbours (service → workloads + pods, workload → services + pods) from the entity store — use those pods, never guess pods from a name prefix; `pod_count` 0 means no pod is known. " +
			"For a service, database, queue or external endpoint `neighbours.calls` lists what it calls and `neighbours.called_by` what calls it (service-level `calls` edges from the topology, entity ids: svc:, db:, queue:, ext:) — answer \"what does X call / what calls this database\" from these. `neighbours.hosts` lists the non-Kubernetes hosts (host: ids) a service runs on; for a host, `neighbours.services` lists the services running on it. Several candidates → show them with cluster + namespace + kind and ask which one; " +
			"none → say so, offer nothing invented. `cluster` / `namespace` narrow the catalogue side. When the entity layer is off, only the service axis is searched and " +
			"`entity_layer` is false — say that instead of claiming a namespace does not exist.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":      map[string]any{"type": "string", "description": "The operator's phrase, verbatim (name or fragment)."},
				"cluster":   map[string]any{"type": "string", "description": "Optional Remote Cluster id/name to narrow namespace/workload/pod candidates."},
				"namespace": map[string]any{"type": "string", "description": "Optional exact namespace to narrow workload/pod candidates."},
			},
			"required": []string{"text"},
		},
		MinRole: "",
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a resolveEntityArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			text := strings.TrimSpace(a.Text)
			if len(text) < 3 {
				return nil, fmt.Errorf("text en az 3 karakter olmalı")
			}
			cands, idx, err := ResolveEntityText(ctx, d, text, strings.TrimSpace(a.Cluster), strings.TrimSpace(a.Namespace))
			if err != nil {
				return nil, err
			}
			if ChatReadsOn(ctx) { // dış istemci adayların tamamını görür
				cands = resolveDatabases(ctx, d, text, mergeServiceTwins(cands)) // resolve_entity_db.go
			}
			translated := ""
			if ChatReadsOn(ctx) && len(cands) == 0 { // "kart servisi" → card-service
				if en := translateNameTR(text); en != "" {
					cands, translated = mergeServiceTwins(ResolveEntities(en, idx, 5)), en
				}
			}
			res := map[string]any{"text": text, "candidates": cands, "count": len(cands), "entity_layer": idx.EntityLayer}
			if one := ResolvedOne(cands); one != nil && translated == "" {
				res["resolved"] = one
				if ChatReadsOn(ctx) && one.Kind == entity.TypeService && d.Store != nil {
					if md, merr := d.Store.GetServiceMetadata(ctx, one.Name); merr == nil && md != nil {
						if md.OwnerTeam != "" {
							res["ownerTeam"] = md.OwnerTeam
						}
						if md.SRETeam != "" {
							res["sreTeam"] = md.SRETeam
						}
					}
				}
				// v0.10.2239 (S4): yol + komşular (tek resolver okuması; model çağrısı yok).
				if d.EntityNeighbours != nil {
					if nb, nerr := d.EntityNeighbours(ctx, *one); nerr == nil && nb != nil {
						res["neighbours"] = nb
					}
				}
			}
			switch {
			case translated != "" && len(cands) > 0:
				res["hint"] = fmt.Sprintf("%q adında kayıt yok; adaylar sözcüğün İngilizcesiyle (%q) bulundu. Kullanıcıya en yakın adı söyleyip onu kastedip kastetmediğini sor.", text, translated)
			case len(cands) == 0 && !idx.EntityLayer:
				res["hint"] = "Servis ekseninde yakın ad yok; varlık katmanı KAPALI olduğu için namespace/workload/pod aranmadı (Settings → Entities)."
			case len(cands) == 0:
				res["hint"] = "Katalogda yakın ad yok — operatörden tam adı iste; ad UYDURMA."
			case len(cands) > 1:
				res["hint"] = "Birden çok aday: cluster + namespace + tür ile listele ve hangisini kastettiğini sor; hepsinde birden pahalı arama yapma."
			}
			if ChatReadsOn(ctx) && len(cands) == 0 {
				res["hint"] = fmt.Sprint(res["hint"]) + " " + rankWithoutNameHint
				if resolveDBUserRe.MatchString(text) {
					res["hint"] = resolveDBUserHint
				}
			}
			if ChatReadsOn(ctx) && len(cands) == 1 && cands[0].Kind == entity.TypeDatabase {
				res["hint"] = resolveDBHint
			}
			// Oracle operasyon adı şeklindeki metin katalogda kesin çözülmediyse
			// aynı çözümleyiciye sor (oracle_op_fallback.go).
			if _, ok := res["resolved"]; !ok {
				applyOracleOpFallback(ctx, d.OracleOps, res, text, len(cands) == 0)
			}
			return res, nil
		},
	}
}
