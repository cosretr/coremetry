package api

// opamp_config_routes.go — OpAMP dilim 2a rotaları (tasarım K9). Akış ve
// kurallar opamp_config.go'da; bu dosya yalnız HTTP + denetim kaydı.
//
//	GET  /api/opamp/configs                  viewer (salt okunur liste)
//	GET  /api/opamp/configs/{id}             viewer (revizyonlar + gövdeler)
//	POST /api/opamp/configs                  admin  (yeni katman + ilk yayın)
//	POST /api/opamp/configs/preview          admin  ("N ajan etkilenecek", yazmaz)
//	POST /api/opamp/configs/{id}/revisions   admin  (yeni revizyon ya da kaldırma)
//	POST /api/opamp/configs/{id}/rollback    admin  (eski gövde yeni revizyon)
//	POST /api/opamp/configs/{id}/approval    admin  (ikinci yönetici: inceleme + onay jetonu)
//	POST /api/opamp/configs/{id}/approve     admin  (jetonla onay)
//	POST /api/opamp/configs/{id}/reject      admin  (reddet / geri çek)
//	POST /api/opamp/agents/{id}/switch       admin  (tek host: agent on | off)
//
// Okumalar cache'lenmez: yazma hemen görünmeli, liste küçük (token emsali).

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
	"github.com/cilcenk/coremetry/internal/opamp/opampsrv"
)

func init() { registerRoutesExtra("opamp-config", (*Server).registerOpampConfigRoutes) }

func (s *Server) registerOpampConfigRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/opamp/configs", s.listOpampConfigs)
	mux.HandleFunc("GET /api/opamp/configs/{id}", s.getOpampConfig)
	mux.HandleFunc("POST /api/opamp/configs", auth.RequireRole(auth.RoleAdmin, s.createOpampConfig))
	mux.HandleFunc("POST /api/opamp/configs/preview", auth.RequireRole(auth.RoleAdmin, s.previewOpampConfig))
	mux.HandleFunc("POST /api/opamp/configs/{id}/revisions", auth.RequireRole(auth.RoleAdmin, s.reviseOpampConfig))
	mux.HandleFunc("POST /api/opamp/configs/{id}/rollback", auth.RequireRole(auth.RoleAdmin, s.rollbackOpampConfig))
	mux.HandleFunc("POST /api/opamp/configs/{id}/approval", auth.RequireRole(auth.RoleAdmin, s.reviewOpampConfig))
	mux.HandleFunc("POST /api/opamp/configs/{id}/approve", auth.RequireRole(auth.RoleAdmin, s.approveOpampConfig))
	mux.HandleFunc("POST /api/opamp/configs/{id}/reject", auth.RequireRole(auth.RoleAdmin, s.rejectOpampConfig))
	mux.HandleFunc("POST /api/opamp/agents/{id}/switch", auth.RequireRole(auth.RoleAdmin, s.switchOpampAgent))
}

func (s *Server) opampConfig() opampConfigSvc {
	return opampConfigSvc{st: s.store, cache: s.cache, db: s.store.DatabaseName(), now: time.Now}
}

func writeOpampErr(w http.ResponseWriter, err error) {
	if code, msg, ok := opampErrStatus(err); ok {
		writeJSONError(w, code, msg)
		return
	}
	writeErr(w, err)
}

func decodeOpampBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde")
		return false
	}
	return true
}

// opampPendingView — onay bekleyen değişiklik.
type opampPendingView struct {
	Action    string `json:"action"`
	SourceRev uint32 `json:"sourceRev,omitempty"`
	Author    string `json:"author"`
	Comment   string `json:"comment,omitempty"`
	At        int64  `json:"at"`   // unix ms
	Mine      bool   `json:"mine"` // isteyen bakan kişi: onaylayamaz, geri çekebilir
	Body      string `json:"body,omitempty"`
}

type opampLayerView struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Scope     string            `json:"scope"`
	Env       string            `json:"env,omitempty"`
	Fleet     string            `json:"fleet,omitempty"`
	UID       string            `json:"uid,omitempty"`
	FileKey   string            `json:"fileKey"`
	Revision  uint32            `json:"revision"`
	Active    bool              `json:"active"`
	UpdatedBy string            `json:"updatedBy,omitempty"`
	UpdatedAt int64             `json:"updatedAt"` // unix ms
	Impact    opampImpact       `json:"impact"`
	Pending   *opampPendingView `json:"pending,omitempty"`
}

