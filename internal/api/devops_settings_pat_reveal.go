package api

// devops_settings_pat_reveal.go — v0.10.2539 (operatör, 2026-12-04: "PAT token'ı da
// isteyince kopyalanabilir, görülebilir olsun; CoSRE API key'leri gibi").
//
//	POST /api/settings/devops/pat-reveal   (gövde yok)
//	200 {"pat":"…"}   404 DevOps yok | kayıtlı PAT yok
//
// "Secrets in Settings" kuralının İKİNCİ dar istisnası (ilki: CoSRE API anahtarları,
// ai_settings_key_reveal.go; DECISIONS 2026-12-04). Sözleşme onunla AYNI: PAT
// GET /api/settings/devops'a ya da başka bir ayar / liste yanıtına EKLENMEZ (orada yalnız
// hasPat); yalnız bu uç, yalnız admin. GET değil POST: yanıt bir sırdır, tarayıcı / vekil
// önbelleğine ve geçmişe girmesin; her çağrı bir audit satırıdır. serveCached YOK,
// Cache-Control: no-store. Audit satırı (settings.devops.pat_reveal) PAT'in hiçbir parçasını
// (önek, uzunluk) taşımaz; kullanıcı adı da yazılmaz. Başka hiçbir sırrın gösterim yolu yok.

import (
	"net/http"

	"github.com/cilcenk/coremetry/internal/auth"
)

func init() {
	registerRoutesExtra("devops-settings-pat-reveal", (*Server).registerDevOpsPATRevealRoutes)
}

func (s *Server) registerDevOpsPATRevealRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/settings/devops/pat-reveal", auth.RequireRole(auth.RoleAdmin, s.revealDevOpsPAT))
}

const devopsPATRevealNone = "kayıtlı PAT yok"

func (s *Server) revealDevOpsPAT(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.devops == nil {
		writeJSONError(w, http.StatusNotFound, devopsPATRevealNone)
		return
	}
	pat := s.devops.CurrentSettings().PAT
	if pat == "" {
		writeJSONError(w, http.StatusNotFound, devopsPATRevealNone)
		return
	}
	s.audit(r, "settings.devops.pat_reveal", "settings", "devops", "")
	writeJSON(w, map[string]any{"pat": pat})
}
