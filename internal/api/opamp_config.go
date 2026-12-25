package api

// opamp_config.go — OpAMP dilim 2a (docs/agent/opamp-server-design.md K4, K6,
// S4): konfig katmanlarının yayın akışı. HTTP opamp_config_routes.go'da.
//
// Akış: niyet formu → sunucu kanonik YAML'ı yazar ve beyaz listeden geçirir
// (istemciden YAML kabul edilmez) → gövde → prod'a ulaşabilen katmanda ikinci
// admin'in onayı beklenir (katman satırında pending_json) → revizyon → katman
// satırı → pub/sub. Bekleyen değişiklik revizyon DEĞİLDİR: geçmiş yalnız
// yayınlananları tutar ve değişmez.
//
// Karar 6 AÇIK: yazılı öneri (b) uygulanır; kural tek yerde,
// opamp.NeedsSecondApproval.
//
// Eşzamanlılık: iki admin'in yazması süreç içi mutex + Redis SETNX ile
// sıralanır; ayrıca her yayın gördüğü revizyonu bildirir, eskiyse 409.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
	"github.com/cilcenk/coremetry/internal/opamp/opampsrv"
)

const (
	opampActionPublish  = "publish"
	opampActionRollback = "rollback"
	opampActionRemove   = "remove"

	// opampApprovalTool — onay jetonunun araç alanı; sohbet araçlarıyla
	// (chat_approval.go) çakışmaz, iki yönde de geçersizdir.
	opampApprovalTool = "opamp.config.publish"
	opampApprovalTTL  = 10 * time.Minute
	opampWriteLockTTL = 20 * time.Second
	opampCommentMax   = 500
)

// opampConfigStore — akışın depo yüzeyi (*chstore.Store karşılar; test sahte).
type opampConfigStore interface {
	opampsrv.ConfigStore
	GetOpampConfigLayer(ctx context.Context, id string) (chstore.OpampConfigLayer, bool, error)
	WriteOpampConfigLayer(ctx context.Context, l chstore.OpampConfigLayer) error
	InsertOpampConfigRevision(ctx context.Context, r chstore.OpampConfigRevision) error
	ListOpampConfigRevisions(ctx context.Context, layerID string) ([]chstore.OpampConfigRevision, error)
	InsertOpampBlobs(ctx context.Context, blobs []chstore.OpampConfigBlob) error
	ListOpampAgents(ctx context.Context, f chstore.OpampAgentFilter) ([]chstore.OpampAgentRow, bool, error)
}

// opampConfigError — istemciye dönen hata (durum kodu + Türkçe metin).
type opampConfigError struct {
	Code int
	Msg  string
}

func (e *opampConfigError) Error() string { return e.Msg }

func opampErr(code int, msg string) error { return &opampConfigError{Code: code, Msg: msg} }

// opampActor — yazan kişi. Token: cmk_ API token'ı.
type opampActor struct {
	ID    string
	Email string
	Token bool
}

func opampActorFrom(c *auth.Claims) opampActor {
	if c == nil {
		return opampActor{}
	}
	return opampActor{ID: c.UserID, Email: c.Email, Token: strings.HasPrefix(c.UserID, "token:")}
}

func (a opampActor) name() string {
	if a.Email != "" {
		return a.Email
	}
	return a.ID
}

// opampPending — ikinci onayı bekleyen değişiklik (katman satırında JSON).
type opampPending struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	BodyHash  string `json:"body_hash,omitempty"`
	SourceRev uint32 `json:"source_rev,omitempty"`
	BaseRev   uint32 `json:"base_rev"`
	Author    string `json:"author"`
	AuthorID  string `json:"author_id"`
	Comment   string `json:"comment,omitempty"`
	At        int64  `json:"at"` // unix ms
}

func parseOpampPending(s string) *opampPending {
	if s == "" {
		return nil
	}
	var p opampPending
	if json.Unmarshal([]byte(s), &p) != nil || p.ID == "" {
		return nil
	}
	return &p
}

// sameAs — aynı kişi: kimlik ya da e-posta (bir kişi iki yoldan giriş yapabilir).
func (p opampPending) sameAs(a opampActor) bool {
	return p.AuthorID == a.ID || (a.Email != "" && strings.EqualFold(p.Author, a.Email))
}

