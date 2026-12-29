package sim

import "time"

// Yük eğrisi: gün içi (gece 0,25 — mesai 1), hafta sonu 0,5, resmî tatil 0,35.
// Senaryoların "N istek/dk" sayısı hafta içi 09:00–17:30 düzlüğündeki değerdir.

var simZone = time.FixedZone("UTC+3", 3*3600)

var dayKnots = [...]struct {
	min int64
	v   float64
}{{0, .25}, {360, .25}, {540, 1}, {1050, 1}, {1200, .7}, {1380, .35}, {1440, .25}}

const (
	weekendFactor = 0.5
	holidayFactor = 0.35
	batchHump     = 3 // batch profilinin olağan 02:00–04:00 tepesi
)

// isHoliday — tarihi sabit resmî tatiller.
func isHoliday(day int64) bool {
	t := time.Unix(day*86400, 0).UTC()
	switch t.Month()*100 + time.Month(t.Day()) {
	case 101, 423, 501, 519, 715, 830, 1029:
		return true
	}
	return false
}

// curveAt — yerel dakika (Unix gününün dakikası, UTC+3) → yük çarpanı.
func curveAt(local int64, profile string, holiday func(day int64) bool) float64 {
	day, m := local/1440, local%1440
	if profile == ProfileBatch {
		if m >= 120 && m < 240 {
			return batchHump
		}
		return 1
	}
	v := dayKnots[0].v
	for i := 1; i < len(dayKnots); i++ {
		a, b := dayKnots[i-1], dayKnots[i]
		if m < b.min {
			v = a.v + (b.v-a.v)*float64(m-a.min)/float64(b.min-a.min)
			break
		}
	}
	switch wd := (day + 4) % 7; { // 1970-01-01 perşembe; 0 = pazar
	case holiday(day):
		return v * holidayFactor
	case wd == 0 || wd == 6:
		return v * weekendFactor
	}
	return v
}
