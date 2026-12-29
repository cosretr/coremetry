# Kubernetes'te uygulamayı kod değiştirmeden izlemek

Coremetry kendi enjeksiyonunu yazmaz ve cluster'a yazma yetkisi istemez. Açık kaynak OpenTelemetry Operator, pod
şablonundaki tek işaretle Java, .NET, Node.js ve Python izlemesi ekler. Hazır metin: Clusters → Kapsama haritası, iz
göndermeyen satırda **Nasıl izlenir**. Panel komutu üretir, siz çalıştırırsınız.

"Doğrulandı" resmi belgeden ya da operatörün kaynak kodundan okunduğu anlamına gelir (2026-12-29, operatör 0.165.0
dönemi). Hiçbir adım bu depoda gerçek bir cluster'da denenmedi.

## Kurulum sırası

1. OpenTelemetry Operator'ı kurun (sürüm dosyası, Helm ya da OperatorHub). Çoğu kurulumda önce cert-manager gerekir;
   Helm paketi kendi imzaladığı sertifikayı da üretebilir. Doğrulandı.
2. `kubectl create namespace opentelemetry`
3. Paneldeki `Instrumentation` kaynağını Collector adresini doldurarak uygulayın. Kaynak uygulama pod'larından **önce**
   hazır olmalı; yoksa pod izlenmeden açılır. Doğrulandı.
4. Paneldeki komutu tek bir test iş yükünde çalıştırın. **Uygulama yeniden başlar.** CronJob'da bir sonraki çalışma beklenir.
5. Panelde **Yeniden denetle**'ye basın. İlk izin panele yansıması birkaç dakika sürebilir. Liste önbellekten okunur,
   orada görünmesi 10 dakikayı aşabilir.

**Önce denetleyin:** uygulama zaten OpenTelemetry ile izleniyorsa komutu çalıştırmayın, ikinci bir izleme eklenir. Haritadaki
"iz yok", bu iş yüküne *bağlanan* iz olmadığı anlamına gelir; span'lerde `k8s.pod.name`, `k8s.namespace.name` ya da
`k8s.cluster.name` eksik veya farklıysa iz gönderen uygulama da böyle görünür. Metrik sütununda ✓ varsa olasılık yüksektir.

İzleme gelmezse: `kubectl get events -n <namespace>` çıktısında `opentelemetry-auto-instrumentation` ile başlayan init
container'ı, `kubectl describe otelinst -n opentelemetry` ile kaynağı denetleyin.

## Bilinmesi gerekenler

| Konu | Durum |
|---|---|
| İşaret `spec.template.metadata.annotations` altında olmalı; iş yükünün kendi `metadata`'sında çalışmaz | Doğrulandı |
| `namespace/ad` değeri başka namespace'teki kaynağı gösterir; `"true"` yalnız pod'un namespace'ine bakar ve orada birden çok kaynak varsa eklemez | Doğrulandı |
| Node.js 4317 (gRPC), Java, .NET ve Python 4318 (HTTP) kullanır | Doğrulandı |
| Operatör `k8s.cluster.name` yazmaz. Kaynaktaki değer, Settings → Remote clusters kaydının span cluster değeriyle aynı olmalı; panel bu değeri doldurur | Doğrulandı |
| Operatör DeploymentConfig'i tanımaz, servis adı pod adına düşer. Panel bu yüzden `resource.opentelemetry.io/service.name` işaretini de ekler | Doğrulandı (kaynak kod) |
| Örnek kaynak `OTEL_LOGS_EXPORTER=none` içerir: loglar başka yoldan toplanıyorsa iki kez gelmesin. Log da isteniyorsa silin | Varsayılanın `otlp` olduğu doğrulandı |
| Collector `https://` ile yazılır ve sertifikası iç bir CA'dan gelirse `spec.exporter.tls` (`configMapName`, `ca_file`) gerekir; ConfigMap her uygulamanın namespace'inde olmalı | Alan adları doğrulandı (kaynak kod), cluster'da denenmedi |
| Birden çok container'da yalnız ilki izlenir; `instrumentation.opentelemetry.io/container-names` ile değişir | Doğrulandı |
| Uygulama zaten `JAVA_TOOL_OPTIONS`, `NODE_OPTIONS` ya da `DOTNET_STARTUP_HOOKS` kullanıyorsa ekleme atlanabilir | Koşulları doğrulanmadı |
| Kapsama haritası Job ve CronJob satırlarını göstermez | Coremetry'nin bugünkü davranışı |

## OpenShift

- Init container kendi güvenlik ayarını istemez: `initContainerSecurityContext` boşsa uygulamanın ilk container'ının
  ayarını alır. Doğrulandı (kaynak kod). Java, .NET, Node.js ve Python'un bu yüzden `restricted-v2` altında ek SCC
  istemeyeceği beklenir; **doğrulanmadı**, önce test namespace'inde deneyin.
- Go izlemesi ayrıcalıklı container ve özel SCC ister. Panel Go önermez.
- DeploymentConfig'te yapılandırma değişikliği tetikleyicisi yoksa: `oc rollout latest dc/<ad> -n <namespace>`.

## Kapalı ağ: imaj listesi

Etiketler operatörün kurduğunuz sürümünün `versions.txt` dosyasından alınır; aşağıdakiler 2026-12-29'da ana daldaki değerlerdir.

| İmaj | Etiket | Durum |
|---|---|---|
| `ghcr.io/open-telemetry/opentelemetry-operator/autoinstrumentation-java` | 2.34.0 | Sürüm doğrulandı, imaj yolu doğrulanmadı |
| `ghcr.io/open-telemetry/opentelemetry-operator/autoinstrumentation-nodejs` | 0.83.1-2 | Sürüm doğrulandı, imaj yolu doğrulanmadı |
| `ghcr.io/open-telemetry/opentelemetry-operator/autoinstrumentation-python` | 0.66b3 | Yol doğrulandı; belgedeki örnek 0.67b1-1 yazıyor, sürümünüze bakın |
| `ghcr.io/open-telemetry/opentelemetry-operator/autoinstrumentation-dotnet` | 1.20.0 | Yol doğrulandı; belgedeki örnek 1.20.0-1 yazıyor, sürümünüze bakın |
| Operatörün kendi imajı ve cert-manager imajları | kurulum dosyanızdaki | Doğrulanmadı; kurulum dosyasından çıkarın |

İç kayıt deposuna alınan imaj, kaynakta dil başına yazılır:

```yaml
spec:
  java:
    image: registry.example.internal/otel/autoinstrumentation-java:2.34.0
```

İmajı uygulama pod'u çeker; kayıt deposu kimlik istiyorsa çekme yetkisi uygulamanın namespace'inde de olmalı.

## Geri alma

Paneldeki geri alma komutu işaretleri siler ve uygulamayı bir kez daha yeniden başlatır. Kaynak ve operatör yerinde kalabilir.

## Kaynaklar

- <https://opentelemetry.io/docs/platforms/kubernetes/operator/automatic/>
- <https://github.com/open-telemetry/opentelemetry-operator> (`internal/instrumentation/`, `apis/v1alpha1/instrumentation_types.go`, `versions.txt`)
