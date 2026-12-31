package notify

// maintenance_notice.go — bakım penceresinde açılan Problem, incident ve
// exception grubunun geciken bildirimi. Üçü de SendProblemAlert'ten geçer ve orada
// susar; exception'ın bırakma koşulu exception_maintenance.go'da.
//
// Pencere yüzünden AÇILIŞ bildirimi atlanınca kalıcı bir kayıt yazılır
// (chstore/notify_maintenance.go). Lider kilitli döngü kayıtları okur; Problem'i
// susturan pencere kalmadıysa ve Problem hâlâ açıksa bildirimi olağan huniden
// (SendProblemAlert) bir kez gönderir. Susturma her tikte "şu an aktif pencere
// var mı" diye sorulur: birbirine değen pencerelerde sonuncusu beklenir,
// tekrarlayan ve elle kapatılan pencere ayrıca ele alınmaz.
//
// EN ÇOK BİR KEZ: kayıt gönderimden ÖNCE kapatılır; kapatılamazsa gönderim yok,
// sonraki tik yeniden dener. Kapatma ile gönderim arasında çökme o bildirimi
// kaybettirir (yinelenen mesaj yerine bu seçildi). Toplu bırakmada kayıtlar
// huniden geçerken değil, içinde bulundukları mesajdan hemen önce kapatılır.
//
// YÜKSELME (2026-12-31): açık Problem'in pencerede susan yükselmesi (WithRefire)
// de kayıt yazar (Escalated). Pencere bitince Problem hâlâ açık ve P1 ise bir kez
// bildirilir. Aynı Problem'in açılış kaydı da gidecekse yalnız o gider, güncel
// öncelikle (dropCoveredEscalations).
//
// Kayıt YAZILMAYANLAR: incident'ın yükselmesi, çözülme.
// Bu sürümden önce atlananların kaydı yoktur, geriye dönük gönderim olmaz.
//
// YAĞMUR: aynı tikte maintSummaryOver'dan çok Problem bırakılıyorsa (türlerin toplamı) her biri
// yine huniden geçer ama gönderim toplanır (maintCollector); kanal başına
// eşikten çok kalem varsa tek özet gider (P3 özetinin gönderim yolu, digest.go).
// Toplama sırasında süreç durur ya da liderlik yiterse hiçbir şey gönderilmez,
// kayıtlar kalır; huninin yan etkileri yeniden denemeyi yutmasın diye gönderim
// anına ertelenir (tekrar tabanı, konu) ya da geri alınır (enforce defteri).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tzdefault"
)

const (
	maintNoticeLockKey = "coremetry:lock:notify-maintenance"
	maintNoticeTick    = 30 * time.Second
	maintNoticeTimeout = 5 * time.Minute
	maintSettleTimeout = 10 * time.Second
	// maintSummaryOver — bir kanala aynı anda bundan ÇOK bildirim düşecekse tek
	// özet gider.
	maintSummaryOver = 5
	// maintSummaryLines — özette tek tek yazılan en çok Problem (sohbet
	// kanallarının mesaj boyu sınırlı); kalanı sayıyla söylenir.
	maintSummaryLines = 20
	maintReadChunk    = 200
	maintDoneTTL      = time.Hour
	// maintSummaryIDPrefix — webhook / WhatsApp özetinin sentetik Problem'i.
	maintSummaryIDPrefix = "maintenance-summary:"
)

// Mesaja eklenen cümle (Türkçe standart / legacy şablon).
const (
	maintNoteTR = "Bu Problem bakım penceresi sırasında açıldı; bildirimi bu yüzden gecikti."
	maintNoteEN = "This Problem opened during a maintenance window, so its notification was delayed."

	maintNoteEscalatedTR = "Bu Problem bakım penceresi sırasında P1'e yükseldi; bildirimi bu yüzden gecikti."
	maintNoteEscalatedEN = "This Problem rose to P1 during a maintenance window, so its notification was delayed."

	maintNoteIncidentTR = "Bu incident bakım penceresi sırasında açıldı; bildirimi bu yüzden gecikti."
	maintNoteIncidentEN = "This incident opened during a maintenance window, so its notification was delayed."

	maintNoteExceptionTR = "Bu hata bakım penceresi sırasında görüldü; bildirimi bu yüzden gecikti."
	maintNoteExceptionEN = "This error was seen during a maintenance window, so its notification was delayed."
)

// maintNote — SAF: kaydın türüne göre cümle.
func maintNote(m chstore.MaintenanceNotice) (tr, en string) {
	switch {
	case m.Escalated:
		return maintNoteEscalatedTR, maintNoteEscalatedEN
	case m.Kind == chstore.NotifyKindIncident:
		return maintNoteIncidentTR, maintNoteIncidentEN
	case m.Kind == chstore.NotifyKindException:
		return maintNoteExceptionTR, maintNoteExceptionEN
	}
	return maintNoteTR, maintNoteEN
}

