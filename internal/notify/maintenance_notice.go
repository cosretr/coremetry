package notify

// maintenance_notice.go — bakım penceresinde açılan Problem'in geciken bildirimi.
//
// Pencere yüzünden AÇILIŞ bildirimi atlanınca kalıcı bir kayıt yazılır
// (chstore/notify_maintenance.go). Lider kilitli döngü kayıtları okur; Problem'i
// susturan pencere kalmadıysa ve Problem hâlâ açıksa bildirimi olağan huniden
// (SendProblemAlert) bir kez gönderir. Susturma her tikte "şu an aktif pencere
// var mı" diye sorulur: birbirine değen pencerelerde sonuncusu beklenir,
// tekrarlayan ve elle kapatılan pencere ayrıca ele alınmaz.
//
// EN ÇOK BİR KEZ: kayıt gönderimden ÖNCE kapatılır; kapatılamazsa gönderim yok,
// sonraki tik yeniden dener. Kapatma ile gönderim arasında çökme bildirimi
// kaybettirir (yinelenen mesaj yerine bu seçildi).
//
// Kayıt YAZILMAYANLAR: açılış olmayan yeniden ateşleme (WithRefire), çözülme,
// problems tablosunda satırı olmayan bildirimler (incident, exception grubu).
// Bu sürümden önce atlananların kaydı yoktur, geriye dönük gönderim olmaz.
//
// YAĞMUR: aynı tikte maintSummaryOver'dan çok Problem bırakılıyorsa her biri
// yine huniden geçer ama gönderim toplanır (maintCollector); kanal başına
// eşikten çok kalem varsa tek özet gider (P3 özetinin gönderim yolu, digest.go).

import (
	"context"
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
)

type refireKey struct{}

// WithRefire — çağıran, zaten açık bir Problem'i yeniden bildiriyor (şiddet
// yükselmesi). Bakım penceresine denk gelirse sonradan "açıldı" diye gitmez.
func WithRefire(ctx context.Context) context.Context {
	return context.WithValue(ctx, refireKey{}, true)
}

type maintReleaseKey struct{}

// maintRelease — pencere sonrası gönderimin bağlamı; col doluysa sendOne
// göndermez, toplar.
type maintRelease struct {
	heldAt int64
	col    *maintCollector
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
	if maintReleaseOf(ctx) == nil {
		return desc
	}
	note := maintNoteEN
	if alertViewOf(ctx) != nil {
		if c.Type != "webhook" {
			return desc
		}
		note = maintNoteTR
	}
	return strings.TrimSpace(desc + " " + note)
}

// maintBook — döngünün süreç-içi defteri + test kancaları (nil = store).
type maintBook struct {
	mu   sync.Mutex
	done map[string]maintDone // problem kimliği → bu süreçte kapatılan kayıt

	put      func(ctx context.Context, m chstore.MaintenanceNotice) error
	clear    func(ctx context.Context, m chstore.MaintenanceNotice) error
	list     func(ctx context.Context) ([]chstore.MaintenanceNotice, error)
	windows  func(ctx context.Context) ([]chstore.MaintenanceWindow, error)
	problems func(ctx context.Context, ids []string) ([]chstore.Problem, error)
	sends    func(ctx context.Context, ms []chstore.MaintenanceNotice) (map[string]int64, error)
	send     func(ctx context.Context, p chstore.Problem)
}

// maintDone — kapatılan kaydın kimliği (heldAt): gecikmiş replika aynı kaydı
// yeniden gösterirse ikinci gönderim olmasın.
type maintDone struct{ heldAt, at int64 }

