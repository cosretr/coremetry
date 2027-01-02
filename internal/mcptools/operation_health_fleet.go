package mcptools

// operation_health_fleet.go — get_operation_health'in servissiz hâli: bütün
// servislerin HTTP endpoint'leri tek listede.
//
// "En çok hata veren 5 endpoint" ve "hangi endpoint'ler kötüleşti" servis
// servis soruluyordu (bir soruda 7–9 çağrı), yalnız bakılan servislerin en iyisi
// filonun en iyisi sanılıyordu. Okuma /endpoints sayfasının kendisidir:
// spanmetrics_1m, satır tavanı, sunucu sırası. Kötüleşme iki okumadır: en çok
// çağrılan fleetEndpointPool endpoint ve yalnız onların önceki eşit penceresi;
// servis sayısıyla çağrı sayısı büyümez.

import (
	"context"
	"sort"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
)

const (
	// fleetEndpointPool — kötüleşme adayları: en çok çağrılanlar (/endpoints
	// sayfasının "kötüleşenler önce" havuzunun tabanıyla aynı).
	fleetEndpointPool = 500
	fleetEndpointRows = 10
	opSortWorsened    = "worsened"

	fleetEndpointScopeTR    = "bütün servisler, bütün ortamlar; yalnız HTTP endpoint'leri (gRPC ve kuyruk tüketicileri bu listede yok)"
	fleetEndpointDupTR      = "same_as taşıyan satırların çağrı ve hata sayısı birebir aynı: büyük olasılıkla aynı istek önce geçit serviste, sonra altındaki serviste sayıldı. Bunu söyle, iki satırı toplama."
	fleetEndpointWorseTR    = "rows yalnız kötüleşenlerdir: hata oranı en az 1 puan artan ya da p99'u belirgin uzayan. Yüksek ama değişmeyen hata oranı kötüleşme değildir."
	fleetEndpointNoWorseTR  = "Önceki eşit pencereye göre kötüleşen endpoint yok. Bunu söyle; yüksek ama değişmeyen hata oranını kötüleşme diye sunma."
	fleetEndpointNoPriorTR  = "Önceki pencere okunamadı; kötüleşme hesaplanamadı. Bunu söyle, sıralamayı kötüleşme diye sunma."
	fleetEndpointPoolNoteTR = "Kıyas en çok çağrılan 500 endpoint arasında yapıldı; daha az çağrılanlar dışarıda."
)

// FleetEndpointRow — bir (servis, yol) satırı.
type FleetEndpointRow struct {
	Service string `json:"service"`
	OperationHealthRow
	PriorCalls        *uint64  `json:"prior_calls,omitempty"`
	PriorErrorRatePct *float64 `json:"prior_error_rate_pct,omitempty"`
	PriorP99Ms        *float64 `json:"prior_p99_ms,omitempty"`
	// Worse — kötüleşmenin gerekçesi (healthverdict eşikleriyle).
	Worse []string `json:"worse,omitempty"`
	// SameAs — çağrı ve hata sayısı birebir aynı olan başka servisin satırı.
	SameAs string `json:"same_as,omitempty"`
}

type endpointReader func(context.Context, chstore.EndpointsQuery) ([]chstore.EndpointRow, error)

// fleetEndpointRow — SAF.
func fleetEndpointRow(r chstore.EndpointRow) FleetEndpointRow {
	o := opHealthRows([]chstore.EndpointRow{r})[0]
	for _, p := range []*float64{&o.ErrorRatePct, &o.AvgMs, &o.P50Ms, &o.P95Ms, &o.P99Ms, &o.ReqPerMin} {
		*p = round2(*p)
	}
	return FleetEndpointRow{Service: r.Service, OperationHealthRow: o}
}

// markSameTraffic — SAF: farklı servislerde çağrı ve hata sayısı birebir aynı
// olan satırlar eşlenir. Az çağrıda eşitlik rastlantıdır (healthverdict.VolumeFloor).
func markSameTraffic(rows []FleetEndpointRow) bool {
	found := false
	for i := range rows {
		for j := range rows {
			a, b := &rows[i], rows[j]
			if i != j && a.SameAs == "" && a.Service != b.Service && a.Errors > 0 && a.Calls > healthverdict.VolumeFloor && a.Calls == b.Calls && a.Errors == b.Errors {
				a.SameAs, found = b.Service+" "+b.Path, true
			}
		}
	}
	return found
}

