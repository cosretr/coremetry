package chstore

// exception_p1_entry.go — P1 GİRİŞ kuralı (operatör 2026-12-27: önce yalnız
// sayım, 2026-12-28: "Aç").
//
// Merdiven P1Min'i (500) ömür boyu toplamla geçen her grubu P1 yapar ve çözülene
// dek tutar; aylardır damlayan gruplar listeyi dolduruyordu. Bu kural "P1 olan
// P1 kalır" kararını korur, yalnız P1'e GİRİŞİ daraltır. Merdivenin P1 dediği
// bir grup şunlardan biriyle girmişse P1, değilse "Kronik"tir:
//
//	burst     patlama (bugünkü kuralın aynısı)
//	new       ilk 7 gününde P1Min'i geçti
//	returned  insan kapattıktan sonraki 7 gün içinde P1Min kadar yeniden oldu
//	surge     bir saatte ≥30 VE olağan saatinin 3 katı oldu
//
// Giriş HATIRLANIR (p1_entry_at / p1_entry_by): "yeni" 8. günde, "hızlandı"
// saat bitince kaybolur; tek ana bakan kural P1'i sessizce düşürürdü. Yenileme
// zaten yazdığı satıra damga koyar (yeni tablo, yeni span okuması yok), damga
// yalnız kapanışta silinir.
//
// Damgadan önceki satırlar (P1EntryBy = ""): kural açıldığı gün hiçbirinde damga
// yoktur. İlk 7 günü eşiği geçmiş miydi sorusu en çok 30 günlük grupta ortalama
// hızdan cevaplanır; ilk yazımda da satırın o güne kadar EKRANDA duran hâline
// bakılır ki P1 görünen grup, saat döndü diye ilk yenilemede düşmesin.
//
// Uygulayan tek yer api/exception_p1_gate.go. Oracle gruplarının kuralı ayrı,
// damga almazlar.
//
// Olağan saat = ömür boyu ortalama (exHourlyAvg), elde sorgusuz tek ölçü. Zayıf
// yanı: gündüz yoğun, gece boş bir grubun olağan gündüz saati de 3 katı
// geçebilir. Sayım nedene göre ayrılır ki bu görünsün.

import (
	"context"
	"log"
	"time"
)

const (
	ExP1Burst    = "burst"
	ExP1New      = "new"
	ExP1Returned = "returned"
	ExP1Surge    = "surge"

	ExP1EntryDays    = 7
	ExP1SurgeFactor  = 3
	ExP1SurgeMinHour = 30

	exP1EntryWindow = ExP1EntryDays * 24 * time.Hour

	// exP1BulkHour — P1EntryAt = 0 iken P1EntryBy: grubun son saat sayacı toplu
	// bir artım taşıyor (yenileme uzun süre durduktan sonra saatleri birden okudu).
	// Sayaç bir saatin ölçüsü değildir, hızlanma sayılmaz; saat dönünce silinir.
	exP1BulkHour = "bulk"

	// exP1Seen — P1EntryAt = 0 iken P1EntryBy: satıra bakıldı, giriş nedeni yok.
	// Boş değer "damgadan önceki satır" demektir; 7. gün tahmini yalnız onda yapılır.
	exP1Seen = "seen"

	// exP1LegacyWindow — ilk 7 günün ortalama hızdan tahmin edildiği en uzun ömür.
	// Daha yaşlı grupta ortalama, ilk haftayı anlatmaz.
	exP1LegacyWindow = 30 * 24 * time.Hour
)

// exceptionBurstFloor — ömür bundan kısaysa bu değer kullanılır: "bir anda
// gelen N olay" ile "bir dakikada gelen N olay" aynı sayılır (sıfıra bölme yok).
const exceptionBurstFloor = time.Minute

// ExceptionBurstRate — grubun kendi ömrü üzerinden dakikadaki olay. SAF.
func ExceptionBurstRate(occurrences uint64, firstSeen, lastSeen int64) float64 {
	return float64(occurrences) / max(time.Duration(lastSeen-firstSeen), exceptionBurstFloor).Minutes()
}

// ExceptionIsBurst — hacim VE hız patlama eşiğini aşıyor mu? SAF. Merdiven
// (api.exceptionIsBurst) ve P1 girişi aynı tanımı okur.
func ExceptionIsBurst(occurrences uint64, firstSeen, lastSeen int64, cfg ExceptionTriageConfig) bool {
	cfg = NormalizeExceptionTriage(cfg)
	return occurrences >= uint64(cfg.BurstMinTotal) &&
		ExceptionBurstRate(occurrences, firstSeen, lastSeen) >= cfg.BurstMinRate
}

