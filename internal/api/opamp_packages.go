package api

// opamp_packages.go — v0.10.2709: Settings → Agents → "Sunucu ekle" ve
// "Kurulum" sekmesi (mockup windows-ajan-kurulum.html, operatör 2026-12-25).
//
//	GET    /api/admin/opamp/install         admin  adresler + paketler
//	PUT    /api/admin/opamp/install         admin  adresler (yalnız yeni paketler)
//	POST   /api/admin/opamp/packages        admin  paketi üretir, yanıt = ZIP
//	DELETE /api/admin/opamp/packages/{id}   admin  iptal
//
// Paket bir cma_ token taşır: kaydı opamp_agent_tokens'ta "pkg_" kimliğiyle
// durur, düz hali yalnız ZIP'tedir. Süresi dolan ya da iptal edilen paketle
// yeni sunucu eklenemez; eklenmişler bağlı kalır (opamp.TokenInfo.Closed).

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
	"github.com/cilcenk/coremetry/internal/opamp/agentpkg"
	"github.com/cilcenk/coremetry/internal/opamp/opampsrv"
)

func init() { registerRoutesExtra("opamp_packages", (*Server).registerOpampPackageRoutes) }

func (s *Server) registerOpampPackageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/opamp/install", auth.RequireRole(auth.RoleAdmin, s.getOpampInstall))
	mux.HandleFunc("PUT /api/admin/opamp/install", auth.RequireRole(auth.RoleAdmin, s.putOpampInstall))
	mux.HandleFunc("POST /api/admin/opamp/packages", auth.RequireRole(auth.RoleAdmin, s.createOpampPackage))
	mux.HandleFunc("DELETE /api/admin/opamp/packages/{id}", auth.RequireRole(auth.RoleAdmin, s.revokeOpampPackage))
}

// agentArchive — imajdaki hazır sıkıştırılmış ajan (Dockerfile; çalışma dizini /app).
var agentArchive = "agent/coremetry-agent.zip"

// opampPackageDays — seçilebilen geçerlilikler.
var opampPackageDays = map[int]bool{1: true, 7: true, 30: true}

type opampInstallCert struct {
	Subject  string `json:"subject"`
	NotAfter int64  `json:"notAfter"` // unix ms
}

type opampInstallView struct {
	CollectorEndpoint string             `json:"collectorEndpoint"`
	AllowedDomains    []string           `json:"allowedDomains"`
	CoremetryEndpoint string             `json:"coremetryEndpoint"`
	Proxy             string             `json:"proxy"`
	NoProxy           string             `json:"noProxy"`
	Certificates      []opampInstallCert `json:"certificates"`
	Ready             bool               `json:"ready"` // adresler girilmiş
}

func toOpampInstallView(c agentpkg.Settings) opampInstallView {
	v := opampInstallView{CollectorEndpoint: c.CollectorEndpoint, AllowedDomains: c.AllowedDomains, CoremetryEndpoint: c.CoremetryEndpoint,
		Proxy: c.Proxy, NoProxy: c.NoProxy, Certificates: []opampInstallCert{}, Ready: c.Ready()}
	if v.AllowedDomains == nil {
		v.AllowedDomains = []string{}
	}
	if c.CAPEM != "" {
		certs, _ := agentpkg.Certificates(c.CAPEM)
		for _, x := range certs {
			v.Certificates = append(v.Certificates, opampInstallCert{Subject: x.Subject, NotAfter: x.NotAfter.UnixMilli()})
		}
	}
	return v
}

type opampPackageView struct {
	ID        string `json:"id"`
	Env       string `json:"env"`
	Fleet     string `json:"fleet,omitempty"`
	CreatedBy string `json:"createdBy"`
	CreatedAt int64  `json:"createdAt"` // unix ms
	ExpiresAt int64  `json:"expiresAt"`
	Revoked   bool   `json:"revoked"`
	Servers   uint64 `json:"servers"` // bu paketle eklenmiş sunucu
}

func opampPackageViews(toks []chstore.OpampTokenRecord, servers map[string]uint64) []opampPackageView {
	out := []opampPackageView{}
	for _, t := range toks {
		if opamp.PackageToken(t.ID) {
			out = append(out, opampPackageView{ID: t.ID, Env: t.ScopeEnv, Fleet: t.ScopeFleet, CreatedBy: t.CreatedBy,
				CreatedAt: unixMs(t.CreatedAt), ExpiresAt: unixMs(t.ExpiresAt), Revoked: t.Revoked, Servers: servers[t.ID]})
		}
	}
	return out
}

func (s *Server) loadOpampInstall(ctx context.Context) (agentpkg.Settings, error) {
	var c agentpkg.Settings
	raw, err := s.store.GetSetting(ctx, agentpkg.SettingsKey)
	if err != nil || len(raw) == 0 {
		return c, err
	}
	return c, json.Unmarshal(raw, &c)
}

func (s *Server) getOpampInstall(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := s.loadOpampInstall(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	ready, err := s.store.OpampTablesReady(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	pkgs := []opampPackageView{}
	if ready {
		toks, err := s.store.ListOpampTokens(ctx)
		if err != nil {
			writeErr(w, err)
			return
		}
		servers, err := s.store.OpampAgentsByToken(ctx, opamp.PackageTokenPrefix)
		if err != nil {
			writeErr(w, err)
			return
		}
		pkgs = opampPackageViews(toks, servers)
	}
	_, err = openAgentArchive()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"settings": toOpampInstallView(c), "packages": pkgs, "ready": ready, "agentIncluded": err == nil, "listener": opampListener()})
}

