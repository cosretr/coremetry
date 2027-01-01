package evaluator

// iis_pool.go — IIS uygulama havuzu durunca ya da art arda çökünce Problem
// (operatör 2026-12-29; docs/DECISIONS.md "Önemli Windows olayları"). Olaylar
// server_logs'tan (internal/winevents), havuzun şu anki durumu VM'den okunur.
//
// Açılır:
//   - Windows havuzu kapattı (WAS 5002 / 5057 / 5059) ve havuz geri gelmedi:
//     olaydan 2 dakika sonra durum ölçümü "çalışmıyor" der, ya da 10 dakika
//     boyunca hiç ölçüm gelmez;
//   - 15 dakikada en az 3 çalışan süreç çöktü ya da yanıt vermedi
//     (WAS 5009–5012). Windows kendi kapatmasını 5 dakikada 5 çökmede yapar;
//     daha yavaş döngüyü yalnız bu kol görür.
//
// Açılmaz: tek ya da iki çökme (IIS yeni süreci açar; olay listesinde kalır),
// yenileme (5074–5080, 5117), elle durdurma (olayı yoktur), 1000 / 1026 ve
// 7031 / 7034 (Windows servisi host_service.go'nundur). Aynı sunucuda W3SVC ya
// da WAS için Problem açıkken yenisi açılmaz: neden odur.
//
// Kapanır: havuz çalışıyor VE 30 dakikadır çökme yok. Durum bilinmiyorsa açık
// kalır; bir gün boyunca hiç ölçüm gelmezse kapanır (sunucu ya da havuz kaldırılmış).
//
// MALİYET: anahtar kapalıysa sorgu yok; açıkken tik başına 30 dakikalık TEK
// okuma. VM'e yalnız olay ya da açık Problem varken, o sunucular için sorulur.
//
// BİLDİRİM YOK, host_service.go ile aynı (escalationExempt).

import (
	"context"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
	"github.com/cilcenk/coremetry/internal/winevents"
)

const (
	iisPoolSettle  = 2 * time.Minute  // duruş kararından önce beklenen
	iisPoolNoState = 10 * time.Minute // ölçüm hiç gelmiyorsa beklenen
	iisPoolLoop    = 15 * time.Minute // bu sürede…
	iisPoolLoopMin = 3                // …bu kadar süreç kaybı = art arda çöküyor
	iisPoolQuiet   = 30 * time.Minute // olay penceresi ve kapanış için sessizlik
	iisPoolRecent  = 15 * time.Minute // durum ölçümünün tazeliği
	iisPoolGone    = 24 * time.Hour

	iisPoolMaxNew    = 50
	iisPoolFleetFrom = 10
	iisPoolFleetKeep = 5
)

type iisPoolKey = [2]string // sunucu, havuz

type iisPoolStop struct {
	at     time.Time
	reason string
}

// iisPoolView — bir turun okuması.
type iisPoolView struct {
	stops map[iisPoolKey]iisPoolStop
	// crashes — son duruştan SONRA kaybedilen süreçler, her süreç bir kez.
	crashes map[iisPoolKey][]time.Time
	server  map[iisPoolKey]string // sunucunun kendi servis adı
	// state — havuzun durumu; duruş olayı varsa yalnız ondan sonraki ölçüm.
	state map[iisPoolKey]int
	// known — son bir günde ölçümü olan havuzlar (yalnız açık Problem'liler için okunur).
	known map[iisPoolKey]bool
	// blocked — W3SVC / WAS Problem'i açık sunucular.
	blocked map[string]bool
}

// foldIISPoolEvents — SAF: satırlar en yeni önce gelir, sıraya güvenilmez.
func foldIISPoolEvents(rows []chstore.ServerEventRow) iisPoolView {
	v := iisPoolView{stops: map[iisPoolKey]iisPoolStop{}, crashes: map[iisPoolKey][]time.Time{}, server: map[iisPoolKey]string{}, state: map[iisPoolKey]int{}}
	type process struct {
		k   iisPoolKey
		pid int
	}
	lost, seen := []winevents.Event{}, map[process]bool{}
	for _, r := range rows {
		e, ok := winevents.Parse(r.Body)
		if !ok || e.Pool == "" || r.Host == "" {
			continue
		}
		e.Time, e.Host = r.Time, r.Host
		k := vmetrics.IISPoolKey(e.Host, e.Pool)
		switch e.Kind {
		case winevents.PoolStopped:
			if e.Time.After(v.stops[k].at) {
				v.stops[k] = iisPoolStop{e.Time, e.Reason}
			}
		case winevents.PoolCrash, winevents.PoolUnresponsive:
			// Bir süreç kaybı birden çok olay yazabilir.
			if p := (process{k, e.PID}); e.PID == 0 || !seen[p] {
				seen[p] = true
				lost = append(lost, e)
			}
		default:
			continue
		}
		v.server[k] = r.Service
	}
	for _, e := range lost {
		k := vmetrics.IISPoolKey(e.Host, e.Pool)
		// Havuzu kapattıran son çökme, kapanışla aynı anda yazılır.
		if s, ok := v.stops[k]; !ok || e.Time.After(s.at.Add(30*time.Second)) {
			v.crashes[k] = append(v.crashes[k], e.Time)
		}
	}
	return v
}

