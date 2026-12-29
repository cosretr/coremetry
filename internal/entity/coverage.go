package entity

import (
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/entity/wlkind"
	"github.com/cilcenk/coremetry/internal/nsglob"
)

// coverage.go — kapsama haritası dilim 1 (docs/specs/coverage-map-spec.md,
// operatör onayı 2026-12-16). SAF çekirdek: KSM'nin gördüğü her iş yükünü
// entity modelindeki sinyal kenarlarıyla karşılaştırır → Yok / Kısmi / Tam /
// Bilinmiyor.
//
// Neden burada, neden ad eşleştirmesi DEĞİL: payda (KSM pod + sahip
// zinciri) ve sinyaller (pod → servis span / metrik kenarları) lider
// syncer'ın canlı dizininde zaten birlikte; birleşim anahtarı `wl:` entity
// id'si (LivePod.Workload). ResolveWorkloadService'in ad eşitliği adımı
// burada KULLANILMAZ. Tek CH girdisi açık `serves` kenarları (düşük trafikli
// iş yükünün kalıcı iz kanıtı).
//
// Tanım (dilim 1): Tam = iz + metrik; log ölçülmüyor ("?"), dilim 3.
// Bilinmiyor asla Yok sayılmaz: blob yok / KSM yok / span-only cluster.

// CoverageStatus — iş yükünün kapsama durumu.
type CoverageStatus string

const (
	CoverageNone    CoverageStatus = "none"
	CoveragePartial CoverageStatus = "partial"
	CoverageFull    CoverageStatus = "full"
	CoverageUnknown CoverageStatus = "unknown"
)

// Sinyal değerleri (CoverageSignals alanları).
const (
	SignalYes     = "yes"
	SignalNo      = "no"
	SignalStale   = "stale"   // yalnız iz: açık serves kenarı CoverageServeFresh'ten eski
	SignalUnknown = "unknown" // ölçülmüyor (log, dilim 3) ya da cluster bilinmiyor
)

// Cluster kaynak durumları (CoverageSource.State).
const (
	CoverageSrcOK       = "ok"
	CoverageSrcNoData   = "no-data"   // canlı blob yok (lider yazmadı / Redis yok)
	CoverageSrcNoKSM    = "no-ksm"    // kube_pod_info gelmiyor
	CoverageSrcSpanOnly = "span-only" // Remote Cluster kaydı yok, payda yok
)

// CoverageServeFresh — açık serves kenarının iz kanıtı sayıldığı yaş. Kalıcı
// satır günde bir tazelenir (RefreshEvery); +2 sa tick / yazım payı.
const CoverageServeFresh = RefreshEvery + 2*time.Hour

// TeamlessKey — takım kırılımında takımı olmayan grubun anahtarı (FE
// "(takımsız)" yazar).
const TeamlessKey = "-"

// InventorySource — kapsama envanterinin bir kalemi. Dilim 1'de tek uygulayıcı
// iş yükü (WorkloadCoverage); hostagent keşfi (Faz 3) ikinci kaynak olur,
// sinyal tarafı LiveHost.Services ile aynı. Özet (SummarizeCoverage) yalnız
// bu arayüzü görür.
type InventorySource interface {
	InventoryKind() string            // "workload" (Faz 3: "host")
	InventoryID() string              // entity id (wl:…)
	InventoryScope() (cid, ns string) // cluster id + namespace
	InventoryTeam() string            // "" = takımsız
	InventoryStatus() CoverageStatus
}

// CoverageSignals — iş yükünün üç sinyali.
type CoverageSignals struct {
	Trace  string `json:"trace"`
	Metric string `json:"metric"`
	Log    string `json:"log"`
}

