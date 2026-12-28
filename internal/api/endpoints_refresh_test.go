package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// 2026-12-28 — /endpoints kimse bakmasa da 25 saniyede bir baştan okunuyordu.

func endpointsDefaultQuery(now time.Time) chstore.EndpointsQuery {
	return chstore.EndpointsQuery{From: now.Add(-3 * time.Hour), To: now, Limit: 100, Sort: "calls", Dir: "desc", Entry: chstore.EntryHTTP}
}

// Sonucu değiştiren her girdi anahtarı değiştirmeli; geniş ya da dar görünümler
// saklanan yola hiç girmemeli.
func TestEndpointsStatusKeyCoversInputs(t *testing.T) {
	now := time.Now()
	base := endpointsDefaultQuery(now)
	key, ok := endpointsStatusKey(base, now)
	if !ok {
		t.Fatal("varsayılan görünüm saklanan yolda olmalı")
	}
	later := base
	later.From, later.To = base.From.Add(25*time.Second), base.To.Add(25*time.Second)
	if k, ok := endpointsStatusKey(later, now.Add(25*time.Second)); !ok || k != key {
		t.Error("kayan pencere aynı anahtarı okumalı")
	}
	seen := map[string]string{key: "varsayılan"}
	for name, f := range map[string]func(*chstore.EndpointsQuery){
		"sınır":   func(q *chstore.EndpointsQuery) { q.Limit = 50 },
		"sıra":    func(q *chstore.EndpointsQuery) { q.Sort = "errors" },
		"yön":     func(q *chstore.EndpointsQuery) { q.Dir = "asc" },
		"şekil":   func(q *chstore.EndpointsQuery) { q.BySignature = true },
		"pencere": func(q *chstore.EndpointsQuery) { q.From = now.Add(-time.Hour) },
	} {
		q := base
		f(&q)
		k, ok := endpointsStatusKey(q, now)
		if !ok || seen[k] != "" {
			t.Errorf("%s: anahtar %q (ok=%v), %q ile çakışıyor", name, k, ok, seen[k])
		}
		seen[k] = name
	}
	for name, f := range map[string]func(*chstore.EndpointsQuery){
		"servis":         func(q *chstore.EndpointsQuery) { q.Service = "a" },
		"arama":          func(q *chstore.EndpointsQuery) { q.Search = "a" },
		"tam yol":        func(q *chstore.EndpointsQuery) { q.OnlyPaths = []string{"/"} },
		"ortam":          func(q *chstore.EndpointsQuery) { q.Env = "uat" },
		"cluster":        func(q *chstore.EndpointsQuery) { q.Cluster = "c1" },
		"rpc":            func(q *chstore.EndpointsQuery) { q.Entry = chstore.EntryRPC },
		"uzun liste":     func(q *chstore.EndpointsQuery) { q.Limit = 500 },
		"uzun pencere":   func(q *chstore.EndpointsQuery) { q.From = now.Add(-24 * time.Hour) },
		"geçmiş pencere": func(q *chstore.EndpointsQuery) { q.From, q.To = now.Add(-5*time.Hour), now.Add(-2*time.Hour) },
	} {
		q := base
		f(&q)
		if k, ok := endpointsStatusKey(q, now); ok {
			t.Errorf("%s: eski yolda kalmalı, anahtar %q", name, k)
		}
	}
}

func TestEndpointsPriorKeyCoversInputs(t *testing.T) {
	now := time.Now().Truncate(time.Minute).Add(5 * time.Second)
	prior := func(f func(*chstore.EndpointsQuery), at time.Time) chstore.EndpointsQuery {
		q := endpointsDefaultQuery(at)
		if f != nil {
			f(&q)
		}
		return endpointsPriorQuery(q, []chstore.EndpointRow{{Service: "a", Path: "/"}})
	}
	key, ok := endpointsPriorKey(prior(nil, now), 1, now)
	if !ok {
		t.Fatal("MV yolu saklanmalı")
	}
	if k, _ := endpointsPriorKey(prior(nil, now.Add(50*time.Second)), 1, now.Add(50*time.Second)); k != key {
		t.Error("aynı dakika içinde ikinci okuma olmamalı")
	}
	if k, _ := endpointsPriorKey(prior(nil, now.Add(time.Minute)), 1, now.Add(time.Minute)); k == key {
		t.Error("sonraki dakikanın kovaları farklı")
	}
	if k, _ := endpointsPriorKey(prior(func(q *chstore.EndpointsQuery) { q.Sort, q.Limit = "errors", 50 }, now), 1, now); k != key {
		t.Error("sıra ve sınır önceki dönemi değiştirmez, görünümler paylaşmalı")
	}
	for name, f := range map[string]func(*chstore.EndpointsQuery){
		"servis":  func(q *chstore.EndpointsQuery) { q.Service = "a" },
		"arama":   func(q *chstore.EndpointsQuery) { q.Search = "a" },
		"şekil":   func(q *chstore.EndpointsQuery) { q.BySignature = true },
		"rpc":     func(q *chstore.EndpointsQuery) { q.Entry = chstore.EntryRPC },
		"pencere": func(q *chstore.EndpointsQuery) { q.From = now.Add(-6 * time.Hour) },
	} {
		if k, ok := endpointsPriorKey(prior(f, now), 1, now); !ok || k == key {
			t.Errorf("%s: anahtar değişmeli (ok=%v)", name, ok)
		}
	}
	if _, ok := endpointsPriorKey(prior(func(q *chstore.EndpointsQuery) { q.Env = "uat" }, now), 1, now); ok {
		t.Error("ham yolun penceresi ns ile kayar, saklanmaz")
	}
}

