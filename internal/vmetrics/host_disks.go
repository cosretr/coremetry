package vmetrics

// host_disks.go — Windows sunucularının sürücü doluluğu (ajanın
// system.filesystem.usage ölçüsü). Tek anlık okuma, sunucu × sürücü × 2 satır.

import (
	"context"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	hostDiskMetric = "system.filesystem.usage"
	// Susan sunucunun son bilinen değeri bu süre geçerlidir: ajan bir saat
	// kapanınca açık Problem kapanıp açılmasın, kaldırılan sunucununki kalmasın.
	hostDiskWindow    = 24 * time.Hour
	hostDiskMaxSeries = 20000
)

// HostDiskUsage — bir sunucunun bir sürücüsü.
type HostDiskUsage struct {
	Host, Service, Drive string
	UsedPct, FreeBytes   float64
}

// WindowsDisks — sürücü harfi taşıyan bağlama noktaları ("C:"): yalnız Windows.
// CD ve ISO (CDFS, UDF) her zaman %100 doludur, okunmaz. Satır VE hata birlikte
// gelebilir (QueryMetricLatest): dönen sunucular tamdır, eksik olan bilinmez.
func (s *Service) WindowsDisks(ctx context.Context, now time.Time) ([]HostDiskUsage, error) {
	rows, err := s.QueryMetricLatest(ctx, LatestQuery{Filter: hostDiskFilter(now)})
	return foldWindowsDisks(rows), err
}

func hostDiskFilter(now time.Time) chstore.MetricQueryFilter {
	return chstore.MetricQueryFilter{
		Name: hostDiskMetric, Aggregation: "last", From: now.Add(-hostDiskWindow), To: now, MaxSeries: hostDiskMaxSeries,
		GroupBy: []string{"host.name", "service.name", "mountpoint", "state"},
		Filters: []chstore.FilterExpr{
			{Key: "mountpoint", Op: "=~", Values: []string{`[A-Za-z]:.*`}},
			{Key: "state", Op: "IN", Values: []string{"used", "free"}},
			{Key: "type", Op: "NOT IN", Values: []string{"CDFS", "UDF"}},
		},
	}
}

// foldWindowsDisks — SAF: used + free → doluluk; ikisi de yoksa sürücü atlanır.
// Sunucunun servis adı değiştiyse pencerede iki ad vardır: dolu olan kalır.
func foldWindowsDisks(rows []chstore.SpanMetricSeries) []HostDiskUsage {
	type key struct{ host, svc, drive string }
	type acc struct {
		used, free       float64
		hasUsed, hasFree bool
	}
	at := map[key]*acc{}
	for _, r := range rows {
		if len(r.GroupKey) != 4 || len(r.Points) == 0 || r.GroupKey[0] == "" || r.GroupKey[2] == "" {
			continue
		}
		k := key{r.GroupKey[0], r.GroupKey[1], r.GroupKey[2]}
		if at[k] == nil {
			at[k] = &acc{}
		}
		switch v := r.Points[len(r.Points)-1].Value; r.GroupKey[3] {
		case "used":
			at[k].used, at[k].hasUsed = v, true
		case "free":
			at[k].free, at[k].hasFree = v, true
		}
	}
	best := map[[2]string]HostDiskUsage{}
	for k, a := range at {
		if !a.hasUsed || !a.hasFree || a.used < 0 || a.free < 0 || a.used+a.free <= 0 {
			continue
		}
		d := HostDiskUsage{Host: k.host, Service: k.svc, Drive: k.drive, UsedPct: a.used / (a.used + a.free) * 100, FreeBytes: a.free}
		if d.Service == "" {
			d.Service = d.Host
		}
		id := [2]string{k.host, k.drive}
		if old, ok := best[id]; !ok || d.UsedPct > old.UsedPct || d.UsedPct == old.UsedPct && d.Service < old.Service {
			best[id] = d
		}
	}
	out := make([]HostDiskUsage, 0, len(best))
	for _, d := range best {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Host != out[j].Host {
			return out[i].Host < out[j].Host
		}
		return out[i].Drive < out[j].Drive
	})
	return out
}
