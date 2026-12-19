package mcptools

// service_healthcheck_slo.go — 2026-12-19 (servis sağlığı audit'i S7, operatör
// kararı D3 a): MUTLAK gecikme hükmü yalnız servisin gecikme SLO'su varsa.
// RED satırı gecikmeyi yalnız önceki eş pencereye göre puanlar (healthverdict
// p99 kapıları); archive-service gibi kronik yavaş bir serviste (p95 6 sn)
// sağlık kontrolü "İyi" derken CoSRE "normal değil" diyordu (audit B8). Sabit
// taban (ör. p95 ≥ 3 sn) gürültü riski yüzünden seçilmedi: eşik operatörün
// tanımladığı SLO'dan okunur.
//
//	SLO var    → SLO başına bir satır (en çok hcSLOMax): karşılanıyor = Sağlıklı,
//	             ihlalde = Dikkat (30 günlük kayan pencere; "şimdi" değil),
//	             olay yok = Ölçülemedi (yanlış tanım ipucu).
//	SLO yok    → satır yok, "uygulanmadı" dipnotu; RED satırı "SLO yok —
//	             gecikme yalnız önceki pencereye göre" der.
//
// Maliyet: SLO listesi + SLO başına bir ComputeSLOStatus (gecikme SLI'si
// spanmetrics_1m ön-toplamından; /api/slos'un her yüklemede yaptığı okuma).

import (
	"context"
	"fmt"
	"github.com/cilcenk/coremetry/internal/healthverdict"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// HCCheckLatencySLO — gecikme SLO'su kontrolü (S7).
const HCCheckLatencySLO = "latency_slo"

const (
	hcSLOMax = 3
	hcSLOCap = 4 * time.Second
	// hcNoSLONote — SLO yokken RED satırına eklenen not (D3 a).
	hcNoSLONote = "SLO yok: gecikme yalnız önceki pencereye göre"
)

// hcSLOState — bir gecikme SLO'su + canlı durumu (Status nil = okunamadı).
type hcSLOState struct {
	SLO    chstore.SLO
	Status *chstore.SLOStatus
	Err    error
}

// hcLatencySLOReader — Store'dan servisin gecikme SLO'ları (en çok hcSLOMax).
func hcLatencySLOReader(st *chstore.Store) func(ctx context.Context, service string) ([]hcSLOState, error) {
	return func(ctx context.Context, service string) ([]hcSLOState, error) {
		all, err := st.ListSLOs(ctx)
		if err != nil {
			return nil, err
		}
		var out []hcSLOState
		for _, o := range hcPickLatencySLOs(all, service) {
			s, serr := st.ComputeSLOStatus(ctx, o)
			out = append(out, hcSLOState{SLO: o, Status: s, Err: serr})
		}
		return out, nil
	}
}

// hcPickLatencySLOs — SAF: servisin gecikme SLO'ları, tanım sırasıyla, tavanlı.
func hcPickLatencySLOs(all []chstore.SLO, service string) []chstore.SLO {
	var out []chstore.SLO
	for _, o := range all {
		if o.Service == service && o.SLIType == chstore.SLITypeLatency {
			out = append(out, o)
			if len(out) >= hcSLOMax {
				break
			}
		}
	}
	return out
}

// hcClassifyLatencySLO — SAF: kontrol 1b (S7). SLO yoksa tek "uygulanmaz" satırı.
func hcClassifyLatencySLO(service string, slos []hcSLOState, err error) []HealthcheckRow {
	if err != nil {
		return []HealthcheckRow{hcUnknownRow(service, HCCheckLatencySLO, "", hcErrSeen(err))}
	}
	if len(slos) == 0 {
		row := hcBase(service, HCCheckLatencySLO, "")
		row.State, row.Seen = hcStateNA, hcNoSLONote
		return []HealthcheckRow{row}
	}
	rows := make([]HealthcheckRow, 0, len(slos))
	for _, x := range slos {
		o := x.SLO
		row := hcBase(service, HCCheckLatencySLO, o.Name)
		def := fmt.Sprintf("≤ %.0f ms, hedef %%%s, %d gün", o.ThresholdMs, healthverdict.DecTR(o.Target*100, 2), o.WindowDays)
		st := x.Status
		switch {
		case x.Err != nil || st == nil:
			e := x.Err
			if e == nil {
				e = fmt.Errorf("durum okunamadı")
			}
			row.State, row.Seen = HCUnknown, "SLO ("+def+"): "+hcErrSeen(e)
		case st.NoData:
			row.State, row.Seen = HCUnknown, "SLO ("+def+"): pencerede olay yok — tanımı kontrol edin"
		case st.Healthy:
			row.State = HCOK
			row.Seen = fmt.Sprintf("SLO karşılanıyor: SLI %%%s (%s); bütçenin %%%.0f'i kaldı", healthverdict.DecTR(st.SLI*100, 2), def, st.BudgetRemaining*100)
		default:
			row.State = HCWarn
			row.Seen = fmt.Sprintf("SLO ihlalde: SLI %%%s (%s); bütçenin %%%.0f'i kaldı, yanma hızı %s×", healthverdict.DecTR(st.SLI*100, 2), def, st.BudgetRemaining*100, healthverdict.DecTR(st.BurnRate, 1))
			row.Short = "gecikme SLO'su ihlalde (" + o.Name + ")"
		}
		rows = append(rows, row)
	}
	return rows
}

// hcNoteNoSLO — SAF: gecikme SLO'su uygulanmadıysa RED satırı bunu söyler
// (D3 a: mutlak gecikme hükmü yok). Satırlar yerinde değişir.
func hcNoteNoSLO(rows []HealthcheckRow, notApplicable []string) {
	title := hcTitles[HCCheckLatencySLO]
	na := false
	for _, t := range notApplicable {
		if t == title {
			na = true
		}
	}
	if !na {
		return
	}
	for i := range rows {
		if rows[i].Check == HCCheckRED && rows[i].State != HCUnknown && !strings.Contains(rows[i].Seen, hcNoSLONote) {
			rows[i].Seen += "; " + hcNoSLONote
		}
	}
}
