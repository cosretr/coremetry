package chstore

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

// BubbleUp — Honeycomb's signature attribute investigation
// pattern. Given a "selected" subset of spans (e.g. the slow
// ones, the failing ones, a single histogram cell) and the
// "baseline" population (all spans matching the surrounding
// filter in the same window), find attributes whose value
// distribution differs most strongly between the two sets.
//
// The output answers "what's special about THESE spans" —
// usually one of {host=podX, http.route=/checkout,
// db.system=oracle} jumps out as 80% of the selection vs
// 5% of the baseline, and the operator has the smoking gun
// without doing N attribute filters by hand.
//
// Mechanism:
//   1. We sample N attribute keys observed on either set
//      (capped to 30 to keep the GROUP BY bounded).
//   2. For each (key, value) pair we count selection and
//      baseline rows in one CH query — uses the existing
//      attr_keys/attr_values arrays + arrayJoin.
//   3. Score each value by `selectionPct - baselinePct`
//      so values that are over-represented in the selection
//      surface first. We keep only values with a meaningful
//      absolute count (>= 5) so single-occurrence noise
//      doesn't dominate.
//
// Performance posture: at billion-span scale the partition
// prune (time + service.name) keeps the scan bounded;
// arrayJoin × 30 keys × N matched rows is the dominant cost
// but bounded by the WHERE clause. 60s server cache + the
// gating in the UI (only fires when the operator clicks
// "Investigate") means we run it once per investigation,
// not on every page render.

type BubbleUpAttribute struct {
	Key string `json:"key"`
	// Top values by score, descending. Capped at 6 per key.
	Values []BubbleUpValue `json:"values"`
}

type BubbleUpValue struct {
	Value          string `json:"value"`
	SelectionCount int64  `json:"selectionCount"`
	BaselineCount  int64  `json:"baselineCount"`
	// Pct = count / total. Frontend renders as bar width.
	SelectionPct float64 `json:"selectionPct"`
	BaselinePct  float64 `json:"baselinePct"`
	// Score = SelectionPct - BaselinePct, in [-1, 1]. Sorted
	// desc; positive values mean over-represented in selection.
	Score float64 `json:"score"`
}

type BubbleUpResult struct {
	// Total spans on each side of the comparison.
	SelectionTotal int64 `json:"selectionTotal"`
	BaselineTotal  int64 `json:"baselineTotal"`
	// Attributes sorted by their top-value score so the
	// most "explanatory" attribute appears first.
	Attributes []BubbleUpAttribute `json:"attributes"`
	// 2026-11-21 — compare yolunun zaman-dilimi örnekleme oranı (yalnız
	// örneklenince yazılır; sayılar 1/oran ile ölçekli, yüzdeler/skor yansız).
	SelectionSampleRate float64 `json:"selectionSampleRate,omitempty"`
	BaselineSampleRate  float64 `json:"baselineSampleRate,omitempty"`
}

// BubbleUp computes the attribute-divergence report for a
// (selection, baseline) pair. `baseline` is the WHERE clause
// for the wider population; `selection` is an additional
// predicate that narrows it. We pass them as parallel
// FilterExpr lists so callers compose the same way they
// compose other span queries.
//
// v0.9.1063 (Faz 2.2 / K3) — İKİ PENCERE. Eski imza tek (from, to)
// alıyordu: yalnız aynı-pencere alt-küme kıyası (hatalılar vs hepsi)
// kurulabiliyordu; "anomali penceresinde hangi attribute değeri ÖNCEKİ
// pencereye göre patladı" sorusu (zaman-kaydırmalı kıyas — gecikme
// problemlerinin tek dürüst bubbleUp'ı) sorulamıyordu. Aynı pencereyi
// iki kez geçen çağıran bayt-bayt eski davranışı alır. İki taraf tek
// dış taramada (birleşim penceresi) countIf ile ayrışır — iki ayrı
// tarama da yarışlı pencere kenarı da yok.
func (s *Store) BubbleUp(
	ctx context.Context,
	baseline []FilterExpr,
	selection []FilterExpr,
	baseFrom, baseTo, selFrom, selTo time.Time,
) (*BubbleUpResult, error) {
	return s.bubbleUpSampled(ctx, baseline, selection, baseFrom, baseTo, selFrom, selTo, false)
}

