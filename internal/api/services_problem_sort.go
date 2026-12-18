package api

import (
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// services_problem_sort.go — 2026-12-18 (operatör onaylı mockup
// services-kolonlar.html: "Problem" sütunu sıralanabilir). Sıra TÜM
// sayfalarda doğru: en yüksek açık öncelik önce (P1 < P2 < P3), eşitlikte
// açık Problem sayısı çok olan önce, açık Problem'i olmayan servisler
// HER İKİ yönde de sonda (Last seen'deki "bilinmeyen sonda" kuralı). Yön
// yalnız açık Problem'li grubun kendi sırasını çevirir.
//
// NEDEN evren (≤10k servis) okunmuyor: açık Problem'li servisler küçük bir
// küme ve zaten bellekte (openProblemCountsCached — /api/services'in sağlık
// noktasını dolduran aynı anlık görüntü). Akış:
//  1. P = açık Problem'li servisler (süzgeç allowlist'iyle kesişim).
//  2. P'nin süzgeçlere uyan satırları TEK sınırlı okumayla (ServiceIn = P),
//     Go'da öncelik / sayıya göre dizilir; sayfa önce bu diziden kesilir.
//  3. Sayfanın kalanı normal span sırasından, P HARİÇ (ExcludeServices →
//     `service_name NOT IN`), offset = max(0, offset − |P'|).
//
// NEDEN /api/services değil: api.go büyümez; Last seen sırası da aynı uca
// (/api/services-metric-rank) gidiyor, FE iki kaynakta da oraya yönlendirir.
//
// Sınır: |P| servicesProblemSortMax'ı aşarsa (IN listesi) sıra yapılmaz,
// not düşülür, sayfa span sırasından (dürüst geri düşüş).

// servicesProblemSortCol — FE sütun id'si = ?sort= anahtarı.
const servicesProblemSortCol = "problems"

// servicesProblemSortMax — açık Problem'li servis kümesinin üst sınırı.
const servicesProblemSortMax = 2000

// servicesProblemSet — SAF: açık Problem'li servis adları (sıralı, kararlı),
// allowlist verilmişse (filtered) onunla kesişim.
func servicesProblemSet(counts map[string]chstore.OpenProblemCounts, allow []string, filtered bool) []string {
	var allowSet map[string]bool
	if filtered {
		allowSet = make(map[string]bool, len(allow))
		for _, n := range allow {
			allowSet[n] = true
		}
	}
	out := make([]string, 0, len(counts))
	for name, c := range counts {
		if name == "" || c.Total() == 0 {
			continue
		}
		if allowSet != nil && !allowSet[name] {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// servicesProblemOrder — SAF: açık Problem'li satırları öncelik + sayıya
// göre dizer. desc (varsayılan) = en yüksek öncelik (P1) önce, eşitlikte
// çok Problem önce; asc tersi. Tam eşitlikte giriş sırası (span sırası).
func servicesProblemOrder(rows []chstore.ServiceSummary, counts map[string]chstore.OpenProblemCounts, dir string) []chstore.ServiceSummary {
	out := append([]chstore.ServiceSummary(nil), rows...)
	asc := strings.EqualFold(dir, "asc")
	sort.SliceStable(out, func(a, b int) bool {
		ca, cb := counts[out[a].Name], counts[out[b].Name]
		ra, rb := chstore.ProblemPriorityRank(ca.WorstPriority), chstore.ProblemPriorityRank(cb.WorstPriority)
		if ra != rb {
			if asc {
				return ra > rb
			}
			return ra < rb
		}
		na, nb := ca.Total(), cb.Total()
		if na != nb {
			if asc {
				return na < nb
			}
			return na > nb
		}
		return false
	})
	return out
}

// servicesProblemPage — SAF: sıralı açık Problem'li satırlar (ordered) +
// sayfanın kalanını okuyan fetchRest(lim, off) → sayfa + hasMore. Kalan
// okuma P hariç normal sıradır; offset açık Problem'li grubu atlar.
func servicesProblemPage(ordered []chstore.ServiceSummary, offset, limit int, fetchRest func(lim, off int) ([]chstore.ServiceSummary, error)) ([]chstore.ServiceSummary, bool, error) {
	n := len(ordered)
	var page []chstore.ServiceSummary
	if offset < n {
		page = append(page, ordered[offset:min(offset+limit, n)]...)
	}
	need := limit - len(page)
	restOff := max(0, offset-n)
	// need = 0 iken de 1 satır okunur: sonraki sayfa var mı?
	rest, err := fetchRest(need+1, restOff)
	if err != nil {
		return nil, false, err
	}
	hasMore := offset+limit < n || len(rest) > need
	if len(rest) > need {
		rest = rest[:need]
	}
	page = append(page, rest...)
	if page == nil {
		page = []chstore.ServiceSummary{}
	}
	return page, hasMore, nil
}
