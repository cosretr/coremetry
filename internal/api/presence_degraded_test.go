package api

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
)

// presence_degraded_test.go — v0.10.2541 (operatör-raporlu: Users sayfasında
// çevrimiçi sayısı aynı dakika içinde 7 ile 40 arasında oynuyordu). Redis
// okuması düşünce sayı sessizce "yalnız bu pod'a gelen kullanıcılar"a iniyordu.
// Artık: tek yeniden deneme, sonra bu pod'un son başarılı okuması (≤ 2 dk).

// flakyPresenceCache — MGET'i çağrı sırasına göre hata verdirir.
type flakyPresenceCache struct {
	cache.Cache
	vals  map[string][]byte
	fail  map[int]bool // çağrı no (1'den) → hata
	calls *int
}

func (f flakyPresenceCache) MGet(_ context.Context, keys []string) ([][]byte, error) {
	*f.calls++
	if f.fail[*f.calls] {
		return nil, errors.New("redis mget: i/o timeout")
	}
	out := make([][]byte, len(keys))
	for i, k := range keys {
		out[i] = f.vals[k]
	}
	return out, nil
}

func newFlakyPresence(t *testing.T, now *time.Time, fail map[int]bool, users ...string) (*presenceTracker, *int) {
	t.Helper()
	calls := 0
	vals := map[string][]byte{}
	for _, u := range users {
		vals[presenceKeyPrefix+u] = []byte(strconv.FormatInt(now.Add(-time.Minute).UnixNano(), 10))
	}
	p := newPresenceTracker(flakyPresenceCache{Cache: cacheOnly(cache.NewNoop()), vals: vals, fail: fail, calls: &calls})
	p.now = func() time.Time { return *now }
	return p, &calls
}

func onlineCount(seen map[string]int64, now time.Time) int {
	n := 0
	for _, ns := range seen {
		if presenceOnline(ns, now.UnixNano()) {
			n++
		}
	}
	return n
}

// Geçici tek hata sayıyı değiştirmez: aynı parça bir kez yeniden denenir.
func TestPresenceReadRetriesOnce(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	p, calls := newFlakyPresence(t, &now, map[int]bool{1: true}, "u1", "u2", "u3")
	got := p.lastSeen(context.Background(), []string{"u1", "u2", "u3", "u4"})
	if n := onlineCount(got, now); n != 3 {
		t.Fatalf("çevrimiçi=%d, istenen 3 (yeniden deneme başarılı): %v", n, got)
	}
	if *calls != 2 {
		t.Fatalf("MGET %d kez çağrıldı, istenen 2 (hata + yeniden deneme)", *calls)
	}
}

// Kalıcı hata: son başarılı okuma kullanılır, sayı pod-yerel alt kümeye düşmez;
// o okuma 2 dakikadan eskiyse kullanılmaz (bayat "çevrimiçi" uydurulmaz).
func TestPresenceReadFallsBackToLastGood(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	ids := []string{"u1", "u2", "u3", "u4"}
	// 1. okuma başarılı; 2. okumanın iki denemesi de hata; 3. okuma da hata.
	p, _ := newFlakyPresence(t, &now, map[int]bool{2: true, 3: true, 4: true, 5: true}, "u1", "u2", "u3")
	p.stamp("") // yerel harita boş: bu pod kimseyi kendi görmedi

	if n := onlineCount(p.lastSeen(context.Background(), ids), now); n != 3 {
		t.Fatalf("ilk okuma çevrimiçi=%d, istenen 3", n)
	}
	now = now.Add(30 * time.Second)
	if n := onlineCount(p.lastSeen(context.Background(), ids), now); n != 3 {
		t.Fatalf("Redis düşükken çevrimiçi=%d, istenen 3 (son başarılı okuma)", n)
	}
	now = now.Add(presenceGoodMaxAge)
	if n := onlineCount(p.lastSeen(context.Background(), ids), now); n != 0 {
		t.Fatalf("son başarılı okuma eskiyince çevrimiçi=%d, istenen 0 (yerel damga yok)", n)
	}
}

// Başarılı okumada "damga yok" da saklanır: çıkış yapan kullanıcı, sonraki
// başarısız okumada eski damgasıyla geri gelmez.
func TestPresenceLastGoodForgetsAbsentUsers(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	calls := 0
	vals := map[string][]byte{presenceKeyPrefix + "u1": []byte(strconv.FormatInt(now.Add(-time.Minute).UnixNano(), 10))}
	fc := flakyPresenceCache{Cache: cacheOnly(cache.NewNoop()), vals: vals, fail: map[int]bool{3: true, 4: true}, calls: &calls}
	p := newPresenceTracker(fc)
	p.now = func() time.Time { return now }

	if got := p.lastSeen(context.Background(), []string{"u1"}); len(got) != 1 {
		t.Fatalf("1. okuma: %v", got)
	}
	delete(vals, presenceKeyPrefix+"u1") // anahtar düştü
	if got := p.lastSeen(context.Background(), []string{"u1"}); len(got) != 0 {
		t.Fatalf("2. okuma (başarılı, damga yok): %v", got)
	}
	if got := p.lastSeen(context.Background(), []string{"u1"}); len(got) != 0 {
		t.Fatalf("3. okuma (hata): eski damga geri geldi: %v", got)
	}
}

// Uyarı satırı dakikada en çok bir kez; sağlıklı okumada hiç.
func TestPresenceWarnThrottle(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	p, _ := newFlakyPresence(t, &now, nil, "u1")
	p.warnDegraded(0, nil, now)
	if !p.warnAt.IsZero() {
		t.Fatal("sağlıklı okumada uyarı zamanı yazılmamalı")
	}
	p.warnDegraded(1, errors.New("x"), now)
	first := p.warnAt
	p.warnDegraded(1, errors.New("x"), now.Add(30*time.Second))
	if !p.warnAt.Equal(first) {
		t.Fatal("bir dakika dolmadan ikinci uyarı")
	}
	p.warnDegraded(1, errors.New("x"), now.Add(presenceWarnEvery))
	if p.warnAt.Equal(first) {
		t.Fatal("bir dakika sonra uyarı yenilenmeli")
	}
}
