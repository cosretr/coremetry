package api

// Deploy okuması: "sürüyor" ve "okunamadı", "deploy yok"tan ayrılır; şerit
// yanıtı ikisini de söyler (2026-12-31, Problem "Kısa geçmiş" kutusu).

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type deployFillCache struct {
	fakeCache
	mmu sync.Mutex
	kv  map[string][]byte
}

func (c *deployFillCache) Get(_ context.Context, k string) ([]byte, bool, error) {
	c.mmu.Lock()
	defer c.mmu.Unlock()
	v, ok := c.kv[k]
	return v, ok, nil
}

func (c *deployFillCache) Set(ctx context.Context, k string, v []byte, _ time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mmu.Lock()
	defer c.mmu.Unlock()
	c.kv[k] = v
	return nil
}

func waitKey(t *testing.T, c *deployFillCache, k string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if _, ok, _ := c.Get(context.Background(), k); ok {
			return
		}
	}
	t.Fatalf("%s yazılmadı", k)
}

func TestDeploysFromCacheOrFillStates(t *testing.T) {
	c := &deployFillCache{kv: map[string][]byte{}}
	s := &Server{cache: c}
	ctx := context.Background()
	bad := func(context.Context) ([]chstore.Deploy, error) { return nil, errors.New("timeout") }
	good := func(context.Context) ([]chstore.Deploy, error) { return []chstore.Deploy{{Version: "v2"}}, nil }
	never := func(context.Context) ([]chstore.Deploy, error) {
		t.Error("okuma başlatılmamalı")
		return nil, nil
	}

	fill := func(retry bool, read func(context.Context) ([]chstore.Deploy, error)) ([]chstore.Deploy, deploysState) {
		return cachedOrFill(ctx, s, "k", time.Minute, 0, retry, read)
	}
	if d, st := fill(false, bad); st != deploysPending || d != nil {
		t.Fatalf("soğuk: %v %v", d, st)
	}
	waitKey(t, c, "k:fail")
	if _, st := fill(false, never); st != deploysFailed {
		t.Fatalf("hata hatırlanmalı: %v", st)
	}
	// Aynı singleflight yuvası boşalana dek yeniden dene.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		d, st := fill(true, good)
		if st == deploysReady {
			if len(d) != 1 || d[0].Version != "v2" {
				t.Fatalf("hazır: %v", d)
			}
			break
		}
		if st != deploysPending || time.Now().After(end) {
			t.Fatalf("yeniden dene: %v", st)
		}
	}
	// Başarılı okuma, süresi dolmamış hata işaretinden önce gelir.
	if _, st := fill(false, never); st != deploysReady {
		t.Fatalf("başarıdan sonra: %v", st)
	}
}

// v1.0.55 — hızlı okuma ilk yanıtta gelir; yavaş okuma beklemeyi aşınca "sürüyor"
// der ve sonraki soruş onu baştan başlatmaz (kutu 33 sn'ye kadar bekliyordu).
func TestCachedOrFillWait(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		err  error
		want deploysState
	}{{"hazır", nil, deploysReady}, {"hata", errors.New("timeout"), deploysFailed}} {
		s := &Server{cache: &deployFillCache{kv: map[string][]byte{}}}
		v, st := cachedOrFill(ctx, s, "k", time.Minute, 5*time.Second, false, func(context.Context) (string, error) { return "v2", c.err })
		if st != c.want || (st == deploysReady) != (v == "v2") {
			t.Errorf("%s: %q %v", c.name, v, st)
		}
	}

	cache := &deployFillCache{kv: map[string][]byte{}}
	s := &Server{cache: cache}
	release, reads := make(chan struct{}), 0
	slow := func(context.Context) (string, error) { reads++; <-release; return "v3", nil }
	for i := 0; i < 3; i++ {
		if _, st := cachedOrFill(ctx, s, "k", time.Minute, 10*time.Millisecond, false, slow); st != deploysPending {
			t.Fatalf("süren okuma: %v", st)
		}
	}
	close(release)
	waitKey(t, cache, "k")
	if v, st := cachedOrFill(ctx, s, "k", time.Minute, 0, false, slow); v != "v3" || st != deploysReady || reads != 1 {
		t.Fatalf("sonuç saklanmalı, tek okuma: %q %v %d", v, st, reads)
	}
}

func TestAnnotationsBody(t *testing.T) {
	ok, isMap := annotationsBody(nil, false, false, false, nil).(map[string]any)
	if !isMap || len(ok) != 2 {
		t.Fatalf("tam yanıtın şekli değişmemeli: %v", ok)
	}
	failed, isMap := annotationsBody(nil, false, false, true, nil).(map[string]any)
	if !isMap || failed["changesFailed"] != true {
		t.Fatalf("hatalı yanıt işaretli ve önbelleğe yazılır: %v", failed)
	}
	ns, isNS := annotationsBody(nil, false, true, true, nil).(noStoreResult)
	if !isNS {
		t.Fatal("deploy okuması sürerken yanıt önbelleğe yazılmamalı")
	}
	if b := ns.v.(map[string]any); b["changesPending"] != true || b["changesFailed"] != true {
		t.Fatalf("sürüyor + okunamadı: %v", b)
	}
}

func TestChangeAnnotations(t *testing.T) {
	deps := []chstore.Deploy{{Version: "v1", TimeUnixNs: 3}}
	if got := changeAnnotations("orders-api", deps, nil); len(got) != 1 || got[0].Title != "deploy v1" || got[0].Version != "v1" || got[0].TS != 3 {
		t.Fatalf("rollout okunamadıysa deploy satırı kalır: %+v", got)
	}
	res := &chstore.RolloutsResult{Rollouts: []chstore.Rollout{{TimeUnixNs: 9, Kind: "deploy", VersionAfter: "v2"}}}
	if got := changeAnnotations("orders-api", deps, res); len(got) != 2 || got[1].Kind != "rollout" {
		t.Fatalf("iki kaynak: %+v", got)
	}
}