// opampImpact — "N ajan etkilenecek" (yönetilebilir, unutulmamış ajanlar).
type opampImpact struct {
	Affected      int            `json:"affected"`
	Connected     int            `json:"connected"`
	ByEnv         map[string]int `json:"byEnv"`
	Hosts         []string       `json:"hosts"` // en çok 20
	NeedsApproval bool           `json:"needsApproval"`
}

func opampLayerImpact(rows []chstore.OpampAgentRow, sel opamp.Selector) opampImpact {
	im := opampImpact{ByEnv: map[string]int{}, Hosts: []string{}, NeedsApproval: opamp.NeedsSecondApproval(sel)}
	for _, r := range rows {
		if r.Forgotten || !opamp.ManagedAgent(r.AgentKind, r.Capabilities) ||
			!sel.Matches(opamp.Target{Env: r.Env, Fleet: r.Fleet, UID: r.InstanceUID}) {
			continue
		}
		im.Affected++
		im.ByEnv[r.Env]++
		if r.Connected {
			im.Connected++
		}
		im.Hosts = append(im.Hosts, r.HostName)
	}
	sort.Strings(im.Hosts)
	if len(im.Hosts) > 20 {
		im.Hosts = im.Hosts[:20]
	}
	return im
}

// opampSubmit — tek değişiklik isteği.
type opampSubmit struct {
	Layer    opamp.Layer // kapsam, ad, seçici, anahtar
	Create   bool        // yeni katman formu: yayındaki katmanın üstüne yazmaz
	Expected uint32      // istemcinin gördüğü revizyon
	Action   string
	Body     []byte // publish
	ToRev    uint32 // rollback
	Comment  string
}

// opampResult — yayın / istek sonucu.
type opampResult struct {
	LayerID  string `json:"layerId"`
	Status   string `json:"status"` // published | pending
	Revision uint32 `json:"revision"`
	Affected int    `json:"affected"`
	// Notified false → pod'lara anında haber verilemedi; uzlaştırma ≤ 60 sn'de yakalar.
	Notified bool `json:"notified"`

	pending opampPending
	hash    string
}

type opampConfigSvc struct {
	st    opampConfigStore
	cache cache.Cache
	db    string
	now   func() time.Time
}

// opampConfigMu — süreç içi yazma sırası (Redis'siz kurulumda tek koruma).
var opampConfigMu sync.Mutex

func (c opampConfigSvc) locked(ctx context.Context, fn func() (opampResult, error)) (opampResult, error) {
	opampConfigMu.Lock()
	defer opampConfigMu.Unlock()
	key := "opamp:" + c.db + ":config-write"
	ok, err := c.cache.SetNX(ctx, key, []byte("1"), opampWriteLockTTL)
	if err == nil && !ok {
		return opampResult{}, opampErr(http.StatusConflict, "başka bir konfig yazımı sürüyor, birkaç saniye sonra yeniden dene")
	}
	if err == nil {
		defer func() { _ = c.cache.Del(context.WithoutCancel(ctx), key) }()
	}
	// Redis hatasında yazma durmaz: kapatma (agent: off) Redis'e bağlı olmamalı.
	if ready, err := c.st.OpampConfigTablesReady(ctx); err != nil {
		return opampResult{}, err
	} else if !ready {
		return opampResult{}, opampErr(http.StatusServiceUnavailable, "konfig tabloları henüz hazır değil")
	}
	return fn()
}

func (c opampConfigSvc) agents(ctx context.Context) ([]chstore.OpampAgentRow, error) {
	rows, _, err := c.st.ListOpampAgents(ctx, chstore.OpampAgentFilter{Kind: opamp.WindowsAgentKind})
	return rows, err
}

func opampBodyHash(body []byte) string {
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:])
}

func opampSelector(row chstore.OpampConfigLayer) (opamp.Selector, error) {
	l, err := opampsrv.LayerFromRow(row, "")
	return l.Selector, err
}

