# WITH_CLICKHOUSE_CLIENT — GLOBAL build arg (declared before any FROM so it can
# select the final stage). 0 (default) = lean image; the built-in
# `coremetry ch "<SQL>"` subcommand covers in-pod ClickHouse debugging without
# bloat. 1 = ALSO bundle the real ~460 MB clickhouse-client:
#   docker build --build-arg WITH_CLICKHOUSE_CLIENT=1 -t coremetry:debug .
ARG WITH_CLICKHOUSE_CLIENT=0

# ── Stage 1: build Vite static SPA ────────────────────────────────────────────
FROM node:22-alpine AS frontend-builder
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json* ./
RUN npm ci || npm install
COPY frontend/ ./
# VITE_APP_VERSION is read by import.meta.env in lib/otel.ts +
# any "Coremetry vX" footer / login-page chrome. Same value
# the Go binary stamps so server + UI agree on the version.
# Falls back to "dev" when invoked outside a tagged context.
ARG VITE_APP_VERSION=dev
ENV VITE_APP_VERSION=${VITE_APP_VERSION}
# Vite outputs to dist/ (not Next.js's out/). Stage 2 embeds it
# via //go:embed all:frontend/dist into the Go binary.
# v0.10.2630 — `tsc --noEmit && vite build` needs more than Node's default
# old-space limit (~2 GB when the build VM has under 16 GB): the local
# `make image` died with "JavaScript heap out of memory" at 2.0 GB while the
# 16 GB CI runner passed. The limit is set for this build step only.
RUN NODE_OPTIONS=--max-old-space-size=4096 npm run build

# ── Stage 2: build Go binaries (with embedded frontend/dist) ──────────────────
FROM golang:1.26-alpine AS go-builder
# VERSION is the release tag stamped into the binary via -ldflags.
# `docker compose build --build-arg VERSION=$(git describe --tags)`
# during release; falls back to "dev" for local builds without a
# tag context. Surfaced on the login page so operators can match a
# running instance to a release without shelling in.
ARG VERSION=dev
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/frontend/dist /app/frontend/dist
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X main.Version=${VERSION}" -o coremetry . && \
    CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o demo ./cmd/demo

