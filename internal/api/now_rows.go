package api

// now_rows.go — "Şu an" sayfasının saf sınıflandırması (okuma yok; now_page.go).
//
// Eşikler buraya ÖZEL DEĞİL: kötüleşti / kesildi kararı chstore'un kıyasınındır
// (hata +1 puan, P99 +%25, trafik −%90). Burada yalnız üç şey eklenir: hangi
// ölçü değişti, ne zaman başladı ve hâlâ sürüyor mu.

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Satırın durumu ve değişen ölçüsü.
const (
	nowStateProblem = "problem" // açık P1 Problem var
	nowStateLost    = "lost"    // trafiği kesildi
	nowStateWorse   = "worse"   // önceki döneme göre kötüleşti

	nowSignalErr  = "err"
	nowSignalP99  = "p99"
	nowSignalRate = "rate"
)

// NowRow — bozuk (ya da düzelen) bir özne.
type NowRow struct {
	Service     string `json:"service"`
	SubjectKind string `json:"subjectKind,omitempty"` // boş = servis; db | external
	State       string `json:"state"`
	Team        string `json:"team,omitempty"`
	// Signal — kıyasta değişen ölçü (err | p99 | rate); kıyas yoksa boş.
	Signal   string       `json:"signal,omitempty"`
	Problems []NowProblem `json:"problems,omitempty"`
	// SinceNs — başlangıç; 0 = belirlenemedi. SinceEdge: pencere başında zaten böyleydi.
	SinceNs   int64 `json:"sinceNs,omitempty"`
	SinceEdge bool  `json:"sinceEdge,omitempty"`
	// EndedNs — yalnız düzelen satırda: son bozuk dilimin sonu.
	EndedNs int64      `json:"endedNs,omitempty"`
	Err     *NowDelta  `json:"err,omitempty"`  // hatalı span payı, 0..1
	P99Ms   *NowDelta  `json:"p99,omitempty"`  // ms
	Rate    *NowDelta  `json:"rate,omitempty"` // span/sn
	Points  []NowPoint `json:"points,omitempty"`
	// Release — başlangıçtan önceki yarım saatte bu servise çıkan son yayın.
	Release *NowRelease `json:"release,omitempty"`
	// Releases — pencere içindeki yayın anları (zaman çizgisi işaretleri).
	Releases []int64 `json:"releases,omitempty"`

	score float64
}

// NowDelta — önceki dönem → bu pencere; Before nil = kıyas satırı yok.
type NowDelta struct {
	Before *float64 `json:"before,omitempty"`
	Now    float64  `json:"now"`
}

type NowProblem struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Headline    string          `json:"headline,omitempty"`
	HeadlineMsg *chstore.StdMsg `json:"headlineMsg,omitempty"`
	StartedAt   int64           `json:"startedAt"`
}

// NowPoint — bir dilim; trafik yoksa err / p99 null (sıfır değil).
type NowPoint struct {
	T    int64    `json:"t"`
	Rate float64  `json:"rate"`
	Err  *float64 `json:"err"`
	P99  *float64 `json:"p99"`
}

type NowTraffic struct {
	Service string  `json:"service"`
	Before  float64 `json:"before"`
	Now     float64 `json:"now"`
}

type NowError struct {
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Service     string `json:"service"`
	FirstSeen   int64  `json:"firstSeen"`
	LastSeen    int64  `json:"lastSeen"`
	Occurrences uint64 `json:"occurrences"`
}

type NowRelease struct {
	Service   string `json:"service,omitempty"`
	Workload  string `json:"workload"`
	Namespace string `json:"namespace"`
	Version   string `json:"version,omitempty"`
	StartedAt int64  `json:"startedAt"`
	// BrokeAt — bu yayından sonraki yarım saatte bozulan servis ve anı.
	BrokeService string `json:"brokeService,omitempty"`
	BrokeAt      int64  `json:"brokeAt,omitempty"`

	services []string
}

// nowSignal — SAF: kıyas satırında hangi ölçü kötüleşti. Eşikler
// chstore.changeDirection ile aynı; hata ve P99 yerindeyse geriye trafik kalır.
func nowSignal(c chstore.ChangedService) string {
	switch {
	case c.Direction == chstore.ChangeLost:
		return nowSignalRate
	case (c.CurrentErr-c.BaselineErr)*100 > 1:
		return nowSignalErr
	case c.P99DeltaPct > 25:
		return nowSignalP99
	}
	return nowSignalRate
}

