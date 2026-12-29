package api

// windows_events.go — önemli Windows olayları, anlamıyla (servis sayfasının
// Metrics sekmesi ve sunucu sayfası; docs/frontend/mockups/windows-servis-metrikleri.html).
//
//	GET /api/hosts/events?host=&host=&pool=&service=&from=&to=&limit=
//
// Neden /api/hosts/logs değil: o uç satırı olduğu gibi verir. Burada kayıt
// çözülür (internal/winevents), 1000 / 1026 kanıt varsa havuzuna bağlanır ve
// birden çok sunucu tek zaman sırasında gelir. Ana log deposuna DÜŞMEZ: olay
// orada aranmaz, durum açıkça söylenir (`status`).
//
//	off       Sunucu logları anahtarı kapalı; sorgu atılmaz
//	no_table  anahtar açık, server_logs kurulu değil ya da hazır değil
//	none      okundu, bu aralıkta seçili olay yok (`neverSeen`: hiç satır yollamamış sunucular)
//	ok        olay var
//	degraded  okunamadı; "olay yok" DEĞİL
//
// Rol kapısı yok (salt okunur drill-down). `belongs` yalnız havuz adı servisle
// ya da istenen havuzla eşleşince true: arayüzün iisServiceOf kuralı
// (winevents.Serves), ad benzerliği değil.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/winevents"
)

func init() { registerRoutesExtra("windows-events", (*Server).registerWindowsEventRoutes) }

func (s *Server) registerWindowsEventRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts/events", s.getWindowsEvents)
}

const (
	windowsEventsTTL      = 15 * time.Second
	windowsEventsHosts    = 5
	windowsEventsPools    = 20
	windowsEventsDefault  = 100
	windowsEventsMaxLimit = 500
	windowsEventsText     = 8000 // olay başına rune; tamamı /api/hosts/logs'ta
)

// WindowsEvent — bir olay. Pool boş = olayın havuzu yok ya da bilinmiyor.
type WindowsEvent struct {
	Time          int64  `json:"time"` // ns
	Host          string `json:"host"`
	Kind          string `json:"kind"`
	Reason        string `json:"reason,omitempty"`
	Provider      string `json:"provider"`
	EventID       int    `json:"eventId"`
	Pool          string `json:"pool,omitempty"`
	PID           int    `json:"pid,omitempty"`
	App           string `json:"app,omitempty"`
	Module        string `json:"module,omitempty"`
	WinService    string `json:"winService,omitempty"`
	ExceptionType string `json:"exceptionType,omitempty"`
	ExceptionCode string `json:"exceptionCode,omitempty"`
	Text          string `json:"text"`
	TextCut       bool   `json:"textCut,omitempty"`
	Belongs       bool   `json:"belongs"`
}

// WindowsEvents — uç yanıtı. Truncated: daha eski olaylar listede yok.
// CompleteFrom: bu andan önceki olaylar tabloda olmayabilir.
type WindowsEvents struct {
	Status       string         `json:"status"`
	Events       []WindowsEvent `json:"events"`
	Truncated    bool           `json:"truncated,omitempty"`
	CompleteFrom *time.Time     `json:"completeFrom,omitempty"`
	NeverSeen    []string       `json:"neverSeen,omitempty"`
}

// windowsEventsReader — store dikişi (testler sahte geçirir).
type windowsEventsReader interface {
	ServerEvents(ctx context.Context, q chstore.ServerEventQuery) ([]chstore.ServerEventRow, error)
	ServerLogsHostFirst(ctx context.Context, host string, from, to time.Time) (time.Time, bool, error)
}

var windowsEventsReaderOf = func(s *Server) windowsEventsReader {
	if s.store == nil {
		return nil
	}
	return s.store
}

type windowsEventsQuery struct {
	hosts, pools []string // sıralı, tekil
	service      string
	from, to     time.Time
	limit        int
}

// belongs — SAF.
func (q windowsEventsQuery) belongs(pool string) bool {
	return winevents.Serves(pool, q.service) || slices.ContainsFunc(q.pools, func(p string) bool { return pool != "" && strings.EqualFold(p, pool) })
}

// windowsEventsKey — SAF: cevabı değiştiren BÜTÜN girdiler; adlar uzunluk
// önekli, "a,b" ile "a"+"b" aynı anahtara düşmez.
func windowsEventsKey(q windowsEventsQuery, from, to string, st chstore.ServerLogsState) string {
	names := func(vs []string) string {
		var b strings.Builder
		for _, v := range vs {
			fmt.Fprintf(&b, "%d.%s,", len(v), v)
		}
		return b.String()
	}
	return fmt.Sprintf("windows-events:h=%s:p=%s:svc=%d.%s:lim=%d:from=%s:to=%s:on=%t:since=%d:ret=%s:ready=%t:unconf=%d",
		names(q.hosts), names(q.pools), len(q.service), q.service, q.limit, from, to,
		st.Settings.Enabled, st.Settings.EnabledSince.Unix(), st.Retention, st.TableReady, st.UnconfirmedAt.Unix())
}