type refireKey struct{}

// WithRefire — çağıran, zaten açık bir Problem'i yeniden bildiriyor (şiddet
// yükselmesi). Bakım penceresine denk gelirse sonradan "açıldı" diye gitmez;
// Problem ise yükselme kaydı yazılır (holdForMaintenance).
func WithRefire(ctx context.Context) context.Context {
	return context.WithValue(ctx, refireKey{}, true)
}

// IsRefire — bağlam WithRefire işaretini taşıyor mu.
func IsRefire(ctx context.Context) bool { return ctx.Value(refireKey{}) != nil }

type maintReleaseKey struct{}

// maintRelease — pencere sonrası gönderimin bağlamı; col doluysa sendOne
// göndermez, toplar. Kalan alanlar yalnız toplu bırakmada dolar.
type maintRelease struct {
	m   chstore.MaintenanceNotice
	col *maintCollector

	settled bool     // kaydı kapatıldı
	kept    bool     // kayıt bilerek açık kaldı (yeni pencere, kapatma hatası)
	queued  bool     // en az bir gönderimi toplandı
	commit  []func() // gönderimden sonra
	undo    []func() // gönderilmeden bırakılırsa
}

func maintReleaseOf(ctx context.Context) *maintRelease {
	r, _ := ctx.Value(maintReleaseKey{}).(*maintRelease)
	return r
}

func maintCollectorOf(ctx context.Context) *maintCollector {
	if r := maintReleaseOf(ctx); r != nil {
		return r.col
	}
	return nil
}

// maintDescription — görünümün "Bakım" alanını çizmeyen gövdelerde (legacy
// şablon, webhook) cümle açıklamaya eklenir.
func maintDescription(ctx context.Context, c chstore.NotificationChannel, desc string) string {
	r := maintReleaseOf(ctx)
	if r == nil {
		return desc
	}
	tr, note := maintNote(r.m)
	if alertViewOf(ctx) != nil {
		if c.Type != "webhook" {
			return desc
		}
		note = tr
	}
	return strings.TrimSpace(desc + " " + note)
}

// maintBook — döngünün süreç-içi defteri + test kancaları (nil = store).
type maintBook struct {
	mu sync.Mutex
	// done — bu süreçte kapatılan kayıt → kapatıldığı an: gecikmiş replika aynı
	// kaydı yeniden gösterirse ikinci gönderim olmasın.
	done map[chstore.MaintenanceNotice]int64

	put      func(ctx context.Context, ms []chstore.MaintenanceNotice) error
	clear    func(ctx context.Context, ms []chstore.MaintenanceNotice) error
	list     func(ctx context.Context) ([]chstore.MaintenanceNotice, error)
	windows  func(ctx context.Context) ([]chstore.MaintenanceWindow, error)
	problems func(ctx context.Context, ids []string) ([]chstore.Problem, error)
	sends    func(ctx context.Context, ms []chstore.MaintenanceNotice) (map[string]int64, error)
	send     func(ctx context.Context, p chstore.Problem)

	incidents func(ctx context.Context, ids []string) ([]chstore.Problem, error)
	// exceptions — ExceptionNotifier.maintStates (kurucu bağlar); nil = bu
	// süreçte exception bildirimi yok, kayıtlar bekler.
	exceptions func(ctx context.Context, ids []string, now time.Time, silenced func(chstore.Problem) bool) (map[string]maintException, error)
}

type maintMembersKey struct{}

// withMaintMembers — tek mesajda birden çok bildirimi taşıyan Problem (Oracle
// kaynak özeti): pencereye denk gelirse kayıt üyelere yazılır, pencere bitince
// koşulu hâlâ sağlayan üyeler gider.
func withMaintMembers(ctx context.Context, mm *maintMembers) context.Context {
	return context.WithValue(ctx, maintMembersKey{}, mm)
}

// maintMembers — özetin üyeleri; held = pencere susturdu, üye kayıtları yazıldı.
type maintMembers struct {
	ids  []string
	held bool
}

// maintNoticesOf — SAF: atlanan bildirimin kayıtları.
func maintNoticesOf(ctx context.Context, p chstore.Problem, now time.Time) []chstore.MaintenanceNotice {
	kind, ids, service := maintKindOf(p), []string{p.ID}, ""
	if IsRefire(ctx) {
		if kind != "" {
			return nil // incident'ın yükselmesi bakımdan sonra bildirilmez
		}
		return []chstore.MaintenanceNotice{{ProblemID: p.ID, HeldAt: now.UnixNano(), Escalated: true}}
	}
	if kind == chstore.NotifyKindException && exceptionGroupFingerprint(p.ID) == "" {
		ids, service = nil, p.Service
		if mm, _ := ctx.Value(maintMembersKey{}).(*maintMembers); mm != nil {
			ids = mm.ids
		}
	}
	ms := make([]chstore.MaintenanceNotice, len(ids))
	for i, id := range ids {
		ms[i] = chstore.MaintenanceNotice{ProblemID: id, HeldAt: now.UnixNano(), Kind: kind, Service: service}
	}
	return ms
}

