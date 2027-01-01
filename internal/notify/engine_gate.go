package notify

// engine_gate.go — Problem motoru v2 `on` kipindeyken sahiplendiği eski ailelerin
// açılış bildirimi düşer (docs/anomaly/problem-motoru-v2.md §5). Satır yazılmaya
// devam eder; düşen açılış kaydedilir, motor kapatılınca hâlâ açık ve v2'nin
// bildirmediği satırlar bir kez bildirilir (problemengine/standdown.go).
// Motorun bildirim anahtarı kapalıysa tersi olur: eski aileler bugünkü gibi gider,
// pm: satırları hiçbir kanala gitmez; yerine "gönderilirdi" kaydı düşer.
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

// recordEngineWould — bildirimi kapalı motorun göndereceği açılış ya da yükseliş.
// Gönderim sayılmaz (channel_kind 'policy'); bakım ve susturma düşülmemiştir.
func (n *Notifier) recordEngineWould(ctx context.Context, p chstore.Problem) {
	if p.Status != "open" || n.store == nil && n.shadow.sink == nil {
		return
	}
	code := chstore.EngineWouldSend
	if IsRefire(ctx) {
		code = chstore.EngineWouldRaise
	}
	row := chstore.NotificationLog{ChannelKind: chstore.NotifyShadowChannelKind, ChannelName: "engine", Subject: alertTitle(p),
		BodyPreview: preview(p.Description, 200), RelatedKind: chstore.NotifyShadowRelatedKind, RelatedID: p.ID, Error: code}
	put := n.shadow.sink
	if put == nil {
		put = n.store.InsertNotificationLog
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := put(wctx, row); err != nil {
		log.Printf("[notify] Problem motoru: \"gönderilirdi\" kaydı yazılamadı %s: %v", p.ID, err)
	}
}

// engineGate — false: bu bildirim gitmez (v2 veriyor ya da v2'nin bildirimi kapalı).
func (n *Notifier) engineGate(ctx context.Context, p chstore.Problem) bool {
	if chstore.IsEngineProblem(p.RuleID) {
		if !chstore.EngineMuted() {
			return true
		}
		n.recordEngineWould(ctx, p)
		return false
	}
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
