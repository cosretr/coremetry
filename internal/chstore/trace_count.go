// v0.9.638 — /traces "Toplamı göster" listeyi MV'den DÜŞÜRÜYORDU.
//
// `count=exact` tek başına countModeAllowsMV'yi kapatıyor ve liste ham
// spans yoluna iniyordu: çift ceza — hem pahalı bir DISTINCT hem
// 22.575:1 oranlı bir liste taraması (docs/perf/traces-plan.md "D3").
//
// Sayım liste isteğinden TAMAMEN çıkarıldı. Liste SQL'i bayt bayt aynı
// kaldığı için "toplamı göster" artık listeyi MV'de BIRAKIYOR — kabul
// kriteri kod okumasıyla değil YAPISAL olarak sağlanıyor.
//
// ÜÇ TASARIM ÜRETİLİP YARGILANDI; reddedilenlerin ölümcül kusuru:
//
//   - aşama-1'in LIMIT'ini yükseltmek: bütçe TARANAN değil EŞLEŞEN
//     satıra konuyor. %0,1 hata oranında `error_count_state > 0 …
//     LIMIT 30000` otuz milyon satır tarar.
//   - sayımı listeye gömmek: her offset değişiminde yeniden ödenir ve
//     "kesin" toplam Pager'ı listenin ULAŞAMAYACAĞI sayfalara açar.
//
// SAYI ASLA SAYFALAMA SINIRI DEĞİL. Pager.tsx lastPage/atEnd'i
// total'dan türetiyordu; UI artık total'ı Pager'a GEÇMİYOR, gezinme
// hasMore üzerinde kalıyor. Bu, tavanın ulaşılabilir sınırla
// eşleşmesi zorunluluğunu da kaldırıyor — ilk tasarımda tavanı 5.000'e
// çekmeyi önermiştim, kısıtı KABUL ederek; doğru hamle kısıtı KOPARMAK.
package chstore

import (
	"context"
	"fmt"
	"strings"
)

// traceCountCap — sayımın durduğu yer. Sorguya LIMIT cap+1 gider, yani
// cap+1 dönmesi "en az cap kadar var" demek.
//
// 10.000: ölçüldü, sorgu PENCEREDEN BAĞIMSIZ (filtresiz 7g ve 30g'de
// aynı satır sayısı) çünkü DISTINCT + LIMIT erken duruyor. Tavanı
// büyütmenin maliyeti doğrusal ve küçük; 10.000 operatöre "çok var"
// demekten fazlasını söylüyor.
const traceCountCap = 10_000

// TraceCount — sayım sonucu.
//
// Reason != "" ise SAYI YOK ve sebebi var. Bu bilinçli: bazı şekiller
// (süre filtresi, servis+post-agg) MV'de ucuza sayılamıyor ve
// "yanlış sayı, sayı yokluğundan kötüdür" ilkesinin devamı olarak
// PAHALI sayı da dürüst bir retten kötüdür.
//
// Spans (2026-12-18): sayılan trace'lerin span toplamı. nil = bu yolda
// gerçek toplam YOK (servis yolu, hata/kök filtresi, Reason dolu) — UI o
// zaman ekrandaki satırların toplamını "bu sayfada" diye yazar. AtLeast
// spanı da kapsar: tavanda span sayısı da alt sınırdır ("97K+").
type TraceCount struct {
	Value   uint64  `json:"value"`
	AtLeast bool    `json:"atLeast"`          // tavana değdi → "10.000+"
	Reason  string  `json:"reason,omitempty"` // dolu ise Value anlamsız
	Spans   *uint64 `json:"spans,omitempty"`  // nil = gerçek span toplamı yok
}

// Ret sebepleri — UI bunları metne çeviriyor.
const (
	traceCountReasonRawPath  = "raw-path-filter" // filtre MV'yi zaten kapatıyor
	traceCountReasonDuration = "duration-filter" // minMs/maxMs: ucuz şekil yok
	traceCountReasonSvcAgg   = "service+filter"  // servis + post-agg kombinasyonu
	traceCountReasonExclude  = "trace-exclude"   // NOT HAS: liste aday probu, sayım ucuz değil
)