// maintKindOf — SAF: kaydın türü ("" = problems tablosunda satırı olan Problem).
func maintKindOf(p chstore.Problem) string {
	switch {
	case strings.HasPrefix(p.RuleID, chstore.ExceptionGroupRulePrefix):
		return chstore.NotifyKindException
	case chstore.OpenHoldNotifyOnly(p.RuleID, p.Kind):
		return chstore.NotifyKindIncident
	}
	return ""
}

// holdForMaintenance — SendProblemAlert, pencere yüzünden göndermediğinde.
func (n *Notifier) holdForMaintenance(ctx context.Context, p chstore.Problem) {
	if p.Status != "open" || p.ID == "" {
		return
	}
	if r := maintReleaseOf(ctx); r != nil && r.col != nil && !r.settled {
		r.kept = true // bırakılırken yeni pencere başladı: kayıt duruyor
		return
	}
	ms := maintNoticesOf(ctx, p, time.Now())
	if len(ms) == 0 {
		return
	}
	var err error
	for try := range 3 { // tek fırsat: açılış ve yükselme bir daha çağrılmaz
		if try > 0 {
			time.Sleep(time.Duration(try) * 500 * time.Millisecond)
		}
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err = n.putMaintenance(wctx, ms)
		cancel()
		if err == nil {
			if mm, _ := ctx.Value(maintMembersKey{}).(*maintMembers); mm != nil {
				mm.held = true
			}
			return
		}
	}
	log.Printf("[notify] bakım bildirimi: kayıt yazılamadı %s: %v — pencere bitince bildirilmeyecek", p.ID, err)
}

func (n *Notifier) putMaintenance(ctx context.Context, ms []chstore.MaintenanceNotice) error {
	if n.maint.put != nil {
		return n.maint.put(ctx, ms)
	}
	return n.store.PutMaintenanceNotices(ctx, ms)
}

// pendingMaintenance — sonuçlanmamış bütün kayıtlar.
func (n *Notifier) pendingMaintenance(ctx context.Context) ([]chstore.MaintenanceNotice, error) {
	list := n.maint.list
	if list == nil {
		list = n.store.ListMaintenanceNotices
	}
	all, err := list(ctx)
	if err != nil {
		return nil, err
	}
	return n.maintUndone(all, time.Now()), nil
}

// RunMaintenanceNoticeLoop — worker lideri.
func (n *Notifier) RunMaintenanceNoticeLoop(ctx context.Context, lock cache.Lock) {
	leader := cache.NewLeaderHolder(lock, maintNoticeLockKey, cache.LeaderTTL(time.Minute))
	leader.Start(ctx)
	t := time.NewTicker(maintNoticeTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if leader.IsLeader() {
				tctx, cancel := context.WithTimeout(ctx, maintNoticeTimeout)
				n.maintNoticeRound(tctx, time.Now(), leader.IsLeader)
				cancel()
			}
		}
	}
}

// maintDue — bırakılacak bir kayıt.
type maintDue struct {
	m chstore.MaintenanceNotice
	p chstore.Problem
}

