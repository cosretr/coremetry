package api

// opamp_routes.go — OpAMP dilim 1d (docs/agent/opamp-server-design.md K8, K9):
// Settings → Agents okuma yüzeyi ve cma_ kayıt token'ları.
//
// api.go BÜYÜMEYECEK kuralı (TestApiGoDoesNotGrow): rotalar bu dosyada,
// kayıt init()'te registerRoutesExtra ile.
//
//	GET    /api/opamp/agents                   viewer  (serveCached 10 sn)
//	GET    /api/opamp/agents/{id}              viewer  (serveCached 10 sn)
//	GET    /api/admin/opamp/tokens             admin
//	POST   /api/admin/opamp/tokens             admin   (düz token YALNIZ bu yanıtta)
//	DELETE /api/admin/opamp/tokens/{id}        admin   (tombstone + PublishRevoke)
//
// Okuma kapısız: viewer envanteri GÖRMELİ (invariant 7). Sağlık süzgeci SQL'de
// değil burada: S5 önceliği opamp.DeriveHealth'te tek yerde durur; tablo
// düşük hacimli olduğu için süzgeçten geçen satırlar tavanlı (20k) çekilir,
// sağlık türetilir, sayfalanır. Neden SQL CASE DEĞİL: kuralın ikinci kopyası
// sapar (applying penceresi, rollback). Token listesi cache'lenmez: admin
// yazması anında görünmeli ve liste küçük.
//
// entity_id bu dilimde DOLDURULMAZ: K8s satırı için k8s.cluster.name → kayıtlı
// cluster kimliği same_as çözümü, Windows satırı için host:<ad>'ın 24 sa terfi
// kanıtı ister; ikisi de ajan başına G/Ç ve ad eşleştirmesi yasak (K8).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
	"github.com/cilcenk/coremetry/internal/opamp/opampsrv"
	"github.com/open-telemetry/opamp-go/protobufs"
)

func init() { registerRoutesExtra("opamp", (*Server).registerOpampRoutes) }

func (s *Server) registerOpampRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/opamp/agents", s.listOpampAgents)
	mux.HandleFunc("GET /api/opamp/agents/{id}", s.getOpampAgent)
	mux.HandleFunc("GET /api/admin/opamp/tokens", auth.RequireRole(auth.RoleAdmin, s.listOpampTokens))
	mux.HandleFunc("POST /api/admin/opamp/tokens", auth.RequireRole(auth.RoleAdmin, s.createOpampToken))
	mux.HandleFunc("DELETE /api/admin/opamp/tokens/{id}", auth.RequireRole(auth.RoleAdmin, s.revokeOpampToken))
}

const opampAgentsTTL = 10 * time.Second

// opampHealthStates — süzgeçte kabul edilen değerler (S5).
var opampHealthStates = map[string]bool{
	string(opamp.HealthOffline): true, string(opamp.HealthConfigError): true, string(opamp.HealthUnhealthy): true, string(opamp.HealthNoData): true,
	string(opamp.HealthApplying): true, string(opamp.HealthHealthy): true, string(opamp.HealthUnknown): true,
}

// opampListParams — clamp'lenmiş liste girdileri; anahtar bunların TAMAMINI taşır.
type opampListParams struct {
	Filter        chstore.OpampAgentFilter
	Health        string
	Offset, Limit int
}

func parseOpampListParams(r *http.Request) opampListParams {
	q := r.URL.Query()
	p := opampListParams{
		Filter: chstore.OpampAgentFilter{
			Env:              strings.TrimSpace(q.Get("env")),
			Kind:             strings.TrimSpace(q.Get("kind")),
			Connected:        q.Get("connected"),
			Search:           strings.TrimSpace(q.Get("q")),
			TokenID:          strings.TrimSpace(q.Get("token")),
			IncludeForgotten: q.Get("forgotten") == "1",
		},
		Health: q.Get("health"),
		Offset: parseInt(q.Get("offset"), 0),
		Limit:  parseInt(q.Get("limit"), 50),
	}
	if !opamp.AgentKinds[p.Filter.Kind] {
		p.Filter.Kind = ""
	}
	if p.Filter.Connected != "1" && p.Filter.Connected != "0" {
		p.Filter.Connected = ""
	}
	if !opampHealthStates[p.Health] {
		p.Health = ""
	}
	if len(p.Filter.Env) > 128 {
		p.Filter.Env = p.Filter.Env[:128]
	}
	if len(p.Filter.TokenID) > 64 {
		p.Filter.TokenID = p.Filter.TokenID[:64]
	}
	if len(p.Filter.Search) > 128 {
		p.Filter.Search = p.Filter.Search[:128]
	}
	if p.Limit <= 0 || p.Limit > 200 {
		p.Limit = 50
	}
	if p.Offset < 0 || p.Offset > chstore.OpampAgentListCap {
		p.Offset = 0
	}
	return p
}

