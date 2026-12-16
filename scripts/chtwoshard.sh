#!/usr/bin/env bash
# chtwoshard.sh — sorgu güvenilirliği FAZ 1: iki aşamalı span-metric ilk-N'in
# iki shard'lı ClickHouse kümesinde tek node ile AYNI sonucu verdiğini sınar
# (internal/chstore/spanmetric_topn_twoshard_test.go, build tag chsmoke+chtwoshard).
#
#   scripts/chtwoshard.sh        # kur, koş, HER ZAMAN kaldır
#
# Geçici docker compose projesi (-p qrtwoshard): tek node `single`, iki shard
# `s1`/`s2` (küme `qr2`, s1'de gömülü Keeper — ON CLUSTER DDL ve Replicated
# tablolar için). Portlar docker'ın seçtiği boş host portları (127.0.0.1).
# Çıkışta yalnız bu projenin konteyner/ağ/birimleri silinir; geliştirme
# yığınına ve ortak test kümesine dokunulmaz. CI'da koşmaz (üç konteyner);
# chstore okuma yolu dağıtık davranışı değiştirince elle koşulur.
set -euo pipefail
ROOT="$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"
cd "$ROOT"
command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1 || { echo "chtwoshard: koşmadı — docker yok"; exit 3; }
image="$(grep -oE 'clickhouse/clickhouse-server:[^[:space:]]+' .github/workflows/ci.yml | head -1)"
[ -n "$image" ] || { echo "chtwoshard: ci.yml'de clickhouse imajı bulunamadı"; exit 2; }

work="$(mktemp -d "${TMPDIR:-/tmp}/chtwoshard.XXXXXX")"
project=qrtwoshard
dc() { docker compose -p "$project" -f "$work/compose.yml" "$@"; }
cleanup() { dc down -v --remove-orphans >/dev/null 2>&1 || true; rm -rf "$work"; }
trap cleanup EXIT INT TERM

node_cfg() { # $1 = shard no, $2 = replica adı
  cat <<EOF
<clickhouse>
  <zookeeper><node><host>s1</host><port>9181</port></node></zookeeper>
  <remote_servers>
    <qr2>
      <shard><replica><host>s1</host><port>9000</port></replica></shard>
      <shard><replica><host>s2</host><port>9000</port></replica></shard>
    </qr2>
  </remote_servers>
  <macros><cluster>qr2</cluster><shard>$1</shard><replica>$2</replica></macros>
</clickhouse>
EOF
}
mkdir -p "$work/s1" "$work/s2"
node_cfg 01 s1 >"$work/s1/cluster.xml"
node_cfg 02 s2 >"$work/s2/cluster.xml"
cat >"$work/s1/keeper.xml" <<'EOF'
<clickhouse>
  <keeper_server>
    <tcp_port>9181</tcp_port>
    <server_id>1</server_id>
    <log_storage_path>/var/lib/clickhouse/coordination/log</log_storage_path>
    <snapshot_storage_path>/var/lib/clickhouse/coordination/snapshots</snapshot_storage_path>
    <raft_configuration><server><id>1</id><hostname>s1</hostname><port>9234</port></server></raft_configuration>
  </keeper_server>
</clickhouse>
EOF
cat >"$work/compose.yml" <<EOF
services:
  single:
    image: $image
    environment: { CLICKHOUSE_SKIP_USER_SETUP: "1" }
    ports: ["127.0.0.1::9000"]
  s1:
    image: $image
    hostname: s1
    environment: { CLICKHOUSE_SKIP_USER_SETUP: "1" }
    ports: ["127.0.0.1::9000"]
    volumes:
      - $work/s1/cluster.xml:/etc/clickhouse-server/config.d/cluster.xml:ro
      - $work/s1/keeper.xml:/etc/clickhouse-server/config.d/keeper.xml:ro
  s2:
    image: $image
    hostname: s2
    environment: { CLICKHOUSE_SKIP_USER_SETUP: "1" }
    volumes:
      - $work/s2/cluster.xml:/etc/clickhouse-server/config.d/cluster.xml:ro
EOF

dc up -d >/dev/null
for svc in single s1 s2; do
  ok=""
  for _ in $(seq 1 90); do
    if dc exec -T "$svc" clickhouse-client --query "SELECT 1" >/dev/null 2>&1; then ok=1; break; fi
    sleep 1
  done
  [ -n "$ok" ] || { echo "chtwoshard: $svc 90 sn içinde hazır olmadı"; dc logs "$svc" 2>&1 | tail -30; exit 1; }
done
# Keeper + küme görünürlüğü: iki shard da remote_servers'ta ve DDL kuyruğu çalışıyor.
dc exec -T s1 clickhouse-client --query "SELECT cluster, shard_num, host_name FROM system.clusters WHERE cluster = 'qr2' ORDER BY shard_num FORMAT TSV"
dc exec -T s1 clickhouse-client --query "CREATE TABLE IF NOT EXISTS default.qr_ddl_probe ON CLUSTER qr2 (x UInt8) ENGINE = Memory" >/dev/null
dc exec -T s1 clickhouse-client --query "DROP TABLE IF EXISTS default.qr_ddl_probe ON CLUSTER qr2 SYNC" >/dev/null

single_port="$(dc port single 9000 | sed 's/.*://')"
s1_port="$(dc port s1 9000 | sed 's/.*://')"
echo "chtwoshard: $image hazır (tek node :$single_port, küme qr2 s1 :$s1_port)"
CH_SINGLE_ADDR="127.0.0.1:$single_port" CH_SHARD_ADDR="127.0.0.1:$s1_port" CH_CLUSTER=qr2 \
  go test -count=1 -tags=chsmoke,chtwoshard ./internal/chstore/ -run 'TestTwoShard' -v
