package api

// v0.10.2710 — operatör: /hosts 5 dakikada açılıyor, 1 saatte 502. Liste
// yalnız SON değeri gösterir ama bütün aralığın matrisini istiyordu; yüzlerce
// pod'da VictoriaMetrics'in sorgu sınırları aralıkla büyüyen bu okumayı
// reddediyor. Artık:
//   - güncel değerler her aralıkta yalnız son hostsRecentWindow'dan okunur;
//   - aralıkta görülüp susmuş host'lar ayrı, küçük bir okumayla (yalnız CPU,
//     kaba adım) bulunur, belleği yalnız o host'lar için sorulur;
//   - bu ikinci okuma en iyi çabadır: düşerse sayfa güncel listeyle açılır,
//     neden loga ve hostSysNoteHeader'a yazılır.

import (
	"context"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	hostsRecentWindow  = 5 * time.Minute
	hostsStoppedBudget = 5 * time.Second
	hostsStoppedStep   = 300 // sn; yalnız "ne zaman sustu" kaba taraması
	hostsStoppedCap    = 200 // belleği de okunan susmuş host (en son susan önce)
	hostsStoppedChunk  = 50  // GET sorgusu: host adları URL'e sığsın
	hostsStoppedNote   = "older hosts in this range could not be read; showing current hosts only"
	hostsCapNote       = "too many hosts for one read; some are missing"
)

// hostsRecentFrom — güncel değer okumasının başlangıcı: aralığın kendisi ya da
// son hostsRecentWindow, hangisi kısaysa.
func hostsRecentFrom(from, to time.Time) time.Time {
	if lo := to.Add(-hostsRecentWindow); from.Before(lo) {
		return lo
	}
	return from
}

// collectHostSlots — üç aday listesi, tek pencere.
func collectHostSlots(ctx context.Context, src metricSource, from, to time.Time, step int) (map[[2]string]*hostSample, error) {
	samples := map[[2]string]*hostSample{}
	if err := collectHostSamples(ctx, src, chstore.InstCPUSources, hostGroupCPU, nil, from, to, step, samples, fillCPU); err != nil {
		return nil, err
	}
	if err := collectHostSamples(ctx, src, chstore.InstMemSources, hostGroupMem, nil, from, to, step, samples, fillMem); err != nil {
		return nil, err
	}
	if err := collectHostSamples(ctx, src, chstore.InstLimSources, hostGroupMem, nil, from, to, step, samples, fillLim); err != nil {
		return nil, err
	}
	return samples, nil
}

// addStoppedHosts — [from, recent) içinde görülüp son pencerede olmayan
// (host, servis) çiftlerini samples'a ekler. Güncel çiftlere dokunmaz.
func addStoppedHosts(ctx context.Context, src metricSource, from, recent time.Time, step int, samples map[[2]string]*hostSample) error {
	coarse := max(step, hostsStoppedStep)
	older := map[[2]string]*hostSample{}
	if err := collectHostSamples(ctx, src, chstore.InstCPUSources, hostGroupCPU, nil, from, recent, coarse, older, fillCPU); err != nil {
		return err
	}
	seen := map[string]time.Time{}
	for k, s := range older {
		if samples[k] != nil {
			delete(older, k)
			continue
		}
		if s.lastSeen.After(seen[k[0]]) {
			seen[k[0]] = s.lastSeen
		}
	}
	hosts := make([]string, 0, len(seen))
	for h := range seen {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool {
		if a, b := seen[hosts[i]], seen[hosts[j]]; !a.Equal(b) {
			return a.After(b)
		}
		return hosts[i] < hosts[j]
	})
	if len(hosts) > hostsStoppedCap {
		hosts = hosts[:hostsStoppedCap]
	}
	var err error
	for i := 0; i < len(hosts) && err == nil; i += hostsStoppedChunk {
		only := []chstore.FilterExpr{{Key: "host.name", Op: "IN", Values: hosts[i:min(i+hostsStoppedChunk, len(hosts))]}}
		if err = collectHostSamples(ctx, src, chstore.InstMemSources, hostGroupMem, only, from, recent, step, older, fillMem); err == nil {
			err = collectHostSamples(ctx, src, chstore.InstLimSources, hostGroupMem, only, from, recent, step, older, fillLim)
		}
	}
	// Bellek okuması yarıda kalsa da bulunan host'lar listede durur.
	for k, s := range older {
		if samples[k] == nil {
			samples[k] = s
		}
	}
	return err
}

// hostSystemRowsBounded — system.* satırları: önce bütün aralık (susmuş
// sunucu da görünsün), düşerse yalnız son pencere.
func hostSystemRowsBounded(ctx context.Context, src metricSource, plan hostSysPlan, from, recent, to time.Time, step int) (rows []chstore.HostSystemRow, cut bool, err error) {
	if !recent.After(from) {
		rows, err = hostSystemRowsMetric(ctx, src, plan, from, to, step)
		return rows, false, err
	}
	bctx, cancel := context.WithTimeout(ctx, hostsStoppedBudget)
	rows, err = hostSystemRowsMetric(bctx, src, plan, from, to, step)
	cancel()
	if err == nil || ctx.Err() != nil {
		return rows, false, err
	}
	log.Printf("[hosts] system.* full range read failed, using last %s: %v", hostsRecentWindow, err)
	rows, err = hostSystemRowsMetric(ctx, src, plan, recent, to, hostsMetricStep(recent, to))
	return rows, true, err
}

// hostsCut — kaynak başına son okumada neyin eksik kaldığı (yanıt gövdesi
// dizi ve önbellekli olduğundan not başlığı buradan yazılır).
var hostsCut sync.Map // kaynak adı → not ya da ""

func hostsCutNote(source string) string {
	v, _ := hostsCut.Load(source)
	note, _ := v.(string)
	return note
}
