package evaluator

// host_disk.go — Windows sunucusunda dolan disk (operatör 2026-12-26: "Disk
// için problem açsın"). Sunucu × sürücü başına bir Problem: %85'te açılır, %83'ün
// altında kapanır (capacityDecision ile aynı bant).
//
// BİLDİRİM YOK (operatör kararı): SendProblemAlert çağrılmaz ve satır yaşlanınca
// yükseltilmez (escalationExempt); yükseltme bildirim gönderirdi. Şiddet bu
// yüzden hep warning.
//
// Problem.Service sunucunun kendi servisidir (ajanın service_name'i, yoksa sunucu
// adı): ekip bilgisi kataloğa ajanın ug_team / sy_team etiketlerinden gelir ve
// EnrichProblemsWithTeams ile Problem'de görünür.
//
// Kaynak yalnız VictoriaMetrics (JVM GC kuralıyla aynı). Okuma 5 dakikada bir;
// okunamadıysa hiçbir şey kapanmaz.

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	hostDiskEvery  = 5 * time.Minute
	hostDiskMaxNew = 50 // tur başına yeni Problem
)

func hostDiskProblemID(host, drive string) string {
	return chstore.RuleHostDisk + ":" + host + ":" + drive
}

func hostDiskReason(d vmetrics.HostDiskUsage) string {
	return fmt.Sprintf("%s diski %%%.0f dolu, %.1f GB boş · sunucu %s", strings.TrimRight(d.Drive, `\/`), d.UsedPct, d.FreeBytes/(1<<30), d.Host)
}

// planHostDisks — SAF: bu turun yazımları. complete=false (okuma yarım): listede
// olmayan sürücünün Problem'i kapatılmaz, çünkü okunamamış olabilir.
func planHostDisks(disks []vmetrics.HostDiskUsage, open map[string]*chstore.Problem, complete bool, now time.Time) (opened, refreshed, resolved []chstore.Problem) {
	seen := map[string]bool{}
	for _, d := range disks {
		id := hostDiskProblemID(d.Host, d.Drive)
		seen[id] = true
		cur := open[id]
		on, _, pct := capacityDecision(d.UsedPct, 100, false, cur != nil)
		switch {
		case on && cur == nil:
			if len(opened) >= hostDiskMaxNew {
				continue // sıradaki turda açılır
			}
			opened = append(opened, chstore.Problem{
				ID: id, RuleID: chstore.RuleHostDisk, RuleName: "Sunucu diski doluyor", Severity: "warning",
				Service: d.Service, Kind: chstore.ProblemKindService, Metric: chstore.HostDiskMetric,
				Value: pct, Threshold: capacityWarnPct, Status: "open", Description: hostDiskReason(d), StartedAt: now.UnixNano(),
			})
		case on:
			p := *cur
			p.Service, p.Value, p.Description = d.Service, pct, hostDiskReason(d)
			refreshed = append(refreshed, p)
		case cur != nil:
			p := *cur
			chstore.MarkResolved(&p, now.UnixNano())
			resolved = append(resolved, p)
		}
	}
	// Bir satır bile gelmediyse kaynak susmuştur: sunucular kaldırılmış sayılmaz.
	if complete && len(disks) > 0 {
		for id, cur := range open {
			if !seen[id] {
				p := *cur
				chstore.MarkResolved(&p, now.UnixNano())
				resolved = append(resolved, p)
			}
		}
	}
	return opened, refreshed, resolved
}

func (e *Evaluator) evaluateHostDisks(ctx context.Context, snap *chstore.OpenProblems) {
	now := time.Now()
	if e.vmetrics == nil || !e.vmetrics.Configured() || snap == nil || now.Sub(e.hostDiskAt) < hostDiskEvery {
		return
	}
	e.hostDiskAt = now
	disks, err := e.vmetrics.WindowsDisks(ctx, now)
	if err != nil {
		log.Printf("[evaluator] host-disk okunamadı (%d sürücü geldi): %v", len(disks), err)
	}
	open := map[string]*chstore.Problem{}
	for _, p := range snap.All() {
		if p.RuleID == chstore.RuleHostDisk {
			open[p.ID] = p
		}
	}
	opened, refreshed, resolved := planHostDisks(disks, open, err == nil, now)
	write := func(what string, ps []chstore.Problem, done func()) {
		for _, p := range ps {
			if err := e.store.UpsertProblem(ctx, p); err != nil {
				log.Printf("[evaluator] host-disk %s %s: %v", what, p.ID, err)
				continue
			}
			done()
		}
	}
	write("open", opened, e.countOpened)
	write("refresh", refreshed, func() {})
	write("resolve", resolved, e.countResolved)
}
