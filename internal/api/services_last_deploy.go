package api

// services_last_deploy.go — 2026-12-18 (Services listesi "Son deploy"
// sütunu; operatör onaylı mockup services-kolonlar.html).
//
//	GET /api/services-last-deploy?services=a,b,c   viewer — servis → en son rollout
//
// Sayfa listesi geldikten SONRA tek istek (mini-grafik isteği gibi; tablo
// beklemez), satır başına istek YOK. Servis → iş yükü bağı GitOps sekmesiyle
// aynı (workload_revision_activity_1m, son 24 sa; span cluster değeri →
// Remote Cluster EffectiveID, serviceGitOpsWorkloads). Rollout'lar o iş
// yüklerinin son 7 gününden (GitOps sekmesinin penceresi), iş yükü başına en
// son satır; servis için en son başlayan seçilir. Okuma kaynağı Rollouts
// ayarının (v1 workload_rollouts | v2 rollout_events) aynısı.
//
// NEDEN /api/services'e alan olarak değil: o sıcak uç (< 50 ms) iki ek CH
// okuması taşımamalı ve api.go büyümez; NEDEN servis başına GitOps ucu
// değil: 50 satır = 50 istek.
//
// Rollouts kapalıysa {enabled:false} döner (sütun "—"); okuma hatası 500
// (önbelleğe yazılmaz), istemci sütunu "—" bırakır, sayfa etkilenmez.
// Önbellek 60 s; anahtar TÜM girdiler: sıralı servis listesinin özeti,
// dakika ızgarası (pencere ondan türer), bayrak, kaynak, küme eşlemeleri.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/rollout"
)

func (s *Server) registerServicesLastDeployRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/services-last-deploy", s.getServicesLastDeploy)
}

func init() {
	registerRoutesExtra("services-last-deploy", (*Server).registerServicesLastDeployRoutes)
}

const servicesLastDeployTTL = 60 * time.Second

// servicesLastDeployStore — testler sahte okur takar.
type servicesLastDeployStore interface {
	ServicesWorkloads(ctx context.Context, services []string, from, to time.Time) ([]chstore.ServiceWorkloadRef, error)
	LatestRolloutsForWorkloads(ctx context.Context, keys []rollout.Key, from, to time.Time) ([]chstore.RolloutRow, error)
	LatestRolloutV2ForWorkloads(ctx context.Context, keys []rollout.Key, from, to time.Time) ([]chstore.RolloutRow, error)
}

var servicesLastDeployStoreOf = func(s *Server) servicesLastDeployStore { return s.store }

type servicesLastDeployResponse struct {
	Enabled  bool                          `json:"enabled"`
	From     int64                         `json:"from"` // ms — rollout penceresinin başı
	To       int64                         `json:"to"`   // ms
	Services map[string]chstore.RolloutRow `json:"services"`
}

// parseServicesLastDeployList — SAF: virgüllü liste → kırpılmış, tekil,
// sıralı, tavanda kesilmiş adlar (sıra anahtarı ve sorguyu sırasız kılar).
func parseServicesLastDeployList(raw string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		n := strings.TrimSpace(p)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Strings(out)
	if len(out) > chstore.ServicesLastDeployMaxServices {
		out = out[:chstore.ServicesLastDeployMaxServices]
	}
	return out
}

// servicesLastDeployKey — SAF: önbellek anahtarı; her girdi anahtarda.
func servicesLastDeployKey(names []string, now time.Time, enabled bool, src, clusters string) string {
	return fmt.Sprintf("services-last-deploy:v1:%s:t=%d:ro=%t:src=%s:cl=%s",
		correlateKeyDigest(names...), now.Unix(), enabled, src, clusters)
}

func (s *Server) getServicesLastDeploy(w http.ResponseWriter, r *http.Request) {
	names := parseServicesLastDeployList(r.URL.Query().Get("services"))
	now := serviceGitOpsNow().UTC().Truncate(time.Minute)
	enabled := s.rolloutCfg != nil && s.rolloutCfg.Resolved().Enabled
	src := s.rolloutSource()
	cm := s.serviceGitOpsClusterMaps()
	key := servicesLastDeployKey(names, now, enabled, src, cm.digest())
	s.serveCached(w, r, key, servicesLastDeployTTL, func(ctx context.Context) (any, error) {
		return s.buildServicesLastDeploy(ctx, names, now, enabled, src, cm)
	})
}

func (s *Server) buildServicesLastDeploy(ctx context.Context, names []string, now time.Time, enabled bool, src string, cm serviceGitOpsClusters) (*servicesLastDeployResponse, error) {
	wFrom, rFrom := now.Add(-serviceGitOpsWorkloadWindow), now.Add(-serviceGitOpsRolloutWindow)
	resp := &servicesLastDeployResponse{Enabled: enabled, From: rFrom.UnixMilli(), To: now.UnixMilli(), Services: map[string]chstore.RolloutRow{}}
	if !enabled || len(names) == 0 {
		return resp, nil
	}
	st := servicesLastDeployStoreOf(s)
	refs, err := st.ServicesWorkloads(ctx, names, wFrom, now)
	if err != nil {
		return nil, err
	}
	bySvc := map[string][]chstore.WorkloadRevisionRef{}
	for _, ref := range refs {
		bySvc[ref.Service] = append(bySvc[ref.Service], ref.WorkloadRevisionRef)
	}
	owners := map[rollout.Key][]string{}
	var keys []rollout.Key
	for _, svc := range names {
		wls, _ := serviceGitOpsWorkloads(bySvc[svc], cm.bySpan)
		for _, wl := range wls {
			k := rollout.Key{ClusterID: wl.ClusterID, Namespace: wl.Namespace, Workload: wl.Workload}
			if _, ok := owners[k]; !ok {
				keys = append(keys, k)
			}
			owners[k] = append(owners[k], svc)
		}
	}
	if len(keys) == 0 {
		return resp, nil
	}
	read := st.LatestRolloutsForWorkloads
	if src == rollout.SourceV2 {
		read = st.LatestRolloutV2ForWorkloads
	}
	rows, err := read(ctx, keys, rFrom, now)
	if err != nil {
		return nil, err
	}
	resp.Services = servicesLatestRollout(rows, owners)
	return resp, nil
}

// servicesLatestRollout — SAF: iş yükü başına son satırlar + iş yükü →
// servisler → servis başına en son başlayan rollout (eşitlikte anahtar
// sırası, kararlı).
func servicesLatestRollout(rows []chstore.RolloutRow, owners map[rollout.Key][]string) map[string]chstore.RolloutRow {
	out := map[string]chstore.RolloutRow{}
	for _, row := range rows {
		k := rollout.Key{ClusterID: row.ClusterID, Namespace: row.Namespace, Workload: row.Workload}
		for _, svc := range owners[k] {
			cur, ok := out[svc]
			if !ok || row.StartedAt.After(cur.StartedAt) ||
				(row.StartedAt.Equal(cur.StartedAt) && rolloutKeyLess(k, rollout.Key{ClusterID: cur.ClusterID, Namespace: cur.Namespace, Workload: cur.Workload})) {
				out[svc] = row
			}
		}
	}
	return out
}

func rolloutKeyLess(a, b rollout.Key) bool {
	if a.ClusterID != b.ClusterID {
		return a.ClusterID < b.ClusterID
	}
	if a.Namespace != b.Namespace {
		return a.Namespace < b.Namespace
	}
	return a.Workload < b.Workload
}
