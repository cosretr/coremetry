package ml

import (
	"context"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// noteAppOOM — servisin OOMKilled Problem'i açılırken / tazelenirken
// uygulamanın kendi bellek hatasını (chstore/app_oom.go) açıklamaya ekler.
// Yalnız OOMKilled varken okur. Okunamazsa açık satırdaki cümle korunur:
// öncelik bir okuma hatası yüzünden P1'den P2'ye inmez.
func (r *Recorder) noteAppOOM(ctx context.Context, svcs []svcProblemIn, open []chstore.Problem, now time.Time) {
	if !hasOOM(svcs) {
		return
	}
	evs, err := r.store.ListMLEvents(ctx, chstore.MLEventsFilter{Detector: chstore.MLDetMemberAppOOM, Since: now.Add(-chstore.AppOOMWindow), Limit: 2000, Members: true})
	if err != nil {
		log.Printf("[ml] bellek hatası olayları okunamadı: %v", err)
	}
	addAppOOMNotes(svcs, evs, err != nil, open, now)
}

func hasOOM(svcs []svcProblemIn) bool {
	for _, in := range svcs {
		if in.Metric == chstore.MLOOMMetric {
			return true
		}
	}
	return false
}

// addAppOOMNotes — SAF.
func addAppOOMNotes(svcs []svcProblemIn, evs []chstore.MLEvent, unread bool, open []chstore.Problem, now time.Time) {
	for i := range svcs {
		if svcs[i].Metric != chstore.MLOOMMetric {
			continue
		}
		note := chstore.AppOOMOwnerNote(evs, svcs[i].Service, now)
		if unread {
			for _, p := range open {
				if p.ID == MLSvcRulePrefix+svcs[i].Service {
					note = chstore.AppOOMNoteOf(p.Description)
				}
			}
		}
		svcs[i].Desc += note
	}
}
