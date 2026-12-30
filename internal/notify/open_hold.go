package notify

// open_hold.go — açılış bekletmesi (chstore/notify_open_hold.go), enforce
// kipinin kablosu.
//
// notify_policy.openHold:
//
//	off / shadow (varsayılan) → openHoldGate HİÇBİR ŞEY yapmaz: okuma yok,
//	                            yazım yok, defter yok; gönderim bayt bayt
//	                            bugünkü (TestOpenHoldDefaultSendsUnchanged).
//	                            shadow ölçümü replay ucunda okuma anında.
//	enforce                   → bir Problem'in İLK açılış bildirimi
//	                            (P1 / notify-only / yeniden başlama hariç)
//	                            bekletme süresince gönderilmez.
//
// KALICILIK (kayıp yok): bekletilen her açılış için notification_log'a
// SENKRON bir işaret yazılır (channel_kind='policy', error='open_hold:held',
// related_id = problem kimliği). İşaret yazılamazsa bildirim BEKLETİLMEZ,
// anında gider. Bekleyen küme süreç belleğinde DEĞİL: lider kilitli döngü
// (RunOpenHoldLoop, 10 sn) her tikte işaretleri okur, sonlanmamış (released /
// dropped işareti olmayan) her açılış için Problem'i problems tablosundan
// yeniden okur ve kararı verir:
//
//	(bitiş = "held" işareti + holdSec; Problem'in StartedAt'i KULLANILMAZ)
//	bekletme sürüyor             → bekle
//	bırakma anında kapanmış      → gönderme, 'open_hold:dropped' yaz
//	bekletme bitti (ya da P1'e   → SendProblemAlert (tüm mevcut kapılar —
//	çıktı / süre 0'a indi)          bakım, ack, sustur, "problem değil",
//	                                 politika, kanallar — aynen), SONRA
//	                                 'open_hold:released' yaz
//
// Yeniden başlatma / lider değişimi / çökme: işaret CH'de kalır, yeni lider
// bir sonraki tikte bırakır. Gönderim ile "released" yazımı arasında çökme →
// bir sonraki tikte YİNELENEN gönderim (kayıptan iyi). Kip enforce'tan
// çıkarılsa da döngü bekleyenleri bitirir (bekletilmiş açılış yetim kalmaz).
//
// "İlk açılış" Problem kimliği başına: kapıyı bir kez geçen kimliğin sonraki
// açık çağrıları (yükselme / güncelleme) bekletilmez. Bekletme sürerken gelen
// çağrılar bekleyen açılışa katılır (bırakılırken satırın SON hâli gider).
// Yaşam döngüsü "YENİDEN BAŞLADI" diyecekse (konu ≤ 24 sa önce çözüldü)
// bekletilmez; konu okunamazsa da bekletilmez.

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	openHoldLockKey  = "coremetry:lock:notify-open-hold"
	openHoldTick     = 10 * time.Second
	openHoldLookback = 48 * time.Hour // bu süreden uzun kesintide bekleyen işaret okunmaz
	openHoldBatchMax = 200
	openHoldSentTTL  = time.Hour
	openHoldSentMax  = 10000
)

// openHoldReleaseKey — döngünün bıraktığı gönderim; kapı bekletmez.
type openHoldReleaseKey struct{}

// openHoldBook — enforce kipinin süreç-içi yardımcı defteri (kalıcı gerçek
// notification_log işaretlerinde; bu defter yalnız tekrar yazımı önler).
type openHoldBook struct {
	mu   sync.Mutex
	held map[string]int64 // problem kimliği → bekletildiği an (ns)
	sent map[string]int64 // problem kimliği → açılışı kapıyı geçti (ns)
	// drained — kip enforce DEĞİLKEN bir tur bekleyen bulmadı: enforce
	// dışında yeni işaret yazılmaz, sonraki turlar okuma yapmaz (enforce'a
	// dönünce sıfırlanır). Varsayılan kipte döngü boot'ta bir okuma yapar.
	drained bool

	// test kancaları; nil = store / SendProblemAlert
	sink     func(ctx context.Context, e chstore.NotificationLog) error
	thread   func(ctx context.Context, key string) (*chstore.NotifyThread, error)
	markers  func(ctx context.Context, since time.Time) ([]chstore.OpenHoldMarker, error)
	problems func(ctx context.Context, ids []string) ([]chstore.Problem, error)
	send     func(ctx context.Context, p chstore.Problem)
}