// WorkloadCoverage — bir iş yükünün kapsama satırı.
type WorkloadCoverage struct {
	ID          string          `json:"id"`
	ClusterID   string          `json:"clusterId"`
	Cluster     string          `json:"cluster"` // Remote Cluster adı
	Namespace   string          `json:"namespace"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Pods        int             `json:"pods"`
	Signals     CoverageSignals `json:"signals"`
	Services    []string        `json:"services"`
	Team        string          `json:"team,omitempty"`
	LastTraceAt int64           `json:"lastTraceAt,omitempty"` // unix ms
	Status      CoverageStatus  `json:"status"`
	System      bool            `json:"system,omitempty"`
	Derived     bool            `json:"derived,omitempty"`
}

func (w WorkloadCoverage) InventoryKind() string            { return "workload" }
func (w WorkloadCoverage) InventoryID() string              { return w.ID }
func (w WorkloadCoverage) InventoryScope() (string, string) { return w.ClusterID, w.Namespace }
func (w WorkloadCoverage) InventoryTeam() string            { return w.Team }
func (w WorkloadCoverage) InventoryStatus() CoverageStatus  { return w.Status }

// CoverageCluster — sınıflamaya giren cluster; View nil = blob yok.
// SpanCluster = span'lerin bu cluster için taşıması gereken k8s.cluster.name
// değeri ("Nasıl izlenir" metnine yazılır; başka değer eşleşmez).
type CoverageCluster struct {
	ID, Name    string
	SpanCluster string
	SpanOnly    bool
	View        *LiveView
}

// ServeEdge — açık serves (wl→svc) kenarı + son görülme.
type ServeEdge struct {
	Workload, Service, Source string
	LastSeen                  time.Time
}

// CoverageInput — ClassifyCoverage girdisi.
type CoverageInput struct {
	Clusters []CoverageCluster
	Serves   []ServeEdge
	Teams    map[string]string // servis → sahip takım
	Now      time.Time
}

// CoverageSource — sayfa başındaki cluster başına kaynak satırı.
type CoverageSource struct {
	ClusterID    string   `json:"clusterId"`
	Cluster      string   `json:"cluster"`
	SpanCluster  string   `json:"spanCluster,omitempty"`
	State        string   `json:"state"`
	Gen          int64    `json:"gen,omitempty"` // canlı tick (unix ms)
	KSM          *LiveKSM `json:"ksm,omitempty"`
	Workloads    int      `json:"workloads"`
	Derived      int      `json:"derived"`
	DerivedRatio float64  `json:"derivedRatio"`
}

// CoverageResult — sınıflama sonucu (API'nin önbelleklenen tabanı).
type CoverageResult struct {
	Workloads []WorkloadCoverage `json:"workloads"`
	Sources   []CoverageSource   `json:"sources"`
}

// coverageExcludedKinds — dilim 1 varsayılan hariç: kısa ömürlü işler.
var coverageExcludedKinds = map[string]bool{"Job": true, "CronJob": true}

// IsSystemNamespace — sabit sistem namespace listesi (dilim 1; ayar sonra):
// kube-*, openshift-*, operator namespace'leri.
func IsSystemNamespace(ns string) bool {
	switch ns {
	case "openshift", "olm", "operators", "operator-lifecycle-manager":
		return true
	}
	return strings.HasPrefix(ns, "kube-") || strings.HasPrefix(ns, "openshift-") ||
		strings.HasSuffix(ns, "-operator") || strings.HasSuffix(ns, "-operators")
}

type wlAcc struct {
	row      WorkloadCoverage
	pods     map[string]bool
	services map[string]bool
	span     bool
	metric   bool
	lastSpan int64 // unix sn
}

// ClassifyCoverage — SAF. Cluster başına canlı görüntü + açık serves kenarları
// → iş yükü satırları (sıralı: cluster, namespace, tür, ad) + kaynak satırları.
func ClassifyCoverage(in CoverageInput) CoverageResult {
	servesBy := map[string][]ServeEdge{}
	for _, e := range in.Serves {
		servesBy[e.Workload] = append(servesBy[e.Workload], e)
	}
	out := CoverageResult{Workloads: []WorkloadCoverage{}, Sources: make([]CoverageSource, 0, len(in.Clusters))}
	for _, c := range in.Clusters {
		src := CoverageSource{ClusterID: c.ID, Cluster: c.Name, SpanCluster: c.SpanCluster, State: CoverageSrcOK}
		switch {
		case c.SpanOnly || (c.View != nil && c.View.SpanOnly):
			src.State = CoverageSrcSpanOnly
		case c.View == nil:
			src.State = CoverageSrcNoData
		case c.View.KSM != nil && c.View.KSM.PodInfo == 0:
			src.State = CoverageSrcNoKSM
		case c.View.KSM == nil && !hasThanosPod(c.View):
			// Alanı bilmeyen eski blob: KSM pod'u hiç yoksa payda yok.
			src.State = CoverageSrcNoKSM
		}
		if c.View != nil {
			src.Gen = c.View.Gen.UnixMilli()
			src.KSM = c.View.KSM
		}
		acc := map[string]*wlAcc{}
		get := func(id string) *wlAcc {
			if a := acc[id]; a != nil {
				return a
			}
			ref, ok := ParseID(id)
			if !ok || ref.Type != TypeWorkload || coverageExcludedKinds[ref.Kind] {
				return nil
			}
			a := &wlAcc{pods: map[string]bool{}, services: map[string]bool{}, row: WorkloadCoverage{
				ID: id, ClusterID: c.ID, Cluster: c.Name, Namespace: ref.Namespace, Kind: ref.Kind, Name: ref.Name,
				System: IsSystemNamespace(ref.Namespace), Derived: ref.Kind == wlkind.Derived,
			}}
			acc[id] = a
			return a
		}
		if c.View != nil {
			for _, p := range c.View.Pods {
				if p.Workload == "" {
					continue // static pod / sahipsiz: iş yükü yok
				}
				a := get(p.Workload)
				if a == nil {
					continue
				}
				a.pods[p.Namespace+"/"+p.Name] = true
				for _, s := range p.Services {
					span, metric := s.Signals()
					if s.Name != "" && (span || metric) {
						a.services[s.Name] = true
					}
					if span {
						a.span = true
						if p.LastSeen > a.lastSpan {
							a.lastSpan = p.LastSeen
						}
					}
					a.metric = a.metric || metric
				}
			}
		}
		// Bilinmeyen cluster: paydayı açık serves kenarlarından (yalnız bu
		// cluster'ın wl: id'leri) — sayı en azından "bilinen iş yükleri".
		if src.State != CoverageSrcOK {
			prefix := "wl:" + c.ID + "/"
			for wl := range servesBy {
				if strings.HasPrefix(wl, prefix) {
					get(wl)
				}
			}
		}
		for id, a := range acc {
			a.row.Pods = len(a.pods)
			trace := SignalNo
			if a.span {
				trace = SignalYes
			}
			for _, e := range servesBy[id] {
				a.services[e.Service] = true
				if e.Source == SourceMetric || trace == SignalYes {
					continue
				}
				if in.Now.Sub(e.LastSeen) <= CoverageServeFresh {
					trace = SignalYes
				} else {
					trace = SignalStale
				}
			}
			metric := SignalNo
			if a.metric {
				metric = SignalYes
			}
			a.row.Signals = CoverageSignals{Trace: trace, Metric: metric, Log: SignalUnknown}
			if a.lastSpan > 0 {
				a.row.LastTraceAt = a.lastSpan * 1000
			}
			a.row.Services = sortedKeys(a.services)
			if a.row.Services == nil {
				a.row.Services = []string{}
			}
			for _, s := range a.row.Services {
				if t := in.Teams[s]; t != "" {
					a.row.Team = t
					break
				}
			}
			switch {
			case src.State != CoverageSrcOK:
				a.row.Status = CoverageUnknown
				a.row.Signals = CoverageSignals{Trace: SignalUnknown, Metric: SignalUnknown, Log: SignalUnknown}
			case trace == SignalYes && metric == SignalYes:
				a.row.Status = CoverageFull
			case trace == SignalYes || metric == SignalYes:
				a.row.Status = CoveragePartial
			default:
				a.row.Status = CoverageNone
			}
			src.Workloads++
			if a.row.Derived {
				src.Derived++
			}
			out.Workloads = append(out.Workloads, a.row)
		}
		if src.Workloads > 0 {
			src.DerivedRatio = float64(src.Derived) / float64(src.Workloads)
		}
		out.Sources = append(out.Sources, src)
	}
	SortCoverage(out.Workloads, "")
	return out
}

func hasThanosPod(v *LiveView) bool {
	for _, p := range v.Pods {
		if p.Source == SourceThanos {
			return true
		}
	}
	return false
}

// coverageStatusRank — liste sırası: önce kör (Yok), sonra Kısmi,
// Bilinmiyor, Tam.
var coverageStatusRank = map[CoverageStatus]int{CoverageNone: 0, CoveragePartial: 1, CoverageUnknown: 2, CoverageFull: 3}

// SortCoverage — yerinde, kararlı. key: "status" (varsayılan; durum → konum),
// "name" (konum), "pods" (pod azalan → konum).
func SortCoverage(rows []WorkloadCoverage, key string) {
	loc := func(a, b WorkloadCoverage) bool {
		if a.Cluster != b.Cluster {
			return a.Cluster < b.Cluster
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch key {
		case "name":
		case "pods":
			if a.Pods != b.Pods {
				return a.Pods > b.Pods
			}
		default:
			if ra, rb := coverageStatusRank[a.Status], coverageStatusRank[b.Status]; ra != rb {
				return ra < rb
			}
		}
		return loc(a, b)
	})
}

// CoverageFilter — liste / özet süzgeci. Team == TeamlessKey: takımsızlar.
type CoverageFilter struct {
	ClusterID     string
	Namespace     string
	Team          string
	Status        CoverageStatus
	Q             string
	IncludeSystem bool
}

// FilterCoverage — SAF; sırayı korur. Q: ad / namespace / servis içinde
// harf duyarsız alt dize.
func FilterCoverage(rows []WorkloadCoverage, f CoverageFilter) []WorkloadCoverage {
	q := strings.ToLower(strings.TrimSpace(f.Q))
	out := make([]WorkloadCoverage, 0, len(rows))
	for _, r := range rows {
		if (r.System && !f.IncludeSystem) ||
			(f.ClusterID != "" && r.ClusterID != f.ClusterID) ||
			!nsglob.Match(f.Namespace, r.Namespace) ||
			(f.Status != "" && r.Status != f.Status) {
			continue
		}
		if (f.Team == TeamlessKey && r.Team != "") || (f.Team != "" && f.Team != TeamlessKey && r.Team != f.Team) {
			continue
		}
		if q != "" && !coverageMatches(r, q) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func coverageMatches(r WorkloadCoverage, q string) bool {
	if strings.Contains(strings.ToLower(r.Name), q) || strings.Contains(strings.ToLower(r.Namespace), q) {
		return true
	}
	for _, s := range r.Services {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

// CoverageGroup — kırılım satırı. Key: cluster → cid; namespace → "cid/ns";
// team → takım ya da TeamlessKey.
type CoverageGroup struct {
	Key       string `json:"key"`
	ClusterID string `json:"clusterId,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Team      string `json:"team,omitempty"`
	Total     int    `json:"total"`
	None      int    `json:"none"`
	Partial   int    `json:"partial"`
	Full      int    `json:"full"`
	Unknown   int    `json:"unknown"`
}