// maintNoticeRound — bir tur. Okuma hatasında gönderilmez ve kayıt kapatılmaz;
// bir türün kaynağı okunamazsa yalnız o tür bekler.
func (n *Notifier) maintNoticeRound(ctx context.Context, now time.Time, leading func() bool) {
	pending, err := n.pendingMaintenance(ctx)
	if err != nil {
		log.Printf("[notify] bakım bildirimi: bekleyenler okunamadı: %v", err)
		return
	}
	if len(pending) == 0 {
		return
	}
	wins, err := n.freshMaintenanceWindows(ctx)
	if err != nil {
		log.Printf("[notify] bakım bildirimi: pencere listesi okunamadı: %v — gönderilmiyor, sonraki tur bakılacak", err)
		return
	}
	subj := n.maintSubjects(ctx, pending, wins, now)
	if n.lowerHeldP1(ctx, &pending, subj, wins, now) {
		subj = n.maintSubjects(ctx, pending, wins, now) // P2 kayıtları da bu turda gitsin: özet eşiği toplamı görür
	}
	pol := chstore.CurrentNotifyPolicy()
	type key struct {
		kind, id  string
		escalated bool
	}
	keyOf := func(m chstore.MaintenanceNotice) key { return key{m.Kind, m.ProblemID, m.Escalated} }
	newest := map[key]int64{}
	for _, m := range pending {
		newest[keyOf(m)] = max(newest[keyOf(m)], m.HeldAt)
	}
	var due []maintDue
	var dropped []chstore.MaintenanceNotice
	for _, m := range pending {
		if m.HeldAt < newest[keyOf(m)] { // aynı kimlik pencerede yeniden açıldı (ya da yükseldi): yalnız son kayıt bildirilir
			dropped = append(dropped, m)
			continue
		}
		p, verdict := subj.verdict(m, wins, now)
		switch verdict {
		case chstore.MaintenanceNoticeDrop:
			dropped = append(dropped, m)
		case chstore.MaintenanceNoticeSend:
			// Açılış bekletmesi atlanma anından sayılır; dolmadıysa bekle.
			if pol.OpenHold == chstore.NotifyModeEnforce && chstore.OpenHoldVerdict(chstore.OpenHoldInput{RuleID: p.RuleID, Kind: p.Kind,
				Priority: withPriority(p).Priority, Opened: true, SeenAt: m.HeldAt, HoldSec: pol.OpenHoldSec}, now) == chstore.OpenHoldWait {
				continue
			}
			due = append(due, maintDue{m: m, p: p})
		}
	}
	due, older := newestPerException(due, pending)
	dropped = append(dropped, older...)
	if len(due) > 0 {
		sends := n.maint.sends
		if sends == nil {
			sends = n.store.LastProblemSends
		}
		ms := make([]chstore.MaintenanceNotice, len(due))
		for i, d := range due {
			ms[i] = d.m
		}
		last, err := sends(ctx, ms)
		if err != nil {
			log.Printf("[notify] bakım bildirimi: gönderim geçmişi okunamadı: %v", err)
			return
		}
		due = slices.DeleteFunc(due, func(d maintDue) bool {
			if !d.m.Notified(last[d.m.ProblemID]) {
				return false
			}
			dropped = append(dropped, d.m) // atlandıktan sonra başka yoldan (yükselme) bildirildi
			return true
		})
	}
	due, covered := dropCoveredEscalations(due)
	dropped = append(dropped, covered...)
	if !n.settleMaintenance(ctx, dropped, now) {
		return
	}
	n.releaseMaintenance(ctx, due, now, leading)
}

// dropCoveredEscalations — SAF: açılışı da bu turda gidecek Problem'in yükselme
// kaydı ayrıca gitmez. Gönderim geçmişi süzgecinden SONRA bakılır: açılışı
// yükselmeden önce bildirilmiş Problem'in yükselmesi yine gider. İkinci dönüş
// kapatılacak kayıtlar.
func dropCoveredEscalations(due []maintDue) ([]maintDue, []chstore.MaintenanceNotice) {
	opening := map[string]bool{}
	for _, d := range due {
		if d.m.Kind == "" && !d.m.Escalated {
			opening[d.m.ProblemID] = true
		}
	}
	var covered []chstore.MaintenanceNotice
	due = slices.DeleteFunc(due, func(d maintDue) bool {
		if !d.m.Escalated || !opening[d.m.ProblemID] {
			return false
		}
		covered = append(covered, d.m)
		return true
	})
	return due, covered
}

// maintUndone — bu süreçte kapatılmamış kayıtlar; eski defter satırları düşer.
func (n *Notifier) maintUndone(all []chstore.MaintenanceNotice, now time.Time) []chstore.MaintenanceNotice {
	n.maint.mu.Lock()
	defer n.maint.mu.Unlock()
	for m, at := range n.maint.done {
		if now.UnixNano()-at > int64(maintDoneTTL) {
			delete(n.maint.done, m)
		}
	}
	var out []chstore.MaintenanceNotice
	for _, m := range all {
		if _, done := n.maint.done[m]; !done {
			out = append(out, m)
		}
	}
	return out
}

// freshMaintenanceWindows — listeyi ÖNBELLEKSİZ okur ve huninin önbelleğini de
// tazeler: yoksa elle kapatılan pencere 30 sn daha susturur ve kapatılmış kaydın
// bildirimi hunide kaybolurdu.
func (n *Notifier) freshMaintenanceWindows(ctx context.Context) ([]chstore.MaintenanceWindow, error) {
	read := n.maint.windows
	if read == nil {
		read = func(ctx context.Context) ([]chstore.MaintenanceWindow, error) {
			return n.store.ListMaintenanceWindows(ctx, false)
		}
	}
	wins, err := read(ctx)
	if err != nil {
		return nil, err
	}
	n.mwMu.Lock()
	n.mwList, n.mwAt = wins, time.Now()
	n.mwMu.Unlock()
	return wins, nil
}

// maintSubjects — bekleyen kayıtların şu anki hâli; failed = kaynağı okunamayan tür.
type maintSubjects struct {
	problems, incidents map[string]chstore.Problem
	exceptions          map[string]maintException
	failed              map[string]bool
}

