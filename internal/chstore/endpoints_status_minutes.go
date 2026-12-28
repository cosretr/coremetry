package chstore

// endpoints_status_minutes.go — /endpoints durum hapları ve method kümesi,
// dakika dakika.
//
// Bu iki kolon MV'de yok, ham spans'tan gelir (endpointStatusSidecar) ve
// listenin en ağır okumasıdır: 3 saatlik pencere 25 saniyede bir baştan
// taranıyordu, oysa her seferinde yalnız son 25 saniye yeni. Burada kapanmış
// dakikaların sayıları saklanır (EndpointStatusMinutes; çağıran Redis'te tutar)
// ve ham tablodan yalnız şunlar okunur:
//
//   - pencerenin başındaki yarım dakika,
//   - son endpointStatusSettle (geç gelen span) ve henüz kapanmamış dakika,
//   - listeye yeni giren rotaların penceresi (bir kez).
//
// Sonuç tek seferlik okumanınkiyle aynıdır. Tek fark: endpointStatusSettle'dan
// geç gelen span en geç endpointStatusFullEvery sonra sayılır, o sürede bir
// pencere baştan okunur. Method, eski anyHeavy yerine en çok çağrı taşıyan
// method'dur; çoğunluk varsa ikisi aynı, yoksa anyHeavy'ninki rastgeleydi.

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"
)

const (
	endpointStatusSettle    = 5 * time.Minute
	endpointStatusFullEvery = 30 * time.Minute
	// endpointStatusKeepSec — listeden düşen rotanın dakikaları bu kadar daha
	// tazelenir: 100. sıradaki rotalar her okumada yer değiştirir, her dönüşte
	// pencerelerini baştan okumak kazancı yerdi.
	endpointStatusKeepSec = int64(15 * 60)
	endpointStatusKeysMax = 400
	// endpointStatusRowsMax — dakika × rota × method satır tavanı. Dolarsa sonuç
	// eksik olabilir: saklanmaz, eski tek okumaya dönülür.
	endpointStatusRowsMax = 200_000
	// EndpointStatusMinuteRows / Window — bunların üstünde dakika satırları
	// Redis değerini ve belleği şişirir; çağıran eski yolda kalır.
	EndpointStatusMinuteRows   = 200
	EndpointStatusMinuteWindow = 6 * time.Hour
)

var errEndpointStatusTruncated = errors.New("endpoint status minutes: row cap reached")

// EndpointStatusSeries — bir (servis, rota, method)'un dakikaları. M: unix
// dakika, artan; diğer diziler M ile hizalı (hepsi 0 ise yazılmaz).
// N satır sayısı (method seçimi), H2..H5 durum sınıfları (ağırlıklı olabilir).
type EndpointStatusSeries struct {
	Service string    `json:"s"`
	Path    string    `json:"p"`
	Method  string    `json:"m,omitempty"`
	M       []int64   `json:"t"`
	N       []float64 `json:"n"`
	H2      []float64 `json:"2,omitempty"`
	H3      []float64 `json:"3,omitempty"`
	H4      []float64 `json:"4,omitempty"`
	H5      []float64 `json:"5,omitempty"`
}

// EndpointStatusKey — dakikaları tutulan rota; Seen: listede en son ne zaman
// vardı (unix sn). Trafiği olmayan rota da burada durur, yeniden okunmaz.
type EndpointStatusKey struct {
	Service string `json:"s"`
	Path    string `json:"p"`
	Seen    int64  `json:"a"`
}

// EndpointStatusMinutes — [From, To) unix dakikaları için kapanmış sayılar.
type EndpointStatusMinutes struct {
	FullAt   int64                  `json:"full"`
	From     int64                  `json:"from"`
	To       int64                  `json:"to"`
	Weighted bool                   `json:"w,omitempty"`
	Keys     []EndpointStatusKey    `json:"keys"`
	Series   []EndpointStatusSeries `json:"series"`
}

type endpointKey struct{ svc, path string }

// endpointStatusRow — ham okumanın bir satırı.
type endpointStatusRow struct {
	key            endpointKey
	method         string
	minute         int64
	n              uint64
	h2, h3, h4, h5 float64
}

