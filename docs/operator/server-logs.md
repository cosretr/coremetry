# Sunucu loglarını Coremetry'de ayrı tabloda tutmak

Coremetry Windows ajanının gönderdiği loglar (olay günlükleri ve sunucudaki uygulamaların ajana verdiği loglar) istenirse ClickHouse'ta
ayrı bir tabloya (`server_logs`) yazılır ve sunucu sayfasında oradan okunur. **Varsayılan kapalıdır.** Kayıtlar 14 gün saklanır.

Loglar sayfası (`/logs`) bu özellikle değişmez: ana log deposunu okumaya devam eder. Aşağıdaki adlar ve adresler örnektir.

## Adımlar (sırayla)

Sıra önemlidir: anahtar ajanlardan önce açılırsa ilk kayıtlar da doğru tabloya düşer. Eski kayıtlar sonradan taşınmaz.

### 1. Coremetry'yi güncelleyin

Tablo açılışta kendiliğinden kurulur ve boş durur. İki kurulumda elle iş vardır:

- `COREMETRY_CH_CLUSTER_NAME` **boş** ve `spans` dışarıdan kurulmuş bir Distributed tabloysa: tabloyu `migrations/0018_server_logs.sql` ile
  siz kurarsınız. Saklama süresi de aynı dosyadaki `ALTER` ile elle verilir.
- `COREMETRY_CH_MAX_OPEN_CONNS` elle yazılmışsa: bu özellik iki bağlantı daha ister. Açılış günlüğünde `ch.max_open_conns` uyarısı varsa değeri
  büyütün.

### 2. Merkezi Collector'dan Coremetry'ye yalnız sunucu loglarını yollayın

Ajan logları önce merkezi Collector'a gelir; oradan Coremetry'ye yollanmıyorsa tabloya hiçbir şey düşmez.

> **Dikkat:** Coremetry çıkışını mevcut log hattına eklemeyin. O hattan geçen **bütün** loglar Coremetry'nin ClickHouse'una yazılır.
> Aşağıdaki gibi ayrı bir hat açın; süzgeç yalnız ajanın kayıtlarını geçirir.

```yaml
processors:
  # Koşula UYAN kayıt atılır: ajanın işaretini taşımayan her şey.
  filter/serverlogs:
    error_mode: ignore
    logs:
      log_record:
        - 'resource.attributes["coremetry.agent.kind"] != "windows-agent"'

exporters:
  # Trace'ler için Coremetry çıkışınız zaten varsa onu kullanın, yenisini açmayın.
  otlp/coremetry:
    endpoint: <coremetry-otlp-adresi>:4317
    tls:
      insecure: true            # TLS'li adreste: ca_file: <kurum-ca-dosyası>
    sending_queue:
      enabled: true             # açık kalsın: Coremetry yavaşlarsa öbür çıkışlar beklemez

service:
  pipelines:
    # Mevcut log hattınız olduğu gibi kalır.
    logs/serverlogs:
      receivers: [otlp]
      processors: [memory_limiter, filter/serverlogs, batch]
      exporters: [otlp/coremetry]
```

`filter` işlemcisi `otelcol-contrib` dağıtımındadır. `receivers`, `memory_limiter` ve `batch` adlarını kendi dosyanızdakilerle eşleyin.

### 3. Coremetry'de anahtarı açın

Settings → Agents → **Sunucu logları** → "Sunucu loglarını ayrı tabloda tut" (yalnız yönetici; denetim kaydına yazılır). Bütün podlar en geç
30 saniyede uygular. Tablo bütün ClickHouse sunucularında yoksa anahtar açılmaz ve hiçbir şey değişmez.

Ana log deponuz **ClickHouse** ise (Elasticsearch değilse): bu andan sonra sunucu logları Loglar sayfasında, trace'in Loglar sekmesinde ve log
desenlerinde görünmez. Ana depo Elasticsearch ise bu yüzeyler etkilenmez.

### 4. Birkaç sunucuda ajan loglarını açın

