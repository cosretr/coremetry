package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/k8sevents"
	"github.com/cilcenk/coremetry/internal/thanos"
)

type fakeK8sEventsStore struct {
	status    chstore.ServerLogsTableStatus
	statusErr error
	statsErr  error
	statsRead int
	stored    chstore.K8sEventsSettings
	saves     int
	retention string
	retErr    error
}

func (f *fakeK8sEventsStore) SaveK8sEvents(_ context.Context, c chstore.K8sEventsSettings) (chstore.K8sEventsSettings, error) {
	prev := f.stored
	f.stored = c
	f.saves++
	return prev, nil
}
func (f *fakeK8sEventsStore) K8sEventsTableStatus(context.Context) (chstore.ServerLogsTableStatus, error) {
	return f.status, f.statusErr
}
func (f *fakeK8sEventsStore) K8sEventClusterStats(context.Context, time.Time) ([]chstore.K8sEventClusterStat, error) {
	f.statsRead++
	if f.statsErr != nil {
		return nil, f.statsErr
	}
	return []chstore.K8sEventClusterStat{{Cluster: "c-bbbbbbbb", Rows: 40}, {Cluster: "c-aaaaaaaa", Rows: 12, Warnings: 3}, {Cluster: "c-silindi", Rows: 1}}, nil
}
func (f *fakeK8sEventsStore) GetRetention(context.Context) (chstore.RetentionSpec, error) {
	return chstore.RetentionSpec{K8sEvents: f.retention}, f.retErr
}

func k8sEventsEnv(t *testing.T) (*fakeK8sEventsStore, *Server, *http.ServeMux) {
	t.Helper()
	f := &fakeK8sEventsStore{status: chstore.ServerLogsTableStatus{Ready: true, Replicas: 4, WithTable: 4}, stored: chstore.K8sEventsSettings{Enabled: true}}
	prev := k8sEventsStoreOf
	k8sEventsStoreOf = func(*Server) k8sEventsStore { return f }
	t.Cleanup(func() { k8sEventsStoreOf = prev })
	s := &Server{auditQ: make(chan chstore.AuditEntry, 4), thanos: kubeThanos(), cache: cachetest.NewMem()}
	mux := http.NewServeMux()
	s.registerK8sEventsSettingsRoutes(mux)
	return f, s, mux
}

// kubeThanos — a: okunuyor, b: API erişimi kapalı, c: okunuyor ama işçi henüz görmedi.
func kubeThanos() *thanos.Service {
	on, svc := true, thanos.New()
	svc.Configure(thanos.Settings{Clusters: []thanos.ClusterConfig{
		{ID: "c-aaaaaaaa", Name: "cluster-a", Enabled: true, KubeAPIEnabled: &on, KubeAPIToken: "SECRET-TOKEN", APIServerURLs: []string{"https://api.invalid:6443"}},
		{ID: "c-bbbbbbbb", Name: "cluster-b", Enabled: true},
		{ID: "c-cccccccc", Name: "cluster-c", Enabled: true, KubeAPIEnabled: &on},
	}})
	return svc
}

const k8sEventsPath = "/api/settings/k8s-events"

func TestK8sEventsSettingsRolesAndAudit(t *testing.T) {
	f, s, mux := k8sEventsEnv(t)
	for _, role := range []string{auth.RoleViewer, auth.RoleEditor} {
		if w := rulesDo(mux, "PUT", k8sEventsPath, `{"enabled":false}`, role, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s PUT → %d", role, w.Code)
		}
	}
	for _, body := range []string{`{}`, `{`} {
		if w := rulesDo(mux, "PUT", k8sEventsPath, body, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
			t.Errorf("%s → %d", body, w.Code)
		}
	}
	if f.saves != 0 || len(s.auditQ) != 0 {
		t.Fatal("reddedilen istek yazmamalı")
	}
	if w := rulesDo(mux, "PUT", k8sEventsPath, `{"enabled":false}`, auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("PUT → %d %s", w.Code, w.Body)
	}
	if f.stored.Enabled || len(s.auditQ) != 1 {
		t.Fatalf("kayıt %+v, audit %d", f.stored, len(s.auditQ))
	}
	e := <-s.auditQ
	if e.Action != "settings.k8s_events.update" || e.Details != `{"after":{"enabled":false},"before":{"enabled":true}}` {
		t.Errorf("audit %+v", e)
	}
}

