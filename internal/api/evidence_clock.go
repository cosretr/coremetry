package api

// evidence_clock.go — kanıt metnindeki saatler. Geçmişte duran bir pencerede
// "12dk önce" pencere sonuna göreydi: okuyan (model de) onu şimdiye göre
// anlıyor ve yanlış saat söylüyordu. Kanıt artık saati kendisi yazar.

import (
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// evidenceClockTR — SAF: unix ns → "01.01 21:42" (okuyanın diliminde).
func evidenceClockTR(ns int64, loc *time.Location) string {
	if ns <= 0 {
		return "saat bilinmiyor"
	}
	if loc == nil {
		loc = time.UTC
	}
	return time.Unix(0, ns).In(loc).Format("02.01 15:04")
}

// agoClockTR — SAF: "N önce"nin yanına yerel mutlak gün ve saat (", 01.01 21:42").
// Göreli süreden günü model hesaplıyor, dünkü olayı bugün sanıyordu. loc nil
// (v2 dışı) → "".
func agoClockTR(ns int64, loc *time.Location) string {
	if loc == nil || ns <= 0 {
		return ""
	}
	return ", " + evidenceClockTR(ns, loc)
}

// pastWindowSlack — pencere sonu şimdiden bu kadar gerideyse pencere geçmiştedir.
const pastWindowSlack = 2 * time.Minute

// setEvidenceWindow — SAF: geçmiş pencerede kanıt kartına saatleri yazar; kart
// "son 1 sa" ve "Şimdi" diyordu. Okuyanın dilimi bilinmiyorsa dokunmaz.
func setEvidenceWindow(card map[string]any, from, to, now time.Time, loc *time.Location) {
	if loc != nil && now.Sub(to) > pastWindowSlack {
		card["window"] = slowWindowTR(from, to, now, loc)
	}
}

// shiftWindowLineTR — SAF: özetin ilk satırı; geçmiş pencerede "son X" denmez.
func shiftWindowLineTR(from, to time.Time, rangeS int64, loc *time.Location, scope string, now time.Time) string {
	if loc == nil {
		loc = time.UTC
	}
	kind := "son " + fmtAgoTR(rangeS)
	if now.Sub(to) > pastWindowSlack {
		kind = "geçmiş " + fmtAgoTR(rangeS)
	}
	return fmt.Sprintf("Vardiya penceresi: %s (%s → %s %s), kapsam: %s.\n",
		kind, evidenceClockTR(from.UnixNano(), loc), evidenceClockTR(to.UnixNano(), loc), loc.String(), scope)
}

// pastSnapshotTR — SAF: servis özetinin başlığı; v2'de geçmiş pencerede
// "son 60 dakika" yerine saatler yazılır.
func pastSnapshotTR(snap string, v2 bool, from, to, now time.Time, loc *time.Location) string {
	title, rest, ok := strings.Cut(snap, "\n")
	i := strings.LastIndex(title, " (son ")
	if !v2 || !ok || i < 0 || now.Sub(to) <= pastWindowSlack {
		return snap
	}
	return title[:i] + " (" + slowWindowTR(from, to, now, loc) + ")\n" + rest
}

// problemStartNotesTR — SAF: problem satırına başlangıç saati; sorulan
// pencere bittikten sonra açılan problem öyle yazılır.
func problemStartNotesTR(probs []chstore.Problem, asOf time.Time, loc *time.Location) map[string]string {
	out := make(map[string]string, len(probs))
	for _, p := range probs {
		if p.StartedAt <= 0 {
			continue
		}
		n := "başladı " + evidenceClockTR(p.StartedAt, loc)
		if !asOf.IsZero() && p.StartedAt > asOf.UnixNano() {
			n += " (sorulan pencereden SONRA açıldı, o saatlerde yoktu)"
		}
		out[p.ID] = n
	}
	return out
}
