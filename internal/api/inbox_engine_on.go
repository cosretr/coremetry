package api

import (
	"context"
	"slices"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// inbox_engine_on.go — Problems sayfası yeni Problem motoru devredeyken (`on`):
// varsayılan tür yalnız Problem, yeni motorun sahiplendiği eski satırlar gizli.
// Exception ve anomali çipleri sayılarıyla kalır; ?old=1 eski satırları da
// getirir. Öteki kiplerde istek, anahtar ve gövde aynen eskisidir.

// inboxOldParam — "eski motorun satırlarını da göster".
const inboxOldParam = "old"

// inboxKindsDefaultEngine — önyüz ikizi inboxFilters KIND_DEFAULT_ENGINE.
var inboxKindsDefaultEngine = []string{"problem"}

func problemEngineOn() bool { return chstore.CurrentProblemEngine().Mode == chstore.ProblemEngineOn }

// inboxHidesOld — SAF: sahiplenilen eski satırlar gizlenir mi.
func inboxHidesOld(engineOn bool, old string) bool { return engineOn && old != "1" }

// inboxEngineKeySuffix — SAF: önbellek anahtarı eki; kip `on` değilken "".
func inboxEngineKeySuffix(engineOn, hideOld bool) string {
	switch {
	case !engineOn:
		return ""
	case hideOld:
		return ":engine=hide"
	}
	return ":engine=all"
}

// inboxEngineScope — SAF: sayım kapsamı listeyle aynı satırları saysın.
func inboxEngineScope(sc chstore.ProblemCountScope, hideOld bool) chstore.ProblemCountScope {
	if hideOld {
		sc.EngineOwned = chstore.EngineOwnedHide
	}
	return sc
}

// withInboxEngine — `on` iken gövdeye gizlenen eski satır sayısı. hidden < 0 =
// sayılamadı: sayfa "gizli satır yok" demesin.
func withInboxEngine(body map[string]any, engineOn, hideOld bool, hidden int) map[string]any {
	if engineOn {
		body["engineOn"], body["engineOldHidden"] = true, 0
		if hideOld {
			body["engineOldHidden"] = hidden
		}
	}
	return body
}

// countInboxOldHidden — gizlenen eski satır sayısı, listenin şeridi ve
// kapsamıyla (servis araması sayıma inmez, bugünkü çiplerdeki gibi). -1 =
// okunamadı.
func (s *Server) countInboxOldHidden(ctx context.Context, sc chstore.ProblemCountScope, subject string) int {
	sc.EngineOwned = chstore.EngineOwnedOnly
	m, err := s.store.CountProblemsBySubject(ctx, sc)
	if err != nil {
		return -1
	}
	return int(inboxLaneProblemCount(m, subject))
}

// countShownKinds — öncelik sayıları ve en eski kayıt yalnız seçili türlerden:
// anomaliler seçili olmasa da okunur, sayım cümlesi listeden büyük çıkardı.
// Tür çiplerinin sayısı değişmez.
func countShownKinds(counts map[string]int, items []InboxItem, kinds []string) (oldest int64) {
	var shown []InboxItem
	for _, it := range items {
		if slices.Contains(kinds, it.Kind) || slices.Contains(kinds, "problem") && inboxRowInProblemBucket(it) {
			shown = append(shown, it)
		}
	}
	for _, p := range inboxPriosAll {
		counts[p] = 0
	}
	for _, it := range shown {
		if _, ok := counts[it.Priority]; ok {
			counts[it.Priority]++
		}
	}
	return inboxOldestFirstSeen(shown)
}
