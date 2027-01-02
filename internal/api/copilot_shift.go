package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// guidedShiftProblemRows — vardiya bloğundaki problem satırı tavanı.
// Gösterim kararı: sayaçlar (açıldı/çözüldü/hâlâ açık) her zaman TÜM
// pencereyi anlatır, kesilen yalnız satır listesidir.
const guidedShiftProblemRows = 12

// renderShiftProblemsTR — SAF: pencere olayları → vardiya özetinin
// PROBLEMLER bloğu. Metin bayt-bayt v0.9.416'nın hâli; tek ekleme, okuma
// 500 satır tavanına dayandığında düşen alt-sınır uyarısı (eski hâl
// sayaçları kesin gibi gösteriyordu).
//
// clock nil → v1 ve vardiya sayfası: to'ya göre "N önce" (eski metin).
// Dolu → v2 sohbeti: saatin kendisi.
func renderShiftProblemsTR(data mcptools.ProblemWindowData, to time.Time, clock *time.Location) string {
	var b strings.Builder
	counts := "\nPROBLEMLER: %d açıldı, %d çözüldü, %d hâlâ açık.\n"
	if clock != nil {
		counts = "\nPROBLEMLER: %d açıldı, %d çözüldü; açılanlardan %d tanesi şu an açık.\n"
	}
	fmt.Fprintf(&b, counts, data.Opened, data.Resolved, data.StillOpen)
	if data.StoreCapped {
		fmt.Fprintf(&b, "(okuma %d satır tavanına dayandı — sayılar ALT SINIR)\n", data.StoreRowLimit)
	}
	if len(data.Rows) > 0 {
		if data.Truncated {
			fmt.Fprintf(&b, "(en yeni %d satır gösteriliyor, toplam %d)\n", len(data.Rows), data.Total)
		}
		for _, p := range data.Rows {
			state := p.Status
			if p.ResolvedAtNs > 0 {
				state = "çözüldü " + shiftTimeTR(p.ResolvedAtNs, to, clock)
			}
			fmt.Fprintf(&b, "- [%s/%s] %s · %s · %s (açılış: %s)\n",
				p.Priority, p.Severity, p.Service, shiftRuleTR(p.RuleName, clock), state,
				shiftTimeTR(p.StartedAtNs, to, clock))
		}
	}
	return b.String()
}

// shiftHandoverMax — devirde tek tek anlatılan en çok açık problem.
const shiftHandoverMax = 3

// shiftHandoverTR — SAF: açık problemlerin devir sırası ve kalanların sayısı.
// Model açık sekiz problemi tek tek, öncelik sırasını kendi kurarak yazıyordu.
func shiftHandoverTR(open []mcptools.ProblemWindowRow, to time.Time, clock *time.Location) string {
	if len(open) == 0 {
		return ""
	}
	n := min(len(open), shiftHandoverMax)
	var b strings.Builder
	b.WriteString("\nDEVİR SIRASI (sunucu sıraladı: öncelik, sonra yenilik; yalnız bunlar tek tek anlatılır):\n")
	for i, p := range open[:n] {
		ack := ""
		if p.Status == "acknowledged" {
			ack = " · üstlenildi"
		}
		fmt.Fprintf(&b, "%d. [%s] %s · %s%s (açılış: %s)\n", i+1, firstNonEmpty(p.Priority, "öncelik okunamadı"), p.Service, shiftRuleTR(p.RuleName, clock), ack, shiftTimeTR(p.StartedAtNs, to, clock))
	}
	if rest := open[n:]; len(rest) > 0 {
		var order []string
		cnt := map[string]int{}
		for _, p := range rest {
			k := firstNonEmpty(p.Priority, "önceliği okunamayan")
			if cnt[k] == 0 {
				order = append(order, k)
			}
			cnt[k]++
		}
		parts := make([]string, 0, len(order))
		for _, k := range order {
			parts = append(parts, fmt.Sprintf("%d %s", cnt[k], k))
		}
		fmt.Fprintf(&b, "Kalan açık: %d (%s).\n", len(rest), strings.Join(parts, ", "))
	}
	return b.String()
}

