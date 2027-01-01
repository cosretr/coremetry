package evaluator

// host_service.go — Windows servisi hatayla durunca Problem (operatör
// 2026-12-28: "Durum takibini ekle"; docs/DECISIONS.md "Windows servislerinin
// durumu"). Amaç az ve bakılmaya değer satır. Hepsi birden aranır:
//
//   - Windows servisi sunucuyla birlikte başlatır (tetikle başlayan sayılmaz),
//   - servis HATA koduyla durmuştur ya da düzenli çalışırken sunucu
//     açıldığından beri başlamamıştır; elle ya da kendiliğinden temiz duruş ve
//     yeniden başlatmadan sonra henüz sırası gelmemiş servis sayılmaz,
//   - 10 dakika (vmetrics.HostServiceAfter) ayağa kalkmamıştır (Windows'un kendi yeniden
//     denemeleri ve yama sonrası açılış bu sürede biter),
//   - son bir haftada düzenli çalışıyordu: aylardır bozuk duran servis yeni
//     haber değildir.
//
// İlk dördü ajanda (hostagent/internal/winsvc), kalanı burada. Aynı servis
// birçok sunucuda birden durduysa sunucu başına değil TEK Problem açılır.
//
// BİLDİRİM YOK, disk kuralıyla aynı: SendProblemAlert çağrılmaz ve satır
// yaşlanınca yükseltilmez (escalationExempt).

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
)

const (
	hostServiceMaxNew = 50 // tur başına yeni Problem
	// Aynı servis bu kadar sunucuda birden durduysa tek Problem; sayı alt sınırın
	// altına inince sunucu sunucu yazılır.
	hostServiceFleetFrom = 10
	hostServiceFleetKeep = 5
	hostServiceNamed     = 5 // açıklamada adı yazılan sunucu
)

// hostServicePair — bir sunucudaki bir servis.
type hostServicePair = [2]string

// hostServiceView — bir turun okuması.
type hostServiceView struct {
	down map[hostServicePair]vmetrics.HostServiceDown
	// state — adı geçen servislerin son 24 saatteki son durumu.
	state map[hostServicePair]vmetrics.HostServiceState
	// reporting — şu an durum gönderen sunucular.
	reporting map[string]bool
}

type hostServiceVerdict int

const (
	hostServiceFine hostServiceVerdict = iota
	hostServiceIsDown
	hostServiceUnknown // sunucu susmuş: açık Problem kalır, yenisi açılmaz
)

// verdict — SAF. Durum serisi ölçüden önce gelir: ayağa kalkan servisin duruş
// süresi pencerede bir süre daha görünür.
func (v hostServiceView) verdict(k hostServicePair) hostServiceVerdict {
	st, known := v.state[k]
	_, down := v.down[k]
	switch {
	case !known:
		return hostServiceFine // bir gündür haber yok: sunucu ya da servis kaldırılmış
	case st.State >= vmetrics.HostServiceRunning:
		return hostServiceFine
	case down:
		return hostServiceIsDown
	case v.reporting[k[0]]:
		return hostServiceFine // durmuş ama hatasız, ya da artık otomatik başlamıyor
	}
	return hostServiceUnknown
}

func hostServiceWhy(code string) string {
	switch code {
	case "0", "1077": // Windows hata saklamadı; ajan eskiden çalıştığını biliyor
		return "sunucu açıldığından beri başlamadı"
	case "1067":
		return "beklenmedik biçimde kapandı"
	case "1053", "1070":
		return "başlarken zamanında yanıt vermedi"
	case "1069":
		return "oturum açamadığı için başlamadı"
	case "1068", "1075":
		return "bağlı olduğu servis başlamadığı için başlamadı"
	}
	return "hatayla durdu"
}

func hostServiceTitle(name, display string) string {
	if display == "" || strings.EqualFold(display, name) {
		return name
	}
	return display + " (" + name + ")"
}

func hostServiceReason(d vmetrics.HostServiceDown) string {
	code := ""
	if d.ExitCode != "0" && d.ExitCode != "1077" {
		code = " (Windows hata kodu " + d.ExitCode + ")"
	}
	return fmt.Sprintf("%s çalışmıyor: %s%s · sunucu %s", hostServiceTitle(d.Name, d.Display), hostServiceWhy(d.ExitCode), code, d.Host)
}

func hostServiceFleetReason(ds []vmetrics.HostServiceDown) string {
	names := make([]string, 0, hostServiceNamed)
	for _, d := range ds[:min(len(ds), hostServiceNamed)] {
		names = append(names, d.Host)
	}
	more := ""
	if n := len(ds) - len(names); n > 0 {
		more = fmt.Sprintf(" ve %d sunucu daha", n)
	}
	return fmt.Sprintf("%s %d sunucuda hatayla durdu · %s%s", hostServiceTitle(ds[0].Name, ds[0].Display), len(ds), strings.Join(names, ", "), more)
}