func (g *CoverageGroup) add(s CoverageStatus) {
	g.Total++
	switch s {
	case CoverageNone:
		g.None++
	case CoveragePartial:
		g.Partial++
	case CoverageFull:
		g.Full++
	default:
		g.Unknown++
	}
}

// SummarizeCoverage — SAF. by: cluster | namespace | team (bilinmeyen →
// cluster). Gruplar Yok azalan → anahtar sırasında.
func SummarizeCoverage[T InventorySource](items []T, by string) ([]CoverageGroup, CoverageGroup) {
	var total CoverageGroup
	groups := map[string]*CoverageGroup{}
	for _, it := range items {
		cid, ns := it.InventoryScope()
		var g CoverageGroup
		switch by {
		case "namespace":
			g = CoverageGroup{Key: cid + "/" + ns, ClusterID: cid, Namespace: ns}
		case "team":
			t := it.InventoryTeam()
			if t == "" {
				t = TeamlessKey
			}
			g = CoverageGroup{Key: t, Team: t}
		default:
			g = CoverageGroup{Key: cid, ClusterID: cid}
		}
		p := groups[g.Key]
		if p == nil {
			p = &g
			groups[g.Key] = p
		}
		p.add(it.InventoryStatus())
		total.add(it.InventoryStatus())
	}
	out := make([]CoverageGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].None != out[j].None {
			return out[i].None > out[j].None
		}
		return out[i].Key < out[j].Key
	})
	return out, total
}
