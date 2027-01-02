package mcptools

// page_traces.go — Traces sayfasının kendi sorusu ("bu penceredeki yavaş
// trace'lerin ortak noktası ne?"). Sayfa bu listeyi zaten takımsız gösterir;
// yalnız sunucunun ön okuması bu işareti taşır, modelin araması kapsam istemeye
// devam eder.

import (
	"context"
	"sort"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type pageTracesKey struct{}

type pageTraces struct{ NotApplied []string }

// WithPageTraces — find_traces açık sayfanın süzgeciyle koşar; notApplied:
// araca taşınamayan sayfa süzgeçleri (sonuçta yazılır).
func WithPageTraces(ctx context.Context, notApplied []string) context.Context {
	return context.WithValue(ctx, pageTracesKey{}, &pageTraces{NotApplied: notApplied})
}

func pageTracesFrom(ctx context.Context) *pageTraces {
	p, _ := ctx.Value(pageTracesKey{}).(*pageTraces)
	return p
}

const pageTracesNote = "common: listelenen trace'lerin sunucu sayımı; ortak nokta sorulduysa cevap budur. count, of'un yarısından azsa ortak nokta yoktur, öyle söyle. Sürenin trace içinde nerede geçtiği burada yok; gerekiyorsa en yavaş trace için explain_trace çağır."

// traceCommon — listelenen trace'lerde en sık görülen giriş servisi ve işlem.
type traceCommon struct {
	Of       int    `json:"of"`
	Service  string `json:"entry_svc,omitempty"`
	ServiceN int    `json:"entry_svc_count,omitempty"`
	RootOp   string `json:"root_op,omitempty"`
	RootOpN  int    `json:"root_op_count,omitempty"`
	Errors   int    `json:"with_error"`
}

// traceCommonOf — SAF.
func traceCommonOf(rows []chstore.TraceRow) traceCommon {
	svc, op := map[string]int{}, map[string]int{}
	out := traceCommon{Of: len(rows)}
	for _, r := range rows {
		svc[r.ServiceName]++
		op[r.RootName]++
		if r.HasError {
			out.Errors++
		}
	}
	top := func(m map[string]int) (string, int) {
		keys := make([]string, 0, len(m))
		for k := range m {
			if k != "" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		name, n := "", 0
		for _, k := range keys {
			if m[k] > n {
				name, n = k, m[k]
			}
		}
		return name, n
	}
	out.Service, out.ServiceN = top(svc)
	out.RootOp, out.RootOpN = top(op)
	out.RootOp = truncateRunes(out.RootOp, 80)
	return out
}

// addPageTraces — SAF: sayfa okumasının ekleri.
func addPageTraces(out map[string]any, pg *pageTraces, rows []chstore.TraceRow, limit int) map[string]any {
	if pg == nil {
		return out
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out["scope"] = "the Traces page the user is looking at"
	if len(pg.NotApplied) > 0 {
		out["page_filters_not_applied"] = pg.NotApplied
	}
	if len(rows) > 1 {
		out["common"], out["note"] = traceCommonOf(rows), pageTracesNote
	}
	return out
}
