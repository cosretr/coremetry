# Spec: Sunucu logları için ayrı ClickHouse tablosu (`server_logs`)

Durum: kararlar verildi (3 gün, kapsam = ajanın log hattının tamamı, sunucu başına tavan yok, yalnız Faz 1) · dilim 1–4 yazıldı ·
gerçek ajan + Collector + ClickHouse 24.8 ile uçtan uca denenmedi · operatör adımları: `docs/operator/server-logs.md` · 2026-12-25 · taban: v0.10.2711.

**Uygulamada spec'ten ayrılanlar (kod esastır):**

- **Zaman damgası sınır dışı kayıt atılmaz:** sayılır ve bugünkü yola (`logs`) gider. "Kuyruk sınırı dışında kayıp yok" kararı §6'daki
  "yazılmaz" cümlesinin yerine geçer.
- **Tablo yazım anında yoksa** aynı parti `logs`'a yazılır, yön `logs`'a döner ve kuyrukta kalan partiler de oraya gider. Ad bağlanılan
  düğümde yoksa hiçbir satır gitmemiştir. Yalnız bir shard'ın `_local`'ı eksikse (kod 60, ya da 279 + "There is no table") öbür shard'lar
  kendi paylarını yazmış olabilir: o satırlar iki tabloda da durur, kayıp yerine bu seçildi. Başka hiçbir yazım hatasında yedek yazım
  yoktur (§2 geçerli).
- **Eksik tabloda saklama kaydı:** ALTER yine gönderilir, tablosu olan replikalar yeni süreyi alır; "tablo yok" hatası loglanır, kaydı ve sonraki
  adımları durdurmaz. Anahtar açıkken eksik tablo tamamlanınca süre yeniden uygulanır.
- **Boş liste ancak tablo pencereyi örtüyorsa "olay yok" demektir.** Kapsam başı şunların en geçi: saklama ufku, anahtarın son açılışı,
  tablonun hazır olduğunun doğrulanamadığı son an (pod-yerel, yeniden başlatmada silinir), sunucunun tablodaki ilk satırı. Pencere bundan
  önce başlıyorsa boş sonuç ana depodan cevaplanır; satır varsa yanıt `completeFrom` taşır ve bölüm o andan öncesinin eksik olabileceğini
  yazar. §5'teki "geçiş anı" ve `enabledSince` alanının yerine geçer.
- **Kümede yoklama bütün replikaların cevabını ister:** açılışta bir replika kapalıysa loglar o dönene dek `logs`'a yazılır.
- **`server_logs` CREATE hatası boot'u durdurmaz**, loglanır; yön `logs`'ta kalır.
- **Veri taşıma** (`internal/chmigrate`) bu tabloyu kopyalamaz.
- **"Daha fazla"** yalnız kayıtlar `server_logs`'tan gelirken var (10, 100, 500): ana depodan okurken ek ES yükü açılmaz.
- **"Loglar'da aç"** ana depo ClickHouse iken de, tablo pencerenin başını örtmüyorsa kalır: eski satırlar oradadır.
- **Kart saklamayı gösterir, düzenlemez;** tek düzenleme yeri Data retention sekmesi.

İstek (operatör, birebir): "Logları alsak dışarıdaki collector clickhouse'a atsa olur mu" → "Coremetry ingest kodları da
database ayrı bir tabloda yazabilecek şekilde geliştirme yapalım" → "Varsayılan kapalı olsun tabii".

## What

- **Ne yapacak:** Coremetry Windows ajanının gönderdiği loglar (olay günlüğü + o sunucudaki uygulamaların OTLP logları)
  anahtar açıkken OTLP ingest'te ayrı `server_logs` tablosuna yazılır. Sunucu sayfasının olay günlüğü bölümü ve servis
  sayfasının "Sunucu" sekmesi, ana log deposu Elasticsearch olsa da bu tablodan okur.