// nowServices — SAF: zaman çizgisi okunacak servisler, önem sırasında, tekil.
// DB ve dış kaynak öznesinin span özeti yok.
func nowServices(problems []InboxItem, changes []chstore.ChangedService, limit int) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(name string) {
		if name != "" && !seen[name] && len(out) < limit {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, p := range problems {
		if nowIsService(p.SubjectKind) {
			add(p.Service)
		}
	}
	worse, lost, _ := shiftChangeGroups(changes, len(changes))
	for _, c := range lost {
		add(c.Service)
	}
	for _, c := range worse {
		if nowSignal(c) != nowSignalRate {
			add(c.Service)
		}
	}
	return out
}

func nowIsService(subjectKind string) bool { return subjectKind == "" || subjectKind == "service" }

// nowPoints — SAF: boşluksuz dilim dizisi. Bitmemiş son dilim yalnız geçen
// süresine bölünür; bir dakikadan kısaysa çizilmez (yalancı düşüş olurdu).
func nowPoints(pts []sparkPoint, from, to time.Time, slot time.Duration) []NowPoint {
	byT := make(map[int64]sparkPoint, len(pts))
	for _, p := range pts {
		byT[p.T] = p
	}
	out := []NowPoint{}
	for t := from; t.Before(to); t = t.Add(slot) {
		covered := min(slot, to.Sub(t))
		if covered < time.Minute {
			break
		}
		p := byT[t.UnixNano()]
		np := NowPoint{T: t.UnixNano(), Rate: float64(p.Spans) / covered.Seconds()}
		if p.Spans > 0 {
			e, l := float64(p.Errs)/float64(p.Spans), p.P99Ms
			np.Err, np.P99 = &e, &l
		}
		out = append(out, np)
	}
	return out
}

// nowSpell — bozuk dönem: [Start, End), Ongoing = hâlâ sürüyor.
type nowSpell struct {
	Start, End int64
	Edge       bool // pencerenin ilk diliminden beri
	Ongoing    bool
}

// nowSpellOf — SAF: ölçünün önceki dönem ile bu pencere ortalamasının ORTASINI
// geçtiği son dönem. Tek dilimlik kesinti dönemi bölmez. Son iki dilimden biri
// bozuksa sürüyor sayılır: son dilim henüz dolmamış olabilir.
func nowSpellOf(c chstore.ChangedService, signal string, pts []NowPoint, slot time.Duration) (nowSpell, bool) {
	var before, now float64
	var value func(NowPoint) (float64, bool)
	switch signal {
	case nowSignalErr:
		before, now = c.BaselineErr, c.CurrentErr
		value = func(p NowPoint) (float64, bool) { return nowDeref(p.Err) }
	case nowSignalP99:
		before, now = c.BaselineP99Ms, c.CurrentP99Ms
		value = func(p NowPoint) (float64, bool) { return nowDeref(p.P99) }
	default:
		before, now = c.BaselineRate, c.CurrentRate
		value = func(p NowPoint) (float64, bool) { return p.Rate, true }
	}
	mid := (before + now) / 2
	bad := func(i int) bool {
		v, ok := value(pts[i])
		if !ok {
			return false
		}
		if now < before {
			return v < mid
		}
		return v > mid
	}
	last := -1
	for i := len(pts) - 1; i >= 0; i-- {
		if bad(i) {
			last = i
			break
		}
	}
	if last < 0 {
		return nowSpell{}, false
	}
	first, gap := last, 0
	for i := last - 1; i >= 0 && gap < 2; i-- {
		if bad(i) {
			first, gap = i, 0
		} else {
			gap++
		}
	}
	return nowSpell{
		Start: pts[first].T, End: pts[last].T + slot.Nanoseconds(),
		Edge: first == 0, Ongoing: last >= len(pts)-2,
	}, true
}

func nowDeref(p *float64) (float64, bool) {
	if p == nil || math.IsNaN(*p) {
		return 0, false
	}
	return *p, true
}

// buildNowPage — SAF: okunan parçalar → sayfa.
func buildNowPage(in nowInputs, points map[string][]sparkPoint) *NowPage {
	slot := sparklineSlotWidth(in.from, in.to, nowMaxPoints)
	page := &NowPage{
		Window: in.window, FromNs: in.from.UnixNano(), ToNs: in.to.UnixNano(), SlotSec: int64(slot.Seconds()),
		Recovered: []NowRow{}, TrafficUp: []NowTraffic{},
		ReleasesOn: in.releasesOn, Partial: append([]string{}, in.partial...),
	}
	worse, lost, _ := shiftChangeGroups(in.changes, len(in.changes))
	changed := map[string]chstore.ChangedService{}
	for _, c := range append(append([]chstore.ChangedService{}, lost...), worse...) {
		changed[c.Service] = c
	}

	rows := map[string]*NowRow{}
	order := []string{}
	row := func(service, subjectKind, state string) *NowRow {
		k := subjectKind + "|" + service
		if r, ok := rows[k]; ok {
			return r
		}
		r := &NowRow{Service: service, SubjectKind: subjectKind, State: state, Team: in.teams[service]}
		rows[k] = r
		order = append(order, k)
		return r
	}
	for _, it := range in.problems {
		kind := it.SubjectKind
		if nowIsService(kind) {
			kind = ""
		}
		r := row(it.Service, kind, nowStateProblem)
		p := NowProblem{ID: nowProblemID(it), Title: it.Title, StartedAt: it.StartedAt}
		if it.Std != nil {
			p.Headline, p.HeadlineMsg = it.Std.Headline, it.Std.HeadlineMsg
		}
		r.Problems = append(r.Problems, p)
	}
	for _, c := range lost {
		row(c.Service, "", nowStateLost)
	}
	for _, c := range worse {
		if nowSignal(c) == nowSignalRate {
			if _, open := rows["|"+c.Service]; !open {
				page.TrafficUp = append(page.TrafficUp, NowTraffic{Service: c.Service, Before: c.BaselineRate, Now: c.CurrentRate})
			}
			continue
		}
		row(c.Service, "", nowStateWorse)
	}

	page.Rows = []NowRow{}
	for _, k := range order {
		r := rows[k]
		c, hasChange := changed[r.Service]
		hasChange = hasChange && r.SubjectKind == ""
		if pts, ok := points[r.Service]; ok && r.SubjectKind == "" {
			r.Points = nowPoints(pts, in.from, in.to, slot)
		} else if r.State == nowStateLost && !slices.Contains(in.partial, "points") {
			r.Points = nowPoints(nil, in.from, in.to, slot) // pencerede hiç span yok: çizgi sıfırda
		}
		if hasChange {
			r.Signal, r.score = nowSignal(c), c.Score
			r.Err = &NowDelta{Before: &c.BaselineErr, Now: c.CurrentErr}
			r.P99Ms = &NowDelta{Before: &c.BaselineP99Ms, Now: c.CurrentP99Ms}
			r.Rate = &NowDelta{Before: &c.BaselineRate, Now: c.CurrentRate}
		} else {
			nowValuesFromPoints(r)
		}
		if r.State == nowStateProblem {
			sort.SliceStable(r.Problems, func(i, j int) bool { return r.Problems[i].StartedAt < r.Problems[j].StartedAt })
			r.SinceNs = r.Problems[0].StartedAt
			page.Rows = append(page.Rows, *r)
			continue
		}
		if sp, ok := nowSpellOf(c, r.Signal, r.Points, slot); ok {
			r.SinceNs, r.SinceEdge = sp.Start, sp.Edge
			if !sp.Ongoing {
				r.EndedNs = sp.End
				page.Recovered = append(page.Recovered, *r)
				continue
			}
		}
		page.Rows = append(page.Rows, *r)
	}
	nowSortRows(page.Rows)
	sort.SliceStable(page.Recovered, func(i, j int) bool { return page.Recovered[i].EndedNs > page.Recovered[j].EndedNs })
	page.Total = len(page.Rows)
	if len(page.Rows) > nowServiceCap {
		page.Rows = page.Rows[:nowServiceCap]
	}

	errs := nowNewErrors(in.errors, page.FromNs)
	page.ErrorsTotal = len(errs)
	page.Errors = errs[:min(len(errs), nowErrorCap)]
	nowAttachReleases(page, in.releases)
	return page
}

// nowProblemID — SAF: Problem sayfasının kimliği ("problem:<id>" önekinsiz).
func nowProblemID(it InboxItem) string {
	if it.Problem != nil && it.Problem.ID != "" {
		return it.Problem.ID
	}
	const prefix = "problem:"
	if len(it.ID) > len(prefix) && it.ID[:len(prefix)] == prefix {
		return it.ID[len(prefix):]
	}
	return it.ID
}

// nowValuesFromPoints — SAF: Problem'i olan ama kıyasta öne çıkmayan servisin
// bugünkü değerleri; önceki dönem yazılmaz. P99 dilimlerin ortancasıdır
// (yüzdelikler ortalanmaz).
func nowValuesFromPoints(r *NowRow) {
	var rate, errW float64
	var p99 []float64
	for _, p := range r.Points {
		rate += p.Rate
		if e, ok := nowDeref(p.Err); ok {
			errW += e * p.Rate
		}
		if v, ok := nowDeref(p.P99); ok {
			p99 = append(p99, v)
		}
	}
	if rate == 0 {
		return
	}
	sort.Float64s(p99)
	r.Rate = &NowDelta{Now: rate / float64(len(r.Points))}
	r.Err = &NowDelta{Now: errW / rate}
	r.P99Ms = &NowDelta{Now: p99[len(p99)/2]}
}

// nowSortRows — SAF: P1 önce (yeni başlayan üstte), sonra kesilenler, sonra
// kötüleşenler; ikisi kendi içinde değişimin büyüklüğüyle.
func nowSortRows(rows []NowRow) {
	rank := map[string]int{nowStateProblem: 0, nowStateLost: 1, nowStateWorse: 2}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.State != b.State {
			return rank[a.State] < rank[b.State]
		}
		if a.State == nowStateProblem {
			return a.SinceNs > b.SinceNs
		}
		return a.score > b.score
	})
}

