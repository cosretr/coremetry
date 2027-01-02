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
	"fmt"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
)

const (
	// fleetEndpointPool — kötüleşme adayları: en çok çağrılanlar (/endpoints
	// sayfasının "kötüleşenler önce" havuzunun tabanıyla aynı).
	fleetEndpointPool = 500
	fleetEndpointRows = 10
	opSortWorsened    = "worsened"

	fleetEndpointScopeTR      = "bütün servisler, bütün ortamlar; yalnız HTTP endpoint'leri (gRPC ve kuyruk tüketicileri bu listede yok)"
	fleetEndpointDupTR        = "same_as taşıyan satırların çağrı ve hata sayısı birebir aynı: büyük olasılıkla aynı istek önce geçit serviste, sonra altındaki serviste sayıldı. Bunu söyle, iki satırı toplama."
	fleetEndpointWorseTR      = "rows yalnız kötüleşenlerdir: hata oranı en az 1 puan artan ya da p99'u belirgin uzayan. Yüksek ama değişmeyen hata oranı kötüleşme değildir."
	fleetEndpointNoWorseTR    = "Önceki eşit pencereye göre kötüleşen endpoint yok. Bunu söyle; yüksek ama değişmeyen hata oranını kötüleşme diye sunma."
	fleetEndpointNoPriorTR    = "Önceki pencere okunamadı; kötüleşme hesaplanamadı. Bunu söyle, sıralamayı kötüleşme diye sunma."
	fleetEndpointEmptyPriorTR = "Önceki eşit pencerede bu endpoint'lerin verisi yok (veri yeni başlamış ya da saklama süresi dolmuş olabilir): kıyas YAPILAMADI. Kötüleşen var ya da yok deme; bunu söyle."
	fleetOperationWorseTR     = "Serviste HTTP endpoint'i yok; satırlar span operasyonlarıdır (gRPC / tüketici metotları ve servisin kendi çağrıları), path operasyon adıdır."
	fleetEndpointPoolNoteTR   = "Kıyas en çok çağrılan 500 endpoint arasında yapıldı; daha az çağrılanlar dışarıda."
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

// comparedEndpoints — SAF: önceki penceresi de olan satır sayısı.
func comparedEndpoints(cur, prior []chstore.EndpointRow) int {
	type key struct{ svc, path string }
	before := make(map[key]bool, len(prior))
	for _, p := range prior {
		before[key{p.Service, p.Path}] = p.Calls > 0
	}
	n := 0
	for _, r := range cur {
		if before[key{r.Service, r.Path}] {
			n++
		}
	}
	return n
}

// operationPair — SAF: kıyaslı operasyon özetleri → şimdiki ve önceki satırlar.
func operationPair(service string, ops []chstore.OperationSummary) (cur, prior []chstore.EndpointRow) {
	for _, o := range ops {
		cur = append(cur, chstore.EndpointRow{Service: service, Path: o.Name, Calls: o.SpanCount, Errors: o.ErrorCount, ErrorRate: o.ErrorRate,
			AvgMs: o.AvgMs, P50Ms: o.P50Ms, P95Ms: o.P95Ms, P99Ms: o.P99Ms})
		if o.HasPrior {
			prior = append(prior, chstore.EndpointRow{Service: service, Path: o.Name, Calls: o.PriorSpanCount, ErrorRate: o.PriorErrorRate, P99Ms: o.PriorP99Ms})
		}
	}
	return cur, prior
}

// operationsReader — bir servisin operasyonları ve önceki eşit penceresi.
type operationsReader func(ctx context.Context, service string, from, to time.Time) ([]chstore.OperationSummary, error)

// readFleetEndpoints — servissiz get_operation_health: bir okuma; kötüleşme
// sorusunda bir de aynı satırların önceki penceresi.
func readFleetEndpoints(ctx context.Context, read endpointReader, readOps operationsReader, a getOperationHealthArgs) (map[string]any, error) {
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
	var (
		rows   []FleetEndpointRow
		prior  []chstore.EndpointRow
		opsErr error
		isOps  bool
	)
	if worse {
		out["sort"] = opSortWorsened
	}
	if worse && len(cur) == 0 && a.Service != "" && readOps != nil { // öbür sıralamaların operasyon yedeği
		var ops []chstore.OperationSummary
		if ops, opsErr = readOps(ctx, a.Service, from, to); opsErr == nil && len(ops) > 0 {
			cur, prior = operationPair(a.Service, ops)
			isOps = true
			out["source"], out["source_note"] = "operation_summary_5m", fleetOperationWorseTR
		}
	}
	switch {
	case worse && len(cur) > 0:
		shift := chatQuestionFrom(ctx).EndpointShift
		if isOps {
			shift = 0 // operasyon yedeği yalnız önceki eşit pencereyi okur
		}
		out["compared_to"], _ = endpointBase(shift)
		var perr error
		if !isOps {
			pq := chstore.EndpointsPriorQuery(q, cur)
			if shift > 0 { // "düne göre": aynı saatler, bir gün geriden
				pq.From, pq.To = q.From.Add(-shift), q.To.Add(-shift)
			}
			prior, perr = read(ctx, pq)
		}
		if perr != nil {
			out["note"] = endpointBaseNote(fleetEndpointNoPriorTR, shift)
			out["rows"], out["count"] = []FleetEndpointRow{}, 0
			return out, nil
		}
		compared := comparedEndpoints(cur, prior)
		rows = worsenedEndpoints(cur, prior)
		switch {
		case compared == 0:
			out["note"] = endpointBaseNote(fleetEndpointEmptyPriorTR, shift)
		case len(rows) == 0:
			out["note"] = endpointBaseNote(fleetEndpointNoWorseTR, shift)
		default:
			out["note"] = endpointBaseNote(fleetEndpointWorseTR, shift)
		}
		out["compared"] = compared
		if n := len(cur) - compared; n > 0 && compared > 0 {
			out["not_compared"] = n
			out["not_compared_note"] = fmt.Sprintf("%d endpoint'in önceki penceresinde verisi yok; kıyasa girmedi, onlar için kötüleşti ya da kötüleşmedi denemez.", n)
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
		switch {
		case a.Service == "":
			out["reasons"] = []string{"bu pencerede hiçbir serviste HTTP endpoint çağrısı yok"}
		case opsErr != nil:
			out["reasons"] = []string{"bu serviste HTTP endpoint çağrısı yok; operasyonları okunamadı, kötüleşme hesaplanamadı"}
		default:
			out["reasons"] = []string{"bu pencerede bu servisin HTTP endpoint ya da operasyon çağrısı yok; servis adı yanlış olabilir"}
		}
	}
	return out, nil
}
