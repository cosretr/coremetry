# coremetry-sample-app: trace ve profil gönderen küçük Java servisi. Ayrıntı: README.md
# Çalışırken internete çıkmaz; iki ajan da imajın içindedir.
FROM eclipse-temurin:21-jdk AS build
WORKDIR /src
COPY src ./src
RUN javac --release 21 -g -d out src/sample/*.java && jar --create --file app.jar -C out .

FROM eclipse-temurin:21-jre
WORKDIR /app
ADD --checksum=sha256:da44154cea128257779c8a782b9651fd7c0c6aa177cd3810f9a867ac8509555d --chmod=0644 \
  https://github.com/open-telemetry/opentelemetry-java-instrumentation/releases/download/v2.34.0/opentelemetry-javaagent.jar opentelemetry-javaagent.jar
ADD --checksum=sha256:b2b4775811bcbabfbf4d5f65f896514d3e178825589998c6f9b574600c9eb612 --chmod=0644 \
  https://github.com/grafana/otel-profiling-java/releases/download/v2.2.0/pyroscope-otel-javaagent-extension.jar pyroscope-otel.jar
COPY --from=build /src/app.jar app.jar
COPY --chmod=0755 start.sh start.sh
# OpenShift rastgele bir kullanıcı kimliği verir; uygulama /tmp dışında bir yere yazmaz.
USER 1001
EXPOSE 8080
ENTRYPOINT ["/app/start.sh"]
