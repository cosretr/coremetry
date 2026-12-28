package api

// host_services.go — bir Windows sunucusunun servisleri (operatör 2026-12-28).
//
//	GET /api/hosts/services?host=   — adı, durumu, başlatma türü; hatayla
//	                                  durmuşsa kodu ve ne zamandır.
//
// /api/hosts/stack'ten ayrı: iki küçük okuma, sayfanın açılışı beklemez ve
// düşerse yalnız bu bölüm "okunamadı" yazar. Ajan yalnız sunucuyla birlikte
// başlayan servisleri ve Windows'un parçası olmayanları gönderir
// (hostagent/internal/winsvc); ötekiler burada yoktur, sayfa bunu söyler.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func init() { registerRoutesExtra("host-services", (*Server).registerHostServiceRoutes) }

func (s *Server) registerHostServiceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts/services", s.getHostServices)
}

// HostService — bir Windows servisi.
type HostService struct {
	Name    string `json:"name"`
	Display string `json:"display"`
	State   string `json:"state"` // running | stopped | failed | paused | changing
	Auto    bool   `json:"auto"`  // Windows onu sunucuyla birlikte başlatır
	// Yalnız failed. SinceSec en az budur: ajan kapalıyken geçen süre sayılmaz.
	ExitCode string `json:"exitCode,omitempty"`
	SinceSec int64  `json:"sinceSec,omitempty"`
	// Alarming — Problem açılan duruş (vmetrics.HostServiceDown.Alarming): kısa
	// süreli ya da uzun zamandır bozuk olan değil.
	Alarming bool `json:"alarming,omitempty"`
}

func (s *Server) getHostServices(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	if host == "" {
		http.Error(w, `{"error":"host required"}`, http.StatusBadRequest)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	key := fmt.Sprintf("hosts-services:v1:%s:%s:%s", src.Name(), fnvStr(host), cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		return buildHostServices(ctx, src, host, to)
	})
}

func buildHostServices(ctx context.Context, src metricSource, host string, to time.Time) ([]HostService, error) {
	if to.IsZero() {
		to = time.Now()
	}
	rd, err := newHostStackReader(ctx, src, to.Add(-vmetrics.HostServiceRecent), to, hostAttentionStep)
	if err != nil {
		return nil, err
	}
	flt := []chstore.FilterExpr{{Key: rd.hostKey, Op: "=", Values: []string{host}}}
	states, err := rd.queryLatest(ctx, []string{vmetrics.HostServiceStatusMetric}, []string{"name", "display_name", "startup_mode"}, flt)
	if err != nil {
		return nil, fmt.Errorf("host services: %w", err)
	}
	if len(states) == 0 {
		return []HostService{}, nil
	}
	down, err := rd.queryLatest(ctx, []string{vmetrics.HostServiceDownMetric}, []string{"name", "exit_code", "ran_before"}, flt)
	if err != nil {
		return nil, fmt.Errorf("host services, down: %w", err)
	}
	return foldHostServices(states, down), nil
}

// foldHostServices — SAF: hatayla durmuş olan önce, sonra elle durmuş, sonra ad.
// Duruş süresi yalnız servis ŞU AN durmuşsa yazılır: ayağa kalkan servisin
// eski serisi pencerede bir süre daha görünür.
func foldHostServices(states, down []chstore.SpanMetricSeries) []HostService {
	at := map[string]vmetrics.HostServiceDown{}
	for _, ser := range down {
		p, ok := latestPoint(ser)
		if !ok {
			continue
		}
		k := groupKeyAt(ser, 0)
		d := vmetrics.HostServiceDown{ExitCode: groupKeyAt(ser, 1), RanBefore: groupKeyAt(ser, 2) == "true", For: time.Duration(p.Value) * time.Second}
		if old, seen := at[k]; !seen || d.For < old.For {
			at[k] = d
		}
	}
	best := map[string]HostService{}
	for _, ser := range states {
		p, ok := latestPoint(ser)
		name := groupKeyAt(ser, 0)
		if !ok || name == "" {
			continue
		}
		h := HostService{Name: name, Display: groupKeyAt(ser, 1), Auto: groupKeyAt(ser, 2) == "auto_start", State: hostServiceState(p.Value)}
		if h.Display == "" {
			h.Display = name
		}
		if d, failed := at[name]; failed && h.State == "stopped" {
			h.State, h.ExitCode, h.SinceSec, h.Alarming = "failed", d.ExitCode, int64(d.For/time.Second), d.Alarming()
		}
		// Görünen adı ya da türü değişen servisin iki serisi olur: çalışan kazanır.
		if old, seen := best[name]; !seen || hostServiceRank(h) > hostServiceRank(old) {
			best[name] = h
		}
	}
	out := make([]HostService, 0, len(best))
	for _, h := range best {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b HostService) int {
		if d := hostServiceRank(a) - hostServiceRank(b); d != 0 {
			return d
		}
		return strings.Compare(strings.ToLower(a.Display), strings.ToLower(b.Display))
	})
	return out
}

