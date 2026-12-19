package copilot

// provider_gate.go — v0.10.1564 (dış skill denetimi L1, operatör onayı
// 2026-10-29): model sunucusuna giden çağrılara EŞZAMANLILIK KAPISI.
//
// KUSUR: tek GPU'lu yerel model (gemma) sohbeti, ✨ Explain'i ve arka plan
// açıklayıcılarını (problem / exception otomatik açıklaması, AI SRE
// araştırma anlatımı, evalset koşusu) aynı anda alıyordu; copilot.Service'te
// hiçbir sınır yoktu. Arka plan turu GPU'yu doldurduğunda operatörün sohbeti
// sıraya giriyor ya da sunucu 503 dönüyordu.
//
// KARAR — sağlayıcı sunucusu (host) başına ağırlıklı kapı:
//
//   etkileşimli  aynı anda en çok gateInteractiveMax (2026-12-19: profil
//                maxConcurrent ile host başına yükseltilebilir; aynı host'u
//                paylaşan profillerin en büyüğü — hostInteractiveLimits)
//   arka plan    aynı anda en çok gateBackgroundMax; etkileşimli bir çağrı
//                UÇUŞTA ya da BEKLİYORKEN yeni arka plan çağrısı başlamaz
//
// Uçuştaki arka plan çağrısı kesilmez (yarım cevap israftır); yalnız yenisi
// bekler. Sınıf ctx'teki CallMeta.Surface'ten: Ayarlar'ın "arka plan" profil
// grubu (surfaceGroups[SurfaceGroupBackground]) + evalset koşuları; geri
// kalan her şey etkileşimli. Host başına: bulut profili (Anthropic/OpenAI)
// yerel GPU'yu beklemez.
//
// Kapı taşıyıcıda (tracedTransport.RoundTrip): sağlayıcı paketindeki DOKUZ
// HTTP çağrısının hepsi (tek atış, akış, araçlı döngü) cfg.HTTPClient.Do'dan
// geçer ve istemcinin tek kurulum yeri buildCopilotHTTPClient — kapı tek
// yerde, atlanamaz. Akışlı cevapta slot GÖVDE KAPANANA dek tutulur (üretim
// orada sürer). Bekleme isteğin ctx'ine bağlı: istemci zaman aşımı ya da
// iptal bekleyeni de bırakır. Uzun bekleme loga düşer (overload sebebi).

import (
	"context"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	gateInteractiveMax = 2
	gateBackgroundMax  = 1
	// gateWaitLog — bu süreden uzun bekleyen çağrı loglanır.
	gateWaitLog = 2 * time.Second
)

// gateClass — çağrının kapı sınıfı.
type gateClass int

const (
	gateInteractive gateClass = iota
	gateBackground
)

func (c gateClass) String() string {
	if c == gateBackground {
		return "background"
	}
	return "interactive"
}

// gateClassOf — SAF: yüzeyden sınıf. Arka plan = Ayarlar'ın arka plan profil
// grubu + evalset koşuları; bilinmeyen / boş yüzey etkileşimli (yanlış yönde
// hata operatörü bekletmez, arka planı bekletir).
func gateClassOf(surface string) gateClass {
	if strings.HasPrefix(surface, chstore.AICallEvalsetSurfacePrefix) {
		return gateBackground
	}
	for _, s := range surfaceGroups[SurfaceGroupBackground] {
		if surface == s {
			return gateBackground
		}
	}
	return gateInteractive
}

// hostGate — tek sağlayıcı sunucusunun sayaçları.
//
// Etkileşimli bekleyenler SIRAYLA (FIFO) girer: queue bekleyenlerin bilet
// numaraları, geliş sırasıyla. Eskiden slot boşalınca tüm bekleyenler
// uyandırılıyor ve kilidi ilk kapan giriyordu; yeni gelen çağrı (ör. başka
// bir sohbetin bir sonraki döngü turu) da sırayı atlayabiliyordu. Yerel
// QA'da (4 eşzamanlı sohbet) kısa bir kılavuzlu anlatım 56,6 sn slot
// bekledi, aynı anda diğerleri 2–9 sn — bekleme sınırsızdı.
type hostGate struct {
	// interMax — 2026-12-19: bu host'un etkileşimli sınırı; 0 = gateInteractiveMax.
	// Profil kümesinden (hostInteractiveLimits) providerGate.setInteractiveLimits yazar.
	interMax    int
	inter, back int      // uçuşta
	interWait   int      // bekleyen etkileşimli (= len(queue))
	queue       []uint64 // bekleyen etkileşimli biletleri, geliş sırasıyla
	nextTicket  uint64
}

// canStart — SAF: bu sınıf şimdi başlayabilir mi. Etkileşimli için rank,
// çağıranın sıradaki yeri (yeni gelen için len(queue): herkesin arkası);
// önündeki bekleyenler boş slotları önce alır.
func (g *hostGate) canStart(c gateClass, rank int) bool {
	if c == gateBackground {
		return g.back < gateBackgroundMax && g.inter == 0 && g.interWait == 0
	}
	return g.inter+rank < g.interactiveMax()
}

// interactiveMax — yürürlükteki etkileşimli sınır (ayar yoksa gateInteractiveMax).
func (g *hostGate) interactiveMax() int {
	if g.interMax > 0 {
		return g.interMax
	}
	return gateInteractiveMax
}

