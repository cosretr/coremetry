package notify

// exception_maintenance.go — bakım penceresinde susan exception / HTTP hatası /
// Oracle grubunun bırakma koşulu (maintenance_notice.go).
//
// Pencere bitince grup kanal yolunun KENDİ koşullarını hâlâ sağlıyorsa gider:
// durumu new / regressed, önceliği P1 / P2, son 10 dk içinde görülmüş, kaynağı
// bildirime açık, susturulmamış. Tek istisna "ilk görülme ≤ 15 dk": o kapı
// açılışı tanır, kayıt açılışın zaten tanındığını söyler. Kaynak özeti üye üye
// kaydedilir (withMaintMembers); çoksa bakım özeti tek mesaj yapar.
//
// P1 susunca defter (e.sent) olağan yolu bir süre kapatır (heldP1Wait). Grup o
// arada P2'ye indiyse P2 kendi kimliğiyle gider (lowerHeldP1); P1 kaydı, grup
// P2 olsun durmuş olsun, süre dolana dek bekler. Yoksa yeniden P1 olan grup
// kimseye bildirilmezdi.
//
// P1 ekip maili (exception_notifier.go run) kayıt tutmaz: koşulları her tikte
// yeniden sorulan bir listedir, "gitti" bilgisi de kendi satırıdır (parmak izi +
// ekip kanalı). Pencerede tik geçilir, pencere bitince koşul sürüyorsa ilk tik
// gönderir. Kanal kaydı bu satırı, mail de kanal kaydını okumaz.

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// maintException — bekleyen bir exception kaydının şu anki hâli.
type maintException struct {
	p       chstore.Problem
	notify  bool // bildirim koşullarını sağlıyor
	unknown bool // koşul okunamadı: bekle
	muted   bool // Sustur'lanmış
	// lower — P1 kaydının grubu P2'ye indi: P2 bildiriminin kimliği.
	lower string
	again bool // P1 kaydı aynı olaya ait: grup yeniden P1 olursa bu kayıt gider
}

// maintStates — kimlik → şu anki hâl; grubu kalmayan kimlik yok. Döngü ayrı
// goroutine'dedir: e.sent defterine dokunmaz.
func (e *ExceptionNotifier) maintStates(ctx context.Context, ids []string, now time.Time, silenced func(chstore.Problem) bool) (map[string]maintException, error) {
	out := make(map[string]maintException, len(ids))
	for part := range slices.Chunk(ids, maintReadChunk) {
		fps := make([]string, len(part))
		for i, id := range part {
			fps[i] = exceptionGroupFingerprint(id)
		}
		groups, err := e.groups(ctx, fps)
		if err != nil {
			return nil, err
		}
		for i, id := range part {
			if g, ok := groups[fps[i]]; ok {
				out[id] = e.maintState(ctx, id, g, now, silenced)
			}
		}
	}
	return out, nil
}

func (e *ExceptionNotifier) maintState(ctx context.Context, id string, g chstore.ExceptionGroup, now time.Time, silenced func(chstore.Problem) bool) maintException {
	if e.prio == nil {
		return maintException{unknown: true}
	}
	if chstore.IsOracleGroup(g.Fingerprint) && e.oracleRef != nil {
		if ref, ok := e.oracleRef(g); ok && ref.Unread {
			return maintException{unknown: true}
		}
	}
	admitted, gnow := e.admit(g, now)
	prio, reason := e.prio(g)
	st := maintException{p: exceptionGroupProblem(g, g.State, prio, reason)}
	st.p.ID = id
	st.again = heldP1Event(id, g)
	live := admitted && heldExceptionCurrent(id, g, prio, gnow)
	if st.again && prio == "P2" {
		if live {
			st.lower = exceptionGroupID(g.Fingerprint, g.State)
		}
		return st
	}
	st.notify = live
	// Grubun Sustur'u P1 kimliğini de susturur (kanal yoluyla aynı). Kendi
	// kimliğinin Sustur'una huni bakar.
	if base := heldExceptionBase(id, g); st.notify && base != id && e.ignored != nil && !silenced(st.p) {
		muted, err := e.ignored(ctx, base)
		if err != nil {
			return maintException{unknown: true}
		}
		st.notify, st.muted = !muted, muted
	}
	return st
}

