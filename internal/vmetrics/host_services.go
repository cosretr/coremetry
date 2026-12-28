package vmetrics

// host_services.go — Windows servislerinin durumu (ajanın windows.service.*
// ölçüleri; hostagent/internal/winsvc). İki ölçü var: her izlenen servisin
// durumu ve yalnız HATAYLA duran servisin duruş süresi. İkincisi sağlıklı
// sunucuda hiç yoktur; kural bu yüzden filonun bütün servislerini okumaz.

import (
	"context"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	HostServiceStatusMetric = "windows.service.status"
	HostServiceDownMetric   = "windows.service.down.time"

	// Ajan değişmeyen durumu 5 dakikada bir, değişeni bir sonraki ölçümde
	// gönderir; 15 dakika iki kaçmış gönderimi örter.
	HostServiceRecent = 15 * time.Minute
	// Susan sunucunun son bilinen durumu bu süre geçerlidir (hostDiskWindow ile
	// aynı gerekçe).
	HostServiceKeep = 24 * time.Hour

	// HostServiceAfter — bu kadar ayağa kalkmayan servis dikkat ister: Windows'un
	// kendi yeniden denemeleri ve yama sonrası açılış bu sürede biter.
	HostServiceAfter = 10 * time.Minute

	hostServiceMaxSeries = 20000
	hostServiceFilterMax = 500 // sorguya adıyla yazılan sunucu / servis
)

// Windows'un durum numaraları (ölçünün değeri).
const (
	HostServiceStopped = 1
	HostServiceRunning = 4
)

// HostServiceState — bir servisin son durumu.
type HostServiceState struct {
	Host, Service              string // Service: sunucunun kendi servis adı
	Name, Display, StartupMode string
	State                      int
}

// HostServiceDown — otomatik başlayan, hatayla durmuş servis.
type HostServiceDown struct {
	Host, Service, Name, Display, ExitCode string
	RanBefore                              bool // son bir haftada düzenli çalışıyordu
	For                                    time.Duration
}

// Alarming — Problem'in, listenin ve sunucu sayfasının ortak ölçütü.
func (d HostServiceDown) Alarming() bool { return d.RanBefore && d.For >= HostServiceAfter }

var hostServiceLabels = []string{"host.name", "service.name", "name", "display_name"}

func hostServiceFilter(metric string, now time.Time, window time.Duration, groupBy []string, hosts, names []string) chstore.MetricQueryFilter {
	f := chstore.MetricQueryFilter{Name: metric, Aggregation: "last", From: now.Add(-window), To: now,
		GroupBy: groupBy, MaxSeries: hostServiceMaxSeries}
	for _, x := range []struct {
		key  string
		vals []string
	}{{"host.name", hosts}, {"name", names}} {
		// Çok uzun liste yazılmaz: okuma genişler, sonuç aynıdır.
		if len(x.vals) > 0 && len(x.vals) <= hostServiceFilterMax {
			f.Filters = append(f.Filters, chstore.FilterExpr{Key: x.key, Op: "IN", Values: x.vals})
		}
	}
	return f
}

// HostServicesDown — hatayla durmuş servisler; host "" = bütün sunucular. Satır
// VE hata birlikte gelebilir (QueryMetricLatest).
func (s *Service) HostServicesDown(ctx context.Context, now time.Time, host string) ([]HostServiceDown, error) {
	var hosts []string
	if host != "" {
		hosts = []string{host}
	}
	rows, err := s.QueryMetricLatest(ctx, LatestQuery{Filter: hostServiceFilter(HostServiceDownMetric, now, HostServiceRecent,
		append(hostServiceLabels[:len(hostServiceLabels):len(hostServiceLabels)], "exit_code", "ran_before"), hosts, nil)})
	return foldHostServicesDown(rows), err
}

// foldHostServicesDown — SAF. Kodu değişen servisin eski serisi pencerede bir
// süre daha görünür: en kısa süre yenisidir. ran_before değişmez, biri yeter.
func foldHostServicesDown(rows []chstore.SpanMetricSeries) []HostServiceDown {
	best := map[[2]string]HostServiceDown{}
	for _, r := range rows {
		if len(r.GroupKey) != 6 || len(r.Points) == 0 || r.GroupKey[0] == "" || r.GroupKey[2] == "" {
			continue
		}
		g := r.GroupKey
		d := HostServiceDown{Host: g[0], Service: orElse(g[1], g[0]), Name: g[2], Display: orElse(g[3], g[2]), ExitCode: g[4],
			RanBefore: g[5] == "true", For: time.Duration(r.Points[len(r.Points)-1].Value) * time.Second}
		k := HostServiceKey(d.Host, d.Name)
		if old, ok := best[k]; !ok || d.For < old.For || d.For == old.For && d.ExitCode+d.Service < old.ExitCode+old.Service {
			d.RanBefore = d.RanBefore || old.RanBefore
			best[k] = d
		} else if d.RanBefore {
			old.RanBefore = true
			best[k] = old
		}
	}
	out := make([]HostServiceDown, 0, len(best))
	for _, d := range best {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Host != out[j].Host {
			return out[i].Host < out[j].Host
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func orElse(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// HostServiceKey — bir sunucudaki bir servis.
func HostServiceKey(host, name string) [2]string { return [2]string{host, name} }

// HostServiceStates — verilen sunuculardaki (ve verildiyse yalnız adı yazılan)
// servislerin window içindeki son durumu.
func (s *Service) HostServiceStates(ctx context.Context, now time.Time, window time.Duration, hosts, names []string) ([]HostServiceState, error) {
	rows, err := s.QueryMetricLatest(ctx, LatestQuery{Filter: hostServiceFilter(HostServiceStatusMetric, now, window,
		append(hostServiceLabels[:len(hostServiceLabels):len(hostServiceLabels)], "startup_mode"), hosts, names)})
	out := make([]HostServiceState, 0, len(rows))
	for _, r := range rows {
		if len(r.GroupKey) != 5 || len(r.Points) == 0 || r.GroupKey[0] == "" || r.GroupKey[2] == "" {
			continue
		}
		g := r.GroupKey
		out = append(out, HostServiceState{Host: g[0], Service: orElse(g[1], g[0]), Name: g[2], Display: orElse(g[3], g[2]), StartupMode: g[4],
			State: int(r.Points[len(r.Points)-1].Value)})
	}
	return out, err
}

// HostServicesReporting — son HostServiceRecent içinde servis durumu gönderen sunucular.
func (s *Service) HostServicesReporting(ctx context.Context, now time.Time, hosts []string) (map[string]bool, error) {
	rows, err := s.QueryMetricLatest(ctx, LatestQuery{Filter: hostServiceFilter(HostServiceStatusMetric, now, HostServiceRecent, []string{"host.name"}, hosts, nil)})
	out := map[string]bool{}
	for _, r := range rows {
		if len(r.GroupKey) == 1 && len(r.Points) > 0 {
			out[r.GroupKey[0]] = true
		}
	}
	return out, err
}
