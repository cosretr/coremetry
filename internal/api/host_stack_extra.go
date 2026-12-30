package api

// host_stack_extra.go — sunucu sayfasının ek okumaları (operatör onayı
// 2026-12-25; docs/frontend/hosts-page-plan.md dilim 8): Windows disk
// gecikmesi, işletim sisteminin sürüm metni, adın bir pod olup olmadığı. Hepsi
// yan bilgi: düşerse yalnız kendi alanı boş kalır.

import (
	"context"
	"math"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

var (
	// Collector hostmetrics "disk" alıcısının adları (ajan onu gömülü taşır).
	// Windows'ta device = sürücü harfi: dosya sisteminin adıyla birebir eşleşir.
	hostDiskOpTime = []string{"system.disk.operation_time"}
	hostDiskOps    = []string{"system.disk.operations"}
	// pseudoFS — dolu görünmesi arıza olmayan dosya sistemleri (salt okunur imaj, bellek).
	pseudoFS = chstore.FilterExpr{Key: "type", Op: "NOT IN", Values: []string{"tmpfs", "devtmpfs", "squashfs", "overlay", "iso9660", "ramfs"}}
)

const (
	hostLatencyWindow = 15 * time.Minute
	hostPlaceBudget   = 2 * time.Second
)

// HostStackPod — sunucu gibi açılan ad aslında bir pod. Ref yalnız tek ve kesin eşleşmede.
type HostStackPod struct {
	Matches int         `json:"matches"` // 0 = metrik pod olduğunu söylüyor, cluster'ı bilinmiyor
	Ref     *HostPodRef `json:"ref,omitempty"`
}

// readDiskLatency — sürücü başına ortalama okuma / yazma süresi; iki okuma, yalnız Windows.
func readDiskLatency(ctx context.Context, rd *hostStackReader, flt []chstore.FilterExpr, disks []HostDisk) error {
	var spent, ops []chstore.SpanMetricSeries
	g, gctx := errgroup.WithContext(ctx)
	for _, q := range []struct {
		dst   *[]chstore.SpanMetricSeries
		names []string
	}{{&spent, hostDiskOpTime}, {&ops, hostDiskOps}} {
		g.Go(func() (err error) {
			*q.dst, err = rd.query(gctx, q.names, "rate", []string{"device", "direction"}, flt)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	foldDiskLatency(disks, spent, ops, rd.to.Add(-hostLatencyWindow))
	return nil
}

// foldDiskLatency — SAF: geçen süre / işlem sayısı, since'ten beri, ms. İşlem
// yoksa alan boş: boşta duran diskin gecikmesi 0 değildir.
func foldDiskLatency(disks []HostDisk, spent, ops []chstore.SpanMetricSeries, since time.Time) {
	sum := func(set []chstore.SpanMetricSeries) map[[2]string]float64 {
		out := map[[2]string]float64{}
		for _, ser := range set {
			for _, p := range ser.Points {
				if p.Time >= since.UnixNano() && p.Value > 0 {
					out[[2]string{groupKeyAt(ser, 0), groupKeyAt(ser, 1)}] += p.Value
				}
			}
		}
		return out
	}
	sec, n := sum(spent), sum(ops)
	ms := func(disk, dir string) *float64 {
		k := [2]string{disk, dir}
		if n[k] <= 0 {
			return nil
		}
		v := sec[k] / n[k] * 1000
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}
		return &v
	}
	for i := range disks {
		disks[i].ReadMs, disks[i].WriteMs = ms(disks[i].Name, "read"), ms(disks[i].Name, "write")
	}
}

// addAgentRecord — SAF: bu sunucunun OpAMP kaydı; kaydı yoksa alanlar boş kalır.
func (st *HostStack) addAgentRecord(rows []chstore.HostOS) {
	for _, h := range rows {
		if h.Host == st.Host {
			st.OSText, st.AgentVersion = h.Text, h.AgentVersion
		}
	}
}

// addHostIdentity — sürüm metni, ajan sürümü ve pod kanıtı. Hata yanıtı kırmaz.
func (s *Server) addHostIdentity(ctx context.Context, src metricSource, st *HostStack, to time.Time) {
	ctx, cancel := context.WithTimeout(ctx, hostPlaceBudget)
	defer cancel()
	if s.store != nil {
		if rows, err := s.store.OpampHostOS(ctx); err == nil {
			st.addAgentRecord(rows)
		}
	}
	// IIS / Windows sayacı ya da ajan kaydı sunucunun kendisidir.
	if st.Kind != "" || st.OSText != "" {
		return
	}
	var pods []entity.ResolvedPod
	clusters := s.thanosEnabledClusters()
	partial := false
	if s.thanos != nil && len(clusters) > 0 {
		ids := make([]string, len(clusters))
		for i, c := range clusters {
			ids[i] = c.EffectiveID()
		}
		var err error
		pods, err = s.entityResolver().PodsNamed(ctx, st.Host, ids, to)
		partial = err != nil
	}
	idx := &hostPodIndex{byHost: map[string][]HostPodRef{}, partial: partial}
	for _, p := range pods {
		for _, c := range clusters {
			if c.EffectiveID() == p.ClusterID {
				idx.byHost[st.Host] = append(idx.byHost[st.Host], HostPodRef{ClusterID: p.ClusterID, Cluster: c.Name, Namespace: p.Namespace, Name: p.Name, Node: p.Node})
			}
		}
	}
	if n, ref := idx.match(st.Host); n > 0 {
		st.Pod = &HostStackPod{Matches: n, Ref: ref}
		return
	}
	if ok, err := reportsPodName(ctx, src, st.Host, to); err == nil && ok {
		st.Pod = &HostStackPod{}
	}
}

// reportsPodName — uygulamanın metriği kendi pod adını (k8s.pod.name) bu ad
// olarak mı yazıyor. İlk var olan CPU ailesinden tek okuma.
func reportsPodName(ctx context.Context, src metricSource, host string, to time.Time) (bool, error) {
	if to.IsZero() {
		to = time.Now()
	}
	res := ""
	if src.Name() == metricSourceCH {
		res = "resource."
	}
	rd := &hostStackReader{src: src, from: to.Add(-hostsRecentWindow), to: to, step: hostKindsStep}
	out, err := rd.query(ctx, chstore.InstCPUSources, "last", []string{res + "k8s.pod.name"},
		[]chstore.FilterExpr{{Key: res + "host.name", Op: "=", Values: []string{host}}})
	if err != nil {
		return false, err
	}
	for _, ser := range out {
		if len(ser.Points) > 0 && groupKeyAt(ser, 0) == host {
			return true, nil
		}
	}
	return false, nil
}