// traceCountPlan — hangi kaynaktan, hangi yüklemlerle sayılacak.
// SAF (tablo testli).
//
// Dalları getTracesFromMV'nin dallarıyla AYNI koşullardan türüyor ve
// eligibility'yi AYNALAMIYOR, tracesMVEligible'ı ÇAĞIRIYOR.
//
// getTracesFromMV'de BEŞ yol var — plan dokümanı üç, ilk okumam dört
// saymıştı; beşincisi stage2NeedsSafetySlice (aşama-1 hiç kimlik
// üretmediğinde devreye giren recency slice). Kaçırılan bir dal, o
// filtre kombinasyonunda SESSİZCE yanlış sayı demekti.
// traceCountRootPred — SAF (v0.10.861, scale-audit 09-23): kök yüklemi LİSTEYLE
// AYNI kural (rootHavingMV'nin DISTINCT+satır biçimi — sayım GROUP BY yapmaz,
// kök/entry span'ı taşıyan 5-dk satırı DISTINCT'e yeter). strict → yalnız
// root_service_state; entry + entry kolonu → root VEYA entry_service_state.
// Eskiden sayım hep strict okuyordu: def=entry'de rozet listeden EKSİK sayardı.
func traceCountRootPred(def TraceRootDef, entryCol bool) string {
	if def == TraceRootDefEntry && entryCol {
		return "(finalizeAggregation(root_service_state) != '' OR finalizeAggregation(entry_service_state) != '')"
	}
	return "finalizeAggregation(root_service_state) != ''"
}

func traceCountPlan(f TraceFilter, def TraceRootDef, entryCol bool) (source string, preds []string, args []any, reason string) {
	if !tracesMVEligible(f) {
		return "", nil, nil, traceCountReasonRawPath
	}
	// Süre filtresi: trace_summary_5m'de süre ancak iki merge state'in
	// farkı olarak çıkıyor, yani her satır için finalize gerekiyor —
	// LIMIT erken duramaz ve maliyet pencereye bağlanır.
	if f.MinMs > 0 || f.MaxMs > 0 {
		return "", nil, nil, traceCountReasonDuration
	}
	// Trace-level NOT HAS: the MV list drops excluded candidates with a
	// bounded probe (trace_exclude.go); a DISTINCT over the window would need
	// the window-wide anti-join, i.e. the expensive scan the badge avoids.
	if len(f.Excludes) > 0 {
		return "", nil, nil, traceCountReasonExclude
	}
	// Servis + post-agg filtre: liste bunu iki tabloyu bağlayan bir
	// alt-sorguyla karşılıyor (serviceSubquery). Aynısını sayımda
	// kurmak DISTINCT'in erken durmasını öldürüyor.
	if f.Service != "" && tracePostAggFiltered(f) {
		return "", nil, nil, traceCountReasonSvcAgg
	}

	if f.Service != "" {
		// Liste de bu evreni kullanıyor (trace_service_index_5m aşama-1).
		return "trace_service_index_5m",
			[]string{"service_name = ?", "time_bucket >= ?", "time_bucket < ?"},
			[]any{f.Service, f.From, f.To}, ""
	}

	// v0.9.1185 — ÜYELİK sınırı: sayım "hangi trace'ler bu pencerede"
	// sorusunu cevaplıyor, dolayısıyla listeyle AYNI `< to`. Toplama
	// penceresinin slack'i buraya girmez; girerse sayım, listenin
	// döndürmediği trace'leri sayardı.
	preds = []string{"time_bucket >= ?", "time_bucket < ?"}
	args = []any{f.From, f.To}
	if f.HasError {
		preds = append(preds, "finalizeAggregation(error_count_state) > 0")
	}
	if f.RootOnly {
		preds = append(preds, traceCountRootPred(def, entryCol))
	}
	return "trace_summary_5m", preds, args, ""
}

// buildTraceCountSQL — tavanlı DISTINCT. SAF (tablo testli).
//
// GROUP BY DEĞİL, DISTINCT — ve bu ölçülmüş bir karar:
// trace_summary_5m ORDER BY (time_bucket, trace_id), yani trace_id
// sıralama anahtarının ÖNEKİ DEĞİL. GROUP BY tüm pencereyi okutuyor
// (v0.9.633'te EXPLAIN PIPELINE ile ölçüldü: aggregation-in-order
// devreye girmiyor). DISTINCT + LIMIT ise erken durabiliyor. (İstisna:
// 'break' taşma kipiyle kesilen GROUP BY — buildTraceCountSpansSQL.)
//
// ORDER BY YASAK: maliyeti pencereye bağlıyor (ölçüldü, sıralı şekil
// 6s'te 126k, 7g'de 913k satır). Bunun bedeli, tavan vurunca okunan alt
// kümenin "en yeni" DEĞİL keyfi olması — bu yüzden bir zaman tabanı
// İDDİA ETMİYORUZ. "≥ 10.000" her koşulda doğru.
//
// max_threads=1 + max_block_size=8192: erken durmayı keskinleştiriyor
// (ölçüldü, 363k → 50k satır). Çok iş parçacığı her biri kendi bloğunu
// okuduğu için tavanı aşıyor.
func buildTraceCountSQL(source string, preds []string) string {
	return fmt.Sprintf(`SELECT count() FROM (
		SELECT DISTINCT trace_id
		FROM %s
		WHERE %s
		LIMIT %d
	) SETTINGS max_execution_time = 10, max_threads = 1, max_block_size = 8192`,
		source, strings.Join(preds, " AND "), traceCountCap+1)
}

