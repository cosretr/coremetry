package api

// now_page.go — GET /api/now?w=1h|8h|12h|24h ("Şu an" sayfası).
//
// Tek cevapta: şu an bozuk servisler (açık P1 Problem'ler + önceki eş-boy
// pencereye göre kötüleşen ya da trafiği kesilen servisler), ne zamandır bozuk
// oldukları, o sırada yayınlananlar ve ilk kez görülen hatalar.
//
// Yeni ölçüm yok: kıyas /shift'in kıyasıdır (GetCorrelatedChangesMVTop +
// shiftChangeGroups), P1 listesi Problems sayfasının önbellek girdisidir
// (rozetle aynı yol, computeInboxCountFor). Okumalar: service_summary_5m iki
// kez, exception grupları bir kez, yayın listesi bir kez. Ham span taranmaz.
//
// Okunamayan parça `partial`da adıyla döner: sayfa "bozuk servis yok" cümlesini
// yalnız iki kaynak da okunduysa yazar. Sınıflandırma now_rows.go'da, saf.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/rollout"
)

func (s *Server) registerNowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/now", s.getNow)
}

func init() {
	registerRoutesExtra("now", (*Server).registerNowRoutes)
}

const (
	nowTTL           = 60 * time.Second
	nowChangePool    = 500 // sorgunun kendi LIMIT'i; tavan sınıflamadan SONRA
	nowServiceCap    = 100 // zaman çizgisi okunan servis
	nowErrorCap      = 10
	nowReleaseCap    = 10
	nowMaxPoints     = 48
	nowReleaseLead   = 30 * time.Minute // yayın bu kadar önceyse satıra yazılır
	nowDefaultWindow = "1h"
)

var nowWindows = map[string]time.Duration{
	"1h":  time.Hour,
	"8h":  8 * time.Hour,
	"12h": 12 * time.Hour,
	"24h": 24 * time.Hour,
}

// nowWindow — SAF: rung çözümü; bilinmeyen / boş → 1 saat. Serbest pencere yok
// (değer önbellek anahtarına girer).
func nowWindow(raw string) (string, time.Duration) {
	if d, ok := nowWindows[raw]; ok {
		return raw, d
	}
	return nowDefaultWindow, nowWindows[nowDefaultWindow]
}

// nowKey — SAF: cevabı değiştiren her girdi anahtarda.
func nowKey(rung string, releases bool, src string) string {
	return fmt.Sprintf("now:v1:w=%s:ro=%t:src=%s", rung, releases, src)
}

// NowPage — GET /api/now cevabı. Zamanlar unix ns.
type NowPage struct {
	Window  string `json:"window"`
	FromNs  int64  `json:"fromNs"`
	ToNs    int64  `json:"toNs"`
	SlotSec int64  `json:"slotSec"`
	// Rows — şu an bozuk olanlar, önem sırasında; Total tavandan önceki sayı.
	Rows  []NowRow `json:"rows"`
	Total int      `json:"total"`
	// Recovered — pencerede bozulup düzelenler; TrafficUp — yalnız trafiği artanlar.
	Recovered   []NowRow     `json:"recovered"`
	TrafficUp   []NowTraffic `json:"trafficUp"`
	Errors      []NowError   `json:"errors"`
	ErrorsTotal int          `json:"errorsTotal"`
	// ReleasesOn false: yayın takibi kapalı; sayfa bölümü çizmez.
	ReleasesOn    bool         `json:"releasesOn"`
	Releases      []NowRelease `json:"releases"`
	ReleasesTotal int          `json:"releasesTotal"`
	// Partial — okunamayan parçalar: problems | changes | points | errors | releases.
	Partial []string `json:"partial"`
}

// nowInputs — okunan ham parçalar (buildNowPage'in girdisi).
type nowInputs struct {
	window     string
	from, to   time.Time
	problems   []InboxItem
	changes    []chstore.ChangedService
	errors     []chstore.ExceptionGroup
	releases   []chstore.RolloutRow
	releasesOn bool
	teams      map[string]string
	partial    []string
}

func (s *Server) getNow(w http.ResponseWriter, r *http.Request) {
	s.notePageVisit(r, "now")
	rung, dur := nowWindow(r.URL.Query().Get("w"))
	releasesOn := s.rolloutCfg != nil && s.rolloutCfg.Resolved().Enabled
	src := s.rolloutSource()
	s.serveCached(w, r, nowKey(rung, releasesOn, src), nowTTL, func(ctx context.Context) (any, error) {
		return s.loadNow(ctx, rung, dur, releasesOn, src)
	})
}