type iisPoolVerdict int

const (
	iisPoolFine    iisPoolVerdict = iota
	iisPoolWait                   // karar için erken ya da veri yok: açık kalır, yenisi açılmaz
	iisPoolStopped                // havuz kapalı
	iisPoolLooping                // art arda çöküyor
)

// verdict — SAF. cur: bu havuzun (ya da filo satırının) açık Problem'i. n: son
// 15 dakikadaki süreç kaybı.
func (v iisPoolView) verdict(k iisPoolKey, cur *chstore.Problem, now time.Time) (what iisPoolVerdict, n int) {
	for _, at := range v.crashes[k] {
		if now.Sub(at) <= iisPoolLoop {
			n++
		}
	}
	state, sampled := v.state[k]
	up := sampled && vmetrics.IISPoolUp(state)
	early := false
	if s, ok := v.stops[k]; ok && !up {
		age := now.Sub(s.at)
		switch {
		case age < iisPoolSettle:
			early = true
		case sampled:
			return iisPoolStopped, n
		case len(v.crashes[k]) > 0: // sonradan süreç kaybetmiş: yeniden açılmıştı
		case age >= iisPoolNoState:
			return iisPoolStopped, n
		default:
			early = true
		}
	}
	switch {
	case n >= iisPoolLoopMin:
		return iisPoolLooping, n
	case early:
		return iisPoolWait, n
	case cur == nil:
		return iisPoolFine, n
	case sampled && !up:
		return iisPoolStopped, n
	case len(v.crashes[k]) > 0:
		return iisPoolWait, n
	case sampled:
		return iisPoolFine, n
	case v.known[k] || now.Sub(time.Unix(0, cur.StartedAt)) < iisPoolGone:
		return iisPoolWait, n
	}
	return iisPoolFine, n
}

func iisPoolStopWhy(reason string) string {
	switch reason {
	case "repeated_failures":
		return ": çalışan süreç art arda çöktüğü için Windows havuzu kapattı"
	case "identity":
		return ": havuzun hesabı geçersiz ya da oturum açamıyor"
	case "start_failure":
		return ": çalışan süreç başlatılamadı"
	}
	return ""
}

type iisPoolRow struct {
	host   string
	what   iisPoolVerdict
	n      int
	server string
}

