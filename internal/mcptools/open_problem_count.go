package mcptools

import (
	"context"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// stampOpenProblems — açık Problem sayısını cevaba yazar. Okunamazsa sayı
// YAZILMAZ, open_problems_unread: true yazılır: 0 yazmak modele "açık Problem
// yok" dedirtiyordu.
func stampOpenProblems(ctx context.Context, d Deps, out map[string]any, f chstore.ProblemFilter) {
	n, err := d.Store.CountProblems(ctx, f.Ongoing())
	putOpenProblems(out, n, err)
}

// putOpenProblems — SAF.
func putOpenProblems(out map[string]any, n uint64, err error) {
	if err != nil {
		delete(out, "open_problems")
		out["open_problems_unread"] = true
		return
	}
	out["open_problems"] = n
}
