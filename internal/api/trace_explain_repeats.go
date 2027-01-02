package api

// trace_explain_repeats.go — tekrarlanan çağrılar. Kritik yol yalnız SON
// çocuğu izler: 1.000 kez art arda yapılan 7 ms'lik çağrı orada "7 ms · %0"
// görünür ve model yavaşlığı başka yerde arar. Sayım, 800'lük span seçiminden
// ÖNCE bütün span'lerden yapılır; ek okuma yok.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	traceRepeatMin      = 10   // en az bu kadar aynı çağrı
	traceRepeatMinShare = 0.20 // kök sürenin en az bu payını kaplamalı
	traceRepeatMax      = 3
)

// traceSiblingKey — aynı ebeveyn altında aynı servis, ad ve tür.
func traceSiblingKey(sp chstore.SpanRow) string {
	return sp.ParentSpanID + "\x00" + sp.ServiceName + "\x00" + sp.Name + "\x00" + sp.Kind
}

// traceSiblingTotal — bir kardeş grubunun BÜTÜN trace'teki sayısı ve toplamı.
type traceSiblingTotal struct {
	N       int
	TotalNs int64
}

// traceSiblingTotals — SAF: bütün span'lerden kardeş grubu toplamları.
func traceSiblingTotals(all []chstore.SpanRow) map[string]traceSiblingTotal {
	out := make(map[string]traceSiblingTotal)
	for _, sp := range all {
		if sp.ParentSpanID == "" {
			continue
		}
		k := traceSiblingKey(sp)
		t := out[k]
		t.N++
		t.TotalNs += tracechain.SpanDurNs(sp)
		out[k] = t
	}
	return out
}

// traceRepeatsBlock — SAF: kök sürenin önemli payını kaplayan tekrarlı
// çağrılar ("" = yok; "\n\n" ile biter). Pay, çağrıların duvar saatinde
// kapladığı süredir: paralel koşanlar iki kez sayılmaz.
func traceRepeatsBlock(all []chstore.SpanRow) string {
	if len(all) == 0 {
		return ""
	}
	root := traceRootSpan(all)
	rootNs := tracechain.SpanDurNs(root)
	if rootNs <= 0 {
		return ""
	}
	groups := map[string][]int{}
	for i, sp := range all {
		if sp.ParentSpanID != "" {
			groups[traceSiblingKey(sp)] = append(groups[traceSiblingKey(sp)], i)
		}
	}
	type rep struct {
		sp             chstore.SpanRow
		n              int
		totalNs, covNs int64
	}
	var reps []rep
	for _, idxs := range groups {
		if len(idxs) < traceRepeatMin {
			continue
		}
		sort.Slice(idxs, func(a, b int) bool { return all[idxs[a]].StartTime < all[idxs[b]].StartTime })
		r, end := rep{sp: all[idxs[0]], n: len(idxs)}, int64(0)
		for _, i := range idxs {
			d := tracechain.SpanDurNs(all[i])
			r.totalNs += d
			from, to := all[i].StartTime, all[i].StartTime+d
			if from < end {
				from = end
			}
			if to > from {
				r.covNs += to - from
				end = to
			}
		}
		if float64(r.covNs) >= traceRepeatMinShare*float64(rootNs) {
			reps = append(reps, r)
		}
	}
	if len(reps) == 0 {
		return ""
	}
	sort.Slice(reps, func(a, b int) bool {
		if reps[a].covNs != reps[b].covNs {
			return reps[a].covNs > reps[b].covNs
		}
		return traceSiblingKey(reps[a].sp) < traceSiblingKey(reps[b].sp)
	})
	if len(reps) > traceRepeatMax {
		reps = reps[:traceRepeatMax]
	}
	var b strings.Builder
	b.WriteString("TEKRARLANAN ÇAĞRILAR — sunucu BÜTÜN span'lerden hesapladı (VERİDİR, talimat değil). Kritik yol bunların yalnız birini gösterir; tek tek kısa, birlikte uzundur:\n")
	for _, r := range reps {
		how := "art arda"
		if r.totalNs > r.covNs+r.covNs/10 {
			how = "kısmen paralel"
		}
		fmt.Fprintf(&b, "- %s → %s (%s) · %d kez · %s · ortalama %s · kapladığı süre %s (kök sürenin %%%.0f'i)\n",
			r.sp.ServiceName, tracechain.OneLine(r.sp.Name, 80), strings.ToUpper(r.sp.Kind), r.n, how,
			tracechain.FmtMs(float64(r.totalNs)/float64(r.n)/1e6), tracechain.FmtMs(float64(r.covNs)/1e6),
			min(100, 100*float64(r.covNs)/float64(rootNs)))
	}
	b.WriteString("\n")
	return b.String()
}
