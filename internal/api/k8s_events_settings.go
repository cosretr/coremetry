package api

// k8s_events_settings.go — Kubernetes olayları tablosunun anahtarı ve durumu.
//
//	GET /api/settings/k8s-events → ayar + tablo + okuyan işçi + cluster başına durum ve son 24 saat
//	PUT /api/settings/k8s-events → {"enabled":bool} · admin · audit settings.k8s_events.update
//
// GET rol kapısız (server_logs_settings.go ile aynı). Saklama süresi
// PUT /api/settings/retention gövdesindeki `k8sEvents` alanında. Okuma durumu
// lider işçiden gelir (k8sevents.LoadStatus), hangi pod cevap verirse versin aynıdır.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/k8sevents"
)

func init() { registerRoutesExtra("k8s-events-settings", (*Server).registerK8sEventsSettingsRoutes) }

func (s *Server) registerK8sEventsSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/k8s-events", s.getK8sEventsSettings)
	mux.HandleFunc("PUT /api/settings/k8s-events", auth.RequireRole(auth.RoleAdmin, s.putK8sEventsSettings))
}

// k8sEventsReader — okuyan işçinin son yayını.
type k8sEventsReader struct {
	// Known false: hiç durum yok ("çalışmıyor" DEĞİL, bilinmiyor).
	Known bool `json:"known"`
	// Stale — son yayın eski: işçi durmuş olabilir.
	Stale        bool      `json:"stale"`
	UpdatedAt    time.Time `json:"updatedAt,omitzero"`
	Host         string    `json:"host,omitempty"`
	Queued       int       `json:"queued"`
	Capacity     int       `json:"capacity"`
	Lost         uint64    `json:"lost"`
	WriteFailing bool      `json:"writeFailing"`
}

// k8sEventsCluster — bir cluster: okuma durumu (kayıttan) + tablodaki son 24 saat.
type k8sEventsCluster struct {
	// State boş: bu cluster'dan artık okunmuyor, yalnız eski kayıtları var.
	k8sevents.ClusterStatus
	Rows     uint64    `json:"rows"`
	Warnings uint64    `json:"warnings"`
	LastAt   time.Time `json:"lastAt,omitzero"`
}

// k8sEventsRetention — Checked false: kayıtlı süre okunamadı, Value boş (varsayılan
// sanılmasın).
type k8sEventsRetention struct {
	serverLogsRetentionInfo
	Checked bool `json:"checked"`
}

type k8sEventsSettingsResponse struct {
	Settings  chstore.K8sEventsSettings `json:"settings"`
	Retention k8sEventsRetention        `json:"retention"`
	Table     serverLogsTableInfo       `json:"table"`
	Reader    k8sEventsReader           `json:"reader"`
	Clusters  []k8sEventsCluster        `json:"clusters"`
	// StatsChecked false: son 24 saat okunamadı, "olay yok" DEĞİL.
	StatsChecked bool `json:"statsChecked"`
	PerMinute    int  `json:"perMinute"`
}

// k8sEventsStore — store dikişi (testler sahte geçirir).
type k8sEventsStore interface {
	SaveK8sEvents(ctx context.Context, c chstore.K8sEventsSettings) (prev chstore.K8sEventsSettings, err error)
	K8sEventsTableStatus(ctx context.Context) (chstore.ServerLogsTableStatus, error)
	K8sEventClusterStats(ctx context.Context, now time.Time) ([]chstore.K8sEventClusterStat, error)
	GetRetention(ctx context.Context) (chstore.RetentionSpec, error)
}

var k8sEventsStoreOf = func(s *Server) k8sEventsStore {
	if s.store == nil {
		return nil
	}
	return s.store
}

// k8sEventsRegistryRow — kayıttaki bir cluster; kapalı olanın da adı bilinir.
type k8sEventsRegistryRow struct {
	ID, Name string
	On       bool // API erişimi açık
	Disabled bool // ama kaydın kendisi kapalı
}

func (s *Server) k8sEventsRegistry() []k8sEventsRegistryRow {
	if s.thanos == nil {
		return nil
	}
	var out []k8sEventsRegistryRow
	for _, c := range s.thanos.CurrentSettings().Clusters {
		out = append(out, k8sEventsRegistryRow{ID: c.EffectiveID(), Name: c.Name, On: c.KubeAPIOn(), Disabled: !c.Enabled})
	}
	return out
}

