package api

import (
	"encoding/json"
	"net/http"

	"github.com/cilcenk/coremetry/internal/notify"
)

// maskedSMTP returns the persisted settings with the password redacted —
// the GET endpoint must never echo the real password back to the browser
// (it'd be visible to anyone with browser dev tools open).
func maskedSMTP(s notify.SMTPSettings) map[string]any {
	masked := ""
	if s.Password != "" {
		masked = "********"
	}
	return map[string]any{
		"host": s.Host, "port": s.Port, "username": s.Username,
		"password": masked, "from": s.From, "fromName": s.FromName,
		"startTLS": s.StartTLS, "skipVerify": s.SkipVerify,
		"configured": s.Configured(),
	}
}

func (s *Server) getSMTPSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.notify.ReadSMTP(r.Context())
	settingReply(w)(maskedSMTP(cfg), err)
}

func (s *Server) putSMTPSettings(w http.ResponseWriter, r *http.Request) {
	var body notify.SMTPSettings
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	// Empty / sentinel password = "keep the existing one" so admins can
	// edit the host/port without re-entering credentials each time.
	if body.Password == "" || body.Password == "********" {
		stored, err := s.notify.ReadSMTP(r.Context())
		if err != nil { // okunamadıysa boş parola yazılırdı
			settingUnread(w, err)
			return
		}
		body.Password = stored.Password
	}
	if err := s.notify.SaveSMTP(r.Context(), body); err != nil {
		writeErr(w, err)
		return
	}
	// Password never enters audit_log — only the connection shape.
	details, _ := json.Marshal(map[string]any{
		"host": body.Host, "port": body.Port, "username": body.Username,
		"from": body.From, "startTLS": body.StartTLS,
	})
	s.audit(r, "settings.smtp.update", "settings", "smtp", string(details))
	writeJSON(w, maskedSMTP(body))
}
