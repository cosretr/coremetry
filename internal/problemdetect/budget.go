package problemdetect

// budget.go — dakikalık sorgu tavanı, geri çekilme ve işlerin koşumu (§8b).
// İşler öncelik sırasında verilir; yer yetmeyen o dakika atlanır.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/ml"
)

const (
	maxPerMinute = 8 // VM'e giden HTTP isteği; etiket keşfi ve taban dahil
	maxParallel  = 2
	tickBudget   = 20 * time.Second
	// discoverCost — MetricLabelNamesIn düşerse örnek seriyi de sorar.
	discoverCost = 2
)

// queryTimeout — sorgu başına süre; yalnız test kısaltır.
var queryTimeout = 10 * time.Second

// budget — takvim dakikasında harcanan istek.
type budget struct {
	minute int64
	used   int
}

func (b *budget) usedAt(now time.Time) int {
	if b.minute != now.Unix()/minuteSec {
		return 0
	}
	return b.used
}

func (b *budget) left(now time.Time) int { return maxPerMinute - b.usedAt(now) }

func (b *budget) take(now time.Time, n int) bool {
	if b.left(now) < n {
		return false
	}
	b.minute, b.used = now.Unix()/minuteSec, b.usedAt(now)+n
	return true
}

type waiting struct {
	until time.Time
	n     int
}

// backoff — iş ailesi → bekleme. Kural eski motorunkiyle aynı, bellek ayrı:
// buradaki hata eski dedektörleri bekletmez.
type backoff map[string]*waiting

func (b backoff) active(key string, now time.Time) bool {
	w := b[key]
	return w != nil && now.Before(w.until)
}

func (b backoff) fail(key string, now time.Time) {
	w := b[key]
	if w == nil {
		w = &waiting{}
		b[key] = w
	}
	w.n++
	w.until = now.Add(ml.BackoffFor(w.n))
}

func (b backoff) names(now time.Time) []string {
	var out []string
	for k := range b {
		if b.active(k, now) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// halving — ağır gelen sorgunun bölünmüş kaldığı süre. Süre dolunca sorgu
// yeniden birleşir: tek bir 422 ya da kısa bir VM kesintisi bütçeyi kalıcı
// olarak doldurmaz. Hep ağır gelen sorguda süre katlanır.
type halving struct {
	until time.Time
	n     int
}

const (
	halfFor = 10 * time.Minute
	halfMax = 6 * time.Hour
)

type halvings map[string]*halving

func (h halvings) on(key string, now time.Time) bool {
	x := h[key]
	return x != nil && now.Before(x.until)
}

func (h halvings) set(key string, now time.Time) {
	x := h[key]
	if x == nil || now.Sub(x.until) > halfMax {
		x = &halving{}
		h[key] = x
	}
	x.n++
	x.until = now.Add(min(halfMax, halfFor<<min(x.n-1, 10)))
}

// errTickOver — sorgu tikin süresi bittiği için kesildi: ağır sayılmaz.
var errTickOver = errors.New("tikin süresi bitti")

// job — bir VM işi. read eşzamanlı koşar ve yalnız kendi değişkenine yazar;
// done sırayla çağrılır ve hatayı kendisi çözdüyse (sorgu bölündü) true döner.
type job struct {
	key  string // geri çekilme anahtarı, rapordaki ad
	cost int
	read func(ctx context.Context) error
	done func(err error) (handled bool)
}

// run — tek tik.
type run struct {
	d       *Detector
	now     time.Time
	end     int64          // son tam dakikanın sonu (unix sn)
	keep    int            // etiket tazelemesinin dokunmadığı istek
	hold    int            // exec'in dokunmadığı istek
	latDays map[int64]bool // bölünmüş bağımlılık süresinin okunacak taban saatleri
	empty   int            // son dakikasında hiç satırı gelmeyen aile
	filled  bool           // son dakikada satırı gelen aile var
	skipped []string
	errs    []string
}

func (r *run) fail(msg string) {
	if rs := []rune(msg); len(rs) > 160 {
		msg = string(rs[:160])
	}
	if len(r.errs) < maxErrors && !slices.Contains(r.errs, msg) {
		r.errs = append(r.errs, msg)
	}
}

func (r *run) skip(key string) {
	if !slices.Contains(r.skipped, key) {
		r.skipped = append(r.skipped, key)
	}
}

// turns — dakikanın işleri yere sığmıyorsa sıra her dakika kayar: hep aynı
// iş dışarıda kalmaz.
func (r *run) turns(jobs []job) []job {
	cost := 0
	for _, j := range jobs {
		cost += j.cost
	}
	if len(jobs) == 0 || cost <= r.d.bud.left(r.now)-r.hold {
		return jobs
	}
	k := int(r.end / minuteSec % int64(len(jobs)))
	return append(slices.Clone(jobs[k:]), jobs[:k]...)
}

// exec — sırayla başlatır, en çok maxParallel yan yana. Beklemedeki iş
// atlanmış sayılmaz: Coverage.Backoff'ta görünür.
func (r *run) exec(ctx context.Context, jobs []job) {
	type started struct {
		job
		err error
	}
	var ran []*started
	var wg sync.WaitGroup
	sem := make(chan struct{}, maxParallel)
	for _, j := range jobs {
		if r.d.wait.active(j.key, r.now) {
			continue
		}
		sem <- struct{}{}
		if ctx.Err() != nil || r.d.bud.left(r.now)-r.hold < j.cost || !r.d.bud.take(r.now, j.cost) {
			<-sem
			r.skip(j.key)
			continue
		}
		s := &started{job: j}
		ran = append(ran, s)
		wg.Go(func() {
			defer func() { <-sem }()
			qctx, cancel := context.WithTimeout(ctx, queryTimeout)
			defer cancel()
			s.err = s.read(qctx)
		})
	}
	wg.Wait()
	failed := map[string]bool{} // aynı ailenin iki dakikası düşse de bekleme bir kez büyür
	for _, s := range ran {
		if s.err != nil && ctx.Err() != nil {
			s.err = fmt.Errorf("%w: %v", errTickOver, s.err)
		}
		handled := s.done(s.err)
		if s.err == nil {
			if !failed[s.key] {
				delete(r.d.wait, s.key)
			}
			continue
		}
		r.fail(s.key + ": " + s.err.Error())
		// Tikin süresi bittiği için kesilen sorgu ailenin suçu değildir.
		if !handled && !failed[s.key] && tooHeavy(s.err) {
			failed[s.key] = true
			r.d.wait.fail(s.key, r.now)
		}
	}
}

// hour — yargılanan dakikanın saat başı (unix sn).
func (r *run) hour() int64 { return (r.end - 1) / hourSec * hourSec }
