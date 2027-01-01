package notify

// team_mail.go — ekip mailinin açılış başına kapısı ve 30 dakikalık bekletmenin
// bırakılması (kural ve kalıcı işaretler: chstore/notify_team_mail.go).
//
// Bekleyen küme süreç belleğinde değil notification_log'da; yeniden başlatma ve
// lider değişimi bir şey kaybettirmez. Bekleyen açılışı yalnız döngü gönderir
// (o sırada gelen yükseliş göndermez), gönderim yalnız ekip mailidir: kanallar
// açılışta zaten haber almıştı.

import (
	"context"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	teamMailLockKey  = "coremetry:lock:notify-team-mail"
	teamMailTick     = time.Minute
	teamMailLookback = 7 * 24 * time.Hour // bekletme + uzun bakım penceresi / kesinti
	teamMailBatchMax = 100
	// teamMailRetryGap — başarısız gönderimden sonraki en erken deneme.
	teamMailRetryGap = 10 * time.Minute
	// teamMailLoopGrace — süresi dolan açılış bu kadar döngüye bırakılır; sonra
	// gelen çağrı kendisi gönderir (döngü koşmuyor olabilir).
	teamMailLoopGrace = 10 * time.Minute
)

// teamMailBook — test kancaları; nil = store.
type teamMailBook struct {
	pending  func(ctx context.Context, since time.Time) ([]chstore.TeamMailFacts, error)
	problems func(ctx context.Context, ids []string) ([]chstore.Problem, error)
	now      func() time.Time
}

func (n *Notifier) teamNow() time.Time {
	if n.team.now != nil {
		return n.team.now()
	}
	return time.Now()
}

// teamHeldKey — döngünün bıraktığı gönderim.
type teamHeldKey struct{}

// teamMailKinds — Problem'in ekip maillerinin related_kind'i. Watcher satırlarının
// eski kayıtları 'problem' türüyle yazılmıştı (v0.9.196); ikisine de bakılır.
func teamMailKinds(p chstore.Problem) []string {
	if k := problemRelatedKind(p); k != "problem" {
		return []string{k, "problem"}
	}
	return []string{"problem"}
}

// teamMailGate — bu açılışın ekip maili şimdi gitsin mi; reopened: ekip bu
// kimliğin önceki açılışını almıştı. Geçmiş okunamazsa ya da bekletme işareti
// yazılamazsa gönderilir: bildirim kaybetmek fazladan bir mailden kötü.
func (n *Notifier) teamMailGate(ctx context.Context, rr *routeReads, p chstore.Problem) (send, reopened bool) {
	read := n.route.mails
	if read == nil {
		read = func(ctx context.Context, kinds []string, id string) (chstore.TeamMailFacts, error) {
			return n.store.TeamMailFactsFor(ctx, kinds, id, teamRoutingChannelName)
		}
	}
	f, err := readRoute(ctx, rr, routeReadTries, func(ctx context.Context) (chstore.TeamMailFacts, error) {
		return read(ctx, teamMailKinds(p), p.ID)
	})
	if err != nil {
		return true, false
	}
	// Problems tablosunda satırı olmayan bildirim (incident): kapanış işareti
	// yazılmaz, bekletme bırakılamaz — eski kural, kimlik başına tek mail.
	if chstore.OpenHoldNotifyOnly(p.RuleID, p.Kind) {
		return f.SentAt <= 0, false
	}
	now := n.teamNow()
	verdict, reopened := f.Verdict(p.StartedAt, now)
	switch verdict {
	case chstore.TeamMailSent:
		return false, false
	case chstore.TeamMailHold:
		if f.Pending() {
			return false, true
		}
		note := "önceki kapanıştan sonraki 30 dk içinde yeniden açıldı"
		if err := n.writeTeamMailMarker(ctx, p.ID, chstore.TeamMailHeld, note); err != nil {
			return true, true
		}
		log.Printf("[notify] ekip maili bekliyor: %s · %s — %s, %s'e kadar açık kalırsa gidecek",
			p.ID, p.RuleName, note, f.DueAt().Format(time.RFC3339))
		return false, true
	}
	if f.Pending() && ctx.Value(teamHeldKey{}) == nil && now.Before(f.DueAt().Add(teamMailLoopGrace)) {
		return false, true // döngü bırakacak; iki pod aynı anda göndermesin
	}
	return true, reopened
}

