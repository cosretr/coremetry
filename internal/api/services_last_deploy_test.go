package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/rollout"
)

type fakeLastDeployStore struct {
	refs       []chstore.ServiceWorkloadRef
	rows       []chstore.RolloutRow
	wlCalls    int
	gotNames   []string
	v1, v2     int
	gotKeys    []rollout.Key
	gotFrom    time.Time
	failRollup bool
}

func (f *fakeLastDeployStore) ServicesWorkloads(_ context.Context, services []string, _, _ time.Time) ([]chstore.ServiceWorkloadRef, error) {
	f.wlCalls++
	f.gotNames = services
	return f.refs, nil
}

func (f *fakeLastDeployStore) LatestRolloutsForWorkloads(_ context.Context, keys []rollout.Key, from, _ time.Time) ([]chstore.RolloutRow, error) {
	f.v1++
	f.gotKeys, f.gotFrom = keys, from
	if f.failRollup {
		return nil, fmt.Errorf("ch down")
	}
	return f.rows, nil
}

func (f *fakeLastDeployStore) LatestRolloutV2ForWorkloads(_ context.Context, keys []rollout.Key, from, _ time.Time) ([]chstore.RolloutRow, error) {
	f.v2++
	f.gotKeys, f.gotFrom = keys, from
	return f.rows, nil
}

var lastDeployT0 = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

func newLastDeployEnv(t *testing.T, enabled bool, src string, fs *fakeLastDeployStore) *http.ServeMux {
	t.Helper()
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(64), stats: newCacheStats()}
	cfg := rollout.NewSettingsService()
	st := rollout.DefaultSettings()
	st.Enabled, st.Source = enabled, src
	cfg.Configure(st)
	s.SetRollout(cfg)
	prevStore, prevNow := servicesLastDeployStoreOf, serviceGitOpsNow
	servicesLastDeployStoreOf = func(*Server) servicesLastDeployStore { return fs }
	serviceGitOpsNow = func() time.Time { return lastDeployT0 }
	t.Cleanup(func() { servicesLastDeployStoreOf, serviceGitOpsNow = prevStore, prevNow })
	mux := http.NewServeMux()
	s.registerServicesLastDeployRoutes(mux)
	return mux
}

// lastDeployWire — yanıtın tel biçimi (RolloutRow zamanları ms sayı).
type lastDeployWire struct {
	Enabled  bool `json:"enabled"`
	Services map[string]struct {
		ImageTag  string `json:"imageTag"`
		StartedAt int64  `json:"startedAt"`
	} `json:"services"`
}

func lastDeployGet(t *testing.T, mux *http.ServeMux, path string, role string) (int, lastDeployWire) {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{UserID: "u1", Email: "v@example.test", Role: role}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var out lastDeployWire
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("gövde: %v\n%s", err, w.Body)
		}
	}
	return w.Code, out
}

func ldRow(cluster, ns, wl, tag string, at time.Time) chstore.RolloutRow {
	return chstore.RolloutRow{Rollout: rollout.Rollout{ClusterID: cluster, Namespace: ns, Workload: wl, Kind: "Deployment",
		Revision: wl + "-7f", StartedAt: at, Status: "completed", ImageTag: tag}}
}

func TestServicesLastDeployViewerLatestPerService(t *testing.T) {
	fs := &fakeLastDeployStore{
		refs: []chstore.ServiceWorkloadRef{
			{Service: "checkout", WorkloadRevisionRef: chstore.WorkloadRevisionRef{Cluster: "prod-a", Namespace: "pay", Workload: "checkout"}},
			{Service: "checkout", WorkloadRevisionRef: chstore.WorkloadRevisionRef{Cluster: "prod-a", Namespace: "pay", Workload: "checkout-worker"}},
			{Service: "login-api", WorkloadRevisionRef: chstore.WorkloadRevisionRef{Cluster: "prod-a", Namespace: "id", Workload: "login-api"}},
		},
		rows: []chstore.RolloutRow{
			ldRow("prod-a", "pay", "checkout", "v3.18.1", lastDeployT0.Add(-3*time.Hour)),
			ldRow("prod-a", "pay", "checkout-worker", "v3.18.2", lastDeployT0.Add(-42*time.Minute)),
			ldRow("prod-a", "id", "login-api", "v2.41.0", lastDeployT0.Add(-2*time.Hour)),
		},
	}
	mux := newLastDeployEnv(t, true, rollout.SourceV1, fs)
	code, out := lastDeployGet(t, mux, "/api/services-last-deploy?services=checkout,login-api,web-bff", auth.RoleViewer)
	if code != http.StatusOK {
		t.Fatalf("viewer okuyabilmeli: %d", code)
	}
	if !out.Enabled || out.Services["checkout"].ImageTag != "v3.18.2" || out.Services["login-api"].ImageTag != "v2.41.0" {
		t.Fatalf("yanıt = %+v", out)
	}
	if _, ok := out.Services["web-bff"]; ok {
		t.Fatal("rollout'u olmayan servis yanıtta olmamalı")
	}
	if fs.wlCalls != 1 || fs.v1 != 1 || fs.v2 != 0 || len(fs.gotKeys) != 3 {
		t.Fatalf("tek okuma çifti bekleniyor: wl=%d v1=%d v2=%d keys=%d", fs.wlCalls, fs.v1, fs.v2, len(fs.gotKeys))
	}
	if !fs.gotFrom.Equal(lastDeployT0.Add(-serviceGitOpsRolloutWindow)) {
		t.Fatalf("pencere başı = %v", fs.gotFrom)
	}
}

