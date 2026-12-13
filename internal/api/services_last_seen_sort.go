package api

import (
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// services_last_seen_sort.go — v0.10.2631 (operatör: "tüm kolonlara göre
// sıralama olmalı"). Services listesinde "Last seen" sütunu v0.9.1317'den
// beri tıklanamazdı: değer service_seen MV'sinden, sayfalama BİTTİKTEN sonra
// damgalanıyordu, CH'nin ORDER BY'ı onu göremezdi.
//
// Sıra artık /api/services-metric-rank'in evren deseninde kurulur: süzgeçlere
// uyan tüm servisler (≤ servicesMetricRankUniverseMax, span sırasıyla) +
// süreç genelinde önbellekli service_seen anlık görüntüsü (tek satır/servis)
// → Go'da sırala → sayfa kes. Ek CH sorgusu yok (anlık görüntü zaten her
// sayfa isteğinde okunuyor).

// servicesLastSeenSortCol — FE sütun id'si = ?sort= anahtarı.
const servicesLastSeenSortCol = "lastSeen"

// servicesLastSeenOrder — SAF: evren (span sırasıyla) + görülme anlık
// görüntüsü → son görülmeye göre sıra (desc = en yeni önce). Son görülmesi
// bilinmeyen servis iki yönde de SONDA; eşitlikte evren sırası (kararlı).
func servicesLastSeenOrder(universe []chstore.ServiceSummary, seen map[string]chstore.ServiceSeen, dir string) []chstore.ServiceSummary {
	type keyed struct {
		i  int
		ns int64 // 0 = bilinmiyor
	}
	rows := make([]keyed, len(universe))
	for i, s := range universe {
		rows[i].i = i
		if sv, ok := seen[s.Name]; ok && !sv.LastSeen.IsZero() {
			rows[i].ns = sv.LastSeen.UnixNano()
		}
	}
	asc := strings.EqualFold(dir, "asc")
	sort.SliceStable(rows, func(a, b int) bool {
		ka, kb := rows[a].ns != 0, rows[b].ns != 0
		if ka != kb {
			return ka // bilinen önce
		}
		if rows[a].ns == rows[b].ns {
			return rows[a].i < rows[b].i
		}
		if asc {
			return rows[a].ns < rows[b].ns
		}
		return rows[a].ns > rows[b].ns
	})
	out := make([]chstore.ServiceSummary, 0, len(universe))
	for _, k := range rows {
		out = append(out, universe[k.i])
	}
	return out
}