// holdForMaintenance — SendProblemAlert, pencere yüzünden göndermediğinde.
func (n *Notifier) holdForMaintenance(ctx context.Context, p chstore.Problem) {
	if p.Status != "open" || p.ID == "" || ctx.Value(refireKey{}) != nil || chstore.OpenHoldNotifyOnly(p.RuleID, p.Kind) {
		return
	}
	m := chstore.MaintenanceNotice{ProblemID: p.ID, StartedAt: p.StartedAt, HeldAt: time.Now().UnixNano()}
	put := n.maint.put
	if put == nil {
		put = n.store.PutMaintenanceNotice
	}
	var err error
	for try := range 3 { // tek fırsat: açılış bir daha çağrılmaz
		if try > 0 {
			time.Sleep(time.Duration(try) * 500 * time.Millisecond)
		}
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err = put(wctx, m)
		cancel()
		if err == nil {
			return
		}
	}
	log.Printf("[notify] bakım bildirimi: kayıt yazılamadı %s: %v — pencere bitince bildirilmeyecek", p.ID, err)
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

// maintNoticeRound — bir tur. Herhangi bir okuma hatasında hiçbir şey
// gönderilmez ve hiçbir kayıt kapatılmaz.
func (n *Notifier) maintNoticeRound(ctx context.Context, now time.Time, leading func() bool) {
	list := n.maint.list
	if list == nil {
		list = n.store.ListMaintenanceNotices
	}
	all, err := list(ctx)
	if err != nil {
		log.Printf("[notify] bakım bildirimi: bekleyenler okunamadı: %v", err)
		return
	}
	pending := n.maintUndone(all, now)
	if len(pending) == 0 {
		return
	}
	wins, err := n.freshMaintenanceWindows(ctx)
	if err != nil {
		log.Printf("[notify] bakım bildirimi: pencere listesi okunamadı: %v — gönderilmiyor, sonraki tur bakılacak", err)
		return
	}
	byID, err := n.maintProblems(ctx, pending)
	if err != nil {
		log.Printf("[notify] bakım bildirimi: Problem'ler okunamadı: %v", err)
		return
	}
	pol := chstore.CurrentNotifyPolicy()
	var due []maintDue
	var dropped []chstore.MaintenanceNotice
	for _, m := range pending {
		p, ok := byID[m.ProblemID]
		var pp *chstore.Problem
		if ok {
			pp = &p
		}
		switch chstore.MaintenanceNoticeVerdict(m, pp, ok && chstore.IsMaintenanceActive(wins, p.Service, p.Severity, now), now) {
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
			dropped = append(dropped, d.m) // pencereden önce ya da yükselmeyle zaten bildirildi
			return true
		})
	}
	for _, m := range dropped {
		n.settleMaintenance(ctx, m, now)
	}
	n.releaseMaintenance(ctx, due, now, leading)
}