// opampAgentsKey — SAF; opamp_routes_test.go pinler. Serbest metinler ayrı
// ayrı FNV'lenir (fnvStr ayraçlı).
func opampAgentsKey(p opampListParams) string {
	f := p.Filter
	return "opamp:agents:" + fnvStr(f.Env, f.Kind, f.Connected, f.Search, f.TokenID, fmt.Sprint(f.IncludeForgotten),
		p.Health, fmt.Sprint(p.Offset), fmt.Sprint(p.Limit), opampListener())
}

// OpAMP dinleyici durumu (ajan listesi yanıtının "listener" alanı). Fikstür
// bulgusu: all modunda COREMETRY_OPAMP_ENABLED yokken dinleyici hiç açılmaz
// (main_opamp.go withOpAMPOptIn) ama Settings › Agents boş durumu ajanları
// :4320'ye yönlendiriyordu.
const (
	OpAMPListenerOn  = "on"  // bu süreç :4320'yi dinliyor (opamp rolü ya da all + opt-in)
	OpAMPListenerOff = "off" // all modunda opt-in yok: dinleyici kapalı
	// OpAMPListenerUnknown — dinleyici başka bir rolde olabilir (ayrık
	// kurulum: api pod'u opamp pod'unu göremez); ayarlanmamış da budur.
	OpAMPListenerUnknown = "unknown"
)

var opampListenerState atomic.Pointer[string]

// SetOpAMPListener — main.go: süreç modundan dinleyici durumu (bir kez).
func (s *Server) SetOpAMPListener(state string) {
	switch state {
	case OpAMPListenerOn, OpAMPListenerOff, OpAMPListenerUnknown:
	default:
		state = OpAMPListenerUnknown
	}
	opampListenerState.Store(&state)
}

func opampListener() string {
	if p := opampListenerState.Load(); p != nil {
		return *p
	}
	return OpAMPListenerUnknown
}

// opampAgentHealth — satır → S5 durumu.
func opampAgentHealth(r chstore.OpampAgentRow, now time.Time) opamp.HealthState {
	var healthy *bool
	if r.Health >= 0 {
		h := r.Health == 1
		healthy = &h
	}
	return opamp.DeriveHealth(opamp.HealthInput{
		Connected:         r.Connected,
		LastSeen:          r.LastSeen,
		Now:               now,
		ReportsHealth:     r.Capabilities&uint64(protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth) != 0,
		Healthy:           healthy,
		LastError:         r.LastError,
		ConfigStatus:      opamp.ConfigStatus(r.ConfigStatus),
		ConfigStatusSince: r.ConfigStatusAt,
		DesiredHash:       r.DesiredHash,
		AppliedHash:       r.AppliedHash,
	})
}

// opampAgentItem — liste satırı (FE lib/types.ts OpampAgent aynası).
type opampAgentItem struct {
	UID           string `json:"uid"`
	Host          string `json:"host"`
	Kind          string `json:"kind"`
	Env           string `json:"env"`
	Fleet         string `json:"fleet,omitempty"`
	ServiceName   string `json:"serviceName"`
	Version       string `json:"version"`
	Health        string `json:"health"`
	Delivery      string `json:"delivery,omitempty"` // opamp.DeliveryState
	Connected     bool   `json:"connected"`
	Forgotten     bool   `json:"forgotten,omitempty"`
	IssueCount    int    `json:"issueCount"`
	ConfigStatus  string `json:"configStatus,omitempty"`
	EffectiveHash string `json:"effectiveHash,omitempty"`
	K8sCluster    string `json:"k8sCluster,omitempty"`
	K8sNamespace  string `json:"k8sNamespace,omitempty"`
	K8sPod        string `json:"k8sPod,omitempty"`
	Pod           string `json:"pod,omitempty"`
	Transport     string `json:"transport,omitempty"`
	FirstSeen     int64  `json:"firstSeen"` // unix ms
	LastSeen      int64  `json:"lastSeen"`  // unix ms
}