// submit — değişikliği yayınlar ya da ikinci onaya bırakır.
func (c opampConfigSvc) submit(ctx context.Context, who opampActor, in opampSubmit) (opampResult, error) {
	in.Comment = strings.TrimSpace(in.Comment)
	if utf8.RuneCountInString(in.Comment) > opampCommentMax {
		return opampResult{}, opampErr(http.StatusBadRequest, "not en çok 500 karakter olabilir")
	}
	return c.locked(ctx, func() (opampResult, error) {
		row, ok, err := c.st.GetOpampConfigLayer(ctx, in.Layer.ID)
		if err != nil {
			return opampResult{}, err
		}
		if !ok {
			if row, err = c.newRow(in); err != nil {
				return opampResult{}, err
			}
		}
		switch {
		case row.PendingJSON != "":
			return opampResult{}, opampErr(http.StatusConflict, "bu katmanda onay bekleyen değişiklik var; önce onayla ya da geri çek")
		case in.Create && row.Active:
			return opampResult{}, opampErr(http.StatusConflict, "bu kapsam için yayında bir katman var; onu düzenle")
		case !in.Create && row.Revision != in.Expected:
			return opampResult{}, opampErr(http.StatusConflict, "katman bu arada değişti; yeniden aç")
		}
		if !row.Active && in.Action != opampActionRemove {
			if err := c.checkCollision(ctx, row); err != nil {
				return opampResult{}, err
			}
		}
		p := opampPending{ID: newID(8), Action: in.Action, BaseRev: row.Revision, Author: who.name(), AuthorID: who.ID,
			Comment: in.Comment, At: c.now().UnixMilli()}
		switch in.Action {
		case opampActionPublish:
			if _, err := opamp.ParseIntent(in.Body); err != nil {
				return opampResult{}, opampErr(http.StatusBadRequest, "niyet geçersiz: "+err.Error())
			}
			p.BodyHash = opampBodyHash(in.Body)
			if err := c.st.InsertOpampBlobs(ctx, []chstore.OpampConfigBlob{{Hash: p.BodyHash, ContentType: opamp.IntentContentType, Body: string(in.Body)}}); err != nil {
				return opampResult{}, err
			}
		case opampActionRollback:
			src, err := c.revision(ctx, row.ID, in.ToRev)
			if err != nil {
				return opampResult{}, err
			}
			p.BodyHash, p.SourceRev = src.BodyHash, src.Revision
		case opampActionRemove:
			if !row.Active {
				return opampResult{}, opampErr(http.StatusConflict, "katman zaten yayında değil")
			}
		default:
			return opampResult{}, opampErr(http.StatusBadRequest, "bilinmeyen işlem")
		}
		if in.Action != opampActionRemove && row.Active && p.BodyHash == row.BodyHash {
			return opampResult{}, opampErr(http.StatusConflict, "değişiklik yok: gövde yayındakiyle aynı")
		}
		sel, err := opampSelector(row)
		if err != nil {
			return opampResult{}, err
		}
		if !opamp.NeedsSecondApproval(sel) {
			return c.commit(ctx, row, p, "")
		}
		if who.Token || who.ID == "" {
			return opampResult{}, opampErr(http.StatusForbidden, "üretime ulaşan yayın API token'ıyla istenemez; iki yönetici gerekir")
		}
		b, err := json.Marshal(p)
		if err != nil {
			return opampResult{}, err
		}
		row.PendingJSON = string(b)
		if err := c.st.WriteOpampConfigLayer(ctx, row); err != nil {
			return opampResult{}, err
		}
		n, err := c.affected(ctx, sel)
		return opampResult{LayerID: row.ID, Status: "pending", Revision: row.Revision, Affected: n, Notified: true, pending: p, hash: p.BodyHash}, err
	})
}

// newRow — ilk değişiklikte katman satırı.
func (c opampConfigSvc) newRow(in opampSubmit) (chstore.OpampConfigLayer, error) {
	if !in.Create {
		return chstore.OpampConfigLayer{}, opampErr(http.StatusNotFound, "katman bulunamadı")
	}
	sel, err := json.Marshal(in.Layer.Selector)
	if err != nil {
		return chstore.OpampConfigLayer{}, err
	}
	return chstore.OpampConfigLayer{ID: in.Layer.ID, Name: in.Layer.Name, Scope: string(in.Layer.Scope),
		SelectorJSON: string(sel), FileKey: in.Layer.FileKey, UpdatedAt: c.now()}, nil
}