// planHostServices — SAF: bu turun yazımları.
func planHostServices(v hostServiceView, open map[string]*chstore.Problem, now time.Time) (opened, refreshed, resolved []chstore.Problem) {
	// Servis adına göre duranlar: açılmayı hak edenler ve zaten açık olanlar.
	byName := map[string][]vmetrics.HostServiceDown{}
	for k, d := range v.down {
		if v.verdict(k) != hostServiceIsDown {
			continue
		}
		if open[chstore.HostServiceProblemID(k[0], k[1])] != nil || d.Alarming() {
			byName[k[1]] = append(byName[k[1]], d)
		}
	}
	names := make([]string, 0, len(byName))
	for n, ds := range byName {
		names = append(names, n)
		slices.SortFunc(ds, func(a, b vmetrics.HostServiceDown) int { return strings.Compare(a.Host, b.Host) })
	}
	slices.Sort(names)

	kept := map[string]bool{}
	put := func(id, service, desc string, n int) {
		kept[id] = true
		// Eşikle değer eşit: öncelik ölçünün katına değil şiddete bakar.
		if cur := open[id]; cur != nil {
			p := *cur
			p.Description, p.Value, p.Threshold = desc, float64(n), float64(n)
			if n == 1 {
				p.Service = service
			}
			refreshed = append(refreshed, p)
			return
		}
		if len(opened) >= hostServiceMaxNew {
			return // sıradaki turda açılır
		}
		opened = append(opened, chstore.Problem{
			ID: id, RuleID: chstore.RuleHostService, RuleName: "Windows servisi hatayla durdu", Severity: "warning",
			Service: service, Kind: chstore.ProblemKindService, Metric: chstore.HostServiceMetric,
			Value: float64(n), Threshold: float64(n), Status: "open", Description: desc, StartedAt: now.UnixNano(),
		})
	}
	for _, name := range names {
		ds := byName[name]
		fleet := chstore.HostServiceProblemID(chstore.HostServiceFleet, name)
		if len(ds) >= hostServiceFleetFrom || open[fleet] != nil && len(ds) >= hostServiceFleetKeep {
			put(fleet, ds[0].Service, hostServiceFleetReason(ds), len(ds))
			continue // sunucu sunucu açık olanlar aşağıda kapanır, tek satır kalır
		}
		for _, d := range ds {
			put(chstore.HostServiceProblemID(d.Host, name), d.Service, hostServiceReason(d), 1)
		}
	}
	for id, cur := range open {
		if kept[id] {
			continue
		}
		p := *cur
		host, name, _ := chstore.ParseHostServiceID(id)
		if host != chstore.HostServiceFleet && !kept[chstore.HostServiceProblemID(chstore.HostServiceFleet, name)] && v.verdict(hostServicePair{host, name}) == hostServiceUnknown {
			p.Description = chstore.StripProblemHold(p.Description)
			refreshed = append(refreshed, p) // tazelenmezse bayat süpürme kapatırdı
			continue
		}
		chstore.MarkResolved(&p, now.UnixNano())
		resolved = append(resolved, p)
	}
	return opened, refreshed, resolved
}

// readHostServices — sağlıklı filoda TEK küçük okuma; ötekiler yalnız duran ya
// da açık Problem'i olan servisler için, adlarıyla.
func (e *Evaluator) readHostServices(ctx context.Context, open map[string]*chstore.Problem, now time.Time) (v hostServiceView, err error) {
	down, err := e.vmetrics.HostServicesDown(ctx, now, "")
	if err != nil {
		return v, err
	}
	v.down = map[hostServicePair]vmetrics.HostServiceDown{}
	hosts, names := map[string]bool{}, map[string]bool{}
	add := func(host, name string) { hosts[host], names[name] = true, true }
	for _, d := range down {
		k := vmetrics.HostServiceKey(d.Host, d.Name)
		if v.down[k] = d; d.Alarming() || open[chstore.HostServiceProblemID(k[0], k[1])] != nil {
			add(d.Host, d.Name)
		}
	}
	lost := false // açık ama artık "duruyor" demeyen var
	for id := range open {
		host, name, ok := chstore.ParseHostServiceID(id)
		if _, still := v.down[hostServicePair{host, name}]; ok && host != chstore.HostServiceFleet && !still {
			add(host, name)
			lost = true
		}
	}
	if len(hosts) == 0 {
		return v, nil
	}
	hostList, nameList := slices.Sorted(maps.Keys(hosts)), slices.Sorted(maps.Keys(names))
	states, err := e.vmetrics.HostServiceStates(ctx, now, vmetrics.HostServiceKeep, hostList, nameList)
	if err != nil {
		return v, err
	}
	v.state = map[hostServicePair]vmetrics.HostServiceState{}
	for _, s := range states {
		k := vmetrics.HostServiceKey(s.Host, s.Name)
		// Başlatma türü değişen servisin iki serisi vardır: çalışan kazanır.
		if old, ok := v.state[k]; !ok || s.State > old.State {
			v.state[k] = s
		}
	}
	if lost {
		v.reporting, err = e.vmetrics.HostServicesReporting(ctx, now, hostList)
	}
	return v, err
}

func (e *Evaluator) evaluateHostServices(ctx context.Context, snap *chstore.OpenProblems) {
	if e.vmetrics == nil || !e.vmetrics.Configured() {
		return
	}
	if snap == nil { // açık satırlar okunamadı
		e.markUnreadRule(chstore.RuleHostService, chstore.HoldUnread)
		return
	}
	now := time.Now()
	open := map[string]*chstore.Problem{}
	for _, p := range snap.All() {
		if p.RuleID == chstore.RuleHostService {
			open[p.ID] = p
		}
	}
	v, err := e.readHostServices(ctx, open, now)
	if err != nil {
		// Yarım okumada hiçbir şey açılmaz; açıklar en çok 3 saat bekler (unread.go).
		log.Printf("[evaluator] host-service okunamadı: %v", err)
		e.holdUnread(ctx, e.store.UpsertProblem, problemRows(slices.Collect(maps.Values(open))), time.Time{}, now)
		return
	}
	opened, refreshed, resolved := planHostServices(v, open, now)
	write := func(what string, ps []chstore.Problem, done func()) {
		for _, p := range ps {
			if err := e.store.UpsertProblem(ctx, p); err != nil {
				log.Printf("[evaluator] host-service %s %s: %v", what, p.ID, err)
				continue
			}
			done()
		}
	}
	write("open", opened, e.countOpened)
	write("refresh", refreshed, func() {})
	write("resolve", resolved, e.countResolved)
}