// shiftRuleTR — SAF: v2'de kural adındaki süre Problem süresi sanılmasın.
func shiftRuleTR(name string, clock *time.Location) string {
	if clock == nil || name == "" {
		return name
	}
	return "kural: " + problemRuleNameTR(name)
}

// shiftTimeTR — SAF: satırdaki an (renderShiftProblemsTR'nin clock kuralı).
func shiftTimeTR(ns int64, to time.Time, clock *time.Location) string {
	if clock != nil {
		return evidenceClockTR(ns, clock)
	}
	return fmtAgoTR((to.UnixNano()-ns)/1e9) + " önce"
}

// copilot_shift.go — vardiya özeti bundle'ı (v0.9.416, CoSRE fikir #2).
// "Dün gece neler oldu?" tek cevapta: pencere içinde açılan/çözülen
// problemler + anomali olayları + deploy'lar + yeni P1-aday exception
// grupları. Tüm okumalar bounded state/MV okumaları — spans taraması YOK.
// Servisli soru ("checkout'ta dün gece ne oldu") tüm blokları o servise
// daraltır.
// loc (v0.10.758) — pencere saatleri operatörün diliminde (sohbet tz > sunucu varsayılanı).
func (s *Server) guidedShiftSummaryBundle(ctx context.Context, emit func(string, any), service string, from, to time.Time, rangeS int64, loc *time.Location) (string, string, error) {
	if loc == nil {
		loc = time.UTC
	}
	var b strings.Builder
	scope := "tüm servisler"
	if service != "" {
		scope = service + " servisi"
	}
	var clock *time.Location // yeni yazım yalnız v2 sohbetinde
	if cosreV2Marked(ctx) {
		clock = loc
	}
	if clock != nil {
		b.WriteString(shiftWindowLineTR(from, to, rangeS, loc, scope, time.Now()))
	} else {
		fmt.Fprintf(&b, "Vardiya penceresi: son %s (%s → %s %s), kapsam: %s.\n",
			fmtAgoTR(rangeS), from.In(loc).Format("15:04"), to.In(loc).Format("15:04"), loc.String(), scope)
	}

	// ── Problemler: pencerede açılan + çözülen (v0.9.394 pencere sorgusu) ─
	//
	// v0.9.1147 (AI Faz 3.4) — okuma + zenginleştirme + sınıflama ortak
	// katmanda (mcptools.ReadProblemWindowEvents); list_problem_window_events
	// tool'u AYNI şekli döndürüyor. Zincir orada sabit: pencere okuması →
	// deploy ÖNCE, öncelik SONRA (v0.9.553) → yapısal veri.
	nProb := emitGuidedStep(emit, "problem_window_events", "")
	pw, perr := mcptools.ReadProblemWindowEvents(ctx, s.mcpDeps(), service, from, to, guidedShiftProblemRows)
	if perr != nil {
		emitGuidedStepResult(emit, nProb, "problem_window_events", "", perr)
		return "", "", perr
	}
	probBlk := renderShiftProblemsTR(pw, to, clock)
	probBlk += shiftHandoverTR(pw.Open, to, clock)
	emitGuidedStepResult(emit, nProb, "problem_window_events", probBlk, nil)
	b.WriteString(probBlk)

	// ── Anomali olayları (v0.9.394 FromNs/ToNs penceresi) ────────────────
	nAnom := emitGuidedStep(emit, "anomaly_window_events", "")
	var svcFilter []string
	if service != "" {
		svcFilter = []string{service}
	}
	evs, aerr := s.store.ListAnomalyFeedStrict(ctx, chstore.ListAnomalyEventsFilter{ // v0.10.2081 — ML olayları da
		FromNs: from.UnixNano(), ToNs: to.UnixNano(), Limit: 50, Services: svcFilter,
	})
	atAnom := b.Len()
	if aerr == nil {
		if len(evs) == 0 {
			b.WriteString("\nANOMALİLER: pencerede anomali olayı yok.\n")
		} else {
			sort.SliceStable(evs, func(i, j int) bool { return evs[i].PeakRatio > evs[j].PeakRatio })
			fmt.Fprintf(&b, "\nANOMALİLER: %d olay (tepe orana göre ilk 8):\n", len(evs))
			for i, e := range evs {
				if i >= 8 {
					break
				}
				fmt.Fprintf(&b, "- %s · %s · tepe %.1fx baseline · %s", e.Service, e.Pattern, e.PeakRatio, e.Status)
				if clock != nil {
					b.WriteString(" · başlangıç " + evidenceClockTR(e.StartedAt, clock))
				}
				b.WriteString("\n")
			}
		}
	}

	emitGuidedStepResult(emit, nAnom, "anomaly_window_events", guidedStepSegment(&b, atAnom), aerr)

	// ── Deploy'lar ───────────────────────────────────────────────────────
	nDep := emitGuidedStep(emit, "recent_deploys", "")
	atDep := b.Len()
	deps, derr := s.store.GetDeploysInWindow(ctx, from, to, 100) // pencereli: sürüm pencerede DOĞMUŞ olmalı
	if derr == nil {
		inWin := make([]chstore.RecentDeployEntry, 0, 10)
		for _, d := range deps {
			if d.FirstSeenNs >= from.UnixNano() && d.FirstSeenNs <= to.UnixNano() &&
				(service == "" || d.Service == service) {
				inWin = append(inWin, d)
			}
		}
		if len(inWin) == 0 {
			b.WriteString("\nDEPLOY'LAR: pencerede deploy yok.\n")
		} else {
			if len(inWin) > 10 {
				inWin = inWin[:10]
			}
			fmt.Fprintf(&b, "\nDEPLOY'LAR (%d):\n", len(inWin))
			for _, d := range inWin {
				fmt.Fprintf(&b, "- %s → %s (%s)\n", d.Service, d.Version, shiftTimeTR(d.FirstSeenNs, to, clock))
			}
		}
	}

	// ── Pencerede DOĞAN exception grupları ───────────────────────────────
	// ListExceptionGroups'ta first_seen penceresi yok — state=new + yoğunluk
	// ön-süzgeciyle bounded liste çekilir, pencere Go'da uygulanır ve kesme
	// İFŞA edilir.
	emitGuidedStepResult(emit, nDep, "recent_deploys", guidedStepSegment(&b, atDep), derr)

	nEx := emitGuidedStep(emit, "new_exception_groups", "")
	atEx := b.Len()
	groups, gerr := s.store.ListExceptionGroups(ctx, chstore.ExceptionGroupFilter{
		State: chstore.ExStateNew, Limit: 100, MinOccurrences: 50,
	})
	if gerr == nil {
		born := make([]chstore.ExceptionGroup, 0, 8)
		for _, g := range groups {
			if g.FirstSeen >= from.UnixNano() && g.FirstSeen <= to.UnixNano() && (service == "" || g.Service == service) {
				born = append(born, g)
			}
		}
		if len(born) == 0 {
			b.WriteString("\nYENİ EXCEPTION GRUPLARI: pencerede (≥50 occurrence) yeni grup yok.\n")
		} else {
			sort.SliceStable(born, func(i, j int) bool { return born[i].Occurrences > born[j].Occurrences })
			if len(born) > 8 {
				fmt.Fprintf(&b, "\nYENİ EXCEPTION GRUPLARI (%d, en yoğun 8):\n", len(born))
				born = born[:8]
			} else {
				fmt.Fprintf(&b, "\nYENİ EXCEPTION GRUPLARI (%d):\n", len(born))
			}
			for _, g := range born {
				fmt.Fprintf(&b, "- %s · %s · %d occurrence (ilk: %s)\n",
					g.Service, g.Type, g.Occurrences, shiftTimeTR(g.FirstSeen, to, clock))
			}
		}
	}

	emitGuidedStepResult(emit, nEx, "new_exception_groups", guidedStepSegment(&b, atEx), gerr)

	src := fmt.Sprintf("problem pencere olayları + anomali olayları + deploy'lar + yeni exception grupları (%s, %s)",
		fmtAgoTR(rangeS), scope)
	return b.String(), src, nil
}
