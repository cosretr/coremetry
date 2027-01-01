package problemdetect

// late.go — ölçümü 2 dakikalık paydan geç gelen kurulum. Sorgu hatasız ama boş
// döner; boşluk "istek yok" sanılırsa motor ya kör kalır ya da hatayı 0 okur.
// Böyle dakika okunmamış sayılır ve sonraki tiklerde yeniden sorulur; boşluk
// sürerse motor bir dakika geriden yargılar.

import "time"

const (
	maxLate   = 2 // en çok ek gecikme (dakika)
	lateAfter = 2 // art arda boş tik
	lateRetry = 30 * time.Minute
)

type lateness struct {
	min    int64
	misses int
	tryAt  time.Time
}

// start — bu tikin ek gecikmesi; yarım saatte bir bir dakika azaltılıp denenir.
func (l *lateness) start(now time.Time) int64 {
	if l.min > 0 && !now.Before(l.tryAt) {
		l.min, l.misses, l.tryAt = l.min-1, lateAfter-1, now.Add(lateRetry)
	}
	return l.min
}

func (l *lateness) settle(empty int, filled bool, now time.Time) {
	switch {
	case empty == 0 && !filled: // sorgu düştü ya da dakika zaten okunmuştu
	case filled:
		l.misses = 0
	default:
		if l.misses++; l.misses >= lateAfter && l.min < maxLate {
			l.min, l.misses, l.tryAt = l.min+1, 0, now.Add(lateRetry)
		}
	}
}

// notYet — az önce satırı olan ailenin dakikası boş: veri henüz gelmemiş
// olabilir. Geri tamamlama süresi dolunca boşluk kabul edilir.
func (r *run) notYet(f *family, end int64, rows int) bool {
	if rows > 0 {
		r.filled = r.filled || end == r.end
		return false
	}
	if f.rows == 0 || r.end-end >= backfill*minuteSec {
		return false
	}
	if end == r.end {
		r.empty++
	}
	return true
}
