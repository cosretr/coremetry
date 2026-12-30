package notify

// exception_maintenance.go — bakım penceresinde susan exception / HTTP hatası /
// Oracle grubunun bırakma koşulu (maintenance_notice.go).
//
// Pencere bitince grup kanal yolunun KENDİ koşullarını hâlâ sağlıyorsa gider:
// durumu new / regressed, önceliği P1 / P2, son 10 dk içinde görülmüş, kaynağı
// bildirime açık, susturulmamış. Tek istisna "ilk görülme ≤ 15 dk": o kapı
// açılışı tanır, kayıt açılışın zaten tanındığını söyler. Kaynak özeti üye üye
// kaydedilir (withMaintMembers); çoksa bakım özeti tek mesaj yapar.

import (
	"context"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// maintException — bekleyen bir exception kaydının şu anki hâli.
type maintException struct {
	p       chstore.Problem
	notify  bool // bildirim koşullarını sağlıyor
	unknown bool // koşul okunamadı: bekle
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
	if base := heldExceptionBase(id, g); st.notify && base != id && e.ignored != nil && !silenced(st.p) {
		muted, err := e.ignored(ctx, base)
		if err != nil {
			return maintException{unknown: true}
		}
		st.notify = !muted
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
	ora := chstore.IsOracleGroup(g.Fingerprint)
	switch id {
	case exceptionOracleP1ID(g.Fingerprint):
		return ora && prio == "P1"
	case exceptionGroupID(g.Fingerprint, g.State):
		// P2 iken atlanıp sonra P1 olan: P1'in kendi kimliği var, olağan yoldan gider.
		return prio == "P2" || (!ora && g.State == chstore.ExStateNew)
	case exceptionRegressionP1ID(g.Fingerprint, g.ResolvedAt):
		return !ora && g.State == chstore.ExStateRegressed
	}
	return false // grup o günden beri çözüldü ya da yeniden döndü: o olayın kendi bildirimi var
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
