package problemcore

import "time"

const (
	freqMin24h  = 3 // önceki 24 saatte bölüm
	freqMinDays = 4 // 7 günde ayrı gün
	freqMag     = 2.0
	freqMinOpen = 30 * minuteNs
)

// Signature — sık tekrar imzası: kök varlık ve sınıf. Yük yönü ayrı ölçü
// taşımadığı için sınıfın içindedir.
func Signature(p *Problem) string {
	return p.Root.Entity + "|" + string(rune('0'+p.Class))
}

// frequentWindow — kuralı sağlayan penceredeki bölümler; sağlanmıyorsa boş.
func frequentWindow(hist []Episode, startNs int64) []Episode {
	var day, week []Episode
	days := map[int64]bool{}
	for _, h := range hist {
		if h.EndNs == 0 || h.StartNs >= startNs || h.StartNs < startNs-7*historyNs {
			continue
		}
		week = append(week, h)
		days[h.StartNs/historyNs] = true
		if h.StartNs >= startNs-historyNs {
			day = append(day, h)
		}
	}
	switch {
	case len(day) >= freqMin24h:
		return day
	case len(days) >= freqMinDays:
		return week
	}
	return nil
}

// IsFrequent — önceki 24 saatte ≥ 3 bölüm ya da 7 günde ≥ 4 ayrı gün.
func IsFrequent(hist []Episode, startNs int64) bool { return len(frequentWindow(hist, startNs)) > 0 }

// ShouldNotify — bu tikte bildirim gitsin mi.
//
// hist aynı imzanın (Signature) bölümleridir. EndNs = 0 olan bölüm SÜREN
// bölümdür ve sayıma girmez: Magnitude'u Problemin güncel büyüklüğü,
// Priority'si son bildirilen önceliktir (hiç bildirilmediyse boş). Kapanmış
// bölümün süresi arızanın süresidir (Problem.EndNs − StartNs; kapanış
// beklemesi dahil değil).
//
// Bildirilmiş Problemde yalnız P1'e yükseliş yeniden bildirilir.
func ShouldNotify(p *Problem, hist []Episode, now time.Time) (send bool, reason string) {
	if p.Status != "open" {
		return false, "açık değil"
	}
	if p.Maint {
		return false, "bakımda"
	}
	var cur Episode
	for _, h := range hist {
		if h.EndNs == 0 {
			cur = h
		}
	}
	if p.Notified || p.PreNotified {
		if p.Priority == "P1" && cur.Priority != "" && cur.Priority != "P1" {
			return true, "öncelik arttı"
		}
		return false, "bildirildi"
	}
	win := frequentWindow(hist, p.StartNs)
	if len(win) == 0 {
		return true, "yeni Problem"
	}
	prio, mag, longest := 0, 0.0, int64(0)
	for _, h := range win {
		prio = max(prio, prioRank(h.Priority))
		mag = max(mag, h.Magnitude)
		longest = max(longest, h.EndNs-h.StartNs)
	}
	open := now.UnixNano() - p.StartNs
	switch {
	case prio > 0 && prioRank(p.Priority) > prio:
		return true, "sık tekrar; öncelik arttı"
	case mag > 0 && cur.Magnitude >= freqMag*mag:
		return true, "sık tekrar; büyüklük en az 2 kat"
	case open >= freqMinOpen && open > 2*longest:
		return true, "sık tekrar; bu kez çok daha uzun sürüyor"
	}
	return false, "sık tekrar"
}
