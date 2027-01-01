package notify

// team_close.go — ekibin ÇÖZÜLDÜ maili: açılış mailini gerçekten almış adresler,
// Problem kapanınca tek bir kapanış maili alır (borç kuralı:
// chstore.TeamMailClosingOf). Yalnız ÇÖZÜLDÜ döngüsünün çağrısında gider
// (resolved_notify.go); huninin bütün kapıları aynen geçerlidir.
//
// O anki ayardan yalnız açma/kapama ve tür süzgeci uygulanır: en düşük önem ve
// ekip değişikliği, açılışı almış ekibin konuşmasını açık bırakmaz.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// teamClose — döngünün huniye istediği ekip maili ve sonucu.
type teamClose struct {
	only  bool // kanallara gitmez: kararı verilmiş ya da öncelik elemiş
	retry bool // gidemedi, yeniden denenecek
}

type teamCloseKey struct{}

func withTeamClose(ctx context.Context, tc *teamClose) context.Context {
	return context.WithValue(ctx, teamCloseKey{}, tc)
}

func teamCloseOf(ctx context.Context) *teamClose {
	tc, _ := ctx.Value(teamCloseKey{}).(*teamClose)
	return tc
}

func (n *Notifier) teamMailEvents(ctx context.Context, ids []string) (map[string][]chstore.TeamMailEvent, error) {
	switch {
	case n.res.team != nil:
		return n.res.team(ctx, ids)
	case n.store != nil:
		return n.store.TeamMailEvents(ctx, ids, teamRoutingChannelName)
	}
	return nil, nil
}

// sendTeamClose — borç, talep alındıktan sonra yeniden okunur: eşzamanlı iki tur
// ya da yarıda kalmış önceki tur ikinci maili göndermez.
func (n *Notifier) sendTeamClose(ctx context.Context, rr *routeReads, p chstore.Problem, kind string, tc *teamClose) teamMailOutcome {
	cfg, err := n.readTeamContacts(ctx, rr)
	if err != nil {
		log.Printf("[notify] team-routing settings: %v", err)
		rr.note("ekip adresleri", err)
		tc.retry = true
		return teamMailUnread
	}
	if !cfg.Enabled || !cfg.KindAllows(kind) {
		return teamMailOff
	}
	if !n.claimTeamMail(p.ID) {
		tc.retry = true // açılış maili hâlâ yolda olabilir
		return teamMailAlreadySent
	}
	defer n.releaseTeamMail(p.ID)
	evs, err := readRoute(ctx, rr, routeReadTries, func(ctx context.Context) (map[string][]chstore.TeamMailEvent, error) {
		return n.teamMailEvents(ctx, []string{p.ID})
	})
	if err != nil {
		rr.note("ekip mailinin geçmişi", err)
		tc.retry = true
		return teamMailUnread
	}
	owed := chstore.TeamMailClosingOf(evs[p.ID], teamRoutingChannelName, p.StartedAt)
	if owed.To == "" {
		return teamMailAlreadySent
	}
	to := strings.Split(owed.To, ", ")
	err = n.dispatch(ctx, teamMailChannel(teamRoutingChannelName, to), p)
	// Adres başına giden mailde alan ve alamayan ayrı satırdır: yeniden deneme
	// yalnız alamayana gider. Kanal adı ayrı: açılış kaydı sayılmasın.
	got, failed := splitDelivered(to, err)
	if len(got) > 0 {
		n.recordNotification(ctx, teamMailChannel(chstore.TeamMailResolvedChannel, got), p, problemRelatedKind(p), p.ID, nil)
	}
	if err != nil {
		n.recordNotification(ctx, teamMailChannel(chstore.TeamMailResolvedChannel, failed), p, problemRelatedKind(p), p.ID, err)
		log.Printf("[notify] ekip ÇÖZÜLDÜ maili (%s → %d alıcının %d'i alamadı): %v", p.Service, len(to), len(failed), err)
		tc.retry = true
	}
	return teamMailSent
}

func teamMailChannel(name string, to []string) chstore.NotificationChannel {
	raw, _ := json.Marshal(EmailChannelConfig{Recipients: to}) // []string: hata vermez
	return chstore.NotificationChannel{Name: name, Type: "email", Config: raw}
}

// splitDelivered — SAF: maili alan ve alamayan adresler. Alıcısı bilinmeyen hata
// bütün gönderimindir.
func splitDelivered(to []string, err error) (got, failed []string) {
	if err == nil {
		return to, nil
	}
	bad := map[string]bool{}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range j.Unwrap() {
			var re *rcptError
			if !errors.As(e, &re) {
				return nil, to
			}
			bad[re.rcpt] = true
		}
	}
	if len(bad) == 0 {
		return nil, to
	}
	for _, a := range to {
		if bad[a] {
			failed = append(failed, a)
		} else {
			got = append(got, a)
		}
	}
	return got, failed
}
