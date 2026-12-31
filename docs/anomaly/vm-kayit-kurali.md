# VictoriaMetrics kayıt kuralı (karar 7)

Kural dosyası: [vm-kayit-kurali.yaml](vm-kayit-kurali.yaml). Servis × rota başına dakikada dört değer yazar: istek, hata, p50, p90.

**Bu sürümde motor bu serileri okumaz.** Kural kurulmasa da motor aynen çalışır; kurulursa bugün yalnız geçmiş birikir. Motorun rota taramasını bu serilerden okuması ayrı bir iştir ve ancak o zaman VM yükü azalır. Acelesi yoktur.

## Kurmadan önce
1. **Metrik adı.** Dosya Prometheus yazımını kullanır (`http_server_request_duration_seconds`). Kurulumda ad noktalıysa ya da eski aileyse (`http_server_duration_milliseconds`, etiket `http_status_code`) dört ifadede de değiştir. Eski aile zaten milisaniyedir: baştaki `1000 *` silinir.
2. **Seri sayısı.** Her kuralın yazacağı seri, aşağıdaki sayı kadardır (hata kuralı daha az):
   `count(count by (service_name, http_route) (increase(http_server_request_duration_seconds_count{http_route!=""}[5m])))`
   Tahmin dört kural için toplam 52 bin seri; prod'da ölçülmedi. Sayı 20.000'i geçiyorsa `limit` yükseltilmeden önce rotasında kimlik taşıyan servis aranır.
3. **Süre.** p90 ifadesi VM arayüzünde bir kez elle koşulur. 10 saniyeyi geçiyorsa kural kurulmaz.

## Kurulum
- Sözdizimi: `vmalert -dryRun -rule=vm-kayit-kurali.yaml`
- Tek başına vmalert: `-rule`, `-datasource.url` (okuma) ve `-remoteWrite.url` (yazma) verilir.
- VictoriaMetrics Operator: `groups` altı aynen bir `VMRule` nesnesinin `spec.groups` alanına konur.

## Sınama
- 5 dakika sonra `count(coremetry:route_requests:increase1m)` 2. adımdaki sayıya yakın olmalı.
- vmalert'in `/api/v1/rules` yanıtında dört kuralın `lastError` alanı boş olmalı.

## Geri alma
Kural kaldırılır; yazılmış seriler saklama süresi dolunca kendiliğinden düşer. Coremetry'de hiçbir şey değişmez.
