package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/k8sevents"
)

func TestPodEventsWindowAndKey(t *testing.T) {
	to, day := time.Date(2026, 1, 20, 10, 0, 30, 0, time.UTC), 24*time.Hour
	f1, t1 := podEventsWindow(to.Add(-time.Hour), to, to, 14*day)
	f2, t2 := podEventsWindow(to.Add(-time.Hour+10*time.Second), to.Add(10*time.Second), to, 14*day)
	if !f1.Equal(f2) || !t1.Equal(t2) || t1.Before(to) || f1.After(to.Add(-time.Hour)) {
		t.Fatalf("aynı dakika aynı aralık olmalı ve daralmamalı: %v-%v %v-%v", f1, t1, f2, t2)
	}
	// Baş, ayarlı saklama süresinden eskiye gitmez (kısa da uzun da olsa).
	for _, keep := range []time.Duration{2 * day, 60 * day} {
		if f, _ := podEventsWindow(to.Add(-90*day), to, to, keep); !f.Equal(to.Add(-keep).Truncate(time.Minute)) {
			t.Errorf("%v: %v", keep, f)
		}
	}
	if f, e := podEventsWindow(to.Add(-9*day), to.Add(-8*day), to, 2*day); !f.Equal(e) {
		t.Errorf("silinmiş dönem boş aralık olmalı: %v-%v", f, e)
	}
	rd := podEventsReading{State: podEventsOK, Since: 5, RetentionDays: 14}
	base := podEventsKey("pod:c/ns/p", rd, f1, t1)
	with := func(edit func(*podEventsReading)) string {
		x := rd
		edit(&x)
		return podEventsKey("pod:c/ns/p", x, f1, t1)
	}
	for name, k := range map[string]string{
		"pod":       podEventsKey("pod:c/ns/p2", rd, f1, t1),
		"durum":     with(func(x *podEventsReading) { x.State = podEventsUnavailable }),
		"neden":     with(func(x *podEventsReading) { x.Reason = "x" }),
		"başlangıç": with(func(x *podEventsReading) { x.Since = 6 }),
		"saklama":   with(func(x *podEventsReading) { x.RetentionDays = 2 }),
		"kayıp":     with(func(x *podEventsReading) { x.Dropped = true }),
		"baş":       podEventsKey("pod:c/ns/p", rd, f1.Add(time.Minute), t1),
		"son":       podEventsKey("pod:c/ns/p", rd, f1, t1.Add(time.Minute)),
	} {
		if k == base {
			t.Errorf("%s anahtarı değiştirmeli", name)
		}
	}
}

