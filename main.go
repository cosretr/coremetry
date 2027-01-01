package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // v0.10.445 — tarayıcı IANA saat dilimi (DST) konteynerde zoneinfo olmasa da çözülsün

	"github.com/cilcenk/coremetry/internal/acache"
	agentpkg "github.com/cilcenk/coremetry/internal/agent"
	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/api"
	"github.com/cilcenk/coremetry/internal/appschema"
	"github.com/cilcenk/coremetry/internal/argocd"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/bizcodes"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chmigrate"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cluster"
	"github.com/cilcenk/coremetry/internal/config"
	"github.com/cilcenk/coremetry/internal/consumer"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/elasticml"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/evaluator"
	"github.com/cilcenk/coremetry/internal/jfrconv"
	"github.com/cilcenk/coremetry/internal/k8sevents"
	"github.com/cilcenk/coremetry/internal/ldap"
	"github.com/cilcenk/coremetry/internal/loginsummary"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcpclient"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/metricsrc"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/monitor"
	"github.com/cilcenk/coremetry/internal/notify"
	"github.com/cilcenk/coremetry/internal/oracle"
	"github.com/cilcenk/coremetry/internal/otlp"
	"github.com/cilcenk/coremetry/internal/pipeline"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemengine"
	"github.com/cilcenk/coremetry/internal/prochard"
	"github.com/cilcenk/coremetry/internal/rag"
	"github.com/cilcenk/coremetry/internal/rollout"
	"github.com/cilcenk/coremetry/internal/selfobs"
	"github.com/cilcenk/coremetry/internal/sre"
	"github.com/cilcenk/coremetry/internal/srenotify"
	"github.com/cilcenk/coremetry/internal/sse"
	"github.com/cilcenk/coremetry/internal/templater"
	"github.com/cilcenk/coremetry/internal/tempo"
	"github.com/cilcenk/coremetry/internal/thanos"
	"github.com/cilcenk/coremetry/internal/topology"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

//go:embed all:frontend/dist
var webFS embed.FS

// Version is stamped at build time via -ldflags="-X main.Version=…".
// The Dockerfile picks up the VERSION build-arg (defaults to a
// `git describe --tags`-style string in CI; "dev" for local
// builds without a tag context). Surfaced on the login page so
// operators can match a running instance to a release tag without
// shelling in.
//
// Resolution order at startup (highest wins):
//
//  1. ldflag (-X main.Version=…) — proper build pipeline. This is
//     baked into the binary at compile time so it can't go stale
//     between rebuilds.
//  2. /app/VERSION file — Dockerfile RUN line writes this from
//     the ARG so even a forgotten ldflag still surfaces.
//  3. Default "dev".
//
// v0.5.394 removed a COREMETRY_VERSION env override because a stale
// env value silently MASKED the real build tag: the login page and
// /api/version reported the override and nothing said so.
//
// v0.9.339 brings it back, operator-requested — but not silently.
// The override sets what is DISPLAYED; the built-in tag is still
// resolved and still reported, and /api/version says when the two
// disagree. That keeps the v0.5.394 incident closed (a stale env can
// no longer pretend to be the image) while giving the operator the
// thing they actually need: a version they can correct from the
// deployment without rebuilding.
//
// BuildVersion is what the image really is: ldflag, then
// /app/VERSION, then "dev". Version is what gets shown.
var Version = "dev"

// BuildVersion is the tag baked into this binary, never overridden.
// Kept separate so an override can be reported AS an override.
var BuildVersion = "dev"

// v0.5.488 — runMode gates which subsystems boot. Single binary,
// four roles: "all" (default; current monolithic behaviour),
// "ingest" (OTLP receivers + CH writers; no background jobs, no
// admin UI), "api" (HTTP API + SSE; no OTLP, no background
// jobs), "worker" (evaluator + anomaly + topology + notifier; no
// OTLP, no UI, must be replicaCount=1 since these jobs are
// leader-elected via Redis lock but a worker pool of 1 saves the
// lock-contention overhead). Helm chart picks monolithic
// (one Deployment, mode=all) vs distributed (three Deployments
// with mode=ingest/api/worker) via values.yaml.
//
// v0.10.1282 — "sre" (AI SRE Faz 0a): araştırma kuyruğunun tüketicisi
// (internal/sre StartDrain). all modu sre'yi İÇERİR (drain süreç içinde);
// worker İÇERMEZ (worker yalnız üretir — StartEnqueuer). Chart'ta always-on
// `<release>-sre` Deployment'ı (deployment.roles.sre).
//
// Older deployments are unchanged: COREMETRY_MODE unset → "all".
//
// Dilim 1b (OpAMP) — "opamp": `:4320/v1/opamp` dinleyicisi, uzun ömürlü ajan
// bağlantıları (docs/agent/opamp-server-design.md K2). Operatör kararı
// (2026-12-15): all modunda opamp OPT-IN — COREMETRY_OPAMP_ENABLED=true
// olmadan dinleyici ve CH/Redis döngüleri başlamaz (main_opamp.go
// withOpAMPOptIn). opamp rolü her zaman açar. Chart: deployment.roles.opamp.
type runMode struct {
	ingest, api, worker, agent, sre, opamp bool
	name                                   string
}

// headless — yalnız sre ve/veya opamp rolü: tohumlama / preset / retention /
// HTTP API atlanır, :8088'de yerine küçük sağlık sunucusu (main_sre.go).
func (m runMode) headless() bool {
	return (m.sre || m.opamp) && !m.ingest && !m.api && !m.worker && !m.agent
}

// parseRunModeValue — SAF: COREMETRY_MODE değeri → rol bayrakları.
func parseRunModeValue(s string) (runMode, error) {
	m := strings.ToLower(strings.TrimSpace(s))
	switch m {
	case "", "all":
		// opamp burada kapalı; all için opt-in parseRunMode'da (withOpAMPOptIn).
		return runMode{ingest: true, api: true, worker: true, agent: true, sre: true, name: "all"}, nil
	case "ingest":
		return runMode{ingest: true, name: "ingest"}, nil
	case "api":
		return runMode{api: true, name: "api"}, nil
	case "worker":
		return runMode{worker: true, name: "worker"}, nil
	case "agent":
		return runMode{agent: true, name: "agent"}, nil
	case "sre":
		return runMode{sre: true, name: "sre"}, nil
	case "opamp":
		return runMode{opamp: true, name: "opamp"}, nil
	default:
		return runMode{}, fmt.Errorf("invalid COREMETRY_MODE=%q (must be one of: all, ingest, api, worker, agent, sre, opamp)", m)
	}
}

func parseRunMode() runMode {
	m, err := parseRunModeValue(os.Getenv("COREMETRY_MODE"))
	if err != nil {
		log.Fatalf("%v", err)
	}
	return withOpAMPOptIn(m, os.Getenv)
}

// buildAcachePolicy resolves the autocomplete-cache cardinality policy
// (v0.8.80). Operators tune which attribute keys keep ranked values vs. an
// approximate HLL count via two optional CSV envs; unset → the OTel-shaped
// DefaultPolicy. New attributes are a config change, never a code change.
//
//	COREMETRY_ACACHE_LOWCARD_KEYS  — keep top-N ranked values (e.g. http.route)
//	COREMETRY_ACACHE_HIGHCARD_KEYS — HLL count only (e.g. k8s.pod.name)
func buildAcachePolicy() acache.Policy {
	low := splitCSVEnv("COREMETRY_ACACHE_LOWCARD_KEYS")
	high := splitCSVEnv("COREMETRY_ACACHE_HIGHCARD_KEYS")
	if len(low) == 0 && len(high) == 0 {
		return acache.DefaultPolicy()
	}
	return acache.NewStaticPolicy(low, high, acache.CardHLL)
}

// splitCSVEnv reads a comma-separated env var into a trimmed, empties-dropped
// slice (nil when unset).
func splitCSVEnv(name string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func init() {
	if Version == "" || Version == "dev" {
		// Try a few well-known paths — image puts it at /app/VERSION;
		// CWD-based dev builds may have it next to the binary.
		for _, p := range []string{"/app/VERSION", "VERSION", "VERSION.txt"} {
			if b, err := os.ReadFile(p); err == nil {
				v := strings.TrimSpace(string(b))
				if v != "" {
					Version = v
					break
				}
			}
		}
	}
	// Whatever we resolved above IS the build identity — record it before
	// any override can touch it.
	BuildVersion = Version

	// v0.9.339 — COREMETRY_VERSION overrides what is DISPLAYED.
	// BuildVersion above is untouched, so /api/version can report both and
	// flag the disagreement; a stale env can annoy, but it can no longer
	// pass itself off as the image (the v0.5.394 failure).
	if v := strings.TrimSpace(os.Getenv("COREMETRY_VERSION")); v != "" {
		Version = v
	}
}

// runCHSubcommand backs `coremetry ch [--config <path>] "<SQL>"`: load the
// config, run the query against the configured ClickHouse, print tab-separated
// rows, exit. Never starts the server / migrations.
func runCHSubcommand(args []string) {
	fs := flag.NewFlagSet("ch", flag.ExitOnError)
	cfgPath := fs.String("config", "config.yaml", "path to config file")
	_ = fs.Parse(args)
	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, `usage: coremetry ch [--config <path>] "<SQL>"`)
		os.Exit(2)
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("ch: load config: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := chstore.RunQuery(ctx, cfg.ClickHouse, strings.Join(rest, " "), os.Stdout); err != nil {
		log.Fatalf("ch: %v", err)
	}
}

// maintNoticeDrainBudget — kapanışta bakım sonrası bildirim döngüsü için süre;
// SIGTERM'den sayılır, öteki kapanış adımlarıyla aynı anda işler.
const maintNoticeDrainBudget = 20 * time.Second

// waitMaintNotices — döngü bitene ya da süre dolana kadar bekler; done nil =
// bu rolde döngü yok. false = süre doldu.
func waitMaintNotices(done <-chan struct{}, budget <-chan time.Time) bool {
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-budget:
		return false
	}
}

