#!/usr/bin/env bash
# chsmoke.sh — v0.10.2576: GERÇEK ClickHouse'a karşı duman testleri (build
# tag chsmoke). Seçim TEK yerde, burada: CI (ci.yml) ve yerel kapı (gate.sh)
# aynı listeyi koşar. v0.10.2564 CI'da düştü çünkü bir chstore okuma yolu
# değişikliği TestEnrichProblemsSeesPipelineDeployEvents'i kırdı ve yerel
# kapı bu testleri hiç koşmuyordu.
#
#   scripts/chsmoke.sh run      # CH_SMOKE_ADDR'deki CH'ye karşı koş (CI)
#   scripts/chsmoke.sh local    # atılabilir docker CH aç, koş, HER ZAMAN kapat
#   scripts/chsmoke.sh changed  # çıkış 0 = taban etiketten beri ilgili yol değişti
#
# İmaj sürümü ci.yml'den okunur (prod paritesi; tek pin docker-compose.yml +
# chart + ci.yml). Kullanıcı yok: CLICKHOUSE_SKIP_USER_SETUP=1, parolasız
# `default` — yerel geliştirme CH'sine (ve onun parolasına) hiç dokunulmaz.
set -euo pipefail
ROOT="$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"
cd "$ROOT"

# CI'nın koştuğu seçim. -run deseni ad İÇİNDE arar (çapasız), ci.yml ile aynı.
run_tests() {
  go test -count=1 -tags=chsmoke ./internal/chstore/ -run 'TestCHSmokeReads|TestAttachReopenedProblemSkipsResolvedIncident|TestAttachMatchesActiveLongRunningIncident|TestEnrichProblemsSeesPipelineDeployEvents|TestJoinOpenIncidentNeverCreates|TestCHSmokePurgeTelemetry|TestCHSmokeOpampTables|TestCHSmokeOpampRows|TestCHSmokeOpampConfig|TestCHSmokeSpanMetricTopN|TestCHSmokeSpanMetricWindow|TestCHSmokeSpansCompare|TestCHSmokeSpansContribution|TestCHSmokeClusterRule|TestCHSmokeTraceAbsence|TestCHSmokeReplicaHealth|TestCHSmokeTraceOpPick|TestCHSmokeTraceErrorHistogramEnvScope|TestCHSmokeReadsServicesP50|TestCHSmokeServicesColumns|TestCHSmokeDatabasesRound1|TestCHSmokeExceptionTypeBreakdown|TestCHSmokeAppOOM|TestCHSmokeDBMissing|TestCHSmokeErrorMessageSearch|TestCHSmokeOutbound|TestCHSmokeDBSummary10s|TestCHSmokeOutboundSummary10s|TestCHSmokeDBStmtSummary10s|TestCHSmokeEndpoint|TestCHSmokeSecondTrend|TestCHSmokeServerLogs|TestCHSmokeK8sEvents|TestCHSmokeRetentionDrop|TestCHSmokeSpanProfiles|TestCHSmokeTraceSpan|TestCHSmokeTraceRule|TestCHSmokeStatusSubscriber' -v
  go test -count=1 -tags=chsmoke ./internal/anomaly/ -run 'TestRootCauseDeployEvidenceSurvivesAge|TestRolloutCausesReadsConfiguredSource|TestTraceOpDwellQueryOnCH' -v
  go test -count=1 -tags=chsmoke ./internal/api/ -run 'TestCHSmokeInbox|TestCHSmokeEndpoints' -v
  go test -count=1 -tags=chsmoke ./internal/logstore/ -run 'TestCountPatternsPrevWindowBoundaries' -v
}

# Duman testlerini etkileyebilen yollar: okuma/yazma kodu, şema, testlerin
# paketleri, CH sürücüsü (go.mod/go.sum), bu betik ve CI tanımı.
RELEVANT='^(internal/chstore/|internal/api/(inbox|exception_|endpoints_)|internal/anomaly/|internal/logstore/|internal/config/|migrations/|go\.mod$|go\.sum$|scripts/chsmoke\.sh$|\.github/workflows/ci\.yml$)'

case "${1:-}" in
  run)
    : "${CH_SMOKE_ADDR:?CH_SMOKE_ADDR gerekli (ör. localhost:19000)}"
    run_tests
    ;;
  changed)
    base="$(git describe --tags --abbrev=0 --match 'v[0-9]*' HEAD 2>/dev/null)" || exit 0 # taban yok → koş
    # Önce değişkene: `| grep -q` erken kapanınca pipefail SIGPIPE'ı hata sayar.
    files="$(git diff --name-only "$base"; git ls-files --others --exclude-standard)"
    echo "$base"
    grep -qE "$RELEVANT" <<<"$files"
    ;;
  local)
    command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1 || { echo "chsmoke: koşmadı — docker yok"; exit 3; }
    image="$(grep -oE 'clickhouse/clickhouse-server:[^[:space:]]+' .github/workflows/ci.yml | head -1)"
    [ -n "$image" ] || { echo "chsmoke: ci.yml'de clickhouse imajı bulunamadı"; exit 2; }
    name="chsmoke-$$-$RANDOM"
    trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT INT TERM
    # Boş host portu docker seçer (127.0.0.1::9000) — port yarışı yok.
    docker run -d --rm --name "$name" -e CLICKHOUSE_SKIP_USER_SETUP=1 -p 127.0.0.1::9000 "$image" >/dev/null
    port="$(docker port "$name" 9000/tcp | head -1 | sed 's/.*://')"
    ready=""
    for i in $(seq 1 60); do
      if docker exec "$name" clickhouse-client --query "SELECT 1" >/dev/null 2>&1; then ready=$i; break; fi
      sleep 1
    done
    [ -n "$ready" ] || { echo "chsmoke: ClickHouse 60 sn içinde hazır olmadı"; docker logs "$name" 2>&1 | tail -30; exit 1; }
    echo "chsmoke: $image hazır (${ready} sn, port $port)"
    CH_SMOKE_ADDR="127.0.0.1:$port" run_tests
    ;;
  *)
    echo "usage: scripts/chsmoke.sh run|local|changed" >&2; exit 2 ;;
esac