// heldExceptionBase — SAF: kimliğin Sustur'una uyduğu taban kimlik.
func heldExceptionBase(id string, g chstore.ExceptionGroup) string {
	switch id {
	case exceptionOracleP1ID(g.Fingerprint):
		return exceptionGroupID(g.Fingerprint, chstore.ExStateNew)
	case exceptionRegressionP1ID(g.Fingerprint, g.ResolvedAt):
		return exceptionGroupID(g.Fingerprint, chstore.ExStateRegressed)
	}
	return id
}

// heldExceptionCurrent — SAF: atlanan bildirim grubun ŞU ANKİ durumunun
// bildirimi mi ve kanal koşulları sürüyor mu.
func heldExceptionCurrent(id string, g chstore.ExceptionGroup, prio string, gnow time.Time) bool {
	if g.Occurrences < exChannelMinOccur || time.Duration(gnow.UnixNano()-g.LastSeen) > exChannelActiveWin ||
		(prio != "P1" && prio != "P2") || (g.State != chstore.ExStateNew && g.State != chstore.ExStateRegressed) {
		return false
	}
	if id == exceptionGroupID(g.Fingerprint, g.State) {
		// P2 iken atlanıp sonra P1 olan: P1'in kendi kimliği var, olağan yoldan gider.
		return prio == "P2" || (!chstore.IsOracleGroup(g.Fingerprint) && g.State == chstore.ExStateNew)
	}
	return heldP1Event(id, g) // değilse grup çözüldü ya da yeniden döndü: o olayın kendi bildirimi var
}

// heldP1Event — SAF: kimlik, grubun şu anki olayının P1 kimliği mi.
func heldP1Event(id string, g chstore.ExceptionGroup) bool {
	if chstore.IsOracleGroup(g.Fingerprint) {
		return id == exceptionOracleP1ID(g.Fingerprint)
	}
	return g.State == chstore.ExStateRegressed && id == exceptionRegressionP1ID(g.Fingerprint, g.ResolvedAt)
}

// heldP1Wait — SAF: olağan yolun P1 kimliğini kapalı tuttuğu süre (0 = P1 kaydı
// değil): Oracle'da soğuma, geri dönen grupta defterin ömrü.
func heldP1Wait(id string) time.Duration {
	fp := exceptionGroupFingerprint(id)
	switch {
	case id == exceptionOracleP1ID(fp):
		return exOracleP1Cooldown
	case strings.HasPrefix(id, exceptionRegressionP1ID(fp, nil)):
		return exSentKeep
	}
	return 0
}

// maintNoticeLower — kaydın kararı: P2 ayrı kayıtla gider, P1 kaydı bekler.
const maintNoticeLower = "lower"

// lowerHeldP1 — grubu P2'ye inmiş P1 kayıtları için P2 kaydını ekler ve P1
// kaydını Lowered yapar (tek yazım; yazılamazsa sonraki tur). true = pending değişti.
func (n *Notifier) lowerHeldP1(ctx context.Context, pending *[]chstore.MaintenanceNotice, subj maintSubjects, wins []chstore.MaintenanceWindow, now time.Time) bool {
	var was, put, rest []chstore.MaintenanceNotice
	for _, m := range *pending {
		if m.Kind == chstore.NotifyKindException && !m.Lowered {
			if _, v := subj.verdict(m, wins, now); v == maintNoticeLower {
				was = append(was, m)
				low := m
				low.ProblemID = subj.exceptions[m.ProblemID].lower
				m.Lowered = true
				put = append(put, m, low)
				continue
			}
		}
		rest = append(rest, m)
	}
	if len(put) == 0 {
		return false
	}
	if err := n.putMaintenance(ctx, put); err != nil {
		log.Printf("[notify] bakım bildirimi: %d P1 kaydı P2'ye ayrılamadı: %v — sonraki tur", len(was), err)
		return false
	}
	n.markMaintDone(was, now)
	*pending = append(rest, put...)
	return true
}

