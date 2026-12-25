package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// memOpampStore — katman tablolarının bellek içi karşılığı.
type memOpampStore struct {
	layers map[string]chstore.OpampConfigLayer
	revs   []chstore.OpampConfigRevision
	blobs  map[string]string
	agents []chstore.OpampAgentRow
	werr   error // katman satırı yazılamıyor (süreç arada öldü)
}

func (m *memOpampStore) OpampConfigTablesReady(context.Context) (bool, error) { return true, nil }
func (m *memOpampStore) ListOpampConfigLayers(_ context.Context, active bool) (out []chstore.OpampConfigLayer, _ error) {
	for _, l := range m.layers {
		if l.Active || !active {
			out = append(out, l)
		}
	}
	return out, nil
}
func (m *memOpampStore) LoadOpampBlobs(_ context.Context, hs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, h := range hs {
		if b, ok := m.blobs[h]; ok {
			out[h] = b
		}
	}
	return out, nil
}
func (m *memOpampStore) GetOpampConfigLayer(_ context.Context, id string) (chstore.OpampConfigLayer, bool, error) {
	l, ok := m.layers[id]
	return l, ok, nil
}
func (m *memOpampStore) WriteOpampConfigLayer(_ context.Context, l chstore.OpampConfigLayer) error {
	if m.werr == nil {
		m.layers[l.ID] = l
	}
	return m.werr
}
func (m *memOpampStore) InsertOpampConfigRevision(_ context.Context, r chstore.OpampConfigRevision) error {
	m.revs = append([]chstore.OpampConfigRevision{r}, m.revs...)
	return nil
}
func (m *memOpampStore) ListOpampConfigRevisions(_ context.Context, id string) (out []chstore.OpampConfigRevision, _ error) {
	for _, r := range m.revs {
		if r.LayerID == id {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *memOpampStore) InsertOpampBlobs(_ context.Context, bs []chstore.OpampConfigBlob) error {
	for _, b := range bs {
		m.blobs[b.Hash] = b.Body
	}
	return nil
}
func (m *memOpampStore) ListOpampAgents(context.Context, chstore.OpampAgentFilter) ([]chstore.OpampAgentRow, bool, error) {
	return m.agents, false, nil
}

const (
	opampUID1   = "0190b0f0-0000-7000-8000-000000000001"
	opampUID2   = "0190b0f0-0000-7000-8000-000000000002"
	opampRCCaps = uint64(protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig | protobufs.AgentCapabilities_AgentCapabilities_ReportsRemoteConfig)
)

var (
	opampAna   = opampActor{ID: "u1", Email: "ana@example.invalid"}
	opampBora  = opampActor{ID: "u2", Email: "bora@example.invalid"}
	opampRobot = opampActor{ID: "token:t1", Email: "token:ci", Token: true}
)

func newOpampSvc() (opampConfigSvc, *memOpampStore) {
	st := &memOpampStore{layers: map[string]chstore.OpampConfigLayer{}, blobs: map[string]string{}, agents: []chstore.OpampAgentRow{
		{InstanceUID: opampUID1, HostName: "host-a", Env: "test", AgentKind: "windows-agent", Capabilities: opampRCCaps, Connected: true},
		{InstanceUID: opampUID2, HostName: "host-b", Env: "prod", Fleet: "iis", AgentKind: "windows-agent", Capabilities: opampRCCaps},
		{InstanceUID: "c1", HostName: "node-a", Env: "test", AgentKind: "collector", Capabilities: opampRCCaps, Connected: true},
		{InstanceUID: "w3", HostName: "host-eski", Env: "test", AgentKind: "windows-agent"},
	}}
	return opampConfigSvc{st: st, cache: cachetest.NewMem(), db: "testdb", now: time.Now}, st
}

func opampSubmitFor(t *testing.T, scope opamp.LayerScope, sel opamp.Selector, body string) opampSubmit {
	t.Helper()
	l, err := opamp.NewLayer(scope, "std", sel)
	if err != nil {
		t.Fatal(err)
	}
	return opampSubmit{Layer: l, Create: true, Action: opampActionPublish, Body: []byte(body)}
}

func wantOpampCode(t *testing.T, err error, code int) {
	t.Helper()
	if got, _, _ := opampErrStatus(err); got != code {
		t.Fatalf("kod %d beklenir: %v", code, err)
	}
}

// Prod dışı: tek admin yeter; revizyon, geri alma ve kaldırma hep yeni satır.
func TestOpampConfigPublishRollbackRemove(t *testing.T) {
	c, st := newOpampSvc()
	ctx := context.Background()
	in := opampSubmitFor(t, opamp.ScopeEnv, opamp.Selector{Env: "test"}, "agent: on\n")
	res, err := c.submit(ctx, opampAna, in)
	if err != nil || res.Status != "published" || res.Revision != 1 || res.Affected != 1 || !res.Notified {
		t.Fatalf("%+v %v", res, err)
	}
	id := res.LayerID
	_, err = c.submit(ctx, opampAna, in)
	wantOpampCode(t, err, http.StatusConflict) // yayında katman var

	rev := func(expected uint32, action, body string, to uint32) (opampResult, error) {
		return c.submit(ctx, opampBora, opampSubmit{Layer: opamp.Layer{ID: id}, Expected: expected, Action: action, Body: []byte(body), ToRev: to})
	}
	_, err = rev(0, opampActionPublish, "agent: off\n", 0)
	wantOpampCode(t, err, http.StatusConflict) // bayat revizyon
	_, err = rev(1, opampActionPublish, "agent: on\n", 0)
	wantOpampCode(t, err, http.StatusConflict) // değişiklik yok
	_, err = rev(1, opampActionPublish, "exporters: {}\n", 0)
	wantOpampCode(t, err, http.StatusBadRequest) // beyaz liste
	if res, err = rev(1, opampActionPublish, "agent: off\n", 0); err != nil || res.Revision != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	_, err = rev(2, opampActionRollback, "", 9)
	wantOpampCode(t, err, http.StatusNotFound)
	if res, err = rev(2, opampActionRollback, "", 1); err != nil || res.Revision != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if st.revs[0].Action != "rollback" || st.revs[0].SourceRev != 1 || st.blobs[st.layers[id].BodyHash] != "agent: on\n" {
		t.Fatalf("%+v", st.revs[0])
	}
	if res, err = rev(3, opampActionRemove, "", 0); err != nil || res.Revision != 4 || st.layers[id].Active {
		t.Fatalf("%+v %v", res, err)
	}
	if res, err = rev(4, opampActionRollback, "", 2); err != nil || !st.layers[id].Active || len(st.revs) != 5 {
		t.Fatalf("kaldırılan katman geri alınamadı: %+v %v", res, err)
	}
}

// Revizyon yazılıp katman yazılamazsa geçmiş bunu "yayına girmedi" diye
// gösterir, sonraki yayından sonra da; o revizyona dönülemez.
func TestOpampConfigHalfWrittenRevision(t *testing.T) {
	c, st := newOpampSvc()
	ctx := context.Background()
	res, err := c.submit(ctx, opampAna, opampSubmitFor(t, opamp.ScopeEnv, opamp.Selector{Env: "test"}, "agent: on\n"))
	if err != nil {
		t.Fatal(err)
	}
	pub := func(expected uint32, action, body string, to uint32) error {
		_, err := c.submit(ctx, opampAna, opampSubmit{Layer: opamp.Layer{ID: res.LayerID}, Expected: expected, Action: action, Body: []byte(body), ToRev: to})
		return err
	}
	st.werr = errors.New("süreç öldü")
	if pub(1, opampActionPublish, "agent: off\n", 0) == nil {
		t.Fatal("hata yutuldu")
	}
	st.werr = nil
	never := func() (out []uint32) {
		d, err := c.layerDetail(ctx, st.layers[res.LayerID], opampAna)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range d["revisions"].([]opampRevisionView) {
			if r.NeverLive {
				out = append(out, r.Revision)
			}
		}
		return out
	}
	if got := never(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("yayına girmeyen: %v", got)
	}
	wantOpampCode(t, pub(1, opampActionRollback, "", 2), http.StatusNotFound)
	if err := pub(1, opampActionPublish, "collection_interval: 30s\n", 0); err != nil {
		t.Fatal(err)
	}
	if got := never(); len(got) != 1 || got[0] != 2 || st.layers[res.LayerID].Revision != 3 {
		t.Fatalf("sonraki yayından sonra: %v, r%d", got, st.layers[res.LayerID].Revision)
	}
	wantOpampCode(t, pub(3, opampActionRollback, "", 2), http.StatusNotFound)
}

// Prod: onaysız yayınlanmaz; isteyen ve API token'ı onaylayamaz; jeton
// görülen içeriğe bağlıdır.
func TestOpampConfigProdNeedsSecondAdmin(t *testing.T) {
	c, st := newOpampSvc()
	ctx := context.Background()
	now := time.Now()
	svc := auth.NewService("test-secret-test-secret-test-secret", time.Hour)
	in := opampSubmitFor(t, opamp.ScopeEnv, opamp.Selector{Env: "prod"}, "agent: off\n")
	_, err := c.submit(ctx, opampRobot, in)
	wantOpampCode(t, err, http.StatusForbidden)
	res, err := c.submit(ctx, opampAna, in)
	if err != nil || res.Status != "pending" || res.Affected != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	id := res.LayerID
	if st.layers[id].Active || len(st.revs) != 0 {
		t.Fatal("onaysız yayınlandı")
	}
	for _, who := range []opampActor{opampAna, opampRobot, {ID: "başka-kimlik", Email: "ANA@example.invalid"}, {}} {
		_, _, err := c.pendingFor(ctx, id, who)
		wantOpampCode(t, err, http.StatusForbidden)
	}
	_, err = c.submit(ctx, opampBora, opampSubmit{Layer: opamp.Layer{ID: id}, Action: opampActionRemove})
	wantOpampCode(t, err, http.StatusConflict) // bekleyen var

	claims := func(who opampActor) auth.ApprovalClaims {
		row, p, err := c.pendingFor(ctx, id, opampBora)
		if err != nil {
			t.Fatal(err)
		}
		tok, _, err := svc.SignApproval(opampApprovalClaims(row, p, who), now, opampApprovalTTL)
		if err != nil {
			t.Fatal(err)
		}
		cl, err := svc.VerifyApproval(tok, now)
		if err != nil {
			t.Fatal(err)
		}
		return cl
	}
	good := claims(opampBora)
	_, err = c.approve(ctx, id, opampAna, good)
	wantOpampCode(t, err, http.StatusForbidden)
	_, err = c.approve(ctx, id, opampActor{ID: "u3", Email: "can@example.invalid"}, good)
	wantOpampCode(t, err, http.StatusConflict) // başkasının jetonu

	// Değişiklik geri çekilip başka içerikle yeniden istendi: eski jeton geçmez.
	if _, err := c.reject(ctx, id); err != nil {
		t.Fatal(err)
	}
	in.Body = []byte("instrumentation: off\n")
	if _, err := c.submit(ctx, opampAna, in); err != nil {
		t.Fatal(err)
	}
	_, err = c.approve(ctx, id, opampBora, good)
	wantOpampCode(t, err, http.StatusConflict)

	fresh := claims(opampBora)
	res, err = c.approve(ctx, id, opampBora, fresh)
	if err != nil || res.Status != "published" || res.Revision != 1 || !st.layers[id].Active {
		t.Fatalf("%+v %v", res, err)
	}
	if r := st.revs[0]; r.Author != opampAna.Email || r.ApprovedBy != opampBora.Email {
		t.Fatalf("%+v", r)
	}
	_, err = c.approve(ctx, id, opampBora, fresh)
	wantOpampCode(t, err, http.StatusNotFound) // ikinci kullanım
}

func TestOpampConfigCollisionAndImpact(t *testing.T) {
	c, st := newOpampSvc()
	ctx := context.Background()
	if _, err := c.submit(ctx, opampAna, opampSubmitFor(t, opamp.ScopeFleet, opamp.Selector{Fleet: "iis", Env: "test"}, "agent: on\n")); err != nil {
		t.Fatal(err)
	}
	_, err := c.submit(ctx, opampAna, opampSubmitFor(t, opamp.ScopeFleet, opamp.Selector{Fleet: "iis"}, "agent: off\n"))
	wantOpampCode(t, err, http.StatusConflict)

	im := opampLayerImpact(st.agents, opamp.Selector{})
	if im.Affected != 2 || im.Connected != 1 || im.ByEnv["prod"] != 1 || !im.NeedsApproval || strings.Join(im.Hosts, ",") != "host-a,host-b" {
		t.Fatalf("%+v", im)
	}
}

// Host anahtarı: katmanın diğer alanları korunur, durum çekmeceye döner.
func TestOpampSwitchAgent(t *testing.T) {
	c, st := newOpampSvc()
	ctx := context.Background()
	a := st.agents[0]
	in := opampSubmitFor(t, opamp.ScopeHost, opamp.Selector{Env: "test", UID: opampUID1}, "collection_interval: 30s\n")
	if _, err := c.submit(ctx, opampAna, in); err != nil {
		t.Fatal(err)
	}
	if res, err := c.switchAgent(ctx, opampAna, a, "off"); err != nil || res.Status != "published" || res.Affected != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if b := st.blobs[st.layers[in.Layer.ID].BodyHash]; b != "agent: off\ncollection_interval: 30s\n" {
		t.Fatalf("%q", b)
	}
	v, err := c.agentConfig(ctx, a)
	if err != nil || !v.Managed || v.AgentSwitch != "off" || v.State != "pending" || len(v.Layers) != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	a.DesiredHash, a.AppliedHash, a.ConfigStatus = v.WantHash, v.WantHash, "applied"
	if v, _ = c.agentConfig(ctx, a); v.State != "applied" {
		t.Fatalf("%+v", v)
	}
	// Prod host'u ikinci onay bekler; Collector reddedilir.
	if res, err := c.switchAgent(ctx, opampAna, st.agents[1], "off"); err != nil || res.Status != "pending" {
		t.Fatalf("%+v %v", res, err)
	}
	if v, _ = c.agentConfig(ctx, st.agents[1]); !v.HostPending || v.AgentSwitch != "on" {
		t.Fatalf("%+v", v)
	}
	_, err = c.switchAgent(ctx, opampAna, st.agents[2], "off")
	wantOpampCode(t, err, http.StatusConflict)
}

// Yazma rotaları admin kapısında; okuma rotaları viewer'a açık kayıtlı.
func TestOpampConfigRoutesAdminOnly(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).registerOpampConfigRoutes(mux)
	for _, p := range []string{"/api/opamp/configs", "/api/opamp/configs/preview", "/api/opamp/configs/x/revisions", "/api/opamp/configs/x/rollback",
		"/api/opamp/configs/x/approval", "/api/opamp/configs/x/approve", "/api/opamp/configs/x/reject", "/api/opamp/agents/x/switch"} {
		for _, role := range []string{"viewer", "editor"} {
			r := httptest.NewRequest(http.MethodPost, p, strings.NewReader("{}"))
			r = r.WithContext(auth.ContextWithClaims(r.Context(), &auth.Claims{UserID: "u", Role: role}))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != http.StatusForbidden {
				t.Errorf("%s %s → %d", role, p, w.Code)
			}
		}
	}
}
