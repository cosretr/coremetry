package api

// service_bundle.go — GET /api/services/{name}/bundle: servis sayfasının açılış
// okuması (servis özeti, Problem'ler, operasyonlar, sürümler, giriş endpoint'leri)
// tek yanıtta, ClickHouse'a paralel. v0.10.2721'de api.go'dan taşındı.
//
// Bir bölüm düşünce ötekiler yine gelir; düşen bölümün adı `failed`dadır. Adı
// yazılmadan boş liste dönmek ekranda "operasyon yok" diye okunuyordu. Eksik
// yanıt önbelleğe girmez: 60 sn boyunca eksik kalırdı; bayat tam yanıtı da ezmez.
//
// `deploys` listede olmaz: o bölüm bilerek beklenmez (serviceDeploysNonBlocking),
// soğuk açılışta boş gelmesi hata değildir.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("service-bundle", (*Server).registerServiceBundleRoutes) }

func (s *Server) registerServiceBundleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/services/{name}/bundle", s.getServiceBundle)
}

// serviceBundleReads — paketin dört okuması (*chstore.Store; testte sahte).
type serviceBundleReads interface {
	GetServicesQuery(ctx context.Context, q chstore.ServicesQuery) ([]chstore.ServiceSummary, error)
	GetServicesAggFilteredIn(ctx context.Context, from, to time.Time, nameMatch string, serviceIn []string, sort, dir string, limit, offset int) ([]chstore.ServiceSummary, error)
	ListProblems(ctx context.Context, f chstore.ProblemFilter) ([]chstore.Problem, error)
	EnrichProblemsForRead(ctx context.Context, probs []chstore.Problem, lookback time.Duration) []chstore.Problem
	GetOperationSummary(ctx context.Context, service string, since time.Duration, from, to time.Time, normalized bool, env string) ([]chstore.OperationSummary, error)
	GetEndpoints(ctx context.Context, q chstore.EndpointsQuery) ([]chstore.EndpointRow, error)
}

type serviceBundle struct {
	Service    *chstore.ServiceSummary    `json:"service"`
	Problems   []chstore.Problem          `json:"problems"`
	Operations []chstore.OperationSummary `json:"operations"`
	Deploys    []chstore.Deploy           `json:"deploys"`
	// v0.9.377 — giriş span'leri (server + consumer), HTTP + RPC / mesaj birleşik,
	// calls×avg sıralı. Operations client span'lerini de taşır, "endpoint" sayılmaz.
	Endpoints []chstore.EndpointRow `json:"endpoints"`
	// Okunamayan bölümlerin json adları, sıralı; hepsi okunduysa alan yok.
	Failed []string `json:"failed,omitempty"`
}

type serviceBundleQuery struct {
	Service  string
	Since    time.Duration
	From, To time.Time
	Env      string
}

func (s *Server) getServiceBundle(w http.ResponseWriter, r *http.Request) {
	svc := r.PathValue("name")
	if svc == "" {
		writeJSONError(w, http.StatusBadRequest, "service name required")
		return
	}
	q := r.URL.Query()
	since := parseDuration(q.Get("since"), 24*time.Hour)
	from, to := parseTime(q.Get("from")), parseTime(q.Get("to"))
	if from.IsZero() {
		from = time.Now().Add(-since)
	}
	if to.IsZero() {
		to = time.Now()
	}
	// v0.9.1039 — ortam yalnız servis özetini ve operasyonları daraltır (ham span
	// yolu); öteki bölümler bütün ortamlardır. Anahtarda her hâlde durur.
	env := strings.TrimSpace(q.Get("env"))

	s.serveCached(w, r, serviceBundleKey(svc, q.Get("since"), from, to, env), 60*time.Second, func(ctx context.Context) (any, error) {
		out := buildServiceBundle(ctx, s.store, serviceBundleQuery{Service: svc, Since: since, From: from, To: to, Env: env},
			func(ctx context.Context) []chstore.Deploy { return s.serviceDeploysNonBlocking(ctx, svc, from, to) })
		return out.cacheable(), nil
	})
}

// serviceBundleKey — SAF. Pencere cacheBucket ile: "son 1 saat" ham başlangıç /
// bitişle her istekte yeni anahtar üretiyordu ve önbellek (listede üzerine gelince
// yapılan ön yükleme de) hiç tutmuyordu.
func serviceBundleKey(svc, since string, from, to time.Time, env string) string {
	return fmt.Sprintf("svc-bundle:svc=%s:since=%s:w=%s:env=%s", svc, since, cacheBucket(from, to), env)
}

