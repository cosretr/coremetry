package api

// nl_preset.go — doğal dil sorgusunun penceresi. Model listede olmayan bir
// süre yazınca ("2h", "45m") pencere sessizce 1 saate düşüyordu: 2 saat
// isteyen 1 saati görüyordu. Artık isteneni KAPSAYAN en küçük hazır pencere
// seçilir ve bu açıklamada söylenir.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var nlPresetLadder = []struct {
	id string
	d  time.Duration
}{
	{"1m", time.Minute}, {"5m", 5 * time.Minute}, {"15m", 15 * time.Minute}, {"30m", 30 * time.Minute},
	{"1h", time.Hour}, {"3h", 3 * time.Hour}, {"6h", 6 * time.Hour}, {"12h", 12 * time.Hour},
	{"24h", 24 * time.Hour}, {"2d", 48 * time.Hour}, {"3d", 72 * time.Hour}, {"7d", 168 * time.Hour},
	{"14d", 336 * time.Hour}, {"30d", 720 * time.Hour},
}

// snapNLPreset — SAF: istenen pencere → hazır pencere + (değiştiyse) not.
func snapNLPreset(raw string) (preset, note string) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if allowedPresets[p] {
		return p, ""
	}
	if len(p) < 2 {
		return "1h", ""
	}
	n, err := strconv.Atoi(strings.TrimSpace(p[:len(p)-1]))
	unit := map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 168 * time.Hour}[p[len(p)-1]]
	if err != nil || n <= 0 || n > 1_000_000 || unit == 0 {
		return "1h", ""
	}
	want := time.Duration(n) * unit
	for _, s := range nlPresetLadder {
		if s.d == want {
			return s.id, ""
		}
		if s.d > want {
			return s.id, fmt.Sprintf("%s hazır pencere değil, onu kapsayan %s açıldı", p, s.id)
		}
	}
	return "30d", fmt.Sprintf("en uzun pencere 30d; istenen %s", p)
}
