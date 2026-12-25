package opampsrv

import (
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/opamp"
)

// rollout.go — kademeli yayılma (operatör, 2026-12-25): ortam, fleet ya da
// genel kapsamlı yayın bütün Collector'ları aynı anda yeniden başlatmaz, her
// ajan yeni ayarı 0–ConfigSpread arasında kendi gecikmesiyle alır.
//
// Bekletme sunucudadır: ajan ayarı tek yerden (offerLocked) alır ve gövde her
// denemede o anki katmanlardan çözülür. Bekleyen şey bir gövde değil yalnız bir
// andır; araya giren yeni yayın kendiliğinden geçerli olur, kopan ya da pod
// değiştiren ajan da yeniden bağlanınca güncel ayarı hemen alır. Ajanda
// bekletme, ajanın "aldım" ile "uyguladım" arasında yeni bir durum, sunucuda
// yeniden gönderim istisnası ve eski ajanlar için ayrı yol isterdi.
//
// Beklerken DesiredHash değişmez: ekranda durum "pending" (Bekliyor).

// holdTick — bekleyenler bundan sık uyandırılmaz (5000 ajan / 60 sn).
const holdTick = 250 * time.Millisecond

// holdLocked — a.mu tutulurken: bu ayar şimdi gönderilmesin mi? Beklemeyenler:
// bağlantının ilk ayarı, host katmanındaki değişiklik (tek sunucuya yayın,
// "Ajanı kapat / aç") ve sonucu agent: off olan her ayar.
func (s *Server) holdLocked(a *agentState, files map[string]opamp.ConfigFile, hash string, now time.Time) bool {
	first, host := !a.synced, hostBody(files)
	direct := first || host != a.hostBody
	a.synced, a.hostBody = true, host
	if direct || hash == "" || hash == a.row.DesiredHash || hash == a.row.AppliedHash || agentOff(files) {
		a.holdUntil = time.Time{}
		return false
	}
	if a.holdUntil.IsZero() {
		d := s.rolloutDelay(a)
		if d <= 0 {
			return false
		}
		a.holdUntil = now.Add(d)
	}
	// Araya giren yeni yayın süreyi baştan başlatmaz: sık yayın ajanı aç
	// bırakmasın.
	if now.Before(a.holdUntil) {
		return true
	}
	a.holdUntil = time.Time{}
	return false
}

// rolloutDelay — ajanın payı; UID'ye göre sabittir, bütün pod'larda aynıdır.
// HTTP ajanı ayrıca poll'unu bekler, payı o kadar kısadır.
func (s *Server) rolloutDelay(a *agentState) time.Duration {
	span := s.opt.ConfigSpread
	if a.row.Transport == "http" {
		span -= s.opt.HTTPPoll
	}
	if span <= 0 {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(a.uid))
	return time.Duration(h.Sum64() % uint64(span))
}

func hostBody(files map[string]opamp.ConfigFile) string {
	for k, f := range files {
		if strings.HasPrefix(k, "80-host-") {
			return string(f.Body)
		}
	}
	return ""
}

// agentOff — ajanın birleştirmesiyle aynı sıra: son sözü olan katman kazanır.
func agentOff(files map[string]opamp.ConfigFile) bool {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	off := false
	for _, k := range keys {
		if in, err := opamp.ParseIntent(files[k].Body); err == nil && in.Agent != "" {
			off = in.Agent == "off"
		}
	}
	return off
}
