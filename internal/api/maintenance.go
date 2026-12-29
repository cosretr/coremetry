package api

// maintenance.go — bakım penceresi uçları (yalnız admin). api.go'dan taşındı;
// kayıt api.go'da DEĞİL, route_registry.go defterinde.
//
//	GET    /api/maintenance-windows        → açık ve gelecek pencereler; ?all=1 geçmiş/kapalı
//	POST   /api/maintenance-windows        ← yeni pencere (isteğe bağlı recurrence)
//	POST   /api/maintenance-windows/preview ← kural; sonraki üç açılış, hiçbir şey yazmaz
//	DELETE /api/maintenance-windows/{id}   → 204; açık pencere yoksa 404
//
// Açılış hesabı yalnız sunucudadır (chstore.Occurrences): ekran kendi hesabını
// yapsaydı önizleme ile susturma saat geçişlerinde ayrışırdı.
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
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("maintenance", (*Server).registerMaintenanceRoutes) }

func (s *Server) registerMaintenanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/maintenance-windows", auth.RequireRole(auth.RoleAdmin, s.listMaintenanceWindows))
	mux.HandleFunc("POST /api/maintenance-windows", auth.RequireRole(auth.RoleAdmin, s.createMaintenanceWindow))
	mux.HandleFunc("POST /api/maintenance-windows/preview", auth.RequireRole(auth.RoleAdmin, s.previewMaintenanceWindow))
	mux.HandleFunc("DELETE /api/maintenance-windows/{id}", auth.RequireRole(auth.RoleAdmin, s.deleteMaintenanceWindow))
}

const (
	maintenanceBodyMax      = 16 << 10
	maintenancePreviewCount = 3
)

// maintenanceWindowView — pencere + sunucunun hesapladığı durum. nextStart /
// nextEnd süren ya da sonraki açılıştır (unix ns); 0 = açılış kalmadı.
type maintenanceWindowView struct {
	chstore.MaintenanceWindow
	Active    bool  `json:"active"`
	NextStart int64 `json:"nextStart"`
	NextEnd   int64 `json:"nextEnd"`
}

func maintenanceView(mw chstore.MaintenanceWindow, now time.Time) maintenanceWindowView {
	v := maintenanceWindowView{MaintenanceWindow: mw, Active: mw.ActiveAt(now)}
	if o, ok := mw.NextOccurrence(now); ok {
		v.NextStart, v.NextEnd = o.Start.UnixNano(), o.End.UnixNano()
	}
	return v
}

func (s *Server) listMaintenanceWindows(w http.ResponseWriter, r *http.Request) {
	includeDisabled := r.URL.Query().Get("all") == "1"
	rows, err := s.store.ListMaintenanceWindows(r.Context(), includeDisabled)
	if err != nil {
		writeErr(w, err)
		return
	}
	now := time.Now()
	out := make([]maintenanceWindowView, len(rows))
	for i, mw := range rows {
		out[i] = maintenanceView(mw, now)
	}
	writeJSON(w, out)
}

type maintenanceCreateReq struct {
	Service    string          `json:"service"`
	Severity   string          `json:"severity"`
	StartAt    int64           `json:"startAt"`
	EndAt      int64           `json:"endAt"`
	Reason     string          `json:"reason"`
	Recurrence json.RawMessage `json:"recurrence"`
}