// checkCollision — yayına girecek katman, aynı anahtarla aynı ajana giden
// başka bir katmanla (yayında ya da onay bekleyen) çakışıyorsa reddedilir:
// map'te biri ötekini sessizce ezerdi. Yeni katman, yeniden yayın ve geri
// alma aynı kapıdan geçer.
func (c opampConfigSvc) checkCollision(ctx context.Context, row chstore.OpampConfigLayer) error {
	l, err := opampsrv.LayerFromRow(row, "")
	if err != nil {
		return err
	}
	rows, err := c.st.ListOpampConfigLayers(ctx, false)
	if err != nil {
		return err
	}
	if len(rows) >= chstore.OpampLayerCap {
		return opampErr(http.StatusConflict, "katman tavanına ulaşıldı")
	}
	for _, r := range rows {
		if !r.Active && r.PendingJSON == "" {
			continue
		}
		o, err := opampsrv.LayerFromRow(r, "")
		if err != nil {
			return err
		}
		if l.Collides(o) {
			return opampErr(http.StatusConflict, "aynı ajanlara giden aynı adlı katman var: "+o.FileKey)
		}
	}
	return nil
}

func (c opampConfigSvc) revision(ctx context.Context, layerID string, rev uint32) (chstore.OpampConfigRevision, error) {
	revs, err := c.st.ListOpampConfigRevisions(ctx, layerID)
	if err != nil {
		return chstore.OpampConfigRevision{}, err
	}
	for _, r := range revs {
		if r.Revision == rev && r.BodyHash != "" {
			return r, nil
		}
	}
	return chstore.OpampConfigRevision{}, opampErr(http.StatusNotFound, "geri dönülecek revizyon bulunamadı")
}

func (c opampConfigSvc) affected(ctx context.Context, sel opamp.Selector) (int, error) {
	rows, err := c.agents(ctx)
	return opampLayerImpact(rows, sel).Affected, err
}

// commit — revizyon → katman satırı → bildirim. Çağıran yazma kilidini tutar.
func (c opampConfigSvc) commit(ctx context.Context, row chstore.OpampConfigLayer, p opampPending, approvedBy string) (opampResult, error) {
	revs, err := c.st.ListOpampConfigRevisions(ctx, row.ID)
	if err != nil {
		return opampResult{}, err
	}
	next := row.Revision + 1
	if len(revs) > 0 && revs[0].Revision >= next { // yarıda kalmış yazımın numarası yeniden kullanılmaz
		next = revs[0].Revision + 1
	}
	now := c.now()
	if err := c.st.InsertOpampConfigRevision(ctx, chstore.OpampConfigRevision{LayerID: row.ID, Revision: next, Action: p.Action,
		BodyHash: p.BodyHash, SourceRev: p.SourceRev, Author: p.Author, ApprovedBy: approvedBy, Comment: p.Comment, CreatedAt: now}); err != nil {
		return opampResult{}, err
	}
	row.Revision, row.BodyHash, row.Active, row.PendingJSON = next, p.BodyHash, p.Action != opampActionRemove, ""
	row.UpdatedBy, row.UpdatedAt = p.Author, now
	if err := c.st.WriteOpampConfigLayer(ctx, row); err != nil {
		return opampResult{}, err
	}
	res := opampResult{LayerID: row.ID, Status: "published", Revision: next, pending: p, hash: p.BodyHash}
	res.Notified = opampsrv.PublishConfig(ctx, c.cache, c.db, row.ID, next) == nil
	// Yayın tamam; sayım yalnız bilgi, hatası yayını başarısız göstermez.
	if sel, err := opampSelector(row); err == nil {
		res.Affected, _ = c.affected(ctx, sel)
	}
	return res, nil
}

