package api

// service_bundle_test.go — v0.10.2720: düşen bölüm yanıtta adıyla durur ve eksik
// yanıt önbelleğe girmez; öteki bölümler etkilenmez. Adlar sentetik.

import (
	"context"
	"errors"
	"slices"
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

func (f *fakeBundleReads) GetServicesQuery(_ context.Context, _ chstore.ServicesQuery) ([]chstore.ServiceSummary, error) {
	return f.services, f.err("service")
}

func (f *fakeBundleReads) GetServicesAggFiltered(_ context.Context, _, _ time.Time, _, _, _ string, _, _ int) ([]chstore.ServiceSummary, error) {
	return f.services, f.err("service")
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
