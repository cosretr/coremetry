#!/usr/bin/env bash
# gate.sh — release kapı zinciri, token-tasarruflu çıktı (docs/claude/token-audit.md Faz 1 adım 1).
#
#   scripts/gate.sh fe   # tsc → eslint (yalnız error) → vitest → bundle:check
#   scripts/gate.sh go   # go build → go vet → cosre-contracts → go test (geri kalanı)
#   scripts/gate.sh all  # fe && go (ilk kırmızıda durur, && zinciri gibi)
#
# Çıktı: adım başına tek özet satırı; kırmızıda başarısız komut adı + hata
# satırları (en çok 40) + tam günlüğün yolu. Çıkış kodu = başarısız komutun
# GERÇEK kodu (filtre boru hattı değil, komut kendisi ölçülür; `|| echo` yok).
set -o pipefail
ROOT="$(git -C "$(dirname "$0")" rev-parse --show-toplevel)" || exit 2
LOGDIR="${TMPDIR:-/tmp}/coremetry-gate"
mkdir -p "$LOGDIR"
export NO_COLOR=1 FORCE_COLOR=0 CI=1

# step <ad> <filtre-fonksiyonu> <dizin> <komut...>
step() {
  local name="$1" filt="$2" dir="$3"; shift 3
  local log="$LOGDIR/$(echo "$name" | tr ' /:' '___').log"
  (cd "$dir" && "$@") >"$log" 2>&1
  local rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "FAIL $name (exit $rc)"
    "$filt" fail <"$log" | head -40
    echo "log: $log"
    return "$rc"
  fi
  "$filt" ok <"$log"
  return 0
}

f_plain() { if [ "$1" = fail ]; then grep -v '^\s*$'; else echo "ok $name"; fi; }
f_tsc()   { if [ "$1" = fail ]; then grep -E 'error TS|error' ; else echo "ok tsc"; fi; }
f_eslint(){ if [ "$1" = fail ]; then grep -E 'error|^/' | grep -vE '^\s*$'; else echo "ok eslint"; fi; }
f_vitest(){
  # passing satırlar (✓) ad içinde × taşıyabilir — onları ele.
  grep -E 'FAIL|✗|×|^[[:space:]]*(Test Files|Tests)[[:space:]]' | grep -v '✓'
}
f_bundle(){
  if [ "$1" = fail ]; then grep -E '^bundle-budget:|error|^\|' | tail -10
  else grep -E '^\|' | tail -1; fi
}
f_gotest(){
  local okc; okc=$(grep -c '^ok' "$log" 2>/dev/null)
  echo "$name: ${okc:-0} ok"
  if [ "$1" = fail ]; then grep -E '^(--- )?FAIL|^\s+\S+_test\.go:[0-9]+:|^panic:|\[build failed\]'; fi
}

fe() {
  local d="$ROOT/frontend"
  step tsc     f_tsc    "$d" npx tsc --noEmit &&
  step eslint  f_eslint "$d" npx eslint src --quiet &&
  step vitest  f_vitest "$d" env TZ=UTC npx vitest run &&
  step bundle  f_bundle "$d" npm run bundle:check
}
gocheck() {
  step "go build" f_plain  "$ROOT" go build ./... &&
  step "go vet"   f_plain  "$ROOT" go vet ./... &&
  # v0.10.2108 — adlı modelsiz CoSRE sözleşme alt kümesi, sonra GERİ KALANI
  # (check + rest = go test ./..., çift koşu yok; scripts/cosre-contracts.sh).
  step "cosre-contracts" f_gotest "$ROOT" scripts/cosre-contracts.sh check &&
  step "go test"  f_gotest "$ROOT" scripts/cosre-contracts.sh rest &&
  chsmoke
}
# v0.10.2576 — CI'nın chsmoke seçimi (scripts/chsmoke.sh) atılabilir docker
# CH'ye karşı. Yalnız taban etiketten beri ilgili yol değiştiyse koşar
# (chstore/anomaly/logstore/config, migrations, go.mod, betik, ci.yml);
# CHSMOKE=always zorlar, CHSMOKE=never atlar. Atlama ve docker yokluğu her
# zaman AÇIK satırla yazılır — sessiz geçiş yok.
chsmoke() {
  local base
  if [ "${CHSMOKE:-}" = never ]; then echo "chsmoke: koşmadı — CHSMOKE=never"; return 0; fi
  if [ "${CHSMOKE:-}" != always ]; then
    if ! base="$("$ROOT/scripts/chsmoke.sh" changed)"; then
      echo "chsmoke: atlandı — $base etiketinden beri ilgili yol değişmedi (CHSMOKE=always zorlar)"; return 0
    fi
  fi
  if ! docker info >/dev/null 2>&1; then echo "chsmoke: koşmadı — docker yok"; return 0; fi
  step chsmoke f_gotest "$ROOT" "$ROOT/scripts/chsmoke.sh" local
}

case "${1:-all}" in
  fe)  fe ;;
  go)  gocheck ;;
  all) fe && gocheck ;;
  *)   echo "usage: scripts/gate.sh [fe|go|all]" >&2; exit 2 ;;
esac
