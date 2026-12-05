package main

// main_ml.go — ES log ML katmanı başlatıcısı (docs/audits/ml-audit.md
// §3b). main.go büyümesin diye ayrı dosya; main.go tek satır çağırır.
// Yerleşim yalnız config: COREMETRY_ML_ROLE=sre (varsayılan) | worker.
// sre pod'unda LLM drain'iyle aynı süreç ama ayrı goroutine, ayrı kilit,
// ayrı context/timeout (internal/ml.Recorder).

import (
	"context"
	"log"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/config"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/notify"
	"github.com/cilcenk/coremetry/internal/thanos"
)

// mlNotifier — nil *Notifier arayüze sarılırsa nil-olmayan arayüz olur;
// açıkça nil döner.
func mlNotifier(n *notify.Notifier) ml.ProblemNotifier {
	if n == nil {
		return nil
	}
	return n
}

func startML(ctx context.Context, mode runMode, cfg *config.Config, store *chstore.Store, logs logstore.Store, vm anomaly.REDVM, th *thanos.Service, lock cache.Lock, shared cache.Cache, notifier *notify.Notifier) {
	run, label := ml.Placement(cfg.Background.MLEnabled, cfg.Background.MLRole, ml.Roles{Worker: mode.worker, Sre: mode.sre})
	if !run {
		if cfg.Background.MLEnabled && (mode.worker || mode.sre) {
			log.Printf("[ml] bu pod %q rolünü taşımıyor; alt sistem burada başlamadı (COREMETRY_ML_ROLE)", label)
		}
		return
	}
	log.Printf("[ml] alt sistem başlıyor placement=%s dedektörler=log_red(log_volume,error_rate,service_silent) trace_red(op_latency,op_error_rate,throughput_drop; VM configured=%v)", label, vm != nil && vm.Configured())
	// v0.10.2019 — metrik aileleri: kaynak (VM | Thanos) saatte bir otomatik seçilir; Thanos yolu önce koşar.
	msrc := ml.NewMetricSources()
	// v0.10.2476: OOMKilled pod → Problem (Remote Cluster KSM + entity canlı dizini).
	oom := ml.NewPodOOM(ml.NewThanosQuerier(th), entity.LiveIndexFor(shared))
	// v0.10.2515: belleği düzenli artan pod (OOM öncesi; aynı kaynak + dizin).
	leak := ml.NewPodMemLeak(ml.NewThanosQuerier(th), entity.LiveIndexFor(shared))
	// Uzun süren CPU throttle (spec 2026-12-05; dilim 1 yalnız sinyal; aynı kaynak + dizin).
	throttle := ml.NewPodCPUThrottle(ml.NewThanosQuerier(th), entity.LiveIndexFor(shared))
	ml.New(store, logs, vm, lock, label, ml.NewLogRED(), ml.NewLogTemplates(), ml.NewLogBreakdown(), ml.NewLogChangePoint(), ml.NewTraceRED(), ml.NewTraceErrors(), ml.NewDependency(), ml.NewTracePods(), ml.NewMetricThanos(ml.NewThanosQuerier(th), msrc), ml.NewMetricML().WithSources(msrc), ml.NewNewTemplates(), ml.NewVolume(), oom, leak, throttle).
		WithNotifier(mlNotifier(notifier)). // v0.10.2052 (D4): grup Problem'i bildirimi, mevcut hat
		WithDedup(shared).                  // v0.10.2173: D5 yükseliş bildirimi süreçler arası tek
		Start(chstore.WithQueryTag(ctx, "ml:recorder"))
}
