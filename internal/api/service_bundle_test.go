package api

// service_bundle_test.go — v0.10.2721: düşen bölüm yanıtta adıyla durur ve eksik
// yanıt önbelleğe girmez; öteki bölümler etkilenmez. Adlar sentetik.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type fakeBundleReads struct {
	fail     map[string]bool
	services []chstore.ServiceSummary
}

func (f *fakeBundleReads) err(name string) error {
	if f.fail[name] {
		return errors.New(name + " okunamadı")
	}
	return nil
}

// match — deponun kuralı: ad süzgeci alt dize, ServiceIn tam ad; çok span'li önce.
func (f *fakeBundleReads) match(nameMatch string, in []string, limit int) []chstore.ServiceSummary {
	var out []chstore.ServiceSummary
	for _, s := range f.services {
		if strings.Contains(s.Name, nameMatch) && (len(in) == 0 || slices.Contains(in, s.Name)) && len(out) < limit {
			out = append(out, s)
		}
	}
	return out
}

func (f *fakeBundleReads) GetServicesQuery(_ context.Context, q chstore.ServicesQuery) ([]chstore.ServiceSummary, error) {
	return f.match(q.NameMatch, q.ServiceIn, q.Limit), f.err("service")
}

func (f *fakeBundleReads) GetServicesAggFilteredIn(_ context.Context, _, _ time.Time, name string, in []string, _, _ string, limit, _ int) ([]chstore.ServiceSummary, error) {
	return f.match(name, in, limit), f.err("service")
}

func (f *fakeBundleReads) EnrichProblemsForRead(_ context.Context, probs []chstore.Problem, _ time.Duration) []chstore.Problem {
	return chstore.EnrichProblemsWithPriority(probs)
}

func (f *fakeBundleReads) ListProblems(context.Context, chstore.ProblemFilter) ([]chstore.Problem, error) {
	return []chstore.Problem{{ID: "p1"}}, f.err("problems")
}

func (f *fakeBundleReads) GetOperationSummary(context.Context, string, time.Duration, time.Time, time.Time, bool, string) ([]chstore.OperationSummary, error) {
	if err := f.err("operations"); err != nil {
		return nil, err
	}
	return []chstore.OperationSummary{{Name: "GET /items"}}, nil
}

func (f *fakeBundleReads) GetEndpoints(_ context.Context, q chstore.EndpointsQuery) ([]chstore.EndpointRow, error) {
	if q.Entry == chstore.EntryRPC {
		if err := f.err("endpoints"); err != nil {
			return nil, err
		}
	}
	return []chstore.EndpointRow{{Path: "/" + string(q.Entry), Calls: 1, AvgMs: 1}}, nil
}

func bundleOf(f *fakeBundleReads, env string) *serviceBundle {
	to := time.Unix(1_700_000_000, 0)
	return buildServiceBundle(context.Background(), f,
		serviceBundleQuery{Service: "katalog", From: to.Add(-time.Hour), To: to, Env: env},
		func(context.Context) []chstore.Deploy { return nil })
}

func TestServiceBundleNamesFailedSection(t *testing.T) {
	for _, name := range []string{"service", "problems", "operations", "endpoints"} {
		out := bundleOf(&fakeBundleReads{fail: map[string]bool{name: true}, services: []chstore.ServiceSummary{{Name: "katalog"}}}, "")
		if !slices.Equal(out.Failed, []string{name}) {
			t.Errorf("%s düştü, failed = %v", name, out.Failed)
		}
		if _, noStore := out.cacheable().(noStoreResult); !noStore {
			t.Errorf("%s düştü ama yanıt önbelleğe yazılıyor", name)
		}
		if name != "operations" && len(out.Operations) != 1 {
			t.Errorf("%s düşünce operasyonlar da kayboldu", name)
		}
	}
	// İki giriş okumasından biri düşerse öteki yine listelenir.
	if out := bundleOf(&fakeBundleReads{fail: map[string]bool{"endpoints": true}}, ""); len(out.Endpoints) != 1 {
		t.Errorf("sağlam giriş okuması kayboldu: %v", out.Endpoints)
	}
}

func TestServiceBundleCompleteIsCached(t *testing.T) {
	out := bundleOf(&fakeBundleReads{services: []chstore.ServiceSummary{{Name: "katalog"}}}, "")
	if len(out.Failed) != 0 {
		t.Fatalf("hata yokken failed = %v", out.Failed)
	}
	if _, noStore := out.cacheable().(noStoreResult); noStore {
		t.Error("tam yanıt önbelleğe yazılmalı")
	}
	if len(out.Endpoints) != 2 {
		t.Errorf("iki giriş türü birleşmeli: %v", out.Endpoints)
	}
}

// H18 — "katalog" yanında daha yoğun "katalog-worker" varken paket kendi satırını bulur.
func TestServiceBundleFindsExactService(t *testing.T) {
	reads := &fakeBundleReads{services: []chstore.ServiceSummary{{Name: "katalog-worker"}, {Name: "katalog"}}}
	for _, env := range []string{"", "uat"} {
		if out := bundleOf(reads, env); out.Service == nil || out.Service.Name != "katalog" {
			t.Errorf("env=%q: service = %+v", env, out.Service)
		}
	}
}

// H17 — "son 1 saat" aynı dakikada aynı anahtardır; öteki girdiler anahtarı ayırır.
func TestServiceBundleKey(t *testing.T) {
	now := time.Now()
	key := func(from, to time.Time, svc, env string) string { return serviceBundleKey(svc, "", from, to, env) }
	base := key(now.Add(-time.Hour), now, "katalog", "")
	back := now.Add(-25 * time.Second)
	if got := key(back.Add(-time.Hour), back, "katalog", ""); got != base {
		t.Errorf("aynı dakikada anahtar değişti:\n%s\n%s", base, got)
	}
	old := now.Add(-48 * time.Hour)
	for name, other := range map[string]string{
		"süre":           key(now.Add(-2*time.Hour), now, "katalog", ""),
		"geçmiş pencere": key(old.Add(-time.Hour), old, "katalog", ""),
		"servis":         key(now.Add(-time.Hour), now, "katalog-worker", ""),
		"ortam":          key(now.Add(-time.Hour), now, "katalog", "uat"),
	} {
		if other == base {
			t.Errorf("%s anahtarda yok: %s", name, other)
		}
	}
}