func toOpampAgentItem(r chstore.OpampAgentRow, h opamp.HealthState) opampAgentItem {
	host := r.HostName
	if r.K8sPod != "" {
		host = r.K8sPod
	}
	return opampAgentItem{
		UID: r.InstanceUID, Host: host, Kind: r.AgentKind, Env: r.Env, Fleet: r.Fleet,
		ServiceName: r.ServiceName, Version: r.ServiceVersion, Health: string(h),
		Connected: r.Connected, Forgotten: r.Forgotten, ConfigStatus: r.ConfigStatus,
		EffectiveHash: r.EffectiveHash, K8sCluster: r.K8sCluster, K8sNamespace: r.K8sNamespace,
		K8sPod: r.K8sPod, Pod: r.Pod, Transport: r.Transport,
		FirstSeen: unixMs(r.FirstSeen), LastSeen: unixMs(r.LastSeen),
	}
}

func unixMs(t time.Time) int64 {
	if t.Unix() <= 0 {
		return 0
	}
	return t.UnixMilli()
}

// pageOpampAgents — SAF: sağlık say + süz + sırala + sayfala.
// Sıra: ad (host / pod), sonra UID — sayfalar arası kararlı.
func pageOpampAgents(rows []chstore.OpampAgentRow, p opampListParams, now time.Time) (page []opampAgentItem, total int, counts map[string]int) {
	counts = map[string]int{}
	var hit []opampAgentItem
	for _, r := range rows {
		h := opampAgentHealth(r, now)
		counts[string(h)]++
		if p.Health != "" && string(h) != p.Health {
			continue
		}
		hit = append(hit, toOpampAgentItem(r, h))
	}
	sort.Slice(hit, func(i, j int) bool {
		if hit[i].Host != hit[j].Host {
			return hit[i].Host < hit[j].Host
		}
		return hit[i].UID < hit[j].UID
	})
	total = len(hit)
	if p.Offset >= total {
		return []opampAgentItem{}, total, counts
	}
	end := p.Offset + p.Limit
	if end > total {
		end = total
	}
	return hit[p.Offset:end], total, counts
}

func (s *Server) listOpampAgents(w http.ResponseWriter, r *http.Request) {
	p := parseOpampListParams(r)
	s.serveCached(w, r, opampAgentsKey(p), opampAgentsTTL, func(ctx context.Context) (any, error) {
		ready, err := s.store.OpampTablesReady(ctx)
		if err != nil {
			return nil, err
		}
		if !ready {
			return map[string]any{"items": []opampAgentItem{}, "total": 0, "counts": map[string]int{}, "ready": false, "listener": opampListener()}, nil
		}
		rows, capped, err := s.store.ListOpampAgents(ctx, p.Filter)
		if err != nil {
			return nil, err
		}
		page, total, counts := pageOpampAgents(rows, p, time.Now())
		// Issue sayımı yalnız sayfanın satırları için (description_json liste
		// okumasında taşınmaz).
		uids := make([]string, len(page))
		for i, it := range page {
			uids[i] = it.UID
		}
		full, err := s.store.LoadOpampAgents(ctx, uids)
		if err != nil {
			return nil, err
		}
		for i := range page {
			if fr, ok := full[page[i].UID]; ok {
				page[i].IssueCount = len(opamp.StoredIssues(fr.InstanceUID, fr.DescriptionJSON))
				page[i].Delivery = string(opamp.ParseDelivery(fr.HealthJSON).State)
			}
		}
		return map[string]any{"items": page, "total": total, "counts": counts, "capped": capped, "ready": true, "listener": opampListener()}, nil
	})
}

// opampIssueView — çekmecedeki issue (JSON).
type opampIssueView struct {
	Code     string `json:"code"`
	Key      string `json:"key"`
	Blocking bool   `json:"blocking"`
}

type opampEventView struct {
	Time   int64           `json:"time"` // unix ms
	Kind   string          `json:"kind"`
	Pod    string          `json:"pod,omitempty"`
	Detail json.RawMessage `json:"detail,omitempty"`
}