func (s *Server) loadNow(ctx context.Context, rung string, dur time.Duration, releasesOn bool, src string) (*NowPage, error) {
	to := time.Now()
	in := nowInputs{window: rung, from: to.Add(-dur).Truncate(sparklineBucket), to: to, releasesOn: releasesOn}
	var problemsErr, changesErr, errorsErr, releasesErr error
	var g errgroup.Group // her parça kendi hatasını taşır; biri düşünce öbürleri sürer
	g.Go(func() error {
		in.problems, problemsErr = s.nowProblems(ctx)
		return nil
	})
	g.Go(func() error {
		sec := int(dur.Seconds())
		in.changes, changesErr = s.store.GetCorrelatedChangesMVTop(ctx, to.Add(-dur), sec, sec, nowChangePool)
		return nil
	})
	g.Go(func() error {
		in.errors, errorsErr = s.store.ListExceptionGroups(ctx, chstore.ExceptionGroupFilter{
			ActiveFromNs: in.from.UnixNano(), ActiveToNs: to.UnixNano(),
			Sort: "first_seen", Dir: "desc", Limit: 200,
		})
		return nil
	})
	g.Go(func() error {
		if releasesOn {
			in.releases, releasesErr = s.nowReleases(ctx, src, in.from.Add(-nowReleaseLead), to)
		}
		return nil
	})
	g.Go(func() error {
		// Ekip adı yalnız süzgeç için: okunamazsa sayfa süzgeçsiz çalışır.
		if md, err := s.store.ListServiceMetadata(ctx); err == nil {
			in.teams = nowTeams(md)
		}
		return nil
	})
	_ = g.Wait()
	// İkisi de okunamadıysa sayfanın söyleyecek sözü yok: hata, önbelleğe yazılmaz.
	if problemsErr != nil && changesErr != nil {
		return nil, errors.Join(problemsErr, changesErr)
	}
	for _, p := range []struct {
		name string
		err  error
	}{{"problems", problemsErr}, {"changes", changesErr}, {"errors", errorsErr}, {"releases", releasesErr}} {
		if p.err != nil {
			log.Printf("[now] %s: %v", p.name, p.err)
			in.partial = append(in.partial, p.name)
		}
	}

	points := map[string][]sparkPoint{}
	if names := nowServices(in.problems, in.changes, nowServiceCap); len(names) > 0 {
		slot := sparklineSlotWidth(in.from, in.to, nowMaxPoints)
		rows, err := s.store.GetServiceSummarySlots(ctx, names, in.from, in.to, slot)
		if err != nil {
			log.Printf("[now] points: %v", err)
			in.partial = append(in.partial, "points")
		} else {
			points = sparklineSlots(rows, in.from, in.to, nowMaxPoints)
		}
	}
	return buildNowPage(in, points), nil
}

// nowProblems — açık P1 Problem'ler, Problems sayfasının ve rozetin önbellek
// girdisinden: üç yüzey aynı kümeyi gösterir ve ek hesap yapılmaz.
func (s *Server) nowProblems(ctx context.Context) ([]InboxItem, error) {
	key, build := s.inboxView(inboxBadgeQuery(""))
	// Sayfa ısıtıcısının bağlamı bu iç okumaya taşınmaz: liste kendi TTL'iyle yaşar.
	body, _, err := s.cachedJSON(withPageWarm(ctx, nil), key, inboxListTTL, false, build)
	if err != nil {
		return nil, err
	}
	var view struct {
		Items []InboxItem `json:"items"`
	}
	if err := json.Unmarshal(body, &view); err != nil {
		return nil, err
	}
	out := view.Items[:0]
	for _, it := range view.Items {
		if it.Priority == "P1" && it.Kind == "problem" {
			out = append(out, it)
		}
	}
	return out, nil
}

// nowReleases — /rollouts listesinin okuması: aynı kaynak, aynı platform
// namespace dışlaması, iş yükü → servis bağı entity modelinden.
func (s *Server) nowReleases(ctx context.Context, src string, from, to time.Time) ([]chstore.RolloutRow, error) {
	f := chstore.RolloutFilter{ExcludeNamespaces: rollout.EffectiveNamespaceExclude(s.rolloutExcludeNamespaces(), "")}
	f.Sort, f.Dir = chstore.NormalizeRolloutSort("", "")
	rd := rolloutReaderOf(s)
	list := rd.RolloutList
	if src == rollout.SourceV2 {
		list = rd.RolloutV2List
	}
	rows, err := list(ctx, f, from, to, rolloutListLimitMax)
	if err != nil {
		return nil, err
	}
	s.attachRolloutServices(ctx, rows)
	return rows, nil
}

// nowTeams — SAF: servis → ekip (sahip, yoksa SRE).
func nowTeams(md map[string]chstore.ServiceMetadata) map[string]string {
	out := make(map[string]string, len(md))
	for name, m := range md {
		if t := m.OwnerTeam; t != "" {
			out[name] = t
		} else if m.SRETeam != "" {
			out[name] = m.SRETeam
		}
	}
	return out
}

// nowNewErrors — SAF: ilk kez bu pencerede görülen hata grupları, çok olan önce.
func nowNewErrors(groups []chstore.ExceptionGroup, fromNs int64) []NowError {
	out := []NowError{}
	for _, g := range groups {
		if g.FirstSeen >= fromNs {
			out = append(out, NowError{Fingerprint: g.Fingerprint, Type: g.Type, Service: g.Service,
				FirstSeen: g.FirstSeen, LastSeen: g.LastSeen, Occurrences: g.Occurrences})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Occurrences > out[j].Occurrences })
	return out
}

// nowWarmReqs — sayfanın varsayılan görünümü (pages/now/nowWindow.ts NOW_DEFAULT).
// Yalnız sayfa son 24 saatte açıldıysa koşar (hosts_warm.go kuralı).
func nowWarmReqs(_, _ time.Time, _ string) []pageWarmReq {
	return []pageWarmReq{{Route: "GET /api/now", Query: url.Values{"w": {nowDefaultWindow}}, Handle: (*Server).getNow}}
}
