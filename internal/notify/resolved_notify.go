package notify

// resolved_notify.go — v0.10.2578 "ÇÖZÜLDÜ" bildiriminin döngüsü (kural:
// chstore/notify_resolved.go; spec: docs/notify/resolved-notify-spec.md).
//
// notify_policy.resolvedNotify:
//
//	off              → döngü okuma yapmaz.
//	shadow (vars.)   → HİÇBİR ŞEY GÖNDERİLMEZ (TestResolvedNotifyDefaultSendsUnchanged);
//	                   karar notification_log işaretine (channel_kind='policy',
//	                   resolved_notify:would_send / skip_*) + log satırına yazılır.
//	enforce          → ÇÖZÜLDÜ mevcut huniden gider: SendProblemAlert(status=
//	                   resolved) — bakım, sustur, "problem değil", politika
//	                   (mode=enforce'ta resolve:not_opened), konu (R4: e-posta
//	                   In-Reply-To ile açılışın konuşmasına), kanallar aynen.
//	                   Metin mevcut ÇÖZÜLDÜ şablonu, DEĞİŞMEDİ.
//
// Kanca dedektörlerde değil: lider kilitli döngü dakikada bir problems
// tablosundan [şimdi − flap − 30 dk, şimdi − flap) içinde kapanmış satırları
// okur. Böylece bütün kapanış yolları (dedektör, bayat süpürme, toplu
// çözüldü) tek yerden geçer ve flap bekleme süresi kendiliğinden uygulanır.
//
// Tekrar önleme: süreç-içi defter (kimlik → kapanış anı) + kalıcı işaretler
// (kapanıştan sonra yazılmış resolved_notify:* işareti = işlendi). enforce'ta
// gönderim, işaretten ÖNCE: araya giren çökme bir YİNELENEN ÇÖZÜLDÜ üretir
// (kayıptan iyi; open_hold ile aynı yön).
//
// Ekip maili (team_close.go): açılış mailini alan ekip, kanallara giden karardan
// (P3, kanala gitmemiş açılış) bağımsız olarak kapanışı da alır. Borç
// notification_log'dan okunur; mail düşerse yalnız ekibe yeniden denenir.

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
	resolvedNotifyLockKey  = "coremetry:lock:notify-resolved"
	resolvedNotifyTick     = time.Minute
	resolvedNotifyLookback = 30 * time.Minute // yeniden başlatma / lider değişimi payı
	resolvedNotifySendsMax = 30 * 24 * time.Hour
)

// resolvedBook — döngünün süreç-içi defteri + test kancaları.
type resolvedBook struct {
	mu   sync.Mutex
	done map[string]int64 // problem kimliği → işlenen kapanış anı (ns)
	// chans — kanalların kararı verilmiş kapanış; ekip maili yeniden denenirken
	// işaret yazılamamış olsa da kanallara ikinci kez gidilmez.
	chans map[string]int64

	// test kancaları; nil = store / SendProblemAlert
	cands   func(ctx context.Context, from, to time.Time) ([]chstore.Problem, error)
	markers func(ctx context.Context, since time.Time) ([]chstore.OpenHoldMarker, error)
	sends   func(ctx context.Context, ids []string, since time.Time) (map[string]chstore.ResolvedSendFacts, error)
	others  func(ctx context.Context, ruleIDs []string, since time.Time) ([]chstore.Problem, error)
	sink    func(ctx context.Context, e chstore.NotificationLog) error
	send    func(ctx context.Context, p chstore.Problem)
	team    func(ctx context.Context, ids []string) (map[string][]chstore.TeamMailEvent, error)
}

// RunResolvedNotifyLoop — worker lideri; kip off iken tik okuma yapmaz.
func (n *Notifier) RunResolvedNotifyLoop(ctx context.Context, lock cache.Lock) {
	leader := cache.NewLeaderHolder(lock, resolvedNotifyLockKey, cache.LeaderTTL(2*time.Minute))
	leader.Start(ctx)
	t := time.NewTicker(resolvedNotifyTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if leader.IsLeader() {
				tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				n.resolvedNotifyTick(tctx, time.Now())
				cancel()
			}
		}
	}
}