func main() {
	jfrconv.RunChildIfRequested() // çocuk süreçse JFR çevirir ve çıkar

	// `coremetry ch "<SQL>"` — run a one-off query against the CONFIGURED
	// ClickHouse from inside the pod and print tab-separated rows, then exit.
	// A built-in alternative to bundling a 460 MB clickhouse-client: it reuses
	// the running config's hosts/auth/database, so on an external CH the
	// operator doesn't re-enter the seed list or credentials. Intercepted
	// before flag parsing because `ch` is a positional subcommand, not a flag.
	//   kubectl exec deploy/coremetry -- ./coremetry ch "SELECT count() FROM spans"
	if len(os.Args) > 1 && os.Args[1] == "ch" {
		runCHSubcommand(os.Args[2:])
		return
	}

	cfgPath := flag.String("config", "config.yaml", "Path to config file")

	// Phase-2 migration flags. When --migrate-from is set, run a
	// one-shot day-partitioned bulk copy from a remote single-node
	// CH into this Coremetry's own ClickHouse (typically the new
	// cluster), then exit. The web server is NOT started.
	migrateFrom := flag.String("migrate-from", "", "Source ClickHouse addr for one-shot data migration (e.g. 'old-ch:9000'). When set, runs migration and exits.")
	migrateDB := flag.String("migrate-db", "coremetry", "Source CH database for migration")
	migrateUser := flag.String("migrate-user", "default", "Source CH user for migration")
	migratePass := flag.String("migrate-pass", "", "Source CH password for migration")
	migrateTables := flag.String("migrate-tables", "spans,logs,metric_points,profiles", "Comma-separated tables to migrate")
	migrateDays := flag.Int("migrate-days", 30, "Number of trailing days to migrate")
	// Init-container mode: run schema migration only and exit.
	// Designed for multi-replica deployments where every web pod
	// trying to migrate concurrently causes ZK / DDL races. Run
	// this once as a Job or initContainer; web pods still run the
	// idempotent migrate() on boot (there is NO skip env — v0.10.629).
	migrateOnly := flag.Bool("migrate-only", false, "Run ClickHouse schema migration only, then exit. Use as a Kubernetes initContainer / one-shot Job before web pods roll out.")
	// DESTRUCTIVE: drops the configured CH database (every table:
	// spans, logs, metrics, dashboards, audit log, anomaly history,
	// users, …) and exits. Designed for the Helm pre-install /
	// pre-upgrade hook so an operator pointing at an existing
	// external CH can re-deploy "as if from scratch". Honours
	// COREMETRY_CH_RESET_SCHEMA=1 as an env-var alias for ergonomic
	// container args. Idempotent — DROP DATABASE IF EXISTS.
	resetSchema := flag.Bool("reset-schema", false, "DROP the configured CH database and exit. Destroys ALL coremetry data — use only for fresh install hooks.")
	flag.Parse()
	// The --reset-schema FLAG is a one-shot Job (drop + exit; the Helm
	// pre-install hook). The COREMETRY_CH_RESET_SCHEMA ENV is set on the
	// long-running Deployment, so it must drop THEN boot normally to recreate
	// — exiting there just restarts into another drop (CrashLoopBackOff, DB
	// never recreated; v0.8.207 operator-reported). resetViaEnv distinguishes
	// the two so the env path falls through to chstore.New().
	resetViaEnv := false
	if v := os.Getenv("COREMETRY_CH_RESET_SCHEMA"); v == "1" || v == "true" {
		*resetSchema = true
		resetViaEnv = true
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	mode := parseRunMode()
	log.Printf("[mode] running as role=%s (ingest=%v api=%v worker=%v sre=%v opamp=%v)",
		mode.name, mode.ingest, mode.api, mode.worker, mode.sre, mode.opamp)
	// v0.10.966 — PR_SET_DUMPABLE=0 HER rolde: runbook bash adımı (agent/all)
	// ve MCP stdio sunucuları (her rol) aynı uid ile koşar; dumpable süreçte
	// `cat /proc/$PPID/environ` env allowlist'ini atlatıp JWT secret'ı ve CH
	// parolasını okurdu. `kubectl exec -- env` etkilenmez.
	if err := prochard.DisableDumpable(); err != nil {
		log.Printf("[prochard] WARNING PR_SET_DUMPABLE=0 failed: %v — same-uid child processes can read /proc/1/environ", err)
	} else if prochard.Supported {
		log.Printf("[prochard] dumpable=0: /proc/<pid>/environ, mem and fd closed to same-uid child processes")
	}
	// v0.10.970 — runbook yalıtımı v2, YALNIZ ÖLÇÜM: Landlock ABI'si ya da tipli
	// neden + çekirdek + seccomp modu. Kural seti kurulmaz, süreç kısıtlanmaz;
	// satır docs/plans/runbook-isolation-v2.md kararının prod girdisidir.
	log.Printf("[prochard] landlock: %s", prochard.ProbeLandlock())

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// v0.6.42 — self-observability. Boots an OTel SDK (traces +
	// metrics) when COREMETRY_SELF_OBS_OTLP_ENDPOINT is set,
	// emitting under service.name = "coremetry-<mode>". Frontend
	// traceparent propagation works once the api role has
	// otelhttp.NewHandler wrapping the mux (see api.NewServer
	// below). Skip on ingest mode to avoid self-loop: spans about
	// receiving spans would re-enter the ingester and amplify.
	selfobsMode := mode.name
	if mode.ingest && !mode.api && !mode.worker {
		// pure-ingest pod: leave the SDK off entirely.
		_ = os.Setenv("COREMETRY_SELF_OBS_OTLP_ENDPOINT", "")
	} else if mode.name == "all" && strings.TrimSpace(os.Getenv("COREMETRY_SELF_OBS_OTLP_ENDPOINT")) == "" {
		// v0.8.218 — self-observability ON by default in monolithic mode: when
		// the operator sets no endpoint, point it at the pod's OWN OTLP receiver
		// so a single-binary install observes itself with zero config. Only in
		// `all` mode (which runs the receiver locally); api/worker-only pods have
		// no local receiver and pure-ingest is excluded above. The default
		// sampler (0.1) bounds the tiny self-loop where tracing the ingest INSERT
		// re-emits a span. Operators ship to an external collector by setting the
		// env explicitly.
		_ = os.Setenv("COREMETRY_SELF_OBS_OTLP_ENDPOINT", selfObsDefaultEndpoint(cfg.Listen.GRPC))
	}
	selfobsShutdown := selfobs.Init(ctx, selfobsMode, Version)
	// v0.10.1422 — OTLP/gRPC alıcısının rpc.server.duration'ı (kanca; otlp
	// paketi selfobs'a bağlanmaz — grpc_metrics.go).
	otlp.SetRPCServerObserver(selfobs.RecordRPCServer)
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		_ = selfobsShutdown(sctx)
	}()

	// v0.8.562 — bind the HTTP port and answer probes BEFORE the CH boot.
	// The full API server only starts listening after chstore.New()
	// finishes connecting + migrating, which on a multi-host external
	// Distributed cluster is tens of seconds of ON CLUSTER DDL — and with
	// several pods booting at once, the ones queued behind the DDL lock
	// take longest. During that whole window the port was CLOSED, so any
	// liveness probe without a generous startupProbe saw connection
	// refused and killed the pod at its budget (operator-reported on
	// v0.8.559: some pods ready, others CrashLoopBackOff — the lucky vs
	// queued split). The boot listener answers /livez 200 ("process
	// alive" — true) and everything else 503 ("not ready" — also true,
	// keeps readiness down so no traffic routes here), then hands the
	// port to the real server. The hand-off closes and rebinds the
	// listener; the microsecond gap is far below any probe's
	// failureThreshold and keeps api.Server's lifecycle untouched.
	bootSrv := &http.Server{Addr: cfg.Listen.HTTP, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/livez" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok (booting)"))
			return
		}
		w.Header().Set("Retry-After", "5")
		http.Error(w, "coremetry is booting (schema migrations in progress)", http.StatusServiceUnavailable)
	})}
	go func() {
		if err := bootSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			// Port taken = misconfiguration; failing now beats failing
			// after a full CH boot with the same error.
			log.Fatalf("[boot] health listener on %s: %v", cfg.Listen.HTTP, err)
		}
	}()
	log.Printf("[boot] health listener up on %s — /livez=200, rest=503 until boot completes", cfg.Listen.HTTP)
	stopBootListener := func() {
		sctx, scancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer scancel()
		_ = bootSrv.Shutdown(sctx)
	}

	// Reset-schema runs BEFORE chstore.New() — that constructor
	// opens a connection to the target database and re-runs every
	// migration, which would defeat the whole point of dropping.
	// We open our own setup connection, drop, exit. The next pod
	// (the regular coremetry container, not this Job) will boot
	// normally and recreate everything.
	if *resetSchema {
		log.Printf("[reset-schema] DESTRUCTIVE: about to drop database %q on %s", cfg.ClickHouse.Database, cfg.ClickHouse.Addr)
		if err := chstore.ResetSchema(ctx, cfg.ClickHouse); err != nil {
			log.Fatalf("[reset-schema] %v", err)
		}
		if resetExitsAfterDrop(resetViaEnv) {
			// --reset-schema flag = one-shot Job: drop + exit, the regular
			// Deployment pod boots next and recreates the schema.
			return
		}
		// COREMETRY_CH_RESET_SCHEMA env on a long-running Deployment: fall
		// through to chstore.New() below so THIS pod recreates the schema and
		// runs. Exiting here would just restart into another drop forever.
		log.Printf("[reset-schema] database dropped — continuing boot to recreate it. " +
			"⚠️  REMOVE COREMETRY_CH_RESET_SCHEMA now, or every pod restart will wipe all data.")
	}

	// ── ClickHouse ────────────────────────────────────────────────────────────
	// v0.8.353 (HA audit yellow) — bounded connect retry instead of instant
	// Fatalf. A CH outage used to CrashLoopBackOff every pod: after the
	// outage ended, kubelet's backoff (up to 5m) kept the fleet dark for
	// minutes MORE, and with maxUnavailable:0 a concurrent rollout could
	// leave zero ready pods (the otelcol zero-addresses shape). We retry
	// inside the startupProbe budget (10s×30 = 5m, v0.8.339) and leave
	// ~1m of headroom for schema migrations after the connect succeeds.
	var store *chstore.Store
	{
		deadline := time.Now().Add(4 * time.Minute)
		attempt := 0
		for {
			attempt++
			var cherr error
			store, cherr = chstore.New(cfg.ClickHouse, cfg.Retention)
			if cherr == nil {
				if attempt > 1 {
					log.Printf("[chstore] connected after %d attempts", attempt)
				}
				break
			}
			if time.Now().After(deadline) {
				log.Fatalf("clickhouse (gave up after %d attempts over 4m): %v\n\nMake sure ClickHouse is running:\n  docker run -d --name coremetry-ch -p 9000:9000 -p 8123:8123 clickhouse/clickhouse-server:24.8-alpine", attempt, cherr)
			}
			log.Printf("[chstore] connect attempt %d failed (%v) — retrying in 10s", attempt, cherr)
			time.Sleep(10 * time.Second)
		}
	}
	defer store.Close()

	// Init-container mode: chstore.New() above already ran every
	// schema migration. We're done — exit cleanly so a Kubernetes
	// Job / initContainer can mark itself complete and the web
	// rollout can proceed. Web pods then run with their own
	// chstore.New() but the migrations are idempotent (CREATE
	// TABLE IF NOT EXISTS, ALTER … IF NOT EXISTS) so concurrent
	// no-ops are safe; this flag is the recommended path at scale
	// to avoid ZooKeeper / Keeper DDL races on Replicated tables.
	if *migrateOnly {
		log.Printf("[migrate-only] schema migration complete, exiting")
		return
	}

	// One-shot migration: copy historical data from the source CH
	// into the local cluster, then exit. The destination schema
	// has already been created by chstore.New() above (which ran
	// migrate() — possibly into Distributed-CH mode if cluster_name
	// is set in config).
	if *migrateFrom != "" {
		runMigration(ctx, store, *migrateFrom, *migrateDB, *migrateUser, *migratePass, *migrateTables, *migrateDays)
		return
	}

	// ── Batch consumers ───────────────────────────────────────────────────────
	// v0.5.488 — only ingest-role pods Start() the OTLP receivers and
	// the associated batch consumers. Consumer objects are still
	// constructed on api/worker pods (with zero-config) so that
	// api.NewServer can take a non-nil Ingester and the stats
	// endpoints (/admin/stats, /api/health queue depths) don't need
	// to nil-check every accessor — they just read 0 on a pod that
	// didn't start the receivers.
	opts := consumer.Options{
		BatchSize:     cfg.Ingestion.BatchSize,
		BufferSize:    cfg.Ingestion.BufferSize,
		FlushInterval: cfg.Ingestion.FlushInterval,
		Workers:       cfg.Ingestion.Workers,
		// v0.8.355 (HA 🟡#1) — byte budget alongside the item cap: fat
		// log bodies during a CH stall used to grow 5×500k items into
		// multi-GB and OOMKill the pod (losing EVERYTHING uncounted).
		ByteBudget: int64(cfg.Ingestion.ByteBudgetMB) * 1024 * 1024,
	}
	spanConsumer := consumer.NewSized("spans", opts, chstore.SpanApproxBytes, store.InsertSpans)
	logConsumer := consumer.NewSized("logs", opts, chstore.LogApproxBytes, store.InsertLogs)
	metricConsumer := consumer.NewSized("metrics", opts, chstore.MetricPointApproxBytes, store.InsertMetrics)
	// v0.8.328 — OTLP metric exemplars (cross-signal pivot). Same batching
	// machinery + flush cadence as the metric rows they arrived with.
	exemplarConsumer := consumer.NewSized("exemplars", opts, chstore.ExemplarRowApproxBytes, store.InsertExemplars)
	// v0.8.329 — OTel span links (cross-signal pivot Phase 1b). Same batching
	// machinery + flush cadence as the spans they arrived with; rows land in
	// span_links and fan into span_links_reverse via its MV.
	spanLinkConsumer := consumer.NewSized("span_links", opts, chstore.SpanLinkRowApproxBytes, store.InsertSpanLinks)
	// server_logs — sunucu ajanı loglarının ayrı tüketicisi; anahtar
	// (ingest.server_logs) kapalıyken boşta durur (otlp/server_log_guard.go).
	serverLogConsumer := otlp.NewServerLogConsumer(cfg.Ingestion.FlushInterval, config.ServerLogsWorkers, store.InsertServerLogs)
	// v0.8.336 (HA audit H1) — consumers run on their OWN context, NOT the
	// signal ctx: the drain must begin only AFTER the OTLP servers stop
	// accepting. On the signal ctx the loops started draining at SIGTERM
	// while gRPC/HTTP kept ACKing new Exports into channels nobody read —
	// silent, uncounted loss on every deploy.
	pipeCtx, pipeCancel := context.WithCancel(context.Background())
	defer pipeCancel()
	if mode.ingest {
		spanConsumer.Start(pipeCtx)
		logConsumer.Start(pipeCtx)
		metricConsumer.Start(pipeCtx)
		exemplarConsumer.Start(pipeCtx)
		spanLinkConsumer.Start(pipeCtx)
		serverLogConsumer.Start(pipeCtx)
		// v0.10.767 — ingest_ledger (Faz B): bu podun span sayaç deltaları
		// dakikada bir CH'ye; Trace hattı sağlığı filo toplamını buradan
		// okur. Sinyal ctx'i: SIGTERM'de son örnek yazılıp durur — kapanış
		// ile drain arasında kabul edilen birkaç saniye defter dışı kalır,
		// mutabakatın 10 dk yerleşme payı bunu yutar.
		ledgerPod, _ := os.Hostname()
		go store.StartIngestLedger(ctx, "spans", ledgerPod, func() chstore.IngestCounters {
			return chstore.IngestCounters{Accepted: spanConsumer.Accepted(), Dropped: spanConsumer.Dropped(), WriteFailed: spanConsumer.WriteFailed()}
		})
	}

	// ── OTLP ingester ─────────────────────────────────────────────────────────
	// grpcHandle stays nil on non-ingest roles; GRPCHandle.Shutdown is
	// nil-safe, so the ordered teardown below needs no role branching.
	var grpcHandle *otlp.GRPCHandle
	// otlpHTTPHandle stays nil on non-ingest roles / when the dedicated
	// OTLP/HTTP listener is disabled; HTTPHandle.Shutdown is nil-safe (v0.9.168).
	var otlpHTTPHandle *otlp.HTTPHandle
	ing := otlp.NewIngester(spanConsumer, logConsumer, metricConsumer)
	ing.SetExemplars(exemplarConsumer)
	// require_trace_context default true — a stored exemplar exists to be
	// clicked through to its trace (v0.8.328).
	ing.SetExemplarPolicy(cfg.Exemplars.RequireTraceContext)
	ing.SetExemplarCap(cfg.Exemplars.MaxPerSeriesPerMinute)
	// v0.8.329 — span links: no policy knob (an empty/all-zero linked trace
	// id is malformed per OTel spec, always dropped + counted).
	ing.SetSpanLinks(spanLinkConsumer)
	ing.SetServerLogs(serverLogConsumer)

	// ── Autocomplete cache (acache, v0.8.80) ──────────────────────────────────
	// Redis-backed picker facets (service / operation / attribute-value names)
	// populated from the ingest path and read by the picker endpoints in
	// microseconds. Empty redis.url → a no-op store (pickers stay on CH). The
	// flusher only runs where spans land (ingest / all); api pods read-only.
	acStore, acErr := acache.NewStoreFromURL(cfg.Redis.URL, acache.Options{Policy: buildAcachePolicy()})
	if acErr != nil {
		log.Printf("[acache] %v — autocomplete cache disabled until Redis answers", acErr)
		acStore.Reprobe(ctx, 15*time.Second) // v0.10.2226 (R0, G7)
	} else if acStore.Enabled() {
		log.Printf("[acache] ready — picker autocomplete served from Redis")
	}
	ing.SetAutocomplete(acStore)
	if mode.ingest {
		acStore.Start(ctx)
	}

	// ── Ingest-time pipeline (v0.5.263; in-binary head sampling removed
	// v0.8.73) ──
	// Operator-defined drop / enrich rules. pipeline + gRPC live on ingest
	// pods only; api/worker pods don't see incoming spans. Coremetry now
	// stores 100% of the spans it RECEIVES — sampling, when wanted, is done
	// at the collector (the sample-to-Coremetry / 100%-to-Tempo split).
	// v0.10.259 (perf §7 madde 3) — TEK ayar yenileyici: 13 servisin 30 s'lik
	// LoadPersisted döngüsü tek tikte, tek FINAL okumayla (SettingsSnapshot
	// ctx'te; Store.GetSetting oradan cevaplar). Ölçüldü: 224 okuma/5 dk,
	// ~1 s/sorgu lokal. appschema 5 dk'lık kendi döngüsünde kalır.
	cfgRefresh := chstore.NewSettingsRefresher(store, 30*time.Second)
	// Problem motorunun kipi her rolde okunur: Problems listesi (api) eski satırları
	// ona göre gizler, notify ona göre susar; ayarı okumayan süreç motoru kapalı sanar.
	// Değerlendiriciden önce: kip bilinmeden gönderilen ilk açılış iki kez giderdi.
	store.LoadProblemEngine(ctx)
	cfgRefresh.Add("problem-engine", func(ctx context.Context) error { store.LoadProblemEngine(ctx); return nil })
	// v0.10.2430 — upstream-sampling weight rules (system_settings
	// ingest.sampling): ingest pods stamp spans.sample_weight, the api pod
	// serves the admin card. Every role loads it; default off.
	if err := store.LoadIngestSampling(ctx); err != nil {
		log.Printf("[ingest-sampling] load persisted settings: %v", err)
	}
	cfgRefresh.Add("ingest-sampling", store.LoadIngestSampling)
	// Sunucu logları anahtarı — StartGRPC'den ÖNCE (yoksa ilk kayıtlar `logs`'a
	// gider); ingest podları admin PUT'unu bu yenileyiciden öğrenir.
	if err := store.LoadServerLogs(ctx); err != nil {
		log.Printf("[server-logs] load persisted settings: %v", err)
	}
	cfgRefresh.Add("server-logs", store.LoadServerLogs)
	// Kubernetes olayları anahtarı + tablo yoklaması: işçi okumayı, api podları
	// pod sayfasının cevabını buna göre kurar.
	if err := store.LoadK8sEvents(ctx); err != nil {
		log.Printf("[k8s-events] load persisted settings: %v", err)
	}
	cfgRefresh.Add("k8s-events", store.LoadK8sEvents)
	// v0.10.2435 — weighted-MV coverage markers (sampling-weight Phase 2):
	// readers switch to weighted states only for buckets after them.
	if err := store.LoadWeightedSince(ctx); err != nil {
		log.Printf("[sampling-weight] load coverage markers: %v", err)
	}
	cfgRefresh.Add("sampling-weighted-since", store.LoadWeightedSince)
	pipelineEng := pipeline.New()
	if mode.ingest {
		// Loads its rule set from system_settings at boot; admin PUTs through
		// /api/admin/pipeline-rules re-persist + immediately apply. Load
		// failure is non-fatal (empty rule set → engine is a no-op).
		if err := pipelineEng.LoadPersisted(ctx, store); err != nil {
			log.Printf("[pipeline] load persisted: %v", err)
		}
		cfgRefresh.Add("pipeline", func(ctx context.Context) error { return pipelineEng.LoadPersisted(ctx, store) })
		pipelineEng.LogStats()
		ing.SetPipeline(pipelineEng)

		// ── gRPC server ───────────────────────────────────────────────
		var gerr error
		grpcHandle, gerr = otlp.StartGRPC(cfg.Listen.GRPC, ing)
		if gerr != nil {
			// A dead OTLP listener on an ingest pod is not a degraded
			// mode — fail loud so the orchestrator restarts us.
			log.Fatalf("[grpc] %v", gerr)
		}

		// ── Dedicated OTLP/HTTP server (:4318, plain HTTP) ──
		// v0.9.168 — a standalone OTLP/HTTP listener on the OTel-convention
		// port, separate from the Web UI/REST on :8088. Serves ONLY /v1/*
		// (no UI, no auth), so cross-cluster collectors push OTLP/HTTP without
		// reaching the login-gated UI. Speaks PLAIN HTTP — TLS is terminated at
		// the edge (OpenShift Route edge termination / Ingress / LB), never
		// in-binary. Empty addr disables it (OTLP/HTTP still answers on :8088).
		if cfg.Listen.OTLPHTTP != "" {
			var herr error
			otlpHTTPHandle, herr = otlp.StartHTTP(cfg.Listen.OTLPHTTP, ing)
			if herr != nil {
				log.Fatalf("[otlp-http] %v", herr)
			}
		}
	}

	// ── Cache + distributed lock (optional) ───────────────────────────────────
	// When redis.url is empty we get a Noop pair: zero caching + an
	// always-leader lock so background workers still run on this single
	// instance.
	cacheImpl, lockImpl := cache.NewNoop()
	redisConnected := false
	if cfg.Redis.URL != "" {
		c, l, err := cache.New(cfg.Redis.URL)
		if err != nil {
			// v0.10.2226 (Redis R0, K1) — always-leader Noop değil: boot,
			// çalışma anındaki Redis kesintisiyle aynı kuralı görür (alarm
			// yolu açık geçer, ağır yazıcılar durur; cache.LeaderPolicy).
			lockImpl = cache.NewUnavailableLock()
			log.Printf("[cache] redis unavailable — running without cache; leader rule = degraded (alert path fail-open, heavy writers fail-closed): %v", err)
		} else {
			cacheImpl, lockImpl = c, l
			redisConnected = true
			log.Printf("[cache] redis ready at %s", cfg.Redis.URL)
		}
	}
	// v0.8.341 (H4) — switchable indirection, wired ALWAYS. Every consumer
	// below (LeaderHolders, evaluator, anomaly, retention, SSE bridge,
	// cluster membership, api.Server) captures its Cache/Lock at
	// construction; wrapping here lets the Redis re-probe (started after srv
	// exists, below) hot-swap the real impls in after a failed boot ping —
	// pre-fix, a 3s Redis blip at boot condemned the pod to Noop
	// always-leader for its LIFETIME (N pods × duplicate workers, dead L2).
	// Healthy boots wrap the real impl from the start: behavior is
	// unchanged, cost is one atomic pointer load per call.
	cacheSw := cache.NewSwitchableCache(cacheImpl)
	lockSw := cache.NewSwitchableLock(lockImpl)
	// v0.10.2227 (Redis R1) — redis.keys / redis.evicted_keys selfobs (K3:
	// maxmemory tahliyesi görünür). Noop'ta gözlem yok.
	selfobs.RegisterRedisGauges(func(ctx context.Context) (int64, int64, error) {
		if cache.IsNoop(cacheSw) {
			return 0, 0, cache.ErrRedisUnavailable
		}
		st, err := cacheSw.Stats(ctx)
		return st.Keys, st.EvictedKeys, err
	})
	cacheImpl, lockImpl = cacheSw, lockSw
	// Kontrol düzlemi FINAL okumaları (saved_views / runbook_executions /
	// monitors / system_settings) nesil sayaçlı önbellekte (chstore
	// ctlcache.go). Redis tanımlı ama düşükse (Noop) okumalar CH'ye gider.
	store.SetControlPlaneCache(cacheSw, cfg.Redis.URL != "")
	// v0.8.212 — multi-pod HA hazard: Redis was configured (operator wants a
	// distributed leader lock) but the connection failed, so this pod runs the
	// always-leader Noop. In a multi-pod deployment EVERY pod becomes leader →
	// alerts / notifications / topology aggregation / retention run DUPLICATED.
	// Loud boot warning + a /admin/stats flag (SetLockDegraded below).
	lockDegraded := isLockDegraded(cfg.Redis.URL != "", redisConnected)
	// v0.10.982 — canlı degraded bayrağı: Redis yeniden bağlanınca (reprobe)
	// LeaderTTL(1 dk) pay sonra düşer (holder'lar takası bir kalp atışı sonra
	// fark eder); rollout dedektörü bu sürede her tik durumu CH'den tazeler.
	lockDegradedNow := cache.NewDegradedFlag(lockDegraded)
	if lockDegraded {
		log.Printf("[leader] WARNING: COREMETRY_REDIS_URL is set but Redis is unreachable — " +
			"after one lease TTL the alert path (evaluator, anomaly, exception notifier) runs on EVERY " +
			"replica (idempotent) and heavy background writers (retention, aggregation, entity sync, " +
			"rollout, LLM workers) PAUSE. Restore Redis so exactly one pod holds leadership.")
	}

	// ── Notifier (SMTP-driven email; slack/webhook stubs) ────────────────────
	notifier := notify.New(store)
	notifier.SetSMTPCacheTTL(cfg.Background.SMTPCacheTTL)
	// v0.10.748 — incident açılış/çözüm bildirimi: dört yaşam döngüsü yolu
	// (otomatik korelasyon, manuel açılış, kademeli/manuel çözüm) store'daki
	// tek boğazdan (AppendIncidentLifecycle) bu kancaya düşer.
	store.SetIncidentLifecycleHook(notifier.IncidentLifecycle)
	// Deep-link base URL — set via COREMETRY_PUBLIC_URL or
	// config.yaml. When configured, every problem / anomaly
	// notification body includes a clickable "Open in
	// Coremetry" link so the recipient lands on the relevant
	// detail page in one tap.
	notifier.SetPublicURL(cfg.PublicURL)
	// CoSRE Faz C1 — bildirime araştırma özeti (sre_agent.notifySummary).
	notifier.SetInvestigationLookup(srenotify.Lookup(store))
	notifier.SetDedupCache(cacheImpl) // v0.10.2231 (Redis R5): filo geneli tekrar tabanı; hata = gönder

	// ── SSE event broker (in-process pub/sub) ────────────────────────────────
	// Producers: evaluator, anomaly detector. Consumers: every
	// browser tab open on /problems, /anomalies, /incidents.
	// The broker auto-fans events to subscribers; React Query
	// invalidates the relevant cache key when the client receives
	// a kind=problem.* / anomaly.* event, so a state change reaches
	// the UI in <1s instead of waiting up to 30s for the next
	// poll.
	bus := sse.NewBroker()
	notifier.SetEventBus(bus)
	// v0.6.3 — cross-pod SSE bridge. Without this, a worker pod's
	// problem.open event would only reach browsers connected to
	// that same pod (which is never — workers don't take traffic).
	// Passing cacheImpl works for Noop (publishes go to /dev/null,
	// no harm) AND for the Redis-backed cache (real PUBLISH +
	// SUBSCRIBE across the fleet).
	bus.SetBridge(cacheImpl)
	bus.StartBridge(ctx)

	// v0.5.488 — background workers (evaluator/anomaly/correlator/
	// monitor/topology/elastic-ml/exception-refresher) only run on
	// worker-role pods. Each is already lock-gated via Redis so
	// running them on every pod in a monolithic deploy was wasted
	// work; in distributed deploy they live exclusively in the
	// dedicated worker Deployment (replicaCount=1, no leader
	// contention).
	//
	// evalr is hoisted out of the guard so SetLogs below can attach
	// the resolved log store regardless of mode. Non-worker modes
	// construct it but never Start() — keeps the wiring symmetric.
	evalr := evaluator.New(store, time.Minute, lockImpl, notifier)
	// v0.10.2280 (entity grafı S3) — "sık tekrar eden" kuralının GÖLGE kararı
	// bildirim gölgesine ayrı satır olarak yazılır; gönderim değişmez.
	notifier.SetFrequentShadow(evalr)
	// v0.10.2341 (entity grafı S4) — sonradan bağlanan küme üyesinin tutma
	// kaynağı; yalnız chstore.ProblemGraphMergeEnforced() açıkken sorulur.
	notifier.SetMergeHold(evalr)
	// v0.10.2473 — servisler arası Problem birleştirmesinin görünüm kipi
	// (problem_graph_merge: off | shadow | on, varsayılan on). Evaluator
	// Start'tan ÖNCE hidrate edilir: kayıtlı `off` / `shadow` ilk tikten
	// itibaren geçerli; her pod 30 sn'de bir yeniler. Bildirim tutmasını
	// DEĞİŞTİRMEZ (o yol yukarıdaki kod sabitinde).
	store.LoadProblemGraphMerge(ctx)
	cfgRefresh.Add("problem-graph-merge", func(ctx context.Context) error { store.LoadProblemGraphMerge(ctx); return nil })
	// v0.8.354 — sustain/cooldown stamps write-through to Redis so a leader
	// failover (or every maxUnavailable:0 deploy) no longer resets ForSec
	// clocks / punches CooldownSec holes. cacheImpl is the Switchable, so
	// the v0.8.344 Noop→Redis hot-swap applies transparently.
	evalr.SetStampCache(cacheImpl)
	// v0.9.550 — kalp atışına binary kimliği gömülür; bir dağıtım
	// sonrası eski pod'un bıraktığı bayat kaydı taze sanmamak için.
	evalr.SetVersion(BuildVersion)
	// v0.10.1489 — alarm kurallarının VM kaynağı: süreç başına TEK okuyucu,
	// evaluator + Alerts önizlemesi/taban önerisi paylaşır (önizleme = canlı
	// karar). Start'tan ÖNCE takılır; VM bağlantısı aşağıda SetVM (atomik).
	alertVM := anomaly.NewAlertVMReader(store.AnomalySensitivity)
	evalr.SetAlertVM(alertVM)
	var anomDet *anomaly.Detector // v0.10.891 — heap kaynağı vmSvc'den sonra takılır
	if mode.worker {
		// ── Alert evaluator (background — opens & resolves problems) ─────
		go evalr.Start(chstore.WithQueryTag(ctx, "worker:evaluator")) // v0.10.254 — log_comment

		// ── Anomaly detector (Watchdog-style baseline check) ────────────
		// v0.10.891 — heap bandı fazının kaynağı (VM/CH) aşağıda vmSvc kurulunca
		// takılır (atomik setter, Start sonrası güvenli); önbellek burada.
		anomDet = anomaly.New(store, cfg.Background.AnomalyInterval, lockImpl, notifier)
		anomDet.SetHeapCache(cacheImpl)
		go anomDet.Start(chstore.WithQueryTag(ctx, "worker:anomaly"))

		// ── Synthetic monitor runner (HTTP probes + heartbeat absence) ──
		go monitor.New(store, notifier, lockImpl).Start(chstore.WithQueryTag(ctx, "worker:monitor"))

		// ── Exception inbox refresher ───────────────────────────────────
		go runExceptionRefresher(chstore.WithQueryTag(ctx, "worker:exceptions"), store, lockImpl)

		// ── Service team deriver (owner/sre team from span attrs) ───────
		go runServiceTeamDeriver(chstore.WithQueryTag(ctx, "worker:service-teams"), store, lockImpl, teamVMRef.Load)

		// ── Topology aggregator ─────────────────────────────────────────
		topology.New(store, 5*time.Minute, 1*time.Hour, lockImpl).Start(chstore.WithQueryTag(ctx, "worker:topology"))

		// ── Elastic ML anomaly poller (v0.5.120) ────────────────────────
		if cfg.Logs.Elasticsearch.MLEnabled && len(cfg.Logs.Elasticsearch.Addresses) > 0 {
			mlp, err := elasticml.New(elasticml.Config{
				Addresses:          cfg.Logs.Elasticsearch.Addresses,
				Username:           cfg.Logs.Elasticsearch.Username,
				Password:           cfg.Logs.Elasticsearch.Password,
				APIKey:             cfg.Logs.Elasticsearch.APIKey,
				InsecureSkipVerify: cfg.Logs.Elasticsearch.InsecureSkipVerify,
				MinScore:           cfg.Logs.Elasticsearch.MLMinScore,
			}, store, lockImpl)
			if err != nil {
				log.Printf("[elastic-ml] disabled: %v", err)
			} else {
				mlp.Start(ctx)
				log.Printf("[elastic-ml] polling enabled (min_score=%v)", cfg.Logs.Elasticsearch.MLMinScore)
			}
		}
	}

	// ── Runbook agent (executes automated runbook steps in an isolated role) ──
	// http/javascript/bash steps run HERE, never in the api/ingest/worker
	// roles. Same store + Redis lock as the worker; the per-execution lock
	// keeps multi-agent claims HA-safe. The all-mode pod runs it too, so
	// monolithic installs execute runbooks without a separate agent pod.
	if mode.agent {
		agentID := os.Getenv("HOSTNAME")
		if agentID == "" {
			agentID = "agent"
		}
		// v0.10.966 — bash adımı yalnız taban adları + operatörün açıkça
		// verdiği passthrough'u görür; COREMETRY_* asla. Loglar YALNIZ ad taşır.
		accepted, rejected := agentpkg.ConfigureBashEnv(splitCSVEnv("COREMETRY_AGENT_ENV_PASSTHROUGH"))
		passthrough := strings.Join(accepted, ",")
		if passthrough == "" {
			passthrough = "-"
		}
		log.Printf("[agent] bash step env allowlist: base=%s passthrough=%s", strings.Join(agentpkg.BashBaseEnvNames(), ","), passthrough)
		for _, r := range rejected {
			log.Printf("[agent] WARNING COREMETRY_AGENT_ENV_PASSTHROUGH entry rejected: %s", r)
		}
		go agentpkg.NewRunner(store, lockImpl, notifier, agentID, 5*time.Second).Start(ctx)
		log.Printf("[agent] runbook automated-step agent enabled (id=%s)", agentID)
	}

	// ── Auth (JWT issuer + initial admin seed) ────────────────────────────────
	authSvc := auth.NewService(cfg.Auth.JWTSecret, cfg.Auth.TokenTTL)
	// v0.10.749 — bildirimdeki "Sustur" bağlantısı: imza anahtarı JWT secret,
	// COREMETRY_NOTIFY_ACTION_SECRET verilirse o (docs/ENV.md §6).
	authSvc.SetActionSecret(os.Getenv("COREMETRY_NOTIFY_ACTION_SECRET"))
	notifier.SetActionSigner(authSvc.SignAction)
	// v0.9.352 — authorization is resolved from the store on every request
	// instead of being read out of the (up to 24h old) token. Without this,
	// deleting or demoting a user took effect only when their session
	// expired. See internal/auth/live_authz.go for the cache + fail-open
	// reasoning.
	authSvc.SetAuthzLookup(store)
	// v0.10.1282 — sre-only pod kullanıcı/runbook tohumlamaz (yazıcı roller yapar).
	if !mode.headless() {
		if err := seedInitialAdmin(ctx, store, cfg.Auth); err != nil {
			log.Printf("[auth] seed initial admin: %v", err)
		}
		seedExampleRunbooks(ctx, store)
	}
	// Custom-role catalog — operator-defined viewer subsets, persisted
	// in system_settings. Failure to load is non-fatal: the service
	// boots with no custom roles and the admin can recreate them later.
	if err := authSvc.LoadPersistedCustomRoles(ctx, store); err != nil {
		log.Printf("[auth] load custom roles: %v", err)
	}
	// v0.5.318 — multi-pod cluster: a role created on pod A
	// wasn't visible on pod B until restart. Background poll
	// closes the gap to ~30s without pub/sub infra.
	cfgRefresh.Add("custom-roles", func(ctx context.Context) error { return authSvc.LoadPersistedCustomRoles(ctx, store) })
	// ── Trusted-header auth (oauth2-proxy / IAP / Cloudflare Access)
	// When enabled, identity headers from an upstream proxy take
	// the place of OIDC. Refuses to boot if trusted_proxies is
	// empty — header-spoofing hole.
	if cfg.Auth.TrustedHeader.Enabled {
		err := authSvc.EnableTrustedHeader(
			auth.TrustedHeaderOptions{
				Enabled:       true,
				EmailHeader:   cfg.Auth.TrustedHeader.EmailHeader,
				UserHeader:    cfg.Auth.TrustedHeader.UserHeader,
				GroupsHeader:  cfg.Auth.TrustedHeader.GroupsHeader,
				AutoProvision: cfg.Auth.TrustedHeader.AutoProvision,
				DefaultRole:   cfg.Auth.TrustedHeader.DefaultRole,
			},
			cfg.Auth.TrustedHeader.TrustedProxies,
			&trustedHeaderUserStore{store: store},
		)
		if err != nil {
			log.Fatalf("[auth] trusted-header init: %v", err)
		}
	}

	// ── Seed preset dashboards ──────────────────────────────────────────────
	// v0.9.564 — bu yorum ÜÇ iddiayı da yanlış anlatıyordu ve
	// düzeltildi. Eskiden "idempotent + non-destructive … skips if the
	// table isn't empty … we never re-seed on subsequent boots" diyordu.
	//
	// Gerçek: tohumlama SÜRÜM DAMGALI. Tablo boş değilse bile,
	// system_settings'teki "preset_dashboards_version" mevcut
	// presetVersion'dan farklıysa TÜM `preset-` satırları SİLİNİP
	// yeniden tohumlanır. Yani hem yıkıcı olabilir hem sonraki
	// boot'larda yeniden tohumlayabilir.
	//
	// Operatörün preset dashboard'lara yaptığı düzenlemeler o silmede
	// kaybolur (düzenleme aynı `preset-` ID'sinin üstünde yaşıyor).
	// Bir sonraki paket yükseltmesinde bu bilinçli ele alınmalı.
	//
	// Hata artık ölümcül değil ama SESSİZ de değil: SeedPresetDashboards
	// sürümü okuyamazsa yıkıcı yola girmeden hata döner (v0.9.564).
	if !mode.headless() { // v0.10.1282 — sre-only pod preset tohumlamaz
		if err := store.SeedPresetDashboards(ctx); err != nil {
			log.Printf("[chstore] seed preset dashboards: %v", err)
		}
	}

	// ── Re-apply admin-set retention overrides ──────────────────────────────
	// The retention TTLs were set at table-create time from config.yaml,
	// but operators can override them live via the UI. Re-running ALTER
	// MODIFY TTL on boot ensures a restart doesn't silently fall back
	// to the config defaults.
	if !mode.headless() { // v0.10.1282 — sre-only pod TTL DDL'i koşmaz
		if err := store.ApplyPersistedRetention(ctx); err != nil {
			log.Printf("[chstore] apply persisted retention: %v", err)
		}
	}
	// v0.5.320 — proactive retention enforcer. CH's merge-based
	// TTL drop has a 4h timeout default and won't reclaim disk
	// until partitions are merged. The enforcer DROP PARTITION's
	// directly every 1h for partitions older than the configured
	// horizon. Instant disk reclaim; idempotent on a clean state.
	// v0.5.341 — retention enforcer now Redis-gated. Pre-fix:
	// all replicas ran DROP PARTITION concurrently; CH
	// serialised but the duplicate work + log noise + brief
	// metadata-lock fight added up. Single-instance Noop lock
	// is always-leader, so dev behaviour is unchanged.
	// v0.5.488 — worker-only: this is housekeeping DROP PARTITION,
	// not on any hot path. Living in the worker Deployment is a
	// natural fit.
	if mode.worker {
		go store.StartRetentionEnforcer(chstore.WithQueryTag(ctx, "worker:retention"), time.Hour, lockImpl)
		go store.StartAIChatSweeper(ctx, time.Hour, lockImpl)      // v0.10.561 — saved_views(page='ai-chat') süpürücüsü
		go store.StartSkipMatWorker(ctx, 30*time.Second, lockImpl) // v0.10.2424 — arka plan MATERIALIZE INDEX|PROJECTION
		go store.StartTraceThinningShadow(ctx, lockImpl)           // v0.10.2440 — trace inceltme gölge tahmini (silme yok)
		go store.StartTraceThinning(ctx, lockImpl)                 // mode=on — ilk günden sonra trace'lerin %N'i + önemliler kalır
		go cosrelearn.StartCaseBuilder(ctx, store, lockImpl)       // CoSRE öğrenme Faz 3 — vaka taslakları
	}

	// ── Optional OIDC ─────────────────────────────────────────────────────────
	// Discovery failure is non-fatal: we keep local auth working and surface
	// the issue in the log. v0.10.1067 — Settings > SSO'dan yönetilir:
	// system_settings `auth_oidc` blobu varsa config.yaml'ın önüne geçer.
	// Servis her zaman dolu; canlı istemci PUT / 30 s yenileme (değişim
	// tespitli, başarısız keşfi yeniden dener) / config:oidc sinyaliyle
	// restart'sız takaslanır.
	oidcSvc := auth.NewOIDCService(cfg.Auth.OIDC, cfg.PublicURL, store)
	if err := oidcSvc.LoadPersisted(ctx); err != nil {
		log.Printf("[auth] OIDC disabled — %v", err)
	}
	cfgRefresh.Add("oidc", func(ctx context.Context) error { return oidcSvc.LoadPersisted(ctx) })

	// ── Logs read backend (CH default, ES opt-in) ────────────────────────────
	// Ingest still always writes to CH; this only changes /api/logs's read
	// path. ES failure here is fatal so a misconfigured external cluster
	// surfaces at boot, not at the first user query.
	logsInner, err := buildLogStore(cfg, store)
	esBootDegraded := false
	if err != nil {
		// v0.8.347 (HA audit H8) — an unreachable external ES used to be
		// log.Fatalf in EVERY mode: any pod restart during an ES outage
		// (liveness kill, node drain, rollout) turned "logs are down"
		// into "the entire APM is down". ES is an optional READ backend —
		// boot degraded on the CH logstore instead and let the retry
		// loop below (plus any UI settings save) restore ES when it
		// answers again.
		if cfg.Logs.Backend == "elasticsearch" {
			// v0.9.630 — mesaj artık GERÇEK sebebi söylüyor.
			//
			// Operatör-bildirimli: "UNREACHABLE" satırı çıkıyor ama ES
			// kendiliğinden düzeliyor. Sebep ağ değil SIRALAMA — API key
			// env'de değil system_settings'te duruyor ve buildLogStore
			// LoadPersisted'dan ÖNCE koşuyor, yani ping auth=none ile
			// gidip 401 yiyor. Küme ayakta, adresler doğru, yalnız kimlik
			// henüz yüklenmemiş. Eski satır operatörü ağa ve adreslere
			// bakmaya yolluyordu.
			//
			// expectPersisted: kaydedilmiş bir ES yapılandırması var mı?
			// Varsa kimliksiz 401 gürültü değil, sıradan bir boot adımı.
			headline, hint := logstore.ESBootDiagnosis(err, logstore.HasPersistedESSettings(ctx, store))
			log.Printf("[logs] %s — %s (ayrıntı: %v)", headline, hint, err)
			logsInner = logstore.NewCH(store)
			esBootDegraded = true
		} else {
			log.Fatalf("logs backend: %v", err)
		}
	}
	// v0.8.232 — every consumer holds the Switchable so an admin save on
	// Settings → Elasticsearch swaps the live backend for all of them
	// (API, evaluator, anomaly recorder, templater) without a restart.
	// Env/YAML seeds the manager (the tab shows the effective config);
	// LoadPersisted below overlays any UI-saved blob on top — UI wins.
	logsStore := logstore.NewSwitchable(logsInner)
	logsMgr := logstore.NewESManager(logsStore, logstore.NewCH(store),
		newNamespaceResolver(store), esSettingsFromConfig(cfg))
	if err := logsMgr.LoadPersisted(ctx, store); err != nil {
		log.Printf("[logs] persisted settings load failed (env config stays active): %v", err)
	}
	if esBootDegraded {
		// Retry the env-seeded ES until it answers, then hot-swap it in —
		// UNLESS something else (UI save via ESManager, persisted-blob
		// refresh) already restored an ES backend in the meantime.
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
				if logsStore.Backend() == "elasticsearch" {
					log.Printf("[logs] ES already restored by settings — boot-retry loop exiting")
					return
				}
				retry, rerr := buildLogStore(cfg, store)
				if rerr != nil {
					continue // still down; stay degraded on CH
				}
				logsStore.Swap(retry)
				log.Printf("[logs] ELASTICSEARCH RECOVERED — logs backend restored from the degraded CH fallback")
				return
			}
		}()
	}
	cfgRefresh.Add("logstore-es", func(ctx context.Context) error { return logsMgr.LoadPersisted(ctx, store) })
	log.Printf("[logs] read backend: %s", logsStore.Backend())
	// v0.10.1878 — ES istek sayacı: bu pod'un Elasticsearch'e gönderdiği
	// istekler dakikalık kalıcı seriye (Admin → Elasticsearch).
	esMeterPod, _ := os.Hostname()
	go api.StartESRequestMeter(ctx, store, esMeterPod)
	// v0.10.1902 — giriş / trace görüntüleme sayacı (login özeti; her pod kendi
	// olaylarını yazar, okuma tüm pod toplamı).
	go api.StartActivityMeter(ctx, store, esMeterPod)

	// Wire the log backend into the evaluator so saved-search
	// log alerts (rules with LogQuery != "") can count matches.
	evalr.SetLogs(logsStore)

	// v0.5.488 — anomaly recorder + Drain templater are worker-role
	// background jobs. They write into anomaly_events / log_templates
	// which api pods read from. Splitting the write side off the
	// read fleet means an api-pod hot-reload doesn't blink the
	// detector clock.
	// v0.8.227 — the Drain templater is the only worker job that QUERIES the
	// logstore on a tick; the operator can switch it off with
	// COREMETRY_LOG_ANOMALY_ENABLED=false. Metric anomaly detection
	// (anomaly.New, CH-backed) is unaffected — it never touches ES.
	// v0.10.2270 — the old anomaly recorder (log_pattern + trace_op
	// detectors writing anomaly_events) was deleted (operator decision).
	if mode.worker && cfg.Background.LogAnomalyEnabled {
		// ── Drain-3 log template puller (v0.5.244) ───────────────────────
		go templater.New(store, logsStore, 5*time.Minute, 1000, lockImpl).Start(chstore.WithQueryTag(ctx, "worker:templater"))
	} else if mode.worker {
		log.Printf("[anomaly] Drain templater DISABLED (COREMETRY_LOG_ANOMALY_ENABLED=false) — no periodic logstore queries; metric anomaly detection unaffected")
	}

	// ── AI Copilot (optional) ────────────────────────────────────────────────
	// Always created — env vars are the boot-time default, DB overrides
	// (saved via Settings → AI Copilot) win on top. Configured() returns
	// false when no key is set; the UI hides the buttons in that case.
	copilotSvc := copilot.New(cfg.AI.Provider, cfg.AI.APIKey, cfg.AI.Model)

	// ── RAG (v0.8.438) — doküman soru-cevap; embedding endpoint'i
	// Settings → AI'dan girilene dek sessizce kapalı. ──────────────
	ragSvc := rag.New()
	// BaseURL is provider-specific (only "openai" reads it). Apply
	// the env-default before LoadPersisted so runtime overrides
	// from /api/settings/ai still win on top.
	// v0.5.360: SkipTLS env default is false — operator opts in
	// per-deployment via Settings → AI Copilot for self-hosted
	// LLMs behind an enterprise CA.
	// wf — env-default enables AI; the persisted blob's "enabled"
	// (LoadPersisted, applied next) overlays on top, so an operator
	// who disabled AI in Settings stays disabled across a restart.
	copilotSvc.Configure(cfg.AI.Provider, cfg.AI.APIKey, cfg.AI.Model, cfg.AI.BaseURL, false, true)
	if err := copilotSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[copilot] load persisted config: %v", err)
	}
	cfgRefresh.Add("copilot", func(ctx context.Context) error { return copilotSvc.LoadPersisted(ctx, store) })
	// v0.10.1282 — AI SRE ayarı (system_settings sre_agent) HER rolde: worker
	// üretir, sre/all tüketir, api durum + POST ucunda okur.
	if err := sre.LoadSettings(ctx, store); err != nil {
		log.Printf("[sre] load persisted settings: %v", err)
	}
	cfgRefresh.Add("sre-agent", func(ctx context.Context) error { return sre.LoadSettings(ctx, store) })
	// v0.10.1494 (CoSRE 2d) — Context Pack bayrağı (sre_agent.contextpack; varsayılan
	// kapalı) — drain okur; api PUT ucu yayınlar. Ayrı anahtar, aynı 30 s tazeleme.
	if err := sre.LoadContextPackSettings(ctx, store); err != nil {
		log.Printf("[sre] load persisted contextpack settings: %v", err)
	}
	cfgRefresh.Add("sre-agent-contextpack", func(ctx context.Context) error { return sre.LoadContextPackSettings(ctx, store) })
	// v0.10.1289 — CoSRE operatör kuralları (system_settings cosre_rules) HER
	// rolde: sohbet (api) ve AI SRE anlatımı (sre/all) model çağrısına ekler.
	if err := store.LoadCosreRules(ctx); err != nil {
		log.Printf("[cosre-rules] load persisted rules: %v", err)
	}
	cfgRefresh.Add("cosre-rules", store.LoadCosreRules)
	// CoSRE Faz E — ekip notları (saved_views cosre_memory) aynı yolla.
	if err := store.LoadCosreMemory(ctx); err != nil {
		log.Printf("[cosre-memory] load notes: %v", err)
	}
	cfgRefresh.Add("cosre-memory", store.LoadCosreMemory)
	// v0.10.1434 — AI araç setleri (system_settings ai.toolsets) HER rolde:
	// sohbet kataloğu + dış MCP çağrı kapısı (api) ve drain (sre/all) aynı
	// mcpDeps kurucusundan okur; yüklenemezse hepsi açık (bugünkü davranış).
	if err := store.LoadAIToolsets(ctx); err != nil {
		log.Printf("[ai-toolsets] load persisted settings: %v", err)
	}
	cfgRefresh.Add("ai-toolsets", store.LoadAIToolsets)
	// v0.10.1456 (C1) — araç argümanı şema doğrulama kipleri (system_settings
	// ai.toolArgValidation) HER rolde: sohbet (api) ve AI SRE döngüsü (sre/all);
	// yüklenemezse varsayılan chat=warn, sreLoop=enforce.
	if err := store.LoadAIToolArgValidation(ctx); err != nil {
		log.Printf("[tool-args] load persisted settings: %v", err)
	}
	cfgRefresh.Add("ai-toolarg-validation", store.LoadAIToolArgValidation)
	// agent-core S4 — CoSRE araç onayı (system_settings ai.toolApproval);
	// yüklenemezse varsayılan KAPALI.
	if err := store.LoadAIToolApproval(ctx); err != nil {
		log.Printf("[tool-approval] load persisted settings: %v", err)
	}
	cfgRefresh.Add("ai-tool-approval", store.LoadAIToolApproval)
	// CoSRE v2 araç seti dilim 4 — v2 döngü bütçesi (system_settings
	// ai.loopBudget); yüklenemezse sabitler (ayar yalnız daraltır).
	if err := store.LoadAILoopBudget(ctx); err != nil {
		log.Printf("[loop-budget] load persisted settings: %v", err)
	}
	cfgRefresh.Add("ai-loop-budget", store.LoadAILoopBudget)
	// CoSRE kişi başı sohbet turu sınırı (system_settings ai.turnLimits);
	// yüklenemezse varsayılan 60 / saat, 300 / 24 sa.
	if err := store.LoadAITurnLimits(ctx); err != nil {
		log.Printf("[turn-limits] load persisted settings: %v", err)
	}
	cfgRefresh.Add("ai-turn-limits", store.LoadAITurnLimits)
	// v0.10.1458 — konu dışı sorulara genel cevap anahtarı (system_settings
	// ai.generalQuestions) HER rolde (sohbet api'de); yüklenemezse varsayılan
	// AÇIK (operatör kararı 2026-10-23).
	if err := store.LoadAIGeneralQuestions(ctx); err != nil {
		log.Printf("[general-questions] load persisted settings: %v", err)
	}
	cfgRefresh.Add("ai-general-questions", store.LoadAIGeneralQuestions)
	// v0.10.2498 — servis / endpoint / pod "yeni görünüm" anahtarı
	// (system_settings ui.entityView); yüklenemezse varsayılan AÇIK
	// (v0.10.2503; yeni sayfalar). İstemciye oturum gövdesinin features alanıyla gider.
	if err := store.LoadEntityView(ctx); err != nil {
		log.Printf("[entity-view] load persisted settings: %v", err)
	}
	cfgRefresh.Add("entity-view", store.LoadEntityView)
	// v0.10.2324 — CoSRE konuşma kalitesi blobu (system_settings
	// cosre_conversation; state / style / verification). Yüklenemezse
	// varsayılan: state AÇIK, diğer ikisi kapalı.
	if err := store.LoadCosreConversation(ctx); err != nil {
		log.Printf("[cosre-conversation] load persisted settings: %v", err)
	}
	cfgRefresh.Add("cosre-conversation", store.LoadCosreConversation)
	// CoSRE öğrenme Faz 2+4 gece kalite işi: v0.10.2111'den beri api.Server
	// kurulduktan SONRA başlar (aşağıda, StartEvalsetDaily'nin yanında) —
	// gün sonu kancası aday vakaları srv üzerinden yazar.
	// v0.9.136 (scale-audit 2026-07-20) — RAG hydration + refresh were
	// mis-nested INSIDE the copilot-error branch, so on the normal path
	// (copilot loads fine) operator RAG config saved via the UI never
	// applied at boot and follower pods never synced. Dedented to run
	// unconditionally, mirroring copilot's own load+refresh above.
	if err := ragSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[rag] load persisted: %v", err)
	}
	cfgRefresh.Add("rag", func(ctx context.Context) error { return ragSvc.LoadPersisted(ctx, store) })
	if copilotSvc.Active() {
		p, m, b, _, _, _ := copilotSvc.Snapshot()
		if b != "" {
			log.Printf("[copilot] AI explain enabled (provider=%s model=%s baseURL=%s)", p, m, b)
		} else {
			log.Printf("[copilot] AI explain enabled (provider=%s model=%s)", p, m)
		}
	}
	// Wire the AI observability sink (v0.5.163). Every Explain
	// call from now on emits an ai_calls row asynchronously so the
	// operator can see "which Explain button gets clicked, by
	// whom, with what latency / token cost" in the /ai page.
	copilotSvc.SetRecorder(aiCallRecorder{store})
	// v0.9.1126 (Faz 1.4) — embedding çağrıları da /ai'da görünür.
	// Ayrı adaptör, çünkü rag'ın kaydı copilot'unkinin ANLAMLI alt
	// kümesi (kullanıcı kimliği ve içerik örneği yok — bkz.
	// rag.CallRecord).
	ragSvc.SetRecorder(ragCallRecorder{store})

	// ── LDAP / AD enterprise auth (optional) ─────────────────────────────────
	ldapSvc := ldap.New()
	// v0.10.1121 — OIDC e-posta çözüm zinciri: kullanıcı adı → dizin e-postası
	// (auth/oidc_email_resolve.go; yalnız usernameFallback açıkken).
	oidcSvc.SetDirectory(ldapSvc)
	if err := ldapSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[ldap] load persisted config: %v", err)
	}
	cfgRefresh.Add("ldap", func(ctx context.Context) error { return ldapSvc.LoadPersisted(ctx, store) })
	if ldapSvc.Enabled() {
		c := ldapSvc.Snapshot()
		log.Printf("[ldap] enterprise auth enabled (host=%s:%d tls=%v startTLS=%v baseDN=%s)",
			c.Host, c.Port, c.UseTLS, c.StartTLS, c.BaseDN)
	}

	// ── LDAP group-membership sync (v0.8.526) ────────────────────────────────
	// One engine per process. Boot-hydrate + a 30s CH re-hydrate run on
	// EVERY pod so api/follower pods track the group snapshot the leader
	// writes. The actual directory sync (writes CH) runs only on the
	// worker leader (runLdapGroupSync below). Wired into the API server via
	// SetLdapGroupSync after NewServer.
	ldapGroupSync := ldap.NewSyncEngine(ldapSvc, store)
	if err := ldapGroupSync.Hydrate(ctx); err != nil {
		log.Printf("[ldap-groupsync] boot hydrate: %v", err)
	}
	go ldapGroupSync.StartHydrateRefresh(ctx, 30*time.Second)
	if mode.worker {
		go runLdapGroupSync(ctx, ldapGroupSync, lockImpl)
	}

	// ── External Tempo backend (optional fallback for trace-by-id) ───────────
	// Disabled by default — Configured() reports true only after
	// the operator fills in the URL via Settings → Tempo. When
	// enabled, getTrace falls back here on a CH miss so operators
	// running Coremetry at low sampling + Tempo at 100% retention
	// can still resolve long-tail trace IDs in the same /trace URL.
	tempoSvc := tempo.New()
	if err := tempoSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[tempo] load persisted config: %v", err)
	}
	cfgRefresh.Add("tempo", func(ctx context.Context) error { return tempoSvc.LoadPersisted(ctx, store) })
	// v0.8.576 — çoklu-cluster Thanos Querier istemcisi (tempo
	// simetriği): settings blob'unu boot'ta yükle + 30s multi-pod
	// senkron poll'u. Cluster listesi boşsa /clusters rotaları 404.
	thanosSvc := thanos.New()
	if err := thanosSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[thanos] load persisted config: %v", err)
	}
	cfgRefresh.Add("thanos", func(ctx context.Context) error { return thanosSvc.LoadPersisted(ctx, store) })
	// v0.10.140 — etiket doğrulama sonuçları blob'dan (lider worker yazar,
	// her rol okur; api pod'ları Settings rozetini böyle görür).
	if err := thanosSvc.LoadLabelChecks(ctx, store); err != nil {
		log.Printf("[thanos] label checks load: %v", err)
	}
	cfgRefresh.Add("thanos-label-checks", func(ctx context.Context) error { return thanosSvc.LoadLabelChecks(ctx, store) })
	// v0.10.2274 (entity grafı S1) — gölge bağ pasının canlı dizini (pod → node,
	// host → servis): Redis, süreç başına tek okuyucu; etkin cluster'lar registry'den.
	evalr.SetProblemGraphLive(evaluator.NewGraphLive(entity.LiveIndexFor(cacheImpl), func() []string {
		var ids []string
		for _, c := range (rolloutClusterSource{thanosSvc}).Clusters() {
			ids = append(ids, c.ID)
		}
		return ids
	}))
	// v0.10.580 — Oracle hata tablosu datasource'ları (audit:
	// docs/audit/oracle-error-log-2026-09-09.md, AŞAMA 1). Ayar blobu HER
	// rolde: api pod'u Settings'i ve bağlantı testini servis ediyor.
	// Poller/metrik/Problem YOK — Aşama 2-3, ayrı sürümler; bu yüzden
	// burada lider kilidi de yok.
	oracleSvc := oracle.New()
	if err := oracleSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[oracle] load persisted config: %v", err)
	}
	cfgRefresh.Add("oracle", func(ctx context.Context) error { return oracleSvc.LoadPersisted(ctx, store) })
	// v0.10.1092 — Oracle exception gruplarının öncelik / satır istatistiği
	// (kaynak başına TTL'li blob: saatlik toplamlar, kırılım, kapanmış dakika
	// gecikmesi). Her rolde: Exceptions/inbox (api) ve bildirimci (worker) aynı yol.
	oracleGroupStats := oracle.NewGroupStatsCache(store.GetSetting, oracleSvc.CurrentSettings)
	api.SetOracleGroupStats(oracleGroupStats.Stats)
	// v0.10.1100 — aynı önbellek AI açıklamasının Oracle bağlamını ve otomatik
	// özetin gecikmeli aday kuralını besler (anomaly oracle'ı import edemez).
	anomaly.SetOracleExplainFacts(oracleGroupStats.ExplainFacts)
	// v0.10.605 — bayat süpürme muafiyeti (592) yalnız YAŞAYAN poller
	// kaynakları için: özne ext:<ad> etkin bir Oracle kaynağına
	// karşılık gelmiyorsa ext-down/ext-cap Problem'i süpürülür — silinen
	// kaynağın Problem'ini resolve edecek poller yok, muafiyet onu sonsuza
	// dek açık bırakırdı.
	evalr.SetPollerSourceLive(func(subject string) bool {
		for _, src := range oracleSvc.CurrentSettings().Sources {
			if src.Enabled && anomaly.ExternalSubject(src.Name, nil) == subject {
				return true
			}
		}
		return false
	})
	var k8sEventsDone chan struct{} // Kubernetes olayları okuyucusu durdu (yalnız worker)
	// v0.10.129 — K8s entity katmanı: backfill blobu her modda, Thanos +
	// span senkronizasyonu yalnız worker rolünde ve liderde (cache.
	// LeaderHolder "entity-sync"). v0.10.2214 (S1, K1): bayrak yok, her
	// zaman açık; aralık/podGap/paralellik entity paketinde sabit.
	entitySettings := entity.NewSettingsService()
	if err := entitySettings.LoadPersisted(ctx, store); err != nil {
		log.Printf("[entity] load persisted config: %v", err)
	}
	cfgRefresh.Add("entity", func(ctx context.Context) error { return entitySettings.LoadPersisted(ctx, store) })
	// v0.10.2514 — iş kodları sözlüğü (system_settings["business_codes"]),
	// her rolde: API okur, trace açıklaması (İSTEK KİMLİĞİ) ad ekler.
	if err := bizcodes.Default.LoadPersisted(ctx, store); err != nil {
		log.Printf("[bizcodes] load persisted: %v", err)
	}
	cfgRefresh.Add("business-codes", func(ctx context.Context) error { return bizcodes.Default.LoadPersisted(ctx, store) })
	// v0.10.199 — rollouts ayar blobu (system_settings["rollouts"]), her rolde.
	rolloutSettings := rollout.NewSettingsService()
	if err := rolloutSettings.LoadPersisted(ctx, store); err != nil {
		log.Printf("[rollout] load persisted config: %v", err)
	}
	cfgRefresh.Add("rollout", func(ctx context.Context) error { return rolloutSettings.LoadPersisted(ctx, store) })
	// v0.10.957 — Argo CD ayar blobu (system_settings["argocd"]; Rollouts v2
	// P1.4), her rolde. GET/PUT/keşif okur; v0.10.983'ten beri worker rolünde
	// argocd-metrics işçisi de (aşağıda; bayrak kapalıyken G/Ç yok).
	argocdSettings := argocd.NewSettingsService()
	if err := argocdSettings.LoadPersisted(ctx, store); err != nil {
		log.Printf("[argocd] load persisted config: %v", err)
	}
	cfgRefresh.Add("argocd", func(ctx context.Context) error { return argocdSettings.LoadPersisted(ctx, store) })
	var entitySyncer *entity.Syncer
	if mode.worker {
		entitySyncer = entity.NewSyncer(entity.NewThanosSource(thanosSvc), entity.StoreFromCH(store), entitySettings.Resolved)
		entitySyncer.SetSeenReader(entity.SeenFromCH(store))
		entitySyncer.SetCallSource(entity.CallsFromCH(store))                    // v0.10.2240 (S5): db/queue/ext + calls, 15 dk'da bir
		entitySyncer.SetHostProof(entity.HostProofFromCH(store))                 // v0.10.2260 (S6): host terfi kanıtı, 15 dk'da bir, yalnız yeni aday
		entitySyncer.SetSystemHosts(store)                                       // Windows ajanı Faz 1: yalnız hostmetrics basan host adayı + kanıtı, 15 dk'da bir
		entitySyncer.SetExplicitWorkloads(entity.ExplicitWorkloadsFromCH(store)) // v0.10.2262 (S6): açık iş yükü adı, 15 dk'da bir
		entityLeader := cache.NewLeaderHolder(lockImpl, "coremetry:lock:entity-sync", cache.LeaderTTL(time.Minute))
		entitySyncer.SetLeaderCheck(entityLeader.IsLeader) // v0.10.141 — API tetikli tick yalnız liderde
		// v0.10.2225 (entity-storage-cost-note C + R1b): canlı dizin Redis'e
		// (tek yazıcı = lider); kilit degraded iken tick atlanır — N yazıcı
		// aynı tablolara vurmasın. v0.10.2226 (R0, K1): entity-sync
		// FailClosed; degraded = holder'ın kendi durumu (boot ve çalışma anı
		// aynı). Run degraded iken de Tick'e girer ki skipped_no_lock sayılsın.
		entitySyncer.SetLive(cacheImpl)
		entitySyncer.SetLockDegraded(entityLeader.Degraded)
		entityLeader.SetOnAcquire(func() { entitySyncer.Tick(ctx) })
		entityLeader.Start(chstore.WithQueryTag(ctx, "worker:entity-syncer"))
		go entitySyncer.Run(ctx, func() bool { return entityLeader.IsLeader() || entityLeader.Degraded() })
		// v0.10.228 (D3) — dış seri anomalisi tarayıcısı (internal/anomaly/
		// external.go): kind=external Problem'ler; kaynak sağlığı (588), tavan
		// (587), küme (597) bu hattın parçası. Üreticisi Oracle poller'ı (sağlık
		// kancası bugün, seri yazımı Aşama 3). Influx üreticisi v0.10.606'da
		// söküldü (operatör: "influxdb ile işimiz kalmadı").
		extScanner := anomaly.NewExternalScanner(store, notifier)
		// v0.10.601 — Oracle hata tablosu poll işçisi (Aşama 2): yalnız worker
		// lideri; LeaderTTL(30 s) = 90 s kira / 30 s yenileme, liderlikte ilk tik
		// (v0.9.730 dersi), 5 s granülde kaynak aralığı. Sağlık kancası dış
		// tarayıcıya gider → 3 ardışık hata "kaynak düştü" Problem'i (588).
		oracleWorker := oracle.NewWorker(oracleSvc, store, store)
		// v0.10.893 — Aşama 3 dilim A: her başarılı poll'dan sonra satırlar
		// (op, kod, kanal, qualifier) dakika kovalarına sayılıp metric_points'e
		// `ext:error_count` olarak yazılır (dış tarayıcının okuduğu şekil);
		// Scan kablosu dilim C. Hata poll'u/watermark'ı etkilemez.
		oracleCounter := oracle.NewCounter(store)
		// v0.10.896 — Aşama 3 dilim C: özne çözücü (trace → öğrenilmiş → sentetik)
		// + GÖLGE tarayıcı (notifier nil: Problem açılır, alarm gitmez; audit §6.4).
		// Kip/kod listeleri kaynak ayarı dilim D. Kaynak başına 15 s bütçe.
		oracleSubjects := oracle.NewSubjectResolver(store, store.TraceFactsByIDs, store.ListActiveServiceNames)
		// v0.10.1000 — fonksiyon kodu basamağı (kaynak ayarı functionCodeMatch).
		oracleSubjects.SetFunctionCodeLookup(store.FunctionCodeServices)
		oracleShadow := anomaly.NewExternalScanner(store, nil)
		oracleEnricher := oracle.NewEnricher(store, oracleSubjects) // v0.10.898 — kanıt (satırlar, trace'ler, dağılımlar)
		// v0.10.1092 — Oracle satırları Exceptions'ta hata grubu (exgroups.go):
		// kapanmış dakikalar (kaynak, kod, operasyon) başına exception_groups'a;
		// servis bu tikin trace → servis oylarından. Kip kapısı tazeleyicide.
		oracleExGroups := oracle.NewExGroupRefresher(store, store, oracleSubjects.ServiceVotes)
		oracleWorker.SetRowsHook(func(ctx context.Context, src oracle.SourceConfig, rows []chstore.OracleErrorRow, from, to time.Time, capped bool) {
			hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			// v0.10.899 — önce trace gerçekleri (özne oyları + jenerik kod qualifier'ı
			// için exception tipi), sonra sayaç (qualifier ile), sonra tarama.
			oracleSubjects.Observe(hctx, src, rows, from, to)
			oracleCounter.Handle(hctx, src, rows, from, to, capped, oracle.IgnoreSet(src),
				oracle.QualifierFor(oracle.GenericSet(src), oracleSubjects.ExTypeFor(src.ID)))
			// v0.10.1092 — exception grupları (kendi bütçesi; toplama sorgusu ≤20 sn).
			// Hata poll'u / sayacı etkilemez; imleç yalnız başarılı yazımda ilerler.
			gctx, gcancel := context.WithTimeout(ctx, 30*time.Second)
			// v0.10.1562 — kendi log_comment etiketi (query_log maliyet ölçümü).
			if gres, gerr := oracleExGroups.Refresh(chstore.WithQueryTag(gctx, "worker:oracle-exgroups"), src); gerr != nil {
				log.Printf("[oracle/exgroups] %s: tazeleme düştü (imleç ilerlemedi): %v", src.Name, gerr)
			} else if gres.Groups > 0 {
				log.Printf("[oracle/exgroups] %s: %d grup tazelendi [%s, %s)", src.Name, gres.Groups,
					gres.From.Format("15:04"), gres.To.Format("15:04"))
			}
			gcancel()
			// v0.10.897 — kaynak kipi: off = sayaç yazar, tarayıcı koşmaz (açık
			// satırlar süpürmede "source silent" kapanır); shadow = Problem, alarm
			// yok; live = bildirimli tarayıcı (extScanner).
			mode := oracle.ProblemModeOf(src)
			if mode == oracle.ProblemModeOff {
				// v0.10.900 — off: açık seri/küme/tavan Problem'leri dürüst gerekçeyle
				// kapanır (süpürme artık bu satırları kaynak yaşarken atlıyor).
				oracleShadow.ResolveSource(hctx, src.Name, "problem mode off (Settings › Oracle)")
				return
			}
			scanner := oracleShadow
			if mode == oracle.ProblemModeLive {
				scanner = extScanner
			}
			rep, err := scanner.Scan(hctx, anomaly.ExternalTarget{
				SourceID: src.ID, SourceName: src.Name, Query: oracle.CounterQuery, GroupBy: oracle.CounterGroupBy,
				Subject:    oracleSubjects.ResolveFor(src.ID),
				OnEvidence: oracleEnricher.OnEvidence,
				// v0.10.1083 — sürdürme: kaynak ayarındaki ardışık dakika (varsayılan 10).
				Thresholds: anomaly.ExternalThresholds{Dwell: oracle.DwellOf(src)},
			})
			if err != nil {
				log.Printf("[oracle/%s] %s: tarama düştü: %v", mode, src.Name, err)
			} else if rep.Opened+rep.Resolved+rep.Capped+rep.Clustered > 0 {
				log.Printf("[oracle/%s] %s: seri=%d açıldı=%d tazelendi=%d çözüldü=%d touch=%d tavan=%d küme=%d",
					mode, src.Name, rep.Series, rep.Opened, rep.Refreshed, rep.Resolved, rep.Touched, rep.Capped, rep.Clustered)
			}
		})
		oracleWorker.SetHealthHook(func(ctx context.Context, src oracle.SourceConfig, lastErr string) {
			extScanner.ReportSourceHealth(ctx, src.ID, src.Name, lastErr, time.Now())
		})
		oracleLeader := cache.NewLeaderHolder(lockImpl, "coremetry:lock:oracle-poller", cache.LeaderTTL(30*time.Second))
		oracleLeader.SetOnAcquire(func() { oracleWorker.Tick(ctx) })
		oracleLeader.Start(chstore.WithQueryTag(ctx, "worker:oracle-poller"))
		go oracleWorker.Run(ctx, oracleLeader.IsLeader)
		// v0.10.140 — Thanos etiketi periyodik doğrulama (auto eşleme
		// brief'i): 10 dk'da bir, yalnız lider; sonuç bellekte, Settings
		// rozetinde ilan edilir. Entity bayrağından BAĞIMSIZ.
		labelLeader := cache.NewLeaderHolder(lockImpl, "coremetry:lock:cluster-label-check", cache.LeaderTTL(time.Minute))
		// Liderlik alınır alınmaz ilk denetim (entity-sync emsali) — yoksa ilk
		// sonuç boot'tan 10 dk sonra görünür (lokal e2e: 100 s'de labelCheck yok).
		labelLeader.SetOnAcquire(func() { thanosSvc.LabelCheckTickPersist(ctx, store) })
		labelLeader.Start(chstore.WithQueryTag(ctx, "worker:cluster-labels"))
		go func() {
			t := time.NewTicker(10 * time.Minute)
			defer t.Stop()
			for {
				if labelLeader.IsLeader() {
					thanosSvc.LabelCheckTickPersist(ctx, store)
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
		// v0.10.199 — ROLLOUTS Faz 2: span tabanlı reconciler, yalnız lider,
		// KENDİ kilidi (entity bayrağından bağımsız). İlk tik edinimde
		// (SetOnAcquire), sonrası ayardaki aralıkta; inFlight CAS örtüşmeyi keser.
		rolloutRec := rollout.New(store, rolloutClusterSource{thanosSvc}, rolloutSettings.Resolved)
		// Faz 5 (v0.10.212): KSM ikinci kanıt (RS spec/ready/created). Seri
		// yokluğu sessiz (spans tek kaynak); sorgu hatası cluster-başına partial.
		rolloutRec.SetKSMSource(rolloutKSMSource{thanosSvc})
		// Lease = LeaderTTL(1 dk) = 3 dk (entity emsali): failover sınırı tik aralığından bağımsız;
		// tutucu lease'i yenilediği için uzun tik (5×aralık) lease'i düşürmez,
		// yazım öncesi liderlik yine yeniden doğrulanır (reconciler.go).
		rolloutLeader := cache.NewLeaderHolder(lockImpl, "coremetry:lock:rollout-reconciler", cache.LeaderTTL(time.Minute))
		rolloutRec.SetLeaderCheck(rolloutLeader.IsLeader)
		rolloutLeader.SetOnAcquire(func() { rolloutRec.Tick(ctx) })
		rolloutLeader.Start(chstore.WithQueryTag(ctx, "worker:rollout-reconciler"))
		go rolloutRec.Run(ctx)
		// v0.10.982 — ROLLOUTS v2 P2.2: canlı KSM dedektörü (rollout_events +
		// rollout_workload_state tek yazıcısı), kendi kilidi "rollout-detector".
		// Bayrak: rollouts.enabled VE rollouts.source="v2". Hedefler: etkin
		// Remote Cluster'lar, Argo hub'ları DAHİL (karar 5). Kilit ve döngü
		// bayrak İLK kez açılınca başlar (WaitActive): varsayılan kurulumda
		// Redis anahtarı, kalp atışı ve günlük satırı da yok. Edinimde bellek
		// düşer, ilk tik durumu CH'den kurar (OnAcquire → Tick). lockDegraded
		// sürerken her tik durumu CH'den tazeler (§10.3.1 mint öncesi okuma).
		rolloutDet := rollout.NewV2Detector(store, rollout.V2ThanosQuerier{Svc: thanosSvc},
			rollout.V2ThanosClusters{Svc: thanosSvc}, rolloutSettings.Current)
		rolloutDet.SetDegradedCheck(lockDegradedNow.Load)
		go func() {
			if !rolloutDet.WaitActive(ctx, 30*time.Second) {
				return
			}
			rolloutDetLeader := cache.NewLeaderHolder(lockImpl, "coremetry:lock:"+rollout.WorkerRolloutDetector, cache.LeaderTTL(time.Minute))
			rolloutDet.SetLeaderCheck(rolloutDetLeader.IsLeader)
			rolloutDetLeader.SetOnAcquire(func() { rolloutDet.OnAcquire(); rolloutDet.Tick(ctx) })
			rolloutDetLeader.Start(chstore.WithQueryTag(ctx, "worker:rollout-detector"))
			rolloutDet.Run(ctx)
		}()
		// v0.10.983 — ROLLOUTS v2 P3.1: "argocd-metrics" işçisi (argocd_app_status
		// tek yazıcısı), YALNIZ METRİK (Argo CD API'sine bağlanılmaz — karar
		// 2026-09-27). Bayrak: argocd.enabled VE argocd.metricsWorker.enabled
		// (ayrı, varsayılan false — P1'de açılmış `enabled` deploy'da işçiyi
		// başlatmaz) VE en az bir hub. Kilit ve döngü
		// bayrak İLK kez açılınca başlar (WaitActive): varsayılan kurulumda sorgu,
		// CH okuması, koşu satırı, Redis anahtarı yok. Edinimde bellek düşer, ilk
		// tik durumu CH'den kurar; lockDegraded'da her tik CH'den tazelenir.
		argoMetrics := argocd.NewMetricsWorker(store, argocd.ThanosMetricsQuerier{Svc: thanosSvc},
			argocd.ThanosRegistry{Svc: thanosSvc}, argocdSettings.Current)
		argoMetrics.SetDegradedCheck(lockDegradedNow.Load)
		// v0.10.985 — P3.2 eşleyici aynı işçinin içinde (aynı bayrak, aynı
		// lider): her mapperMin argocd_app_mapping'i uzlaştırır.
		argoMetrics.SetMapperStore(store)
		go func() {
			if !argoMetrics.WaitActive(ctx, 30*time.Second) {
				return
			}
			argoLeader := cache.NewLeaderHolder(lockImpl, "coremetry:lock:"+rollout.WorkerArgoCDMetrics, cache.LeaderTTL(time.Minute))
			argoMetrics.SetLeaderCheck(argoLeader.IsLeader)
			argoLeader.SetOnAcquire(func() { argoMetrics.OnAcquire(); argoMetrics.Tick(ctx) })
			argoLeader.Start(chstore.WithQueryTag(ctx, "worker:argocd-metrics"))
			argoMetrics.Run(ctx)
		}()
		// 2027-01-01 — Kubernetes olayları: her cluster'ın API sunucusundan LIST +
		// WATCH, tek lider, kendi kilidi (Redis yoksa koşmaz: fail-closed). Kilit
		// ilk cluster'da API erişimi açılınca başlar. Kapanışta kuyruk yazılır;
		// k8sEventsDone store.Close'tan önce beklenir.
		k8sWatch := k8sevents.New(k8sevents.Deps{Store: store, Registry: thanosSvc,
			Settings: chstore.CurrentK8sEvents, Cache: cacheImpl})
		k8sEventsDone = make(chan struct{})
		go func() {
			defer close(k8sEventsDone)
			wctx := chstore.WithQueryTag(ctx, "worker:k8s-events")
			if !k8sWatch.WaitActive(wctx) {
				return
			}
			k8sLeader := cache.NewLeaderHolder(lockImpl, k8sevents.LockKey, cache.LeaderTTL(30*time.Second))
			k8sLeader.Start(wctx)
			k8sWatch.Run(wctx, k8sLeader.IsLeader)
		}()
	}
	// v0.9.1150 — dış VictoriaMetrics OKUMA backend'i (tempo/thanos
	// simetriği): blob'u boot'ta yükle + 30s multi-pod senkron poll'u.
	// Kapalıyken (varsayılan) metrik yüzeyleri ClickHouse'tan okumaya
	// devam eder — Configured() tek karar noktası.
	vmSvc := vmetrics.New()
	teamVMRef.Store(vmSvc) // 2026-11-21 — takım türetici metrik etiketlerini buradan okur
	if err := vmSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[vmetrics] load persisted config: %v", err)
	}
	cfgRefresh.Add("vmetrics", func(ctx context.Context) error { return vmSvc.LoadPersisted(ctx, store) })
	// v0.10.2261 (Entity S6 parça 2) — entity syncer'ının metrik kolu: lider
	// tick'inde 15 dk'da bir ≤ 3 istek; etiket eşlemesi (pod) yoksa atlanır.
	if entitySyncer != nil {
		entitySyncer.SetMetricSource(vmSvc)
	}
	if mode.worker {
		// Problem motoru v2 (docs/anomaly/problem-motoru-v2.md). Varsayılan kip
		// shadow: eski motorun olaylarını okur, yalnız problem_engine_shadow ve
		// problem_engine_index ayarlarına yazar; problems ve bildirim değişmez.
		// on: kendi satırını yazar (SetPublisher), bildirimi ayrı anahtardır; yalnız yönetici açar
		// (Ayarlar → Problem motoru, PUT /api/admin/problem-engine).
		// detect=own iken servis, bağımlılık, kuyruk ve havuzu VM'den, iş yükünü
		// Thanos'tan kendisi ölçer (varsayılan; detect=legacy ikisine de hiç sormaz);
		// bu yüzden vmSvc'nin kayıtlı ayarı yüklendikten sonra başlar.
		engineLeader := cache.NewLeaderHolder(lockImpl, problemengine.LockKey, cache.LeaderTTL(time.Minute))
		engineLeader.Start(chstore.WithQueryTag(ctx, "worker:problem-engine"))
		engineLive := evaluator.NewGraphLive(entity.LiveIndexFor(cacheImpl), func() []string {
			var ids []string
			for _, c := range (rolloutClusterSource{thanosSvc}).Clusters() {
				ids = append(ids, c.ID)
			}
			return ids
		})
		engine := problemengine.New(store, engineLive, store, engineLeader)
		engine.SetDetector(problemdetect.New(problemdetect.Options{
			VM:      vmSvc,
			Thanos:  ml.NewThanosQuerier(thanosSvc),
			Live:    engineLive,
			IsBatch: func(service string) bool { return store.AnomalySensitivityForDetectors().IsBatchService(service) },
			Calendar: func() (chstore.AnomalyCalendarConfig, *time.Location) {
				return ml.CalendarFor(store.AnomalySensitivityForDetectors())
			},
			Incidents: problemengine.PastIncidents(store),
		}))
		engine.SetPublisher(store, func(ctx context.Context, p chstore.Problem, refire bool) {
			if refire {
				ctx = notify.WithRefire(ctx)
			}
			notifier.SendProblemAlert(ctx, p)
		}, func(p chstore.Problem) bool { return oracleSvc.SilentProblem(p.RuleID) })
		go engine.Start(chstore.WithQueryTag(ctx, "worker:problem-engine"))
	}
	// v0.10.1905 — anonim login özeti (docs/frontend/login-redesign.md). Branding
	// anahtarları (loginSummary/loginTopology) her rolde bellekte tutulur: uç
	// istek yolunda CH okumaz, ayar ≤ 30 sn gecikmeyle gelir. Henüz hiç
	// okunmadıysa uç KAPALI cevap verir.
	loginSummaryBranding := func(ctx context.Context) error {
		b, err := store.GetBranding(ctx)
		if err != nil {
			return err
		}
		api.SetLoginSummaryBranding(b)
		return nil
	}
	if err := loginSummaryBranding(ctx); err != nil {
		log.Printf("[login-summary] branding okunamadı (uç kapalı kalır): %v", err)
	}
	cfgRefresh.Add("login-summary", loginSummaryBranding)
	if mode.api {
		api.StartLoginSummarySync(ctx, cacheImpl) // her api pod'u 30 sn'de Redis'ten çeker
	}
	if mode.worker {
		// Anlık görüntüyü yalnız LİDER kurar (kendi kilidi, kalıp entity-sync);
		// Redis'e yazar, tuz + halka lider değişiminde oradan devralınır.
		lsLeader := cache.NewLeaderHolder(lockImpl, "coremetry:lock:login-summary", cache.LeaderTTL(time.Minute))
		lsLeader.Start(chstore.WithQueryTag(ctx, "worker:login-summary"))
		lsBuilder := loginsummary.New(loginsummary.Deps{
			Store: store,
			VM:    loginsummary.VMFromService(vmSvc),
			// v0.10.1948 — galaksi servis yıldızlarının hızı VM'den (servis etiketi).
			ServiceLabel: loginsummary.VMServiceLabel(),
			// Özet ayardan kapalıysa kurucu hiç sorgu atmaz; topoloji off ise okunmaz.
			Enabled:    api.LoginSummaryEnabled,
			TopologyOn: api.LoginSummaryTopologyOn,
			Load:       func() *loginsummary.Snapshot { return api.LoadLoginSummary(ctx, cacheImpl) },
			Publish:    func(snap *loginsummary.Snapshot) { api.PublishLoginSummary(ctx, cacheImpl, snap) },
		})
		go lsBuilder.Run(chstore.WithQueryTag(ctx, "worker:login-summary"), lsLeader.IsLeader)
	}
	// v0.10.1422 — Coremetry'nin kendi metrikleri Ayarlar'daki VM'e: selfobs'un
	// boot'ta kurulu okuyucusuna hedef GEÇ takılır (Init CH'den önce koşar).
	// Karar her 30 sn'lik turda vmSvc.SelfMetricsActive() ile okunur.
	selfobs.SetVMSink(vmSvc)
	// v0.10.302 — facet kaydı çapraz-pod yenileme (DDL/probe sonraki boot'ta).
	cfgRefresh.Add("trace-facets", func(ctx context.Context) error { return store.LoadTraceFacets(ctx) })
	// v0.9.1213 — JVM GC alarmlarının VM dönüşü: evaluator GC çiftini
	// YALNIZ vmetrics yapılandırılmışken, VM'den okuyarak değerlendirir
	// (SetLogs geç-bağlama emsali; runtime_vm.go başlığı).
	evalr.SetVMetrics(vmSvc)
	alertVM.SetVM(vmSvc)                                                                       // v0.10.1489 — yapılandırılmamışsa Configured()=false → span
	startML(ctx, mode, cfg, store, logsStore, vmSvc, thanosSvc, lockImpl, cacheImpl, notifier) // ML alt sistemi — main_ml.go (yerleşim config'ten, varsayılan sre; VM = trace kaynağı)
	// v0.10.293 (VM tek metrik deposu Dilim 1b) — OTLP metrik gövdesinin
	// VM'e HAM iletimi: ayrı, bayt bütçeli kuyruk (ingest yolunda ikinci ağ
	// çağrısı ASLA senkron — audit R5). Yazım kapalıyken ingester kopya bile
	// almaz (WriteReady istek anında okunur; PUT ile açılır, restart yok).
	// 400 (VM gövdeyi reddetti) yeniden denenmez — aynı gövde aynı cevabı
	// alır — loglanır ve düşer; 429/5xx/bağlantı consumer'ın retry'ına gider.
	vmForward := consumer.NewSized("vm-metrics", opts, otlp.MetricBodyApproxBytes,
		func(fctx context.Context, batch []otlp.MetricBody) error {
			for _, b := range batch {
				err := vmSvc.WriteOTLP(fctx, b.Body, b.Gzipped)
				switch {
				case err == nil, errors.Is(err, vmetrics.ErrNoWrite):
				case errors.Is(err, vmetrics.ErrRejected):
					log.Printf("[vm-metrics] forward rejected (dropped %d B): %v", len(b.Body), err)
				default:
					return err
				}
			}
			return nil
		})
	ing.SetMetricForward(vmForward)
	ing.SetForwardEnabled(vmSvc.WriteReady)
	if mode.ingest {
		vmForward.Start(pipeCtx)
	}
	if vmSvc.Configured() {
		v := vmSvc.Snapshot()
		log.Printf("[vmetrics] metric read backend enabled (baseUrl=%s authType=%s) — "+
			"metric discovery/query surfaces now read VictoriaMetrics, not ClickHouse",
			v.BaseURL, v.AuthType)
	}
	// v0.9.829 — Azure DevOps Server / TFS bağlantısı (tempo/thanos
	// simetriği). BİLİNÇLİ DAR: yalnız ayar + kimlik + bağlantı
	// testi; repo eşleme ve kod-inceleme sonraki dilim, bu yüzden
	// istemcinin şimdilik okuyucusu yok ve hiçbir davranış değişmiyor.
	devopsSvc := devops.New()
	if err := devopsSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[devops] load persisted config: %v", err)
	}
	cfgRefresh.Add("devops", func(ctx context.Context) error { return devopsSvc.LoadPersisted(ctx, store) })
	// v0.10.1122 — Azure DevOps wiki bilgisi (aynı DevOps bağlantısı; yeni
	// kimlik yok). Ayar blobu + 30 sn yenileme (cfgRefresh.Start'tan ÖNCE).
	wikiSvc := api.NewWikiService(store, devopsSvc, ragSvc)
	if err := wikiSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[wiki] load persisted config: %v", err)
	}
	cfgRefresh.Add("wiki", func(ctx context.Context) error { return wikiSvc.LoadPersisted(ctx, store) })
	// v0.10.115 — uygulama DB şema kataloğu (salt-okunur anlık görüntü;
	// SQLCODE'lu Explain'lerde kolon tanımı kanıtı). devops deseni; blob
	// MB olabildiğinden yenileme 5 dk.
	schemaSvc := appschema.NewService()
	if err := schemaSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[appschema] load persisted catalog: %v", err)
	}
	go schemaSvc.StartConfigRefresh(ctx, store, 5*time.Minute)
	// v0.10.87 — dış MCP sunucu istemcisi (devops bloğuyla aynı desen).
	mcpCliSvc := mcpclient.NewService()
	if err := mcpCliSvc.LoadPersisted(ctx, store); err != nil {
		log.Printf("[mcpclient] load persisted config: %v", err)
	}
	cfgRefresh.Add("mcpclient", func(ctx context.Context) error { return mcpCliSvc.LoadPersisted(ctx, store) })
	// v0.10.1132 — COREMETRY_MCP_SEED_JSON (Helm grafanaMcp.autoRegister): ad
	// başına ömür boyu bir kez tohum; operatörün kaydı/silmesi ezilmez
	// (internal/mcpclient/seed.go). Aktör "system" — istek yok.
	if raw := os.Getenv(mcpclient.SeedEnv); raw != "" {
		added, err := mcpCliSvc.ApplySeed(ctx, store, raw, os.Getenv)
		if err != nil {
			log.Printf("[mcpclient] seed: %v", err)
		}
		if len(added) > 0 {
			log.Printf("[mcpclient] seed: added %v", added)
			details, _ := json.Marshal(map[string]any{"added": added, "source": mcpclient.SeedEnv})
			if err := store.AppendAudit(ctx, chstore.AuditEntry{
				Time: time.Now().UnixNano(), ActorID: "system", ActorEmail: "system", ActorRole: "system",
				Action: "settings.mcp_servers.seed", TargetKind: "settings", TargetID: "mcp_client_servers",
				Details: string(details),
			}); err != nil {
				log.Printf("[mcpclient] seed audit: %v", err)
			}
		}
	}
	if tempoSvc.Configured() {
		t := tempoSvc.Snapshot()
		log.Printf("[tempo] external backend enabled (baseUrl=%s authType=%s orgId=%s)",
			t.BaseURL, t.AuthType, t.OrgID)
	}

	// ── Problem AI auto-explainer (v0.5.254) ─────────────────────────────────
	// Every 30s, fills the ai_summary column on newly-opened critical
	// problems via the Copilot. Operator sees "why fired + first
	// checks" pre-baked when they open /problems / /inbox, instead of
	// having to click "✨ Explain" themselves. HA-gated like every
	// other worker so multi-pod runs don't duplicate-call the LLM.
	// Configured()=false (no API key) silently noops the worker.
	// v0.5.488 — worker-only.
	var maintDone chan struct{} // bakım bildirimi döngüsü bitti (yalnız worker)
	if mode.worker {
		go anomaly.NewProblemExplainer(store, copilotSvc, lockImpl).Start(chstore.WithQueryTag(ctx, "worker:problem-explainer"))
		// v0.9.415 (operatör istegi) — P1 exception gruplarına proaktif
		// kök-sebep özeti: inbox'a "anonslanan" grup, operatör tıklamadan
		// trace+log soruşturmalı CoSRE özetiyle gelir. Aynı leader-lock /
		// Active() / kota-devre-kesici disiplinleri.
		go anomaly.NewExceptionExplainer(store, logsStore, copilotSvc, lockImpl).Start(chstore.WithQueryTag(ctx, "worker:exception-explainer"))
		// v0.9.437 (öneri #2) — P1 exception ANONSU: inbox'ın P1 formülünü
		// geçen grup, team-routing mail zincirinin ikiziyle owner+SRE
		// takımlarına maillenir (tc.Enabled tek kapı; notification_log
		// dedup — grup ömrü başına tek anons).
		// v0.10.782 — kanal yolu: P1/P2'ye ulaşan TAZE gruplar (Kind=exception,
		// kanal başına opt-in); merdiven api'den enjekte.
		exNotifier := notify.NewExceptionNotifier(store, notifier, lockImpl, api.ExceptionPriority)
		// v0.10.1092 — Oracle grupları (`ora:`) yalnız kaynağı problemMode=live
		// iken bildirilir (shadow = Exceptions'ta görünür, bildirim yok).
		exNotifier.SetGroupGate(func(g chstore.ExceptionGroup) (bool, time.Duration) {
			return oracle.GroupNotifyGate(oracleSvc.CurrentSettings(), g, time.Now())
		})
		// v0.10.1109 — Oracle P1 olayının kaynak özeti (aynı tikte > 5 grup):
		// kaynak + son 1 sa aynı istatistik önbelleğinden.
		exNotifier.SetOracleGroupRef(func(g chstore.ExceptionGroup) (notify.OracleGroupRef, bool) {
			st, ok := oracleGroupStats.Stats(g)
			if !ok {
				return notify.OracleGroupRef{}, false
			}
			return notify.OracleGroupRef{SourceID: st.Source.ID, SourceName: st.Source.Name, LastHour: st.LastHour, Unread: !st.BlobOK}, true
		})
		go exNotifier.Start(chstore.WithQueryTag(ctx, "worker:exception-notifier"))
		// v0.10.1533 (Problem standardı R5, D7) — P3 özeti: enforce kipinde
		// özete düşen P3 bildirimleri günün özet saatlerinde tek mesajda gider
		// (notify/digest.go). Lider kilitli; shadow/off kipinde kuyruk boş kalır.
		go notifier.RunDigestLoop(chstore.WithQueryTag(ctx, "worker:notify-digest"), lockImpl)
		// Açılış bekletmesi (notify/open_hold.go): openHold=enforce iken
		// bekletilen açılışları bırakır / düşürür. Lider kilitli; bekleyen küme
		// notification_log işaretlerinden (kalıcı). shadow/off: işaret yok, no-op.
		go notifier.RunOpenHoldLoop(chstore.WithQueryTag(ctx, "worker:notify-open-hold"), lockImpl)
		// Kapandıktan sonraki 30 dk içinde yeniden açılan Problem'in bekleyen ekip
		// maili (notify/team_mail.go): süre dolunca hâlâ açıksa bir kez. Lider kilitli.
		go notifier.RunTeamMailLoop(chstore.WithQueryTag(ctx, "worker:notify-team-mail"), lockImpl)
		// Bakım penceresinde açılıp pencere bitince hâlâ açık olan Problem, incident
		// ve exception grubunun geciken bildirimi (notify/maintenance_notice.go). Lider kilitli.
		maintDone = make(chan struct{})
		go func() {
			defer close(maintDone)
			notifier.RunMaintenanceNoticeLoop(chstore.WithQueryTag(ctx, "worker:notify-maintenance"), lockImpl)
		}()
		// v0.10.2578 — ÇÖZÜLDÜ (notify/resolved_notify.go): açılışı gitmiş,
		// P3 olmayan Problem'in kapanışı. Lider kilitli; resolvedNotify=shadow
		// (varsayılan) hiçbir şey göndermez, yalnız karar işareti yazar.
		go notifier.RunResolvedNotifyLoop(chstore.WithQueryTag(ctx, "worker:notify-resolved"), lockImpl)
		// CoSRE Faz C1 — bildirim anında bitmemiş araştırma bitince Zoom
		// mesajını düzenler / konuya tek yanıt (notify/sre_followup.go).
		go notifier.RunInvestigationFollowUpLoop(chstore.WithQueryTag(ctx, "worker:notify-followup"), lockImpl)
	}

	// ── Root-cause synthesizer (rc #2, v0.8.x) ───────────────────────────────
	// Every 30s, pre-computes + persists a ranked root-cause hypothesis per
	// anchor (recent anomalies + critical open problems) via the PURE
	// correlator.Synthesize fuser over the SAME bounded cross-signal evidence
	// the explainer + on-demand /rootcause fan-out use. /anomalies + /problems
	// then render a "Root cause: <suspect> (NN%)" ribbon (rc #3) with no
	// per-row synthesis. Leader-gated + batched like the explainer; no Copilot
	// dependency (deterministic ranking only). v0.8.x — worker-only.
	//
	// v0.9.1281 — KURULUR ama HENÜZ BAŞLATILMAZ. Derin soruşturma
	// kapısından geçen vakalarda artık otomatik kök-neden VERDICT'i de
	// üretiliyor ve üretici api.Server'da yaşıyor (prompt + kalkanlar +
	// kanıt kataloğu orada; anomaly→api importu derleme döngüsü olurdu).
	// Bu yüzden kanca Server kurulduktan SONRA bağlanıp döngü ondan sonra
	// başlıyor: Start()'tan sonra yazmak koşan tick'le yarışırdı.
	var rcSynth *anomaly.RootCauseSynthesizer
	if mode.worker {
		rcSynth = anomaly.NewRootCauseSynthesizer(store, lockImpl)
		// v0.10.242 — Problem↔Rollout korelasyonu: küme çevirisi (span değeri →
		// EffectiveID) + rollouts bayrağı; kapalıyken hiçbir sorgu koşmaz.
		rcSynth.SetRollouts(rolloutClusterSource{thanosSvc}, func() bool { return rolloutSettings.Resolved().Enabled })
		// v0.10.1583 — aday satırları uygulanan kaynaktan (v1 workload_rollouts |
		// v2 rollout_events); /api/rollouts* ile aynı karar (ResolvedV2().Source).
		rcSynth.SetRolloutSource(func() string { return rolloutSettings.ResolvedV2().Source })
		// v0.10.374 — VM dilim 3c: JVM heap / GC kanıtı VM yapılandırılmışsa
		// VictoriaMetrics'ten (çağrı anında karar), değilse ClickHouse.
		// v0.10.1270 — karar metricsrc çözümleyicisinde (FamilyOTelRuntime).
		rcSynth.SetRuntimePods(metricsrc.New(metricsrc.Backends{VM: vmSvc, CH: store, Thanos: thanosSvc}).RuntimePods())
		// v0.10.891 — heap bandı fazı: VM yapılandırılmışsa VM, değilse CH
		// (çağrı anında; anomaly_sensitivity.runtime.heapSource zorlayabilir).
		if anomDet != nil {
			anomDet.SetHeapSource(anomaly.NewHeapSource(vmSvc, store))
			// v0.10.1478 — RED serisi: VM yapılandırılmışsa servisin örneklenmemiş
			// HTTP/gRPC sunucu histogramı (anomaly_sensitivity.redSource=auto),
			// yoksa span MV'si; karar tik anında, servis başına.
			anomDet.SetREDSource(vmSvc)
		}
	}

	// ── HTTP server (OTLP + API + UI) ─────────────────────────────────────────
	// Cluster membership service (v0.5.253) — per-pod heartbeat
	// + member listing for /admin/cluster. Always created (Noop
	// cache → single-member view), so the admin page works the
	// same in dev as in a 10-pod K8s deployment.
	clusterSvc := cluster.New(cacheImpl, Version)
	go clusterSvc.Start(ctx)
	log.Printf("[cluster] pod id %s", clusterSvc.MyID())

	srv := api.NewServer(cfg.Listen.HTTP, ing, store, logsStore, webFS, authSvc, oidcSvc, ldapSvc, cacheImpl, notifier, copilotSvc, bus)
	srv.SetRAG(ragSvc)
	notifier.SetMailChart(srv.ProblemMailChart)              // Problem e-postasının grafiği (sayfayla aynı okuyucular)
	srv.SetAllowedOrigins(cfg.AllowedOrigins, cfg.PublicURL) // v0.10.804 — CORS allowlist (M4)
	if mode.worker {
		go srv.StartOperationCatalog(ctx, lockImpl)   // CoSRE operasyon tespiti Faz 1 — operasyon kataloğu
		go srv.StartTopologyHiddenSeed(ctx, lockImpl) // v0.10.2268 — gizli topoloji deseni: tek seferlik lider göçü
		go srv.StartBriefingProducer(ctx, lockImpl)   // CoSRE Login Briefing Faz 1 — takım kartları (varsayılan kapalı)
		// v0.10.2308 — Davis özneleri açık (gölge): tek seferlik lider geçişi.
		go srv.StartSubjectsDefaultFlip(ctx, lockImpl)
		// v0.10.1282 — AI SRE üreticisi: YALNIZ worker (lider kilidi
		// coremetry:lock:sre-enqueue); kuyruğa yazar, Problem'e dokunmaz.
		go sre.StartEnqueuer(chstore.WithQueryTag(ctx, "worker:sre-enqueue"), store, cacheImpl, lockImpl, srv.PublishSRE)
	}
	// v0.9.1281 — kanca bağlanır, ANCAK ŞİMDİ döngü başlar. Kanca kendi
	// kapılarını taşıyor (AutoExplainEnabled / Active / kota devre-kesici
	// / 30dk dedup), yani burada ek bir koşul yok: kapalı bir Copilot'ta
	// çağrı sessizce hiçbir şey yapmaz.
	if rcSynth != nil {
		rcSynth.SetAutoVerdict(srv.AutoRCAVerdict)
		go rcSynth.Start(chstore.WithQueryTag(ctx, "worker:rootcause-synth"))
	}
	// v0.9.775 — exception triyaj pencereleri (P1 tazeliği / P2 aynı-gün)
	// system_settings'ten. Boot'ta hidrate, sonra 30 sn'de bir yenile:
	// çok-pod kurulumda bir podda yapılan PUT diğerlerine bu döngüyle
	// ulaşır (tempo/copilot/ldap StartConfigRefresh deseni).
	srv.LoadExceptionTriage(ctx)
	cfgRefresh.Add("exception-triage", func(ctx context.Context) error { srv.LoadExceptionTriage(ctx); return nil })
	// v0.9.838 — alert-problem öncelik merdiveninin vidaları (ihlal katı /
	// bayat-critical saati), AYNI kablo. Config chstore'da paket-global
	// bir atomic pointer'da yaşıyor çünkü EnrichProblemsWithPriority
	// notify ve anomaly paketlerinden de çağrılıyor; bu satır olmadan
	// varsayılanlarda kalır (yani v0.9.838 öncesi davranış).
	srv.LoadProblemPriority(ctx)
	cfgRefresh.Add("problem-priority", func(ctx context.Context) error { srv.LoadProblemPriority(ctx); return nil })
	srv.LoadNotifyPolicy(ctx) // v0.10.1523 — notify_policy (Problem standardı R1, gölge kip)
	cfgRefresh.Add("notify-policy", func(ctx context.Context) error { srv.LoadNotifyPolicy(ctx); return nil })
	srv.LoadAIChatRetention(ctx) // v0.10.561 — sohbet arşivi saklama (ai_chat_retention)
	cfgRefresh.Add("ai-chat-retention", func(ctx context.Context) error { srv.LoadAIChatRetention(ctx); return nil })
	// v0.9.797 — metrik route dışlama kuralları, AYNI kablo. Derlenmiş set
	// Store'a yayınlanır; okuma yolları (metricquery / metricrate /
	// metrichist / route-tier) her sorguda oradan okur, yani ayar sıcak
	// yolda bir CH okuması DEĞİL bir atomic load. dropAtIngest işaretli
	// kuralların ingest ikizi pipeline motorunda yaşıyor (tek drop motoru)
	// ve oraya pipeline'ın kendi StartConfigRefresh'iyle yayılır.
	srv.LoadMetricExclusions(ctx)
	cfgRefresh.Add("metric-exclusions", func(ctx context.Context) error { srv.LoadMetricExclusions(ctx); return nil })
	// v0.10.733 — kök tanımı (strict | entry), aynı kablo.
	srv.LoadTraceRootDef(ctx)
	cfgRefresh.Add("trace-root-def", func(ctx context.Context) error { srv.LoadTraceRootDef(ctx); return nil })
	srv.LoadTracesLongWait(ctx) // v0.10.2466 — "Daha uzun bekle" tavanı
	cfgRefresh.Add("traces-long-wait", func(ctx context.Context) error { srv.LoadTracesLongWait(ctx); return nil })
	srv.LoadSpanMetricTopN(ctx) // FAZ 1 sorgu güvenilirliği — iki aşamalı ilk-N anahtarı + eşik
	cfgRefresh.Add("span-metric-topn", func(ctx context.Context) error { srv.LoadSpanMetricTopN(ctx); return nil })
	// v0.10.952 — PromQL konsolu korkulukları (promql_console), aynı kablo.
	srv.LoadPromQLConsoleSettings(ctx)
	cfgRefresh.Add("promql-console", func(ctx context.Context) error { srv.LoadPromQLConsoleSettings(ctx); return nil })
	// v0.10.1831 — /logs örnek boyu üst sınırı (logs_search), aynı kablo.
	srv.LoadLogsSearchSettings(ctx)
	cfgRefresh.Add("logs-search", func(ctx context.Context) error { srv.LoadLogsSearchSettings(ctx); return nil })
	// v0.9.800 — anomali dedektörünün izlediği metrik seti, AYNI kablo.
	// request_rate varsayılan KAPALI (operatör: false-pozitif). Dedektör
	// bu satırdan ÖNCE başlıyor ve kendi Start'ında bir kez hidrate
	// ediyor; buradaki yenileme döngüsü çok-pod yakınsaması için (PUT
	// başka bir pod'a düşse de lider pod 30 sn içinde görür).
	srv.LoadAnomalyTracked(ctx)
	cfgRefresh.Add("anomaly-tracked", func(ctx context.Context) error { srv.LoadAnomalyTracked(ctx); return nil })
	// v0.9.826 — dedektörün EŞİKLERİ, aynı kablo ve aynı gerekçe.
	srv.LoadAnomalySensitivity(ctx)
	cfgRefresh.Add("anomaly-sensitivity", func(ctx context.Context) error { srv.LoadAnomalySensitivity(ctx); return nil })
	// v0.10.259 — kayıtlar tamam, tek döngü. v0.10.2349: srv'nin 10 okuyucusu da
	// bu döngüde (eskiden ayrı 30 sn tikleri, her biri kendi FINAL okuması).
	// CoSRE araç dizisi örnekleri dilim 1 — havuz (saved_views cosre_tool_example)
	// bellekte; ayar off iken okunmaz, aksi halde 10 dk'da bir (chat_tool_examples.go).
	cfgRefresh.Add("cosre-tool-examples", srv.RefreshToolExamplePool)
	go cfgRefresh.Start(chstore.WithQueryTag(ctx, "worker:settings-refresh"))
	srv.SetLdapGroupSync(ldapGroupSync) // v0.8.526 — LDAP group-sync admin surface + snapshot reads
	// v0.8.444 — cmk_ servis token'ları: cache'i bağla (GenAI Studio →
	// MCP kimliği). Adapter chstore→auth tip köprüsü.
	authSvc.EnableAPITokens(ctx, tokenSourceAdapter{store})
	// v0.8.442 — wiki/URL kaynaklarının 30 dk'lık leader-gated senkronu.
	if !mode.headless() { // v0.10.1282 — sre pod'u lider yarışlarına girmez
		go srv.StartRAGSync(ctx, lockImpl)
	}
	// v0.10.1013 — Argo CD: keşfedilen instance'ların kendiliğinden kaydı
	// (argocd.autoRegister.enabled, varsayılan kapalı; kapalıyken sorgu / kilit yok).
	if !mode.headless() {
		go srv.StartArgoCDAutoRegister(ctx, lockImpl)
	}

	// v0.8.346 (HA audit H6) — the role guard the old comment only claimed:
	// OTLP HTTP routes 501 off the ingest role (a collector mis-pointed at
	// an api pod used to get its Exports 200-OK'd into channels nobody
	// drains), and the dependency-cache warmer runs on api pods only.
	srv.SetRoles(mode.ingest, mode.api)
	srv.SetLockDegraded(lockDegraded) // v0.8.212 — duplicate-worker HA warning on /admin/stats
	// v0.8.341 (H4) — Redis configured but down at boot: background re-probe
	// until it answers, then hot-swap the real cache+lock into the
	// switchables every consumer already holds. On recovery:
	//   - lockDegraded clears on /admin/stats (no pod restart needed);
	//   - LeaderHolders leave degraded on their next acquire attempt and
	//     race the REAL lock (v0.10.2226, K1: FailOpen holders were leader
	//     on every pod, FailClosed ones nowhere) — one leader per worker;
	//   - the SSE bridge + L1-invalidation subscribers are re-kicked (their
	//     boot-time Subscribe latched onto the Noop's never-delivering
	//     channel; re-calling opens a real Redis subscription — the stale
	//     goroutines idle harmlessly until shutdown).
	// Probe stops after the first success — steady-state Redis failures
	// surface per-call, as they always have.
	if lockDegraded {
		cache.StartRedisReprobe(ctx, 15*time.Second, func() (cache.Cache, cache.Lock, error) {
			return cache.New(cfg.Redis.URL)
		}, cacheSw, lockSw, func() {
			srv.SetLockDegraded(false)
			// Hemen false değil: her pod bir kalp atışı daha lider kalır.
			lockDegradedNow.ClearAfter(cache.LeaderTTL(time.Minute))
			bus.StartBridge(ctx)
			srv.StartCacheInvalidation(ctx)
		})
	}
	srv.SetLogstoreESManager(logsMgr) // v0.8.232 — Settings → Elasticsearch (UI-managed logs backend)
	srv.SetCluster(clusterSvc)
	srv.SetAutocomplete(acStore) // v0.8.80 — picker fast path; nil-safe, falls back to CH
	srv.SetPipeline(pipelineEng)
	srv.SetVersion(Version)
	srv.SetBuildVersion(BuildVersion)
	srv.SetBackgroundConfig(cfg.Background)
	api.SetIngestBatchSize(cfg.Ingestion.BatchSize) // v0.10.683 — /admin/clickhouse ölçüm paneli A/B bağlamı
	srv.SetTempo(tempoSvc)
	srv.SetThanos(thanosSvc)
	srv.SetEntity(entitySettings, entitySyncer)
	srv.SetRollout(rolloutSettings) // v0.10.200 — rollouts ayarı (her rol; PUT + bayrak kapısı)
	// v0.10.957 — Argo CD ayarı (her rol; GET/PUT + keşif; paket düzeyi, api.go büyümez).
	api.SetArgoCDSettings(argocdSettings)
	if mode.api {
		srv.StartRolloutTail(ctx) // v0.10.200 — pod-yerel SSE tail (audit §3 T); yalnız api
	}
	srv.SetVMetrics(vmSvc)
	srv.SetAlertVM(alertVM)  // v0.10.1489 — evaluator ile aynı örnek
	srv.SetOracle(oracleSvc) // v0.10.580 — Oracle kaynakları (her rol)
	srv.SetDevOps(devopsSvc)
	// v0.10.1122 — wiki bilgisi: servis yukarıda kuruldu (sohbet okuması her
	// api pod'unda). Senkron lider-kapılı ve yalnız api/worker rolünde — ingest
	// pod'u lider yarışına girmez.
	api.SetWiki(wikiSvc)
	if mode.api || mode.worker {
		go srv.StartWikiSync(ctx, lockImpl)
	}
	// v0.10.2109 — CoSRE kalite döngüsü D4: günlük v2 evalset koşusu (UTC gün
	// kapanışı + 2 sa, lider kilidi cosre-evalset-daily, 30 dk tavan, acil
	// fren system_settings cosre_evalset_daily; profil yerel değilse koşmaz).
	if mode.worker {
		go cosrelearn.StartEvalsetDaily(ctx, store, lockImpl, srv.RunDailyEvalset)
		// CoSRE öğrenme Faz 2+4 — gece kalite puanı; önce örneklem self-hosted
		// hakeme (yapılandırılmış AI profili; ai_calls'a "cosre-selfeval" düşer).
		// v0.10.2111 (kalite döngüsü D6) — gün puanlandıktan sonra en kötü 5
		// cevap aday vaka olarak saved_views'a (srv.WriteEvalsetCandidates).
		judge := func(jctx context.Context, system, user string) (string, error) {
			if !copilotSvc.Active() {
				return "", fmt.Errorf("AI yapılandırılmamış")
			}
			return copilotSvc.Explain(copilot.WithMeta(jctx, copilot.CallMeta{Surface: "cosre-selfeval", UserID: "system"}), system, user)
		}
		// v0.10.2114 — hakem koruması: "cosre-selfeval" yüzeyinin çözülen profili
		// yerel (self-hosted) işaretli değilse hakem çağrılmaz, gün atlanır.
		judgeLocal := func(jctx context.Context) bool {
			return copilotSvc.ProfileLocalOnly(copilot.WithMeta(jctx, copilot.CallMeta{Surface: "cosre-selfeval"}))
		}
		go cosrelearn.StartQualityJob(ctx, store, lockImpl, time.Hour, cosrelearn.LocalOnlyJudge(judge, judgeLocal), copilotSvc.ActiveModel, srv.AfterQualityDay) // aday vakalar + araç dizisi örnekleri havuzu
	}
	srv.SetMCPClient(mcpCliSvc)
	// v0.10.1282 — AI SRE drain: YALNIZ sre rolünde (all dahil). srv.MCPDeps()
	// her Set*'ten (Thanos, Entity, Rollout, VMetrics, MCPClient) SONRA —
	// sohbetle aynı kurucu, aynı okuyucular.
	// Dilim 1b — OpAMP sunucusu (:4320, main_opamp.go); opamp rolünde her zaman,
	// all modunda yalnız COREMETRY_OPAMP_ENABLED=true ile (operatör 2026-12-15).
	srv.SetOpAMPListener(opampListenerState(mode)) // Settings › Agents boş durumu
	var opampRun *opampRunner
	if mode.opamp {
		opampRun = startOpAMP(ctx, mode, cfg.Listen.OpAMP, store, cacheImpl, lockImpl)
	}
	var sreDone <-chan struct{}
	if mode.sre {
		sreDone = sre.StartDrain(chstore.WithQueryTag(ctx, "worker:sre-drain"), sre.DrainDeps{
			Deps: srv.MCPDeps(), Store: store, Cache: cacheImpl, Lock: lockImpl,
			PodID: clusterSvc.MyID(), Version: Version, Mode: mode.name,
			IdleExit: idleExitFor(mode), Publish: srv.PublishSRE,
			Copilot: copilotSvc, // v0.10.1287 — Faz 1b anlatımı (arka plan AI kapıları)
			Eval:    store,      // v0.10.1301 — Faz 5: tekrar özetleri değerlendirme koşusu satırına
		})
		// CoSRE doğruluk ölçümü A2 — replay notlayıcısı: drain'in yanında, lider
		// kilitli dakikalık tik (etiketli Problem tekrarlarını yerel hakemle
		// notlar; haftalık zamanlama system_settings "sre_agent.replay", kapalı).
		go sre.StartReplayGrader(ctx, sre.ReplayGraderDeps{Store: store, Settings: store, Cache: cacheImpl,
			Lock: lockImpl, Copilot: copilotSvc, Build: Version})
	}
	// v0.6.4 — Model Context Protocol server. Wired on api/all
	// modes only — worker / ingest pods don't take operator
	// traffic so they have no MCP listeners. External LLMs
	// (Claude Desktop, internal copilots) talk to the api fleet
	// the same way browsers do.
	//
	// Kayıt, Deps'in okuduğu her Set*'ten (Thanos, Entity, Rollout,
	// VMetrics) SONRA: dış sunucu uygulama içi sohbetle AYNI kurucuyu
	// (srv.MCPDeps) kullanır — ayrı bir literal varlık katmanını "kapalı",
	// cluster_metric'i devre dışı, metrik okumayı CH-only gösteriyordu.
	// Not: Metrics / ClusterMetrics burada BİR KEZ çözülür; sonradan
	// Settings'te değişen metrik backend'i sohbet yoluna (istek başına
	// kurulur) yansır, dış sunucuya yeniden başlatmada.
	if mode.api {
		mcpSvc := mcp.New("coremetry", Version)
		// v0.6.5 — register the telemetry tools so external LLMs
		// (and our own Copilot) can list_services / search_logs /
		// get_trace / query_metric / list_problems / list_anomalies
		// / get_service_health via tools/call.
		mcptools.Register(mcpSvc, srv.MCPDeps())
		mcpSvc.SetRelay(cacheSw) // eski SSE yolu çok pod'da: yanıt akışın pod'una gider
		staticRes, tplRes := mcpSvc.ResourceCount()
		log.Printf("[mcp] server ready (%d tools, %d resources, %d templates, %d prompts)",
			mcpSvc.ToolCount(), staticRes, tplRes, mcpSvc.PromptCount())
		srv.SetMCP(mcpSvc)
	}
	// Cross-pod L1 cache invalidation (v0.5.337). Subscribes
	// to the Redis pub/sub channel so a putBranding /
	// putTempoSettings / etc. on one pod evicts the cached
	// response from EVERY pod's L1 tier within ~50ms — closes
	// the multi-pod staleness gap (was bounded only by the
	// soft TTL, up to 5s + the SWR window).
	if !mode.headless() { // v0.10.1282 — sre-only pod HTTP API servis etmez
		srv.StartCacheInvalidation(ctx)
	}
	// Async audit drainer (v0.5.339). Mutation handlers push
	// rows onto a buffered channel; one background goroutine
	// batches them into a single CH INSERT every 200ms. Removes
	// the per-mutation goroutine + single-row insert cost that
	// bottlenecked high-rate admin scripts (bulk alert-rule
	// imports, mass acks).
	if !mode.headless() {
		srv.StartAuditDrainer(ctx)
	}
	if cfg.Auth.DemoMode {
		// Demo mode auto-signs the visitor in as the configured initial
		// admin so they can poke at every screen, including admin-only
		// surfaces (dashboards, channels, retention). The login page
		// auto-submits these creds — no password prompt.
		srv.EnableDemoMode(cfg.Auth.InitialAdmin, cfg.Auth.InitialPassword)
		log.Printf("[auth] DEMO MODE — login page auto-signs in as %s (admin). DO NOT use in production.", cfg.Auth.InitialAdmin)
	}
	// v0.5.488 — every mode runs the HTTP server. api/all serves the
	// full surface (API + UI + SSE). ingest/worker serve only
	// /api/health + /api/version stay on every role so Kubernetes
	// probes have something to hit (the OTLP-route role guard is
	// wired via srv.SetRoles above, v0.8.346).
	// v0.8.562 — hand the port from the boot listener to the real server.
	// Shutdown() closes the boot listener before Start() rebinds; the gap
	// is microseconds against probe periods of seconds.
	stopBootListener()
	// v0.10.1282 — sre-only: tam API yerine /livez + /readyz + /api/version.
	var sreHealth *http.Server
	if mode.headless() {
		// opamp pod'unda /readyz :4320 bağlanana kadar ve drain'de 503 (nil-safe).
		var ready func() bool
		if mode.opamp {
			ready = opampRun.Ready
		}
		sreHealth = startSREHealth(cfg.Listen.HTTP, mode.name, ready)
	} else {
		go func() {
			if err := srv.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("[http] %v", err)
			}
		}()
	}

	log.Println("┌──────────────────────────────────────────────┐")
	log.Printf("│         Coremetry APM    — ready (%s)        │", mode.name)
	if mode.ingest {
		log.Printf("│  OTLP/gRPC ingest:    %s         │", bannerAddr(cfg.Listen.GRPC))
	}
	if mode.opamp && opampRun != nil {
		log.Printf("│  OpAMP:               ws://%s/v1/opamp │", bannerAddr(cfg.Listen.OpAMP))
	}
	if mode.api {
		log.Printf("│  Web UI + REST API:   http://%s   │", bannerAddr(cfg.Listen.HTTP))
	} else if mode.headless() {
		log.Printf("│  Health-only HTTP:    http://%s   │", bannerAddr(cfg.Listen.HTTP))
	} else {
		log.Printf("│  Health-only HTTP:    http://%s   │", bannerAddr(cfg.Listen.HTTP))
	}
	log.Println("└──────────────────────────────────────────────┘")

	// v0.10.1282 — sreDone yalnız sre rolünde dolu (nil kanal sonsuza bekler).
	// Drain idle exit ile kapanırsa (IdleExit > 0) süreç düzenli çıkar (0).
	select {
	case <-ctx.Done():
	case <-sreDone:
		log.Println("[sre] drain bitti (idle exit) — süreç kapanıyor")
		cancel()
	}
	log.Println("Shutting down gracefully...")
	maintBudget := time.After(maintNoticeDrainBudget) // süre SIGTERM'den sayılır
	// v0.8.336 (HA audit H1) — ordered teardown. Sequence matters:
	//   1. Stop ACCEPTING: gRPC GracefulStop (GOAWAY to collectors,
	//      in-flight Exports finish, bounded 10s) + HTTP Shutdown. Before
	//      this fix the servers ran until process exit, ACKing post-
	//      SIGTERM Exports into channels nobody drained — and the abrupt
	//      gRPC cut is the client-side trigger of the otelcol
	//      zero-addresses wedge.
	//   2. THEN cancel the pipeline ctx and Stop EVERY consumer —
	//      exemplars + span_links used to be skipped entirely, racing
	//      their final flush against process exit.
	grpcHandle.Shutdown(10 * time.Second)
	otlpHTTPHandle.Shutdown(10 * time.Second) // v0.9.168 — dedicated :4318 listener (nil-safe)
	opampRun.Shutdown()                       // dilim 1b — WS bağlantıları yayılarak kapanır, son CH boşaltması (nil-safe)
	sctx, scancel := context.WithTimeout(context.Background(), httpShutdownBudget)
	if err := srv.Shutdown(sctx); err != nil {
		log.Printf("[http] shutdown: %v", err)
	}
	if sreHealth != nil {
		_ = sreHealth.Shutdown(sctx)
	}
	scancel()
	pipeCancel()
	if mode.ingest {
		spanConsumer.Stop()
		logConsumer.Stop()
		metricConsumer.Stop()
		exemplarConsumer.Stop()
		spanLinkConsumer.Stop()
		vmForward.Stop() // v0.10.293
		serverLogConsumer.Stop()
	}
	if k8sEventsDone != nil {
		<-k8sEventsDone // son yazım en çok 5 sn (k8sevents)
	}
	// Bakım sonrası bildirim: kaydı kapatılmış, gönderilmekte olan mesaj
	// tamamlansın; gerisinin kaydı durur, yeni lider gönderir.
	if !waitMaintNotices(maintDone, maintBudget) {
		log.Println("[notify] bakım bildirimi kapanış süresinde bitmedi")
	}
	// v0.10.1282 — drain'in düzenli kapanışı (uçuştaki işe ≤20 s, bitmeyen iş
	// queued'a döner) store.Close'tan (defer) ÖNCE bitmeli.
	if sreDone != nil {
		<-sreDone
	}
	log.Println("Bye.")
}