func (n *Notifier) maintSubjects(ctx context.Context, pending []chstore.MaintenanceNotice, wins []chstore.MaintenanceWindow, now time.Time) maintSubjects {
	ids := map[string][]string{}
	for _, m := range pending {
		ids[m.Kind] = append(ids[m.Kind], m.ProblemID)
	}
	out := maintSubjects{failed: map[string]bool{}}
	fail := func(kind string, err error) {
		if err != nil {
			log.Printf("[notify] bakım bildirimi: %s kayıtları okunamadı: %v — bekliyor", cmp.Or(kind, "Problem"), err)
			out.failed[kind] = true
		}
	}
	problems, incidents := n.maint.problems, n.maint.incidents
	if problems == nil {
		problems = func(ctx context.Context, ids []string) ([]chstore.Problem, error) {
			return n.store.ListProblems(ctx, chstore.ProblemFilter{IDs: ids, Limit: len(ids)})
		}
	}
	if incidents == nil {
		incidents = n.readOpenIncidents
	}
	var err error
	out.problems, err = maintRead(ctx, ids[""], problems)
	fail("", err)
	out.incidents, err = maintRead(ctx, ids[chstore.NotifyKindIncident], incidents)
	fail(chstore.NotifyKindIncident, err)
	if exc := ids[chstore.NotifyKindException]; len(exc) > 0 {
		if n.maint.exceptions == nil {
			out.failed[chstore.NotifyKindException] = true
			return out
		}
		out.exceptions, err = n.maint.exceptions(ctx, exc, now, func(p chstore.Problem) bool {
			return chstore.IsMaintenanceActive(wins, p.Service, p.Severity, now)
		})
		fail(chstore.NotifyKindException, err)
	}
	return out
}

func maintRead(ctx context.Context, ids []string, read func(context.Context, []string) ([]chstore.Problem, error)) (map[string]chstore.Problem, error) {
	out := make(map[string]chstore.Problem, len(ids))
	for part := range slices.Chunk(ids, maintReadChunk) {
		ps, err := read(ctx, part)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			out[p.ID] = p
		}
	}
	return out, nil
}

// verdict — SAF: kaydın kararı ve gönderilecek Problem.
func (s maintSubjects) verdict(m chstore.MaintenanceNotice, wins []chstore.MaintenanceWindow, now time.Time) (chstore.Problem, string) {
	if s.failed[m.Kind] {
		return chstore.Problem{}, chstore.MaintenanceNoticeWait
	}
	if m.Kind == chstore.NotifyKindException {
		st, ok := s.exceptions[m.ProblemID]
		return st.p, maintExceptionVerdict(m, st, ok, wins, now)
	}
	from := s.problems
	if m.Kind == chstore.NotifyKindIncident {
		from = s.incidents
	}
	p, ok := from[m.ProblemID]
	var pp *chstore.Problem
	if ok {
		pp = &p
	}
	silenced := ok && chstore.IsMaintenanceActive(wins, p.Service, p.Severity, now)
	if m.Escalated {
		return p, chstore.MaintenanceEscalationVerdict(m, pp, withPriority(p).Priority, silenced, now)
	}
	return p, chstore.MaintenanceNoticeVerdict(m, pp, silenced, now)
}

// settleMaintenance — kayıtları kapatır; false = kapatılamadı, gönderme.
func (n *Notifier) settleMaintenance(ctx context.Context, ms []chstore.MaintenanceNotice, now time.Time) bool {
	if len(ms) == 0 {
		return true
	}
	clr := n.maint.clear
	if clr == nil {
		clr = n.store.ClearMaintenanceNotices
	}
	if err := clr(ctx, ms); err != nil {
		log.Printf("[notify] bakım bildirimi: %d kayıt kapatılamadı (%s …): %v — sonraki tur yeniden denenecek", len(ms), ms[0].ProblemID, err)
		return false
	}
	n.markMaintDone(ms, now)
	return true
}

func (n *Notifier) markMaintDone(ms []chstore.MaintenanceNotice, now time.Time) {
	n.maint.mu.Lock()
	defer n.maint.mu.Unlock()
	if n.maint.done == nil {
		n.maint.done = map[chstore.MaintenanceNotice]int64{}
	}
	for _, m := range ms {
		n.maint.done[m] = now.UnixNano()
	}
}

// settleReleases — toplu bırakmadaki Problem'lerin henüz kapatılmamış
// kayıtlarını tek yazımda kapatır. Turun süresi dolsa da yazılır.
func (n *Notifier) settleReleases(ctx context.Context, rs ...*maintRelease) bool {
	var open []*maintRelease
	var ms []chstore.MaintenanceNotice
	for _, r := range rs {
		if !r.settled && !slices.Contains(open, r) {
			open, ms = append(open, r), append(ms, r.m)
		}
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintSettleTimeout)
	defer cancel()
	if !n.settleMaintenance(wctx, ms, time.Now()) {
		return false
	}
	for _, r := range open {
		r.settled = true
	}
	return true
}