// resolvedNotifyTick — bir tur.
func (n *Notifier) resolvedNotifyTick(ctx context.Context, now time.Time) {
	if n == nil {
		return
	}
	pol := chstore.CurrentNotifyPolicy()
	enforce := pol.ResolvedNotify == chstore.NotifyModeEnforce
	if !enforce && pol.ResolvedNotify != chstore.NotifyModeShadow {
		return
	}
	if n.store == nil && n.res.cands == nil {
		return
	}
	flap := time.Duration(pol.ResolvedNotifyFlapMin) * time.Minute
	hi := now.Add(-flap)
	lo := hi.Add(-resolvedNotifyLookback)

	var cands []chstore.Problem
	var err error
	if n.res.cands != nil {
		cands, err = n.res.cands(ctx, lo, hi)
	} else {
		cands, err = n.store.ResolvedProblemsBetween(ctx, lo, hi)
	}
	if err != nil {
		log.Printf("[notify] ÇÖZÜLDÜ: kapanan problemler okunamadı: %v", err)
		return
	}
	n.res.mu.Lock()
	if n.res.done == nil {
		n.res.done = map[string]int64{}
	}
	if n.res.chans == nil {
		n.res.chans = map[string]int64{}
	}
	for _, m := range []map[string]int64{n.res.done, n.res.chans} { // pencereden düşenler
		for id, r := range m {
			if r < lo.Add(-time.Hour).UnixNano() {
				delete(m, id)
			}
		}
	}
	var pending []chstore.Problem
	settled := map[string]bool{} // kanalların kararı verilmiş; ekip maili borçlu olabilir
	for _, p := range cands {
		if p.ResolvedAt == nil || *p.ResolvedAt <= 0 {
			continue
		}
		if r, ok := n.res.done[p.ID]; ok && r == *p.ResolvedAt {
			continue
		}
		if n.res.chans[p.ID] == *p.ResolvedAt {
			settled[p.ID] = true
		}
		pending = append(pending, p)
	}
	n.res.mu.Unlock()
	if len(pending) == 0 {
		return
	}

	// Kalıcı işaretler: kapanıştan sonra yazılmış işaret = bu kapanış işlendi.
	var marks []chstore.OpenHoldMarker
	if n.res.markers != nil {
		marks, err = n.res.markers(ctx, lo)
	} else {
		marks, err = n.store.ResolvedNotifyMarkers(ctx, lo)
	}
	if err != nil {
		log.Printf("[notify] ÇÖZÜLDÜ: işaretler okunamadı: %v — tur atlandı", err)
		return // güvenli yön: tekrar gönderim riski yerine bir sonraki tik
	}
	last := map[string]chstore.OpenHoldMarker{}
	for _, m := range marks {
		if m.At > last[m.ProblemID].At {
			last[m.ProblemID] = m
		}
	}
	keep := pending[:0]
	for _, p := range pending {
		if m := last[p.ID]; m.At >= *p.ResolvedAt {
			if !enforce || m.Code != chstore.NotifyResolvedSent && m.Code != chstore.NotifyResolvedSkipP3 {
				n.markResolvedDone(p.ID, *p.ResolvedAt)
				continue
			}
			settled[p.ID] = true
		}
		keep = append(keep, p)
	}
	pending = keep
	if len(pending) == 0 {
		return
	}

	ids := make([]string, 0, len(pending))
	ruleSet := map[string]bool{}
	var rules []string
	since := now
	for _, p := range pending {
		ids = append(ids, p.ID)
		if p.RuleID != "" && !ruleSet[p.RuleID] {
			ruleSet[p.RuleID] = true
			rules = append(rules, p.RuleID)
		}
		if st := time.Unix(0, p.StartedAt); p.StartedAt > 0 && st.Before(since) {
			since = st
		}
	}
	since = since.Add(-time.Minute)
	if floor := now.Add(-resolvedNotifySendsMax); since.Before(floor) {
		since = floor
	}
	var sends map[string]chstore.ResolvedSendFacts
	if n.res.sends != nil {
		sends, err = n.res.sends(ctx, ids, since)
	} else {
		sends, err = n.store.ProblemSendFacts(ctx, ids, since)
	}
	if err != nil {
		log.Printf("[notify] ÇÖZÜLDÜ: gönderimler okunamadı: %v — tur atlandı", err)
		return
	}
	var others []chstore.Problem
	if n.res.others != nil {
		others, err = n.res.others(ctx, rules, lo)
	} else {
		others, err = n.store.ResolvedNotifySiblings(ctx, rules, lo)
	}
	if err != nil {
		log.Printf("[notify] ÇÖZÜLDÜ: kardeş problemler okunamadı: %v — tur atlandı", err)
		return
	}

	var teams map[string][]chstore.TeamMailEvent
	if enforce {
		if teams, err = n.teamMailEvents(ctx, ids); err != nil {
			log.Printf("[notify] ÇÖZÜLDÜ: ekip mailleri okunamadı: %v — tur atlandı", err)
			return
		}
	}

	prioCfg := chstore.CurrentProblemPriority()
	for _, p := range pending {
		d := chstore.ResolvedNotifyVerdict(chstore.ResolvedNotifyInput{Problem: p, Sends: sends[p.ID], Others: others,
			FlapMin: pol.ResolvedNotifyFlapMin, Priority: prioCfg}, now)
		if d.Verdict == chstore.ResolvedNotifyWait {
			continue
		}
		code := chstore.ResolvedNotifyMarkerCode(d.Verdict, enforce)
		toChannels := d.Verdict == chstore.ResolvedNotifySend && !settled[p.ID]
		if toChannels && !enforce {
			log.Printf("[notify] ÇÖZÜLDÜ (gölge) gönderilirdi: %s · %s · %s", p.ID, p.RuleName, d.Priority)
		}
		owed := chstore.TeamMailClosing{}
		if enforce && d.Settled {
			owed = chstore.TeamMailClosingOf(teams[p.ID], teamRoutingChannelName, p.StartedAt)
		}
		later := owed.To != "" && now.UnixNano()-owed.FailedAt < int64(teamMailRetryGap)
		if toTeam := owed.To != "" && !later; enforce && (toChannels || toTeam) {
			sctx, tc := ctx, &teamClose{only: !toChannels}
			if toTeam {
				sctx = withTeamClose(ctx, tc)
			}
			if n.res.send != nil {
				n.res.send(sctx, p)
			} else {
				n.SendProblemAlert(sctx, p)
			}
			later = later || tc.retry
			log.Printf("[notify] ÇÖZÜLDÜ gönderildi: %s · %s · %s (kanallar %v, ekip %v)", p.ID, p.RuleName, d.Priority, toChannels, toTeam)
		}
		if code != "" && !settled[p.ID] {
			body := fmt.Sprintf("karar %s · öncelik %s · kapanış %s", d.Verdict, d.Priority,
				time.Unix(0, *p.ResolvedAt).UTC().Format(time.RFC3339))
			if d.By != "" {
				body += " · " + d.By
			}
			n.writeResolvedMarker(ctx, p, code, body)
		}
		if !later {
			n.markResolvedDone(p.ID, *p.ResolvedAt)
			continue
		}
		n.res.mu.Lock() // ekip maili sonraki turda yeniden denenir
		n.res.chans[p.ID] = *p.ResolvedAt
		n.res.mu.Unlock()
	}
}

func (n *Notifier) markResolvedDone(id string, resolvedAt int64) {
	n.res.mu.Lock()
	defer n.res.mu.Unlock()
	if n.res.done == nil {
		n.res.done = map[string]int64{}
	}
	n.res.done[id] = resolvedAt
}

// writeResolvedMarker — kalıcı karar işareti (gönderim değil).
func (n *Notifier) writeResolvedMarker(ctx context.Context, p chstore.Problem, code, body string) {
	row := chstore.NotificationLog{
		ChannelKind: chstore.NotifyShadowChannelKind,
		ChannelName: "resolved_notify",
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
	case n.res.sink != nil:
		err = n.res.sink(wctx, row)
	case n.store != nil:
		err = n.store.InsertNotificationLog(wctx, row)
	default:
		err = fmt.Errorf("store yok")
	}
	if err != nil {
		log.Printf("[notify] ÇÖZÜLDÜ işareti %s yazılamadı %s: %v", code, p.ID, err)
	}
}