// buildLogStore picks the read backend for /api/logs based on config.
// Default is CH (same table the ingest pipeline writes to). When the
// operator selects "elasticsearch" we wrap the external cluster — pings
// it once at construction so a misconfigured ES surfaces immediately.
func buildLogStore(cfg *config.Config, ch *chstore.Store) (logstore.Store, error) {
	switch cfg.Logs.Backend {
	case "", "clickhouse":
		return logstore.NewCH(ch), nil
	case "elasticsearch":
		es := cfg.Logs.Elasticsearch
		store, err := logstore.NewES(logstore.ESConfig{
			Addresses:          es.Addresses,
			Username:           es.Username,
			Password:           es.Password,
			APIKey:             es.APIKey,
			InsecureSkipVerify: es.InsecureSkipVerify,
			Index:              es.Index,
			IndexTemplate:      es.IndexTemplate,
			// v0.8.228 — operator-configurable document field map. Empty
			// members fall back to the logstore ECS-ish defaults via
			// ESConfig.defaults(); set them to match the local mapping
			// (e.g. trace_id / @timestamp / message) without re-indexing.
			Fields: logstore.ESFieldMap{
				Timestamp:  es.Fields.Timestamp,
				TraceID:    es.Fields.TraceID,
				SpanID:     es.Fields.SpanID,
				Service:    es.Fields.Service,
				Body:       es.Fields.Message,
				SeverityTx: es.Fields.SeverityText,
				SeverityNo: es.Fields.SeverityNumber,
				Env:        es.Fields.Environment, // v0.8.400 — "" = self-discover
			},
		})
		if err != nil {
			return nil, err
		}
		// v0.8.231 — service→namespace resolver for the {namespace}
		// index-template placeholder, backed by the same span resource
		// attrs the topology soft-clustering uses. TTL-cached so the
		// hot /logs path costs one CH query per 5 minutes, not per
		// request.
		store.NamespaceResolver = newNamespaceResolver(ch)
		return store, nil
	default:
		return nil, fmt.Errorf("unknown logs backend %q (want clickhouse|elasticsearch)", cfg.Logs.Backend)
	}
}