// Bütün satırların önceki dönemi saklıysa ClickHouse'a gidilmez (store nil:
// gidilseydi panik) ve trafiği olmayan rota delta almaz.
func TestEndpointsPriorRowsServedWithoutRead(t *testing.T) {
	s := &Server{cache: cachetest.NewMem(), stats: newCacheStats()}
	ctx := context.Background()
	eq := endpointsDefaultQuery(time.Now())
	rows := []chstore.EndpointRow{{Service: "a", Path: "/x"}, {Service: "b", Path: "/x"}}
	stored := endpointsPriorMerge(nil, rows, []chstore.EndpointRow{
		{Service: "a", Path: "/x", Calls: 7, Errors: 1, AvgMs: 2.5, P99Ms: 9}, {Service: "b", Path: "/sorulmadı", Calls: 3},
	})
	if m := endpointsPriorMissing(stored, append(rows, chstore.EndpointRow{Service: "c", Path: "/x"})); len(m) != 1 || m[0].Service != "c" {
		t.Fatalf("yalnız yeni rota eksik sayılmalı: %+v", m)
	}
	key, _ := endpointsPriorKey(endpointsPriorQuery(eq, rows), len(rows), time.Now())
	s.endpointsBlobSet(key, stored, endpointsPriorTTL)
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var back []endpointsPriorValue
		if s.endpointsBlobGet(ctx, key, &back) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("ara değer yazılmadı")
		}
	}
	got, err := s.endpointsPriorRows(ctx, eq, rows)
	if err != nil {
		t.Fatal(err)
	}
	if want := []chstore.EndpointRow{{Service: "a", Path: "/x", Calls: 7, Errors: 1, AvgMs: 2.5, P99Ms: 9}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

// Bakan yokken liste 2 dakikada bir, biri bakınca yine her tikte tazelenir;
// iz podlar arasında geçerli.
func TestEndpointsWarmSlowsDownWhenNobodyWatches(t *testing.T) {
	i := slices.IndexFunc(pageWarmRegistry, func(p pageWarmPage) bool { return p.Name == "endpoints" })
	if i < 0 || pageWarmRegistry[i].IdleEvery != pageWarmIdleEvery {
		t.Fatal("endpoints seyrek aralık taşımalı")
	}
	for _, p := range pageWarmRegistry {
		if p.IdleEvery > 0 && p.Name != "endpoints" {
			t.Errorf("%s: seyrek aralık yalnız endpoints'te kararlaştırıldı", p.Name)
		}
	}
	pageWarmVisitSeen.Clear()
	t.Cleanup(pageWarmVisitSeen.Clear)
	mem, ctx, now := cachetest.NewMem(), context.Background(), time.Now()
	s := &Server{cache: mem}
	if s.pageWatched(ctx, "endpoints", now) {
		t.Fatal("hiç açılmadı")
	}
	r := httptest.NewRequest(http.MethodGet, "/api/endpoints", nil)
	s.notePageVisit(r.WithContext(withPageWarm(ctx, &pageWarmOpts{})), "endpoints")
	if s.pageWatched(ctx, "endpoints", now) {
		t.Fatal("ısıtıcının isteği bakan sayılmamalı")
	}
	s.notePageVisit(r, "endpoints")
	if !s.pageWatched(ctx, "endpoints", now) {
		t.Fatal("bakan pod hemen bilmeli")
	}
	pageWarmVisitSeen.Clear() // öbür pod: yalnız Redis ortak
	for end := time.Now().Add(2 * time.Second); !s.pageWatched(ctx, "endpoints", now); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("öbür pod'daki bakan görülmedi")
		}
	}
	if s.pageWatched(ctx, "endpoints", now.Add(pageWarmWatchFor+2*time.Second)) {
		t.Fatal("bakan gidince seyrekleşmeli")
	}
	_ = mem.Set(ctx, pageWarmVisitPrefix+"endpoints", []byte("1"), time.Hour)
	if !s.pageWatched(ctx, "endpoints", now) {
		t.Fatal("eski sürümün izinde zaman yok: eski hız")
	}
	mem.Down.Store(true)
	if !s.pageWatched(ctx, "endpoints", now) {
		t.Fatal("Redis okunamıyorsa eski hız")
	}
}

