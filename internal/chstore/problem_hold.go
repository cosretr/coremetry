package chstore

// problem_hold.go — ölçülemeyen açık Problem'in bekletilmesi (operatör kararı,
// 2027-01-01). Kaynağı OKUNAMAYAN (hata, zaman aşımı, kısmi cevap) ya da Kafka
// istemci kuralında verisi kesilen satır düzelmiş sayılmaz: son geçerli ölçümden
// en çok ProblemHoldMax sonrasına dek açık kalır, sonra BU gerekçeyle kapanır.
//
// Not açıklamanın ÖNEKİDİR ve son geçerli ölçümün anını taşır (bilinmiyorsa
// okunamadığının ilk görüldüğü anı). Yaş updated_at'ten
// okunamaz (notun kendisi, üstlenme ve AI özeti de onu tazeler); satırda duran
// damga lider değişiminden ve yeniden başlatmadan etkilenmez, yeni kolon istemez.
// Ölçüm gelince not StripProblemHold ile, kapanışta MarkResolved ile düşer.
// Hiçbir yazım bildirim göndermez.

import (
	"strings"
	"time"
)

// ProblemHoldMax — son geçerli ölçümden sonra açık kalınabilecek en uzun süre
// (ML serisinin veri-yok tutmasıyla aynı: internal/ml noDataHoldMax).
const ProblemHoldMax = 3 * time.Hour

// HoldReason — satırın neden ölçülemediği; notta ve kapanışta okunur.
type HoldReason string

const (
	HoldUnread HoldReason = "ölçüm okunamıyor" // kaynak hata / zaman aşımı / kısmi cevap verdi
	HoldNoData HoldReason = "ölçüm gelmiyor"   // okuma başarılı, veri yok
)

const (
	holdKnown  = "son geçerli ölçüm " // + an
	holdSince  = " saatinden beri"    // an + ; son ölçümün anı bilinmiyor
	holdEnd    = ") · "
	holdLayout = "2006-01-02 15:04 -07:00"
)

// holdNote — nottaki bekletme. known: at son geçerli ölçümün anıdır; değilse
// okunamadığı ilk görülen an.
type holdNote struct {
	reason HoldReason
	at     time.Time
	known  bool
}

func (h holdNote) String() string {
	at := h.at.Format(holdLayout)
	if h.known {
		return string(h.reason) + " (" + holdKnown + at + ")"
	}
	return string(h.reason) + " (" + at + holdSince + ")"
}

// parseProblemHold — SAF: nottaki bekletme ve notsuz açıklama.
func parseProblemHold(desc string) (h holdNote, rest string, ok bool) {
	for _, r := range []HoldReason{HoldUnread, HoldNoData} {
		tail, has := strings.CutPrefix(desc, string(r)+" (")
		if !has {
			continue
		}
		stamp, body, has := strings.Cut(tail, holdEnd)
		if !has {
			continue
		}
		stamp, known := strings.CutPrefix(stamp, holdKnown)
		if !known {
			if stamp, has = strings.CutSuffix(stamp, holdSince); !has {
				continue
			}
		}
		if at, err := time.Parse(holdLayout, stamp); err == nil {
			return holdNote{r, at, known}, body, true
		}
	}
	return holdNote{}, desc, false
}

// ProblemHeld — SAF: satır şu an ölçülemiyor notu taşıyor mu.
func ProblemHeld(desc string) bool {
	_, _, ok := parseProblemHold(desc)
	return ok
}

// StripProblemHold — SAF: notsuz açıklama (not yoksa aynen).
func StripProblemHold(desc string) string {
	_, rest, _ := parseProblemHold(desc)
	return rest
}

// problemHoldContext — SAF: Problem standardının bağlam satırı ("ölçüm okunamıyor
// (son geçerli ölçüm …)") ve İngilizce anahtarı; not yoksa nil.
func problemHoldContext(desc string) (string, *StdMsg) {
	h, _, ok := parseProblemHold(desc)
	if !ok {
		return "", nil
	}
	key := "ctx.heldUnread"
	if h.reason == HoldNoData {
		key = "ctx.heldNoData"
	}
	if !h.known {
		key += "Since"
	}
	return h.String(), stdM(key, "at", h.at.Format(holdLayout))
}

// StepProblemHold — SAF: ölçülemeyen açık satırın bu turdaki hali. Nottaki damga
// varsa süre ondan, yoksa lastMeasured'dan sayılır. lastMeasured sıfırsa son
// ölçümün anı bilinmiyordur: süre şimdiden sayılır ve not bunu böyle söyler.
// expired: süre doldu, dönen satır gerekçesiyle KAPALIDIR.
func StepProblemHold(p Problem, reason HoldReason, lastMeasured, now time.Time) (out Problem, expired bool) {
	h, rest, held := parseProblemHold(p.Description)
	if !held {
		h = holdNote{at: lastMeasured, known: !lastMeasured.IsZero()}
	}
	if !h.known && !held || h.at.After(now) {
		h.at, h.known = now, false
	}
	if now.Sub(h.at) >= ProblemHoldMax {
		MarkResolved(&p, now.UnixNano())
		p.Description = rest + holdExpiredPrefix + holdExpiredReason(reason)
		return p, true
	}
	h.reason, h.at = reason, h.at.In(SeasonalLocation(""))
	p.Description = h.String() + " · " + rest
	return p, false
}

const holdExpiredPrefix = " · auto-resolved: "

// ClosedUnmeasured — SAF: satır düzeldiği için değil, ölçülemediği için mi kapandı.
// Bildirim böyle kapanışa "ÇÖZÜLDÜ" demez (operatör kararı, 2027-01-01).
func ClosedUnmeasured(p Problem) bool {
	return p.Status == "resolved" && (engineClosedUnmeasured(p) || strings.Contains(p.Description, holdExpiredPrefix+holdExpiredReason(HoldUnread)) ||
		strings.Contains(p.Description, holdExpiredPrefix+holdExpiredReason(HoldNoData)))
}

// holdExpiredReason — kapanış gerekçesi: düzelme değil.
func holdExpiredReason(reason HoldReason) string {
	if reason == HoldNoData {
		return "3 saattir ölçüm gelmiyor, düzeldiği doğrulanmadı"
	}
	return "ölçüm 3 saattir okunamıyor, düzeldiği doğrulanmadı"
}
