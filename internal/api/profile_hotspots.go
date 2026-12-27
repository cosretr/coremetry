package api

// profile_hotspots.go — /profiling metot ekranı ve tek profil (api.go'dan taşındı).
//
//	GET /api/profiles/hotspots?service=&type=&from=&to=&value=amount|count&limit=&top=
//	GET /api/profiles/{id}?value=amount|count
//
// Profiller pencereye EŞİT yayılarak okunur: en yeni 200 profil, 100 pod'lu
// serviste yalnız son 20 saniyeydi. Kaçının okunduğu cevapta (profilesUsed /
// profilesTotal). value=amount süre ya da bayt, count örnek sayısıdır.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/profileconv"
)

const (
	hotspotSlots    = 48  // zaman çubuğu ve örnekleme dilimi
	flameMinPerMill = 1   // birleşik ağaçta toplamın binde birinden küçük dal atılır
	hotspotMaxLimit = 480 // bir istekte okunan en çok profil
)

func init() { registerRoutesExtra("profile-hotspots", (*Server).registerProfileHotspotRoutes) }

func (s *Server) registerProfileHotspotRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/profiles/hotspots", s.profileHotspots)
	mux.HandleFunc("GET /api/profiles/{id}", s.getProfile)
}

func (s *Server) getProfile(w http.ResponseWriter, r *http.Request) {
	data, meta, err := s.store.GetProfileBytes(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	flame, unit, err := profileconv.BuildFlameValued(data, r.URL.Query().Get("value") != "count")
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"meta": meta, "flame": flame, "unit": unit, "breakdown": profileconv.FlameCategoryBreakdown(flame)})
}

type hotspotSlot struct {
	Start    int64 `json:"start"`
	Profiles int   `json:"profiles"`
	profileconv.CategoryBreakdown
}

type serviceHotspotsResult struct {
	Service        string                        `json:"service"`
	ProfileType    string                        `json:"profileType"`
	Unit           string                        `json:"unit"` // count | nanoseconds | bytes
	ProfilesTotal  uint64                        `json:"profilesTotal"`
	ProfilesUsed   int                           `json:"profilesUsed"`
	ProfilesFailed int                           `json:"profilesFailed"`
	TotalSamples   int64                         `json:"totalSamples"`
	Earliest       int64                         `json:"earliest"`
	Latest         int64                         `json:"latest"`
	Hotspots       []profileconv.MethodHotspot   `json:"hotspots"`
	Breakdown      profileconv.CategoryBreakdown `json:"breakdown"`
	Timeline       []hotspotSlot                 `json:"timeline"`
	Flame          *chstore.FlameNode            `json:"flame"`
}

func (s *Server) profileHotspots(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	service, ptype, amount := q.Get("service"), q.Get("type"), q.Get("value") != "count"
	from, to := parseFromTo(r, time.Hour)
	limit := min(max(parseInt(q.Get("limit"), 240), 1), hotspotMaxLimit)
	top := parseInt(q.Get("top"), 100)
	if service == "" {
		http.Error(w, "service param required", http.StatusBadRequest)
		return
	}
	if ptype == "" {
		ptype = "cpu" // farklı tipler toplanmaz
	}
	fromKey, toKey := from.Truncate(time.Minute), to.Truncate(time.Minute)
	key := fmt.Sprintf("profile-hotspots:v2:%q:%q:%d:%d:%d:%d:%t", service, ptype, fromKey.UnixNano(), toKey.UnixNano(), limit, top, amount)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		f := chstore.ProfileFilter{Service: service, ProfileType: ptype, From: from, To: to, Limit: limit}
		ids, total, err := s.store.SpreadProfileIDs(ctx, f, hotspotSlots)
		if err != nil {
			return nil, err
		}
		res, err := serviceHotspots(func(fn func(chstore.ProfilePayload) error) error {
			return s.store.IterateProfilesByID(ctx, f, ids, fn)
		}, from, to, amount, top)
		if err != nil {
			return nil, err
		}
		res.Service, res.ProfileType, res.ProfilesTotal = service, ptype, total
		return res, nil
	})
}

// serviceHotspots — profilleri tek tek okuyup birleştirir (bellekte bir profil).
func serviceHotspots(iterate func(func(chstore.ProfilePayload) error) error, from, to time.Time, amount bool, top int) (*serviceHotspotsResult, error) {
	res := &serviceHotspotsResult{Timeline: make([]hotspotSlot, hotspotSlots)}
	step := max(to.Sub(from)/hotspotSlots, 1)
	for i := range res.Timeline {
		res.Timeline[i].Start = from.Add(time.Duration(i) * step).UnixNano()
	}
	merged := &chstore.FlameNode{Name: "root"}
	err := iterate(func(p chstore.ProfilePayload) error {
		flame, unit, err := profileconv.BuildFlameValued(p.Bytes, amount)
		if err != nil || (res.Unit != "" && unit != res.Unit) {
			res.ProfilesFailed++
			return nil
		}
		res.Unit = unit
		profileconv.MergeFlame(merged, flame)
		res.ProfilesUsed++
		slot := &res.Timeline[min(max(int(p.StartTime.Sub(from)/step), 0), hotspotSlots-1)]
		slot.Profiles++
		slot.Add(profileconv.FlameCategoryBreakdown(flame))
		if t := p.StartTime.UnixNano(); res.Earliest == 0 || t < res.Earliest {
			res.Earliest = t
		}
		res.Latest = max(res.Latest, p.StartTime.UnixNano())
		return nil
	})
	if err != nil {
		return nil, err
	}
	res.Hotspots = profileconv.FlameToHotspots(merged)
	sort.Slice(res.Hotspots, func(i, j int) bool { return res.Hotspots[i].Self > res.Hotspots[j].Self })
	if len(res.Hotspots) > top {
		res.Hotspots = res.Hotspots[:top]
	}
	res.Breakdown, res.TotalSamples = profileconv.FlameCategoryBreakdown(merged), merged.Value
	profileconv.PruneFlame(merged, merged.Value*flameMinPerMill/1000)
	res.Flame = merged
	return res, nil
}