// worsenedEndpoints — SAF: önceki eşit pencereye göre kötüleşen satırlar,
// etkisi büyük olan önce. Eşikler ürünün hükmüyle aynı (healthverdict): yüksek
// ama değişmeyen hata oranı, az çağrılan ve önceki penceresi olmayan satır girmez.
func worsenedEndpoints(cur, prior []chstore.EndpointRow) []FleetEndpointRow {
	type key struct{ svc, path string }
	before := make(map[key]chstore.EndpointRow, len(prior))
	for _, p := range prior {
		before[key{p.Service, p.Path}] = p
	}
	type scored struct {
		row  FleetEndpointRow
		rank int
		hit  float64
	}
	var list []scored
	for _, r := range cur {
		p, ok := before[key{r.Service, r.Path}]
		if !ok || p.Calls == 0 {
			continue
		}
		c := healthverdict.RED{Spans: r.Calls, ErrorRate: r.ErrorRate, P99Ms: r.P99Ms}
		b := healthverdict.RED{Spans: p.Calls, ErrorRate: p.ErrorRate, P99Ms: p.P99Ms}
		s := scored{row: fleetEndpointRow(r), rank: healthverdict.LevelRank(healthverdict.LevelOK)}
		if healthverdict.ErrorRising(c, b) {
			up := c.ErrorRate - b.ErrorRate
			s.row.Worse = append(s.row.Worse, "hata oranı %"+healthverdict.DecTR(b.ErrorRate, 2)+" → %"+healthverdict.DecTR(c.ErrorRate, 2))
			s.rank, s.hit = healthverdict.LevelRank(healthverdict.LevelWarn), up
			if up >= healthverdict.ErrCritPt {
				s.rank = healthverdict.LevelRank(healthverdict.LevelCrit)
			}
		}
		if lv, _, mult, _ := healthverdict.LatencyLevel(c, b, nil); lv != healthverdict.LevelOK {
			s.row.Worse = append(s.row.Worse, "p99 "+healthverdict.DecTR(b.P99Ms, 0)+" ms → "+healthverdict.DecTR(c.P99Ms, 0)+" ms")
			s.rank = min(s.rank, healthverdict.LevelRank(lv))
			s.hit += 5 * (mult - 1)
		}
		if len(s.row.Worse) == 0 {
			continue
		}
		calls, rate, p99 := p.Calls, round2(p.ErrorRate), round2(p.P99Ms)
		s.row.PriorCalls, s.row.PriorErrorRatePct, s.row.PriorP99Ms = &calls, &rate, &p99
		s.hit *= float64(r.Calls)
		list = append(list, s)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].rank != list[j].rank {
			return list[i].rank < list[j].rank
		}
		return list[i].hit > list[j].hit
	})
	out := make([]FleetEndpointRow, 0, len(list))
	for _, s := range list {
		out = append(out, s.row)
	}
	return out
}

// readFleetEndpoints — servissiz get_operation_health: bir okuma; kötüleşme
// sorusunda bir de aynı satırların önceki penceresi.
func readFleetEndpoints(ctx context.Context, read endpointReader, a getOperationHealthArgs) (map[string]any, error) {
	windowS := opHealthWindowS(a.RangeS)
	from, to := rangeWindow(ctx, windowS)
	limit := clampLimit(a.Limit, fleetEndpointRows, opHealthMaxRows)
	worse := a.Sort == opSortWorsened
	q := chstore.EndpointsQuery{From: from, To: to, Service: a.Service, Limit: limit + 1, Sort: opHealthSort(a.Sort), Dir: "desc", SkipStatus: true}
	if worse {
		q.Limit, q.Sort = fleetEndpointPool, opHealthSort("")
	}
	cur, err := read(ctx, q)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"scope": fleetEndpointScopeTR, "window_s": windowS, "sort": q.Sort}
	if a.Service != "" {
		delete(out, "scope")
		out["service"] = a.Service
	}
	var rows []FleetEndpointRow
	switch {
	case worse && len(cur) > 0:
		out["sort"], out["compared_to"] = opSortWorsened, "previous_equal_window"
		prior, perr := read(ctx, chstore.EndpointsPriorQuery(q, cur))
		if perr != nil {
			out["note"] = fleetEndpointNoPriorTR
			out["rows"], out["count"] = []FleetEndpointRow{}, 0
			return out, nil
		}
		rows = worsenedEndpoints(cur, prior)
		out["note"] = fleetEndpointWorseTR
		if len(rows) == 0 {
			out["note"] = fleetEndpointNoWorseTR
		}
		if len(cur) >= fleetEndpointPool {
			out["pool_note"] = fleetEndpointPoolNoteTR
		}
	default:
		for _, r := range cur {
			rows = append(rows, fleetEndpointRow(r))
		}
	}
	dup := markSameTraffic(rows)
	out["truncated"] = len(rows) > limit
	if len(rows) > limit {
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []FleetEndpointRow{}
	}
	out["rows"], out["count"] = rows, len(rows)
	if dup {
		out["same_as_note"] = fleetEndpointDupTR
	}
	if len(cur) == 0 {
		out["reasons"] = []string{"bu pencerede hiçbir serviste HTTP endpoint çağrısı yok"}
	}
	return out, nil
}