// nowAttachReleases — SAF: satır ↔ yayın bağı ve "Ne yayınlandı" listesi.
// Yayın neden ilan edilmez; yalnız sırası ve arası yazılır.
func nowAttachReleases(page *NowPage, src []chstore.RolloutRow) {
	rels := make([]NowRelease, 0, len(src))
	for _, r := range src {
		services := r.Services
		if len(services) == 0 && r.Service != "" {
			services = []string{r.Service}
		}
		rels = append(rels, NowRelease{Service: r.Service, Workload: r.Workload, Namespace: r.Namespace,
			Version: nowVersion(r), StartedAt: r.StartedAt.UnixNano(), services: services})
	}
	sort.SliceStable(rels, func(i, j int) bool { return rels[i].StartedAt > rels[j].StartedAt })
	lead := nowReleaseLead.Nanoseconds()
	for i := range page.Rows {
		row := &page.Rows[i]
		if row.SubjectKind != "" {
			continue
		}
		for k := range rels {
			rel := &rels[k]
			if !slices.Contains(rel.services, row.Service) {
				continue
			}
			if rel.StartedAt >= page.FromNs {
				row.Releases = append(row.Releases, rel.StartedAt)
			}
			// Pencere başında zaten bozuk olan satırın gerçek başlangıcı bilinmiyor.
			if row.SinceNs == 0 || row.SinceEdge {
				continue
			}
			if gap := row.SinceNs - rel.StartedAt; gap >= 0 && gap <= lead {
				if row.Release == nil {
					cp := *rel
					row.Release = &cp
				}
				if rel.BrokeAt == 0 || row.SinceNs < rel.BrokeAt {
					rel.BrokeService, rel.BrokeAt = row.Service, row.SinceNs
				}
			}
		}
	}
	page.Releases = []NowRelease{}
	for _, rel := range rels {
		if rel.StartedAt < page.FromNs {
			continue // satır bağı için okunan önceki yarım saat
		}
		page.ReleasesTotal++
		if len(page.Releases) < nowReleaseCap {
			page.Releases = append(page.Releases, rel)
		}
	}
}

// nowVersion — SAF: yazılacak sürüm (v2 etiketi > imaj etiketi > revizyon).
func nowVersion(r chstore.RolloutRow) string {
	if r.V2 != nil && r.V2.VersionTag != "" {
		return r.V2.VersionTag
	}
	if r.ImageTag != "" {
		return r.ImageTag
	}
	return r.Revision
}