// maintExceptionVerdict — SAF: bekleyen exception kaydının kararı. Koşul pencere
// SÜRERKEN bozulduysa beklenir: grup pencere bitmeden yeniden başlayabilir ve
// kanal yolu aynı kimliği ikinci kez kaydetmez.
func maintExceptionVerdict(m chstore.MaintenanceNotice, st maintException, found bool, wins []chstore.MaintenanceWindow, now time.Time) string {
	silenced := func(sev string) bool {
		return chstore.IsMaintenanceActive(wins, st.p.Service, sev, now) ||
			(m.Service != "" && chstore.IsMaintenanceActive(wins, m.Service, sev, now))
	}
	switch {
	case st.unknown:
		return chstore.MaintenanceNoticeWait
	case st.notify:
		if silenced(st.p.Severity) {
			return chstore.MaintenanceNoticeWait
		}
		return chstore.MaintenanceNoticeSend
	case st.lower != "" && !m.Lowered:
		if silenced(st.p.Severity) {
			return chstore.MaintenanceNoticeWait
		}
		return maintNoticeLower
	case m.Fresh(now), found && (silenced("critical") || silenced("warning")):
		return chstore.MaintenanceNoticeWait
	case st.again && !st.muted && now.UnixNano()-m.HeldAt < int64(heldP1Wait(m.ProblemID)):
		return chstore.MaintenanceNoticeWait
	}
	return chstore.MaintenanceNoticeDrop
}

// newestPerException — SAF: bir grubun P2 ve P1 kimlikleri birlikte bekliyorsa
// yalnız sonuncusu gider; P1 giderken P2 kaydı da kapanır. İkinci dönüş
// kapatılacak eskiler.
func newestPerException(due []maintDue, pending []chstore.MaintenanceNotice) ([]maintDue, []chstore.MaintenanceNotice) {
	newest, p1 := map[string]int64{}, map[string]int64{}
	for _, d := range due {
		if d.m.Kind == chstore.NotifyKindException {
			fp := exceptionGroupFingerprint(d.m.ProblemID)
			newest[fp] = max(newest[fp], d.m.HeldAt)
			if heldP1Wait(d.m.ProblemID) > 0 {
				p1[fp] = max(p1[fp], d.m.HeldAt)
			}
		}
	}
	due = slices.DeleteFunc(due, func(d maintDue) bool {
		return d.m.Kind == chstore.NotifyKindException && d.m.HeldAt < newest[exceptionGroupFingerprint(d.m.ProblemID)]
	})
	var older []chstore.MaintenanceNotice
	for _, m := range pending {
		if m.Kind != chstore.NotifyKindException || slices.ContainsFunc(due, func(d maintDue) bool { return d.m == m }) {
			continue
		}
		fp := exceptionGroupFingerprint(m.ProblemID)
		// Bekleyen (gitmeyen) P1 kaydı P2 yüzünden kapanmaz.
		if heldP1Wait(m.ProblemID) == 0 && (m.HeldAt < newest[fp] || m.HeldAt <= p1[fp]) {
			older = append(older, m)
		}
	}
	return due, older
}