func hostServiceRank(h HostService) int {
	return slices.Index([]string{"failed", "stopped", "changing", "paused", "running"}, h.State)
}

func hostServiceState(v float64) string {
	switch int(v) {
	case vmetrics.HostServiceStopped:
		return "stopped"
	case vmetrics.HostServiceRunning:
		return "running"
	case 7:
		return "paused"
	}
	return "changing"
}

// addFailedServices — listenin satırlarına hatayla durmuş servisler. Yalnız
// duran servislerin serisi okunur (sağlıklı filoda yok). Okunamazsa liste onsuz
// döner: aynı duruş açık Problem olarak da görünür.
func addFailedServices(ctx context.Context, rd *hostStackReader, rows []HostAttention) []HostAttention {
	down, err := rd.queryLatest(ctx, []string{vmetrics.HostServiceDownMetric}, []string{rd.hostKey, "name", "display_name", "ran_before"}, nil)
	down = slices.DeleteFunc(slices.Clone(down), func(ser chstore.SpanMetricSeries) bool {
		p, ok := latestPoint(ser)
		return !ok || !vmetrics.HostServiceDown{RanBefore: groupKeyAt(ser, 3) == "true", For: time.Duration(p.Value) * time.Second}.Alarming()
	})
	if err == nil && len(down) > 0 {
		// Ayağa kalkan servisin eski serisi bir süre daha görünür: durumuna bakılır.
		var names, hosts []string
		for _, ser := range down {
			hosts, names = append(hosts, groupKeyAt(ser, 0)), append(names, groupKeyAt(ser, 1))
		}
		slices.Sort(hosts)
		slices.Sort(names)
		hosts, names = slices.Compact(hosts), slices.Compact(names)
		flt := []chstore.FilterExpr{{Key: "name", Op: "IN", Values: names}}
		if len(hosts) <= hostAttentionHostCap { // uzun liste yazılmaz, sonuç aynı
			flt = append(flt, chstore.FilterExpr{Key: rd.hostKey, Op: "IN", Values: hosts})
		}
		var states []chstore.SpanMetricSeries
		states, err = rd.queryLatest(ctx, []string{vmetrics.HostServiceStatusMetric}, []string{rd.hostKey, "name"}, flt)
		if err == nil {
			return foldFailedServices(rows, down, states)
		}
	}
	if err != nil {
		log.Printf("[hosts] attention: Windows services could not be read: %v", err)
	}
	return rows
}

// foldFailedServices — SAF. down: yalnız dikkat isteyen duruşlar.
func foldFailedServices(rows []HostAttention, down, states []chstore.SpanMetricSeries) []HostAttention {
	running, at := map[[2]string]bool{}, map[string]int{}
	for _, ser := range states {
		if p, ok := latestPoint(ser); ok && p.Value >= vmetrics.HostServiceRunning {
			running[vmetrics.HostServiceKey(groupKeyAt(ser, 0), groupKeyAt(ser, 1))] = true
		}
	}
	for i := range rows {
		at[rows[i].Host] = i
	}
	for _, ser := range down {
		i, listed := at[groupKeyAt(ser, 0)]
		k := vmetrics.HostServiceKey(groupKeyAt(ser, 0), groupKeyAt(ser, 1))
		if !listed || running[k] {
			continue
		}
		running[k] = true // hata kodu değişen servis bir kez yazılır
		name := groupKeyAt(ser, 2)
		if name == "" {
			name = groupKeyAt(ser, 1)
		}
		rows[i].Items = append(rows[i].Items, HostAttentionItem{Kind: "service_failed", Name: name})
	}
	return rows
}
