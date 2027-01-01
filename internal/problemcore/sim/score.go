package sim

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

// Kök düşüşleri iki ayrı önekle yazılır: §7.2 isabet (≥ %90) ile yanlış kökü
// (≤ %5) ayrı sayar, kalanı "belirsiz"dir.
const (
	FailRootWrong   = "yanlış kök"
	FailRootUnclear = "kök belirsiz"
)

// Katalog koşusunda adım bütçesi (§7.2: p99 ≤ 200 ms; burada en büyük adım).
const stepBudget = 200 * time.Millisecond

// Score — sonucu sc.Expect ile karşılaştırır. DetectMin ve CloseMin en kötü
// arızanın süresidir; −1 = tespit edilmedi / kapanmadı. Onaysız koşuda çağıran
// Expect yerine ExpectDenied'ı koyar.
func Score(sc Scenario, offsetSec int, o Outcome) Report {
	e := sc.Expect
	r := Report{ID: sc.ID, Variant: sc.Variant, Name: sc.Name, OffsetSec: offsetSec}
	fail := func(format string, a ...any) { r.Fails = append(r.Fails, fmt.Sprintf(format, a...)) }

	var ps, briefs []problemcore.Problem
	for _, p := range o.Problems {
		switch {
		case p.Status == "closed" && p.OpenNs == 0: // açılmadan biten ağır arıza
			briefs = append(briefs, p)
		case p.Status == "open" || p.Status == "closed":
			ps = append(ps, p)
		}
	}
	if e.Brief >= 0 && len(briefs) != e.Brief {
		fail("kısa kayıt: beklenen %d, bulunan %d", e.Brief, len(briefs))
	}
	for _, p := range briefs {
		if e.Brief > 0 && p.Root.Entity != e.BriefRoot {
			fail("kısa kaydın kökü: beklenen %s, bulunan %q", e.BriefRoot, p.Root.Entity)
		}
	}
	if e.Problems >= 0 && len(ps) != e.Problems {
		fail("Problem sayısı: beklenen %d, bulunan %d", e.Problems, len(ps))
	}
	if e.ClosedAs != "" && !slices.Contains(o.Closings, e.ClosedAs) {
		fail("kapanış nedeni: beklenen %q, bulunan %q", e.ClosedAs, o.Closings)
	}
	if e.MaxNotify {
		if o.Notifications > e.Notifications {
			fail("bildirim: en çok %d, bulunan %d", e.Notifications, o.Notifications)
		}
	} else if o.Notifications != e.Notifications {
		fail("bildirim: beklenen %d, bulunan %d", e.Notifications, o.Notifications)
	}
	if o.Dropped > 0 {
		fail("tavan aşıldı: %d olay düştü", o.Dropped)
	}
	if o.StepMax > stepBudget {
		fail("adım %s sürdü, bütçe %s", o.StepMax, stepBudget)
	}
	if e.Problems != 0 && len(ps) > 0 {
		scoreRoots(e, ps, fail)
		if e.Priority != "" {
			if got := topPriority(ps); got != e.Priority {
				fail("öncelik: beklenen %s, bulunan %q", e.Priority, got)
			}
		}
		if note := noteOf(sc.ID, sc.Variant); note != nil {
			if msg := note(o.Problems, ps); msg != "" {
				fail("%s", msg)
			}
		}
	}
	if e.Problems > 0 {
		scoreTime("tespit", o.DetectMin, e.DetectMaxMin, fail)
		scoreTime("kapanış", o.CloseMin, e.CloseMaxMin, fail)
	}
	r.Pass = len(r.Fails) == 0
	return r
}

func scoreTime(what string, got, limit int, fail func(string, ...any)) {
	switch {
	case limit == 0:
	case got < 0:
		fail("%s: olmadı (sınır %d dk)", what, limit)
	case got > limit:
		fail("%s: %d dk, sınır %d dk", what, got, limit)
	}
}

func scoreRoots(e Expect, ps []problemcore.Problem, fail func(string, ...any)) {
	if e.RootConfidence != "" {
		for _, p := range ps {
			if p.Root.Confidence != e.RootConfidence {
				fail("kök güveni: beklenen %s, bulunan %q (%s)", e.RootConfidence, p.Root.Confidence, p.Root.Entity)
			}
		}
	}
	if e.Root == "" {
		return
	}
	want := strings.Split(e.Root, "|")
	single := len(want) == 1
	var rest []problemcore.Problem
	for _, p := range ps {
		if i := slices.Index(want, p.Root.Entity); i < 0 {
			rest = append(rest, p)
		} else if !single {
			want = slices.Delete(want, i, i+1)
		}
	}
	for _, p := range rest {
		if i := slices.Index(want, "*"); i >= 0 {
			want = slices.Delete(want, i, i+1)
			continue
		}
		kind := FailRootWrong
		if p.Root.Entity == "" || p.Root.Confidence == "unclear" {
			kind = FailRootUnclear
		}
		fail("%s: beklenen %s, bulunan %q", kind, e.Root, p.Root.Entity)
	}
}

func topPriority(ps []problemcore.Problem) string {
	top := ps[0].Priority
	for _, p := range ps {
		if p.Priority != "" && (top == "" || p.Priority < top) {
			top = p.Priority
		}
	}
	return top
}

// noteOf — §7.1 tablosunun sayı ve kök dışındaki notları. all = birleşen ve
// geçici olanlar dahil, ps = yalnız sayılanlar.
func noteOf(id int, variant string) func(all, ps []problemcore.Problem) string {
	some := func(msg string, ok func(problemcore.Problem) bool) func(all, ps []problemcore.Problem) string {
		return func(_, ps []problemcore.Problem) string {
			if slices.ContainsFunc(ps, ok) {
				return ""
			}
			return msg
		}
	}
	title := func(s string) func(all, ps []problemcore.Problem) string {
		return some("başlıkta "+s+" yok", func(p problemcore.Problem) bool { return strings.Contains(p.Title, s) })
	}
	cause := func(s string) func(all, ps []problemcore.Problem) string {
		return some("kök gerekçesinde ya da başlıkta "+s+" yok", func(p problemcore.Problem) bool {
			return strings.Contains(strings.ToLower(p.Root.Reason+" "+p.Title), s)
		})
	}
	switch fmt.Sprint(id, variant) {
	case fmt.Sprint(1, ""):
		return title(route(3))
	case fmt.Sprint(6, ""), fmt.Sprint(7, ""):
		return cause("sürüm")
	case fmt.Sprint(14, ""):
		return title(clusterB)
	case fmt.Sprint(16, ""):
		return cause("gc")
	case fmt.Sprint(18, "b"):
		return some("ağ geçidi hiçbir Problemde etkilenen değil", func(p problemcore.Problem) bool {
			return slices.Contains(p.Affected, "svc:gecit")
		})
	case fmt.Sprint(21, ""):
		return func(all, _ []problemcore.Problem) string {
			if slices.ContainsFunc(all, func(p problemcore.Problem) bool { return p.Status == "merged" && p.MergedInto != "" }) {
				return ""
			}
			return "birleşen Problem yok"
		}
	case fmt.Sprint(23, ""):
		return some("sık tekrar işareti yok", func(p problemcore.Problem) bool { return p.Frequent })
	case fmt.Sprint(24, ""):
		return some("bakımda işareti yok", func(p problemcore.Problem) bool { return p.Maint })
	case fmt.Sprint(40, ""):
		return some("ilgili bağı yok", func(p problemcore.Problem) bool { return len(p.Related) > 0 })
	}
	return nil
}
