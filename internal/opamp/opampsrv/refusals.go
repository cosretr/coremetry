package opampsrv

import (
	"sync"
	"time"
)

// refusals.go — kapanmış bir paketin token'ıyla durmadan yeni sunucu denenirse
// denemeler yavaşlatılır; yoksa her deneme ortak kabul kovasını, bir CH
// okumasını ve RejectHold boyunca bir bağlantı yerini harcardı.
//
// Paket kapandıktan sonra da eklenmiş sunucular aynı token'la bağlanır. Bu
// yüzden tümden kapatılmaz: dakikada refuseFree geri çevirmeye kadar sınır
// yoktur, aşılınca yalnız o paket saniyede refuseRate yeni bağlantıya iner.
// Bağlı sunuculara dokunulmaz.
const (
	refuseFree = 20
	refuseRate = 5
)

type refusals struct {
	mu   sync.Mutex
	pkgs map[string]*refusal
}

type refusal struct {
	since     time.Time // içinde bulunulan dakikanın başı
	n         int
	prev      int // önceki dakikada
	throttled *tokenBucket
}

func (r *refusal) roll(now time.Time) {
	switch age := now.Sub(r.since); {
	case age >= 2*time.Minute:
		r.since, r.n, r.prev = now, 0, 0
	case age >= time.Minute:
		r.since, r.n, r.prev = r.since.Add(time.Minute), 0, r.n
	}
}

// note — bu paketle bir sunucu geri çevrildi.
func (r *refusals) note(id string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.pkgs[id]
	if p == nil {
		if r.pkgs == nil {
			r.pkgs = map[string]*refusal{}
		}
		p = &refusal{since: now, throttled: newTokenBucket(refuseRate, refuseRate)}
		r.pkgs[id] = p
	}
	p.roll(now)
	p.n++
}

// allow — kapanmış paketin yeni bir denemesi şimdi ele alınsın mı.
func (r *refusals) allow(id string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.pkgs[id]
	if p == nil {
		return true
	}
	p.roll(now)
	return max(p.n, p.prev) <= refuseFree || p.throttled.allow(now)
}

// known — UID bu pod'da zaten izleniyor.
func (s *Server) known(uid string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.http[uid] != nil || s.byUID[uid] != nil
}