// BubbleUpCompareSampled — /api/spans/bubbleup/compare'in sınırlı yolu
// (2026-11-21). Her taraf en çok bubbleUpCompareBudget kadar ZAMAN okur:
// pencere bütçeden genişse bubbleUpSliceCount eşit aralıklı dilime bölünmüş
// bir örnek (bubbleUpSlices). Neden satır-hash örneklemesi DEĞİL:
// `cityHash64(trace_id) % N` granül budamaz — her satır yine okunur,
// üstüne trace_id kolonu eklenir (ölçüm: totals 17 → 91 MiB). Zaman ise
// PK'nın (service_name, time) parçası: dilimler partisyon + granül budar,
// okunan bayt pencere değil bütçe ile orantılı. Yüzdeler (skor) yansız
// (günün saatine yayılmış örnek), sayılar 1/oran ile ölçeklenir.
func (s *Store) BubbleUpCompareSampled(
	ctx context.Context,
	filters []FilterExpr,
	baseFrom, baseTo, selFrom, selTo time.Time,
) (*BubbleUpResult, error) {
	return s.bubbleUpSampled(ctx, filters, nil, baseFrom, baseTo, selFrom, selTo, true)
}

// bubbleUpCompareBudget — taraf başına okunan zaman. Prod ~27k span/sn
// ortalamada ≈ 4.9M span/taraf (24 sa birleşim ≈ 2.3B span'in ~1/230'u);
// servis süzgeciyle çok daha az. bubbleUpSliceCount dilim × 15 sn.
const (
	bubbleUpCompareBudget = 3 * time.Minute
	bubbleUpSliceCount    = 12
)