// settleBeforeDigest — P3 özet kuyruğuna yazmadan önce; false = kapatılamadı,
// kuyruğa yazma (kayıt kalır, sonraki tur yeniden dener).
func (n *Notifier) settleBeforeDigest(ctx context.Context) bool {
	r := maintReleaseOf(ctx)
	if r == nil || r.col == nil {
		return true
	}
	if !n.settleReleases(ctx, r) {
		r.kept = true
		return false
	}
	return true
}

// teamMailAwaits — ekip maili AI özetini beklesin mi. Toplanan gönderim beklemez:
// bekleyen goroutine toplayıcıya, o boşaltıldıktan sonra eklerdi.
func teamMailAwaits(ctx context.Context, p chstore.Problem) bool {
	return shouldAwaitAISummary(p) && maintCollectorOf(ctx) == nil
}

// undoEnforceOnAbort — enforce defterinin eski hâlini gönderilmeme durumu için
// saklar (n.enf.mu tutulurken, defter yazılmadan önce).
func (n *Notifier) undoEnforceOnAbort(ctx context.Context, sig string, at int64) {
	r := maintReleaseOf(ctx)
	if r == nil || r.col == nil {
		return
	}
	last, had := n.enf.last[sig]
	sent := n.enf.sent[sig]
	r.undo = append(r.undo, func() {
		n.enf.mu.Lock()
		defer n.enf.mu.Unlock()
		if n.enf.last[sig].At != at {
			return // arada başka bildirim gitti
		}
		if had {
			n.enf.last[sig] = last
		} else {
			delete(n.enf.last, sig)
		}
		if !sent {
			delete(n.enf.sent, sig)
		}
	})
}

// deferThread — true = konu yazımı bu toplu bırakmanın gönderimine bağlandı
// (n.threads.mu tutulurken çağrılır).
func (n *Notifier) deferThread(ctx context.Context, key string, prev, cur *chstore.NotifyThread, persist bool) bool {
	r := maintReleaseOf(ctx)
	if r == nil || r.col == nil {
		return false
	}
	r.undo = append(r.undo, func() {
		n.threads.mu.Lock()
		defer n.threads.mu.Unlock()
		switch {
		case n.threads.m[key] != cur: // arada başka bildirim ilerletti
		case prev == nil:
			delete(n.threads.m, key)
		default:
			n.threads.m[key] = prev
		}
	})
	if persist {
		r.commit = append(r.commit, func() {
			n.threads.mu.Lock()
			defer n.threads.mu.Unlock()
			if t := n.threads.m[key]; t != nil {
				n.persistThread(ctx, *t)
			}
		})
	}
	return true
}

func (n *Notifier) releaseMaintenance(ctx context.Context, due []maintDue, now time.Time, leading func() bool) {
	if len(due) == 0 {
		return
	}
	send := n.maint.send
	if send == nil {
		send = n.SendProblemAlert
	}
	// Süreç kapanıyor ya da liderlik yitti. Turun süresinin dolması bu değildir:
	// o durumda toplananlar gönderilir, yoksa büyük bir küme hiç bitmezdi.
	stopped := func() bool { return errors.Is(ctx.Err(), context.Canceled) || !leading() }
	var col *maintCollector
	if len(due) > maintSummaryOver {
		col = &maintCollector{}
	}
	var rels []*maintRelease
	for _, d := range due {
		if ctx.Err() != nil || stopped() {
			break // kalanların kaydı duruyor
		}
		if col == nil && !n.settleMaintenance(ctx, []chstore.MaintenanceNotice{d.m}, now) {
			continue
		}
		r := &maintRelease{m: d.m, col: col, settled: col == nil}
		rels = append(rels, r)
		// Başlayan bildirim turun süresi dolsa da yarıda kesilmez.
		sctx := context.WithValue(context.WithoutCancel(ctx), maintReleaseKey{}, r)
		if d.m.Escalated {
			sctx = WithRefire(sctx) // yeni pencereye denk gelirse yine yükselme olarak kaydedilir
		}
		send(sctx, d.p)
		if !r.queued && !r.kept {
			n.settleReleases(ctx, r) // hunide tutuldu / kimseye gitmiyor: gönderilecek bir şey yok
		}
	}
	if col != nil {
		n.flushMaintenance(ctx, col, now, stopped)
	}
	released := 0
	for _, r := range slices.Backward(rels) { // aynı konuyu paylaşan Problem'lerde son yazan önce geri alınır
		if r.settled {
			released++
			continue
		}
		for _, f := range slices.Backward(r.undo) {
			f()
		}
	}
	log.Printf("[notify] bakım bildirimi: pencere bitti, bırakılacak %d kayıttan %d tanesi sonuçlandı", len(due), released)
}

