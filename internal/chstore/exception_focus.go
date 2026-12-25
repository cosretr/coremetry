package chstore

// exception_focus.go — Exceptions sayfasının açılış görünümü (operatör
// 2026-12-25: "2-3 bin problem dikkat dağıtıyor", "Ağustos, Eylül'den gelenler
// var"). Prod dökümünde 3.766 açık grup vardı; bu kural 73'ünü bırakıyor ve
// görülen hataların yaklaşık %87'si o satırlarda.
//
// Bir grup şunlardan biriyse dikkat ister:
//   - son 24 saatte ilk kez görüldü,
//   - son 24 saat içinde bir saatte ≥100 kez oldu,
//   - insan kapattıktan sonra son 7 günde geri geldi,
//   - biri üstlendi (acknowledged ya da atanmış).
//
// `regressed` durumu tek başına yetmez: hiç sönmüyor, prod'da 149 grup beş
// haftadan eski bir kapanışın işaretini taşıyordu. Saatlik sayaç da ömür boyu
// ortalamadan ayrı tutulur: aylardır sessiz bir grubun bugünkü patlaması
// ortalamada görünmez.
//
// Beklenen istemci hataları (400, 404, 409, 422) yeni oldukları için değil,
// yalnız kendi olağan saatlerinin 3 katına çıkınca görünür. 401, 403 ve 429
// yetki ya da kota sorunu olabilir, ayrıcalıkları yok.
//
// Sayaç satırın kendisinde (yeni tablo yok): yenileme her dakika ARTIM yazar,
// mergeExceptionGroup onu saat kovasına ekler.

import (
	"context"
	"log"
	"slices"
	"time"
)

const (
	exFocusHourly     = 100
	exFocusSurge      = 3 // beklenen istemci hatası: olağan saatin katı
	exFocusWindow     = 24 * time.Hour
	exFocusReturnedIn = 7 * 24 * time.Hour
)

var expectedClientErrors = []string{"400", "404", "409", "422"}

// exHourlyAvg — ömür boyu saatlik ortalama (en az bir saat).
func exHourlyAvg(g ExceptionGroup) float64 {
	return float64(g.Occurrences) / max(time.Duration(g.LastSeen-g.FirstSeen).Hours(), 1)
}

// trackExceptionFocus — SAF: birleşmiş g'nin sayaç alanlarını ilerletir.
// inc = bu turun artımı, prev = kayıtlı satır (nil = yeni grup).
func trackExceptionFocus(g *ExceptionGroup, prev *ExceptionGroup, inc uint64) {
	hour := g.LastSeen - g.LastSeen%int64(time.Hour)
	need := float64(exFocusHourly)
	if prev != nil {
		g.HourStart, g.HourCount, g.FocusUntil = prev.HourStart, prev.HourCount, prev.FocusUntil
		if slices.Contains(expectedClientErrors, g.Type) {
			need = max(need, exFocusSurge*exHourlyAvg(*prev))
		} else if prev.HourStart == 0 && exHourlyAvg(*prev) >= exFocusHourly {
			g.focusFor(exFocusWindow) // sayaçtan önceki satır: eldeki tek ölçü ortalama
		}
		if g.State == ExStateRegressed && prev.State != ExStateRegressed {
			g.focusFor(exFocusReturnedIn)
		}
	}
	if hour > g.HourStart {
		g.HourStart, g.HourCount = hour, 0
	}
	g.HourCount += inc
	if float64(g.HourCount) >= need {
		g.focusFor(exFocusWindow)
	}
}

func (g *ExceptionGroup) focusFor(d time.Duration) {
	g.FocusUntil = max(g.FocusUntil, g.LastSeen+int64(d))
}

// addExceptionFocus — açılış görünümünün koşulu. tracked=false: sayaç kolonları
// henüz inmemiş, yoğunluk yalnız ortalamadan okunur.
func addExceptionFocus(wc *whereClause, now time.Time, tracked bool) {
	since := now.Add(-exFocusWindow).UnixNano()
	avg := `(last_seen >= fromUnixTimestamp64Nano(?) AND ex_type NOT IN (?)
		AND occurrences >= ? * greatest(dateDiff('second', first_seen, last_seen) / 3600, 1))`
	cond := `state = ? OR assignee != ''
		OR (first_seen >= fromUnixTimestamp64Nano(?) AND ex_type NOT IN (?))`
	args := []any{ExStateAcknowledged, since, expectedClientErrors}
	if tracked {
		cond += ` OR focus_until >= fromUnixTimestamp64Nano(?)
		OR (toUnixTimestamp(hour_start) = 0 AND ` + avg + `)`
		args = append(args, now.UnixNano())
	} else {
		cond += ` OR ` + avg
	}
	wc.add("("+cond+")", append(args, since, expectedClientErrors, exFocusHourly)...)
}

// exFocusCols — boot ALTER'larıyla eklenir; CREATE TABLE'a eklenmedi (resolve_source
// emsali: taze ve yükseltilmiş kurulumda kolon sırası aynı).
var exFocusCols = []string{"hour_start", "hour_count", "focus_until"}

func (s *Store) probeExFocusCols(ctx context.Context) (bool, error) {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'exception_groups'
		   AND name IN (?)
		 SETTINGS max_execution_time = 5`, exFocusCols).Scan(&n)
	return err == nil && n == uint64(len(exFocusCols)), err
}

// reprobeExFocusCols — ertelenen DDL sonrası; bayrak yalnız false → true.
func (s *Store) reprobeExFocusCols(ctx context.Context) bool {
	if s.hasExFocusCols.Load() {
		return true
	}
	if ok, _ := s.probeExFocusCols(ctx); ok && s.hasExFocusCols.CompareAndSwap(false, true) {
		log.Printf("[chstore] exception_groups saatlik sayaç kolonları ertelenen DDL sonrası görüldü (restart gerekmedi)")
	}
	return s.hasExFocusCols.Load()
}
