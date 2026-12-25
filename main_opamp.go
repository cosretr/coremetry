package main

// main_opamp.go — dilim 1b (docs/agent/opamp-server-design.md K2, K3):
// `opamp` rolünün kablolaması. main.go büyümesin diye ayrı dosya; rol bayrağı
// main.go'da (parseRunModeValue, `if mode.opamp { startOpAMP }`).

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/api"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp/opampsrv"
)

// Kapanış bütçeleri. Chart koruması (charts/coremetry/templates/_helpers.tpl
// coremetry.opamp.validate: grace >= drainSpreadSeconds + opampChartGraceMarginSec)
// bunlara dayanır; TestOpAMPChartGraceMatchesShutdownBudgets ikisini eşler.
const (
	// opampShutdownFlushBudget — WS yayılımından sonra son CH boşaltmasının payı.
	opampShutdownFlushBudget = 10 * time.Second
	// httpShutdownBudget — opamp'tan sonra HTTP / sağlık dinleyicisinin kapanışı.
	httpShutdownBudget = 10 * time.Second
	// opampRoleDrainSpread — opamp rolünün varsayılan yayılımı (chart drainSpreadSeconds).
	opampRoleDrainSpread = 30 * time.Second
	// opampAllDrainSpread — all modu tek süreç, kısa yayılım.
	opampAllDrainSpread = 2 * time.Second
)

// opampChartGraceMarginSec — chart'taki "spread + N" kuralının N'i.
const opampChartGraceMarginSec = int((opampShutdownFlushBudget + httpShutdownBudget) / time.Second)

// withOpAMPOptIn — SAF (operatör kararı 2026-12-15): all modunda OpAMP
// dinleyicisi ve CH/Redis döngüleri yalnız COREMETRY_OPAMP_ENABLED doğruysa
// açılır. opamp rolü her zaman açar; diğer roller hiç açmaz.
func withOpAMPOptIn(m runMode, getenv func(string) string) runMode {
	if m.name == "all" {
		on, err := strconv.ParseBool(strings.TrimSpace(getenv("COREMETRY_OPAMP_ENABLED")))
		m.opamp = err == nil && on
	}
	return m
}

// opampListenerState — SAF: API'nin ajan listesinde bildirdiği dinleyici
// durumu. opamp rolü açık → on; all modunda opt-in yok → off; ayrık kurulumda
// (api / worker … rolü, opamp başka pod'da olabilir) → unknown.
func opampListenerState(m runMode) string {
	switch {
	case m.opamp:
		return api.OpAMPListenerOn
	case m.name == "all":
		return api.OpAMPListenerOff
	}
	return api.OpAMPListenerUnknown
}

// bannerAddr — SAF: açılış afişindeki adres. Yalnız port ya da "her arayüz"
// dinleniyorsa localhost, belirli bir host dinleniyorsa o host.
func bannerAddr(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

// opampRunner — :4320 dinleyicisi + sunucu. nil-safe Shutdown / Ready.
type opampRunner struct {
	hs     *http.Server
	srv    *opampsrv.Server
	cancel context.CancelFunc
	spread time.Duration
	ready  atomic.Bool // dinleyici bağlandı ve drain başlamadı
}

// Ready — /readyz (opamp pod'u): :4320 bağlı ve kapanış başlamadı.
func (r *opampRunner) Ready() bool {
	return r != nil && r.ready.Load()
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
	o.DrainSpread = opampAllDrainSpread
	if roleName == "opamp" {
		o.DrainSpread = opampRoleDrainSpread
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
	// Bağlama eşzamanlı: Ready ancak port gerçekten tutulunca true olur.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("[opamp] listener on %s: %v", addr, err)
	}
	r := &opampRunner{hs: hs, srv: srv, cancel: cancel, spread: opt.DrainSpread}
	r.ready.Store(true)
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[opamp] listener on %s: %v", addr, err)
		}
	}()
	log.Printf("[opamp] dinleyici %s%s (pod=%s, db=%s)", addr, opampsrv.Path, opt.PodID, opt.DB)
	return r
}

// Shutdown — yeni bağlantı alınmaz, açık WS'ler yayılarak kapanır, son CH
// boşaltması; ardından döngüler durur.
func (r *opampRunner) Shutdown() {
	if r == nil {
		return
	}
	r.ready.Store(false) // /readyz 503: endpoint'ten düş, yeni ajan gelmesin
	ctx, cancel := context.WithTimeout(context.Background(), r.spread+opampShutdownFlushBudget)
	defer cancel()
	r.srv.Shutdown(ctx)
	_ = r.hs.Shutdown(ctx)
	r.cancel()
}
