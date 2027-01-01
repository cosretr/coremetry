package api

// problem_engine_setting.go — Problem motoru v2'nin kipi
// (docs/anomaly/problem-motoru-v2.md §4.1; chstore problem_engine_setting.go).
//
//	GET /api/admin/problem-engine          admin — kayıtlı kip (satır yoksa varsayılan `on`, bildirim kapalı)
//	GET /api/admin/problem-engine/shadow   admin — son karşılaştırma raporu; yoksa null
//	PUT /api/admin/problem-engine   admin — {"mode":"off|shadow|on","detect":"legacy|own","notify":bool};
//	                                audit problem_engine.mode. detect yoksa kayıtlı değer korunur;
//	                                notify yalnız on iken saklanır, kipten inince kapanır: motoru
//	                                yeniden açmak kendiliğinden mail başlatmaz;
//	                                kayıt okunamıyorsa yalnız "off" yazılır (detect boş kalır = own).
//	                                on: son raporda kimlik dizini sığmadıysa 409.
//
// Gölge kipi Problem listesini ve bildirimi değiştirmez; yalnız worker'da ek
// okuma ve iki ayar satırı demektir. "on" motorun Problemlerini yazar; kanallara
// yalnız notify açıkken gider. Alanı olmayan eski kayıt kapalıdır ve kendiliğinden
// değiştirilmez: açan yalnız yöneticinin PUT'udur. Süreçler kipi 30 sn'lik ayar
// yenilemesinde alır.

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() {
	registerRoutesExtra("problem-engine", (*Server).registerProblemEngineRoutes)
}

func (s *Server) registerProblemEngineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/problem-engine", auth.RequireRole(auth.RoleAdmin, s.getProblemEngine))
	mux.HandleFunc("GET /api/admin/problem-engine/shadow", auth.RequireRole(auth.RoleAdmin, s.getProblemEngineShadow))
	mux.HandleFunc("PUT /api/admin/problem-engine", auth.RequireRole(auth.RoleAdmin, s.putProblemEngine))
}

func (s *Server) getProblemEngine(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.ReadProblemEngine(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, c)
}

func (s *Server) getProblemEngineShadow(w http.ResponseWriter, r *http.Request) {
	raw, ok, err := s.store.GetProblemEngineShadow(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if !ok {
		raw = json.RawMessage("null")
	}
	writeJSON(w, raw)
}

// problemEnginePut — gövde. Notify nil: istemci alanı göndermedi.
type problemEnginePut struct {
	Mode   string `json:"mode"`
	Detect string `json:"detect"`
	Notify *bool  `json:"notify"`
}

// decodeProblemEnginePut — SAF: gövde → istek.
func decodeProblemEnginePut(body []byte) (problemEnginePut, error) {
	var in problemEnginePut
	if err := json.Unmarshal(body, &in); err != nil {
		return in, fmt.Errorf("geçersiz JSON: %w", err)
	}
	if !chstore.ValidProblemEngineMode(in.Mode) {
		return in, chstore.ErrProblemEngineMode
	}
	if !chstore.ValidProblemEngineDetect(in.Detect) {
		return in, chstore.ErrProblemEngineDetect
	}
	return in, nil
}

// mergeProblemEnginePut — SAF: gövdede detect ya da notify yoksa kayıtlı değer
// korunur; notify yalnız `on` sürerken korunur.
// Kayıtlı değer okunamadıysa korunacak şey bilinmez: yazılmaz. Kapatma bunun
// dışındadır: bozuk satır motoru açık tutmasın; detect boş (own) yazılır.
func mergeProblemEnginePut(put problemEnginePut, stored chstore.ProblemEngineSetting, readErr error) (chstore.ProblemEngineSetting, error) {
	in := chstore.ProblemEngineSetting{Mode: put.Mode, Detect: put.Detect}
	if in.Mode == chstore.ProblemEngineOn {
		if in.Notify = stored.Notifies(); put.Notify != nil {
			in.Notify = *put.Notify
		}
	}
	if in.Detect != "" && (readErr == nil || in.Mode != chstore.ProblemEngineOn) {
		return in, nil
	}
	if readErr != nil {
		if in.Mode == chstore.ProblemEngineOff {
			return in, nil
		}
		return in, fmt.Errorf("problem_engine: read stored detect, nothing written: %w", readErr)
	}
	in.Detect = stored.Detect
	return in, nil
}

// problemEngineBlocked — SAF: son rapora göre `on` açılabilir mi. Kimlik dizini
// ayara sığmıyorsa liderlik değişince Problemler yeni kimlikle bir daha bildirilir.
// Gün ve P1 farkı burada engel değildir: ekran uyarır, kararı yönetici verir.
func problemEngineBlocked(raw json.RawMessage) error {
	var r struct {
		IndexDropped int `json:"indexDropped"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &r) == nil && r.IndexDropped > 0 {
		return fmt.Errorf("yeni motor açılamaz: %d açık Problem kimlik dizinine sığmıyor", r.IndexDropped)
	}
	return nil
}

// problemEngineAudit — SAF: denetim ayrıntısı.
func problemEngineAudit(cur, prev chstore.ProblemEngineSetting, readErr error) string {
	prevMode, prevDetect := prev.Mode, prev.DetectName()
	if readErr != nil {
		prevMode, prevDetect = "okunamadı", "okunamadı"
	}
	return fmt.Sprintf(`{"mode":%q,"previous":%q,"detect":%q,"previousDetect":%q,"notify":%t,"previousNotify":%t}`,
		cur.Mode, prevMode, cur.DetectName(), prevDetect, cur.Notifies(), prev.Notifies())
}

func (s *Server) putProblemEngine(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&raw); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	put, err := decodeProblemEnginePut(raw)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	prev, readErr := s.store.ReadProblemEngine(r.Context())
	c, err := mergeProblemEnginePut(put, prev, readErr)
	if err != nil {
		writeErr(w, err)
		return
	}
	if c.Mode == chstore.ProblemEngineOn && prev.Mode != chstore.ProblemEngineOn {
		rep, _, err := s.store.GetProblemEngineShadow(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		if err := problemEngineBlocked(rep); err != nil {
			writeJSONError(w, http.StatusConflict, err.Error())
			return
		}
	}
	if err := s.store.SaveProblemEngine(r.Context(), c); err != nil {
		writeErr(w, err)
		return
	}
	details := problemEngineAudit(c, prev, readErr)
	s.audit(r, "problem_engine.mode", "problem_engine", chstore.ProblemEngineKey, details)
	log.Printf("[settings] problem_engine: %s", details)
	writeJSON(w, c)
}
