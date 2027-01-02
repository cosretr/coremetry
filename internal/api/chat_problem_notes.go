package api

// chat_problem_notes.go — v2 problem satırlarına sahibi olan takım ve monitör
// problemlerinde monitörün son sonucu. v1 satırları değişmez (nil harita).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	problemMonitorPrefix = "monitor:"
	problemMonitorMax    = 3 // okunan monitör (başına tek satır)
	problemNotesTimeout  = 2 * time.Second
)

// monitorResultTR — SAF: "son yoklama 2 dk önce: erişilemiyor (HTTP 503)".
func monitorResultTR(r chstore.MonitorResult, now time.Time, loc *time.Location) string {
	st := map[string]string{"up": "çalışıyor", "down": "erişilemiyor", "degraded": "yavaş"}[r.Status]
	if st == "" {
		st = r.Status
	}
	out := fmt.Sprintf("monitörün son yoklaması %s önce%s: %s", fmtAgoTR(max((now.UnixNano()-r.Time)/1e9, 0)), agoClockTR(r.Time, loc), st)
	var d []string
	if r.HTTPCode > 0 {
		d = append(d, fmt.Sprintf("HTTP %d", r.HTTPCode))
	}
	if r.Message != "" {
		d = append(d, clipRunes(strings.Join(strings.Fields(r.Message), " "), 100))
	}
	if len(d) > 0 {
		out += " (" + strings.Join(d, ", ") + ")"
	}
	return out
}

// problemOwnerTR — SAF: satırın sahibi ("" = katalogda yok).
func problemOwnerTR(p chstore.Problem) string {
	if p.OwnerTeam == "" {
		return ""
	}
	if p.TeamsVia != "" {
		return "takım: " + p.OwnerTeam + " (en çok çağıran " + p.TeamsVia + " üzerinden)"
	}
	return "takım: " + p.OwnerTeam
}

// problemClockNotes — v2'de satırın başlangıç saati; sorulan pencereden sonra
// açılan problem öyle yazılır. Okuma yapmaz. v2 dışında nil: kanıt metni
// (renderProblemsEvidenceTR) nil haritada eski hâlinde kalır.
func problemClockNotes(ctx context.Context, probs []chstore.Problem, asOf time.Time) map[string]string {
	if !cosreV2Marked(ctx) {
		return nil
	}
	return problemStartNotesTR(probs, asOf, viewerLocFrom(ctx))
}

// problemNotes — problem kimliği → satır eki: başlangıç saati, takım, monitörün
// son sonucu ve şu anki ölçüm (ölçülmediyse öyle yazılır). Takım ya da monitör
// okuması düşerse o ek yazılmaz. Geçmiş pencerede "şu an" okunmaz.
func (s *Server) problemNotes(ctx context.Context, probs []chstore.Problem, now time.Time) map[string]string {
	out := problemClockNotes(ctx, probs, now)
	if out == nil || s.store == nil || len(probs) == 0 {
		return out
	}
	rctx, cancel := context.WithTimeout(ctx, problemNotesTimeout)
	defer cancel()
	probs = s.store.EnrichProblemsWithTeams(rctx, append([]chstore.Problem(nil), probs...))
	var cur map[string]chstore.ProblemNow
	if time.Since(now) <= pastWindowSlack {
		cur = s.store.ProblemNowValues(rctx, probs, now)
	}
	loc := v2Loc(ctx)
	stamp := func(t time.Time) string { return stampIn(t, "15:04", chatLocOr(loc)) }
	read := 0
	for _, p := range probs {
		var parts []string
		probed := false
		if out[p.ID] != "" {
			parts = append(parts, out[p.ID])
		}
		if o := problemOwnerTR(p); o != "" {
			parts = append(parts, o)
		}
		if id, ok := strings.CutPrefix(p.RuleID, problemMonitorPrefix); ok && id != "" && read < problemMonitorMax {
			read++
			if rows, err := s.store.MonitorTimeline(rctx, id, 1); err == nil && len(rows) > 0 {
				parts, probed = append(parts, monitorResultTR(rows[0], now, loc)), true
			}
		}
		if !probed { // monitörün son yoklaması zaten şu anki ölçümdür
			n, ok := cur[p.ID]
			parts = append([]string{mcptools.ProblemNowTR(p, n, ok, stamp)}, parts...)
		}
		if len(parts) > 0 {
			out[p.ID] = strings.Join(parts, " | ")
		}
	}
	return out
}