func TestServicesLastDeployV2Source(t *testing.T) {
	fs := &fakeLastDeployStore{refs: []chstore.ServiceWorkloadRef{
		{Service: "checkout", WorkloadRevisionRef: chstore.WorkloadRevisionRef{Cluster: "prod-a", Namespace: "pay", Workload: "checkout"}}}}
	mux := newLastDeployEnv(t, true, rollout.SourceV2, fs)
	if code, _ := lastDeployGet(t, mux, "/api/services-last-deploy?services=checkout", auth.RoleViewer); code != http.StatusOK || fs.v2 != 1 || fs.v1 != 0 {
		t.Fatalf("v2 kaynağı: code=%d v1=%d v2=%d", code, fs.v1, fs.v2)
	}
}

func TestServicesLastDeployEmptyAndDisabled(t *testing.T) {
	fs := &fakeLastDeployStore{}
	mux := newLastDeployEnv(t, true, rollout.SourceV1, fs)
	code, out := lastDeployGet(t, mux, "/api/services-last-deploy?services=", auth.RoleViewer)
	if code != http.StatusOK || !out.Enabled || out.Services == nil || len(out.Services) != 0 || fs.wlCalls != 0 {
		t.Fatalf("boş liste: code=%d out=%+v calls=%d", code, out, fs.wlCalls)
	}
	code, out = lastDeployGet(t, mux, "/api/services-last-deploy?services=checkout", auth.RoleViewer)
	if code != http.StatusOK || len(out.Services) != 0 || fs.v1 != 0 {
		t.Fatalf("iş yükü yok: code=%d out=%+v v1=%d", code, out, fs.v1)
	}
	fs2 := &fakeLastDeployStore{}
	mux2 := newLastDeployEnv(t, false, rollout.SourceV1, fs2)
	code, out = lastDeployGet(t, mux2, "/api/services-last-deploy?services=checkout", auth.RoleViewer)
	if code != http.StatusOK || out.Enabled || len(out.Services) != 0 || fs2.wlCalls != 0 {
		t.Fatalf("rollouts kapalı: code=%d out=%+v", code, out)
	}
}

func TestServicesLastDeployReadErrorNotOK(t *testing.T) {
	fs := &fakeLastDeployStore{failRollup: true, refs: []chstore.ServiceWorkloadRef{
		{Service: "checkout", WorkloadRevisionRef: chstore.WorkloadRevisionRef{Cluster: "prod-a", Namespace: "pay", Workload: "checkout"}}}}
	mux := newLastDeployEnv(t, true, rollout.SourceV1, fs)
	if code, _ := lastDeployGet(t, mux, "/api/services-last-deploy?services=checkout", auth.RoleViewer); code == http.StatusOK {
		t.Fatal("okuma hatası 200 dönmemeli (önbelleğe yazılmasın)")
	}
}

func TestServicesLastDeployInputCap(t *testing.T) {
	var names []string
	for i := 0; i < chstore.ServicesLastDeployMaxServices+40; i++ {
		names = append(names, fmt.Sprintf("svc-%04d", i))
	}
	got := parseServicesLastDeployList(" svc-0001 ," + strings.Join(names, ",") + ",,svc-0001")
	if len(got) != chstore.ServicesLastDeployMaxServices || got[0] != "svc-0000" || got[1] != "svc-0001" {
		t.Fatalf("tavan / tekillik: len=%d ilk=%v", len(got), got[:2])
	}
	fs := &fakeLastDeployStore{}
	mux := newLastDeployEnv(t, true, rollout.SourceV1, fs)
	if code, _ := lastDeployGet(t, mux, "/api/services-last-deploy?services="+strings.Join(names, ","), auth.RoleViewer); code != http.StatusOK {
		t.Fatalf("code=%d", code)
	}
	if len(fs.gotNames) != chstore.ServicesLastDeployMaxServices {
		t.Fatalf("okumaya giden servis = %d", len(fs.gotNames))
	}
}

func TestServicesLastDeployKey(t *testing.T) {
	a := parseServicesLastDeployList("checkout,login-api,web-bff")
	b := parseServicesLastDeployList("web-bff, checkout,login-api,checkout")
	base := servicesLastDeployKey(a, lastDeployT0, true, "v1", "d1")
	if base != servicesLastDeployKey(b, lastDeployT0, true, "v1", "d1") {
		t.Fatal("anahtar sıradan bağımsız olmalı")
	}
	for name, k := range map[string]string{
		"servis":  servicesLastDeployKey(parseServicesLastDeployList("checkout,login-api"), lastDeployT0, true, "v1", "d1"),
		"zaman":   servicesLastDeployKey(a, lastDeployT0.Add(time.Minute), true, "v1", "d1"),
		"bayrak":  servicesLastDeployKey(a, lastDeployT0, false, "v1", "d1"),
		"kaynak":  servicesLastDeployKey(a, lastDeployT0, true, "v2", "d1"),
		"kümeler": servicesLastDeployKey(a, lastDeployT0, true, "v1", "d2"),
	} {
		if k == base {
			t.Errorf("%s değişince anahtar değişmeli", name)
		}
	}
}