// esSettingsFromConfig maps the env/YAML logs config to the manager's
// boot seed (v0.8.232) so Settings → Elasticsearch shows the effective
// config before any UI save, and an empty secret on PUT preserves the
// env-supplied credential the same way it preserves a UI-saved one.
func esSettingsFromConfig(cfg *config.Config) logstore.ESSettings {
	es := cfg.Logs.Elasticsearch
	backend := cfg.Logs.Backend
	if backend == "" {
		backend = "clickhouse"
	}
	return logstore.ESSettings{
		Backend:            backend,
		Addresses:          es.Addresses,
		Username:           es.Username,
		Password:           es.Password,
		APIKey:             es.APIKey,
		InsecureSkipVerify: es.InsecureSkipVerify,
		Index:              es.Index,
		IndexTemplate:      es.IndexTemplate,
		Fields: logstore.ESFieldMap{
			Timestamp:  es.Fields.Timestamp,
			TraceID:    es.Fields.TraceID,
			SpanID:     es.Fields.SpanID,
			Service:    es.Fields.Service,
			Body:       es.Fields.Message,
			SeverityTx: es.Fields.SeverityText,
			SeverityNo: es.Fields.SeverityNumber,
			Env:        es.Fields.Environment, // v0.8.400 — "" = self-discover
		},
	}
}