// cacheable — SAF: eksik yanıt istemciye gider, önbelleğe yazılmaz.
func (b *serviceBundle) cacheable() any {
	if len(b.Failed) > 0 {
		return uncacheable(b)
	}
	return b
}

// buildServiceBundle — bölümleri paralel okur; hata loglanır, bölüm boş kalır ve
// adı Failed'a yazılır.
func buildServiceBundle(ctx context.Context, st serviceBundleReads, q serviceBundleQuery, deploys func(context.Context) []chstore.Deploy) *serviceBundle {
	out := &serviceBundle{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	section := func(name string, read func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := read(); err != nil {
				log.Printf("[svc-bundle] %s %s (env=%q): %v", name, q.Service, q.Env, err)
				mu.Lock()
				out.Failed = append(out.Failed, name)
				mu.Unlock()
			}
		}()
	}

	section("service", func() (err error) {
		out.Service, err = bundleServiceSummary(ctx, st, q)
		return err
	})
	section("problems", func() (err error) {
		out.Problems, err = st.ListProblems(ctx, chstore.ProblemFilter{Service: q.Service, Limit: 50})
		out.Problems = st.EnrichProblemsForRead(ctx, out.Problems, problemDeployLookback) // başlık noktası listedeki önceliği okur
		return err
	})
	section("operations", func() (err error) {
		out.Operations, err = st.GetOperationSummary(ctx, q.Service, q.Since, q.From, q.To, false, q.Env)
		return err
	})
	section("endpoints", func() (err error) {
		out.Endpoints, err = bundleTopEndpoints(ctx, st, q.Service, q.From, q.To)
		return err
	})
	section("deploys", func() error {
		out.Deploys = deploys(ctx)
		return nil
	})
	wg.Wait()
	sort.Strings(out.Failed)
	return out
}

// bundleServiceSummary — servisin özet satırı; pencerede yoksa nil. Özet tablo
// ortam taşımaz, ortam doluyken ham span yolu okunur (/api/services ile aynı).
// Ad TAM eşleşir: alt dize araması daha yoğun "x-worker"ı döndürüp "x"i kaçırıyordu.
func bundleServiceSummary(ctx context.Context, st serviceBundleReads, q serviceBundleQuery) (*chstore.ServiceSummary, error) {
	var list []chstore.ServiceSummary
	var err error
	if q.Env != "" {
		list, err = st.GetServicesQuery(ctx, chstore.ServicesQuery{
			From: q.From, To: q.To, ServiceIn: []string{q.Service}, Env: q.Env,
			Sort: "spanCount", Dir: "desc", Limit: 1,
		})
	} else {
		list, err = st.GetServicesAggFilteredIn(ctx, q.From, q.To, "", []string{q.Service}, "spanCount", "desc", 1, 0)
	}
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == q.Service {
			return &list[i], nil
		}
	}
	return nil, nil
}

// bundleTopEndpoints — giriş-span endpoint listesi (v0.9.377): iki sınırlı özet
// tablo okuması (HTTP + RPC, durum kodu yan okuması yok), calls×avg ile birleşik
// ilk 12. Biri düşerse öteki yine döner, hata da döner.
func bundleTopEndpoints(ctx context.Context, st serviceBundleReads, svc string, from, to time.Time) ([]chstore.EndpointRow, error) {
	var rows []chstore.EndpointRow
	var firstErr error
	for _, entry := range []chstore.EntryKind{chstore.EntryHTTP, chstore.EntryRPC} {
		part, err := st.GetEndpoints(ctx, chstore.EndpointsQuery{
			From: from, To: to, Service: svc, Limit: 12,
			Sort: "totalTime", Dir: "desc", Entry: entry, SkipStatus: true,
		})
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", entry, err)
			}
			continue
		}
		rows = append(rows, part...)
	}
	sort.Slice(rows, func(i, j int) bool {
		ti := float64(rows[i].Calls) * rows[i].AvgMs
		tj := float64(rows[j].Calls) * rows[j].AvgMs
		if ti != tj {
			return ti > tj
		}
		return rows[i].Path < rows[j].Path
	})
	if len(rows) > 12 {
		rows = rows[:12]
	}
	return rows, firstErr
}
