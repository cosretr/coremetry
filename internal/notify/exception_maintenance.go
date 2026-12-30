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
// Oracle P1'i susunca soğuma defteri (e.sent) olağan yolu exOracleP1Cooldown
// boyunca kapatır. Grup P2'ye indiyse güncel önceliğiyle gider; durduysa kayıt
// soğuma dolana dek bekler, yoksa yeniden P1 olan grup kimseye bildirilmezdi.

import (
	"context"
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
	st.notify = admitted && heldExceptionCurrent(id, g, prio, gnow)
	// Grubun Sustur'u P1 kimliğini de susturur (kanal yoluyla aynı). Kendi
	// kimliğinin Sustur'una huni bakar.
	if base := heldExceptionBase(id, g, prio); st.notify && base != id && e.ignored != nil && !silenced(st.p) {
		muted, err := e.ignored(ctx, base)
		if err != nil {
			return maintException{unknown: true}
		}
		st.notify, st.muted = !muted, muted
	}
	return st
}

// heldExceptionBase — SAF: kimliğin Sustur'una uyduğu taban kimlik.
func heldExceptionBase(id string, g chstore.ExceptionGroup, prio string) string {
	switch id {
	case exceptionOracleP1ID(g.Fingerprint):
		if prio != "P1" { // P2 olarak gidiyor: o durumun kendi kimliği
			return exceptionGroupID(g.Fingerprint, g.State)
		}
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
	ora := chstore.IsOracleGroup(g.Fingerprint)
	switch id {
	case exceptionOracleP1ID(g.Fingerprint):
		return ora // P2'ye inmişse de: olağan yol tabanı da gönderilmiş sayıyor
	case exceptionGroupID(g.Fingerprint, g.State):
		// P2 iken atlanıp sonra P1 olan: P1'in kendi kimliği var, olağan yoldan gider.
		return prio == "P2" || (!ora && g.State == chstore.ExStateNew)
	case exceptionRegressionP1ID(g.Fingerprint, g.ResolvedAt):
		return !ora && g.State == chstore.ExStateRegressed
	}
	return false // grup o günden beri çözüldü ya da yeniden döndü: o olayın kendi bildirimi var
}

// oracleP1Cooling — SAF: kayıt bir Oracle P1'inin ve olağan yolun soğuması sürüyor.
func oracleP1Cooling(m chstore.MaintenanceNotice, now time.Time) bool {
	fp := exceptionGroupFingerprint(m.ProblemID)
	return chstore.IsOracleGroup(fp) && m.ProblemID == exceptionOracleP1ID(fp) && now.UnixNano()-m.HeldAt < int64(exOracleP1Cooldown)
}

// maintAlsoSent — SAF: gönderimi bu kaydı da bildirilmiş sayan ikinci kimlik.
// P1 kaydı P2 olarak bırakılırken grubun taban kimliği: yeniden başlayan süreç
// onu olağan yoldan göndermiş olabilir. "" = yok.
func maintAlsoSent(d maintDue) string {
	if d.m.Kind != chstore.NotifyKindException || d.p.Priority != "P2" {
		return ""
	}
	return exceptionGroupID(exceptionGroupFingerprint(d.m.ProblemID), strings.TrimPrefix(d.p.RuleID, chstore.ExceptionGroupRulePrefix))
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
	case m.Fresh(now), found && (silenced("critical") || silenced("warning")):
		return chstore.MaintenanceNoticeWait
	case found && !st.muted && oracleP1Cooling(m, now):
		return chstore.MaintenanceNoticeWait
	}
	return chstore.MaintenanceNoticeDrop
}

// newestPerException — SAF: bir grubun P2 ve P1 kimlikleri birlikte bekliyorsa
// yalnız sonuncusu gider; ikinci dönüş kapatılacak eskiler.
func newestPerException(due []maintDue) ([]maintDue, []chstore.MaintenanceNotice) {
	newest := map[string]int64{}
	for _, d := range due {
		if d.m.Kind == chstore.NotifyKindException {
			fp := exceptionGroupFingerprint(d.m.ProblemID)
			newest[fp] = max(newest[fp], d.m.HeldAt)
		}
	}
	var older []chstore.MaintenanceNotice
	due = slices.DeleteFunc(due, func(d maintDue) bool {
		if d.m.Kind != chstore.NotifyKindException || d.m.HeldAt == newest[exceptionGroupFingerprint(d.m.ProblemID)] {
			return false
		}
		older = append(older, d.m)
		return true
	})
	return due, older
}
