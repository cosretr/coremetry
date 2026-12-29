package api

// coverage.go — kapsama haritası dilim 1 (docs/specs/coverage-map-spec.md,
// operatör onayı 2026-12-16): Clusters → "Kapsama" sekmesinin iki ucu.
//
//   GET /api/coverage/summary?cluster=&namespace=&groupBy=cluster|namespace|team&includeSystem=0|1
//   GET /api/coverage/workloads?cluster=&namespace=&team=&status=&q=&sort=&offset=&limit≤200&includeSystem=0|1
//
// Hesap iki ucun ORTAK tabanı: entity.ClassifyCoverage (SAF) — lider
// syncer'ın cluster başına canlı blob'u (Redis, LiveIndexFor; ek yazma yok)
// + TEK CH okuması (EntityOpenServes, entity_relations FINAL, LIMIT 50k,
// max_execution_time 5) + servis sahip takımı (service_metadata, süreç içi
// önbellekli). Taban `coverage:base:<cluster kümesi özeti>` anahtarında 5 dk
// (cachedJSON: L1/L2 + singleflight); özet ve sayfa ondan dilimlenir, her
// biri kendi serveCached anahtarında — anahtar TÜM girdileri + taban
// özetini taşır (v0.5.187).
//
// Neden yeni VM/ES sorgusu DEĞİL: dilim 1 yalnız mevcut veriyle (iz +
// metrik kenarı); host_name yedeği ve log sinyali dilim 2/3. Rol kapısı YOK:
// salt okur, viewer tümünü görür; mutasyon yok → audit yok.

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
)

func init() { registerRoutesExtra("coverage", (*Server).registerCoverageRoutes) }

func (s *Server) registerCoverageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/coverage/summary", s.getCoverageSummary)
	mux.HandleFunc("GET /api/coverage/workloads", s.getCoverageWorkloads)
}

const (
	coverageTTL        = 5 * time.Minute
	coveragePageMax    = 200
	coveragePageDef    = 50
	coverageOffsetMax  = 50_000
	coverageQMax       = 128
	coverageServeLimit = 50_000
)

