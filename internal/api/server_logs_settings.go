package api

// server_logs_settings.go — sunucu logları tablosunun anahtarı ve durumu
// (docs/plans/server-logs-table-spec.md §4, §6).
//
//	GET /api/settings/server-logs → ayar + tablo durumu + bu podun sayaçları
//	PUT /api/settings/server-logs → {"enabled":bool} · admin ·
//	                                audit settings.server_logs.update
//
// GET rol kapısız: viewer / editor durumu salt okunur GÖRÜR. Açma isteği tablo
// her replikada yoksa 409 döner. Saklama süresi burada değil, mevcut
// PUT /api/settings/retention gövdesindeki `serverLogs` alanında.
//
// Sayaçlar POD-YERELDİR: ayrık kurulumda api podu log almaz (pod.ingestRole).

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/otlp"
)

func init() { registerRoutesExtra("server-logs-settings", (*Server).registerServerLogsSettingsRoutes) }

func (s *Server) registerServerLogsSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/server-logs", s.getServerLogsSettings)
	mux.HandleFunc("PUT /api/settings/server-logs", auth.RequireRole(auth.RoleAdmin, s.putServerLogsSettings))
}

type serverLogsRetentionInfo struct {
	Value       string `json:"value"` // "3d"; kayıt yoksa varsayılan
	IsDefault   bool   `json:"isDefault"`
	DefaultDays int    `json:"defaultDays"`
	// Failed — saklama süresi okunamadı; Value varsayılandır, kayıtlı değer değil.
	Failed bool `json:"failed,omitempty"`
}

type serverLogsTableInfo struct {
	chstore.ServerLogsTableStatus
	// Checked — false: yoklama düştü, sayılar "yok" DEĞİL "bilinmiyor".
	Checked bool `json:"checked"`
}

type serverLogsPod struct {
	Host       string `json:"host"`
	IngestRole bool   `json:"ingestRole"`
	// Routing — bu pod işaretli logları şu an server_logs'a yolluyor.
	Routing bool `json:"routing"`
	otlp.ServerLogStats
}

type serverLogsSettingsResponse struct {
	Settings  chstore.ServerLogsSettings `json:"settings"`
	Retention serverLogsRetentionInfo    `json:"retention"`
	Table     serverLogsTableInfo        `json:"table"`
	// LogsBackend — ana log deposu ("clickhouse" iken açma, bu logları /logs
	// ve trace Logs sekmesinden çıkarır; kart onayda söyler).
	LogsBackend string        `json:"logsBackend"`
	Pod         serverLogsPod `json:"pod"`
}

// serverLogsStore — store dikişi (testler sahte geçirir).
type serverLogsStore interface {
	SaveServerLogs(ctx context.Context, c chstore.ServerLogsSettings) (prev, saved chstore.ServerLogsSettings, err error)
	ServerLogsTableStatus(ctx context.Context) (chstore.ServerLogsTableStatus, error)
	GetRetention(ctx context.Context) (chstore.RetentionSpec, error)
	ApplyServerLogsRetention(ctx context.Context) error
}

var serverLogsStoreOf = func(s *Server) serverLogsStore {
	if s.store == nil {
		return nil
	}
	return s.store
}

func (s *Server) serverLogsResponse(ctx context.Context, st serverLogsStore, cur chstore.ServerLogsSettings) serverLogsSettingsResponse {
	host, _ := os.Hostname()
	resp := serverLogsSettingsResponse{
		Settings: cur,
		Retention: serverLogsRetentionInfo{
			Value: fmt.Sprintf("%dd", chstore.ServerLogsDefaultDays), IsDefault: true, DefaultDays: chstore.ServerLogsDefaultDays,
		},
		Pod: serverLogsPod{
			Host: host, IngestRole: !s.roleIngestOff,
			Routing:        !s.roleIngestOff && chstore.CurrentServerLogs().Routing(),
			ServerLogStats: s.ing.ServerLogStats(),
		},
	}
	if s.logs != nil {
		resp.LogsBackend = s.logs.Backend()
	}
	if sp, err := st.GetRetention(ctx); err != nil {
		log.Printf("[server-logs] saklama süresi okunamadı: %v", err)
		resp.Retention.Failed = true
	} else if sp.ServerLogs != "" {
		resp.Retention.Value, resp.Retention.IsDefault = sp.ServerLogs, false
	}
	if t, err := st.ServerLogsTableStatus(ctx); err != nil {
		log.Printf("[server-logs] tablo durumu okunamadı: %v", err)
	} else {
		resp.Table = serverLogsTableInfo{ServerLogsTableStatus: t, Checked: true}
	}
	return resp
}

func (s *Server) getServerLogsSettings(w http.ResponseWriter, r *http.Request) {
	st := serverLogsStoreOf(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "no settings store")
		return
	}
	writeJSON(w, s.serverLogsResponse(r.Context(), st, chstore.CurrentServerLogs().Settings))
}

func (s *Server) putServerLogsSettings(w http.ResponseWriter, r *http.Request) {
	st := serverLogsStoreOf(s)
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
	if *in.Enabled {
		t, err := st.ServerLogsTableStatus(r.Context())
		if err != nil {
			log.Printf("[server-logs] açma isteği: tablo durumu okunamadı: %v", err)
			writeJSONError(w, http.StatusServiceUnavailable, "could not check the server_logs table on every ClickHouse replica; nothing was changed")
			return
		}
		if !t.Ready {
			writeJSONError(w, http.StatusConflict, "the server_logs table is not on every ClickHouse replica yet; nothing was changed")
			return
		}
	}
	next := chstore.ServerLogsSettings{Enabled: *in.Enabled, UpdatedAt: time.Now().UTC()}
	if c := auth.FromContext(r.Context()); c != nil {
		next.UpdatedBy = firstNonEmpty(c.Email, c.UserID)
	}
	prev, saved, err := st.SaveServerLogs(r.Context(), next)
	if err != nil {
		writeErr(w, err)
		return
	}
	details, _ := json.Marshal(map[string]any{
		"before": map[string]any{"enabled": prev.Enabled},
		"after":  map[string]any{"enabled": saved.Enabled},
	})
	s.audit(r, "settings.server_logs.update", "settings", chstore.ServerLogsKey, string(details))
	if saved.Enabled && !prev.Enabled {
		// İstek ctx'i yanıtla iptal olur; ALTER ayrık ctx ile koşar.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if err := st.ApplyServerLogsRetention(ctx); err != nil {
				log.Printf("[server-logs] saklama süresi uygulanamadı: %v", err)
			}
		}()
	}
	writeJSON(w, s.serverLogsResponse(r.Context(), st, saved))
}

// addServerLogsHealth — /api/health gövdesine server_logs kuyruğu. Yalnız
// BİLGİ: overloaded / degraded hesabına girmez, dolu bir sunucu logu kuyruğu
// podu hazırlıktan düşürüp span alımını durduramaz. Anahtar kapalı ve yol hiç
// kullanılmamışsa gövde değişmez.
func addServerLogsHealth(body map[string]any, ing *otlp.Ingester) {
	st := ing.ServerLogStats()
	if !chstore.CurrentServerLogs().Settings.Enabled && !st.Used() {
		return
	}
	body["server_logs_queued"] = st.Queued
	body["server_logs_capacity"] = st.Capacity
	body["server_logs_accepted"] = st.Accepted
	body["server_logs_dropped"] = st.QueueFull
	body["server_logs_write_failed"] = st.WriteFailed
	body["server_logs_too_old"] = st.TooOld
	body["server_logs_future"] = st.Future
	body["server_logs_fallback"] = st.Fallback
}
