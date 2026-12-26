package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// clickhouse_healthcheck.go — ClickHouse sayfasının "Sağlık kontrolü" bölümü
// (operatör isteği 2026-12-26): tek sayfada düz cümleyle ClickHouse sağlıklı
// mı, değilse neden ve ne yapmalı.
//
//	GET /api/admin/clickhouse/healthcheck   (admin; serveCached 60 s; ?refresh=1)
//
// SALT OKUMA: hiçbir kontrol ayar yazmaz, onarım başlatmaz, Problem ya da
// bildirim açmaz. Kontroller bağımsızdır: her birinin kendi süresi var, biri
// düşerse yalnız o "ölçülemedi" olur. Hükümler *_verdicts.go'da (saf),
// ölçümler *_reads.go'da.

func init() { registerRoutesExtra("clickhouse-healthcheck", (*Server).registerCHHealthcheckRoutes) }

func (s *Server) registerCHHealthcheckRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/clickhouse/healthcheck", auth.RequireRole(auth.RoleAdmin, s.getCHHealthcheck))
}

// CHHealthcheck — sayfanın yükü; checks en acilden sağlıklıya sıralıdır.
type CHHealthcheck struct {
	Summary     string    `json:"summary"`
	State       string    `json:"state"` // en kötü kontrolün durumu
	Mode        string    `json:"mode"`  // cluster | standalone
	Checks      []CHCheck `json:"checks"`
	GeneratedAt int64     `json:"generatedAt"` // unix ms
}

const (
	// hcParallel — aynı anda koşan kontrol: sağlık kontrolü kendisi yük olmasın.
	hcParallel = 4
	// hcTotalLimit — bütün koşunun tavanı. İstek ctx'inden ayrıdır: arka plan
	// tazelemesinin 20 sn'lik ctx'i yarım kalıp "ölçülemedi" önbelleğe yazmasın.
	hcTotalLimit = 50 * time.Second
)

type hcSpec struct {
	id, title   string
	clusterOnly bool // tek düğümde anlamsız: gösterilmez
	run         func(*Server, context.Context, hcEnv) hcResult
}

// hcSpecs — sıra, aynı durumdaki kontrollerin ekrandaki sırasıdır.
var hcSpecs = []hcSpec{
	{"disk", "Disk", false, (*Server).hcDisk},
	{"disk-fill", "Diski ne dolduruyor", false, (*Server).hcDiskFill},
	{"replica-diff", "Kopyalar arası fark", true, (*Server).hcReplicaDiff},
	{"replication", "Replikasyon", true, (*Server).hcReplication},
	{"parts", "Parça sayısı", false, (*Server).hcParts},
	{"merges", "Birleştirmeler", false, (*Server).hcMerges},
	{"mvs", "Özet tablolar", false, (*Server).hcMVs},
	{"spool", "Insert bekleme kuyruğu", true, (*Server).hcSpool},
	{"ddl", "Şema değişikliği kuyruğu", true, (*Server).hcDDL},
	{"load", "Yük dengesi", true, (*Server).hcLoad},
	{"slow", "Yavaş sorgular", false, (*Server).hcSlow},
	{"space-plan", "Yer planı", false, (*Server).hcSpacePlan},
	{"shard-key", "Shard anahtarı", true, (*Server).hcShardKey},
}

func (s *Server) getCHHealthcheck(w http.ResponseWriter, r *http.Request) {
	s.serveCached(w, r, "ch:healthcheck:v1", 60*time.Second, func(ctx context.Context) (any, error) {
		return s.runCHHealthcheck(ctx), nil
	})
}

func (s *Server) runCHHealthcheck(parent context.Context) CHHealthcheck {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), hcTotalLimit)
	defer cancel()
	// Ölü bir düğüm bütün okumayı düşürmesin; eksik düğümü hcCover söyler.
	ctx = chstore.WithQuerySettings(ctx, clickhouse.Settings{"skip_unavailable_shards": 1})

	env := hcEnv{cluster: strings.TrimSpace(s.store.ClusterName()), db: s.store.DatabaseName(), shardOf: map[string]int{}}
	var missing []string
	rosterErr := ""
	var checks []CHCheck
	if env.cluster != "" {
		hctx, hcancel := context.WithTimeout(ctx, hcCheckLimit)
		env.health = s.store.ReplicaHealth(hctx)
		hcancel()
		c := nodesVerdict(env.health)
		c.ID, c.Title = "nodes", "Sunucular"
		checks = append(checks, c)
		if c.State == hcUnmeasured {
			rosterErr = c.Sentence
		}
		if env.health != nil {
			for _, h := range env.health.Hosts {
				env.shardOf[h.Host] = h.Shard
				if !h.Reachable {
					missing = append(missing, h.Host)
				}
			}
		}
	}
	specs := hcSpecsFor(env.cluster != "")
	out := make([]CHCheck, len(specs))
	sem := make(chan struct{}, hcParallel)
	var wg sync.WaitGroup
	for i, sp := range specs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cctx, ccancel := context.WithTimeout(ctx, hcCheckLimit)
			defer ccancel()
			res := sp.run(s, cctx, env)
			c := res.check
			if env.cluster != "" && !res.local {
				c = hcCover(c, hcMissing(missing, env.health, res.seen), rosterErr)
			}
			c.ID, c.Title = sp.id, sp.title
			out[i] = c
		}()
	}
	wg.Wait()
	return hcAssemble(append(checks, out...), env.cluster != "", time.Now())
}

// hcSpecsFor — SAF: kipe uyan kontroller.
func hcSpecsFor(cluster bool) []hcSpec {
	out := make([]hcSpec, 0, len(hcSpecs))
	for _, sp := range hcSpecs {
		if cluster || !sp.clusterOnly {
			out = append(out, sp)
		}
	}
	return out
}

// hcMissing — SAF: cevap vermeyen düğümler + (seen verildiyse) bu ölçümde
// görünmeyenler.
func hcMissing(down []string, h *chstore.ReplicaHealth, seen map[string]bool) []string {
	out := append([]string(nil), down...)
	if seen == nil || h == nil {
		return out
	}
	for _, x := range h.Hosts {
		if x.Reachable && !seen[x.Host] {
			out = append(out, x.Host)
		}
	}
	return out
}

// hcAssemble — SAF: sıralar, özetler.
func hcAssemble(cs []CHCheck, cluster bool, now time.Time) CHHealthcheck {
	hcSort(cs)
	out := CHHealthcheck{Mode: "standalone", Checks: cs, GeneratedAt: now.UnixMilli(), State: hcOK, Summary: hcSummary(cs)}
	if cluster {
		out.Mode = "cluster"
	}
	if len(cs) > 0 {
		out.State = cs[0].State
	}
	return out
}