func toOpampLayerView(l chstore.OpampConfigLayer, agents []chstore.OpampAgentRow, who opampActor) (opampLayerView, error) {
	sel, err := opampSelector(l)
	if err != nil {
		return opampLayerView{}, err
	}
	v := opampLayerView{ID: l.ID, Name: l.Name, Scope: l.Scope, Env: sel.Env, Fleet: sel.Fleet, UID: sel.UID, FileKey: l.FileKey,
		Revision: l.Revision, Active: l.Active, UpdatedBy: l.UpdatedBy, UpdatedAt: unixMs(l.UpdatedAt), Impact: opampLayerImpact(agents, sel)}
	if p := parseOpampPending(l.PendingJSON); p != nil {
		v.Pending = &opampPendingView{Action: p.Action, SourceRev: p.SourceRev, Author: p.Author, Comment: p.Comment, At: p.At, Mine: p.sameAs(who)}
	}
	return v, nil
}

func (s *Server) listOpampConfigs(w http.ResponseWriter, r *http.Request) {
	c, ctx := s.opampConfig(), r.Context()
	ready, err := c.st.OpampConfigTablesReady(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	out := []opampLayerView{}
	if ready {
		rows, err := c.st.ListOpampConfigLayers(ctx, false)
		if err != nil {
			writeErr(w, err)
			return
		}
		agents, err := c.agents(ctx)
		if err != nil {
			writeErr(w, err)
			return
		}
		who := opampActorFrom(auth.FromContext(ctx))
		for _, l := range rows {
			if l.Revision == 0 && l.PendingJSON == "" {
				continue // ilk yayını reddedilmiş katman
			}
			v, err := toOpampLayerView(l, agents, who)
			if err != nil {
				writeErr(w, err)
				return
			}
			out = append(out, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"layers": out, "ready": ready})
}

type opampRevisionView struct {
	Revision   uint32 `json:"revision"`
	Action     string `json:"action"`
	SourceRev  uint32 `json:"sourceRev,omitempty"`
	Author     string `json:"author"`
	ApprovedBy string `json:"approvedBy,omitempty"`
	Comment    string `json:"comment,omitempty"`
	CreatedAt  int64  `json:"createdAt"` // unix ms
	Current    bool   `json:"current"`
	NeverLive  bool   `json:"neverLive,omitempty"` // yazım yarıda kaldı, hiç yayına girmedi
	Body       string `json:"body"`
}

func (s *Server) getOpampConfig(w http.ResponseWriter, r *http.Request) {
	c, ctx := s.opampConfig(), r.Context()
	if ready, err := c.st.OpampConfigTablesReady(ctx); err != nil {
		writeErr(w, err)
		return
	} else if !ready {
		writeJSONError(w, http.StatusServiceUnavailable, "konfig tabloları henüz hazır değil")
		return
	}
	row, ok, err := c.st.GetOpampConfigLayer(ctx, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if !ok {
		writeJSONError(w, http.StatusNotFound, "katman bulunamadı")
		return
	}
	out, err := c.layerDetail(ctx, row, opampActorFrom(auth.FromContext(ctx)))
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}

// layerDetail — katman + revizyonlar (gövdeleriyle) + form için ayrıştırılmış niyet.
func (c opampConfigSvc) layerDetail(ctx context.Context, row chstore.OpampConfigLayer, who opampActor) (map[string]any, error) {
	revs, err := c.st.ListOpampConfigRevisions(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	agents, err := c.agents(ctx)
	if err != nil {
		return nil, err
	}
	pend := parseOpampPending(row.PendingJSON)
	var hashes []string
	for _, rv := range revs {
		hashes = append(hashes, rv.BodyHash)
	}
	if pend != nil {
		hashes = append(hashes, pend.BodyHash)
	}
	bodies, err := c.st.LoadOpampBlobs(ctx, hashes)
	if err != nil {
		return nil, err
	}
	view, err := toOpampLayerView(row, agents, who)
	if err != nil {
		return nil, err
	}
	if pend != nil {
		view.Pending.Body = bodies[pend.BodyHash]
	}
	out := make([]opampRevisionView, 0, len(revs))
	never := opampsrv.NeverLive(revs, row.Revision)
	for _, rv := range revs {
		if rv.Action == opampsrv.RevisionAborted {
			continue // işaret satırı; asıl revizyon ayrıca listede
		}
		out = append(out, opampRevisionView{Revision: rv.Revision, Action: rv.Action, SourceRev: rv.SourceRev, Author: rv.Author,
			ApprovedBy: rv.ApprovedBy, Comment: rv.Comment, CreatedAt: unixMs(rv.CreatedAt), Current: rv.Revision == row.Revision, NeverLive: never[rv.Revision], Body: bodies[rv.BodyHash]})
	}
	var intent *opamp.Intent
	if in, err := opamp.ParseIntent([]byte(bodies[row.BodyHash])); err == nil && row.Active {
		intent = &in
	}
	return map[string]any{"layer": view, "revisions": out, "intent": intent}, nil
}

// opampConfigBody — form (oluşturma, yeni revizyon ve önizleme).
type opampConfigBody struct {
	Scope    string       `json:"scope"`
	Name     string       `json:"name"`
	Env      string       `json:"env"`
	Fleet    string       `json:"fleet"`
	UID      string       `json:"uid"`
	Intent   opamp.Intent `json:"intent"`
	Comment  string       `json:"comment"`
	Expected uint32       `json:"expectedRevision"`
	Remove   bool         `json:"remove"`
}

func (b opampConfigBody) layer() (opamp.Layer, error) {
	if b.Scope == string(opamp.ScopeHost) {
		return opamp.Layer{}, opampErr(http.StatusBadRequest, "host katmanı ajan çekmecesinden açılır")
	}
	l, err := opamp.NewLayer(opamp.LayerScope(b.Scope), b.Name, opamp.Selector{Env: b.Env, Fleet: b.Fleet})
	if err != nil {
		return l, opampErr(http.StatusBadRequest, err.Error())
	}
	return l, nil
}

func renderOpampIntent(in opamp.Intent) ([]byte, error) {
	body, err := opamp.RenderIntent(in)
	if err != nil {
		return nil, opampErr(http.StatusBadRequest, "niyet geçersiz: "+err.Error())
	}
	return body, nil
}

func (s *Server) previewOpampConfig(w http.ResponseWriter, r *http.Request) {
	var b opampConfigBody
	if !decodeOpampBody(w, r, &b) {
		return
	}
	// Var olan katmanın seçicisi istemciden değil UID ile gelir; önizleme salt
	// okunur olduğu için host kapsamı da burada kabul edilir.
	l, err := opamp.NewLayer(opamp.LayerScope(b.Scope), b.Name, opamp.Selector{Env: b.Env, Fleet: b.Fleet, UID: b.UID})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body []byte
	if !b.Remove {
		if body, err = renderOpampIntent(b.Intent); err != nil {
			writeOpampErr(w, err)
			return
		}
	}
	agents, err := s.opampConfig().agents(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"impact": opampLayerImpact(agents, l.Selector), "body": string(body), "fileKey": l.FileKey})
}

// finishOpampWrite — ortak son: denetim satırı + ajan çekmecesi cache'i + yanıt.
func (s *Server) finishOpampWrite(w http.ResponseWriter, r *http.Request, res opampResult, err error) {
	if err != nil {
		writeOpampErr(w, err)
		return
	}
	action := "opamp.config.publish"
	switch {
	case res.Status == "pending":
		action = "opamp.config.request"
	case res.Status == "rejected":
		action = "opamp.config.reject"
	case res.pending.Action == opampActionRollback:
		action = "opamp.config.rollback"
	}
	d, _ := json.Marshal(map[string]any{"change": res.pending.Action, "revision": res.Revision, "source_rev": res.pending.SourceRev,
		"body_hash": res.hash, "requested_by": res.pending.Author, "affected": res.Affected, "comment": res.pending.Comment, "notified": res.Notified})
	s.audit(r, action, "opamp_config", res.LayerID, string(d))
	s.cacheInvalidatePrefix(r.Context(), "opamp:agent:")
	writeJSON(w, res)
}

func (s *Server) createOpampConfig(w http.ResponseWriter, r *http.Request) {
	var b opampConfigBody
	if !decodeOpampBody(w, r, &b) {
		return
	}
	l, err := b.layer()
	if err != nil {
		writeOpampErr(w, err)
		return
	}
	body, err := renderOpampIntent(b.Intent)
	if err != nil {
		writeOpampErr(w, err)
		return
	}
	res, err := s.opampConfig().submit(r.Context(), opampActorFrom(auth.FromContext(r.Context())),
		opampSubmit{Layer: l, Create: true, Action: opampActionPublish, Body: body, Comment: b.Comment})
	s.finishOpampWrite(w, r, res, err)
}

func (s *Server) reviseOpampConfig(w http.ResponseWriter, r *http.Request) {
	var b opampConfigBody
	if !decodeOpampBody(w, r, &b) {
		return
	}
	in := opampSubmit{Layer: opamp.Layer{ID: r.PathValue("id")}, Expected: b.Expected, Action: opampActionRemove, Comment: b.Comment}
	if !b.Remove {
		body, err := renderOpampIntent(b.Intent)
		if err != nil {
			writeOpampErr(w, err)
			return
		}
		in.Action, in.Body = opampActionPublish, body
	}
	res, err := s.opampConfig().submit(r.Context(), opampActorFrom(auth.FromContext(r.Context())), in)
	s.finishOpampWrite(w, r, res, err)
}

func (s *Server) rollbackOpampConfig(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Expected uint32 `json:"expectedRevision"`
		To       uint32 `json:"toRevision"`
		Comment  string `json:"comment"`
	}
	if !decodeOpampBody(w, r, &b) {
		return
	}
	res, err := s.opampConfig().submit(r.Context(), opampActorFrom(auth.FromContext(r.Context())), opampSubmit{
		Layer: opamp.Layer{ID: r.PathValue("id")}, Expected: b.Expected, Action: opampActionRollback, ToRev: b.To, Comment: b.Comment})
	s.finishOpampWrite(w, r, res, err)
}

// reviewOpampConfig — ikinci yöneticiye tam içerik + ona bağlı kısa ömürlü jeton.
func (s *Server) reviewOpampConfig(w http.ResponseWriter, r *http.Request) {
	c, ctx := s.opampConfig(), r.Context()
	who := opampActorFrom(auth.FromContext(ctx))
	row, p, err := c.pendingFor(ctx, r.PathValue("id"), who)
	if err != nil {
		writeOpampErr(w, err)
		return
	}
	tok, cl, err := s.auth.SignApproval(opampApprovalClaims(row, p, who), time.Now(), opampApprovalTTL)
	if err != nil {
		writeErr(w, err)
		return
	}
	d, err := c.layerDetail(ctx, row, who)
	if err != nil {
		writeErr(w, err)
		return
	}
	d["token"], d["expiresAt"] = tok, cl.Exp*1000
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, d)
}

func (s *Server) approveOpampConfig(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	if !decodeOpampBody(w, r, &b) {
		return
	}
	cl, err := s.auth.VerifyApproval(b.Token, time.Now())
	if err != nil {
		writeJSONError(w, http.StatusConflict, "onay süresi doldu ya da geçersiz; değişikliği yeniden incele")
		return
	}
	res, err := s.opampConfig().approve(r.Context(), r.PathValue("id"), opampActorFrom(auth.FromContext(r.Context())), cl)
	s.finishOpampWrite(w, r, res, err)
}

func (s *Server) rejectOpampConfig(w http.ResponseWriter, r *http.Request) {
	res, err := s.opampConfig().reject(r.Context(), r.PathValue("id"))
	s.finishOpampWrite(w, r, res, err)
}

func (s *Server) switchOpampAgent(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Agent string `json:"agent"`
	}
	if !decodeOpampBody(w, r, &b) {
		return
	}
	uid, err := opamp.ParseInstanceUIDText(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz ajan kimliği")
		return
	}
	row, ok, err := s.store.LoadOpampAgent(r.Context(), uid.String())
	if err != nil {
		writeErr(w, err)
		return
	}
	if !ok {
		writeJSONError(w, http.StatusNotFound, "ajan bulunamadı")
		return
	}
	res, err := s.opampConfig().switchAgent(r.Context(), opampActorFrom(auth.FromContext(r.Context())), row, b.Agent)
	s.finishOpampWrite(w, r, res, err)
}

// opampAgentConfig — çekmece yanıtına eklenen konfig bölümü. Hata metni ajanın
// son config_status olayından (ajan satırı taşımaz). Okunamazsa bölüm düşer,
// çekmecenin kalanı yaşar.
func (s *Server) opampAgentConfig(ctx context.Context, row chstore.OpampAgentRow) *opampAgentConfigView {
	v, err := s.opampConfig().agentConfig(ctx, row)
	if err != nil {
		return nil
	}
	if v.State == string(opamp.ConfigStateRolledBack) {
		if e, ok, err := s.store.OpampLastConfigStatus(ctx, row.InstanceUID); err == nil && ok {
			var d struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal([]byte(e.DetailJSON), &d)
			v.Error = d.Error
		}
	}
	return &v
}