// traceCountSpansOK — SAF (2026-12-18). Span toplamı hangi planda GERÇEK:
// yalnız trace_summary_5m + satır yüklemi YOK (hata/kök filtresi kapalı).
//
//   - trace_service_index_5m'nin span_count_state'i yalnız O SERVİSİN
//     span'ı; listenin spanCount'u trace'in tamamı → farklı evren.
//   - hasError / rootOnly SATIR yüklemi: 5-dk sınırını aşan bir trace'in
//     eşleşmeyen kovadaki satırı okunmaz, span'ları kaybolur. Yüklemi
//     HAVING'e taşımak 'break' sınırını eşleşmeyen trace'lere harcatır ve
//     trace sayısını bozar.
//
// Bu yollar span toplamı DÖNDÜRMEZ; UI ekrandaki satırları toplar.
func traceCountSpansOK(source string, f TraceFilter) bool {
	return source == "trace_summary_5m" && !f.HasError && !f.RootOnly
}

// buildTraceCountSpansSQL — trace sayısı + span toplamı TEK sorguda, erken
// duruşla. SAF (tablo testli).
//
// GROUP BY trace_id YASAĞI (yukarıda) tam pencere okumasından doğuyordu;
// group_by_overflow_mode = 'break' + max_rows_to_group_by = cap+1 o okumayı
// kesiyor: anahtar kümesi cap+1'i AŞTIĞI blokta toplama "veri bitti" gibi
// biter, kaynak okumayı bırakır. Ölçüldü (yerel CH 26.3, 5M trace / 30M
// span / 7 gün tohum): DISTINCT ile BİREBİR aynı read_rows — 7g 24.576,
// 1s 16.384, 20dk (tavansız) 40.960.
//
// Neden doğru: iki kovaya düşen trace iki satır → GROUP BY tek anahtar,
// countMerge iki satırı toplar (çift sayım yok, span kaybı yok). Tavansız
// durumda pencere bütünüyle toplanır → kesin. Tavanda dönen anahtar sayısı
// ≥ cap+2 → Value=cap, AtLeast; span toplamı okunan satırlardaki eşleşen
// trace'lerin span'ı, yani evrenin ALT SINIRI ("+" ile doğru).
func buildTraceCountSpansSQL(source string, preds []string) string {
	return fmt.Sprintf(`SELECT count(), sum(spans) FROM (
		SELECT trace_id, countMerge(span_count_state) AS spans
		FROM %s
		WHERE %s
		GROUP BY trace_id
	) SETTINGS max_execution_time = 10, max_threads = 1, max_block_size = 8192, max_rows_to_group_by = %d, group_by_overflow_mode = 'break'`,
		source, strings.Join(preds, " AND "), traceCountCap+1)
}

// CountTracesCapped — listeyle AYNI evreni tavana kadar sayar.
func (s *Store) CountTracesCapped(ctx context.Context, f TraceFilter) (TraceCount, error) {
	// v0.10.124 — liste ile AYNI kapı: MV boşluğunda plan ham yola düşer.
	f = hoistTraceExcludes(f) // listeyle aynı NOT HAS ayrımı
	f.MVGap = s.TraceMVGap(ctx, f.From, f.To)
	source, preds, args, reason := traceCountPlan(f, s.TraceRootDef(), s.hasTraceEntrySvcCol) // v0.10.861 — listeyle aynı kök tanımı
	if reason != "" {
		return TraceCount{Reason: reason}, nil
	}
	// count() UInt64 döner — int'e taramak derlenir, testleri geçer,
	// yalnız canlıda patlar (v0.9.595 dersi). sum(countMerge) da UInt64.
	var n uint64
	var spans *uint64
	if traceCountSpansOK(source, f) {
		var sp uint64
		if err := s.telemetryReadConn().QueryRow(ctx, buildTraceCountSpansSQL(source, preds), args...).Scan(&n, &sp); err != nil {
			return TraceCount{}, err
		}
		spans = &sp
	} else if err := s.telemetryReadConn().QueryRow(ctx, buildTraceCountSQL(source, preds), args...).Scan(&n); err != nil {
		return TraceCount{}, err
	}
	return traceCountResult(n, spans), nil
}

// traceCountResult — SAF: ham sayıdan yanıt; tavan semantiği iki şekilde aynı.
func traceCountResult(n uint64, spans *uint64) TraceCount {
	if n > traceCountCap {
		return TraceCount{Value: traceCountCap, AtLeast: true, Spans: spans}
	}
	return TraceCount{Value: n, Spans: spans}
}
