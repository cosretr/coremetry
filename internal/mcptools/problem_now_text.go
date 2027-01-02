package mcptools

// problem_now_text.go — Problem'in kayıttaki değeri ile şu anki ölçümünün
// sohbetteki yazımı. İkisi yan yana ve ayrı adla gelir; ölçülmeyen "ölçülmedi"
// der. Kural adındaki süre ("over 10 min") Problem'in süresi sanılıyordu.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// ProblemNotMeasuredTR — şu anki ölçümü olmayan satır.
const ProblemNotMeasuredTR = "şu an ölçülmedi"

// ProblemRuleSpanNoteTR — kural metnindeki süre ne demek.
const ProblemRuleSpanNoteTR = "Kural metnindeki süre (5 dk, 10 min) kuralın ölçüm penceresidir, Problem'in süresi DEĞİLDİR; süre başlangıç saatinden okunur."

func problemMeasureTR(v float64, unit string) string {
	if unit == "%" {
		return fmt.Sprintf("%%%.2f", v)
	}
	return fmt.Sprintf("%.2f%s", v, unit)
}

// ProblemNowTR — SAF: "şu an %7.80 (10:05 – 10:15, eşiğin altında)".
func ProblemNowTR(p chstore.Problem, n chstore.ProblemNow, measured bool, stamp func(time.Time) string) string {
	if !measured {
		return ProblemNotMeasuredTR
	}
	span := stamp(n.From) + " – " + stamp(n.To)
	if !n.HasData {
		return "şu an bu servisten veri gelmiyor (" + span + "), düzeldi denemez"
	}
	_, thr, unit := chstore.ProblemDisplay(p)
	side := "eşiğin üstünde"
	if n.Value < thr {
		side = "eşiğin altında"
	} else if n.Value == thr {
		side = "eşikte"
	}
	src := ""
	if strings.Contains(p.Description, "kaynak: VictoriaMetrics") { // aynı ölçü, başka kaynak
		src = "; bu sayı span'lerden, kayıttaki VictoriaMetrics'ten"
	}
	return "şu an " + problemMeasureTR(n.Value, unit) + " (" + span + ", " + side + src + ")"
}

func problemISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04Z") }

// problemAgeTR — SAF: "3 sa 20 dk", "2 gün 4 sa".
func problemAgeTR(d time.Duration) string {
	m := int(max(d, 0) / time.Minute)
	switch {
	case m >= 24*60:
		return fmt.Sprintf("%d gün %d sa", m/(24*60), m/60%24)
	case m >= 60:
		return fmt.Sprintf("%d sa %d dk", m/60, m%60)
	}
	return fmt.Sprintf("%d dk", m)
}

// problemChatNote — SAF: sohbete giden Problem nesnesinin ek alanları.
func problemChatNote(p chstore.Problem, n chstore.ProblemNow, measured bool, now time.Time) map[string]any {
	v, thr, unit := chstore.ProblemDisplay(p)
	out := map[string]any{"recorded_value": "kayıttaki değer " + problemMeasureTR(v, unit) + " / eşik " + problemMeasureTR(thr, unit)}
	if p.StartedAt > 0 {
		st := time.Unix(0, p.StartedAt)
		out["started"] = problemISO(st)
		if p.Status != "resolved" {
			out["open_for"] = problemAgeTR(now.Sub(st))
		}
	}
	if p.Status != "resolved" {
		out["current_value"] = ProblemNowTR(p, n, measured, problemISO)
	}
	return out
}

const problemChatValueNote = "value alanı Problem KAYDINDAKİ ölçümdür; şimdiki durum yalnız current_value alanındadır. current_value \"ölçülmedi\" diyorsa \"hâlâ sürüyor\" ya da \"düzeldi\" deme, ölçülmediğini söyle. " + ProblemRuleSpanNoteTR

// problemNowFor — şu anki ölçümler, kısa süre tavanıyla.
func problemNowFor(ctx context.Context, d Deps, probs []chstore.Problem, now time.Time, live bool) map[string]chstore.ProblemNow {
	if d.Store == nil || !live {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return d.Store.ProblemNowValues(ctx, probs, now)
}

// problemChatRows — SAF: liste satırları ek alanlarla; satırın kendi alanları aynen.
func problemChatRows(rows []chstore.Problem, vals map[string]chstore.ProblemNow, now time.Time) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		m := map[string]any{}
		b, err := json.Marshal(p)
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber() // ns damgaları float64'te bozulur
		if err != nil || dec.Decode(&m) != nil {
			m = problemView(p)
		}
		n, ok := vals[p.ID]
		for k, v := range problemChatNote(p, n, ok, now) {
			m[k] = v
		}
		out = append(out, m)
	}
	return out
}

// problemShortTR — SAF: kısa satır: servis, kural, başlangıç, ne kadardır açık.
func problemShortTR(p chstore.Problem, now time.Time) string {
	name := strings.TrimSpace(p.RuleName)
	if name == "" {
		name = p.Metric
	}
	out := p.Service + ": " + name + " kuralı"
	if p.StartedAt > 0 {
		st := time.Unix(0, p.StartedAt)
		out += " (başladı " + problemISO(st) + ", " + problemAgeTR(now.Sub(st)) + " açık)"
	}
	return out
}