func (s *Server) getOpampAgent(w http.ResponseWriter, r *http.Request) {
	uid, err := opamp.ParseInstanceUIDText(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz ajan kimliği")
		return
	}
	id := uid.String()
	s.serveCached(w, r, "opamp:agent:"+fnvStr(id), opampAgentsTTL, func(ctx context.Context) (any, error) {
		ready, err := s.store.OpampTablesReady(ctx)
		if err != nil {
			return nil, err
		}
		if !ready {
			return map[string]any{"found": false, "ready": false}, nil
		}
		row, ok, err := s.store.LoadOpampAgent(ctx, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			return map[string]any{"found": false, "ready": true}, nil
		}
		evs, err := s.store.OpampAgentEvents(ctx, id, 50)
		if err != nil {
			return nil, err
		}
		d := buildOpampAgentDetail(row, evs, time.Now())
		d["config"] = s.opampAgentConfig(ctx, row)
		return d, nil
	})
}

// buildOpampAgentDetail — SAF (test pinler).
func buildOpampAgentDetail(row chstore.OpampAgentRow, evs []chstore.OpampAgentEvent, now time.Time) map[string]any {
	h := opampAgentHealth(row, now)
	item := toOpampAgentItem(row, h)
	issues := []opampIssueView{}
	for _, is := range opamp.StoredIssues(row.InstanceUID, row.DescriptionJSON) {
		issues = append(issues, opampIssueView{Code: is.Code, Key: is.Key, Blocking: is.Blocking})
	}
	item.IssueCount = len(issues)
	del := opamp.ParseDelivery(row.HealthJSON)
	item.Delivery = string(del.State)
	var desc struct {
		Identifying    map[string]string `json:"identifying"`
		NonIdentifying map[string]string `json:"non_identifying"`
	}
	_ = json.Unmarshal([]byte(row.DescriptionJSON), &desc)
	events := make([]opampEventView, 0, len(evs))
	for _, e := range evs {
		ev := opampEventView{Time: e.Time.UnixMilli(), Kind: e.Kind, Pod: e.Pod}
		if json.Valid([]byte(e.DetailJSON)) {
			ev.Detail = json.RawMessage(e.DetailJSON)
		}
		events = append(events, ev)
	}
	var healthJSON json.RawMessage
	if json.Valid([]byte(row.HealthJSON)) {
		healthJSON = json.RawMessage(row.HealthJSON)
	}
	return map[string]any{
		"found":          true,
		"ready":          true,
		"agent":          item,
		"identifying":    desc.Identifying,
		"nonIdentifying": desc.NonIdentifying,
		"issues":         issues,
		"lastError":      row.LastError,
		"deliveryError":  del.Error,
		"deliverySince":  del.Since,
		"healthDetail":   healthJSON,
		"hostId":         row.HostID,
		"tokenId":        row.TokenID,
		"capabilities":   row.Capabilities,
		"desiredHash":    row.DesiredHash,
		"appliedHash":    row.AppliedHash,
		"events":         events,
	}
}

// ─── token'lar ───

// opampTokenView — liste/oluşturma yanıtı; hash ve sırrın hiçbir parçası yok
// (prefix yalnız tanıma içindir, api_tokens emsali).
type opampTokenView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	ScopeEnv   string `json:"scopeEnv"`
	ScopeFleet string `json:"scopeFleet,omitempty"`
	CreatedBy  string `json:"createdBy"`
	CreatedAt  int64  `json:"createdAt"`           // unix ms
	ExpiresAt  int64  `json:"expiresAt,omitempty"` // unix ms, 0 = süresiz
	Revoked    bool   `json:"revoked"`
}

func toOpampTokenView(t chstore.OpampTokenRecord) opampTokenView {
	return opampTokenView{
		ID: t.ID, Name: t.Name, Prefix: t.Prefix, ScopeEnv: t.ScopeEnv, ScopeFleet: t.ScopeFleet,
		CreatedBy: t.CreatedBy, CreatedAt: unixMs(t.CreatedAt), ExpiresAt: unixMs(t.ExpiresAt), Revoked: t.Revoked,
	}
}

