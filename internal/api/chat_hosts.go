package api

// chat_hosts.go — list_hosts aracının okuması: Host'lar sayfasının üç ucu
// (liste, dikkat, tür), aynı önbellek yuvalarından. Yeni sorgu yok; sayfa
// açıkken sohbet onun cevabını okur.

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// hostGapTR — okunamayan bölümün kullanıcıya okunan adı ("" = söylenmez).
var hostGapTR = map[string]string{
	hostsGapSeries: "listenin bir kısmı", hostsGapOlder: "eskiden veri gönderip susmuş sunucular", hostsGapCPU: "CPU", hostsGapMemory: "bellek",
	hostsGapLimit: "bellek yüzdesi", hostsGapSystem: "sunucuların kendi değerleri", hostsGapSeen: "son ölçüm zamanı", hostsGapPartial: "listenin bir kısmı",
}

// hostGapMetrics — okunamayan bölümün eksik bıraktığı ölçüler.
var hostGapMetrics = map[string][]string{hostsGapCPU: {"cpu"}, hostsGapMemory: {"memory"}, hostsGapLimit: {"memory"}, hostsGapSystem: {"cpu", "memory"}, hostsGapPartial: {"cpu", "memory"}}

func (s *Server) chatHosts(ctx context.Context, from, to time.Time) (mcptools.HostsRead, error) {
	src := s.metricSource()
	read := func(key string, ttl time.Duration, fn func(context.Context) (any, error), dst any) error {
		body, _, err := s.cachedJSON(ctx, key, ttl, false, fn)
		if err != nil {
			return err
		}
		return json.Unmarshal(body, dst)
	}
	var (
		list          HostList
		att           []HostAttention
		kinds         HostKinds
		attErr, knErr error
		wg            sync.WaitGroup
	)
	if err := read(hostsListKey(src, from, to), hostsListTTL, s.hostsListRead(src, from, to, false), &list); err != nil {
		return mcptools.HostsRead{}, err
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		attErr = read(hostAttentionKey(src, from, to), hostAttentionTTL, hostAttentionRead(src, to), &att)
	}()
	go func() {
		defer wg.Done()
		key, fn := s.hostKindsRead(src, from, to)
		knErr = read(key, hostKindsTTL, fn, &kinds)
	}()
	wg.Wait()
	var unread []string
	var missing []string
	if attErr != nil {
		unread, missing = append(unread, "diskler ve dikkat isteyenler"), append(missing, "disk")
	}
	if knErr != nil || kinds.transientGap() {
		unread, missing = append(unread, "işletim sistemi bilgisinin bir kısmı"), append(missing, "os")
	}
	out := hostFacts(list, att, kinds, unread)
	out.UnreadMetrics = append(out.UnreadMetrics, missing...)
	return out, nil
}

// hostFacts — SAF: üç okuma tek satıra katlanır. Sayfadaki gibi yalnız
// bildirilen değer yazılır: ölçülmeyen alan boş kalır.
func hostFacts(list HostList, att []HostAttention, kinds HostKinds, unread []string) mcptools.HostsRead {
	out := mcptools.HostsRead{DiskWarnPct: hostDiskWarnPct, Unread: unread}
	for _, g := range list.Gaps {
		out.UnreadMetrics = append(out.UnreadMetrics, hostGapMetrics[g]...)
		if t := hostGapTR[g]; t != "" && !containsFold(out.Unread, t) {
			out.Unread = append(out.Unread, t)
		}
	}
	byAtt := make(map[string]HostAttention, len(att))
	for _, a := range att {
		byAtt[a.Host] = a
	}
	byKind := make(map[string]HostKind, len(kinds.Hosts))
	for _, k := range kinds.Hosts {
		byKind[k.Host] = k
	}
	for _, h := range list.Hosts {
		k, a := byKind[h.Host], byAtt[h.Host]
		f := mcptools.HostFact{Host: h.Host, Services: h.Services, OS: k.OSType, Silent: !h.Up, Pod: k.PodMatches > 0 || k.PodState != ""}
		if f.OS == "" {
			f.OS = k.OSText
		}
		if f.OS == "" && a.Kind != "" { // windows ve iis sayaçları yalnız Windows sunucudan gelir
			f.OS = "windows"
		}
		if h.HasCPU {
			v := h.CPUPct
			f.CPUPct = &v
		}
		if h.MemPct > 0 {
			v := h.MemPct
			f.MemPct = &v
		}
		if a.DiskRead {
			v := a.TopDiskPct
			f.DiskPct, f.Disk = &v, a.TopDisk
		}
		for _, it := range a.Items {
			switch it.Kind {
			case "disk_full":
				f.Attention = append(f.Attention, "disk "+it.Name+" %"+strings.TrimSuffix(trNum(it.Pct), ",0")+" dolu")
			case "pool_stopped":
				f.Attention = append(f.Attention, "IIS havuzu durmuş: "+it.Name)
			case "service_failed":
				f.Attention = append(f.Attention, "Windows servisi çalışmıyor: "+it.Name)
			}
		}
		out.Hosts = append(out.Hosts, f)
	}
	return out
}