// planIISPools — SAF: bu turun yazımları. known: span üreten servisler, havuz →
// servis eşlemesi için; eşleşme yoksa sunucunun kendi servisi.
func planIISPools(v iisPoolView, open map[string]*chstore.Problem, serviceOf func(pool, server string) string, now time.Time) (opened, refreshed, resolved []chstore.Problem) {
	keys := map[iisPoolKey]bool{}
	for k := range v.stops {
		keys[k] = true
	}
	for k := range v.crashes {
		keys[k] = true
	}
	for id := range open {
		if host, pool, ok := chstore.ParseIISPoolID(id); ok && host != chstore.IISPoolFleet {
			keys[vmetrics.IISPoolKey(host, pool)] = true
		}
	}
	for k, state := range v.state { // yayılmış havuzun öteki sunucuları
		if open[chstore.IISPoolProblemID(chstore.IISPoolFleet, k[1])] != nil && !vmetrics.IISPoolUp(state) {
			keys[k] = true
		}
	}
	byPool := map[string][]iisPoolRow{}
	for k := range keys {
		own := open[chstore.IISPoolProblemID(k[0], k[1])]
		cur := own
		if cur == nil {
			cur = open[chstore.IISPoolProblemID(chstore.IISPoolFleet, k[1])]
		}
		what, n := v.verdict(k, cur, now)
		if what == iisPoolFine || cur == nil && (what == iisPoolWait || v.blocked[k[0]]) {
			continue
		}
		byPool[k[1]] = append(byPool[k[1]], iisPoolRow{k[0], what, n, v.server[k]})
	}
	pools := make([]string, 0, len(byPool))
	for p, rows := range byPool {
		pools = append(pools, p)
		slices.SortFunc(rows, func(a, b iisPoolRow) int { return strings.Compare(a.host, b.host) })
	}
	slices.Sort(pools)

	kept := map[string]bool{}
	put := func(id, name, metric, desc, server string, n int) {
		kept[id] = true
		_, pool, _ := chstore.ParseIISPoolID(id)
		// Eşikle değer eşit: öncelik ölçünün katına değil şiddete bakar.
		if cur := open[id]; cur != nil {
			p := *cur
			if desc != "" {
				p.RuleName, p.Metric, p.Description, p.Value, p.Threshold = name, metric, desc, float64(n), float64(n)
			}
			refreshed = append(refreshed, p) // tazelenmezse bayat süpürme kapatırdı
			return
		}
		if len(opened) >= iisPoolMaxNew {
			return // sıradaki turda açılır
		}
		opened = append(opened, chstore.Problem{
			ID: id, RuleID: chstore.RuleIISPool, RuleName: name, Severity: "warning",
			Service: serviceOf(pool, server), Kind: chstore.ProblemKindService, Metric: metric,
			Value: float64(n), Threshold: float64(n), Status: "open", Description: desc, StartedAt: now.UnixNano(),
		})
	}
	const stoppedName, loopName = "IIS uygulama havuzu durdu", "IIS uygulama havuzu art arda çöküyor"
	for _, pool := range pools {
		rows := byPool[pool]
		fleet := chstore.IISPoolProblemID(chstore.IISPoolFleet, pool)
		if len(rows) >= iisPoolFleetFrom || open[fleet] != nil && len(rows) >= iisPoolFleetKeep {
			names := make([]string, 0, hostServiceNamed)
			for _, r := range rows[:min(len(rows), hostServiceNamed)] {
				names = append(names, r.host)
			}
			desc := fmt.Sprintf("%s uygulama havuzu %d sunucuda durdu ya da art arda çöküyor · %s", pool, len(rows), strings.Join(names, ", "))
			if more := len(rows) - len(names); more > 0 {
				desc += fmt.Sprintf(" ve %d sunucu daha", more)
			}
			put(fleet, stoppedName, chstore.IISPoolStoppedMetric, desc, rows[0].server, len(rows))
			continue // sunucu sunucu açık olanlar aşağıda kapanır, tek satır kalır
		}
		for _, r := range rows {
			id := chstore.IISPoolProblemID(r.host, pool)
			stop, told := v.stops[vmetrics.IISPoolKey(r.host, pool)]
			switch {
			case r.what == iisPoolLooping:
				put(id, loopName, chstore.IISPoolCrashesMetric,
					fmt.Sprintf("%s uygulama havuzu art arda çöküyor: %d dakikada %d kez · sunucu %s", pool, int(iisPoolLoop.Minutes()), r.n, r.host), r.server, r.n)
			case r.what == iisPoolStopped && (told || open[id] == nil || open[id].Metric != chstore.IISPoolStoppedMetric):
				put(id, stoppedName, chstore.IISPoolStoppedMetric,
					fmt.Sprintf("%s uygulama havuzu çalışmıyor%s · sunucu %s", pool, iisPoolStopWhy(stop.reason), r.host), r.server, 1)
			case open[id] != nil:
				put(id, "", "", "", "", 0)
			}
		}
	}
	for id, cur := range open {
		if kept[id] {
			continue
		}
		p := *cur
		chstore.MarkResolved(&p, now.UnixNano())
		resolved = append(resolved, p)
	}
	return opened, refreshed, resolved
}

// iisPoolService — SAF: havuz adıyla izlenen servis (arayüzdeki iisServiceOf);
// yoksa sunucunun kendi servisi.
func iisPoolService(pool, server string, services []string) string {
	found := server
	for _, s := range services {
		if s == pool {
			return s
		}
		if winevents.Serves(pool, s) {
			found = s
		}
	}
	return found
}

// iisPoolReader — store ve VM dikişi.
type iisPoolReader struct {
	events func(ctx context.Context, q chstore.ServerEventQuery) ([]chstore.ServerEventRow, error)
	// states — nil = VM yok.
	states func(ctx context.Context, now time.Time, window time.Duration, hosts, pools []string) (map[[2]string]int, error)
}