// newNamespaceResolver returns a TTL-cached service→namespace lookup
// (5 min) over chstore.GetServiceNamespaces for the ES index-template
// {namespace} placeholder (v0.8.231). 24h attribution window so a
// service quiet for a few hours keeps resolving; the query itself is
// bounded (GROUP BY over LowCardinality service_name, LIMIT 5000,
// max_execution_time 10). On a CH error the previous map is kept and
// the retry waits out the TTL — a resolver hiccup must never hammer CH
// per log query. Unknown service → "" (logstore substitutes "*").
func newNamespaceResolver(ch *chstore.Store) func(context.Context, string) string {
	var (
		mu      sync.Mutex
		m       map[string]string
		fetched time.Time
	)
	return func(ctx context.Context, service string) string {
		mu.Lock()
		defer mu.Unlock()
		if m == nil || time.Since(fetched) > 5*time.Minute {
			nm, err := ch.GetServiceNamespaces(ctx, 24*time.Hour)
			if err != nil {
				log.Printf("[logstore-es] namespace resolve failed (index template uses * until retry): %v", err)
			} else {
				m = nm
			}
			fetched = time.Now()
		}
		return m[service]
	}
}

// runExceptionRefresher polls recent exception events and keeps the
// exception_groups inbox in sync. Cheap (one CH GROUP BY per minute) and
// safe to run while the user is also driving the inbox UI.
//
// v0.5.426 — switched from per-tick TryAcquire/Release (alternating
// execution across pods) to true leader designation via
// LeaderHolder. Single pod owns leadership for the worker's
// lifetime + refreshes the lease in the background; ticks just
// check IsLeader and skip when not leader. Other pods sit idle
// instead of executing redundant work.
// nextExceptionRefreshSince runs one errors-inbox refresh pass and
// returns the window for the NEXT pass.
//
// v0.9.769 — BAŞARIDA pencere CHECKPOINT'lenir: yeni `since`, biten
// geçişin taradığı üst sınır (`until`). Pencereler böyle örtüşmez ve
// mergeExceptionGroup gelen sayıyı ARTIM olarak toplayabilir. Eski
// davranış her geçişte now-5m'e atlıyordu; ardışık pencereler ~5dk
// örtüşüyor, çift sayımı önlemek için merge max() alıyor, dolayısıyla
// artımlar yutuluyordu — operatör ekranında sayı 191'de donarken
// lastSeen ilerliyordu.
//
// BAŞARISIZLIKTA davranış AYNEN v0.9.188 sözleşmesi: pencere yine de
// 5-dakikalık trailing dilime ilerler. Kalıcı olarak patlayan bir 24h
// ilk-tick (prod OOM / CH code 241) loop'u aynı pencerede sonsuza
// kilitlememeli (yoksa inbox ucuz 5dk rejimine hiç geçemez ve yeni
// hiçbir exception görünmez). Döngüden ayrıştırıldı ki main_test.go
// her iki dalı da pinleyebilsin.
func nextExceptionRefreshSince(refresh func(time.Time) (int, time.Time, error), since, now time.Time) (nextSince time.Time, n int, err error) {
	n, until, err := refresh(since)
	if err != nil {
		return now.Add(-5 * time.Minute), n, err
	}
	return until, n, nil
}