func (s *Server) putOpampInstall(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CollectorEndpoint string   `json:"collectorEndpoint"`
		AllowedDomains    []string `json:"allowedDomains"`
		CoremetryEndpoint string   `json:"coremetryEndpoint"`
		Proxy             string   `json:"proxy"`
		NoProxy           string   `json:"noProxy"`
		CAPEM             *string  `json:"caPem"` // yok = kayıtlı kalır, "" = kaldır
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde")
		return
	}
	old, err := s.loadOpampInstall(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	c := agentpkg.Settings{CollectorEndpoint: in.CollectorEndpoint, AllowedDomains: in.AllowedDomains,
		CoremetryEndpoint: in.CoremetryEndpoint, Proxy: in.Proxy, NoProxy: in.NoProxy, CAPEM: old.CAPEM}
	if in.CAPEM != nil {
		c.CAPEM = *in.CAPEM
	}
	if c, err = c.Normalize(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	raw, err := json.Marshal(c)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.store.PutSetting(r.Context(), agentpkg.SettingsKey, raw); err != nil {
		writeErr(w, err)
		return
	}
	details, _ := json.Marshal(map[string]any{"before": toOpampInstallView(old), "after": toOpampInstallView(c)})
	s.audit(r, "opamp.install.update", "settings", agentpkg.SettingsKey, string(details))
	writeJSON(w, map[string]any{"settings": toOpampInstallView(c)})
}

// openAgentArchive — ajan dosyası imajda mı. Dosya her istekte açılır:
// 38 MB'lık arşivin yalnız dizini okunur.
func openAgentArchive() (*zip.ReadCloser, error) {
	z, err := zip.OpenReader(agentArchive)
	if err != nil {
		return nil, err
	}
	if _, err := agentpkg.Find(&z.Reader); err != nil {
		_ = z.Close()
		return nil, err
	}
	return z, nil
}

func (s *Server) createOpampPackage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Env   string `json:"env"`
		Fleet string `json:"fleet"`
		Days  int    `json:"days"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde")
		return
	}
	now := time.Now()
	t := agentpkg.Target{Env: strings.TrimSpace(body.Env), Fleet: strings.TrimSpace(body.Fleet), Expires: now.AddDate(0, 0, body.Days)}
	if err := t.Validate(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !opampPackageDays[body.Days] {
		writeJSONError(w, http.StatusBadRequest, "geçerlilik 1, 7 ya da 30 gün olmalı")
		return
	}
	c, err := s.loadOpampInstall(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if !c.Ready() {
		writeJSONError(w, http.StatusConflict, "önce Kurulum sekmesinde Collector ve Coremetry adresini girin")
		return
	}
	z, err := openAgentArchive()
	if err != nil {
		log.Printf("[opamp] ajan dosyası yok: %v", err)
		writeJSONError(w, http.StatusServiceUnavailable, "bu Coremetry kurulumunda Windows ajanının dosyası yok; resmi imajla güncelleyin")
		return
	}
	defer func() { _ = z.Close() }()
	exe, err := agentpkg.Find(&z.Reader)
	if err != nil {
		writeErr(w, err)
		return
	}
	if ready, err := s.store.OpampTablesReady(r.Context()); err != nil || !ready {
		writeJSONError(w, http.StatusServiceUnavailable, "opamp tabloları henüz hazır değil")
		return
	}
	plain, err := opamp.NewAgentTokenPlaintext()
	if err != nil {
		writeErr(w, err)
		return
	}
	rec := chstore.OpampTokenRecord{ID: opamp.PackageTokenPrefix + newID(12), Name: strings.TrimSuffix(t.FileName(), ".zip"),
		Prefix: plain[:len(opamp.AgentTokenPrefix)+8], TokenHash: chstore.HashAgentToken(plain),
		ScopeEnv: t.Env, ScopeFleet: t.Fleet, CreatedAt: now, ExpiresAt: t.Expires}
	if u := auth.FromContext(r.Context()); u != nil {
		rec.CreatedBy = u.Email
	}
	if err := s.store.WriteOpampToken(r.Context(), rec); err != nil {
		writeErr(w, err)
		return
	}
	_ = opampsrv.PublishTokens(r.Context(), s.cache, s.store.DatabaseName())
	s.audit(r, "opamp.package.create", "opamp_package", rec.ID, fmt.Sprintf(`{"env":%q,"fleet":%q,"days":%d}`, t.Env, t.Fleet, body.Days))
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+t.FileName()+`"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Coremetry-Package", rec.ID)
	if err := agentpkg.Write(w, exe, c, t, plain, now); err != nil { // başlık gitti; istemci yarım ZIP görür
		log.Printf("[opamp] paket %s yazılamadı: %v", rec.ID, err)
	}
}

func (s *Server) revokeOpampPackage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !opamp.PackageToken(id) || len(id) > 64 {
		writeJSONError(w, http.StatusBadRequest, "geçersiz paket")
		return
	}
	rec, err := s.store.RevokeOpampToken(r.Context(), id)
	if errors.Is(err, chstore.ErrOpampTokenNotFound) {
		writeJSONError(w, http.StatusNotFound, "paket bulunamadı")
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	published := opampsrv.PublishRevoke(r.Context(), s.cache, s.store.DatabaseName(), rec.ID) == nil
	s.audit(r, "opamp.package.revoke", "opamp_package", rec.ID, fmt.Sprintf(`{"env":%q,"fleet":%q,"published":%t}`, rec.ScopeEnv, rec.ScopeFleet, published))
	writeJSON(w, map[string]bool{"ok": true})
}