// endpointStatusRange — okunacak zaman aralığı; to dahil mi (pencerenin sonu)
// yoksa dışlayıcı mı (dakika sınırı).
type endpointStatusRange struct {
	from, to  time.Time
	inclusive bool
}

// endpointStatusPlan — SAF: bu pencere için ne okunacak. full: saklanan işe
// yaramıyor (yok, ağırlık değişti, eskidi, aralık tutmuyor), pencere baştan
// okunur. closed: bu okumadan sonra [.., closed) dakikaları kapanmış sayılır.
func endpointStatusPlan(prev *EndpointStatusMinutes, from, to, now time.Time, weighted bool) (ranges []endpointStatusRange, closed int64, full bool) {
	end := to
	if now.Before(end) {
		end = now
	}
	firstFull := ceilTime(from, time.Minute)
	closed = max(end.Add(-endpointStatusSettle).Unix()/60, firstFull.Unix()/60)
	if prev == nil || prev.Weighted != weighted || prev.To <= prev.From ||
		now.Unix()-prev.FullAt >= int64(endpointStatusFullEvery/time.Second) {
		return nil, closed, true
	}
	headEnd := time.Unix(max(prev.From*60, firstFull.Unix()), 0).UTC()
	tail := time.Unix(prev.To*60, 0).UTC()
	// Başka pod'un saati ileri/geri olabilir: birkaç dakikalık kayma okunur,
	// fazlası (ya da pencerenin dışına taşan saklama) baştan okumadır.
	if headEnd.Sub(from) > endpointStatusSettle || tail.Before(headEnd) || tail.After(to) {
		return nil, closed, true
	}
	if from.Before(headEnd) {
		ranges = append(ranges, endpointStatusRange{from, headEnd, false})
	}
	return append(ranges, endpointStatusRange{tail, to, true}), max(closed, prev.To), false
}

// endpointStatusMinutesSQL — SAF. Haplar ham sayımla aynı koşullar;
// ağırlıklıyken yuvarlama Go'da, bütün pencere toplandıktan sonra.
func endpointStatusMinutesSQL(pathProj string, weighted bool, ranges int) string {
	class := func(lo, hi string) string {
		cond := "http_status BETWEEN " + lo + " AND " + hi
		if weighted {
			return "sumIf(" + rawWeight + ", " + cond + ")"
		}
		return "toFloat64(countIf(" + cond + "))"
	}
	when := "(time >= ? AND time <= ?)"
	if ranges == 2 {
		when = "((time >= ? AND time < ?) OR (time >= ? AND time <= ?))"
	}
	return `
		SELECT service_name,
		       ` + pathProj + `                              AS path,
		       http_method                               AS method,
		       toInt64(intDiv(toUnixTimestamp(time), 60)) AS minute,
		       count()                                   AS n,
		       ` + class("200", "299") + `  AS http_2xx,
		       ` + class("300", "399") + `  AS http_3xx,
		       ` + class("400", "499") + `  AS http_4xx,
		       ` + class("500", "599") + `  AS http_5xx
		FROM spans
		WHERE ` + when + `
		  AND ` + endpointKindPred + `
		  AND service_name IN (?)
		  AND ` + pathProj + ` IN (?)
		GROUP BY service_name, path, method, minute
		LIMIT ?
		SETTINGS max_execution_time = 10`
}