func runExceptionRefresher(ctx context.Context, store *chstore.Store, lock cache.Lock) {
	const lockKey = "coremetry:lock:exception-refresher"
	const interval = 60 * time.Second
	leader := cache.NewLeaderHolder(lock, lockKey, 90*time.Second)
	leader.Start(ctx)

	// Boot tohumu (v0.9.769): kayıtlı en taze last_seen'den devam et.
	// Sayaçlar artık toplandığı için (mergeExceptionGroup) her restart'ta
	// 24 saati baştan taramak geçmişi İKİNCİ kez saymak demekti. Kayıtlı
	// damgadan devam edince pod'un ayakta olmadığı aralık tam bir kez
	// sayılır, öncesi hiç. Tablo boşsa (ilk kurulum) 24h backfill'e düşeriz.
	// Sonraki tikler bir öncekinin `until`'ından başlar — pencereler
	// örtüşmez.
	since := time.Now().Add(-24 * time.Hour)
	seedCtx, cancelSeed := context.WithTimeout(ctx, 5*time.Second)
	if last, ok := store.MaxExceptionGroupLastSeen(seedCtx); ok && last.After(since) {
		since = last
		log.Printf("[errors-inbox] boot tohumu: kayıtlı last_seen %s",
			last.UTC().Format(time.RFC3339))
	}
	cancelSeed()
	// v0.6.24 — auto-resolve any open/acknowledged group whose last
	// occurrence is older than this threshold (the "Resolved tab stays
	// empty forever" fix). Window + rationale live next to exResolveGrace
	// in chstore so both exception-lifecycle timings are co-located +
	// unit-tested. v0.8.x: 14d → 24h (operator: transitions too slow).
	//
	// v0.9.775 — artık operatör vidası: exception_triage.staleResolveHours.
	// Süpürme 6 tikte bir (≈6 dk) koşuyor, yani ayarı orada okumak 6
	// dakikada BİR ayar sorgusu demek — ihmal edilebilir, ve karşılığında
	// ayar değişikliği yeniden başlatma beklemiyor. Kayıt yoksa /
	// CH tökezlerse Get varsayılana (24sa) düşer.
	// Sweep cadence is generous — the cutoff moves a minute at a
	// time; running this every 6 ticks (6 min) is plenty. Use a
	// modulo on a tick counter rather than a second ticker so the
	// HA leader-holder still gates both paths.
	tickCount := 0
	regressFixed := false // v0.10.2432 — bir kezlik düzeltme (lider, yenilemeyle sıralı)
	tick := func() {
		if !leader.IsLeader() {
			return
		}
		// Pencere yönetimi nextExceptionRefreshSince helper'ında:
		// BAŞARIDA checkpoint (yeni since = biten geçişin until'ı, örtüşme
		// yok — v0.9.769), BAŞARISIZLIKTA 5dk trailing'e ilerleme (v0.9.188
		// kilitlenme koruması). Her iki dal da main_test.go'da pinli.
		var n int
		var err error
		defer func(t time.Time) { selfobs.ObserveJob("exception_refresher", t, err) }(time.Now()) // v0.10.1422 — worker RED
		since, n, err = nextExceptionRefreshSince(
			func(s time.Time) (int, time.Time, error) { return store.RefreshExceptionGroups(ctx, s) },
			since, time.Now())
		if err != nil {
			log.Printf("[errors-inbox] refresh: %v", err)
			return
		}
		if n > 0 {
			log.Printf("[errors-inbox] refreshed %d groups", n)
		}
		// v0.10.2432 — süpürme kapanışından "regressed" açılmış eski grupları
		// sıradan açık gruba çevir (span kanıtı; exception_resolve_source.go).
		if !regressFixed {
			if fixed, ferr := store.CorrectAutoResolvedRegressions(ctx); ferr != nil {
				log.Printf("[errors-inbox] auto-resolve regression fix: %v", ferr)
			} else {
				regressFixed = true
				if fixed > 0 {
					log.Printf("[errors-inbox] relabelled %d sweep-resolved regressed group(s) as open", fixed)
				}
			}
		}

		// Stale-sweep every 6th tick (≈ every 6 min). Hourly
		// would be fine too; 6-min keeps the operator-visible
		// lag tighter for installs that fix a bug today and
		// want the group cleared from the inbox by tomorrow.
		tickCount++
		if tickCount%6 == 0 {
			staleHorizon := store.GetExceptionTriage(ctx).StaleHorizon()
			swept, err := store.AutoResolveStaleExceptionGroups(ctx, staleHorizon)
			if err != nil {
				log.Printf("[errors-inbox] stale auto-resolve: %v", err)
			} else if swept > 0 {
				log.Printf("[errors-inbox] auto-resolved %d stale group(s) (>%v idle)",
					swept, staleHorizon)
			}
		}
	}

	tick() // immediate backfill on boot (idempotent — non-leader skips)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}

// runLdapGroupSync runs the periodic LDAP/AD group-membership sync on the
// worker leader (v0.8.526). Leader-gated like runExceptionRefresher so a
// multi-pod install syncs the directory exactly once per interval; the
// engine's own atomic snapshot + the 30s CH re-hydrate on every pod fan
// the result out. A failed round is fail-stale: the prior snapshot + last
// CH state survive (the engine never swaps its pointer on error).
func runLdapGroupSync(ctx context.Context, engine *ldap.SyncEngine, lock cache.Lock) {
	const lockKey = "coremetry:lock:ldap-groupsync"
	interval := engine.SyncInterval()
	leader := cache.NewLeaderHolder(lock, lockKey, cache.LeaderTTL(interval))
	leader.Start(ctx)

	tick := func() {
		if !leader.IsLeader() || !engine.Enabled() {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, engine.SyncTimeout())
		defer cancel()
		if _, err := engine.Sync(cctx); err != nil {
			log.Printf("[ldap-groupsync] sync: %v", err)
		}
	}

	tick() // one immediate round on boot (idempotent; non-leader skips)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}

// runServiceTeamDeriver periodically derives each service's owner team
// (ug-team / ug_team) and sre team (sy-team / sy_team) from its span/resource
// attributes and fills the EMPTY service_metadata.owner_team / sre_team fields
// (manual catalog edits win; all other metadata is preserved — the upsert is a
// full-row replace, so PopulateServiceTeamsFromSpans read-merge-writes).
// Leader-gated so it runs once cluster-wide. Populates the /services team
// dropdowns, the catalog chips, and notify team routing automatically.
// teamVMRef — 2026-11-21: takım türeticisinin VM kaynağı (vmSvc türeticiden
// SONRA kurulur; nil iken metrik etiketi okunmaz).
var teamVMRef atomic.Pointer[vmetrics.Service]

func runServiceTeamDeriver(ctx context.Context, store *chstore.Store, lock cache.Lock, vm func() *vmetrics.Service) {
	const lockKey = "coremetry:lock:service-team-deriver"
	const interval = 10 * time.Minute
	const window = 3 * time.Hour
	leader := cache.NewLeaderHolder(lock, lockKey, cache.LeaderTTL(interval))
	tick := func() {
		if !leader.IsLeader() {
			return
		}
		// v0.9.715 (perf #5) — üç ayrı 3-saatlik tarama TEK taramaya indi
		// (DeriveServiceMetadataAll; SELECT baytının %9.3'ü). Merge/pin/
		// TOCTOU yarıları birebir; yalnız türetme birleşti.
		// 2026-11-21 — metrik serilerinin ug_team / sy_team etiketleri EN DÜŞÜK
		// öncelikle (yalnız metrik gönderen servis de takım süzgecine girer).
		var metricTeams map[string]chstore.ServiceTeams
		if v := vm(); v != nil && v.Configured() {
			if mt, merr := v.ServiceTeamLabels(ctx); merr == nil {
				metricTeams = mt
			} else {
				log.Printf("[team-derive] metric team labels: %v", merr)
			}
		}
		n, nd, nn, err := store.PopulateAllServiceMetadata(ctx, window, metricTeams)
		if err != nil {
			log.Printf("[metadata-derive] %v", err)
			return
		}
		if n > 0 {
			log.Printf("[team-derive] filled owner/sre team for %d service(s) from span attrs", n)
		}
		if nd > 0 {
			log.Printf("[metadata] deployment derive: %d service(s) updated", nd)
		}
		if nn > 0 {
			log.Printf("[ns-derive] filled namespace for %d service(s) from span attrs", nn)
		}
	}
	// v0.9.730 — boot-tick yerine EDİNİM tetiği: rolling restart'ta eski
	// pod kilidi bırakır, yeni pod saniyeler içinde edinir ve İLK türetme
	// hemen koşar (eskiden bir sonraki 10 dk ticker'ını bekliyordu; boot
	// tick'i o anda lider olunmadığı için no-op'tu). İlk-kurulum da aynı
	// yoldan: edinim = tick.
	leader.SetOnAcquire(tick)
	leader.Start(ctx)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}

// bootstrapAdminID derives a STABLE id for the seeded admin from its email so
// concurrent multi-pod boots (distributed mode) and re-seeds converge on the
// SAME id — ReplacingMergeTree(ORDER BY id) then dedups them to a single row
// instead of leaving N duplicate "admin" rows on /users (operator-reported,
// v0.7.3). Pure — unit-tested in main_test.go.
func bootstrapAdminID(email string) string {
	sum := sha256.Sum256([]byte(email))
	return hex.EncodeToString(sum[:8]) // 16 hex chars — same width as the old random id
}

// resetExitsAfterDrop decides whether the process exits after a schema reset.
// Pure so it's unit-tested. The --reset-schema FLAG path is a one-shot Job
// (drop + exit; the next Deployment pod recreates). The
// COREMETRY_CH_RESET_SCHEMA ENV path is set on the long-running Deployment, so
// it must NOT exit — it falls through to chstore.New() and recreates the
// schema in the same boot. Exiting on the env path restarts into another drop
// forever (CrashLoopBackOff, DB never recreated — v0.8.207 incident).
func resetExitsAfterDrop(viaEnv bool) bool {
	return !viaEnv
}

// isLockDegraded reports the multi-pod HA hazard: Redis was configured (the
// operator wants a distributed leader lock) but the connection failed, so the
// pod runs the always-leader Noop lock. Pure so the warning condition is
// unit-tested. NOT degraded when Redis was never configured (single-pod /
// dev — always-leader is correct there) nor when Redis connected. v0.8.212.
func isLockDegraded(redisConfigured, redisConnected bool) bool {
	return redisConfigured && !redisConnected
}

// selfObsDefaultEndpoint turns the gRPC listen address into the self-observability
// OTLP target on localhost — ":4317" → "localhost:4317", "0.0.0.0:4317" →
// "localhost:4317". Pure so the default-on wiring is unit-tested. v0.8.218.
func selfObsDefaultEndpoint(grpcListen string) string {
	port := "4317"
	if i := strings.LastIndex(grpcListen, ":"); i >= 0 && i+1 < len(grpcListen) {
		port = grpcListen[i+1:]
	}
	return "localhost:" + port
}

// shouldWriteBootstrapAdmin decides whether seedInitialAdmin writes the admin
// row. Pure so it's unit-tested. Normally we only seed when the users table is
// EMPTY (seed-once; UI password rotation then survives restarts). When `force`
// is set the env creds are authoritative — we reconcile the bootstrap admin's
// password on every boot regardless of existing rows. force is true when
// COREMETRY_ADMIN_RESET is set (operator recovering a locked-out admin or
// managing creds via a secret) OR when demo mode is on (the published demo
// creds must stay valid so the login page can auto-sign-in — otherwise a stale
// DB password breaks the "open straight in" demo flow).
func shouldWriteBootstrapAdmin(userCount int64, force bool) bool {
	return userCount == 0 || force
}

// seedInitialAdmin creates the bootstrap admin when the users table is empty,
// or — when COREMETRY_ADMIN_RESET or demo mode is set — force-reconciles its
// password from the env on every boot. The id is derived from the email
// (bootstrapAdminID) so the reset UPSERTs the SAME row, never a duplicate.
func seedInitialAdmin(ctx context.Context, store *chstore.Store, ac config.AuthConfig) error {
	if ac.InitialAdmin == "" || ac.InitialPassword == "" {
		return nil
	}
	// Demo mode publishes these creds for auto-login, so they must match the DB.
	force := ac.AdminReset || ac.DemoMode
	n, err := store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if !shouldWriteBootstrapAdmin(n, force) {
		return nil
	}
	hash, err := auth.HashPassword(ac.InitialPassword)
	if err != nil {
		return err
	}
	// v0.8.224 — on a force reconcile, reuse the EXISTING admin row's id
	// (resolved by EMAIL) so a pre-v0.7.3 install — whose admin was seeded with
	// a RANDOM id, never migrated — gets its password updated IN PLACE rather
	// than a SECOND row keyed by the deterministic bootstrapAdminID. users is
	// ReplacingMergeTree dedup-by-id, so two ids = two admin rows for one email,
	// and GetUserByEmail (FINAL, LIMIT 1, no ORDER BY) could then keep returning
	// the stale-password row — the exact duplicate-admin symptom v0.7.3 killed.
	adminID := bootstrapAdminID(ac.InitialAdmin)
	if force {
		if existing, lookupErr := store.GetUserByEmail(ctx, ac.InitialAdmin); lookupErr == nil && existing != nil && existing.ID != "" {
			adminID = existing.ID
		}
	}
	u := chstore.User{
		ID:           adminID,
		Email:        ac.InitialAdmin,
		PasswordHash: hash,
		Role:         auth.RoleAdmin,
	}
	if err := store.UpsertUser(ctx, u); err != nil {
		return err
	}
	switch {
	case n > 0 && ac.DemoMode:
		log.Printf("[auth] demo mode — reconciled demo admin %q password from env so the login page can auto-sign-in", ac.InitialAdmin)
	case n > 0 && ac.AdminReset:
		log.Printf("[auth] COREMETRY_ADMIN_RESET — reconciled admin %q password from env "+
			"(remove the flag once you can log in, or keep it for env-managed creds)", ac.InitialAdmin)
	default:
		log.Printf("[auth] seeded initial admin %q (change the password via API after first login)", ac.InitialAdmin)
	}
	return nil
}

// exampleRunbooks are the starter runbooks seeded into a FRESH install so the
// /runbooks page demonstrates the feature — and every step kind — out of the
// box. Incident-response themed. Deterministic ids so a concurrent multi-pod
// seed dedups to one copy each (ReplacingMergeTree), same lesson as the
// bootstrap admin. (v0.7.5)
func exampleRunbooks() []chstore.Runbook {
	mk := func(id, title, desc string, steps []chstore.RunbookStep) chstore.Runbook {
		for i := range steps {
			steps[i].ID = fmt.Sprintf("%s-s%d", id, i+1)
			steps[i].Order = i
		}
		return chstore.Runbook{ID: id, Title: title, Description: desc, Steps: steps, Enabled: true, Labels: []string{"example"}, CreatedBy: "system"}
	}
	return []chstore.Runbook{
		mk("example-api-5xx", "API gateway 5xx spike",
			"# When to run\nElevated 5xx error rate on the API gateway.\n\n## Goal\nLocalise the fault, then decide rollback vs scale.",
			[]chstore.RunbookStep{
				{Kind: "manual", Title: "Acknowledge & assess", Instructions: "Open the service's RED dashboard. Is the 5xx **service-wide** or one route? Note the start time and the last deploy."},
				{Kind: "query", Title: "Pull error rate (last 15m)", Instructions: "Confirm the breach and which operations are affected.", Query: "error_rate by operation where service = 'api-gateway'"},
				{Kind: "http", Title: "Page on-call", Instructions: "Notify the on-call channel (edit the URL for your webhook).", Method: "POST", URL: "https://example.com/webhook", Headers: map[string]string{"Content-Type": "application/json"}, Body: `{"text":"API gateway 5xx spike — runbook started"}`},
				{Kind: "manual", Title: "Decide: roll back or scale", Instructions: "If the spike followed a deploy → **roll back**. If it's load-driven → **scale out**. Record the decision here."},
			}),
		mk("example-db-pool", "Database connection pool exhausted",
			"# When to run\nClients see `too many connections` or DB-call timeouts.",
			[]chstore.RunbookStep{
				{Kind: "manual", Title: "Confirm the symptom", Instructions: "Are clients seeing connection timeouts / 'too many connections'?"},
				{Kind: "query", Title: "DB latency & errors", Instructions: "Which service's DB calls are degraded?", Query: "p99_ms by service where db_system != ''"},
				{Kind: "bash", Title: "Restart the offending pod", Instructions: "**Edit the command for your cluster, then remove the leading `echo`.**", Command: "echo 'kubectl rollout restart deploy/<service> -n prod'"},
				{Kind: "manual", Title: "Verify recovery", Instructions: "Connection count back to baseline? Resolve the incident."},
			}),
		mk("example-health-triage", "Service health check & triage",
			"# Quick triage\nProbe an upstream and summarise. Demonstrates the **coremetry-agent** running an `http` step then a `javascript` step automatically.",
			[]chstore.RunbookStep{
				{Kind: "http", Title: "Probe upstream", Instructions: "The agent fetches the upstream and records the status + body.", Method: "GET", URL: "https://example.com"},
				{Kind: "javascript", Title: "Summarise", Instructions: "The agent computes a one-line summary (pure JS — no I/O).", Script: "const healthy = true;\n'triage: upstream ' + (healthy ? 'reachable ✓' : 'DOWN ✗');"},
				{Kind: "manual", Title: "Confirm & close", Instructions: "Eyeball the step outputs above, then close the runbook."},
			}),
	}
}

// seedExampleRunbooks populates the starter runbooks on a FRESH install only
// (no-op once any runbook exists, so operator edits/deletes stick). Idempotent
// across concurrent pods via the deterministic ids in exampleRunbooks.
func seedExampleRunbooks(ctx context.Context, store *chstore.Store) {
	existing, err := store.ListRunbooks(ctx)
	if err != nil {
		log.Printf("[runbooks] seed check: %v", err)
		return
	}
	if len(existing) > 0 {
		return
	}
	rbs := exampleRunbooks()
	for _, rb := range rbs {
		if err := store.UpsertRunbook(ctx, rb); err != nil {
			log.Printf("[runbooks] seed example %q: %v", rb.ID, err)
		}
	}
	log.Printf("[runbooks] seeded %d example runbooks", len(rbs))
}

// runMigration is the --migrate-from one-shot path. Resolves each
// requested table to its local-shard name (so `_local` flavour
// in cluster mode), then runs a day-partitioned bulk copy from
// the remote single-node CH into the destination.
//
// The migrator only logs progress and exits non-zero on first
// failure — operators can re-run with the same range, the
// idempotency check (compare counts per day) skips already-
// finished partitions automatically.
func runMigration(ctx context.Context, store *chstore.Store,
	addr, db, user, pass, tables string, days int,
) {
	if days <= 0 {
		log.Fatalf("[migrate] --migrate-days must be > 0")
	}
	tableList := []string{}
	for _, t := range strings.Split(tables, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tableList = append(tableList, t)
		}
	}
	if len(tableList) == 0 {
		log.Fatalf("[migrate] --migrate-tables empty")
	}

	to := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	from := to.AddDate(0, 0, -days)
	plans := make([]chmigrate.Plan, 0, len(tableList))
	for _, t := range tableList {
		// `profiles` partitions on start_time, not time — every other
		// destination table uses `time` (kept aligned across the
		// schema in store.go). Caller can override via flag if a
		// future table has a different column.
		col := "time"
		if t == "profiles" {
			col = "start_time"
		}
		plans = append(plans, chmigrate.Plan{
			Table: t, TimeCol: col, From: from, To: to,
		})
	}

	mig := &chmigrate.Migrator{
		Conn: store.Conn(),
		Source: chmigrate.SourceConfig{
			Addr: addr, Database: db, Username: user, Password: pass,
		},
		LocalTable: store.LocalTableName,
		Progress: func(day time.Time, p chmigrate.Plan, copied uint64, skipped bool) {
			if skipped {
				log.Printf("[migrate] %s %s: skip (%d rows already present)", p.Table, day.Format("2006-01-02"), copied)
			} else {
				log.Printf("[migrate] %s %s: copied %d rows", p.Table, day.Format("2006-01-02"), copied)
			}
		},
	}
	log.Printf("[migrate] %d table(s) × %d day(s) = %d operations", len(plans), days, len(plans)*days)
	if err := mig.Run(ctx, plans); err != nil {
		log.Fatalf("[migrate] %v", err)
	}
	log.Printf("[migrate] done — destination ready, you can now cut traffic over")
}

// trustedHeaderUserStore adapts *chstore.Store onto the
// auth.UserLookup interface so the auth package doesn't take a
// hard dependency on chstore (and the resulting import cycle).
// The two methods translate the chstore.User shape to/from the
// minimal auth.LookupUser triple the trusted-header path needs.
type trustedHeaderUserStore struct{ store *chstore.Store }

func (s *trustedHeaderUserStore) GetUserByEmail(ctx context.Context, email string) (*auth.LookupUser, error) {
	u, err := s.store.GetUserByEmail(ctx, email)
	if err != nil || u == nil {
		return nil, err
	}
	return &auth.LookupUser{ID: u.ID, Email: u.Email, Role: u.Role}, nil
}

func (s *trustedHeaderUserStore) UpsertUser(ctx context.Context, u auth.LookupUser) error {
	// Auto-provisioned users get no password — OIDC pattern.
	// PasswordHash empty + AuthProvider="trusted" means local
	// password login is refused for the row; logout / re-login
	// always re-hits the trusted-header path.
	return s.store.UpsertUser(ctx, chstore.User{
		ID:           u.ID,
		Email:        u.Email,
		Role:         u.Role,
		AuthProvider: "trusted",
	})
}

// aiCallRecorder is the chstore-backed implementation of
// copilot.Recorder (v0.5.163). Sits in main rather than either
// package so neither chstore nor copilot needs to import the
// other — keeps the dependency graph clean. RecordCall runs on a
// goroutine inside copilot.Service so the user's request returns
// the moment the LLM responds; this method just translates the
// shape and writes the row.
type aiCallRecorder struct {
	store *chstore.Store
}

func (r aiCallRecorder) RecordCall(ctx context.Context, c copilot.CallRecord) {
	row := chstore.AICall{
		ID:             c.ID, // v0.10.1280 — copilot basar; boşsa InsertAICall
		CreatedAt:      c.CreatedAt.UnixNano(),
		Surface:        c.Surface,
		ExchangeID:     c.ExchangeID,
		Provider:       c.Provider,
		Model:          c.Model,
		BaseURL:        c.BaseURL,
		DurationMs:     c.DurationMs,
		InputTokens:    c.InputTokens,
		OutputTokens:   c.OutputTokens,
		CachedTokens:   c.CachedTokens, // v0.10.807
		Status:         c.Status,
		ErrorMsg:       c.ErrorMsg,
		PromptChars:    c.PromptChars,
		ResponseChars:  c.ResponseChars,
		UserID:         c.UserID,
		UserEmail:      c.UserEmail,
		PromptSample:   c.PromptSample,
		ResponseSample: c.ResponseSample,
		// v0.10.409
		PromptVersion:  c.PromptVersion,
		ProfileID:      c.ProfileID,
		ErrorClass:     c.ErrorClass,
		TTFTMs:         c.TTFTMs,
		StreamFallback: c.StreamFallback,
		ShieldHits:     c.ShieldHits,
		TraceID:        c.TraceID, // v0.10.1463 (D1)
		// v0.10.2297 — serbest döngü: tur sayısı + en büyük tek prompt (0 = bilinmiyor)
		ModelRounds:     c.ModelRounds,
		PeakInputTokens: c.PeakInputTokens,
		// v0.10.2318 — döngü kırılımı (0 = bilinmiyor)
		LoopModelMs:           c.LoopModelMs,
		LoopToolMs:            c.LoopToolMs,
		LoopToolCalls:         c.LoopToolCalls,
		LoopMaxRoundToolCalls: c.LoopMaxRoundToolCalls,
		LoopGatewayRetry:      c.LoopGatewayRetry,     // v0.10.2321
		LoopCompactedResults:  c.LoopCompactedResults, // v0.10.2340
		LoopResearchModel:     c.LoopResearchModel,    // v0.10.2365
		LoopResearchTokens:    c.LoopResearchTokens,   // v0.10.2365
		// v0.10.2492 — modele gösterilen katalog / istem boyu
		LoopToolsOffered:    c.LoopToolsOffered,
		LoopToolsOfferedMin: c.LoopToolsOfferedMin,
		LoopCatalogBytes:    c.LoopCatalogBytes,
		LoopSystemBytes:     c.LoopSystemBytes,
	}
	if err := r.store.InsertAICall(ctx, row); err != nil {
		log.Printf("[ai-obs] insert call: %v", err)
	}
}

// ragCallRecorder — aiCallRecorder'ın embedding ikizi (v0.9.1126,
// Faz 1.4 / denetim D7). rag.CallRecord copilot'unkinin alt kümesi
// olduğu için eşleme de kısa: kullanıcı alanları ve içerik örnekleri
// BİLEREK boş kalır (doküman metni ai_calls'a kopyalanmaz).
type ragCallRecorder struct {
	store *chstore.Store
}

func (r ragCallRecorder) RecordCall(ctx context.Context, c rag.CallRecord) {
	row := chstore.AICall{
		CreatedAt:   c.CreatedAt.UnixNano(),
		Surface:     c.Surface,
		Provider:    c.Provider,
		Model:       c.Model,
		BaseURL:     c.BaseURL,
		DurationMs:  c.DurationMs,
		InputTokens: c.InputTokens,
		Status:      c.Status,
		ErrorMsg:    c.ErrorMsg,
		PromptChars: c.PromptChars,
	}
	if err := r.store.InsertAICall(ctx, row); err != nil {
		log.Printf("[ai-obs] insert embed call: %v", err)
	}
}

// tokenSourceAdapter — chstore.APIToken → auth.TokenInfo köprüsü
// (auth chstore'u import edemez; v0.8.444).
type tokenSourceAdapter struct{ store *chstore.Store }

func (a tokenSourceAdapter) ActiveHashes(ctx context.Context) (map[string]auth.TokenInfo, error) {
	m, err := a.store.ActiveAPITokenHashes(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]auth.TokenInfo, len(m))
	for h, t := range m {
		out[h] = auth.TokenInfo{ID: t.ID, Name: t.Name, Role: t.Role}
	}
	return out, nil
}

