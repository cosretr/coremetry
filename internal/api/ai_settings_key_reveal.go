package api

// ai_settings_key_reveal.go — v0.10.2496 (operatör, 2026-11-29: "Cosre settingste daha
// önce kaydettiğim apikeyleri de görüntülenebilir yap, göz işareti gibi; istersem
// kopyalayabileyim").
//
//	POST /api/settings/ai/key-reveal   {"scope":"global"} | {"scope":"profile","profile":"<id>"}
//	200 {"apiKey":"…"}   400 gövde / scope   404 profil yok | kayıtlı anahtar yok
//
// "Secrets in Settings" kuralının BİLİNÇLİ ve DAR istisnası (DECISIONS 2026-11-29): anahtar
// GET /api/settings/ai'a ya da başka bir liste / ayar yanıtına EKLENMEZ (orada yalnız hasKey);
// yalnız bu uç, yalnız admin, yalnız istenen tek anahtar. Neden GET değil POST: yanıt bir
// sırdır — tarayıcı / vekil önbelleğine, geçmişe ve önyükleme isteklerine girmesin; her çağrı
// bir audit satırıdır (okuma değil, kayıtlı eylem). serveCached YOK, Cache-Control: no-store.
// Audit satırı (settings.ai.key_reveal) yalnız profil kimliği ve scope taşır; anahtarın hiçbir
// parçası (önek, uzunluk) audit'e, loga ya da hata mesajına girmez. Başlık değerleri (profil
// `headers`) kapsam DIŞI. scope "global" = eski düz formun anahtarı = varsayılan profilin
// anahtarı (profiles.go: düz alanlar varsayılanın aynası).

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/copilot"
)

func init() {
	registerRoutesExtra("ai-settings-key-reveal", (*Server).registerAISettingsKeyRevealRoutes)
}

func (s *Server) registerAISettingsKeyRevealRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/settings/ai/key-reveal", auth.RequireRole(auth.RoleAdmin, s.revealAIKey))
}

const aiKeyRevealNoKey = "kayıtlı anahtar yok"

func (s *Server) revealAIKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Scope   string `json:"scope"`
		Profile string `json:"profile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON")
		return
	}
	if s.copilot == nil {
		writeJSONError(w, http.StatusNotFound, aiKeyRevealNoKey)
		return
	}
	profiles, def, _ := s.copilot.ProfilesSnapshot()
	id := strings.TrimSpace(in.Profile)
	switch in.Scope {
	case "global":
		id = def
	case "profile":
		if id == "" {
			writeJSONError(w, http.StatusBadRequest, "profile zorunlu")
			return
		}
	default:
		writeJSONError(w, http.StatusBadRequest, "scope 'global' ya da 'profile' olmalı")
		return
	}
	found, key := false, ""
	for _, p := range profiles {
		if p.ID == id {
			found, key = true, p.APIKey
		}
	}
	if !found && in.Scope == "profile" {
		writeJSONError(w, http.StatusNotFound, copilot.ErrProfileNotFound.Error())
		return
	}
	if key == "" {
		writeJSONError(w, http.StatusNotFound, aiKeyRevealNoKey)
		return
	}
	s.audit(r, "settings.ai.key_reveal", "settings", id, "scope="+in.Scope)
	writeJSON(w, map[string]any{"apiKey": key})
}