func (s *Server) listOpampTokens(w http.ResponseWriter, r *http.Request) {
	ready, err := s.store.OpampTablesReady(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	out := []opampTokenView{}
	if ready {
		toks, err := s.store.ListOpampTokens(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		for _, t := range toks {
			if opamp.PackageToken(t.ID) { // Kurulum sekmesinde
				continue
			}
			out = append(out, toOpampTokenView(t))
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"tokens": out, "ready": ready})
}

var opampFleetRe = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)

// opampTokenCreate — POST gövdesi.
type opampTokenCreate struct {
	Name        string `json:"name"`
	ScopeEnv    string `json:"scopeEnv"`
	ScopeFleet  string `json:"scopeFleet"`
	ExpiresDays int    `json:"expiresDays"` // 0 = süresiz
}

// validateOpampTokenCreate — SAF: normalize + doğrula.
func validateOpampTokenCreate(b opampTokenCreate) (opampTokenCreate, error) {
	b.Name = strings.TrimSpace(b.Name)
	b.ScopeEnv = strings.TrimSpace(b.ScopeEnv)
	b.ScopeFleet = strings.TrimSpace(b.ScopeFleet)
	switch {
	case b.Name == "" || len(b.Name) > 128:
		return b, errors.New("ad zorunlu (en çok 128 karakter)")
	case b.ScopeEnv == "" || len(b.ScopeEnv) > 128:
		return b, errors.New("ortam kapsamı zorunlu")
	case b.ScopeFleet != "" && !opampFleetRe.MatchString(b.ScopeFleet):
		return b, errors.New("fleet [a-z0-9-]{1,63} olmalı")
	case b.ExpiresDays < 0 || b.ExpiresDays > 3650:
		return b, errors.New("süre 0-3650 gün olmalı")
	}
	return b, nil
}

func (s *Server) createOpampToken(w http.ResponseWriter, r *http.Request) {
	var body opampTokenCreate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde")
		return
	}
	body, err := validateOpampTokenCreate(body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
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
	createdBy := ""
	if c := auth.FromContext(r.Context()); c != nil {
		createdBy = c.Email
	}
	now := time.Now()
	rec := chstore.OpampTokenRecord{
		ID: newID(12), Name: body.Name, Prefix: plain[:len(opamp.AgentTokenPrefix)+8],
		TokenHash: chstore.HashAgentToken(plain), ScopeEnv: body.ScopeEnv, ScopeFleet: body.ScopeFleet,
		CreatedBy: createdBy, CreatedAt: now,
	}
	if body.ExpiresDays > 0 {
		rec.ExpiresAt = now.Add(time.Duration(body.ExpiresDays) * 24 * time.Hour)
	}
	if err := s.store.WriteOpampToken(r.Context(), rec); err != nil {
		writeErr(w, err)
		return
	}
	// Yeni token hemen geçerli olsun (pod'lar 30 sn'lik tik'i beklemesin);
	// yayın başarısızsa tik yine yakalar.
	_ = opampsrv.PublishTokens(r.Context(), s.cache, s.store.DatabaseName())
	s.audit(r, "opamp.token.create", "opamp_token", rec.ID,
		fmt.Sprintf(`{"name":%q,"scope_env":%q,"scope_fleet":%q,"expires_days":%d}`,
			rec.Name, rec.ScopeEnv, rec.ScopeFleet, body.ExpiresDays))
	// Düz token YALNIZ burada döner; no-store — ara katman saklamasın.
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"token": plain, "record": toOpampTokenView(rec)})
}

func (s *Server) revokeOpampToken(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 64 {
		writeJSONError(w, http.StatusBadRequest, "id zorunlu")
		return
	}
	rec, err := s.store.RevokeOpampToken(r.Context(), id)
	if errors.Is(err, chstore.ErrOpampTokenNotFound) {
		writeJSONError(w, http.StatusNotFound, "token bulunamadı")
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	// Tombstone CH'de; şimdi bağlı ajanları düşür (her pod doğrulayıcısını
	// tazeler ve bu token'ın bağlantılarını kapatır, ~1 sn).
	// Yayın başarısızsa iptal yine geçerli (tombstone yazıldı); pod'lar 30
	// sn'lik tazeleme tik'inde bağlantıları düşürür. Yanıt bunu söyler.
	published := opampsrv.PublishRevoke(r.Context(), s.cache, s.store.DatabaseName(), rec.ID) == nil
	s.audit(r, "opamp.token.revoke", "opamp_token", rec.ID, fmt.Sprintf(`{"published":%t}`, published))
	writeJSON(w, map[string]bool{"ok": true, "published": published})
}