// rolloutClusterSource — Remote Cluster registry → rollout.ClusterRef
// (entity.ThanosSource.Clusters aynası; paket döngüsü olmasın diye burada).
type rolloutClusterSource struct{ svc *thanos.Service }

func (r rolloutClusterSource) Clusters() []rollout.ClusterRef {
	var out []rollout.ClusterRef
	for _, c := range r.svc.CurrentSettings().Clusters {
		if !c.Enabled {
			continue
		}
		out = append(out, rollout.ClusterRef{ID: c.EffectiveID(), Name: c.Name, SpanClusterValue: c.SpanClusterKey(), SpanClusterValues: c.SpanClusterKeys()})
	}
	return out
}

// rolloutKSMSource — Faz 5 (v0.10.212): rollout.KSMQueries → thanos.
// InstantSamples; örnekler rollout.JoinKSM saf birleştiricisine (owner +
// spec/ready kabul kapısı ve seri tavanı orada — audit §7).
type rolloutKSMSource struct{ svc *thanos.Service }

func (r rolloutKSMSource) FetchKSM(ctx context.Context, ref rollout.ClusterRef) (map[rollout.Key]map[string]rollout.KSMRev, error) {
	cfg, ok := r.svc.ClusterByID(ref.ID)
	if !ok {
		return nil, fmt.Errorf("cluster %s registry'de yok/kapalı", ref.ID)
	}
	sets := map[string][]rollout.KSMSample{}
	for name, q := range rollout.KSMQueries() {
		raw, err := r.svc.InstantSamples(ctx, cfg, q)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		conv := make([]rollout.KSMSample, len(raw))
		for i, s := range raw {
			conv[i] = rollout.KSMSample{Labels: s.Labels, Value: s.Value}
		}
		sets[name] = conv
	}
	return rollout.JoinKSM(ref.ID, sets)
}
