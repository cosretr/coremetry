package api

// exception_p1_gate.go — P1'e giriş kuralının uygulandığı TEK yer (kural ve
// hafıza: chstore/exception_p1_entry.go; operatör 2026-12-28: "Aç").
//
// Merdiven (exceptionPriorityAtMsg) aynen durur. Onun P1 dediği ama kuralın
// giriş nedeni bulamadığı grup "Kronik"tir: öncelik P3, gerekçe
// prio.ex.chronic. Listeler, rozet, bildirim, arama, döküm ve CoSRE önceliği
// exceptionPriority'den okuduğu için hepsi aynı tanımı görür.
//
// Kapı yalnız indirir: yeni P1 daima eskisinin alt kümesidir, P2/P3 değişmez.
// Kuralın açılması bu yüzden yeni bir bildirim doğurmaz.

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	exceptionChronicKey = "prio.ex.chronic"
	// inboxStatusChronic — Problems'ın Kronik görünümü (?status=chronic). Açık
	// görünüm bu satırları göstermez, sayısını chronicCount ile söyler.
	inboxStatusChronic = "chronic"
)

// exceptionP1Tracked — p1_entry_* kolonları yerinde mi (LoadExceptionTriage
// tazeler, ≤30 sn). false iken eski kural sürer.
var exceptionP1Tracked atomic.Bool

// exceptionP1RuleOn — giriş kuralı uygulanıyor mu.
func exceptionP1RuleOn(cfg chstore.ExceptionTriageConfig) bool {
	return !cfg.P1OldRule && exceptionP1Tracked.Load()
}

// exceptionP1KeySuffix — kural satır kümesini ve önceliği değiştirir, liste ve
// rozet önbellek anahtarına girer.
func exceptionP1KeySuffix(on bool) string {
	if on {
		return ":p1entry=1"
	}
	return ""
}

// exceptionPriorityGated — merdiven + giriş kuralı (Oracle grupları buraya gelmez).
func exceptionPriorityGated(g chstore.ExceptionGroup, cfg chstore.ExceptionTriageConfig, now time.Time) (string, string, *chstore.StdMsg) {
	prio, reason, msg := exceptionPriorityAtMsg(g, cfg, now)
	if prio != "P1" || !exceptionP1RuleOn(cfg) || chstore.ExceptionP1EntryCause(g, cfg) != "" {
		return prio, reason, msg
	}
	total, age := fmtThousands(g.Occurrences), time.Duration(now.UnixNano()-g.FirstSeen)
	return "P3", fmt.Sprintf("kronik · %s toplam · ilk görülme %s önce", total, shortDur(age)),
		chstore.NewStdMsg(exceptionChronicKey, "total", total, "ageSec", age.Seconds())
}

func inboxRowChronic(it InboxItem) bool {
	return it.PriorityReasonMsg != nil && it.PriorityReasonMsg.K == exceptionChronicKey
}

// splitInboxChronic — SAF: açık görünümden Kronik satırları çıkarır, Kronik
// görünümünde yalnız onları bırakır; diğer görünümlere dokunmaz. n: seçili
// türlerdeki Kronik satır sayısı, yani görünüm açılınca gelecek satır.
func splitInboxChronic(items []InboxItem, status string, kinds []string) (kept []InboxItem, n int) {
	if status != "open" && status != inboxStatusChronic {
		return items, 0
	}
	on := make(map[string]bool, len(kinds))
	for _, k := range kinds {
		on[k] = true
	}
	kept = items[:0]
	for _, it := range items {
		chronic := inboxRowChronic(it)
		if chronic && on[it.Kind] {
			n++
		}
		if chronic == (status == inboxStatusChronic) {
			kept = append(kept, it)
		}
	}
	return kept, n
}

// skippedKindCount — çekilmeyen exception türünün çip sayısı, görünümün
// göstereceği satırlarla aynı küme: açık görünümde Kronik'siz, Kronik
// görünümünde yalnız Kronik. Kronik olmak için toplam eşiği geçmiş olmak gerekir,
// ek okuma o satırlarla sınırlıdır.
func (s *Server) skippedKindCount(ctx context.Context, f chstore.ExceptionGroupFilter, status string, cfg chstore.ExceptionTriageConfig) (int, error) {
	total, err := int64(0), error(nil)
	if status != inboxStatusChronic {
		if total, err = s.store.CountExceptionGroups(ctx, f); err != nil {
			return 0, err
		}
	}
	if !exceptionP1RuleOn(cfg) || (status != "open" && status != inboxStatusChronic) {
		return int(total), nil
	}
	f.MinOccurrences, f.FloorExempt, f.FloorExemptRegressed = uint64(cfg.P1MinOccurrences), nil, false
	f.Oracle, f.Limit = "exclude", inboxExcScanMax
	groups, err := s.store.ListExceptionGroups(ctx, f)
	if err != nil {
		return int(total), nil // sayı Kronik'i de içerir, çip kaybolmaz
	}
	n := 0
	for _, g := range groups {
		if inboxRowChronic(exceptionToInbox(g)) {
			n++
		}
	}
	if status == inboxStatusChronic {
		return n, nil
	}
	return max(int(total)-n, 0), nil
}