// exceptionP1Entry — SAF: satırın şu anki hâli P1'e giriş nedeni taşıyor mu
// ("" = hayır). Şimdiki zamana değil grubun kendi zamanlarına bakar: susan bir
// grup beklediği için nedenini kaybetmez.
func exceptionP1Entry(g ExceptionGroup, cfg ExceptionTriageConfig) string {
	cfg = NormalizeExceptionTriage(cfg)
	if ExceptionIsBurst(g.Occurrences, g.FirstSeen, g.LastSeen, cfg) {
		return ExP1Burst
	}
	// Geri gelen grupta sayım ve yaş kapanıştan başlar (merdivenin regressed
	// kapısı da kapanıştan sonraki hacmi okur).
	volume, start, cause := g.Occurrences, g.FirstSeen, ExP1New
	if g.State == ExStateRegressed {
		since, ok := ExceptionOccurrencesSinceResolve(g)
		if !ok || g.ResolvedAt == nil {
			return ""
		}
		volume, start, cause = since, *g.ResolvedAt, ExP1Returned
	}
	if volume < uint64(cfg.P1MinOccurrences) {
		return ""
	}
	life := time.Duration(g.LastSeen - start)
	if life <= exP1EntryWindow {
		return cause
	}
	if g.P1EntryBy == "" && life <= exP1LegacyWindow &&
		float64(volume)*float64(exP1EntryWindow)/float64(life) >= float64(cfg.P1MinOccurrences) {
		return cause
	}
	if g.P1EntryBy != exP1BulkHour && g.HourCount >= ExP1SurgeMinHour && float64(g.HourCount) >= ExP1SurgeFactor*exHourlyAvg(g) {
		return ExP1Surge
	}
	return ""
}

// ExceptionP1EntryCause — SAF: hatırlanan giriş, yoksa satırın şu anki hâli.
// "" = Kronik.
func ExceptionP1EntryCause(g ExceptionGroup, cfg ExceptionTriageConfig) string {
	if g.P1EntryAt > 0 {
		return g.P1EntryBy
	}
	return exceptionP1Entry(g, cfg)
}

// stampExceptionP1Entry — SAF: birleşmiş satırın İLK girişini damgalar. inc = bu
// turun taramadan gelen satırı (FirstSeen..LastSeen artımın kapladığı süre), prev
// = kayıtlı satır (nil = yeni grup).
func stampExceptionP1Entry(g *ExceptionGroup, inc ExceptionGroup, prev *ExceptionGroup, cfg ExceptionTriageConfig) {
	if g.P1EntryAt > 0 || IsOracleGroup(g.Fingerprint) || g.State == ExStateResolved || g.State == ExStateIgnored {
		return
	}
	if g.P1EntryBy == "" && prev != nil && prev.State == g.State {
		if by := exceptionP1Entry(*prev, cfg); by != "" {
			g.P1EntryAt, g.P1EntryBy = prev.LastSeen, by
			return
		}
	}
	if time.Duration(inc.LastSeen-inc.FirstSeen) > time.Hour {
		g.P1EntryBy = exP1BulkHour
	} else if g.P1EntryBy != exP1BulkHour || (prev != nil && g.HourStart > prev.HourStart) {
		g.P1EntryBy = exP1Seen
	}
	if by := exceptionP1Entry(*g, cfg); by != "" {
		g.P1EntryAt, g.P1EntryBy = g.LastSeen, by
	}
}

// ExceptionP1Tracked — damga kolonları yerinde mi; false iken kural uygulanmaz
// (giriş hatırlanamaz, P1 bir saat sonra düşerdi).
func (s *Store) ExceptionP1Tracked() bool { return s.hasExP1EntryCols.Load() }

// exP1EntryCols — boot ALTER'larıyla eklenir; CREATE TABLE'a eklenmedi (resolve_source
// emsali: taze ve yükseltilmiş kurulumda kolon sırası aynı).
var exP1EntryCols = []string{"p1_entry_at", "p1_entry_by"}

func (s *Store) probeExP1EntryCols(ctx context.Context) (bool, error) {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'exception_groups'
		   AND name IN (?)
		 SETTINGS max_execution_time = 5`, exP1EntryCols).Scan(&n)
	return err == nil && n == uint64(len(exP1EntryCols)), err
}

// reprobeExP1EntryCols — ertelenen DDL sonrası; bayrak yalnız false → true.
func (s *Store) reprobeExP1EntryCols(ctx context.Context) bool {
	if s.hasExP1EntryCols.Load() {
		return true
	}
	if ok, _ := s.probeExP1EntryCols(ctx); ok && s.hasExP1EntryCols.CompareAndSwap(false, true) {
		log.Printf("[chstore] exception_groups P1 giriş kolonları ertelenen DDL sonrası görüldü (restart gerekmedi)")
	}
	return s.hasExP1EntryCols.Load()
}