// "Okunamadı" ile "olay yok" ayrı cevaplardır; tablo hiç yokken özet okunmaz.
func TestK8sEventsSettingsReadStates(t *testing.T) {
	for _, c := range []struct {
		name                  string
		status                chstore.ServerLogsTableStatus
		statusErr, statsErr   error
		checked, statsChecked bool
		stats, reads          int
	}{
		{"hazır", chstore.ServerLogsTableStatus{Ready: true, Replicas: 2, WithTable: 2}, nil, nil, true, true, 3, 1},
		{"tablo yok", chstore.ServerLogsTableStatus{Replicas: 2}, nil, nil, true, false, 0, 0},
		{"özet düştü", chstore.ServerLogsTableStatus{Ready: true, Replicas: 2, WithTable: 2}, nil, errors.New("x"), true, false, 0, 1},
		{"yoklama düştü", chstore.ServerLogsTableStatus{}, errors.New("x"), nil, false, true, 3, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _, mux := k8sEventsEnv(t)
			f.status, f.statusErr, f.statsErr = c.status, c.statusErr, c.statsErr
			w := rulesDo(mux, "GET", k8sEventsPath, "", auth.RoleViewer, "")
			var out k8sEventsSettingsResponse
			if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != http.StatusOK || err != nil {
				t.Fatalf("%d %v", w.Code, err)
			}
			if out.Table.Checked != c.checked || out.StatsChecked != c.statsChecked || out.Reader.Known ||
				len(out.Clusters) != 2+max(0, c.stats-1) || f.statsRead != c.reads || out.Retention != (k8sEventsRetention{serverLogsRetentionInfo{"14d", true, 14, false}, true}) {
				t.Errorf("%s", w.Body)
			}
		})
	}
}

// Cluster adı kayıttan gelir; durum işçinin yayınından, sayılar tablodan.
func TestK8sEventsSettingsClusters(t *testing.T) {
	_, s, mux := k8sEventsEnv(t)
	now := time.Now().UTC()
	k8sevents.PublishStatus(context.Background(), s.cache, &k8sevents.Status{UpdatedAt: now, Host: "worker-0", WriteFailing: true,
		Clusters: []k8sevents.ClusterStatus{{ID: "c-aaaaaaaa", Name: "eski ad", State: k8sevents.StateNoPermission, Error: "yetki yok", ErrorCode: "token_expired", HTTPStatus: 401, Flooded: 7}}})
	w := rulesDo(mux, "GET", k8sEventsPath, "", auth.RoleViewer, "")
	var out k8sEventsSettingsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.Body.String(), "SECRET-TOKEN") || strings.Contains(w.Body.String(), "api.invalid") {
		t.Fatal("yanıt token ya da adres taşımamalı")
	}
	if !out.Reader.Known || out.Reader.Stale || out.Reader.Host != "worker-0" || !out.Reader.WriteFailing || out.PerMinute != 10000 {
		t.Errorf("okuyucu %+v", out.Reader)
	}
	var got []string
	for _, c := range out.Clusters {
		got = append(got, strings.Join([]string{c.Name, c.State, c.Error}, "|"))
	}
	if want := "cluster-a|no_permission|yetki yok cluster-c|waiting| cluster-b|| c-silindi||"; strings.Join(got, " ") != want {
		t.Errorf("%q", got)
	}
	if out.Clusters[0].Rows != 12 || out.Clusters[0].Flooded != 7 || out.Clusters[2].Rows != 40 {
		t.Errorf("%+v", out.Clusters)
	}
}

// Her satırda kod var: çeviri ve nedenin ayrımı önyüzde bundan yapılır. Kapalı kayıt
// "erişim yok" gibi görünmez.
func TestK8sEventsSettingsErrorCodes(t *testing.T) {
	_, s, mux := k8sEventsEnv(t)
	cfg := s.thanos.CurrentSettings()
	on := true
	cfg.Clusters = append(cfg.Clusters, thanos.ClusterConfig{ID: "c-dddddddd", Name: "cluster-d", KubeAPIEnabled: &on})
	s.thanos.Configure(cfg)
	k8sevents.PublishStatus(context.Background(), s.cache, &k8sevents.Status{UpdatedAt: time.Now(),
		Clusters: []k8sevents.ClusterStatus{{ID: "c-aaaaaaaa", State: k8sevents.StateNoPermission, Error: "x", ErrorCode: "token_expired", HTTPStatus: 401}}})
	body := rulesDo(mux, "GET", k8sEventsPath, "", auth.RoleViewer, "").Body.String()
	for _, want := range []string{`"errorCode":"token_expired","status":401`, `"name":"cluster-c","state":"waiting","errorCode":"waiting"`,
		`"name":"cluster-d","state":"waiting","error":"cluster kaydı kapalı","errorCode":"disabled"`} {
		if !strings.Contains(body, want) {
			t.Errorf("%s yok: %s", want, body)
		}
	}
}

// Okunamayan saklama süresi varsayılan gibi gösterilmez.
func TestK8sEventsSettingsRetentionUnchecked(t *testing.T) {
	f, _, mux := k8sEventsEnv(t)
	for _, c := range []struct {
		value, want string
		err         error
	}{{"3d", `"retention":{"value":"3d","isDefault":false,"defaultDays":14,"checked":true}`, nil},
		{"3d", `"retention":{"value":"","isDefault":false,"defaultDays":14,"checked":false}`, errors.New("x")}} {
		f.retention, f.retErr = c.value, c.err
		if b := rulesDo(mux, "GET", k8sEventsPath, "", auth.RoleViewer, "").Body.String(); !strings.Contains(b, c.want) {
			t.Errorf("%s yok: %s", c.want, b)
		}
	}
}
