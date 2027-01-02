package chstore

// db_error_summary.go — TEK bir veritabanının "durumu nedir, hata var mı"
// okuması (CoSRE; operatör 2027-01-01: sayfa 1.400 hata gösterirken sohbet
// "ölçüm tarafında temiz" dedi — döngünün tek veritabanına ait hata okuması
// yoktu, veritabanının ADINI hata mesajlarının metninde arıyordu).
//
// Okumalar /database sayfasınınkilerle AYNI fonksiyonlardır:
//
//	toplam + önceki eşit pencere + 24 sa önce  dbDetailAggregate (MV, 3 tek satır)
//	hata üreten çağıranlar                     dbErrorCallers    (MV)
//	hata kodu / tipi, örnek, trace             dbErrorGroupsInto (ham spans)
//
// Ham okuma yalnız hata VARKEN, yalnız hatalı çağıranlar için ve en çok
// DBErrorBreakdownMax geriye koşar; daha uzun pencerede kırılımın aralığı
// BreakdownFrom'da ayrıca yazar. Toplam okunamazsa hata döner; öbür parçalar
// birbirinden bağımsızdır ve okunamayan parça *Err alanıyla söylenir — sıfır
// sayılmaz.

import (
	"context"
	"sync"
	"time"
)

// DBErrorBreakdownMax — hata türü kırılımının (ham spans) en uzun penceresi.
const DBErrorBreakdownMax = time.Hour

// DBWindowStat — kıyas penceresinin agregesi.
type DBWindowStat struct {
	Calls, Errors uint64
	ErrorRatePct  float64
	P95Ms         float64
}

// DBErrorSummary — dosya başı. From/To GERÇEKTEN okunan aralıktır (5 dk
// kovaları); istenen pencere değil.
type DBErrorSummary struct {
	System, Instance, DBName string
	From, To                 time.Time
	Calls, Errors            uint64
	ErrorRatePct             float64
	AvgMs, P95Ms, P99Ms      float64
	// Prior — hemen önceki eşit pencere; DayAgo — 24 saat önce aynı aralık.
	// nil = okunamadı ya da o aralık saklanmıyor (kıyas yok; 0 değil).
	Prior, DayAgo *DBWindowStat
	// Callers — okunan aralıkta en çok hata üreten servisler (çoktan aza).
	Callers       []DBErrorCaller
	CallersCapped bool
	CallersErr    error
	// Breakdown — hata türleri, BreakdownFrom–To arasında. nil + Err=nil:
	// hata yok, okunmadı.
	BreakdownFrom time.Time
	Breakdown     *DBErrors
	BreakdownErr  error
}

// DBReadWindow — veritabanı MV okumasının gerçekten kapsadığı aralık (araç
// gövdeleri de bunu yazar).
func DBReadWindow(from, to time.Time) (time.Time, time.Time) {
	return dbReadWindow(from, to, time.Now())
}

// dbReadWindow — SAF: istenen [from, to) için MV'nin gerçekten okuduğu
// aralık. Alt sınır kovaya iner; `time_bucket < to` son kovayı bütün okur, o
// yüzden üst sınır kovanın sonudur (gelecekte kalıyorsa now).
func dbReadWindow(from, to, now time.Time) (time.Time, time.Time) {
	start := from.Truncate(mvBucketWidth)
	end := ceilTime(to, mvBucketWidth)
	if end.After(now) {
		end = now
	}
	return start, end
}

// dbErrorBreakdownFrom — SAF: ham kırılımın başı (DBErrorBreakdownMax tavanı,
// kovaya hizalı; okunan aralıktan önceye taşmaz).
func dbErrorBreakdownFrom(from, to time.Time) time.Time {
	if b := to.Add(-DBErrorBreakdownMax).Truncate(mvBucketWidth); b.After(from) {
		return b
	}
	return from
}

// dbErrorDayAgoWindow — SAF: 24 saat önceki aynı aralık. Pencere 24 saate
// ulaşınca önceki eşit pencereyle aynı şey olur: ok=false.
func dbErrorDayAgoWindow(from, to time.Time) (time.Time, time.Time, bool) {
	const day = 24 * time.Hour
	return from.Add(-day), to.Add(-day), to.Sub(from) < day
}

// GetDatabaseErrorSummary — dosya başı. Hata yalnız toplam okunamazsa döner.
func (s *Store) GetDatabaseErrorSummary(ctx context.Context, system, instance, dbName string, from, to time.Time) (*DBErrorSummary, error) {
	now := time.Now()
	nameSQL, nameArgs := dbDetailNameFilter("db_name", dbName)
	if instance == "" {
		instance = "unknown"
	}
	out := &DBErrorSummary{System: system, Instance: instance, DBName: dbName}
	out.From, out.To = dbReadWindow(from, to, now)
	cur, err := s.dbDetailAggregate(ctx, out.From, to, system, instance, nameSQL, nameArgs)
	if err != nil {
		return nil, err
	}
	out.Calls, out.Errors, out.ErrorRatePct = cur.SpanCount, cur.ErrorCount, cur.ErrorRate
	out.AvgMs, out.P95Ms, out.P99Ms = cur.AvgMs, cur.P95Ms, cur.P99Ms
	if cur.SpanCount == 0 {
		return out, nil
	}

	var wg sync.WaitGroup
	baseline := func(dst **DBWindowStat, bFrom, bTo time.Time) {
		defer wg.Done()
		if !dbPriorReadable(bFrom, bTo, now) || !s.sourceCovers(ctx, priorSrcDBCallerSummary, bFrom) {
			return
		}
		if a, berr := s.dbDetailAggregate(ctx, bFrom, bTo, system, instance, nameSQL, nameArgs); berr == nil {
			*dst = &DBWindowStat{Calls: a.SpanCount, Errors: a.ErrorCount, ErrorRatePct: a.ErrorRate, P95Ms: a.P95Ms}
		}
	}
	pFrom, pTo := PriorWindow(from, to)
	wg.Add(1)
	go baseline(&out.Prior, pFrom, pTo)
	if dFrom, dTo, ok := dbErrorDayAgoWindow(out.From, to); ok {
		wg.Add(1)
		go baseline(&out.DayAgo, dFrom, dTo)
	}
	if cur.ErrorCount > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out.Callers, out.CallersCapped, out.CallersErr = s.dbErrorCallers(ctx, system, instance, dbName, from, to)
			if out.CallersErr != nil || len(out.Callers) == 0 {
				// Çağıran listesi yoksa ham okuma daraltılamaz: koşmaz, "okunamadı" yazılır.
				out.BreakdownErr = out.CallersErr
				return
			}
			out.BreakdownFrom = dbErrorBreakdownFrom(out.From, out.To)
			bd := &DBErrors{System: system, Instance: instance, DBName: dbName, Groups: []DBErrorGroup{}, CallersCapped: out.CallersCapped}
			if out.BreakdownErr = s.dbErrorGroupsInto(ctx, bd, out.Callers, out.BreakdownFrom, out.To); out.BreakdownErr == nil {
				out.Breakdown = bd
			}
		}()
	}
	wg.Wait()
	return out, nil
}