func TestPodEventsReadingOf(t *testing.T) {
	now := time.Now()
	on := chstore.K8sEventsState{Settings: chstore.K8sEventsSettings{Enabled: true}, TableReady: true, Retention: 36 * time.Hour}
	off, noTable := on, on
	off.Settings.Enabled, noTable.TableReady = false, false
	status := func(state, code string, age time.Duration) *k8sevents.Status {
		return &k8sevents.Status{UpdatedAt: now.Add(-age), Clusters: []k8sevents.ClusterStatus{{ID: "c", State: state, ErrorCode: code, Since: time.Unix(0, 9),
			Losses: []k8sevents.Loss{{From: now.Add(-3 * time.Hour), To: now.Add(-2 * time.Hour)}}}}}
	}
	listening := status(k8sevents.StateListening, "", 0)
	failing := status(k8sevents.StateListening, "", 0)
	failing.WriteFailing = true
	full, unreachable := podEventsAccess{true, true, true}, k8sevents.StateUnreachable
	for _, c := range []struct {
		name          string
		access        podEventsAccess
		cur           chstore.K8sEventsState
		st            *k8sevents.Status
		state, reason string
		since         int64
	}{
		{"kayıt yok", podEventsAccess{}, on, listening, podEventsNotConfigured, "", 0},
		{"erişim kapalı", podEventsAccess{true, true, false}, on, listening, podEventsNotConfigured, "", 0},
		{"kayıt kapalı", podEventsAccess{true, false, true}, on, listening, podEventsUnavailable, "disabled", 9},
		{"kapalı", full, off, nil, podEventsUnavailable, "off", 0},
		{"tablo yok", full, noTable, nil, podEventsUnavailable, "table", 0},
		{"durum yok", full, on, nil, podEventsUnavailable, "unknown", 0},
		{"durum eski", full, on, status(k8sevents.StateListening, "", 5*time.Minute), podEventsUnavailable, "stale", 9},
		{"yeni kayıt", full, on, &k8sevents.Status{UpdatedAt: now}, podEventsUnavailable, "waiting", 0},
		{"yetki yok", full, on, status(k8sevents.StateNoPermission, "token_expired", 0), podEventsUnavailable, "no_permission", 9},
		{"ulaşılamıyor", full, on, status(unreachable, "unreachable", 0), podEventsUnavailable, "unreachable", 9},
		{"CA tanınmıyor", full, on, status(unreachable, "unknown_ca", 0), podEventsUnavailable, "tls", 9},
		{"sertifika adı", full, on, status(unreachable, "cert_host", 0), podEventsUnavailable, "tls", 9},
		{"sertifika süresi", full, on, status(unreachable, "cert_expired", 0), podEventsUnavailable, "tls", 9},
		{"TLS değil", full, on, status(unreachable, "not_tls", 0), podEventsUnavailable, "tls", 9},
		{"DNS", full, on, status(unreachable, "dns", 0), podEventsUnavailable, "unreachable", 9},
		{"zaman aşımı", full, on, status(unreachable, "timeout", 0), podEventsUnavailable, "unreachable", 9},
		{"reddedildi", full, on, status(unreachable, "refused", 0), podEventsUnavailable, "unreachable", 9},
		{"bozuk token", full, on, status(unreachable, "bad_token", 0), podEventsUnavailable, "waiting", 9},
		{"bozuk CA", full, on, status(unreachable, "bad_ca", 0), podEventsUnavailable, "waiting", 9},
		{"sunucu hata veriyor", full, on, status(unreachable, "api_error", 0), podEventsUnavailable, "api_error", 9},
		{"yanlış adres", full, on, status(unreachable, "redirect", 0), podEventsUnavailable, "api_error", 9},
		{"ClickHouse okunamıyor", full, on, status(k8sevents.StateWaiting, "store", 0), podEventsUnavailable, "store", 9},
		{"ClickHouse yazılamıyor", full, on, failing, podEventsUnavailable, "store", 9},
		{"referans çözülmedi", full, on, status(k8sevents.StateWaiting, "token_ref", 0), podEventsUnavailable, "waiting", 9},
		{"dinleniyor", full, on, listening, podEventsOK, "", 9},
	} {
		got := podEventsReadingOf(c.access, c.cur, c.st, "c", now.Add(-time.Hour), now, now)
		if want := (podEventsReading{State: c.state, Reason: c.reason, Since: c.since, RetentionDays: 1.5}); got != want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if got := podEventsReadingOf(full, on, listening, "c", now.Add(-150*time.Minute), now, now); !got.Dropped || got.State != podEventsOK {
		t.Errorf("aralıktaki kayıp söylenmeli: %+v", got)
	}
}

type fakePodEvents struct {
	err   error
	calls [][]string
}

func (f *fakePodEvents) K8sObjectEvents(_ context.Context, cluster, ns, kind, name string, _, _ time.Time) ([]chstore.K8sObjectEvent, bool, error) {
	f.calls = append(f.calls, []string{cluster, ns, kind, name})
	return []chstore.K8sObjectEvent{{Type: "Warning", Reason: "BackOff", Count: 9, Last: time.Unix(0, 200)}}, true, f.err
}

func TestPodEventsRoute(t *testing.T) {
	prevOf, prevCur := podEventsStoreOf, chstore.CurrentK8sEvents()
	t.Cleanup(func() { podEventsStoreOf = prevOf; chstore.SetK8sEvents(prevCur) })
	chstore.SetK8sEvents(chstore.K8sEventsState{Settings: chstore.K8sEventsSettings{Enabled: true}, TableReady: true})
	f := &fakePodEvents{}
	podEventsStoreOf = func(*Server) podEventsStore { return f }
	s := &Server{thanos: kubeThanos(), cache: cachetest.NewMem(), l1: newL1Cache(16), stats: newCacheStats()}
	k8sevents.PublishStatus(context.Background(), s.cache, &k8sevents.Status{UpdatedAt: time.Now(),
		Clusters: []k8sevents.ClusterStatus{{ID: "c-aaaaaaaa", State: k8sevents.StateListening}}})
	mux := http.NewServeMux()
	s.registerPodEventsRoutes(mux)
	get := func(entity string) (int, podEventsResponse) {
		w := rulesDo(mux, "GET", "/api/clusters/pods/events?entity="+entity, "", auth.RoleViewer, "")
		var out podEventsResponse
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, _ := get("service:x"); code != http.StatusBadRequest {
		t.Errorf("pod olmayan kimlik → %d", code)
	}
	if _, out := get("pod:span-degeri/shop/checkout-1"); out.State != podEventsNotConfigured || out.Events == nil || len(f.calls) != 0 {
		t.Errorf("kayıtsız cluster sorgu atmamalı: %+v %v", out, f.calls)
	}
	code, out := get("pod:c-aaaaaaaa/shop/checkout-1")
	if code != http.StatusOK || out.State != podEventsOK || !out.Truncated || len(out.Events) != 1 || out.Events[0].First != 0 || out.Events[0].Last != 200 {
		t.Errorf("%d %+v", code, out)
	}
	if got := f.calls[0]; got[0] != "c-aaaaaaaa" || got[1] != "shop" || got[2] != "Pod" || got[3] != "checkout-1" {
		t.Errorf("sorgu %v", got)
	}
	// Erişimi kapatılmış cluster'ın eski kayıtları yine görünür.
	if _, out := get("pod:c-bbbbbbbb/shop/checkout-1"); out.State != podEventsNotConfigured || len(out.Events) != 1 {
		t.Errorf("%+v", out)
	}
	// Aralığın tamamı silinmiş dönemdeyse sorgu atılmaz; From saklama sınırında kalır.
	n, old := len(f.calls), time.Now().Add(-30*24*time.Hour)
	if _, out := get(fmt.Sprintf("pod:c-aaaaaaaa/shop/checkout-1&from=%d&to=%d", old.UnixNano(), old.Add(time.Hour).UnixNano())); len(f.calls) != n || out.RetentionDays != 14 || out.From != out.To || out.Events == nil {
		t.Errorf("%+v %d", out, len(f.calls)-n)
	}
	if _, out := get(fmt.Sprintf("pod:c-aaaaaaaa/shop/checkout-1&from=%d&to=%d", old.UnixNano(), time.Now().UnixNano())); time.Since(time.Unix(0, out.From)) > 14*24*time.Hour+2*time.Minute {
		t.Errorf("from saklama süresine kısalmalı: %+v", out)
	}
	f.err = errors.New("timeout")
	if code, _ := get("pod:c-aaaaaaaa/shop/baska"); code < 500 {
		t.Errorf("okuma hatası boş liste gibi görünmemeli: %d", code)
	}
}
