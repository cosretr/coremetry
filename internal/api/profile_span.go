package api

// profile_span.go — span panelindeki "Top methods" (api.go'dan taşındı).
//
//	GET /api/profiles/by-span/hotspots?service=&start=&end=&host=&spanId=&traceId=&top=
//
// Örnekler span kimliği taşıyorsa (otel-profiling-java uzantısı) yalnız o
// span'in örnekleri toplanır. Uzantı varsayılanda yalnız giriş span'ini
// işaretler: alt span'de isteğin tamamına (trace) inilir. İkisi de yoksa
// eskisi gibi pencereye çakışan bütün örnekler. Hangisi olduğu `match`te.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/profileconv"
)

func init() { registerRoutesExtra("profile-span", (*Server).registerProfileSpanRoutes) }

func (s *Server) registerProfileSpanRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/profiles/by-span/hotspots", s.profileHotspotsForSpan)
}

type spanHotspotsResult struct {
	Match          string                        `json:"match"` // span | trace | window
	ProfilesUsed   int                           `json:"profilesUsed"`
	ProfilesFailed int                           `json:"profilesFailed"`
	TotalSamples   int64                         `json:"totalSamples"`
	Hotspots       []profileconv.MethodHotspot   `json:"hotspots"`
	Breakdown      profileconv.CategoryBreakdown `json:"breakdown"`
}

// profileHotspotsForSpan — 30 sn önbellek; span penceresi değişmez.
func (s *Server) profileHotspotsForSpan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	startNs, _ := strconv.ParseInt(q.Get("start"), 10, 64)
	endNs, _ := strconv.ParseInt(q.Get("end"), 10, 64)
	service, spanID, traceID, hosts := q.Get("service"), q.Get("spanId"), q.Get("traceId"), q["host"]
	top := parseInt(q.Get("top"), 10)
	if service == "" || startNs == 0 || endNs == 0 {
		http.Error(w, "service, start, end query params required", http.StatusBadRequest)
		return
	}
	key := fmt.Sprintf("profile-hotspots-byspan:v3:%q:%d:%d:%d:%q:%q:%q", service, startNs, endNs, top, hosts, spanID, traceID)
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		return spanHotspots(func(fn func(chstore.ProfilePayload) error) error {
			return s.store.IterateProfilesForSpan(ctx, service, time.Unix(0, startNs), time.Unix(0, endNs), hosts, fn)
		}, spanID, traceID, top)
	})
}

// spanHotspots — profilleri tek tek okur, en dar eşleşmenin ağacını döner.
func spanHotspots(iterate func(func(chstore.ProfilePayload) error) error, spanID, traceID string, top int) (*spanHotspotsResult, error) {
	type level struct {
		match string
		flame *chstore.FlameNode
		used  int
	}
	levels := []*level{{match: "span"}, {match: "trace"}, {match: "window"}}
	for _, l := range levels {
		l.flame = &chstore.FlameNode{Name: "root"}
	}
	failed := 0
	err := iterate(func(p chstore.ProfilePayload) error {
		f, err := profileconv.BuildSpanFlames(p.Bytes, spanID, traceID)
		if err != nil {
			failed++
			return nil
		}
		for i, src := range []*chstore.FlameNode{f.Span, f.Trace, f.Window} {
			if src.Value > 0 || levels[i].match == "window" {
				profileconv.MergeFlame(levels[i].flame, src)
				levels[i].used++
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	pick := levels[2]
	for _, l := range levels {
		if l.flame.Value > 0 {
			pick = l
			break
		}
	}
	hotspots := profileconv.FlameToHotspots(pick.flame)
	sort.Slice(hotspots, func(i, j int) bool { return hotspots[i].Self > hotspots[j].Self })
	if len(hotspots) > top {
		hotspots = hotspots[:top]
	}
	return &spanHotspotsResult{Match: pick.match, ProfilesUsed: pick.used, ProfilesFailed: failed, TotalSamples: pick.flame.Value,
		Hotspots: hotspots, Breakdown: profileconv.FlameCategoryBreakdown(pick.flame)}, nil
}