// pendingFor — onaylanacak değişiklik; isteyen kendi değişikliğini onaylayamaz.
func (c opampConfigSvc) pendingFor(ctx context.Context, layerID string, who opampActor) (chstore.OpampConfigLayer, opampPending, error) {
	row, ok, err := c.st.GetOpampConfigLayer(ctx, layerID)
	if err != nil {
		return row, opampPending{}, err
	}
	p := parseOpampPending(row.PendingJSON)
	switch {
	case !ok || p == nil:
		return row, opampPending{}, opampErr(http.StatusNotFound, "onay bekleyen değişiklik yok")
	case who.Token || who.ID == "":
		return row, *p, opampErr(http.StatusForbidden, "onay API token'ıyla verilemez")
	case p.sameAs(who):
		return row, *p, opampErr(http.StatusForbidden, "değişikliği isteyen onaylayamaz; ikinci bir yönetici gerekir")
	}
	return row, *p, nil
}

// opampApprovalClaims — jeton onaylayanın GÖRDÜĞÜ içeriğe bağlanır: katman,
// bekleyen değişiklik, seçici ve onaylayan. Biri değişirse jeton geçmez.
func opampApprovalClaims(row chstore.OpampConfigLayer, p opampPending, who opampActor) auth.ApprovalClaims {
	h := sha256.Sum256([]byte(row.SelectorJSON + "\x00" + row.PendingJSON))
	return auth.ApprovalClaims{Exchange: "opamp:" + row.ID, Step: p.ID, Tool: opampApprovalTool,
		ArgsDigest: hex.EncodeToString(h[:]), User: who.ID}
}

func (c opampConfigSvc) approve(ctx context.Context, layerID string, who opampActor, cl auth.ApprovalClaims) (opampResult, error) {
	return c.locked(ctx, func() (opampResult, error) {
		row, p, err := c.pendingFor(ctx, layerID, who)
		if err != nil {
			return opampResult{}, err
		}
		want := opampApprovalClaims(row, p, who)
		if cl.Exchange != want.Exchange || cl.Step != want.Step || cl.Tool != want.Tool || cl.ArgsDigest != want.ArgsDigest || cl.User != want.User {
			return opampResult{}, opampErr(http.StatusConflict, "değişiklik bu arada farklılaştı; yeniden incele")
		}
		if p.BaseRev != row.Revision {
			return opampResult{}, opampErr(http.StatusConflict, "katman bu arada değişti; değişiklik geri çekilip yeniden istenmeli")
		}
		return c.commit(ctx, row, p, who.name())
	})
}

// reject — bekleyen değişikliği düşürür (ikinci yönetici reddeder ya da
// isteyen geri çeker). Yayındaki konfig değişmez.
func (c opampConfigSvc) reject(ctx context.Context, layerID string) (opampResult, error) {
	return c.locked(ctx, func() (opampResult, error) {
		row, ok, err := c.st.GetOpampConfigLayer(ctx, layerID)
		if err != nil {
			return opampResult{}, err
		}
		p := parseOpampPending(row.PendingJSON)
		if !ok || p == nil {
			return opampResult{}, opampErr(http.StatusNotFound, "onay bekleyen değişiklik yok")
		}
		row.PendingJSON = ""
		if err := c.st.WriteOpampConfigLayer(ctx, row); err != nil {
			return opampResult{}, err
		}
		return opampResult{LayerID: row.ID, Status: "rejected", Revision: row.Revision, Notified: true, pending: *p, hash: p.BodyHash}, nil
	})
}

// switchAgent — tek host'ta `agent: on|off`. Host katmanındaki diğer alanlar
// korunur; katman yoksa açılır. "on" açık yazılır: ortam kapalıyken tek host
// açılabilsin.
func (c opampConfigSvc) switchAgent(ctx context.Context, who opampActor, agent chstore.OpampAgentRow, to string) (opampResult, error) {
	if to != "on" && to != "off" {
		return opampResult{}, opampErr(http.StatusBadRequest, "agent on | off olmalı")
	}
	if !opamp.ManagedAgent(agent.AgentKind, agent.Capabilities) {
		return opampResult{}, opampErr(http.StatusConflict, "bu ajan uzaktan konfig kabul etmiyor")
	}
	l, err := opamp.NewLayer(opamp.ScopeHost, agent.HostName, opamp.Selector{Env: agent.Env, UID: agent.InstanceUID})
	if err != nil {
		return opampResult{}, opampErr(http.StatusBadRequest, err.Error())
	}
	row, ok, err := c.st.GetOpampConfigLayer(ctx, l.ID)
	if err != nil {
		return opampResult{}, err
	}
	in := opamp.Intent{}
	if ok && row.Active {
		bodies, err := c.st.LoadOpampBlobs(ctx, []string{row.BodyHash})
		if err != nil {
			return opampResult{}, err
		}
		if in, err = opamp.ParseIntent([]byte(bodies[row.BodyHash])); err != nil {
			return opampResult{}, opampErr(http.StatusConflict, "host katmanı okunamadı: "+err.Error())
		}
	}
	in.Agent = to
	body, err := opamp.RenderIntent(in)
	if err != nil {
		return opampResult{}, err
	}
	comment := "Ajan açıldı"
	if to == "off" {
		comment = "Ajan kapatıldı"
	}
	return c.submit(ctx, who, opampSubmit{Layer: l, Create: !ok || !row.Active, Expected: row.Revision,
		Action: opampActionPublish, Body: body, Comment: comment})
}

