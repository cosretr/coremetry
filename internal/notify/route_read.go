package notify

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Yönlendirme kararının dayandığı okumalar: kanal listesi, servisin ekip kaydı,
// ekip adresleri, cluster. Okuma hatası "eşleşme yok" diye okunmaz: kısa aralıkla
// yeniden denenir, yine olmazsa geçmişe "okunamadı" satırı iner (recordUnread).
// Yalnız OKUMA tekrarlanır; gönderim hunisi ikinci kez koşmaz.
//
// Süre (bildirim başına): ilk deneme sürücünün kendi sınırıyla koşar, yani yavaş
// ama cevap veren okuma eskisi gibi sonuçlanır. Yeniden denemeler
// routeRetryBudget'i paylaşır; kanal listesinin payı ayrıdır, çünkü o okunamazsa
// bildirim hiç gitmez. Değerlendirici huniyi ayrı goroutine'de çağırır, tiki beklemez.
const (
	routeReadTries   = 3
	routeRetryBudget = 10 * time.Second
	routeReadTimeout = 30 * time.Second       // chstore sürücüsünün ReadTimeout'u
	routeBackoff     = 250 * time.Millisecond // her denemede dört katı
)

// routeSources — test kancaları; nil = store.
type routeSources struct {
	ignored  func(ctx context.Context, id string) (bool, error)
	teams    func(ctx context.Context, service string) (*chstore.ServiceMetadata, error)
	owner    func(ctx context.Context, subject string) (chstore.DBOwner, bool, error)
	contacts func(ctx context.Context) (chstore.TeamContacts, error)
	channels func(ctx context.Context, severity string) ([]chstore.NotificationChannel, error)
	clusters func(ctx context.Context, since time.Duration) (map[string][]string, error)
	seen     func(ctx context.Context, relKind, relID, channel string) (bool, error)
}

// unreadRecord — sonucu etkileyen, okunamamış bir kayıt.
type unreadRecord struct {
	what string
	err  error
}

// routeReads — bir bildirim turunun kalan yeniden deneme süresi ve sonucu
// etkileyen okunamamış kayıtları.
type routeReads struct {
	left        time.Duration
	channelLeft time.Duration // kanal listesinin ayrı payı
	// asBefore — exception bildirimi: yeniden deneme ve "okunamadı" satırı yok
	// (operatör kararı: exception bildirimleri olduğu gibi kalır).
	asBefore bool
	notes    []unreadRecord
	channels []string
}

func newRouteReads(p chstore.Problem) *routeReads {
	if strings.HasPrefix(p.RuleID, chstore.ExceptionGroupRulePrefix) {
		return &routeReads{asBefore: true}
	}
	return &routeReads{left: routeRetryBudget, channelLeft: routeRetryBudget}
}

func (r *routeReads) note(what string, err error) {
	if !r.asBefore && !slices.ContainsFunc(r.notes, func(u unreadRecord) bool { return u.what == what }) {
		r.notes = append(r.notes, unreadRecord{what, err})
	}
}

// noteChannel — elenen kanalın eşleşmesi okunamayan kayda mı bağlı? Diğer
// süzgeçleri (servis, öncelik, tür, sessiz saat) zaten eliyorsa bağlı değildir.
func (r *routeReads) noteChannel(c chstore.NotificationChannel, in chstore.MatchInput, mdErr, clErr error) {
	m := c.MatchRules
	if r.asBefore {
		return
	}
	byTeam := mdErr != nil && len(m.SRETeams)+len(m.OwnerTeams) > 0
	byCluster := clErr != nil && len(m.Clusters) > 0
	if byTeam {
		m.SRETeams, m.OwnerTeams = nil, nil
	}
	if byCluster {
		m.Clusters = nil
	}
	if !byTeam && !byCluster || !m.MatchesProblem(in) {
		return
	}
	if byTeam {
		r.note("servisin ekip kaydı", mdErr)
	}
	if byCluster {
		r.note("servisin cluster bilgisi", clErr)
	}
	r.channels = append(r.channels, c.Name)
}

// readRoute — read'i en çok tries kez dener; ctx bitince bekleme de deneme de durur.
func readRoute[T any](ctx context.Context, r *routeReads, tries int, read func(context.Context) (T, error)) (T, error) {
	attempt := func(limit time.Duration) (T, error) {
		rctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		return read(rctx)
	}
	v, err := attempt(routeReadTimeout)
	wait := routeBackoff
	for try := 1; err != nil && try < tries && r.left > wait && ctx.Err() == nil; try++ {
		began := time.Now()
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return v, err
		case <-t.C:
		}
		v, err = attempt(r.left - wait)
		r.left -= time.Since(began)
		wait *= 4
	}
	return v, err
}

func (n *Notifier) readServiceTeams(ctx context.Context, r *routeReads, service string) (*chstore.ServiceMetadata, error) {
	read := n.route.teams
	if read == nil {
		read = n.store.GetServiceMetadataStrict
	}
	return readRoute(ctx, r, routeReadTries, func(ctx context.Context) (*chstore.ServiceMetadata, error) { return read(ctx, service) })
}