# ── Windows ajanı (Settings → Agents → Sunucu ekle) ───────────────────────────
# v0.10.2719 — kurulum paketini Coremetry kendisi dağıtır; sunucunun ya da
# Coremetry'nin internete çıkması gerekmez. Bayraklar release.yml agent-windows
# ile aynıdır (TestImageBuildsPublishedAgent), sürüm imajın VERSION'ıdır.
FROM golang:1.26-alpine AS agent-builder
WORKDIR /src/hostagent
COPY hostagent/go.mod hostagent/go.sum ./
RUN go mod download
# Exe'ye gömülen OpenTelemetry .NET paketi ve Java agent'ı (sabit sürüm +
# sha256) GitHub'dan ve Maven Central'dan iner. İnternetsiz derlemede dosyaları
# önceden hostagent/internal/dotnetauto/ ve hostagent/internal/javaauto/ altına
# koyun: özeti doğruysa indirme yapılmaz.
COPY hostagent/scripts/fetch-dotnet-auto.sh hostagent/scripts/fetch-java-auto.sh scripts/
COPY hostagent/internal/dotnetauto/ internal/dotnetauto/
COPY hostagent/internal/javaauto/ internal/javaauto/
RUN { ls internal/dotnetauto/*.zip internal/javaauto/*.jar >/dev/null 2>&1 || apk add --no-cache curl; } && \
    sh scripts/fetch-dotnet-auto.sh && sh scripts/fetch-java-auto.sh
COPY hostagent/ ./
ENV CGO_ENABLED=0 GOOS=windows GOARCH=amd64
# Sürümden bağımsız derleme ayrı katmandadır: yalnız VERSION değişince
# sonraki adım derlemez, bağlar.
RUN go build -trimpath -tags dotnetauto,javaauto ./internal/app
ARG VERSION=dev
RUN go build -trimpath -tags dotnetauto,javaauto \
      -ldflags "-s -w -X github.com/cilcenk/coremetry/hostagent/internal/app.Version=${VERSION}" \
      -o /out/coremetry-agent.exe ./cmd/coremetry-agent && \
    GOOS= GOARCH= go run ./cmd/agentzip /out/coremetry-agent.exe /out/coremetry-agent.zip

# ── Optional source of the real clickhouse-client (only built when selected) ──
# BuildKit builds a stage only if the chosen target depends on it, so this and
# runtime-1 below are skipped entirely for the default WITH_CLICKHOUSE_CLIENT=0.
FROM clickhouse/clickhouse-server:24.8-alpine AS chclient

# ── Stage 3: minimal runtime base ─────────────────────────────────────────────
FROM alpine:3.20 AS runtime-base
# v0.9.1116 (operatör isteği) — konteyner locale'i VARSAYILAN UTF-8.
# Go'nun stdout baytları zaten UTF-8 (v0.9.1115'te doğrulandı: c4 b1);
# bu env, logları okuyan/aktaran araçların (konsol görüntüleyici, log
# pipeline'ı) locale'siz konteynerde Latin-1 varsayımına düşüp Türkçe
# karakterleri mojibake'e çevirmesini keser. Deployment'a env geçmek
# gerekmez — imaj varsayılanı.
ENV LANG=C.UTF-8 LC_ALL=C.UTF-8
# v0.10.746 (operatör isteği) — MODELE giden damgaların varsayılan saat
# dilimi: tarayıcı dilim göndermeyen yollar (arka plan exception/problem
# açıklayıcıları, eski istemci) UTC yerine bunu kullanır. Yalnız
# internal/tzdefault okur; TZ/time.Local'a dokunmaz (CH bind arg'ları ve
# loglar UTC kalır). Chart ya da ortam env'i ezer.
ENV COREMETRY_TZ=Europe/Istanbul
# v0.10.779 (operatör kararı 2026-09-17) — Distributed INSERT'ler imajda
# varsayılan SENKRON: satırlar shard'lara sorgu içinde gider, yerel spool'a
# yazılmaz (insert_distributed_sync=1, insert_distributed_timeout=60).
# Gerekçe: prod'da spool göndericisi asılı kaldı, 514K dosya aranamaz oldu.
# Bedel: hedef shard yanıt vermezse INSERT hata verir (write_failed), spool'a
# düşmez. Eski davranış için chart/ortam env'i 0 yapar. Tek düğümde etkisiz.
ENV COREMETRY_CH_INSERT_DISTRIBUTED_SYNC=1
# v0.10.790 (operatör 2026-09-19) — replika-duyarlı okuma/yazma varsayılanları;
# deployment bu ayarları taşımayabilir, imaj taşır. Gecikmesi 60 sn'yi aşan
# replika Distributed SELECT'ten düşer (tümü geçmişse bayat olan kullanılır);
# yeniden denenen aynı blok MV'lerde de tekilleştirilir (MV sayımı ham'ı
# aşmasın). insert_quorum BİLEREK yok: erişilebilirlik bedeli, opt-in
# (COREMETRY_CH_INSERT_QUORUM). Tek düğümde etkisiz.
ENV COREMETRY_CH_READ_MAX_REPLICA_DELAY=60
ENV COREMETRY_CH_MV_DEDUP_BLOCKS=1
# v0.10.822 (operatör 2026-09-19) — okuma tarafı replika SEÇİMİ. İMAJDA
# VARSAYILAN YOK, bilerek: bu iki anahtar ClickHouse varsayılanını değiştirir
# ve ıraksamış replikaları GİZLER, veriyi DÜZELTMEZ.
#   COREMETRY_CH_READ_LOAD_BALANCING=in_order|first_or_random|random|
#       nearest_hostname|round_robin  (boş = CH varsayılanı random)
#   COREMETRY_CH_READ_PREFER_LOCALHOST=0|1  (boş = CH varsayılanı 1)
# Belirti: aynı sorgu her yenilemede farklı sayı — load_balancing=random her
# Distributed SELECT'te shard başına başka replika seçiyor ve replikalar
# ıraksamış. Test kümesi önerisi: in_order + 0 — İKİSİ BİRLİKTE.
# prefer_localhost_replica VARSAYILAN 1'dir ve koordinatörün kendi
# barındırdığı shard'da load_balancing'e hiç bakılmadan yerel plan seçilir;
# okuma havuzu RoundRobin olduğu için koordinatör her sorguda değişir ve sayı
# yalnız in_order ile de zıplamaya devam eder. Ayarlar YALNIZ ana bağlantı +
# okuma havuzuna uygulanır, ingest havuzuna DEĞİL (aynı ayarlar Distributed
# INSERT'te de replika seçer; yazma dağılımı bozulmasın).
# Bu yalnız okumayı deterministik yapar; ayrışmanın kendisi Admin →
# ClickHouse → "Replika tutarlılığı" ile ölçülür, "Replika onarımı"
# sihirbazıyla giderilir. Tek düğümde etkisiz.
# Re-declare VERSION inside this stage — Docker ARGs are
# scoped per-stage, so the value passed into stage 2 isn't
# visible here without this line.
ARG VERSION=dev
RUN apk add --no-cache ca-certificates tzdata && \
    # Group 0 ownership + g+rwX so OpenShift's random-UID rootless model
    # can read these files: every assigned UID is in the root group,
    # so making the install dir group-readable removes the "permission
    # denied" pitfall without granting world access.
    addgroup -S -g 65532 nonroot 2>/dev/null || true && \
    adduser  -S -u 65532 -G nonroot -h /app nonroot 2>/dev/null || true
WORKDIR /app
COPY --from=go-builder /app/coremetry /app/demo ./
COPY config.yaml .
# Stamp VERSION into a runtime file too. main.go's init reads
# /app/VERSION as a fallback when the linker-injection didn't
# fire — covers the operator who forgot --build-arg in their
# remote pipeline. Defaults to "dev" so the file always exists.
RUN echo "${VERSION:-dev}" > /app/VERSION
RUN chown -R nonroot:0 /app && chmod -R g+rX /app
# chown'dan SONRA: önce kopyalansaydı arşiv iki katmanda yer tutardı. Dosya 0644,
# klasör 0755; OpenShift'in rastgele UID'si okur, yazan yoktur.
COPY --from=agent-builder /out/coremetry-agent.zip ./agent/coremetry-agent.zip

# Variant 0 (default): lean — built-in `coremetry ch` only.
FROM runtime-base AS runtime-0

# Variant 1: also bundle the real clickhouse-client (~460 MB). The alpine
# clickhouse binary is musl-linked, so it runs on alpine:3.20; 755 keeps it
# executable by OpenShift's random UID. `clickhouse client …` or the symlink.
FROM runtime-base AS runtime-1
COPY --from=chclient /usr/bin/clickhouse /usr/local/bin/clickhouse
RUN ln -sf /usr/local/bin/clickhouse /usr/local/bin/clickhouse-client

# ── Final: pick the variant by the global build arg ───────────────────────────
FROM runtime-${WITH_CLICKHOUSE_CLIENT} AS final
USER 65532
EXPOSE 4317 8088
ENTRYPOINT ["./coremetry"]
