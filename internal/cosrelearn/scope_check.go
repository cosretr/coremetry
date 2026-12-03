package cosrelearn

// scope_check.go — v0.10.2537 (chat-improvement audit dilim 12a, operatör
// kararı 5: evidence varsayılanı shadow). Kapsam kararının (api/
// chat_scope_decision.go) TUR başına sayacı:
//
//	eval=<n> out=<m>
//
// eval  kararın koştuğu çağrı (kapsam taşıyan araç + servis argümanı;
//       kapsamsız kullanıcı, trace takibi ve off'ta karar koşmaz → satır yok)
// out   kapsam dışı bulunan çağrı (shadow: açık olsaydı reddedilirdi;
//       on: reddedildi). out ≤ eval.
//
// Neden loop_stop künyesinde değil: künye 512 B'ta kırpılır ve en uzun
// künyede (skill kipi, dolu listeler) yalnız ~5 B pay kalıyor; iki sayaç
// sel listesini kırpardı. Ayrı sistem sinyali (cosre_signals; yeni tablo /
// kolon yok), tur başına en çok bir satır, eval=0 ise hiç. Pay =
// Σout / Σeval; okuyucu /api/ai/loop-health → /ai "Döngü sağlığı".
// Çağrı başına scope_would_refuse satırı (ayrıntı tool + servis) aynen
// yazılmaya devam eder. Ağırlık yok: gece puanına ve etikete girmez.

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// SigScopeCheck — tur başına kapsam kararı sayacı (sistem sinyali).
const SigScopeCheck = "scope_check"

// ScopeCheckDetail — SAF: sayaçlar → ayrıntı; eval ≤ 0 ise "" (yazılmaz).
func ScopeCheckDetail(eval, out int) string {
	if eval <= 0 {
		return ""
	}
	return "eval=" + strconv.Itoa(eval) + " out=" + strconv.Itoa(min(max(out, 0), eval))
}

// ParseScopeCheckDetail — SAF: ayrıntı → sayaçlar; bozuk satır ok=false.
func ParseScopeCheckDetail(d string) (eval, out int, ok bool) {
	var hasEval bool
	for _, f := range strings.Fields(d) {
		k, v, cut := strings.Cut(f, "=")
		if !cut {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			continue
		}
		switch k {
		case "eval":
			eval, hasEval = n, true
		case "out":
			out = n
		}
	}
	if !hasEval || eval == 0 {
		return 0, 0, false
	}
	return eval, min(out, eval), true
}

// ScopeCheckDay — UTC gün başına kararın koştuğu / kapsam dışı çağrı.
type ScopeCheckDay struct {
	Day  string `json:"day"` // YYYY-MM-DD
	Eval int    `json:"eval"`
	Out  int    `json:"out"`
}

// ScopeCheckHealth — penceredeki scope_check satırlarının özeti.
type ScopeCheckHealth struct {
	Turns int             `json:"turns"`
	Eval  int             `json:"eval"`
	Out   int             `json:"out"`
	Daily []ScopeCheckDay `json:"daily"`
}

// AggregateScopeChecks — SAF: satırlar → özet (gün sırası artan).
func AggregateScopeChecks(recs []LoopStopRecord) ScopeCheckHealth {
	h := ScopeCheckHealth{Daily: []ScopeCheckDay{}}
	days := map[string]*ScopeCheckDay{}
	for _, r := range recs {
		eval, out, ok := ParseScopeCheckDetail(r.Detail)
		if !ok {
			continue
		}
		h.Turns++
		h.Eval += eval
		h.Out += out
		if r.At.IsZero() {
			continue
		}
		k := r.At.UTC().Format(time.DateOnly)
		d := days[k]
		if d == nil {
			d = &ScopeCheckDay{Day: k}
			days[k] = d
		}
		d.Eval += eval
		d.Out += out
	}
	for _, d := range days {
		h.Daily = append(h.Daily, *d)
	}
	sort.Slice(h.Daily, func(i, j int) bool { return h.Daily[i].Day < h.Daily[j].Day })
	return h
}