func (n *Notifier) readDBOwner(ctx context.Context, r *routeReads, subject string) (chstore.DBOwner, bool, error) {
	read := n.route.owner
	if read == nil {
		read = n.store.DBOwnerForSubjectStrict
	}
	var ok bool
	own, err := readRoute(ctx, r, routeReadTries, func(ctx context.Context) (own chstore.DBOwner, err error) {
		own, ok, err = read(ctx, subject)
		return own, err
	})
	return own, ok, err
}

func (n *Notifier) readTeamContacts(ctx context.Context, r *routeReads) (chstore.TeamContacts, error) {
	read := n.route.contacts
	if read == nil {
		read = n.store.GetTeamContacts
	}
	return readRoute(ctx, r, routeReadTries, read)
}

func (n *Notifier) readChannels(ctx context.Context, r *routeReads, severity string) ([]chstore.NotificationChannel, error) {
	read := n.route.channels
	if read == nil {
		read = n.store.EnabledChannelsForSeverity
	}
	return readRoute(ctx, &routeReads{left: r.channelLeft}, routeReadTries, func(ctx context.Context) ([]chstore.NotificationChannel, error) { return read(ctx, severity) })
}

// readClusters — her zaman okunur (webhook gövdesi de taşır); yeniden deneme
// yalnız cluster süzen kanal varsa.
func (n *Notifier) readClusters(ctx context.Context, r *routeReads, service string, channels []chstore.NotificationChannel) ([]string, error) {
	tries := 1
	if slices.ContainsFunc(channels, func(c chstore.NotificationChannel) bool { return len(c.MatchRules.Clusters) > 0 }) {
		tries = routeReadTries
	}
	read := n.route.clusters
	if read == nil {
		read = n.store.GetServiceClusterMap
	}
	m, err := readRoute(ctx, r, tries, func(ctx context.Context) (map[string][]string, error) { return read(ctx, time.Hour) })
	if err != nil {
		return nil, err // hatada dönen kısmi harita kullanılmaz
	}
	return m[service], nil
}

// teamMailSeen — ekip maili bu Problem için gitmiş mi. Denemelere rağmen
// okunamazsa "gitmemiş" sayılır (eski yön: bildirim kaybolmaz).
func (n *Notifier) teamMailSeen(ctx context.Context, r *routeReads, relKind, id string) bool {
	read := n.route.seen
	if read == nil {
		read = n.store.HasNotification
	}
	seen, err := readRoute(ctx, r, routeReadTries, func(ctx context.Context) (bool, error) {
		return read(ctx, relKind, id, teamRoutingChannelName)
	})
	return err == nil && seen
}

// ruleNeedsOwner — alıcılar servisin ekip kaydına bağlı mı (kural yalnız kendi
// ekiplerine gönderiyorsa değil).
func ruleNeedsOwner(rn *chstore.RuleNotify) bool {
	return rn == nil || len(rn.Teams) == 0 || rn.Mode != chstore.RuleNotifyModeOnly
}

// unreadChannelID — "okunamadı" satırının tekrar kapısındaki sahte kanal kimliği.
const unreadChannelID = "__unread__"

// recordUnread — geçmişe "okunamadı" satırı; aynı Problem + durum için saatte bir.
func (n *Notifier) recordUnread(ctx context.Context, p chstore.Problem, relKind string, f routingFacts) {
	if ok, _ := n.allowChannelSend(p.ID, unreadChannelID, p.Status, p.Severity, p.StartedAt); !ok {
		return
	}
	reason := unreadReason(f)
	log.Printf("[notify] yönlendirme %s — %s · %s (%s/%s)", reason, p.ID, p.Service, p.Severity, p.Status)
	n.recordNotification(ctx, chstore.NotificationChannel{
		Name: chstore.NotifyUnreadChannelName,
		Type: chstore.NotifyUnreadChannelKind,
	}, p, relKind, p.ID, errors.New(reason))
}

// unreadReason — SAF: satırın gerekçesi. Hata metni sonda: 500 karakterde kırpılır.
func unreadReason(f routingFacts) string {
	var what, errs []string
	for _, u := range f.Unread {
		what = append(what, u.what)
		if u.err != nil {
			errs = append(errs, u.err.Error())
		}
	}
	s := "okunamadı: " + strings.Join(what, ", ") + "."
	if len(f.Undecided) > 0 {
		s += " Bu yüzden gönderilemeyen kanal: " + strings.Join(f.Undecided, ", ") + "."
	}
	if f.Team == teamMailUnread {
		s += " Ekip maili gönderilemedi."
	}
	if f.Sends > 0 {
		s += fmt.Sprintf(" Gönderilen kanal sayısı: %d.", f.Sends)
	}
	return s + " Hata: " + strings.Join(slices.Compact(errs), "; ")
}