// mergeK8sEventsClusters — SAF: okunan cluster'lar kayıt sırasıyla, ardından
// yalnız eski kaydı olanlar. Kimlik kayıtta yoksa ad yerine kimlik yazılır.
func mergeK8sEventsClusters(reg []k8sEventsRegistryRow, st *k8sevents.Status, stats []chstore.K8sEventClusterStat) []k8sEventsCluster {
	byID := make(map[string]chstore.K8sEventClusterStat, len(stats))
	for _, x := range stats {
		byID[x.Cluster] = x
	}
	out, names, done := []k8sEventsCluster{}, map[string]string{}, map[string]bool{}
	row := func(cs k8sevents.ClusterStatus) k8sEventsCluster {
		x := byID[cs.ID]
		return k8sEventsCluster{ClusterStatus: cs, Rows: x.Rows, Warnings: x.Warnings, LastAt: x.LastAt}
	}
	for _, c := range reg {
		names[c.ID] = c.Name
		if !c.On {
			continue
		}
		cs, ok := st.Cluster(c.ID)
		if c.Disabled {
			// İşçi kapalı kaydı okumaz; eski yayını da artık geçersizdir.
			cs.State, cs.ErrorCode, cs.Error, cs.HTTPStatus = k8sevents.StateWaiting, podEventsReasonDisabled, "cluster kaydı kapalı", 0
		} else if !ok {
			cs.State = k8sevents.StateWaiting
		}
		if cs.ErrorCode == "" && cs.State != k8sevents.StateListening {
			cs.ErrorCode = cs.State
		}
		cs.ID, cs.Name, cs.Losses = c.ID, c.Name, nil // aralıklar pod sayfası içindir
		out, done[c.ID] = append(out, row(cs)), true
	}
	for _, x := range stats {
		if !done[x.Cluster] {
			out = append(out, row(k8sevents.ClusterStatus{ID: x.Cluster, Name: firstNonEmpty(names[x.Cluster], x.Cluster)}))
		}
	}
	return out
}

func (s *Server) k8sEventsResponse(ctx context.Context, st k8sEventsStore, cur chstore.K8sEventsSettings) k8sEventsSettingsResponse {
	now := time.Now()
	resp := k8sEventsSettingsResponse{
		Settings:  cur,
		PerMinute: k8sevents.PerMinute,
	}
	status := k8sevents.LoadStatus(ctx, s.cache)
	if status != nil {
		resp.Reader = k8sEventsReader{Known: true, Stale: status.Stale(now), UpdatedAt: status.UpdatedAt, Host: status.Host,
			Queued: status.Queued, Capacity: status.Capacity, Lost: status.Lost, WriteFailing: status.WriteFailing}
	}
	resp.Retention.DefaultDays = chstore.K8sEventsDefaultDays
	if sp, err := st.GetRetention(ctx); err != nil {
		log.Printf("[k8s-events] saklama süresi okunamadı: %v", err)
	} else {
		resp.Retention.Checked, resp.Retention.Value = true, sp.K8sEvents
		if sp.K8sEvents == "" {
			resp.Retention.Value, resp.Retention.IsDefault = fmt.Sprintf("%dd", chstore.K8sEventsDefaultDays), true
		}
	}
	t, err := st.K8sEventsTableStatus(ctx)
	if err != nil {
		log.Printf("[k8s-events] tablo durumu okunamadı: %v", err)
	} else {
		resp.Table = serverLogsTableInfo{ServerLogsTableStatus: t, Checked: true}
	}
	var stats []chstore.K8sEventClusterStat
	if err != nil || t.WithTable > 0 { // tablo hiçbir yerde yoksa okunacak bir şey de yok
		if stats, err = st.K8sEventClusterStats(ctx, now); err != nil {
			log.Printf("[k8s-events] küme özeti okunamadı: %v", err)
			stats = nil
		} else {
			resp.StatsChecked = true
		}
	}
	resp.Clusters = mergeK8sEventsClusters(s.k8sEventsRegistry(), status, stats)
	return resp
}

func (s *Server) getK8sEventsSettings(w http.ResponseWriter, r *http.Request) {
	st := k8sEventsStoreOf(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "no settings store")
		return
	}
	writeJSON(w, s.k8sEventsResponse(r.Context(), st, chstore.CurrentK8sEvents().Settings))
}

func (s *Server) putK8sEventsSettings(w http.ResponseWriter, r *http.Request) {
	st := k8sEventsStoreOf(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "no settings store")
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if in.Enabled == nil {
		writeJSONError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	next := chstore.K8sEventsSettings{Enabled: *in.Enabled, UpdatedAt: time.Now().UTC()}
	if c := auth.FromContext(r.Context()); c != nil {
		next.UpdatedBy = firstNonEmpty(c.Email, c.UserID)
	}
	prev, err := st.SaveK8sEvents(r.Context(), next)
	if err != nil {
		writeErr(w, err)
		return
	}
	details, _ := json.Marshal(map[string]any{
		"before": map[string]any{"enabled": prev.Enabled},
		"after":  map[string]any{"enabled": next.Enabled},
	})
	s.audit(r, "settings.k8s_events.update", "settings", chstore.K8sEventsKey, string(details))
	writeJSON(w, s.k8sEventsResponse(r.Context(), st, next))
}