// maintItem — hunideki bütün kapılardan geçmiş tek gönderim.
type maintItem struct {
	ctx            context.Context
	p              chstore.Problem
	relKind, relID string
}

type maintGroup struct {
	ch    chstore.NotificationChannel
	items []maintItem
}

// maintCollector — kanal (ekip maili: alıcı kümesi) başına gönderimler.
type maintCollector struct {
	mu     sync.Mutex
	groups []*maintGroup
}

func (c *maintCollector) add(ctx context.Context, ch chstore.NotificationChannel, p chstore.Problem, relKind, relID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maintReleaseOf(ctx).queued = true
	it := maintItem{ctx: ctx, p: p, relKind: relKind, relID: relID}
	for _, g := range c.groups {
		if g.ch.ID == ch.ID && g.ch.Type == ch.Type && g.ch.Name == ch.Name && string(g.ch.Config) == string(ch.Config) {
			g.items = append(g.items, it)
			return
		}
	}
	c.groups = append(c.groups, &maintGroup{ch: ch, items: []maintItem{it}})
}

// flushMaintenance — toplananları gönderir: eşiğe kadar tek tek, üstünde özet.
// Her mesajdan hemen önce o mesajdaki kayıtlar kapatılır; çökmede en çok
// gönderilmekte olan mesaj ile aynı Problem'lerin sıradaki kanalları kaybolur.
func (n *Notifier) flushMaintenance(ctx context.Context, col *maintCollector, now time.Time, stopped func() bool) {
	for _, g := range col.groups {
		size := 1
		if len(g.items) > maintSummaryOver {
			size = len(g.items)
		}
		for part := range slices.Chunk(g.items, size) {
			n.flushMaintItems(g.ch, n.claimMaintItems(ctx, g.ch, part, stopped), now)
		}
	}
}

