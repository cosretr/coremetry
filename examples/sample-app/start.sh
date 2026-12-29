#!/bin/sh
# SAMPLE_AGENT=datadog verilirse aynı uygulama Coremetry yerine Datadog ajanına gönderir (README).
# Tek adres yeter: COREMETRY_URL. Trace'ler collector'a gidecekse OTEL_EXPORTER_OTLP_ENDPOINT ayrıca verilir;
# profil her zaman doğrudan Coremetry'ye gider (/ingest), collector bu biçimi taşımaz.
set -eu
APP_HOME="${APP_HOME:-/app}"

if [ "${SAMPLE_AGENT:-coremetry}" = datadog ]; then
  export DD_SERVICE="${DD_SERVICE:-coremetry-sample-app}"
  export DD_ENV="${DD_ENV:-sample}"
  export DD_PROFILING_ENABLED="${DD_PROFILING_ENABLED:-true}"
  # Datadog ajanı JDK'nın yerleşik HTTP sunucusunu izlemez; uçların metotları iz olur.
  export DD_TRACE_METHODS="${DD_TRACE_METHODS:-sample.Endpoints[orders,stock,report,transfer,sleep,fail]}"
  # shellcheck disable=SC2086
  exec java -javaagent:"$APP_HOME/dd-java-agent.jar" ${JAVA_OPTS:-} -cp "$APP_HOME/app.jar" sample.App
fi

: "${COREMETRY_URL:?COREMETRY_URL is required, for example http://coremetry:8088}"
COREMETRY_URL="${COREMETRY_URL%/}"

export OTEL_SERVICE_NAME="${OTEL_SERVICE_NAME:-coremetry-sample-app}"
export OTEL_EXPORTER_OTLP_ENDPOINT="${OTEL_EXPORTER_OTLP_ENDPOINT:-$COREMETRY_URL}"
export OTEL_EXPORTER_OTLP_PROTOCOL="${OTEL_EXPORTER_OTLP_PROTOCOL:-http/protobuf}"
export OTEL_METRICS_EXPORTER="${OTEL_METRICS_EXPORTER:-none}"
export OTEL_LOGS_EXPORTER="${OTEL_LOGS_EXPORTER:-none}"

# Servis adı trace'teki ile AYNI olmalı; pod etiketi span'in host.name'i ile eşleşir.
export PYROSCOPE_APPLICATION_NAME="$OTEL_SERVICE_NAME"
export PYROSCOPE_SERVER_ADDRESS="$COREMETRY_URL"
export PYROSCOPE_LABELS="${PYROSCOPE_LABELS:-pod=${HOSTNAME:-$(hostname)}}"
# itimer: perf_event izni istemez, kısıtlı OpenShift SCC'de çalışır.
export PYROSCOPE_PROFILER_EVENT="${PYROSCOPE_PROFILER_EVENT:-itimer}"
export PYROSCOPE_PROFILER_ALLOC="${PYROSCOPE_PROFILER_ALLOC:-512k}"
export PYROSCOPE_PROFILER_LOCK="${PYROSCOPE_PROFILER_LOCK:-10ms}"
export PYROSCOPE_UPLOAD_INTERVAL="${PYROSCOPE_UPLOAD_INTERVAL:-10s}"

# shellcheck disable=SC2086
exec java -javaagent:"$APP_HOME/opentelemetry-javaagent.jar" \
  -Dotel.javaagent.extensions="$APP_HOME/pyroscope-otel.jar" \
  ${JAVA_OPTS:-} -cp "$APP_HOME/app.jar" sample.App