func trimmedSet(in []string) []string {
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (s *Server) getWindowsEvents(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q := windowsEventsQuery{hosts: trimmedSet(v["host"]), pools: trimmedSet(v["pool"]), service: strings.TrimSpace(v.Get("service"))}
	if n := len(q.hosts); n == 0 || n > windowsEventsHosts {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("host is required, at most %d", windowsEventsHosts))
		return
	}
	if len(q.pools) > windowsEventsPools {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("at most %d pools", windowsEventsPools))
		return
	}
	if q.limit, _ = strconv.Atoi(v.Get("limit")); q.limit <= 0 {
		q.limit = windowsEventsDefault
	}
	q.limit = min(q.limit, windowsEventsMaxLimit)
	var f logstore.Filter
	f.From, f.To = parseFromTo(r, time.Hour)
	if !f.To.After(f.From) {
		writeJSONError(w, http.StatusBadRequest, "to must be after from")
		return
	}
	keyFrom, keyTo := snapLogsWindow(&f, v.Get("from"), v.Get("to"), windowsEventsTTL)
	q.from, q.to = f.From, f.To

	st, rd := chstore.CurrentServerLogs(), windowsEventsReaderOf(s)
	s.serveCached(w, r, windowsEventsKey(q, keyFrom, keyTo, st), windowsEventsTTL, func(ctx context.Context) (any, error) {
		return readWindowsEvents(ctx, rd, q, st, time.Now())
	})
}

func readWindowsEvents(ctx context.Context, rd windowsEventsReader, q windowsEventsQuery, st chstore.ServerLogsState, now time.Time) (*WindowsEvents, error) {
	out := &WindowsEvents{Status: "off", Events: []WindowsEvent{}}
	if !st.Settings.Enabled || rd == nil {
		return out, nil
	}
	if out.Status = "no_table"; !st.TableReady {
		return out, nil
	}
	// Host sayfasındaki kapsam kuralı, sunucunun ilk satırı hariç: sağlıklı
	// sunucunun hiç olayı olmaması olağandır.
	if c := hostLogsCompleteFrom(st, time.Time{}, now); c.Sub(q.from) > hostLogsCoverSlack {
		out.CompleteFrom = &c
	}
	horizon := now.Add(-st.Retention)
	from := q.from
	if from.Before(horizon) {
		from = horizon
	}
	var rows []chstore.ServerEventRow
	if q.to.After(from) {
		providers, ids := winevents.Selection()
		var err error
		rows, err = rd.ServerEvents(ctx, chstore.ServerEventQuery{Hosts: q.hosts, Providers: providers, IDs: ids, From: from, To: q.to})
		switch {
		case errors.Is(err, context.Canceled):
			return nil, err
		case chstore.IsServerLogsTableMissing(err):
			return out, nil
		case err != nil:
			log.Printf("[windows-events] okunamadı (hosts=%q): %v", q.hosts, err)
			out.Status = "degraded"
			return out, nil
		}
	}
	out.Events, out.Truncated = windowsEventsOf(rows, q)
	if out.Status = "ok"; len(out.Events) > 0 {
		return out, nil
	}
	out.Status = "none"
	for _, h := range q.hosts {
		if _, ever, err := rd.ServerLogsHostFirst(ctx, h, horizon, now); err != nil {
			log.Printf("[windows-events] ilk satır okunamadı (host=%q): %v", h, err)
		} else if !ever {
			out.NeverSeen = append(out.NeverSeen, h)
		}
	}
	return out, nil
}

// windowsEventsOf — SAF: çöz, bağla, kes. Sınır aşılınca önce başka sitelerin
// en eski olayları düşer; sıra yeniden eskiye.
func windowsEventsOf(rows []chstore.ServerEventRow, q windowsEventsQuery) (out []WindowsEvent, cut bool) {
	evs := make([]winevents.Event, 0, len(rows))
	for _, r := range rows {
		if e, ok := winevents.Parse(r.Body); ok {
			e.Time, e.Host, e.Server = r.Time, r.Host, r.Service
			evs = append(evs, e)
		}
	}
	winevents.Link(evs, append(slices.Clone(q.pools), q.service)...)
	out = make([]WindowsEvent, 0, len(evs))
	for _, e := range evs {
		text, textCut := e.Text, false
		if r := []rune(text); len(r) > windowsEventsText {
			text, textCut = string(r[:windowsEventsText]), true
		}
		out = append(out, WindowsEvent{
			Time: e.Time.UnixNano(), Host: e.Host, Kind: string(e.Kind), Reason: e.Reason, Provider: e.Provider, EventID: e.ID,
			Pool: e.Pool, PID: e.PID, App: e.App, Module: e.Module, WinService: e.Service,
			ExceptionType: e.ExceptionType, ExceptionCode: e.ExceptionCode,
			Text: text, TextCut: textCut, Belongs: q.belongs(e.Pool),
		})
	}
	newest := func(a, b WindowsEvent) int { return cmp.Compare(b.Time, a.Time) }
	if len(out) > q.limit {
		slices.SortStableFunc(out, func(a, b WindowsEvent) int {
			if a.Belongs != b.Belongs {
				if a.Belongs {
					return -1
				}
				return 1
			}
			return newest(a, b)
		})
		out, cut = out[:q.limit], true
	}
	slices.SortStableFunc(out, newest)
	return out, cut || len(rows) >= chstore.ServerEventsMaxLimit
}
