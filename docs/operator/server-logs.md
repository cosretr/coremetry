# Sunucu loglarını Coremetry'de ayrı tabloda tutmak

Coremetry Windows ajanının gönderdiği loglar (önemli Windows olayları, istenirse olay günlüklerinin tamamı ve uygulama logları) ClickHouse'ta
ayrı bir tabloya (`server_logs`) yazılır ve sunucu sayfasında oradan okunur. **Varsayılan açıktır** (v1.0.8); daha önce kapatıldıysa kapalı kalır. Kayıtlar 3 gün saklanır.

Loglar sayfası (`/logs`) bu özellikle değişmez: ana log deposunu okumaya devam eder. Aşağıdaki adlar ve adresler örnektir.

## Adımlar (sırayla)

Sıra önemlidir: Collector hattı ajanlardan önce hazır olmazsa o sırada çıkan olaylar kaybolur. Eski kayıtlar sonradan taşınmaz.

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

### 3. Coremetry'de anahtara bakın

Settings → Agents → **Sunucu logları** → "Sunucu loglarını ayrı tabloda tut" açık gelir. Kapatıp açmak yalnız yöneticinindir, denetim kaydına
yazılır; bütün podlar en geç 30 saniyede uygular. Kart tablonun bütün ClickHouse sunucularında olduğunu söylemeli: eksikse loglar ana depoyla
aynı yoldan gider, olay listesi boş kalır.

Ana log deponuz **ClickHouse** ise (Elasticsearch değilse): anahtar açıkken sunucu logları Loglar sayfasında, trace'in Loglar sekmesinde ve log
desenlerinde görünmez. Ana depo Elasticsearch ise bu yüzeyler etkilenmez.

### 4. Ajanı güncelleyin

Güncel ajan önemli Windows olaylarını (site durması, çökme, beklenmedik yeniden başlama) ayar istemeden gönderir; liste ve kapatma:
`docs/agent/windows-agent-kurulum.md`, "Önemli Windows olayları". Yalnız bunlar yetiyorsa 5. adıma geçin.

Olay günlüklerinin **tamamı** ve uygulama logları varsayılan kapalıdır. Birkaç sunucuda açmak için ayar dosyasına yazıp servisi yeniden başlatın:

```yaml
receivers:
  logs: on
```

İlk turda beş sunucu yeterlidir.

### 5. Geldiğini doğrulayın

- Yalnız önemli olaylar geliyorsa sağlıklı sunucuda hiç kayıt olmaması doğaldır. Denemek için bir **test** sunucusunda bir
  havuzun `w3wp.exe` sürecini Görev Yöneticisi'nden sonlandırın: 5009 ya da 5011 olayı gelir. Yenileme olaylarını Windows yalnız havuzun
  "Generate Recycle Event Log Entry" ayarında seçili nedenler için yazar.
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

Günlük disk × 3 gün × (toplam sunucu / ölçülen sunucu) kabaca gereken yerdir. Saklama süresi Settings → Data retention → **Server logs**
satırından değişir.

## Log gelmiyorsa

| Belirti | Bakılacak yer |
|---|---|
| Sunucu sayfası "bu sunucudan henüz kayıt yok" diyor | Yalnız önemli olaylar gidiyorsa olağan: henüz böyle bir olay olmamıştır. Değilse ajan güncel mi, ayarda `logs: on` var mı, servis yeniden başladı mı |
| Hiçbir sunucudan önemli olay gelmiyor | Sunucuda `coremetry-agent.exe check`, "Windows olayları:" satırı. "merkezi Collector log kabul etmiyor" diyorsa 2. adım eksik |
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

## Duran site için Problem

Anahtar açıkken Coremetry her dakika son 30 dakikanın havuz olaylarına bakar. Problem **bildirim göndermez** ve kendiliğinden yükselmez.

| Durum | Sonuç |
|---|---|
| Windows havuzu kapattı (5002, 5057, 5059) ve 2 dakika sonra hâlâ kapalı | Problem açılır. Havuz durumu ölçülmüyorsa 10 dakika beklenir |
| 15 dakikada en az 3 süreç çöktü ya da yanıt vermedi (5009–5012) | Problem açılır |
| Bir ya da iki çökme, IIS yenisini açtı | Yalnız olay listesinde görünür |
| Yenileme (5074–5080, 5117), elle durdurma | Problem açılmaz |
| Aynı havuz en az 10 sunucuda | Tek Problem |

Havuz çalışıyorsa ve 30 dakikadır çökme yoksa Problem kapanır. Aynı sunucuda IIS'in Windows servisi (W3SVC, WAS) için zaten Problem açıksa
havuz için ikincisi açılmaz. Problem, havuzla aynı adla izlenen servise; öyle bir servis yoksa sunucunun kendi servisine yazılır.
Anahtar kapalıysa bu kural çalışmaz.

## Geri alma

Anahtarı kapatın: yeni kayıtlar yine öbür loglarla aynı yoldan gider. Tablodaki kayıtlar silinmez ama sunucu sayfasında görünmez; saklama süresi
dolunca silinir. Coremetry'ye hiç log gelmesin istiyorsanız Collector'daki `logs/serverlogs` hattını da kaldırın; yoksa kayıtlar `logs`
tablosuna yazılır.

Tasarım: `docs/plans/server-logs-table-spec.md`.