// claimMaintItems — gönderilecek kalemler: kaydı kapatılabilenlerden kanalın
// tekrar tabanını geçenler. Durduruluyorsa yeni kayıt kapatılmaz, yalnız kaydı
// önceki kanalda kapatılmış Problem'ler tamamlanır.
func (n *Notifier) claimMaintItems(ctx context.Context, ch chstore.NotificationChannel, items []maintItem, stopped func() bool) []maintItem {
	rs := make([]*maintRelease, len(items))
	for i, it := range items {
		rs[i] = maintReleaseOf(it.ctx)
	}
	if !stopped() {
		n.settleReleases(ctx, rs...)
	}
	var out []maintItem
	for i, it := range items {
		if !rs[i].settled {
			continue
		}
		if ch.ID != "" { // ekip mailinin kendi kapısı var (HasNotification)
			if ok, _ := n.allowChannelSend(it.p.ID, ch.ID, it.p.Status, it.p.Severity, it.p.StartedAt); !ok {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

func (n *Notifier) flushMaintItems(ch chstore.NotificationChannel, items []maintItem, now time.Time) {
	if len(items) == 0 {
		return
	}
	if len(items) <= maintSummaryOver {
		for _, it := range items {
			sctx := context.WithValue(it.ctx, maintReleaseKey{}, &maintRelease{m: maintReleaseOf(it.ctx).m})
			if err := n.sendOne(sctx, ch, it.p, it.relKind, it.relID); err != nil {
				log.Printf("[notify] %s (%s): %v", ch.Name, ch.Type, err)
			}
			n.queueInvestigationFollowUp(sctx, it.p)
		}
	} else {
		err := n.sendMaintSummary(&maintGroup{ch: ch, items: items}, now)
		if err != nil {
			log.Printf("[notify] bakım özeti %s (%s): %v", ch.Name, ch.Type, err)
		}
		// Her Problem için ayrı kayıt: ekip maili tekilleştirmesi, ÇÖZÜLDÜ
		// kararı ve Problem'in bildirim geçmişi bu satırları okur.
		for _, it := range items {
			n.recordNotification(it.ctx, ch, it.p, it.relKind, it.relID, err)
		}
	}
	for _, it := range items {
		r := maintReleaseOf(it.ctx)
		for _, f := range r.commit {
			f()
		}
		r.commit = nil
	}
}

// sendMaintSummary — bir kanalın tek özeti. Webhook (operatörün tek-Problem
// şablonu) ve WhatsApp liste almaz: özet tek sentetik Problem olarak gider.
func (n *Notifier) sendMaintSummary(g *maintGroup, now time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	items := append([]maintItem(nil), g.items...)
	sort.SliceStable(items, func(i, j int) bool {
		if a, b := prioRankTR(items[i].p.Priority), prioRankTR(items[j].p.Priority); a != b {
			return a > b
		}
		return items[i].p.StartedAt < items[j].p.StartedAt
	})
	c := countMaint(items)
	title, intro := c.title(), c.intro()
	rows := n.maintSummaryRows(items, now)
	if g.ch.Type == "webhook" || g.ch.Type == "whatsapp" {
		return n.dispatch(ctx, g.ch, maintSummaryProblem(title, intro, rows, items, now))
	}
	return n.sendListTo(ctx, g.ch, "Coremetry · "+title, listText(intro, rows), listHTML("Coremetry · "+title, intro, rows))
}

// maintCounts — özetteki kalemlerin tür sayıları; raised = problems içinde
// pencerede açılmamış, P1'e yükselmiş olanlar.
type maintCounts struct{ problems, incidents, exceptions, raised int }

func countMaint(items []maintItem) maintCounts {
	var c maintCounts
	for _, it := range items {
		switch maintKindOf(it.p) {
		case chstore.NotifyKindIncident:
			c.incidents++
		case chstore.NotifyKindException:
			c.exceptions++
		default:
			c.problems++
			if r := maintReleaseOf(it.ctx); r != nil && r.m.Escalated {
				c.raised++
			}
		}
	}
	return c
}

// String — SAF: "4 Problem, 2 incident ve 3 hata" (sıfır olan yazılmaz).
func (c maintCounts) String() string {
	var parts []string
	for _, k := range []struct {
		n    int
		name string
	}{{c.problems, "Problem"}, {c.incidents, "incident"}, {c.exceptions, "hata"}} {
		if k.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", k.n, k.name))
		}
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	last := len(parts) - 1
	return strings.Join(parts[:last], ", ") + " ve " + parts[last]
}

func (c maintCounts) title() string {
	verb := "açılan"
	switch {
	case c.allRaised():
		verb = "P1'e yükselen"
	case c.raised > 0:
		verb = "açılan ya da P1'e yükselen"
	}
	return fmt.Sprintf("Bakım sırasında %s %s hâlâ açık", verb, c)
}

func (c maintCounts) allRaised() bool {
	return c.raised > 0 && c == maintCounts{problems: c.raised, raised: c.raised}
}

func (c maintCounts) intro() string {
	if c.allRaised() {
		return "Bu Problem'ler bakım penceresi sırasında P1'e yükseldi; bildirimleri bu yüzden gecikti."
	}
	if c.raised > 0 {
		return "Bunlar bakım penceresi sırasında açıldı ya da P1'e yükseldi; bildirimleri bu yüzden gecikti."
	}
	switch c {
	case maintCounts{problems: c.problems}:
		return "Bu Problem'ler bakım penceresi sırasında açıldı; bildirimleri bu yüzden gecikti."
	case maintCounts{incidents: c.incidents}:
		return "Bu incident'lar bakım penceresi sırasında açıldı; bildirimleri bu yüzden gecikti."
	case maintCounts{exceptions: c.exceptions}:
		return "Bu hatalar bakım penceresi sırasında görüldü; bildirimleri bu yüzden gecikti."
	}
	return "Bunlar bakım penceresi sırasında açıldı; bildirimleri bu yüzden gecikti."
}

func (n *Notifier) maintSummaryRows(items []maintItem, now time.Time) []listRow {
	var rows []listRow
	for i, it := range items {
		if i == maintSummaryLines {
			r := listRow{Text: fmt.Sprintf("… ve %s daha", countMaint(items[i:]))}
			if base := n.PublicURL(); base != "" {
				r.Href = withNotifySrc(base + "/problems")
			}
			return append(rows, r)
		}
		var std chstore.ProblemStandard
		if v := alertViewOf(it.ctx); v != nil {
			std = v.Std
		} else {
			std = chstore.StandardizeProblem(it.p, chstore.StdFacts{Now: now})
		}
		line := digestLine(digestItemOf(it.p, std, it.p.Priority, "", now), now, tzdefault.Location())
		rows = append(rows, listRow{Text: strings.TrimSpace(priorityTag(it.p) + " " + strings.TrimPrefix(line, "• ")), Href: n.subjectURL(it.p)})
	}
	return rows
}

// maintSummaryProblem — SAF: özetin tek-Problem gövdesi; şiddet ve öncelik
// kalemlerin en yükseği (items önceliğe göre sıralı).
func maintSummaryProblem(title, intro string, rows []listRow, items []maintItem, now time.Time) chstore.Problem {
	p := chstore.Problem{ID: fmt.Sprintf("%s%d", maintSummaryIDPrefix, now.Unix()), RuleID: strings.TrimSuffix(maintSummaryIDPrefix, ":"),
		RuleName: title, Service: "coremetry", Metric: "maintenance", Status: "open", Severity: items[0].p.Severity,
		Priority: items[0].p.Priority, StartedAt: items[0].p.StartedAt, Value: float64(len(items)), Description: listText(intro, rows)}
	for _, it := range items {
		if severityRank(it.p.Severity) > severityRank(p.Severity) {
			p.Severity = it.p.Severity
		}
		p.StartedAt = min(p.StartedAt, it.p.StartedAt)
	}
	return p
}