// rollupStillHeld — soğumadaki kaynak özeti aslında pencerede susmuş ve üyeleri
// hâlâ bekliyor mu: öyleyse kimseye bir şey gitmedi, yeni dalga özeti yeniden
// dener (pencere sürüyorsa üyeleri kaydedilir). wait: karar bu tikte verilemez;
// ya okuma hatası ya da susan üyeler hâlâ P1 ve bakım turu onları birazdan gönderecek.
func (e *ExceptionNotifier) rollupStillHeld(ctx context.Context, p chstore.Problem, cands []oracleP1Cand) (held, wait bool) {
	ids := e.heldRollups[p.ID]
	if len(ids) == 0 || e.maintPending == nil {
		return false, false
	}
	pending, err := e.maintPending(ctx)
	if err != nil {
		log.Printf("[exception-notifier] bekleyen bakım kayıtları okunamadı: %v — özet sonraki tikte", err)
		return false, true
	}
	for _, id := range ids {
		if !slices.ContainsFunc(pending, func(m chstore.MaintenanceNotice) bool { return m.ProblemID == id }) {
			delete(e.heldRollups, p.ID) // bırakıldı: soğuma geçerli
			return false, false
		}
	}
	if e.n.maintenanceSilenced(ctx, p.Service, p.Severity) {
		return true, false
	}
	for _, c := range cands {
		if slices.Contains(ids, exceptionOracleP1ID(c.g.Fingerprint)) {
			return false, true
		}
	}
	return true, false
}

// deliverRollup — kaynak özetini gönderir. Üyelerin bekleyen bakım kayıtları
// (süreç yeniden başlamışsa) önce kapatılır, yoksa aynı gruplar bakım turunda
// ikinci kez giderdi. Kayıtlar okunamazsa olağan bildirim durmaz.
func (e *ExceptionNotifier) deliverRollup(ctx context.Context, p chstore.Problem, ids []string, now time.Time) {
	if e.maintPending != nil {
		pending, err := e.maintPending(ctx)
		if err != nil {
			log.Printf("[exception-notifier] bekleyen bakım kayıtları okunamadı: %v", err)
		}
		pending = slices.DeleteFunc(pending, func(m chstore.MaintenanceNotice) bool {
			return m.Kind != chstore.NotifyKindException || !slices.Contains(ids, exceptionOracleP1ID(exceptionGroupFingerprint(m.ProblemID)))
		})
		if len(pending) > 0 && !e.n.maintenanceSilenced(ctx, p.Service, p.Severity) {
			e.n.settleMaintenance(ctx, pending, now)
		}
	}
	mm := &maintMembers{ids: ids}
	e.deliver(withMaintMembers(ctx, mm), p)
	if !mm.held {
		delete(e.heldRollups, p.ID)
		return
	}
	if e.heldRollups == nil {
		e.heldRollups = map[string][]string{}
	}
	e.heldRollups[p.ID] = append(e.heldRollups[p.ID], ids...)
}

// exceptionMailIO — P1 ekip mailinin okumaları.
type exceptionMailIO struct {
	list func(ctx context.Context, f chstore.ExceptionGroupFilter) ([]chstore.ExceptionGroup, error)
	sent func(ctx context.Context, fingerprint string) (bool, error)
	meta func(ctx context.Context, service string) (*chstore.ServiceMetadata, error)
}

func storeMailIO(store *chstore.Store) exceptionMailIO {
	return exceptionMailIO{
		list: store.ListExceptionGroups,
		sent: func(ctx context.Context, fp string) (bool, error) {
			return store.HasNotification(ctx, "exception", fp, teamRoutingChannelName)
		},
		meta: store.GetServiceMetadata,
	}
}

// mailInMaintenance — grubun servisi bakımda mı. Şiddet, aynı P1'in kanal
// bildiriminde sorulanla aynı: şiddeti süzen pencere ikisine aynı cevabı verir.
// Pencere listesi okunamazsa huninin kuralı geçerlidir (son bilinen liste).
func (e *ExceptionNotifier) mailInMaintenance(ctx context.Context, g chstore.ExceptionGroup) bool {
	return e.n.maintenanceSilenced(ctx, g.Service, exceptionGroupProblem(g, g.State, "P1", "").Severity)
}
