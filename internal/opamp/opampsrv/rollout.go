package opampsrv

import (
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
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
// "Ajanı kapat / aç"), geri alma ("Geri al") ve sonucu agent: off olan her ayar.
func (s *Server) holdLocked(a *agentState, files map[string]opamp.ConfigFile, hash, undone string, now time.Time) bool {
	first, host := !a.synced, hostBody(files)
	direct := first || host != a.hostBody || newUndo(a.undone, undone)
	a.synced, a.hostBody, a.undone = true, host, undone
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

// undoneFor — ajana giden, geri alınmış katmanlar ve revizyonları. Yeni bir
// eleman yeni bir geri alma demektir; hatalı yayın ajanlarda bekleyerek kalmasın.
func (c *configSnapshot) undoneFor(t opamp.Target) string {
	var ids []string
	for _, l := range c.layers {
		if c.undone[l.ID] && l.Selector.Matches(t) {
			ids = append(ids, l.ID+"@"+strconv.FormatUint(uint64(c.revs[l.ID]), 10))
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// newUndo — cur, prev'de olmayan bir geri alma taşıyor mu? Kümenin küçülmesi
// (geri alınmış katmana olağan yayın, katmanın kalkması) geri alma değildir.
func newUndo(prev, cur string) bool {
	seen := strings.Split(prev, ",")
	for _, id := range strings.Split(cur, ",") {
		if id != "" && !slices.Contains(seen, id) {
			return true
		}
	}
	return false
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