// opampAgentConfigView — çekmecedeki konfig bölümü.
type opampAgentConfigView struct {
	Managed     bool                  `json:"managed"`
	State       string                `json:"state"`
	WantHash    string                `json:"wantHash,omitempty"`
	AgentSwitch string                `json:"agentSwitch,omitempty"` // katmanlardan çözülen on | off
	Layers      []opampAgentLayerView `json:"layers"`
	HostPending bool                  `json:"hostPending"` // host katmanında onay bekleyen değişiklik
	Error       string                `json:"error,omitempty"`
}

type opampAgentLayerView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	FileKey  string `json:"fileKey"`
	Revision uint32 `json:"revision"`
}

// agentConfig — ajana şu an uygulanan katmanlar ve istenen / uygulanan durumu.
// Çözüm opampsrv ile aynı saf fonksiyondan (opamp.DesiredConfig).
func (c opampConfigSvc) agentConfig(ctx context.Context, a chstore.OpampAgentRow) (opampAgentConfigView, error) {
	v := opampAgentConfigView{Managed: opamp.ManagedAgent(a.AgentKind, a.Capabilities), State: string(opamp.ConfigStateNone), Layers: []opampAgentLayerView{}}
	if !v.Managed {
		return v, nil
	}
	if ready, err := c.st.OpampConfigTablesReady(ctx); err != nil || !ready {
		return v, err
	}
	rows, err := c.st.ListOpampConfigLayers(ctx, false)
	if err != nil {
		return v, err
	}
	target := opamp.Target{Env: a.Env, Fleet: a.Fleet, UID: a.InstanceUID}
	var hit []chstore.OpampConfigLayer
	for _, r := range rows { // file_key sırasında
		sel, err := opampSelector(r)
		if err != nil || !sel.Matches(target) {
			continue
		}
		if r.Scope == string(opamp.ScopeHost) && r.PendingJSON != "" {
			v.HostPending = true
		}
		if r.Active {
			hit = append(hit, r)
			v.Layers = append(v.Layers, opampAgentLayerView{ID: r.ID, Name: r.Name, Scope: r.Scope, FileKey: r.FileKey, Revision: r.Revision})
		}
	}
	layers, err := opampsrv.ActiveLayers(ctx, c.st, hit)
	if err != nil {
		return v, err
	}
	_, v.WantHash = opamp.DesiredConfig(layers, target, a.DesiredHash != "" || a.AppliedHash != "")
	v.AgentSwitch = "on"
	for _, l := range layers {
		if in, err := opamp.ParseIntent([]byte(l.Body)); err == nil && in.Agent != "" {
			v.AgentSwitch = in.Agent
		}
	}
	v.State = string(opamp.DeriveConfigState(v.WantHash, opamp.HealthInput{Now: c.now(), ConfigStatus: opamp.ConfigStatus(a.ConfigStatus),
		ConfigStatusSince: a.ConfigStatusAt, DesiredHash: a.DesiredHash, AppliedHash: a.AppliedHash}))
	return v, nil
}

// opampErrStatus — hata → (kod, metin); beklenmeyen hata için ok=false.
func opampErrStatus(err error) (int, string, bool) {
	var e *opampConfigError
	if errors.As(err, &e) {
		return e.Code, e.Msg, true
	}
	return 0, "", false
}