func (n *Notifier) writeTeamMailMarker(ctx context.Context, id, code, note string) error {
	put := n.logSink
	if put == nil {
		put = n.store.InsertNotificationLog
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	row := chstore.TeamMailMarker(id, code, note)
	row.SentAt = n.teamNow().UnixNano()
	err := put(wctx, row)
	if err != nil {
		log.Printf("[notify] ekip maili işareti %s yazılamadı %s: %v", code, id, err)
	}
	return err
}

// reopenedTeamView — ekip için yeni açılış, konuşma için "güncelleme" olan mailin
// görünümü: konu "çözüldü" bildirimi gitmediğinde açık kalır ve mail "sürüyor"
// derdi. Yalnız ekip mailinin kopyası değişir; konu ve konuşma başlığı aynıdır.
func (n *Notifier) reopenedTeamView(ctx context.Context, p chstore.Problem) context.Context {
	v := alertViewOf(ctx)
	if v == nil || v.Life != LifeUpdate {
		return ctx
	}
	return withAlertView(ctx, &alertView{Life: LifeReopened, Thread: v.Thread, Now: v.Now, Maint: v.Maint,
		Std: n.standardOf(ctx, p, v.Now, true)})
}

// RunTeamMailLoop — worker lideri; süresi dolan bekleyen açılışları gönderir.
func (n *Notifier) RunTeamMailLoop(ctx context.Context, lock cache.Lock) {
	leader := cache.NewLeaderHolder(lock, teamMailLockKey, cache.LeaderTTL(teamMailTick))
	leader.Start(ctx)
	t := time.NewTicker(teamMailTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if leader.IsLeader() {
				tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				n.teamMailRound(tctx)
				cancel()
			}
		}
	}
}

// teamMailRound — bir tur. Okuma hatasında hiçbir şey kapatılmaz, sonraki tur bakar.
func (n *Notifier) teamMailRound(ctx context.Context) {
	now := n.teamNow()
	read := n.team.pending
	if read == nil {
		read = func(ctx context.Context, since time.Time) ([]chstore.TeamMailFacts, error) {
			return n.store.TeamMailPending(ctx, since, teamRoutingChannelName)
		}
	}
	all, err := read(ctx, now.Add(-teamMailLookback))
	if err != nil {
		log.Printf("[notify] ekip maili: bekleyenler okunamadı: %v", err)
		return
	}
	var ids []string
	for _, f := range all {
		failed := f.FailedAt > f.HeldAt && now.UnixNano()-f.FailedAt < int64(teamMailRetryGap)
		if f.Pending() && !now.Before(f.DueAt()) && !failed && len(ids) < teamMailBatchMax {
			ids = append(ids, f.ProblemID)
		}
	}
	if len(ids) == 0 {
		return
	}
	problems := n.team.problems
	if problems == nil {
		problems = func(ctx context.Context, ids []string) ([]chstore.Problem, error) {
			return n.store.ListProblems(ctx, chstore.ProblemFilter{IDs: ids, Limit: len(ids)})
		}
	}
	rows, err := problems(ctx, ids)
	if err != nil {
		log.Printf("[notify] ekip maili: Problem'ler okunamadı: %v", err)
		return
	}
	for _, p := range rows {
		if ctx.Err() != nil {
			return
		}
		if why := n.sendHeldTeamMail(ctx, p); why != "" {
			_ = n.writeTeamMailMarker(ctx, p.ID, chstore.TeamMailDropped, why)
		}
	}
}

// sendHeldTeamMail — bekleyen açılışın ekip maili, bugünkü kapılardan. Dönüş:
// gönderilmeme nedeni ("" = gitti ya da sonraki turda yeniden bakılacak).
func (n *Notifier) sendHeldTeamMail(ctx context.Context, p chstore.Problem) string {
	switch p.Status {
	case "open":
	case "acknowledged":
		return "beklerken üstlenildi"
	default:
		return "beklerken kapandı"
	}
	if p.RunbookURL == "" && n.store != nil {
		if e := n.store.EnrichProblemsWithRunbooks(ctx, []chstore.Problem{p}); len(e) > 0 {
			p = e[0]
		}
	}
	p = withPriority(p)
	if n.maintenanceSilenced(ctx, p.Service, p.Severity) {
		return "" // pencere bitince gider
	}
	if ok, err := n.notificationIgnored(ctx, p); err == nil && ok {
		return "bildirim bağlantısından susturulmuş"
	}
	if n.verdictSilenced(ctx, verdictSignature(p), problemSilenceStd(p)) {
		return "\"problem değil\" olarak işaretli"
	}
	ctx = withQuestionLink(n.prepareAlertView(context.WithValue(ctx, teamHeldKey{}, true), p), p)
	rr := newRouteReads(p)
	md, mdErr := n.readServiceTeams(ctx, rr, p.Service)
	if p.OncallURL == "" && md != nil {
		p.OncallURL = md.OncallURL
	}
	md, mdErr = n.teamMetadata(ctx, rr, p, md, mdErr)
	switch n.sendTeamMail(ctx, rr, p, md, mdErr, n.ruleNotifyFor(ctx, p), chstore.ProblemNotifyKind(p)) {
	case teamMailOff, teamMailNoRecipients:
		return "ekip maili kapalı ya da alıcı yok"
	}
	return ""
}