func TestPageWarmIdleAge(t *testing.T) {
	mem := cachetest.NewMem()
	s := &Server{cache: mem, l1: newL1Cache(8), stats: newCacheStats()}
	calls := 0
	fn := func(context.Context) (any, error) { calls++; return []int{calls}, nil }
	put := func(age time.Duration) {
		env, _ := encodeEnvelope([]byte(`[0]`), "", time.Now().Add(-age))
		_ = mem.Set(context.Background(), l2ValueKey("endpoints:v2:t"), env, time.Hour)
	}
	for _, c := range []struct {
		age, every time.Duration
		tier       string
	}{
		{100 * time.Second, pageWarmIdleEvery, "WARM-FRESH"},
		{100 * time.Second, 0, "WARM"},
		{125 * time.Second, pageWarmIdleEvery, "WARM"},
	} {
		put(c.age)
		ctx := withPageWarm(context.Background(), &pageWarmOpts{tick: pageWarmTick, every: c.every})
		if _, tier, err := s.cachedJSON(ctx, "endpoints:v2:t", 30*time.Second, false, fn); err != nil || tier != c.tier {
			t.Errorf("yaş %v aralık %v: %s (%s beklendi) %v", c.age, c.every, tier, c.tier, err)
		}
	}
	// Seyrek aralık, bayat servis ufkunun içinde: ilk açan kişi beklemez.
	if staleHorizon("endpoints:v2:t", 30*time.Second) < 2*pageWarmIdleEvery {
		t.Error("seyrek ısıtılan liste süresi dolmadan yenilenmeli")
	}
}

// Tik, bakan yokken genç listeyi hesaplamaz; Redis'siz kurulumda (ısıtılan
// 5 saniyede düşer) sayfayı hiç ısıtmaz; biri bakınca ikisinde de hesaplar.
func TestPageWarmTickHonoursWatchers(t *testing.T) {
	saved := pageWarmRegistry
	pageWarmVisitSeen.Clear()
	t.Cleanup(func() { pageWarmRegistry = saved; pageWarmVisitSeen.Clear() })
	calls := 0
	pageWarmRegistry = []pageWarmPage{{Name: "endpoints", Job: "test", IdleEvery: pageWarmIdleEvery,
		Requests: func(time.Time, time.Time, string) []pageWarmReq {
			return []pageWarmReq{{Route: "GET /api/endpoints", Handle: func(s *Server, w http.ResponseWriter, r *http.Request) {
				s.serveCached(w, r, "endpoints:v2:t", 30*time.Second, func(context.Context) (any, error) { calls++; return calls, nil })
			}}}
		}}}
	noop, _ := cache.NewNoop()
	mem := cachetest.NewMem()
	env, _ := encodeEnvelope([]byte(`0`), "", time.Now().Add(-100*time.Second))
	_ = mem.Set(context.Background(), l2ValueKey("endpoints:v2:t"), env, time.Hour)
	for name, c := range map[string]cache.Cache{"redis": mem, "redis'siz": noop} {
		s := &Server{cache: c, l1: newL1Cache(8), stats: newCacheStats()}
		pageWarmVisitSeen.Clear()
		calls = 0
		if s.pageWarmTickRun(0, time.Now()); calls != 0 {
			t.Errorf("%s: bakan yokken %d hesap", name, calls)
		}
		pageWarmVisitSeen.Store("endpoints", time.Now())
		mem.Advance(pageWarmTick) // tik claim'i düşsün
		if s.pageWarmTickRun(1, time.Now()); calls != 1 {
			t.Errorf("%s: biri bakarken %d hesap (1 beklendi)", name, calls)
		}
	}
}

// Açık sayfa kendiliğinden bu aralıkla yeniler; bakan sayılma süresi onu
// kapsamazsa açık sekme "kimse yok" sanılır.
func TestPageWarmWatchForCoversPageRefresh(t *testing.T) {
	b, err := os.ReadFile("../../frontend/src/lib/autoRefresh.ts")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "export const DEFAULT_REFRESH_SEC = 300;") {
		t.Error("varsayılan yenileme değişti: pageWarmWatchFor'u gözden geçir")
	}
	if pageWarmWatchFor <= 300*time.Second+pageWarmEnvNoteGap {
		t.Error("bakan sayılma süresi yenileme + iz aralığından uzun olmalı")
	}
}