// maintenanceFromReq — SAF: istek → yazılacak pencere. Hata metni 400 gövdesidir.
// Tekrarlayan pencerede startAt/endAt kuraldan hesaplanan ilk açılıştır.
func maintenanceFromReq(req maintenanceCreateReq, now time.Time) (chstore.MaintenanceWindow, error) {
	mw := chstore.MaintenanceWindow{
		Service:   strings.TrimSpace(req.Service),
		Severity:  req.Severity,
		StartAt:   req.StartAt,
		EndAt:     req.EndAt,
		Reason:    req.Reason,
		CreatedAt: now.UnixNano(),
	}
	if mw.Service == "" {
		return mw, errors.New("service required (use '*' for global)")
	}
	if mw.Severity == "" {
		mw.Severity = "*"
	}
	if hasRecurrence(req.Recurrence) {
		if req.StartAt != 0 || req.EndAt != 0 {
			return mw, errors.New("startAt and endAt are computed from recurrence; do not send them together")
		}
		rule, err := chstore.ParseRecurrence(req.Recurrence)
		if err != nil {
			return mw, err
		}
		first := chstore.Occurrences(rule, now, 1)
		if len(first) == 0 {
			return mw, errors.New("recurrence: the rule has no upcoming opening")
		}
		mw.Recurrence = &rule
		mw.StartAt, mw.EndAt = first[0].Start.UnixNano(), first[0].End.UnixNano()
	}
	if mw.EndAt <= mw.StartAt {
		return mw, errors.New("endAt must be after startAt")
	}
	return mw, nil
}

// hasRecurrence — alan yok ve null aynı şeydir: tek seferlik pencere.
func hasRecurrence(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null"
}

func (s *Server) createMaintenanceWindow(w http.ResponseWriter, r *http.Request) {
	var req maintenanceCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid body")
		return
	}
	now := time.Now()
	mw, err := maintenanceFromReq(req, now)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mw.ID = newID(10)
	if u := auth.FromContext(r.Context()); u != nil {
		mw.CreatedBy = u.Email
	}
	if err := s.store.UpsertMaintenanceWindow(r.Context(), mw); err != nil {
		writeMaintenanceErr(w, err)
		return
	}
	s.audit(r, "maintenance_window.create", "maintenance_window", mw.ID, maintenanceAuditDetails(mw))
	writeJSON(w, maintenanceView(mw, now))
}

// writeMaintenanceErr — kural kolonu henüz inmemişse 503 (sonra denenir).
func writeMaintenanceErr(w http.ResponseWriter, err error) {
	if errors.Is(err, chstore.ErrMaintenanceRecurrenceUnavailable) {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeErr(w, err)
}

// maintenanceOccurrence — önizleme satırı. Yerel metinler kuralın diliminde
// ve farkıyla birlikte (RFC 3339): saat geçişinde kayan ucu ekran hesaplamadan
// gösterebilir.
type maintenanceOccurrence struct {
	StartAt    int64  `json:"startAt"`
	EndAt      int64  `json:"endAt"`
	StartLocal string `json:"startLocal"`
	EndLocal   string `json:"endLocal"`
}

func maintenancePreview(rule chstore.Recurrence, now time.Time) []maintenanceOccurrence {
	out := []maintenanceOccurrence{}
	for _, o := range chstore.Occurrences(rule, now, maintenancePreviewCount) {
		out = append(out, maintenanceOccurrence{
			StartAt: o.Start.UnixNano(), EndAt: o.End.UnixNano(),
			StartLocal: o.Start.Format(time.RFC3339), EndLocal: o.End.Format(time.RFC3339),
		})
	}
	return out
}

func (s *Server) previewMaintenanceWindow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Recurrence json.RawMessage `json:"recurrence"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maintenanceBodyMax)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if !hasRecurrence(req.Recurrence) {
		writeJSONError(w, http.StatusBadRequest, "recurrence required")
		return
	}
	rule, err := chstore.ParseRecurrence(req.Recurrence)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]any{"occurrences": maintenancePreview(rule, time.Now())})
}

func (s *Server) deleteMaintenanceWindow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	mw, err := closeMaintenanceWindow(r.Context(), s.store, id)
	if err != nil {
		writeMaintenanceErr(w, err) // bulunamadı → 404 ve denetime "silindi" YAZILMAZ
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
		Service    string              `json:"service"`
		Severity   string              `json:"severity"`
		Recurrence *chstore.Recurrence `json:"recurrence,omitempty"`
	}{mw.Service, mw.Severity, mw.Recurrence})
	return string(b)
}