// rankOf — biletin sıradaki yeri; yoksa -1.
func (g *hostGate) rankOf(ticket uint64) int {
	for i, t := range g.queue {
		if t == ticket {
			return i
		}
	}
	return -1
}

// dequeue — bileti sıradan çıkarır (başladı ya da vazgeçti).
func (g *hostGate) dequeue(ticket uint64) {
	if i := g.rankOf(ticket); i >= 0 {
		g.queue = append(g.queue[:i], g.queue[i+1:]...)
		g.interWait--
	}
}

// providerGate — host → sayaç; durum değişince bekleyenler uyandırılır
// (changed kanalı kapatılıp yenilenir).
type providerGate struct {
	mu      sync.Mutex
	hosts   map[string]*hostGate
	limits  map[string]int // host → etkileşimli sınır (yeni açılan host da alır)
	changed chan struct{}
}

func newProviderGate() *providerGate {
	return &providerGate{hosts: map[string]*hostGate{}, limits: map[string]int{}, changed: make(chan struct{})}
}

// setInteractiveLimits — operatör kararı 2026-12-19: host başına
// etkileşimli sınırı profil kümesinden yazar; listede olmayan host varsayılana
// (gateInteractiveMax) döner. Bir sınır değiştiyse bekleyenler uyandırılır
// (yükselen sınır sıradakileri hemen başlatır; FIFO sırası aynen). Düşen
// sınır uçuştaki çağrıyı kesmez — yalnız yenisi bekler.
func (p *providerGate) setInteractiveLimits(limits map[string]int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := make(map[string]int, len(limits))
	for h, n := range limits {
		if n > 0 {
			next[h] = n
		}
	}
	changed := len(next) != len(p.limits)
	for h, n := range next {
		if p.limits[h] != n {
			changed = true
		}
	}
	p.limits = next
	for h, g := range p.hosts {
		g.interMax = next[h]
	}
	if changed {
		p.broadcastLocked()
	}
}

// gate — süreç-genelinde tek kapı (tüm profiller, host başına sayaç).
var gate = newProviderGate()

func (p *providerGate) host(h string) *hostGate {
	g := p.hosts[h]
	if g == nil {
		g = &hostGate{interMax: p.limits[h]}
		p.hosts[h] = g
	}
	return g
}

// broadcastLocked — bekleyenleri uyandırır. Çağıran mu'yu tutar.
func (p *providerGate) broadcastLocked() {
	close(p.changed)
	p.changed = make(chan struct{})
}

// acquire — slot alır (ctx bitene dek bekler); dönen release TEK kez etkili.
func (p *providerGate) acquire(ctx context.Context, host string, c gateClass) (func(), time.Duration, error) {
	start := time.Now()
	p.mu.Lock()
	g := p.host(host)
	waiting := false
	var ticket uint64
	rank := func() int {
		if waiting {
			return g.rankOf(ticket)
		}
		return len(g.queue) // yeni gelen: sıranın arkası
	}
	for !g.canStart(c, rank()) {
		if c == gateInteractive && !waiting {
			waiting = true
			ticket = g.nextTicket
			g.nextTicket++
			g.queue = append(g.queue, ticket)
			g.interWait++
		}
		ch := p.changed
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			p.mu.Lock()
			if waiting {
				g.dequeue(ticket)
				p.broadcastLocked() // arkadaki etkileşimli / arka plan bekleyeni artık başlayabilir
			}
			p.mu.Unlock()
			return nil, time.Since(start), ctx.Err()
		case <-ch:
		}
		p.mu.Lock()
	}
	if waiting {
		g.dequeue(ticket)
	}
	if c == gateBackground {
		g.back++
	} else {
		g.inter++
	}
	p.mu.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			p.mu.Lock()
			if c == gateBackground {
				g.back--
			} else {
				g.inter--
			}
			p.broadcastLocked()
			p.mu.Unlock()
		})
	}
	return release, time.Since(start), nil
}

// gatedBody — gövde kapanınca (ya da EOF'ta) slotu bırakır.
type gatedBody struct {
	io.ReadCloser
	release func()
}

func (b *gatedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.release()
	}
	return n, err
}

func (b *gatedBody) Close() error {
	err := b.ReadCloser.Close()
	b.release()
	return err
}

// gatedRoundTrip — kapı + taşıyıcı. Hata yolunda slot hemen bırakılır.
func gatedRoundTrip(rt http.RoundTripper, r *http.Request) (*http.Response, error) {
	surface := MetaFromContext(r.Context()).Surface
	c := gateClassOf(surface)
	release, waited, err := gate.acquire(r.Context(), r.URL.Host, c)
	if err != nil {
		log.Printf("[copilot] provider gate: %s call (surface=%q) gave up after %s waiting for a slot on %s: %v",
			c, surface, waited.Round(time.Millisecond), r.URL.Host, err)
		return nil, err
	}
	if waited >= gateWaitLog {
		log.Printf("[copilot] provider gate: %s call (surface=%q) waited %s for a slot on %s (overload)",
			c, surface, waited.Round(time.Millisecond), r.URL.Host)
	}
	resp, err := rt.RoundTrip(r)
	if err != nil {
		release()
		return nil, err
	}
	if resp.Body == nil || resp.Body == http.NoBody {
		release()
		return resp, nil
	}
	resp.Body = &gatedBody{ReadCloser: resp.Body, release: release}
	return resp, nil
}
