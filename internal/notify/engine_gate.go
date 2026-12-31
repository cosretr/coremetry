package notify

// engine_gate.go — Problem motoru v2 `on` kipindeyken sahiplendiği eski ailelerin
// açılış bildirimi düşer (docs/anomaly/problem-motoru-v2.md §5). Satır yazılmaya
// devam eder; düşen açılış kaydedilir, motor kapatılınca hâlâ açık ve v2'nin
// bildirmediği satırlar bir kez bildirilir (problemengine/standdown.go).
// Exception grupları, kullanıcı kuralı, SLO ve öz sağlık bu kapıya takılmaz
// (chstore.EngineOwnsRule).

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// engineSeenMax — bellekteki açılış anahtarı tavanı; dolunca boşaltılır (aynı
// kayıt en çok bir kez daha yazılır, kimliği aynıdır).
const engineSeenMax = 10000

// engineBook — kaydı bu süreçte yazılmış açılışlar: dedektör açık Problem'i her
// tikte yeniden verebilir.
type engineBook struct {
	mu   sync.Mutex
	seen map[string]bool
	put  func(ctx context.Context, d chstore.EngineDropped) error // test kancası; nil = store
}

func (b *engineBook) first(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.seen[key] {
		return false
	}
	if b.seen == nil || len(b.seen) >= engineSeenMax {
		b.seen = map[string]bool{}
	}
	b.seen[key] = true
	return true
}

func (b *engineBook) forget(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.seen, key)
}

// engineGate — false: bildirim v2'nin, bu açılış gitmez.
func (n *Notifier) engineGate(ctx context.Context, p chstore.Problem) bool {
	if p.Status != "open" || !chstore.EngineDropsAlert(p.RuleID) {
		return true
	}
	// Yeniden bildirim (yükseliş) açılış değildir: satır zaten bildirilmişti.
	if p.ID == "" || IsRefire(ctx) {
		return false
	}
	d := chstore.EngineDropped{ProblemID: p.ID, StartedAt: p.StartedAt, At: time.Now().UnixNano()}
	if !n.engine.first(d.Key()) {
		return false
	}
	put := n.engine.put
	if put == nil {
		put = n.store.PutEngineDropped
	}
	var err error
	for try := range 3 { // tek fırsat: açılış çoğu ailede bir daha çağrılmaz
		if try > 0 {
			time.Sleep(time.Duration(try) * 500 * time.Millisecond)
		}
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err = put(wctx, d)
		cancel()
		if err == nil {
			log.Printf("[notify] bildirimi Problem motoru veriyor, eski açılış atlandı: %s · %s", p.ID, p.RuleName)
			return false
		}
	}
	n.engine.forget(d.Key())
	log.Printf("[notify] Problem motoru: atlanan açılış kaydedilemedi %s: %v — motor kapatılırsa bildirilmeyebilir", p.ID, err)
	return false
}