- **Varsayılan kapalı.** Kapalıyken yazma ve okuma yolu bugünküyle aynıdır (testle pinlenir). Kapalıyken de değişen üç şey:
  boş tablo kurulur, ingest podunda boşta bir tüketici ve bağlantı havuzu tavanında +2 olur, yeni ajan loglarına bir
  resource özniteliği eklenir (gateway ES'e de yazıyorsa ES belgesinde yeni bir alan).
- **Ne yapmayacak:** ES ile birleşik liste, Collector'ın kendi `otel_logs` tablosunu okumak, maskeleme, veri silme düğmesi.

## 1. Bugün ne oluyor (koddan)

| Konu | Durum | Kanıt |
|---|---|---|
| Yazım | OTLP'ye ulaşan her log CH `logs` tablosuna yazılır; yazma yolunda okuma arka ucuna bakan kod yok | `main.go:950-953` (yorum), `main.go:499`, `internal/otlp/grpc.go:194-218`, `http.go:363-394`, `chstore/repo.go:207-223` |
| Okuma | `/api/logs` `s.logs`'u (Switchable) okur; prod'da ES. CH okuması yalnız ES devre dışı ya da erişilemezken | `api/api_logs.go:489,530`, `main.go:979,990-991` |
| Sunucu sayfası | Olay günlüğü bölümü `api.logs` çağırır (tıklayınca, ES'e gider) | `HostStackSections.tsx:186-196`, `hostStackView.ts:113-116`; aynı gövde "Sunucu" sekmesinde `HostServerView.tsx:1-5,229` |
| Düşen | (a) pipeline drop kuralı `http.go:196-200`; (b) tampon ya da bayt bütçesi dolu `consumer.go:142-165` → PartialSuccess / throttle; (c) 3 denemede CH yazım hatası `consumer.go:293-319`. Üçü de sayılır (`api.go:1945-1956`, `health.go:67-74`) | — |
| Saklama | `retention.logs` (yapılandırma varsayılanı 7 gün `config.go:527`, DDL yedeği 30 `store.go:4544`) + saatlik partition düşürme `retention_enforce.go:47`; bu düşürme **yalnız tek düğümde** çalışır: `system.parts`'ta `table = 'logs'` arar, küme kipinde parçalar `logs_local`'dadır. Kümede silme yalnız CH TTL birleştirmesiyle | `retention_enforce.go:102-113`, `cluster.go:926` |

Sonuç: ajan logları Coremetry OTLP ucuna yollanırsa bugün de CH `logs` tablosuna yazılır, hiçbir şey sessizce atılmaz;
ama ES etkinken bu satırları listeleyen yüzey yoktur (yalnız `/admin/stats` sayar, `sysstats.go:600,678`). Eksik olan okuma, ayrı saklama ve ayrı geri basınçtır.

## Seçenekler

| | Seçenek | Artı | Eksi |
|---|---|---|---|
| A | Mevcut `logs` tablosu + sunucu sayfasına CH okuması | Şema yok | `ORDER BY (service_name, …)` host okumasına uymaz; saklama `retention.logs`'a bağlı; span/log tamponunu paylaşır; "prod CH'de log yok" ayrımı bulanır |
| **B (öneri)** | Ayrı `server_logs` tablosu | Kendi ORDER BY / TTL / tüketici; kapatınca iz bırakmaz | 13. ham telemetri tablosu: `/clickhouse-schema` §1 "yeni ham tablo açma" kuralına operatör istekli istisna (skill sayımı güncellenir) |
| C | Collector `clickhouseexporter` tablosunu okumak | Ingest kodu yok | Şema ve TTL bizim değil, dağıtık kurulum bilinmez, geri basınç ve sayaç dışı |

## 2. Tanıma ve anahtar kapalıyken davranış

- **İşaret:** resource özniteliği `coremetry.agent.kind` = `windows-agent` (tam eşitlik; aynı anahtarın `collector` ve
  `collector-gateway` değerleri de var, `docs/agent/opamp-server-design.md:267`, onlar sunucu logu değildir). Ajan bu anahtarı OpAMP kimliğinde zaten
  taşıyor (`hostagent/internal/opampclient/identity.go:25,96`, değer `windows-agent`); telemetriye yazmıyor (`render.go:122-141`).
- **Ajan değişir:** `render.go`'da yalnız `logs` hattına giren ikinci bir `resource/serverlog` işlemcisi. Ortak `resource`
  işlemcisine eklenmez: o metrik ve trace hatlarını da besler (`render.go:152,169-177`); her metriğe yeni etiket
  VictoriaMetrics'te bütün ajan serilerinin kimliğini değiştirir.
- **Ingest:** `ConvertLogs` resource başına bir kez bakar (`convert.go:253-257`) ve CH'ye yazılmayan `Log.ServerLog` alanını
  kurar; öznitelik `res_keys/res_values`'ta verbatim kalır. Yönlendirme `addLog`'da (`http.go:196`), pipeline drop
  kuralından SONRA (kurallar iki yolda da geçerli kalır): anahtar açık VE işaret var
  VE tablo probe'u geçti → `server_logs` tüketicisi; aksi halde bugünkü `ing.Logs.Add`. Açıkken çift yazım yok; tüketici
  hatasında `logs`'a yedek yazım da yok (yeniden denemeyle çift satır üretirdi).
- **Eski ajan (işaretsiz):** kesin tanınamaz, tahmin yapılmaz (`os.type=windows` sezgisi ajan dışı Windows uygulamasını da
  yakalardı). Logları bugünkü gibi `logs` tablosuna gider. Ajanı güncellemeden isteyen, gateway Collector'da ajan log hattına
  aynı özniteliği yazan `resource` işlemcisi ekler (operatör yapılandırması; `docs/agent`'a örnek).
- **Kapalı:** üretilen satırlar ve `ing.Logs.Add` çağrısı değişmez; ek maliyet resource başına bir öznitelik araması.
- **Ana log deposu ClickHouse olan kurulum:** anahtar açılınca bu loglar `logs`'tan çıkar, yani `/logs`, trace Logs sekmesi ve
  log desenlerinden düşer (Faz 2'ye dek). Kart bunu açma onayında yazar. Ana depo ES iken bu yüzeyler zaten ES'i okur, etkilenmez.
- **Ön koşul (ürün dışı):** gateway Collector'ın ajan loglarını Coremetry OTLP ucuna yollaması. Ajanın log anahtarı
  (`receivers.logs`, varsayılan kapalı) `ajan-olay` dalında; bu dalın tabanında olay günlüğü varsayılan açık (`render.go:108-120`).

## 3. Tablo

```sql
CREATE TABLE IF NOT EXISTS server_logs (
  trace_id String DEFAULT '', span_id String DEFAULT '',
  time DateTime64(9) CODEC(Delta, ZSTD(3)),
  severity_num UInt8 DEFAULT 0, severity_text LowCardinality(String) DEFAULT '',
  body String CODEC(ZSTD(3)),
  service_name LowCardinality(String), host_name LowCardinality(String) DEFAULT '',
  attr_keys Array(LowCardinality(String)), attr_values Array(String) CODEC(ZSTD(3)),
  res_keys Array(LowCardinality(String)), res_values Array(String) CODEC(ZSTD(3)),
  scope_name LowCardinality(String) DEFAULT '',
  INDEX idx_srvlog_sev severity_num TYPE set(0) GRANULARITY 1,
  INDEX idx_srvlog_body body TYPE tokenbf_v1(32768, 3, 0) GRANULARITY 4,
  INDEX idx_srvlog_trace trace_id TYPE bloom_filter(0.01) GRANULARITY 4
) ENGINE = MergeTree() PARTITION BY toDate(time)
ORDER BY (host_name, time)
TTL toDate(time) + INTERVAL 3 DAY SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1
```

- Kolonlar `logs` ile aynı 13 kolon, aynı sıra (`store.go:2590-2610`): satır tipi ve okuma eşlemesi yeniden kullanılır.
  INSERT açık kolon listesiyle yazılır (`logs` konumsal yazıyor, `repo.go:209`). Olay kanalı için ayrı kolon yok; gövde verbatim.
- ORDER BY filtre öznesiyle başlar (host), zaman hemen ardından (skill O1). `severity_num` araya KONMAZ: "bu sunucunun son N
  satırı" okuması (`ORDER BY time DESC LIMIT`) o zaman anahtar sırasıyla erken duramaz, penceredeki bütün gövdeleri okurdu
  (3 satır/sn'lik sunucuda 7 gün ≈ 1,8 M satır, 5 sn sınırına dayanır). Yalnız ERROR okuması `idx_srvlog_sev` ile granül atlar.
- `ttl_only_drop_parts = 1`: partition ve TTL günlük, süresi dolan parça yeniden yazılmadan düşer. Kümede saatlik düşürme
  çalışmadığı için (bkz. §1) CH TTL'i tek silme yoludur.
- `host_name` LC: değer sayısı ajan filosuyla sınırlı.
- **Küme:** gün-bir kayıt `highVolumeTables` (`cluster.go:923`) + `defaultShardPolicy` = `cityHash64(host_name)` (`cluster.go:346`)
  + `tablesWithoutTraceID` (olaylarda `trace_id` boş: `COREMETRY_CH_SHARD_KEY=cityHash64(trace_id)` hepsini tek shard'a yığardı);
  `adaptDDL` `server_logs_local` (Replicated) + Distributed sarmalayıcı üretir (`cluster.go:1101-1155`). Yazım `ingestWriteConn` +
  async insert, okuma `telemetryReadConn` + `shardSkipSetting()`, ad niteliksiz. İki havuzun dosya
  listeleri testle kilitli (`conn_strategy_test.go:133,486`): yeni dosyalar oraya eklenir.
- **Telemetri silme:** `telemetryPurgeTables`'a girer (`purge.go:81`); listede olmayan tablo `TestEveryCreatedTableIsClassified`'ı kırar.
- **Oluşturma zamanı: boot, bildirimsel** (`canonicalTables`, öbür tablolar gibi). Boş tablo maliyetsiz; şema yerindeyken küme
  kipinde DDL arka plana ertelenir, boot beklemez (`ddl_defer.go:17-27`, `store.go:4593`). "Yalnız açılınca oluştur" reddedildi:
  admin isteği içinde ON CLUSTER DDL, katalog / saklama / testlerin bilmediği koşullu tablo, iki ayrı oluşturma yolu.
- **Tablo hazır mı:** ertelenen CREATE boot'tan sonra koşar, bu yüzden boot'ta bir kez bakmak yetmez. Yoklama ayar yenileyicisinin
  30 sn'lik tikinde, bütün host'larda (`clusterAllReplicas(system.tables)`, hem `server_logs` hem `_local`) yapılır; okuma hatası
  "tablo yok" sayılmaz, son bilinen değer kalır (tek bir CH takılması yazımı `logs`'a çevirmesin).
- **Dış Distributed + `cluster_name` boş:** boot zaten durur (`store.go:1085`); yalnız `COREMETRY_CH_ALLOW_UNSET_CLUSTER=true` ile
  açılır. Bu düşük kipte CREATE olduğu gibi giderse tek düğümde yerel tablo doğar ve RoundRobin yazım öbür düğümlerde hata alır.
  O yüzden `spansIsExternalDistributed` ise ifade dilimden çıkarılır (yeni kod). Operatör `migrations/0018_server_logs.sql`'i elle
  koşar, TTL'i de orada değiştirir (sarmalayıcı TTL taşımaz); küme adı `discoverSpansCluster` ile bulunur. Prod'da `cluster_name` dolu mu: doğrulanmadı.
- **Hacim (VARSAYIM, ölçülmedi; replika başına, 3 gün):**

| | 50 sunucu | 500 sunucu |
|---|---|---|
| Yalnız olay günlüğü (10 bin olay/sunucu/gün, ~1,2 KB) | 0,5 M satır/gün, ~0,2 GB | 5 M satır/gün, ~2 GB |
| + uygulama logları (3 satır/sn/sunucu, ~400 B) | 13 M satır/gün, ~2 GB | 130 M satır/gün, 15-21 GB |

  Filo açılmadan önce ilk 5 sunucuyla ölçülür (satır/gün, bayt/satır, sıkıştırma oranı); tablo bu sayıyla güncellenir.

## 4. Anahtar ve saklama

- **Yer:** `system_settings` anahtarı `ingest.server_logs` (`{"enabled":false,…}`); şablon `chstore/ingest_sampling_settings.go:17-20`.
  Blob yoksa kapalı. Açma isteği tablo her replikada yoksa 409 döner (`clusterAllReplicas(system.tables)`).
- **Kim:** yalnız admin (`auth.RequireRole(auth.RoleAdmin, …)`, emsal `api/ingest_sampling.go:36-41`). Viewer / editor durumu
  Settings → Agents'taki kartta salt okunur görür (`tabIndex.ts:28`).
- **Audit:** `s.audit(r, "settings.server_logs.update", "settings", "ingest.server_logs", {before, after})`.
- **Yeniden başlatmasız:** boot'ta `StartGRPC`'den ÖNCE yükleme (yoksa ilk kayıtlar `logs`'a gider) +
  `cfgRefresh.Add("server-logs", …)`; ingest podları en geç 30 sn'de öğrenir
  (`main.go:576-583`). Kapatınca yönlendirme `logs`'a döner; tablodaki veri TTL'e dek kalır ama
  sayfada görünmez (okuma da eski yola döner), kart bunu yazar.
- **Saklama:** kendi anahtarı `retention.server_logs`, varsayılan 3 gün (Karar 1). Dokunulan yerler: `RetentionSpec` alanı,
  `GetRetention` anahtar listesi (`retention.go:50-62`), `setRetention` planı, `EnforceRetention` tablosu + `overrideMap`,
  audit metni `retentionDetails` (`api.go:6924`; eklenmezse değişiklik audit'te boş görünür), Settings → Data retention satırı.
  Plan satırı EN SONA konur ve tablo yoksa hata sayılmaz, değer yine kaydedilir: `setRetention` ilk ALTER hatasında döner, ortadaki bir "tablo yok" hatası
  sonraki sinyallerin TTL'ini de uygulatmazdı. Kartta tek anahtar; saklama ayrıntıda.

## 5. Okuma (en küçük işe yarar sürüm önce)

- **Faz 1:** yeni uç `GET /api/hosts/logs?host=&service=&from=&to=&severity=&limit=` (kendi dosyası; `host` zorunlu, `limit`
  varsayılan 10, en çok 500, pencere saklama süresine kırpılır). Anahtar açıkken `server_logs`: `host_name = ? AND service_name = ?
  AND time` penceresi `AND severity_num >= ?`, `ORDER BY time DESC LIMIT`, `max_execution_time = 5`.
- **Yedek yol:** anahtar kapalı → `s.logs`. Açık ve sonuç boşsa aynı pencerede o host'un HERHANGİ bir satırı var mı diye bakılır
  (`LIMIT 1`): varsa cevap gerçekten "olay yok"; yoksa `s.logs` (eski ajan). CH hatası ES'e düşmez, `degraded` döner. Süzgeç
  `eventScope` ile birebir aynı kalır (`hostStackView.ts:113`): servis adı host adından farklıysa `host:"…"` araması eklenir.
- **Geçiş anı:** pencere açılış anından önce başlıyorsa eski satırlar bu tabloda yoktur; blob `enabledSince` taşır (emsal `OnSince`,
  `ingest_sampling_settings.go`), yanıt bunu döner, bölüm "bu tablo … itibarıyla" notunu gösterir.
- Yanıt `/api/logs` biçiminde + `source`. `serveCached` 15 sn, anahtar bütün girdileri ve `source` kipini hash'ler.
- **Sunucu sayfası:** `HostEvents` `api.logs` yerine bu ucu çağırır; aynı 3 sütun, ERROR ve üstü, yine tıklayınca okunur. "Sunucu"
  sekmesi aynı bileşen olduğundan kendiliğinden gelir. Bölüme "Daha fazla" eklenir. "Tümünü gör" ana depo ES iken KALIR (`/logs` ES'i okur,
  anahtar onu etkilemez); yalnız ana depo ClickHouse ve `source = server_logs` iken gizlenir. ES sayacında yüzey adı `/api/hosts/logs` olur.
- **Faz 2 (ayrı onay, Karar 3):** `/logs` sayfasına "Kaynak" seçici (`source=server`), birleştirme yok. CH log deposu tablo adını
  parametre alır: test dışı 7 dosyada 17 `FROM logs` ifadesi. Yalnız liste / histogram / alan istatistiği; desen, ML, Lucene ana depoda.

## 6. Geri basınç

- **Ayrı tüketici** `server_logs`: kendi kanalı, kendi 2 işçisi, kendi bayt bütçesi (tampon 100.000 kayıt, 64 MB, batch 20.000).
  Span tamponuna ve işçilerine dokunamaz. Türetilen havuz ve `ingestFanout` uyarısı +2 olur (`ingestSignals` çarpanı büyütülmez,
  o 8 işçi eklerdi; `config.go:1027-1045`). `COREMETRY_CH_MAX_OPEN_CONNS` elle verildiyse havuz büyümez: açmadan önce bakılır.
  ClickHouse'un birleştirme ve Distributed gönderim havuzu ortaktır; ayrılamaz, ilk 5 sunucuda izlenir.
- **Sağlık ucu:** kuyruk `/api/health` gövdesinde görünür ama `overloaded` / `degraded` hesabına GİRMEZ. Girseydi %90 dolu sunucu
  logu kuyruğu 503 döndürür, hazırlık yoklaması podu düşürür ve span alımı da dururdu (`health.go:22-46`, `api.go:8494`).
- **Kapanış:** `main.go:2066-2073` sıralı `Stop()` listesine eklenir; unutulursa her deploy'da son parti kaybolur.
- **Sunucu başına tavan: Faz 1'de yok (Karar 4).** Ürün içi örnekleme kaldırılmış bir özellik (v0.8.73) ve benzer tavan
  (`exemplar_cap.go`) varsayılan sınırsızdır. Taşan sunucu yalnız bu tüketiciyi doldurur; kabul edilen kayıt sayısı ilk 10 host
  için pod-yerel sayılır ki kaynağı görülsün. Tavan konursa pod başınadır: gerçek sınır = tavan × ingest pod sayısı.
- **Tampon dolu / yazım hatası:** bugünkü log yolunun sözleşmesi (`grpc.go:205-217`); sayaçlar `serverLogsQueueFull`, `serverLogsWriteFailed`.
- **Zaman damgası:** saklama ufkundan eski (`serverLogsTooOld`) ya da 1 günden fazla ilerideki (`serverLogsFuture`, saati yanlış
  sunucu; satır yıllarca silinmezdi) kayıt yazılmaz, sayılır. Eski kaydı TTL zaten silerdi; ajan birikmiş
  olayları yeniden yolladığında tek blokta çok sayıda partition açılmasını önler (CH blok başı partition sınırı ölçülmedi).
- Sayaçlar `/admin/stats` Drops, `/api/health` ve karttadır; zaman damgası atımı bilinçli politika, kayıp alarmına girmez. Sayaçlar
  pod-yereldir; ayrık kurulumda kart bunu söyler. Drops `api.go` içinde dolduruluyor ve dosya tabanda (9394, büyüyemez): doldurma
  yeni dosyadaki bir yardımcıya taşınır, taban aynı commit'te iner.

## 7. Dilimler

| # | Dilim | Dosyalar | Testler |
|---|---|---|---|
| 1 | Tablo + yazım yolu (kapalı) | yeni `chstore/server_logs.go`, `otlp/server_log_guard.go`, `migrations/0018_server_logs.sql` (+rollback); `chstore/store.go`, `cluster.go`, `retention.go`, `retention_enforce.go`, `purge.go`, `model.go`, `otlp/convert.go`, `otlp/http.go`, `config/config.go`, `main.go`, `api/health.go`, `conn_strategy_test.go` listeleri, skill `clickhouse-schema` sayımı | dönüştürücü golden (işaretli / işaretsiz); `addLog` yön tablosu (kapalı = bugünkü çağrı); üç kayıt + `adaptDDL` çıktısı (emsal `db_summary_1m_test.go:113`); INSERT kolon / Append sırası pini; zaman damgası sınırı; 0018 = boot DDL'i; yalıtım (sunucu tamponu doluyken `Spans.Add` kabul ve `/api/health` 200); tablo yokken saklama öbür sinyallere uygulanır |
| 2 | Ajan işareti | `hostagent/internal/collectorcfg/render.go`, golden YAML, `docs/agent` | golden: işaret yalnız `logs` hattında, metrik / trace çıktısı değişmez. Taban `ajan-olay` birleştikten sonra (aynı satırlar orada değişti) |
| 3 | Ayar ucu + kart | yeni `api/server_logs_settings.go`, `pages/settings/ServerLogsCard.tsx`; `sysstats.go`, `api.go` Drops + `retentionDetails` (satır artmadan), `pages/settings/RetentionTab.tsx` | rol kapısı + audit girdisi (emsal `ingest_sampling_test.go`); tablo yokken 409; viewer salt okunur |
| 4 | Sunucu sayfası okuması | yeni `chstore/server_logs_read.go`, `api/host_logs.go`; `HostStackSections.tsx`, `lib/api`, tipler, i18n | SQL pini (zaman sınırı + LIMIT + SETTINGS); kapalı → logstore aynı süzgeçle; açık + satır → logstore çağrılmaz; açık + süzgeç boş ama host'un satırı var → yedek yok; açık + host hiç yok → yedek; CH hatası → `degraded`; önbellek anahtarı; `HostEntityPage.render.test`; `/dogrula` yerel yığın |
| 5 | Faz 2: /logs kaynağı | Karar 3 sonrası ayrı spec + mockup | — |

Her dilim tek commit; kapı `scripts/gate.sh all` + `golangci-lint` + `make audit`. Sıra 1 → 2 → 3 → 4; prod'da açma operatörde.

**Kapsam dışı:** ES + CH birleşik liste; trace Logs sekmesi; CoSRE / MCP log araçları; desen / Drain / ML / anomali; bu
tabloda alarm; `logs`'taki eski satırların taşınması; Linux ajanı; tabloyu boşaltma düğmesi.

## Operatör kararları

1. **Saklama varsayılanı.** **Karar (operatör, 2026-12-25): 3 gün.** İlk öneri 14 gündü; `retention.logs`'tan bağımsız anahtar. Alternatif: 7 (bugünkü log varsayılanı) ya da 30.
2. **Kapsam.** Öneri: ajanın log hattındaki her şey (olay günlüğü + uygulama logları) tek işaretle bu tabloya; hacim ajan
   tarafında kanal ve log anahtarıyla yönetilir. Alternatif: yalnız olay günlüğü (hacim yaklaşık 10 kat az, uygulama logları `logs`'ta kalır).
3. **Log arama.** Öneri: Faz 1'de `/logs` değişmez, sunucu sayfası bölümü "Daha fazla" ile büyür; Faz 2'de `/logs`'a "Kaynak"
   seçici (birleştirme yok), önce mockup. Alternatif: Faz 2 hiç yapılmaz, sunucu logları yalnız sunucu sayfasında aranır.
4. **Sunucu başına tavan.** Öneri: yok; kaynak sunucu sayaçta görünür, kısma ajanın log anahtarı ve kanallarıyla yapılır.
   Alternatif: dakikada 12.000 kayıt, aşan atılır ve sayılır (veri kaybı bilinçli kabul edilir).