// openHoldGate — true = fan-out devam. Yalnız openHold=enforce iken bir şey
// yapar; aksi hâlde ilk satırda döner.
func (n *Notifier) openHoldGate(ctx context.Context, p chstore.Problem) bool {
	if n == nil {
		return true
	}
	pol := chstore.CurrentNotifyPolicy()
	if pol.OpenHold != chstore.NotifyModeEnforce || pol.OpenHoldSec <= 0 {
		return true
	}
	if p.Status != "open" || ctx.Value(openHoldReleaseKey{}) != nil {
		return true
	}
	now := time.Now()
	n.hold.mu.Lock()
	heldAt, isHeld := n.hold.held[p.ID]
	_, passed := n.hold.sent[p.ID]
	n.hold.mu.Unlock()
	if r := maintReleaseOf(ctx); r != nil && !isHeld {
		heldAt = r.m.HeldAt // bakımda atlanan açılış: ilk görülme atlanma anıdır
	}
	if passed && !isHeld {
		return true // ilk açılış gitti: yükselme / güncelleme bekletilmez
	}
	v := chstore.OpenHoldVerdict(chstore.OpenHoldInput{
		RuleID: p.RuleID, Kind: p.Kind, Priority: p.Priority, Opened: true,
		SeenAt: heldAt, HoldSec: pol.OpenHoldSec, // ilk görülme: bekletilmediyse şimdi
	}, now)
	if v != chstore.OpenHoldWait {
		if isHeld {
			// Bekleyen açılış bu çağrıyla gidiyor (P1'e çıktı / süre doldu):
			// döngü ikinci kez göndermesin.
			_ = n.writeOpenHoldMarker(ctx, p, chstore.NotifyOpenHoldReleased, "kapıdan bırakıldı")
		}
		n.markOpenHoldPassed(p.ID, now)
		return true
	}
	if isHeld {
		return false // bekleyen açılışa katıldı
	}
	if n.openHoldReopened(ctx, p, now) {
		n.markOpenHoldPassed(p.ID, now)
		return true
	}
	if err := n.writeOpenHoldMarker(ctx, p, chstore.NotifyOpenHoldHeld,
		fmt.Sprintf("açılış bekletmesi %d sn · öncelik %s", pol.OpenHoldSec, p.Priority)); err != nil {
		log.Printf("[notify] açılış bekletmesi işareti yazılamadı %s: %v — anında gönderiliyor", p.ID, err)
		n.markOpenHoldPassed(p.ID, now)
		return true
	}
	n.hold.mu.Lock()
	if n.hold.held == nil {
		n.hold.held = map[string]int64{}
	}
	n.hold.held[p.ID] = now.UnixNano()
	n.hold.mu.Unlock()
	return false
}

// markOpenHoldPassed — kimliğin açılışı gitti; bekleyen kaydı düşer.
func (n *Notifier) markOpenHoldPassed(id string, now time.Time) {
	n.hold.mu.Lock()
	defer n.hold.mu.Unlock()
	delete(n.hold.held, id)
	if n.hold.sent == nil {
		n.hold.sent = map[string]int64{}
	}
	if len(n.hold.sent) >= openHoldSentMax {
		for k, at := range n.hold.sent {
			if now.UnixNano()-at >= int64(openHoldSentTTL) {
				delete(n.hold.sent, k)
			}
		}
	}
	n.hold.sent[id] = now.UnixNano()
}

// openHoldReopened — yaşam döngüsü bu açılışa "YENİDEN BAŞLADI" der mi
// (konu ≤ 24 sa önce çözülmüş). Konu okunamazsa true (bekletme — bildirim
// kaybetmek fazladan bir mailden kötü). Legacy şablonda konu yok → false.
func (n *Notifier) openHoldReopened(ctx context.Context, p chstore.Problem, now time.Time) bool {
	if chstore.CurrentNotifyPolicy().Template == chstore.NotifyTemplateLegacy {
		return false
	}
	key := threadKey(p)
	n.threads.mu.Lock()
	prev, ok := n.threads.m[key]
	n.threads.mu.Unlock()
	if !ok {
		var err error
		rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		switch {
		case n.hold.thread != nil:
			prev, err = n.hold.thread(rctx, key)
		case n.store != nil:
			prev, err = n.store.GetNotifyThread(rctx, key)
		}
		cancel()
		if err != nil {
			log.Printf("[notify] açılış bekletmesi: konu okunamadı %s: %v — bekletilmiyor", key, err)
			return true
		}
	}
	life, _, _ := nextLifecycle(prev, key, "", p, now)
	return life == LifeReopened
}

// writeOpenHoldMarker — kalıcı işaret (SENKRON; held için hata = bekletme yok).
func (n *Notifier) writeOpenHoldMarker(ctx context.Context, p chstore.Problem, code, body string) error {
	row := chstore.NotificationLog{
		ChannelKind: chstore.NotifyShadowChannelKind,
		ChannelName: "open_hold",
		Subject:     alertTitle(p),
		BodyPreview: preview(body, 200),
		RelatedKind: chstore.NotifyShadowRelatedKind,
		RelatedID:   p.ID,
		OK:          false,
		Error:       code,
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var err error
	switch {
	case n.hold.sink != nil:
		err = n.hold.sink(wctx, row)
	case n.store != nil:
		err = n.store.InsertNotificationLog(wctx, row)
	default:
		err = fmt.Errorf("store yok")
	}
	if err != nil && code != chstore.NotifyOpenHoldHeld {
		log.Printf("[notify] açılış bekletmesi işareti %s yazılamadı %s: %v", code, p.ID, err)
	}
	return err
}

// RunOpenHoldLoop — worker lideri; bekleyen açılışları bırakır / düşürür.
// Kipten bağımsız koşar (enforce'tan çıkılınca bekleyenler yetim kalmasın);
// enforce dışında bekleyen kalmayınca okumayı bırakır (drained). enforce'ta
// tik başına tek, sınırlı notification_log okuması.
func (n *Notifier) RunOpenHoldLoop(ctx context.Context, lock cache.Lock) {
	leader := cache.NewLeaderHolder(lock, openHoldLockKey, cache.LeaderTTL(time.Minute))
	leader.Start(ctx)
	t := time.NewTicker(openHoldTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if leader.IsLeader() {
				tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				n.openHoldTick(tctx, time.Now())
				cancel()
			}
		}
	}
}

