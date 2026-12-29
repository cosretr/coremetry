package api

// maintenance.go — bakım penceresi uçları (yalnız admin). api.go'dan taşındı;
// kayıt api.go'da DEĞİL, route_registry.go defterinde.
//
//	GET    /api/maintenance-windows        → açık ve gelecek pencereler; ?all=1 geçmiş/kapalı
//	POST   /api/maintenance-windows        ← yeni pencere
//	DELETE /api/maintenance-windows/{id}   → 204; açık pencere yoksa 404
//
// Pencere yalnız DIŞ BİLDİRİMİ susturur (Slack, e-posta, Zoom…): Problem açılıp
// kapanmaya devam eder, böylece pencere bitince zaman çizelgesi eksiksiz
// incelenir. Üç uç da admin kapılı: taşınmadan önceki kapı aynen korunur.
// serveCached YOK: düşük hacimli yönetim ekranı, silmeden sonraki liste bayat
// görünmemeli.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("maintenance", (*Server).registerMaintenanceRoutes) }

func (s *Server) registerMaintenanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/maintenance-windows", auth.RequireRole(auth.RoleAdmin, s.listMaintenanceWindows))
	mux.HandleFunc("POST /api/maintenance-windows", auth.RequireRole(auth.RoleAdmin, s.createMaintenanceWindow))
	mux.HandleFunc("DELETE /api/maintenance-windows/{id}", auth.RequireRole(auth.RoleAdmin, s.deleteMaintenanceWindow))
}

func (s *Server) listMaintenanceWindows(w http.ResponseWriter, r *http.Request) {
	includeDisabled := r.URL.Query().Get("all") == "1"
	rows, err := s.store.ListMaintenanceWindows(r.Context(), includeDisabled)
	if err != nil {
		writeErr(w, err)
		return
	}
	if rows == nil {
		rows = []chstore.MaintenanceWindow{}
	}
	writeJSON(w, rows)
}

func (s *Server) createMaintenanceWindow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Service  string `json:"service"`
		Severity string `json:"severity"`
		StartAt  int64  `json:"startAt"`
		EndAt    int64  `json:"endAt"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid body")
		return
	}
	body.Service = strings.TrimSpace(body.Service)
	if body.Service == "" {
		writeJSONError(w, http.StatusBadRequest, "service required (use '*' for global)")
		return
	}
	if body.EndAt <= body.StartAt {
		writeJSONError(w, http.StatusBadRequest, "endAt must be after startAt")
		return
	}
	if body.Severity == "" {
		body.Severity = "*"
	}
	creator := ""
	if u := auth.FromContext(r.Context()); u != nil {
		creator = u.Email
	}
	mw := chstore.MaintenanceWindow{
		ID:        newID(10),
		Service:   body.Service,
		Severity:  body.Severity,
		StartAt:   body.StartAt,
		EndAt:     body.EndAt,
		Reason:    body.Reason,
		CreatedBy: creator,
	}
	if err := s.store.UpsertMaintenanceWindow(r.Context(), mw); err != nil {
		writeErr(w, err)
		return
	}
	s.audit(r, "maintenance_window.create", "maintenance_window", mw.ID, maintenanceAuditDetails(mw))
	writeJSON(w, mw)
}

func (s *Server) deleteMaintenanceWindow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	mw, err := closeMaintenanceWindow(r.Context(), s.store, id)
	if err != nil {
		writeErr(w, err) // bulunamadı → 404 ve denetime "silindi" YAZILMAZ
		return
	}
	s.audit(r, "maintenance_window.delete", "maintenance_window", id, maintenanceAuditDetails(mw))
	w.WriteHeader(http.StatusNoContent)
}

// maintenanceDeleter — *chstore.Store'un silme yüzü (test sahtesi için).
type maintenanceDeleter interface {
	DeleteMaintenanceWindow(ctx context.Context, id string) (chstore.MaintenanceWindow, error)
}

// closeMaintenanceWindow — store'un "yok" hatasını 404 sentinel'ine çevirir.
func closeMaintenanceWindow(ctx context.Context, st maintenanceDeleter, id string) (chstore.MaintenanceWindow, error) {
	mw, err := st.DeleteMaintenanceWindow(ctx, id)
	if errors.Is(err, chstore.ErrMaintenanceWindowNotFound) {
		return mw, fmt.Errorf("%w: maintenance window", errNotFound)
	}
	return mw, err
}

// maintenanceAuditDetails — SAF: denetim kaydının ayrıntısı.
func maintenanceAuditDetails(mw chstore.MaintenanceWindow) string {
	b, _ := json.Marshal(struct {
		Service  string `json:"service"`
		Severity string `json:"severity"`
	}{mw.Service, mw.Severity})
	return string(b)
}