func (rd iisPoolReader) read(ctx context.Context, open map[string]*chstore.Problem, now time.Time) (iisPoolView, error) {
	providers, ids := winevents.Selection(winevents.PoolStopped, winevents.PoolCrash, winevents.PoolUnresponsive)
	rows, err := rd.events(ctx, chstore.ServerEventQuery{Providers: providers, IDs: ids, From: now.Add(-iisPoolQuiet), To: now})
	if err != nil {
		return iisPoolView{}, err
	}
	v := foldIISPoolEvents(rows)
	if rd.states == nil {
		return v, nil
	}
	hosts, fresh, fleets := map[string]bool{}, map[string]bool{}, map[string]bool{}
	since := iisPoolRecent // en yeni duruştan beri geçen süre
	for k, s := range v.stops {
		hosts[k[0]] = true
		if age := now.Sub(s.at); age >= iisPoolSettle && age < iisPoolRecent {
			fresh[k[0]] = true
			since = min(since, age)
		}
	}
	for k := range v.crashes {
		hosts[k[0]] = true
	}
	for id := range open {
		if host, pool, ok := chstore.ParseIISPoolID(id); ok && host == chstore.IISPoolFleet {
			fleets[pool] = true
		} else if ok {
			hosts[host] = true
		}
	}
	add := func(window time.Duration, hosts, pools map[string]bool, keep func(iisPoolKey) bool) error {
		if len(hosts) == 0 && len(pools) == 0 {
			return nil
		}
		got, err := rd.states(ctx, now, window, sortedNames(hosts), sortedNames(pools))
		for k, state := range got {
			if keep(k) {
				v.state[k] = state
			}
		}
		return err
	}
	// Duruş olayı tazeyse ondan ÖNCEKİ "çalışıyor" ölçümü kanıt değildir.
	old := func(k iisPoolKey) bool { s, ok := v.stops[k]; return !ok || now.Sub(s.at) >= iisPoolRecent }
	if err := add(iisPoolRecent, hosts, nil, old); err != nil {
		return v, err
	}
	if err := add(iisPoolRecent, nil, fleets, old); err != nil {
		return v, err
	}
	if err := add(since, fresh, nil, func(k iisPoolKey) bool { return !old(k) && now.Sub(v.stops[k].at) >= iisPoolSettle }); err != nil {
		return v, err
	}
	lost := map[string]bool{} // açık ama şu an ölçümü olmayan
	for id := range open {
		host, pool, ok := chstore.ParseIISPoolID(id)
		if _, sampled := v.state[vmetrics.IISPoolKey(host, pool)]; ok && !sampled && host != chstore.IISPoolFleet {
			lost[host] = true
		}
	}
	if len(lost) > 0 {
		day, err := rd.states(ctx, now, iisPoolGone, sortedNames(lost), nil)
		if err != nil {
			return v, err
		}
		v.known = map[iisPoolKey]bool{}
		for k := range day {
			v.known[k] = true
		}
	}
	return v, nil
}

func sortedNames(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func (e *Evaluator) evaluateIISPools(ctx context.Context, snap *chstore.OpenProblems) {
	st := chstore.CurrentServerLogs()
	if !st.Settings.Enabled {
		return // açık satır varsa bayat süpürme "kaynak sustu" diye kapatır
	}
	if snap == nil { // açık satırlar okunamadı
		e.markUnreadRule(chstore.RuleIISPool, chstore.HoldUnread)
		return
	}
	now := time.Now()
	open, blocked := map[string]*chstore.Problem{}, map[string]bool{}
	for _, p := range snap.All() {
		switch p.RuleID {
		case chstore.RuleIISPool:
			open[p.ID] = p
		case chstore.RuleHostService:
			if host, name, ok := chstore.ParseHostServiceID(p.ID); ok && (strings.EqualFold(name, "W3SVC") || strings.EqualFold(name, "WAS")) {
				blocked[host] = true
			}
		}
	}
	rd := iisPoolReader{events: e.store.ServerEvents}
	if e.vmetrics != nil && e.vmetrics.Configured() {
		rd.states = e.vmetrics.IISPoolStates
	}
	var v iisPoolView
	err := fmt.Errorf("server_logs hazır değil")
	if st.TableReady {
		v, err = rd.read(chstore.WithQueryTag(ctx, "worker:evaluator:iis-pool"), open, now)
	} else if len(open) == 0 {
		return
	}
	if err != nil {
		// Yarım okumada hiçbir şey açılmaz; açıklar en çok 3 saat bekler (unread.go).
		log.Printf("[evaluator] iis-pool okunamadı: %v", err)
		e.holdUnread(ctx, e.store.UpsertProblem, problemRows(slices.Collect(maps.Values(open))), time.Time{}, now)
		return
	}
	v.blocked = blocked
	var services []string
	asked := false
	opened, refreshed, resolved := planIISPools(v, open, func(pool, server string) string {
		if !asked { // yalnız Problem açılırken
			asked = true
			if services, err = e.store.KnownServiceNames(ctx); err != nil {
				log.Printf("[evaluator] iis-pool servis adları okunamadı: %v", err)
			}
		}
		return iisPoolService(pool, server, services)
	}, now)
	write := func(what string, ps []chstore.Problem, done func()) {
		for _, p := range ps {
			if err := e.store.UpsertProblem(ctx, p); err != nil {
				log.Printf("[evaluator] iis-pool %s %s: %v", what, p.ID, err)
				continue
			}
			done()
		}
	}
	write("open", opened, e.countOpened)
	write("refresh", refreshed, func() {})
	write("resolve", resolved, e.countResolved)
}