// maintUndone — bu süreçte kapatılmamış kayıtlar; eski defter satırları düşer.
func (n *Notifier) maintUndone(all []chstore.MaintenanceNotice, now time.Time) []chstore.MaintenanceNotice {
	n.maint.mu.Lock()
	defer n.maint.mu.Unlock()
	for id, d := range n.maint.done {
		if now.UnixNano()-d.at > int64(maintDoneTTL) {
			delete(n.maint.done, id)
		}
	}
	var out []chstore.MaintenanceNotice
	for _, m := range all {
		if n.maint.done[m.ProblemID].heldAt != m.HeldAt {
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

func (n *Notifier) maintProblems(ctx context.Context, pending []chstore.MaintenanceNotice) (map[string]chstore.Problem, error) {
	read := n.maint.problems
	if read == nil {
		read = func(ctx context.Context, ids []string) ([]chstore.Problem, error) {
			return n.store.ListProblems(ctx, chstore.ProblemFilter{IDs: ids, Limit: len(ids)})
		}
	}
	out := make(map[string]chstore.Problem, len(pending))
	for part := range slices.Chunk(pending, maintReadChunk) {
		ids := make([]string, len(part))
		for i, m := range part {
			ids[i] = m.ProblemID
		}
		ps, err := read(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			out[p.ID] = p
		}
	}
	return out, nil
}

// settleMaintenance — kaydı kapatır; false = kapatılamadı, gönderme.
func (n *Notifier) settleMaintenance(ctx context.Context, m chstore.MaintenanceNotice, now time.Time) bool {
	clr := n.maint.clear
	if clr == nil {
		clr = n.store.ClearMaintenanceNotice
	}
	if err := clr(ctx, m); err != nil {
		log.Printf("[notify] bakım bildirimi: kayıt kapatılamadı %s: %v — sonraki tur yeniden denenecek", m.ProblemID, err)
		return false
	}
	n.maint.mu.Lock()
	if n.maint.done == nil {
		n.maint.done = map[string]maintDone{}
	}
	n.maint.done[m.ProblemID] = maintDone{heldAt: m.HeldAt, at: now.UnixNano()}
	n.maint.mu.Unlock()
	return true
}

func (n *Notifier) releaseMaintenance(ctx context.Context, due []maintDue, now time.Time, leading func() bool) {
	if len(due) == 0 {
		return
	}
	var col *maintCollector
	if len(due) > maintSummaryOver {
		col = &maintCollector{}
	}
	send := n.maint.send
	if send == nil {
		send = n.SendProblemAlert
	}
	sent := 0
	for _, d := range due {
		if ctx.Err() != nil || !leading() {
			break // kalanların kaydı duruyor
		}
		if !n.settleMaintenance(ctx, d.m, now) {
			continue
		}
		// Kaydı kapatılan bildirim turun süresi dolsa da yarıda kesilmez.
		send(context.WithValue(context.WithoutCancel(ctx), maintReleaseKey{}, &maintRelease{heldAt: d.m.HeldAt, col: col}), d.p)
		sent++
	}
	if col != nil {
		n.flushMaintenance(col, now)
	}
	log.Printf("[notify] bakım bildirimi: pencere bitti, hâlâ açık %d Problem huniye verildi", sent)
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
func (n *Notifier) flushMaintenance(col *maintCollector, now time.Time) {
	for _, g := range col.groups {
		if len(g.items) <= maintSummaryOver {
			for _, it := range g.items {
				ctx := context.WithValue(it.ctx, maintReleaseKey{}, &maintRelease{heldAt: maintReleaseOf(it.ctx).heldAt})
				if err := n.sendOne(ctx, g.ch, it.p, it.relKind, it.relID); err != nil {
					log.Printf("[notify] %s (%s): %v", g.ch.Name, g.ch.Type, err)
				}
				n.queueInvestigationFollowUp(ctx, it.p)
			}
			continue
		}
		err := n.sendMaintSummary(g, now)
		if err != nil {
			log.Printf("[notify] bakım özeti %s (%s): %v", g.ch.Name, g.ch.Type, err)
		}
		// Her Problem için ayrı kayıt: ekip maili tekilleştirmesi, ÇÖZÜLDÜ
		// kararı ve Problem'in bildirim geçmişi bu satırları okur.
		for _, it := range g.items {
			n.recordNotification(it.ctx, g.ch, it.p, it.relKind, it.relID, err)
		}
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
	title := maintSummaryTitle(len(items))
	rows := n.maintSummaryRows(items, now)
	if g.ch.Type == "webhook" || g.ch.Type == "whatsapp" {
		return n.dispatch(ctx, g.ch, maintSummaryProblem(title, rows, items, now))
	}
	return n.sendListTo(ctx, g.ch, "Coremetry · "+title, listText(maintSummaryIntro, rows), listHTML("Coremetry · "+title, maintSummaryIntro, rows))
}

const maintSummaryIntro = "Bu Problem'ler bakım penceresi sırasında açıldı; bildirimleri bu yüzden gecikti."

func maintSummaryTitle(count int) string {
	return fmt.Sprintf("Bakım sırasında açılan %d Problem hâlâ açık", count)
}

func (n *Notifier) maintSummaryRows(items []maintItem, now time.Time) []listRow {
	var rows []listRow
	for i, it := range items {
		if i == maintSummaryLines {
			r := listRow{Text: fmt.Sprintf("… ve %d Problem daha", len(items)-i)}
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
		rows = append(rows, listRow{Text: strings.TrimSpace(priorityTag(it.p) + " " + strings.TrimPrefix(line, "• ")), Href: n.problemURL(it.p.ID)})
	}
	return rows
}

// maintSummaryProblem — SAF: özetin tek-Problem gövdesi; şiddet ve öncelik
// kalemlerin en yükseği (items önceliğe göre sıralı).
func maintSummaryProblem(title string, rows []listRow, items []maintItem, now time.Time) chstore.Problem {
	p := chstore.Problem{ID: fmt.Sprintf("%s%d", maintSummaryIDPrefix, now.Unix()), RuleID: strings.TrimSuffix(maintSummaryIDPrefix, ":"),
		RuleName: title, Service: "coremetry", Metric: "maintenance", Status: "open", Severity: items[0].p.Severity,
		Priority: items[0].p.Priority, StartedAt: items[0].p.StartedAt, Value: float64(len(items)), Description: listText(maintSummaryIntro, rows)}
	for _, it := range items {
		if severityRank(it.p.Severity) > severityRank(p.Severity) {
			p.Severity = it.p.Severity
		}
		p.StartedAt = min(p.StartedAt, it.p.StartedAt)
	}
	return p
}
