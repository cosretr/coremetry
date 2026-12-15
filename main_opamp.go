package main

// main_opamp.go — dilim 1b (docs/agent/opamp-server-design.md K2, K3):
// `opamp` rolünün kablolaması. main.go büyümesin diye ayrı dosya; rol bayrağı
// main.go'da (parseRunModeValue, `if mode.opamp { startOpAMP }`).

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp/opampsrv"
)

// opampRunner — :4320 dinleyicisi + sunucu. nil-safe Shutdown.
type opampRunner struct {
	hs     *http.Server
	srv    *opampsrv.Server
	cancel context.CancelFunc
	spread time.Duration
}

// opampOptionsFromEnv — SAF: env → ayarlar. Tavanlar K2 varsayılanları;
// yalnız rol=opamp pod'unda SIGTERM kapanışı 30 sn'ye yayılır (all modunda
// tek süreç, 2 sn).
func opampOptionsFromEnv(getenv func(string) string, roleName string) opampsrv.Options {
	var o opampsrv.Options
	if n, err := strconv.Atoi(strings.TrimSpace(getenv("COREMETRY_OPAMP_MAX_CONNS"))); err == nil && n > 0 {
		o.MaxConns = n
	}
	if f, err := strconv.ParseFloat(strings.TrimSpace(getenv("COREMETRY_OPAMP_ACCEPT_RATE")), 64); err == nil && f > 0 {
		o.AcceptRate = f
	}
	o.DrainSpread = 2 * time.Second
	if roleName == "opamp" {
		o.DrainSpread = 30 * time.Second
	}
	if d, err := time.ParseDuration(strings.TrimSpace(getenv("COREMETRY_OPAMP_DRAIN_SPREAD"))); err == nil && d >= 0 {
		o.DrainSpread = d
	}
	return o
}

// opampPodID — bağlantının sahibi kimliği: COREMETRY_POD_NAME (Downward
// API) ya da hostname (k8s'te pod adı). Kapsayıcı yeniden başlarsa aynı ad
// döner ve sunucu ilk açılışta kendi adıyla kalmış satırları kapatır.
func opampPodID() string {
	if v := strings.TrimSpace(os.Getenv("COREMETRY_POD_NAME")); v != "" {
		return v
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "opamp-" + strconv.Itoa(os.Getpid())
}

func startOpAMP(ctx context.Context, mode runMode, addr string, store *chstore.Store, c cache.Cache, lock cache.Lock) *opampRunner {
	if addr == "" {
		log.Printf("[opamp] COREMETRY_OPAMP_ADDR kapalı — OpAMP dinleyicisi başlatılmadı")
		return nil
	}
	opt := opampOptionsFromEnv(os.Getenv, mode.name)
	opt.PodID, opt.DB = opampPodID(), store.DatabaseName()
	leader := cache.NewLeaderHolder(lock, opampsrv.SweeperLockKey(opt.DB), cache.LeaderTTL(10*time.Second))
	octx, cancel := context.WithCancel(ctx)
	leader.Start(octx)
	srv := opampsrv.New(store, c, leader, opt)
	srv.Start(octx)
	hs := srv.HTTPServer(addr)
	go func() {
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[opamp] listener on %s: %v", addr, err)
		}
	}()
	log.Printf("[opamp] dinleyici %s%s (pod=%s, db=%s)", addr, opampsrv.Path, opt.PodID, opt.DB)
	return &opampRunner{hs: hs, srv: srv, cancel: cancel, spread: opt.DrainSpread}
}

// Shutdown — yeni bağlantı alınmaz, açık WS'ler yayılarak kapanır, son CH
// boşaltması; ardından döngüler durur.
func (r *opampRunner) Shutdown() {
	if r == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.spread+10*time.Second)
	defer cancel()
	r.srv.Shutdown(ctx)
	_ = r.hs.Shutdown(ctx)
	r.cancel()
}