// coverageClusters — etkin Remote Cluster kayıtları (id + ad), id sıralı.
func (s *Server) coverageClusters() []entity.CoverageCluster {
	var out []entity.CoverageCluster
	for _, c := range s.thanos.CurrentSettings().Clusters {
		if !c.Enabled {
			continue
		}
		out = append(out, entity.CoverageCluster{ID: c.EffectiveID(), Name: c.Name, SpanCluster: c.SpanClusterKey()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// coverageBaseDigest — cluster kümesinin özeti (id + ad + span değeri; ad
// değişirse satır etiketi, span değeri değişirse kurulum metni değişir).
func coverageBaseDigest(cs []entity.CoverageCluster) string {
	parts := make([]string, 0, 3*len(cs))
	for _, c := range cs {
		parts = append(parts, c.ID, c.Name, c.SpanCluster)
	}
	return fnvStr(parts...)
}

// coverageClusterID — ?cluster= ad ya da id kabul eder; bilinmeyen değer
// olduğu gibi döner (hiçbir satıra uymaz → boş sonuç, başka cluster değil).
func coverageClusterID(cs []entity.CoverageCluster, v string) string {
	for _, c := range cs {
		if c.ID == v || c.Name == v {
			return c.ID
		}
	}
	return v
}

// coverageSummaryKey / coverageWorkloadsKey — SAF; coverage_test.go pinler.
// Serbest metinler fnvStr ile ayrı ayrı özetlenir.
func coverageSummaryKey(base, cid, ns, groupBy string, includeSystem bool) string {
	return "coverage:summary:" + fnvStr(base, cid, ns, groupBy, strconv.FormatBool(includeSystem))
}

func coverageWorkloadsKey(base string, f entity.CoverageFilter, sortKey string, offset, limit int) string {
	return "coverage:wl:" + fnvStr(base, f.ClusterID, f.Namespace, f.Team, string(f.Status), f.Q,
		strconv.FormatBool(f.IncludeSystem), sortKey, strconv.Itoa(offset), strconv.Itoa(limit))
}

// coverageBase — paylaşılan taban (5 dk, singleflight'lı). bypass = ?refresh=1:
// taban da yeniden hesaplanır; yoksa "taze" istek eski tabandan dilimlenir ve
// sonuç 5 dk daha eski kalır.
func (s *Server) coverageBase(ctx context.Context, cs []entity.CoverageCluster, digest string, bypass bool) (entity.CoverageResult, error) {
	var res entity.CoverageResult
	body, _, err := s.cachedJSON(ctx, "coverage:base:"+digest, coverageTTL, bypass, func(ctx context.Context) (any, error) {
		live := entity.LiveIndexFor(s.cache)
		in := entity.CoverageInput{Now: time.Now(), Clusters: make([]entity.CoverageCluster, len(cs))}
		cids := make([]string, len(cs))
		for i, c := range cs {
			c.View, _ = live.View(ctx, c.ID)
			in.Clusters[i], cids[i] = c, c.ID
		}
		if s.store != nil {
			serves, err := s.store.EntityOpenServes(ctx, cids, coverageServeLimit)
			if err != nil {
				return nil, err
			}
			in.Serves = serves
			// Takım best-effort: okunamazsa takımsız (sayılar değişmez).
			if meta, merr := s.store.ListServiceMetadata(ctx); merr == nil {
				in.Teams = make(map[string]string, len(meta))
				for svc, m := range meta {
					if m.OwnerTeam != "" {
						in.Teams[svc] = m.OwnerTeam
					}
				}
			}
		}
		return entity.ClassifyCoverage(in), nil
	})
	if err != nil {
		return res, err
	}
	err = json.Unmarshal(body, &res)
	return res, err
}

func coverageIncludeSystem(r *http.Request) bool { return r.URL.Query().Get("includeSystem") == "1" }

// coverageBypass — ?refresh=1 (serveCached ile aynı anlam) tabana da taşınır.
func coverageBypass(r *http.Request) bool { return r.URL.Query().Get("refresh") == "1" }

func coverageGroupBy(v string) string {
	switch v {
	case "namespace", "team":
		return v
	}
	return "cluster"
}

func (s *Server) getCoverageSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cs := s.coverageClusters()
	digest, bypass := coverageBaseDigest(cs), coverageBypass(r)
	cid := ""
	if v := strings.TrimSpace(q.Get("cluster")); v != "" {
		cid = coverageClusterID(cs, v)
	}
	ns := strings.TrimSpace(q.Get("namespace"))
	groupBy := coverageGroupBy(q.Get("groupBy"))
	sys := coverageIncludeSystem(r)
	s.serveCached(w, r, coverageSummaryKey(digest, cid, ns, groupBy, sys), coverageTTL, func(ctx context.Context) (any, error) {
		base, err := s.coverageBase(ctx, cs, digest, bypass)
		if err != nil {
			return nil, err
		}
		rows := entity.FilterCoverage(base.Workloads, entity.CoverageFilter{ClusterID: cid, Namespace: ns, IncludeSystem: sys})
		groups, totals := entity.SummarizeCoverage(rows, groupBy)
		sources := make([]entity.CoverageSource, 0, len(base.Sources))
		for _, src := range base.Sources {
			if cid == "" || src.ClusterID == cid {
				sources = append(sources, src)
			}
		}
		return map[string]any{
			"groups": groups, "totals": totals, "sources": sources, "groupBy": groupBy,
			"window": map[string]int{
				"traceSeconds":      int(entity.SeenWindow / time.Second),
				"serveFreshSeconds": int(entity.CoverageServeFresh / time.Second),
			},
		}, nil
	})
}

func (s *Server) getCoverageWorkloads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cs := s.coverageClusters()
	digest, bypass := coverageBaseDigest(cs), coverageBypass(r)
	f := entity.CoverageFilter{
		Namespace:     strings.TrimSpace(q.Get("namespace")),
		Team:          strings.TrimSpace(q.Get("team")),
		IncludeSystem: coverageIncludeSystem(r),
	}
	if v := strings.TrimSpace(q.Get("cluster")); v != "" {
		f.ClusterID = coverageClusterID(cs, v)
	}
	switch st := entity.CoverageStatus(q.Get("status")); st {
	case entity.CoverageNone, entity.CoveragePartial, entity.CoverageFull, entity.CoverageUnknown:
		f.Status = st
	}
	f.Q = strings.TrimSpace(q.Get("q"))
	if len(f.Q) > coverageQMax {
		f.Q = f.Q[:coverageQMax]
	}
	sortKey := q.Get("sort")
	if sortKey != "name" && sortKey != "pods" {
		sortKey = "status"
	}
	// Clamp anahtarın ÖNÜNDE: uydurma limit/offset sınırsız cache girdisi basmasın.
	limit := parseInt(q.Get("limit"), coveragePageDef)
	if limit <= 0 || limit > coveragePageMax {
		limit = coveragePageDef
	}
	offset := parseInt(q.Get("offset"), 0)
	if offset < 0 || offset > coverageOffsetMax {
		offset = 0
	}
	s.serveCached(w, r, coverageWorkloadsKey(digest, f, sortKey, offset, limit), coverageTTL, func(ctx context.Context) (any, error) {
		base, err := s.coverageBase(ctx, cs, digest, bypass)
		if err != nil {
			return nil, err
		}
		rows := entity.FilterCoverage(base.Workloads, f)
		entity.SortCoverage(rows, sortKey)
		total := len(rows)
		end := offset + limit
		if offset > total {
			offset = total
		}
		if end > total {
			end = total
		}
		return map[string]any{"items": rows[offset:end], "total": total, "offset": offset, "limit": limit}, nil
	})
}