Ajan logları kendiliğinden göndermez. Önce ajanı bu özelliği getiren sürüme güncelleyin, sonra ayar dosyasına yazıp servisi yeniden başlatın:

```yaml
receivers:
  logs: on
```

İlk turda beş sunucu yeterlidir.

### 5. Geldiğini doğrulayın

- Sunucu sayfası → "Olay günlüğündeki hatalar" → **Göster**. Bölüm yalnız hata olaylarını listeler; sunucuda hata yoksa boş olması doğaldır.
- Settings → Agents → Sunucu logları kartı "loglar geliyor" der. Kart yalnız cevap veren podu sayar; alım ayrı podlardaysa kart bunu yazar,
  sayıyı ClickHouse'tan okuyun:

```sql
SELECT host_name, count() AS kayit, max(time) AS son
FROM server_logs
WHERE time >= now() - INTERVAL 1 HOUR
GROUP BY host_name ORDER BY kayit DESC LIMIT 20
SETTINGS max_execution_time = 10;
```

### 6. Yeri ölçün, sonra yaygınlaştırın

Bir gün bekleyip her ClickHouse sunucusunda çalıştırın:

```sql
SELECT partition, sum(rows) AS kayit, formatReadableSize(sum(bytes_on_disk)) AS disk
FROM system.parts
WHERE active AND table IN ('server_logs', 'server_logs_local')
GROUP BY partition ORDER BY partition;
```

Günlük disk × 14 gün × (toplam sunucu / ölçülen sunucu) kabaca gereken yerdir. Saklama süresi Settings → Data retention → **Server logs**
satırından değişir.

## Log gelmiyorsa

| Belirti | Bakılacak yer |
|---|---|
| Sunucu sayfası "bu sunucudan henüz kayıt yok" diyor | Ajan ayarında `logs: on` var mı, servis yeniden başladı mı, ajan bu özelliği getiren sürümde mi |
| Sunucu sayfası "… öncesindeki olaylar bu listede eksik olabilir" diyor | Arıza değil: tablo o andan öncesini bütün taşımıyor (yeni açıldı, saklama süresi doldu, ajan yeni güncellendi ya da ClickHouse sunucularından birine ulaşılamadı). Eskisi için "Loglar'da aç" |
| Ajan gönderiyor, tablo boş | Merkezi Collector'da `logs/serverlogs` hattı var mı, Coremetry adresine ulaşıyor mu |
| Loglar geliyor ama ana log deposuna yazılıyor | Ajan eski (kayıtta `coremetry.agent.kind` yok) ya da anahtar kapalı |
| Kart "zamanı … bir günden fazla ileride" diyor | O sunucuların saati yanlış; kayıtlar kaybolmaz, öbür logların yanına yazılır |
| Kart "kuyruk doluydu" diyor | Karttaki Ayrıntı en çok log yollayan sunucuları gösterir. Trace ve ölçüm alımı bundan etkilenmez |

**Ajanı güncellemeden:** eski ajan işareti yazmaz ve 2. adımdaki süzgeçten geçmez. Yalnız ajanların bağlandığı ayrı bir Collector alıcınız varsa
o hatta `filter/serverlogs` yerine şu işlemciyi koyun. Başka logların da geçtiği hatta kullanmayın, hepsini sunucu logu yapar.

```yaml
processors:
  resource/serverlog:
    attributes:
      - {key: coremetry.agent.kind, value: windows-agent, action: upsert}
```

## Geri alma

Anahtarı kapatın: yeni kayıtlar yine öbür loglarla aynı yoldan gider. Tablodaki kayıtlar silinmez ama sunucu sayfasında görünmez; saklama süresi
dolunca silinir. Coremetry'ye hiç log gelmesin istiyorsanız Collector'daki `logs/serverlogs` hattını da kaldırın; yoksa kayıtlar `logs`
tablosuna yazılır.

Tasarım: `docs/plans/server-logs-table-spec.md`.