// endpointStatusRead — verilen aralıklarda verilen rotaların dakika satırları.
// Süzgeç servis × rota çarpımıdır; istenmeyen çiftler burada atılır.
func (s *Store) endpointStatusRead(ctx context.Context, bySig, weighted bool, ranges []endpointStatusRange, keys []endpointKey) ([]endpointStatusRow, error) {
	want := make(map[endpointKey]struct{}, len(keys))
	var services, paths []string
	seenS, seenP := map[string]struct{}{}, map[string]struct{}{}
	for _, k := range keys {
		want[k] = struct{}{}
		if _, ok := seenS[k.svc]; !ok {
			seenS[k.svc] = struct{}{}
			services = append(services, k.svc)
		}
		if _, ok := seenP[k.path]; !ok {
			seenP[k.path] = struct{}{}
			paths = append(paths, k.path)
		}
	}
	pathProj := "http_route"
	var args []any
	if bySig {
		pathProj = opSigWrap(pathProj)
		args = append(args, opSigArgs()...)
	}
	for _, r := range ranges {
		args = append(args, r.from, r.to)
	}
	args = append(args, services)
	if bySig {
		args = append(args, opSigArgs()...)
	}
	args = append(args, paths, endpointStatusRowsMax)
	rows, err := s.conn.Query(ctx, endpointStatusMinutesSQL(pathProj, weighted, len(ranges)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []endpointStatusRow
	n := 0
	for rows.Next() {
		var r endpointStatusRow
		if err := rows.Scan(&r.key.svc, &r.key.path, &r.method, &r.minute, &r.n, &r.h2, &r.h3, &r.h4, &r.h5); err != nil {
			return nil, err
		}
		n++
		if _, ok := want[r.key]; ok {
			out = append(out, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if n >= endpointStatusRowsMax {
		return nil, errEndpointStatusTruncated
	}
	return out, nil
}

// EndpointStatusIncremental — endpointStatusSidecar'ın dakika saklayan hali:
// rows'un haplarını ve method'larını doldurur, sonraki okuma için saklanacak
// değeri döner. prev nil olabilir. Hata: rows dokunulmamış kalır.
func (s *Store) EndpointStatusIncremental(ctx context.Context, q EndpointsQuery, rows []EndpointRow, prev *EndpointStatusMinutes, now time.Time) (*EndpointStatusMinutes, error) {
	// Haplar, listenin Calls'u ağırlıklı okunduysa ağırlıklıdır (EP-5): katman
	// seçimi GetEndpointsMV'ninkiyle aynı.
	mvFrom := q.From.Truncate(time.Minute)
	sourceMV, _, _ := endpointsSparkGrid(max(q.To.Unix()-mvFrom.Unix(), 60), now.Unix()-mvFrom.Unix())
	weighted := s.endpointPillsWeighted(mvFrom, sourceMV)
	// Sürücü zamanı saniyeye keser; plan da aynı saniyelerle kurulur.
	from, to := q.From.Truncate(time.Second), q.To.Truncate(time.Second)

	wanted := make([]endpointKey, len(rows))
	for i := range rows {
		wanted[i] = endpointKey{rows[i].Service, rows[i].Path}
	}
	sums, next, err := endpointStatusStep(prev, wanted, from, to, now, weighted,
		func(ranges []endpointStatusRange, keys []endpointKey) ([]endpointStatusRow, error) {
			return s.endpointStatusRead(ctx, q.BySignature, weighted, ranges, keys)
		})
	if errors.Is(err, errEndpointStatusTruncated) {
		// Satır tavanı doldu: eski tek okuma. Başka hata (zaman aşımı) aynı
		// tabloya ikinci kez yüklenmesin diye yukarı döner.
		return nil, s.endpointStatusSidecar(ctx, q, rows, weighted)
	}
	if err != nil {
		return nil, err
	}
	endpointStatusApply(rows, sums)
	return next, nil
}

// endpointStatusStep — SAF (okuma dışında): bir yenileme. Saklananın yanına
// eksik aralığı, yeni rotaların bütün penceresini okur; toplamı ve sonraki
// saklananı döner.
func endpointStatusStep(prev *EndpointStatusMinutes, wanted []endpointKey, from, to, now time.Time, weighted bool,
	read func([]endpointStatusRange, []endpointKey) ([]endpointStatusRow, error)) (map[endpointKey]*endpointStatusSum, *EndpointStatusMinutes, error) {
	ranges, closed, full := endpointStatusPlan(prev, from, to, now, weighted)
	if full {
		prev = nil
	}
	known, missing := endpointStatusKeys(prev, wanted, now)
	var fresh []endpointStatusRow
	if len(known) > 0 {
		got, err := read(ranges, known)
		if err != nil {
			return nil, nil, err
		}
		fresh = got
	}
	if len(missing) > 0 {
		got, err := read([]endpointStatusRange{{from, to, true}}, missing)
		if err != nil {
			return nil, nil, err
		}
		fresh = append(fresh, got...)
	}
	firstFull := ceilTime(from, time.Minute).Unix() / 60
	return endpointStatusTotals(prev, fresh, firstFull),
		endpointStatusNext(prev, fresh, wanted, now, firstFull, closed, weighted), nil
}

// endpointStatusKeys — SAF: known = dakikaları saklanan rotalar (listeden yeni
// düşenler dahil), missing = penceresi bir kez okunacaklar.
func endpointStatusKeys(prev *EndpointStatusMinutes, wanted []endpointKey, now time.Time) (known, missing []endpointKey) {
	have := map[endpointKey]struct{}{}
	if prev != nil {
		for _, k := range prev.Keys {
			have[endpointKey{k.Service, k.Path}] = struct{}{}
		}
	}
	inList := make(map[endpointKey]struct{}, len(wanted))
	for _, k := range wanted {
		inList[k] = struct{}{}
		if _, ok := have[k]; ok {
			known = append(known, k)
		} else {
			missing = append(missing, k)
		}
	}
	if prev != nil {
		for _, k := range prev.Keys {
			key := endpointKey{k.Service, k.Path}
			if _, ok := inList[key]; !ok && now.Unix()-k.Seen < endpointStatusKeepSec &&
				len(known)+len(missing) < endpointStatusKeysMax {
				known = append(known, key)
			}
		}
	}
	return known, missing
}

// endpointStatusSum — bir rotanın penceredeki toplamı.
type endpointStatusSum struct {
	methods        map[string]float64
	h2, h3, h4, h5 float64
}

func (a *endpointStatusSum) add(method string, n, h2, h3, h4, h5 float64) {
	a.methods[method] += n
	a.h2 += h2
	a.h3 += h3
	a.h4 += h4
	a.h5 += h5
}

// endpointStatusTotals — SAF: saklanan dakikalar (pencerenin ilk tam
// dakikasından) + yeni okunan satırlar. İki küme ayrıktır: plan, saklanan
// aralığı okumaz; yeni rotanın saklananı yoktur.
func endpointStatusTotals(prev *EndpointStatusMinutes, fresh []endpointStatusRow, firstFull int64) map[endpointKey]*endpointStatusSum {
	out := map[endpointKey]*endpointStatusSum{}
	at := func(k endpointKey) *endpointStatusSum {
		a := out[k]
		if a == nil {
			a = &endpointStatusSum{methods: map[string]float64{}}
			out[k] = a
		}
		return a
	}
	if prev != nil {
		for _, sr := range prev.Series {
			for i, m := range sr.M {
				if m >= firstFull {
					at(endpointKey{sr.Service, sr.Path}).add(sr.Method, slot(sr.N, i),
						slot(sr.H2, i), slot(sr.H3, i), slot(sr.H4, i), slot(sr.H5, i))
				}
			}
		}
	}
	for _, r := range fresh {
		at(r.key).add(r.method, float64(r.n), r.h2, r.h3, r.h4, r.h5)
	}
	return out
}

// slot — yazılmamış (hepsi 0) dizide 0.
func slot(v []float64, i int) float64 {
	if i < len(v) {
		return v[i]
	}
	return 0
}

// endpointStatusApply — SAF: toplamları satırlara yazar. Trafiği okunmayan
// satır boş kalır (eski yan okumayla aynı).
func endpointStatusApply(rows []EndpointRow, sums map[endpointKey]*endpointStatusSum) {
	for i := range rows {
		a := sums[endpointKey{rows[i].Service, rows[i].Path}]
		if a == nil {
			continue
		}
		names := make([]string, 0, len(a.methods))
		for m := range a.methods {
			names = append(names, m)
		}
		sort.Strings(names)
		top := ""
		for j, m := range names {
			if j == 0 || a.methods[m] > a.methods[top] {
				top = m
			}
		}
		rows[i].Method = top
		rows[i].Methods = sortEndpointMethods(top, names)
		// round() ClickHouse'ta yarımı çifte yuvarlar.
		rows[i].Http2xx = uint64(math.RoundToEven(a.h2))
		rows[i].Http3xx = uint64(math.RoundToEven(a.h3))
		rows[i].Http4xx = uint64(math.RoundToEven(a.h4))
		rows[i].Http5xx = uint64(math.RoundToEven(a.h5))
	}
}

// endpointStatusNext — SAF: saklanacak değer. Pencereden çıkan dakikalar
// (saat kayması payıyla) ve uzun süredir listede olmayan rotalar düşer; yeni
// okunanlardan yalnız kapanmış tam dakikalar girer.
func endpointStatusNext(prev *EndpointStatusMinutes, fresh []endpointStatusRow, wanted []endpointKey, now time.Time, firstFull, closed int64, weighted bool) *EndpointStatusMinutes {
	next := &EndpointStatusMinutes{FullAt: now.Unix(), From: firstFull, To: closed, Weighted: weighted}
	known, missing := endpointStatusKeys(prev, wanted, now)
	seen := map[endpointKey]int64{}
	if prev != nil {
		next.FullAt = prev.FullAt
		// Biraz geriye pay: sıradaki okumayı saati geride bir pod yapabilir.
		// Yeni rotanın penceresi firstFull'dan başlar, o zaman pay yok.
		if len(missing) == 0 {
			next.From = max(prev.From, firstFull-int64(endpointStatusSettle/time.Minute))
		} else {
			next.From = max(prev.From, firstFull)
		}
		for _, k := range prev.Keys {
			seen[endpointKey{k.Service, k.Path}] = k.Seen
		}
	}
	for _, k := range wanted {
		seen[k] = now.Unix()
	}
	keep := map[endpointKey]struct{}{}
	for _, k := range append(known, missing...) {
		if _, dup := keep[k]; dup {
			continue
		}
		keep[k] = struct{}{}
		next.Keys = append(next.Keys, EndpointStatusKey{k.svc, k.path, seen[k]})
	}

	type seriesKey struct {
		endpointKey
		method string
	}
	type point struct {
		m                 int64
		n, h2, h3, h4, h5 float64
	}
	pts := map[seriesKey][]point{}
	inRange := func(m int64) bool { return m >= next.From && m < next.To }
	if prev != nil {
		for _, sr := range prev.Series {
			k := endpointKey{sr.Service, sr.Path}
			if _, ok := keep[k]; !ok {
				continue
			}
			for i, m := range sr.M {
				if inRange(m) {
					sk := seriesKey{k, sr.Method}
					pts[sk] = append(pts[sk], point{m, slot(sr.N, i), slot(sr.H2, i), slot(sr.H3, i), slot(sr.H4, i), slot(sr.H5, i)})
				}
			}
		}
	}
	for _, r := range fresh {
		// Baştaki yarım dakika saklanmaz: firstFull'dan önce.
		if inRange(r.minute) && r.minute >= firstFull {
			sk := seriesKey{r.key, r.method}
			pts[sk] = append(pts[sk], point{r.minute, float64(r.n), r.h2, r.h3, r.h4, r.h5})
		}
	}
	for sk, ps := range pts {
		sort.Slice(ps, func(i, j int) bool { return ps[i].m < ps[j].m })
		sr := EndpointStatusSeries{Service: sk.svc, Path: sk.path, Method: sk.method}
		col := func(get func(point) float64) []float64 {
			out := make([]float64, len(ps))
			used := false
			for i, p := range ps {
				out[i] = get(p)
				used = used || out[i] != 0
			}
			if !used {
				return nil
			}
			return out
		}
		for _, p := range ps {
			sr.M = append(sr.M, p.m)
		}
		sr.N = col(func(p point) float64 { return p.n })
		sr.H2 = col(func(p point) float64 { return p.h2 })
		sr.H3 = col(func(p point) float64 { return p.h3 })
		sr.H4 = col(func(p point) float64 { return p.h4 })
		sr.H5 = col(func(p point) float64 { return p.h5 })
		next.Series = append(next.Series, sr)
	}
	return next
}