// openHoldTick — bir tur.
func (n *Notifier) openHoldTick(ctx context.Context, now time.Time) {
	if n == nil {
		return
	}
	enforce := chstore.CurrentNotifyPolicy().OpenHold == chstore.NotifyModeEnforce
	if enforce {
		n.hold.drained = false
	} else if n.hold.drained {
		return
	}
	var marks []chstore.OpenHoldMarker
	var err error
	switch {
	case n.hold.markers != nil:
		marks, err = n.hold.markers(ctx, now.Add(-openHoldLookback))
	case n.store != nil:
		marks, err = n.store.OpenHoldMarkers(ctx, now.Add(-openHoldLookback))
	default:
		return
	}
	if err != nil {
		log.Printf("[notify] açılış bekletmesi: işaretler okunamadı: %v", err)
		return
	}
	pending := chstore.OpenHoldPendingOf(marks)
	if len(pending) == 0 {
		n.hold.drained = !enforce
		return
	}
	if len(pending) > openHoldBatchMax {
		pending = pending[:openHoldBatchMax] // en eskiler önce; kalan bir sonraki tikte
	}
	ids := make([]string, len(pending))
	for i, pe := range pending {
		ids[i] = pe.ProblemID
	}
	var probs []chstore.Problem
	switch {
	case n.hold.problems != nil:
		probs, err = n.hold.problems(ctx, ids)
	default:
		probs, err = n.store.ListProblems(ctx, chstore.ProblemFilter{IDs: ids, Limit: len(ids)})
	}
	if err != nil {
		log.Printf("[notify] açılış bekletmesi: problemler okunamadı: %v", err)
		return
	}
	byID := make(map[string]chstore.Problem, len(probs))
	for _, p := range probs {
		byID[p.ID] = p
	}
	pol := chstore.CurrentNotifyPolicy()
	for _, pe := range pending {
		p, ok := byID[pe.ProblemID]
		if !ok {
			continue // satır okunamadı: işaret kalır, bir sonraki tik (pencere 48 sa)
		}
		n.openHoldSettle(ctx, p, pe.HeldAt, pol.OpenHoldSec, now)
	}
}

// openHoldSettle — bekleyen bir açılışın kararı ve uygulaması. Bitiş =
// "held" işareti + holdSec (StartedAt'e bakılmaz). Bırakma anında Problem
// kapanmışsa (bitişten önce ya da sonra) DÜŞER: kapanmış bir Problem'in
// açılışı gönderilmez.
func (n *Notifier) openHoldSettle(ctx context.Context, p chstore.Problem, heldAt int64, holdSec int, now time.Time) {
	pp := withPriority(p)
	in := chstore.OpenHoldInput{RuleID: p.RuleID, Kind: p.Kind, Priority: pp.Priority, Opened: true,
		SeenAt: heldAt, HoldSec: holdSec}
	resolved := p.Status == "resolved"
	if resolved {
		if p.ResolvedAt != nil && *p.ResolvedAt > 0 {
			in.ResolvedAt = *p.ResolvedAt
		} else {
			in.ResolvedAt = now.UnixNano() // kapanış anı bilinmiyor: gözlem anı
		}
	}
	v := chstore.OpenHoldVerdict(in, now)
	if v == chstore.OpenHoldWait {
		return
	}
	if v == chstore.OpenHoldDrop || resolved { // kapanmış Problem'in açılışı (ve ÇÖZÜLDÜ'sü) buradan gitmez
		lived := float64(in.ResolvedAt-heldAt) / 1e9
		if err := n.writeOpenHoldMarker(ctx, p, chstore.NotifyOpenHoldDropped,
			fmt.Sprintf("bekletmede kapandı · ilk görülmeden %.0f sn sonra · öncelik %s", lived, pp.Priority)); err == nil {
			n.markOpenHoldPassed(p.ID, now)
		}
		log.Printf("[notify] açılış bekletmesi: %s kapandı (ilk görülmeden %.0f sn sonra) — açılış bildirimi gönderilmedi", p.ID, lived)
		return
	}
	// Bırak: bekletme bitti, Problem açık (ya da P1'e çıktı / süre 0'a indi).
	rctx := context.WithValue(ctx, openHoldReleaseKey{}, true)
	if n.hold.send != nil {
		n.hold.send(rctx, p)
	} else {
		n.SendProblemAlert(rctx, p)
	}
	_ = n.writeOpenHoldMarker(ctx, p, chstore.NotifyOpenHoldReleased, "bekletme bitti · Problem açık")
	n.markOpenHoldPassed(p.ID, now)
}