// bubbleUpSlices — SAF: [from, to] pencereyi bütçeye indirir. Pencere ≤
// bütçe → tek aralık, oran 1. Aksi halde n eşit aralıklı dilim (her biri
// bütçe/n uzunluğunda, i. dilim from + i·pencere/n'de başlar), oran =
// bütçe/pencere. pred "(… OR …)" biçiminde, args sırasıyla.
func bubbleUpSlices(from, to time.Time, budget time.Duration, n int) (pred string, args []any, rate float64) {
	w := to.Sub(from)
	if w <= budget || n < 1 {
		return "(time >= ? AND time <= ?)", []any{from, to}, 1
	}
	sl := budget / time.Duration(n)
	step := w / time.Duration(n)
	parts := make([]string, n)
	for i := 0; i < n; i++ {
		a := from.Add(step * time.Duration(i))
		parts[i] = "(time >= ? AND time < ?)"
		args = append(args, a, a.Add(sl))
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, float64(sl*time.Duration(n)) / float64(w)
}

func (s *Store) bubbleUpSampled(
	ctx context.Context,
	baseline []FilterExpr,
	selection []FilterExpr,
	baseFrom, baseTo, selFrom, selTo time.Time,
	sampled bool,
) (*BubbleUpResult, error) {
	// Dış tarama: iki pencerenin BİRLEŞİMİ + baseline filtreleri.
	unionFrom, unionTo := baseFrom, baseTo
	if selFrom.Before(unionFrom) {
		unionFrom = selFrom
	}
	if selTo.After(unionTo) {
		unionTo = selTo
	}
	wcOuter := whereClause{}
	wcOuter.add("time >= ?", unionFrom)
	wcOuter.add("time <= ?", unionTo)
	ApplyFilters(&wcOuter, baseline)

	// Taraf predicate'leri (countIf içinde koşar; her iki taraf kendi
	// zaman sınırını taşır — pencereler ayrıksa sızıntı olmaz).
	selPred := "(time >= ? AND time <= ?)"
	selPredArgs := []any{selFrom, selTo}
	if p := selectionPredicate(selection); p != "1" {
		selPred = "((" + p + ") AND time >= ? AND time <= ?)"
		selPredArgs = append(selectionPredicateArgs(selection), selFrom, selTo)
	}
	basePred := "(time >= ? AND time <= ?)"
	basePredArgs := []any{baseFrom, baseTo}

	// Selection tarafının kendi WHERE'i (adım 2 anahtar keşfi).
	wcSel := whereClause{}
	wcSel.add("time >= ?", selFrom)
	wcSel.add("time <= ?", selTo)
	ApplyFilters(&wcSel, baseline)
	ApplyFilters(&wcSel, selection)

	// Bütçe (yalnız compare yolu; false'ta SQL eski). Taraf predicate'leri
	// kendi zaman dilimlerini taşır; dış tarama iki tarafın dilimlerinin
	// birleşimine daraltılır — PK/partisyon budaması okunmayan aralığı atlar.
	selRate, baseRate := 1.0, 1.0
	if sampled {
		var sp string
		var sa []any
		sp, sa, selRate = bubbleUpSlices(selFrom, selTo, bubbleUpCompareBudget, bubbleUpSliceCount)
		if p := selectionPredicate(selection); p != "1" {
			selPred, selPredArgs = "(("+p+") AND "+sp+")", append(selectionPredicateArgs(selection), sa...)
		} else {
			selPred, selPredArgs = sp, sa
		}
		wcSel.add(sp, sa...)
		basePred, basePredArgs, baseRate = bubbleUpSlices(baseFrom, baseTo, bubbleUpCompareBudget, bubbleUpSliceCount)
		wcOuter.add("("+selPred+" OR "+basePred+")", append(append([]any{}, selPredArgs...), basePredArgs...)...)
	}

	// Step 1 — totals (one query for both sides). Avoids two
	// round-trips and the racy window edge.
	totalsSQL := fmt.Sprintf(`
		SELECT
		  countIf(%s) AS sel_total,
		  countIf(%s) AS base_total
		FROM spans
		%s
		LIMIT 1
		SETTINGS max_execution_time = 25`,
		selPred, basePred, wcOuter.sql())
	totalsArgs := append(append(append([]any{}, selPredArgs...), basePredArgs...), wcOuter.args...)

	// Step 2 — top attribute keys observed on the selection
	// side. Caps at 30 keys so the GROUP BY at step 3 stays
	// bounded. Ordering by occurrence count surfaces the
	// most-populated keys (the others would only contribute
	// 1-2 rows each anyway, not enough signal for a divergence
	// score).
	keysSQL := fmt.Sprintf(`
		SELECT k, count() AS c
		FROM (
		  SELECT arrayJoin(attr_keys) AS k
		  FROM spans
		  %s
		)
		GROUP BY k
		ORDER BY c DESC
		LIMIT 30
		SETTINGS max_execution_time = 25`, wcSel.sql())

	// v0.10.1119 — adımlar bubbleUpOps'a bağlanır; orkestrasyon (totals ∥
	// anahtar keşfi, sınırlı paralel anahtar başı okuma) runBubbleUp'ta ve
	// sahte ops ile ardışık referansa karşı eşdeğerlik testli
	// (bubbleup_parallel_test.go). SQL metinleri bayt bayt aynı.
	res, err := runBubbleUp(ctx, bubbleUpOps{
		totals: func(ctx context.Context) (uint64, uint64, error) {
			var selTotal, baseTotal uint64
			err := s.conn.QueryRow(ctx, totalsSQL, totalsArgs...).Scan(&selTotal, &baseTotal)
			return selTotal, baseTotal, err
		},
		keys: func(ctx context.Context) ([]string, error) {
			keysRows, err := s.conn.Query(ctx, keysSQL, wcSel.args...)
			if err != nil {
				return nil, fmt.Errorf("bubbleup keys: %w", err)
			}
			defer keysRows.Close()
			var keys []string
			for keysRows.Next() {
				var k string
				var c uint64
				if err := keysRows.Scan(&k, &c); err != nil {
					return nil, err
				}
				keys = append(keys, k)
			}
			if err := keysRows.Err(); err != nil {
				return nil, fmt.Errorf("bubbleup keys: %w", err)
			}
			return keys, nil
		},
		perKey: func(ctx context.Context, key string, selTotal, baseTotal uint64) (BubbleUpAttribute, error) {
			return s.bubbleUpKey(ctx, key, keyQueryInputs{
				selPred: selPred, basePred: basePred,
				selPredArgs: selPredArgs, basePredArgs: basePredArgs,
				wcOuter: wcOuter, selTotal: selTotal, baseTotal: baseTotal,
			})
		},
	})
	if err == nil {
		scaleBubbleUp(res, selRate, baseRate)
	}
	return res, err
}

// scaleBubbleUp — SAF: örneklenmiş sayıları 1/oran ile geri ölçekler
// (yüzdeler ve skor örneklemeden bağımsız, dokunulmaz), oranları zarfa yazar.
func scaleBubbleUp(r *BubbleUpResult, selRate, baseRate float64) {
	if r == nil || (selRate >= 1 && baseRate >= 1) || selRate <= 0 || baseRate <= 0 {
		return
	}
	up := func(n int64, rate float64) int64 { return int64(math.Round(float64(n) / rate)) }
	r.SelectionTotal, r.BaselineTotal = up(r.SelectionTotal, selRate), up(r.BaselineTotal, baseRate)
	r.SelectionSampleRate, r.BaselineSampleRate = selRate, baseRate
	for i := range r.Attributes {
		for j := range r.Attributes[i].Values {
			v := &r.Attributes[i].Values[j]
			v.SelectionCount, v.BaselineCount = up(v.SelectionCount, selRate), up(v.BaselineCount, baseRate)
		}
	}
}

// bubbleUpOps — BubbleUp'ın üç CH adımı (v0.10.1119). Üretimde
// Store.BubbleUp kurar; testte sahte işlevler (CH bağlantısı olmadan
// orkestrasyonun eşdeğerliği koşulabilsin diye).
//
//   - totals: iki tarafın span sayısı (tek sorgu).
//   - keys: seçim tarafında en sık 30 anahtar, sayıya göre azalan, HAM
//     (yüksek kardinalite süzgeci runBubbleUp'ta).
//   - perKey: tek anahtarın değer dağılımı.
type bubbleUpOps struct {
	totals func(ctx context.Context) (selTotal, baseTotal uint64, err error)
	keys   func(ctx context.Context) ([]string, error)
	perKey func(ctx context.Context, key string, selTotal, baseTotal uint64) (BubbleUpAttribute, error)
}

// bubbleUpKeyConcurrency — anahtar başı okumaların eşzamanlılık tavanı
// (v0.9.1082 kararı: 6 — sorgu-başına bellek sınırı korunur, CH'nin kendi
// eşzamanlılık tavanının altında kalır).
const bubbleUpKeyConcurrency = 6

// runBubbleUp — BubbleUp orkestrasyonu (v0.10.1119, /rootcause soğuk yol).
//
// Eskiden üç ARDIŞIK ham-spans aşaması vardı: totals → anahtar keşfi →
// anahtar başı dalgalar. Anahtar keşfi totals'a BAĞIMLI DEĞİL (yalnız
// seçim penceresi + filtreler), yani ikisi artık AYNI ANDA koşar: soğuk
// yolda bir tam tarama aşaması (≤ 25 sn tavanlı) duvardan düşer. Sonuç ve
// hata sırası ardışık sürümle AYNI:
//
//   - totals hatası → "bubbleup totals: …" (anahtar keşfi iptal edilir,
//     sonucu/hatası yok sayılır — eskiden hiç koşmazdı);
//   - taraflardan biri boş → boş Attributes'li erken dönüş (keşif iptal);
//   - keşif hatası → aynı hata (totals başarılıysa; eski sıra);
//   - geri kalan bayt bayt eski davranış (süzgeç, sınırlı paralel, sıra).
//
// Keşif goroutine'i her dönüş yolunda BEKLENİR (sızıntı yok; rows kapanır).
func runBubbleUp(ctx context.Context, ops bubbleUpOps) (*BubbleUpResult, error) {
	keysCtx, cancelKeys := context.WithCancel(ctx)
	defer cancelKeys()
	var rawKeys []string
	var keysErr error
	keysDone := make(chan struct{})
	go func() {
		defer close(keysDone)
		rawKeys, keysErr = ops.keys(keysCtx)
	}()

	selTotal, baseTotal, err := ops.totals(ctx)
	if err != nil {
		cancelKeys()
		<-keysDone
		return nil, fmt.Errorf("bubbleup totals: %w", err)
	}
	if selTotal == 0 || baseTotal == 0 {
		cancelKeys()
		<-keysDone
		// Attributes NON-NIL: nil dilim JSON'a `null` çıkar ve panel
		// `.attributes.length` derken çöker (v0.9.836). "Hiç açıklayıcı
		// attribute yok" DÜRÜST şekli boş dizidir, null değil.
		return &BubbleUpResult{
			SelectionTotal: int64(selTotal),
			BaselineTotal:  int64(baseTotal),
			Attributes:     []BubbleUpAttribute{},
		}, nil
	}
	<-keysDone
	if keysErr != nil {
		return nil, keysErr
	}
	var keys []string
	for _, k := range rawKeys {
		// Skip very-high-cardinality keys (trace_id, request_id,
		// etc.) — every value would be unique, no clustering
		// signal. Heuristic: skip if the key contains
		// "id" / "uuid" suffixes that almost always carry
		// per-row uniqueness.
		if isHighCardinalityKey(k) {
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		// Aynı sözleşme: boş dizi, null değil (v0.9.836).
		return &BubbleUpResult{
			SelectionTotal: int64(selTotal),
			BaselineTotal:  int64(baseTotal),
			Attributes:     []BubbleUpAttribute{},
		}, nil
	}

	// Step 3 — for each key, GROUP BY value and count both
	// sides. We do one query per key to keep ClickHouse
	// memory-bounded. The alternative (one giant GROUP BY (k, v))
	// blows up at high cardinality — o karar duruyor.
	//
	// v0.9.1082 — anahtarlar artık SINIRLI PARALEL (6): "30 × ~50ms =
	// sub-2s" varsayımı sıcak-önbellek varsayımıydı; ölçüm (2026-08-16,
	// sakin kutu, query_log) anahtar başına medyan 1.3s gösterdi — 10
	// anahtar ardışıkta tek başına ~13s duvar demek. Eşzamanlılık 6:
	// sorgu-başına bellek sınırı korunur (6 × tek-anahtar), CH'nin kendi
	// eşzamanlılık tavanının altında kalır. Sıra korunur: sonuçlar
	// indeksle yazılır, birleştirme keşif sırasında.
	// Ana yol da boş dizi ile BAŞLAR: hiçbir attribute
	// `len(attr.Values) > 0`'ı geçemezse append hiç çalışmaz ve nil
	// kalırdı — erken dönüşlerle aynı çökme (v0.9.836).
	out := &BubbleUpResult{
		SelectionTotal: int64(selTotal),
		BaselineTotal:  int64(baseTotal),
		Attributes:     []BubbleUpAttribute{},
	}
	perKey := make([]BubbleUpAttribute, len(keys))
	perKeyErr := make([]error, len(keys))
	var wg sync.WaitGroup
	sem := make(chan struct{}, bubbleUpKeyConcurrency)
	for ki, key := range keys {
		wg.Add(1)
		go func(ki int, key string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			perKey[ki], perKeyErr[ki] = ops.perKey(ctx, key, selTotal, baseTotal)
		}(ki, key)
	}
	wg.Wait()
	for ki := range keys {
		if perKeyErr[ki] != nil {
			return nil, perKeyErr[ki]
		}
		// Skip keys that produced no usable values (every value
		// fell under the HAVING threshold or had empty strings).
		// v0.10.1495 — sayısal ve dağınık değerli attribute (boyut, sıra,
		// ofset gibi ölçü) "nerede yoğunlaşıyor" sorusuna cevap değildir;
		// anlamsız bir attribute göstermektense hiç gösterme (bubbleup_rank.go).
		if len(perKey[ki].Values) > 0 && !isScatteredNumericAttribute(perKey[ki]) {
			out.Attributes = append(out.Attributes, perKey[ki])
		}
	}

	// Sort attributes by their top value's score so the most
	// explanatory key surfaces first. Operator scans top-down
	// and finds the smoking gun on the first row.
	for i := 0; i < len(out.Attributes); i++ {
		topI := scoreOf(out.Attributes[i])
		for j := i + 1; j < len(out.Attributes); j++ {
			topJ := scoreOf(out.Attributes[j])
			if topJ > topI {
				out.Attributes[i], out.Attributes[j] = out.Attributes[j], out.Attributes[i]
				topI = topJ
			}
		}
	}
	return out, nil
}

// ServiceBubbleUp — v0.10.992 — servis kapsamlı kıyasın TEK kurulduğu yer
// (/rootcause'un iki fan-out'u, verdict kataloğu, CoSRE kök-neden demeti ve
// MCP `bubble_up` aracı ortak; eskiden aynı blok üç yerde kopyaydı).
//
//   - errorSubset: aynı pencere [started, end]; seçim = hatalı span'ler,
//     taban = servisin tüm span'leri ("hatalarda ne özel").
//   - değilse zaman-kaydırmalı (v0.9.1063): seçim [started, end], taban
//     ÖNCEKİ eş-boy pencere, filtre iki tarafta yalnız servis ("bu pencerede
//     hangi değer öncekine göre patladı").
//
// Pencereyi ÇAĞIRAN sınırlar (ham spans taraması — invariant: zaman sınırlı).
func (s *Store) ServiceBubbleUp(ctx context.Context, service string, errorSubset bool, started, end time.Time) (*BubbleUpResult, error) {
	baseline := []FilterExpr{{Key: "service.name", Op: "=", Values: []string{service}}}
	if errorSubset {
		selection := []FilterExpr{
			{Key: "service.name", Op: "=", Values: []string{service}},
			{Key: "status_code", Op: "=", Values: []string{"error"}},
		}
		return s.BubbleUp(ctx, baseline, selection, started, end, started, end)
	}
	priorFrom := started.Add(-end.Sub(started))
	return s.BubbleUp(ctx, baseline, nil, priorFrom, started, started, end)
}

// scoreOf — peak value-score for an attribute, used to rank
// attributes against each other.
func scoreOf(a BubbleUpAttribute) float64 {
	if len(a.Values) == 0 {
		return 0
	}
	return a.Values[0].Score
}

// keyQueryInputs — bubbleUpKey'in ihtiyaç duyduğu, BubbleUp gövdesinde
// kurulan sorgu parçaları (v0.9.1082 paralelleştirme çıkarımı).
type keyQueryInputs struct {
	selPred, basePred   string
	selPredArgs         []any
	basePredArgs        []any
	wcOuter             whereClause
	selTotal, baseTotal uint64
}

// bubbleUpKey — TEK anahtarın değer dağılımı (eski step-3 döngü gövdesi,
// v0.9.1082'de metoda çıkarıldı; SQL ve semantik bayt-bayt aynı).
// Paralel çağrılır: yalnız kendi dönüş değerlerine yazar, paylaşılan
// duruma dokunmaz.
func (s *Store) bubbleUpKey(ctx context.Context, key string, in keyQueryInputs) (BubbleUpAttribute, error) {
	var attr BubbleUpAttribute
	attr.Key = key
	// v0.9.1063 — iki taraf da kendi pencere predicate'iyle sayılır
	// (dış tarama birleşim penceresi); aynı-pencere çağıranda base
	// countIf'i eski count()'la birebir aynı sonucu verir.
	valSQL := fmt.Sprintf(`
		SELECT
		  attr_values[indexOf(attr_keys, ?)] AS v,
		  countIf(%s) AS sel,
		  countIf(%s) AS base
		FROM spans
		%s
		AND has(attr_keys, ?)
		GROUP BY v
		HAVING sel + base >= 5
		ORDER BY (toFloat64(sel) / %d) - (toFloat64(base) / %d) DESC
		LIMIT 6
		SETTINGS max_execution_time = 15`,
		in.selPred, in.basePred,
		in.wcOuter.sql(),
		in.selTotal, in.baseTotal,
	)
	// arg sırası: indexOf anahtarı, sel-predicate, base-predicate,
	// dış WHERE, has() anahtarı.
	args := []any{key} // for indexOf in SELECT
	args = append(args, in.selPredArgs...)
	args = append(args, in.basePredArgs...)
	args = append(args, in.wcOuter.args...)
	args = append(args, key) // for has(attr_keys, ?)
	valRows, err := s.conn.Query(ctx, valSQL, args...)
	if err != nil {
		return attr, fmt.Errorf("bubbleup values for %s: %w", key, err)
	}
	defer valRows.Close()
	for valRows.Next() {
		var v string
		var sel, base uint64
		if err := valRows.Scan(&v, &sel, &base); err != nil {
			return attr, err
		}
		if v == "" {
			continue
		}
		selPct := float64(sel) / float64(in.selTotal)
		basePct := float64(base) / float64(in.baseTotal)
		attr.Values = append(attr.Values, BubbleUpValue{
			Value:          v,
			SelectionCount: int64(sel),
			BaselineCount:  int64(base),
			SelectionPct:   selPct,
			BaselinePct:    basePct,
			Score:          selPct - basePct,
		})
	}
	if err := valRows.Err(); err != nil {
		return attr, fmt.Errorf("bubbleup values for %s: %w", key, err)
	}
	return attr, nil
}

// selectionPredicate — turns an extra-filter list into a SQL
// fragment we can drop inside countIf(...). Returns "1" when
// no extra filters (selection = baseline → no narrowing,
// every span counts).
func selectionPredicate(filters []FilterExpr) string {
	if len(filters) == 0 {
		return "1"
	}
	wc := whereClause{}
	ApplyFilters(&wc, filters)
	// wc.sql() produces "WHERE …"; strip the keyword for use
	// inside countIf.
	s := strings.TrimSpace(wc.sql())
	s = strings.TrimPrefix(s, "WHERE")
	return strings.TrimSpace(s)
}

// selectionPredicateArgs — corresponding args to drop in front
// of the wider WHERE's args. Mirrors selectionPredicate.
func selectionPredicateArgs(filters []FilterExpr) []any {
	if len(filters) == 0 {
		return nil
	}
	wc := whereClause{}
	ApplyFilters(&wc, filters)
	return wc.args
}

// isHighCardinalityKey — anahtar adına bakan süzgeç; gövde v0.10.1495'ten
// beri bubbleup_rank.go'da (ölçü/kimlik/zaman damgası son ekleri eklendi).
func isHighCardinalityKey(k string) bool { return isUnrankableAttributeKey(k) }
