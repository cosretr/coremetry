# coremetry-sample-app

Trace ve profil gönderen küçük Java servisi. Profiling sayfasını ve bir span'den onun profiline geçişi
denemek içindir. Kendi kendine istek üretir, çalışırken internete çıkmaz.

## Kurulum

1. İmajı kendi kayıt sunucunuza alın.
2. `openshift.yaml` içinde `image` ve `COREMETRY_URL` değerlerini değiştirin.
3. `oc apply -n <namespace> -f openshift.yaml`

Profil 10 saniyede bir gönderilir; ilk veri bir dakika içinde görünür.

| Değişken | Varsayılan | Ne yapar |
|---|---|---|
| `COREMETRY_URL` | zorunlu | Profilin gittiği adres (`/ingest`). Collector bu biçimi taşımaz, doğrudan Coremetry olmalı |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `COREMETRY_URL` | Trace'ler collector'dan geçecekse onun OTLP/HTTP adresi |
| `OTEL_SERVICE_NAME` | `coremetry-sample-app` | Trace'te ve profilde aynı ad kullanılır |
| `SAMPLE_RPS` | `3` | Saniyedeki istek; `0` kapatır |
| `SAMPLE_BACKEND_URL` | kendisi | `/orders`'ın çağırdığı adres; ikinci bir kopya verilirse trace iki servisli olur |

## Ne görmelisiniz

| İstek | Beklenen |
|---|---|
| `GET /orders` | CPU: `PriceCalculator.digest`; altında `/stock` çağrısı |
| `GET /stock` | CPU: `StockCounter.isPrime` |
| `GET /report` | alloc: `ReportBuilder.build` |
| `GET /transfer` | lock: `Ledger.post`; istekler birbirini bekler |
| `GET /wait` | 400 ms sürer ama CPU harcamaz; profil çoğunlukla boştur |
| `GET /fail` | HTTP 500 ve `IllegalStateException`. Bilerek hata verir; her 10 istekten biri budur |

- **Profiling:** `coremetry-sample-app` servisini seçin; `cpu`, `alloc` ve `lock` profilleri listelenir.
- **Trace → profil:** Traces'te bir `GET /orders` açın ve ilk span'i seçin. "Top methods" yalnız o isteğin
  metotlarını gösterir. 10 ms'de bir örnek alındığı için daha kısa span'lerin kendi örneği olmayabilir.

## Çalışmıyorsa

Pod logunda `Error uploading snapshot` varsa `COREMETRY_URL`'ye, `Failed to export spans` varsa trace adresine
ulaşılamıyordur. Collector örnekleme yapıyorsa bazı trace'ler saklanmaz; o isteklerin profili yine gelir.

## Aynı veriyi Datadog'a göndermek

Karşılaştırma için: Datadog'un ajanı ve bu uygulama kendi bilgisayarınızda birlikte çalışır. Docker gerekir.
Datadog profili yalnız kendi Java ajanından aldığı için uygulama bu kipte OpenTelemetry yerine onu kullanır.

```sh
cd examples/sample-app
read -s "DD_API_KEY?Datadog API key: " && export DD_API_KEY   # bash'te: read -s -p "Datadog API key: " DD_API_KEY
docker compose -f datadog.compose.yaml up --build
```

Bölgeniz `datadoghq.com` değilse `DD_SITE` de verin. Birkaç dakika sonra Datadog'da APM > Services altında
`coremetry-sample-app` görünür. Datadog ajanı JDK'nın yerleşik HTTP sunucusunu izlemediği için iz adları
`Endpoints.orders` biçimindedir ve `/stock` ayrı bir iz olarak gelir. Bir trace açınca Profiles
sekmesi o isteğin metotlarını gösterir. Durdurmak için `Ctrl+C`, sonra `docker compose -f datadog.compose.yaml down`.
