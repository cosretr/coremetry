# Spec — Request attributes: trace düzeyinde gruplama (Dynatrace "request attribute" mantığı)

Tarih: 2026-12-07 · Durum: **park edildi (operatör 2026-12-07)** — son öneri iki katmanlı: (1) her öznitelik sorgu anında ham span'den (servis zorunlu, ≤ 6 sa), (2) seçilen ≤ 20 anahtar ayrı tabloda (filo çapı, 30 gün). "Tüm öznitelikleri tabloya kopyalamak" prod ölçeğinde ~500 bin satır/sn — reddedildi · Kapsam: Settings, ingest (`internal/chstore` InsertSpans),
yeni CH tablosu, Explore

## 1. Neden

Operatör (2026-12-07): "Dynatrace data explorer gibi trace group by attribute" → "Request attribute mantığını istiyorum."

Explore bugün span düzeyinde gruplar. Bir öznitelik yalnız bir alt span'de duruyorsa (kanal kodu, müşteri segmenti
arka servisin span'inde) giriş istekleri o özniteliğe göre gruplanamaz. Dynatrace bunu "request attribute" ile
çözer: operatör bir anahtarı **request attribute** ilan eder, değeri isteğin (trace'in) tamamına bağlanır; sonra
her ekranda o anahtarla gruplanır ve süzülür.

Neden ayrı tablo (2026-12-07 tartışması): ham span'den her sorguda eşleme çıkarmak servis + birkaç saatte
kabul edilebilir, filo çapında / 7–30 günde değil. Request attribute tablosu yalnız seçilen anahtarları tutar,
küçüktür; filo çapı ve "önceki ay" karşılaştırması hızlı olur.

## 2. Tasarım

### 2.1 Ayar — Settings › Request attributes
- Liste: **anahtar** (span öznitelik adı, olduğu gibi; ör. `channel.code`, `customer.segment`), **görünen ad**,
  isteğe bağlı **servis kısıtı** (yalnız bu servislerin span'lerinden oku). En çok 20 kayıt (§5 karar 1).
- `system_settings` anahtarı `request_attributes` (LoadPersisted / SavePersisted); her değişiklik audit girdisi.
- Ingest pod'ları ayarı periyodik okur (mevcut ayar yenileme döngüsü); değişiklik en geç ~1 dk'da etkili.

### 2.2 Yazım — ingest (Go, InsertSpans)
- Span toplu yazımında her span için listedeki anahtarlara bakılır (harita araması; liste boşsa sıfır maliyet).
- Eşleşen her (trace, anahtar) için bir satır `request_attributes` tablosuna aynı toplu yazımda (async insert):
  `time, trace_id, key, value, service`.
- Değer kırpılır (en çok 256 karakter). Değer sayısı üst sınırı yok; kardinalite koruması okuma tarafında (Top N).
- ClickHouse'a dinamik yapılandırma okutulmaz (MV yerine Go yazımı): liste değişince MV yeniden kurulmaz.

### 2.3 Tablo (CH)
```
request_attributes
  time        DateTime64(9)
  time_bucket DateTime      (5 dk)
  key         LowCardinality(String)   -- seçilen ≤ 20 anahtar: düşük kardinalite (C2)
  value       String
  trace_id    String
  service     LowCardinality(String)
ENGINE MergeTree  PARTITION BY toDate(time_bucket)
ORDER BY (key, time_bucket, value, trace_id)  TTL 30 gün (trace_summary_5m ile aynı)
```
- Aynı trace'te aynı anahtar birden çok span'de geçebilir: okuma trace başına **ilk görülen değeri** alır
  (§5 karar 3). Tabloda tekilleştirme yok (yazım ucuz kalır).

### 2.4 Okuma — Explore
- Configure view › **Split by dimension** önerilerinin başında request attribute'lar ("Request attributes" başlığı
  altında, görünen adlarıyla). Seçilince sorgu **trace düzeyine** geçer:
  - Metric: **Trace count**, **End-to-end duration** (p50…p99), **Failed traces (%)**.
  - Sorgu: `request_attributes`'tan pencere + anahtar (+ servis süzgeci) → trace başına değer; ölçüler
    `trace_summary_5m`'den (GLOBAL JOIN, zaman sınırlı, LIMIT, `max_execution_time`).
  - Compare (önceki gün / hafta / ay) ve Top N aynı.
- **Filter requests** satırında da request attribute süzgeç olarak kullanılabilir ("channel.code = X olan istekler").
- Tablo satırına tık → o değerin trace listesi (Traces sayfası, aynı süzgeç).
- Bilgi panelinde: "Request attribute: ayarda tanımlandığı andan itibaren toplanır; prod'da trace'ler örneklenir".

### 2.5 Geçmiş doldurma
- Yeni tanımlanan anahtar için geçmiş boştur. İsteğe bağlı **"Son N saati doldur"** düğmesi (admin): ham
  span'lerden o anahtar için tek seferlik INSERT … SELECT (zaman sınırlı, servis kısıtı varsa onunla), audit girdisi.
  §5 karar 4.

## 3. Maliyet (prod ~27 bin span/sn, ~70 Mr span / 30 gün)

- Yazım: listedeki anahtarı taşıyan span oranı kadar satır. Örnek: anahtar span'lerin %5'inde → ~1.350 satır/sn,
  30 günde ~3,5 Mr küçük satır (anahtar + değer + trace_id). Sütunlu sıkıştırmayla `spans`'in küçük bir kesri;
  kesin ölçüm yerelde 7000× ölçekle yapılır, prod'a oranlanır.
- Okuma: anahtar ORDER BY'ın ilk sütunu → yalnız o anahtarın parçaları okunur; filo çapı 30 gün makul.

## 4. Dilimler

1. **Ayar + tablo + yazım:** Settings listesi (yönetim ekranı, çevrilmez), `request_attributes` tablosu
   (`/clickhouse-schema`), InsertSpans'te kopyalama + test (liste boşken bayt aynı yazım, kırpma, servis kısıtı).
2. **Okuma ucu + Explore:** yeni uç kendi dosyasında (`/api-route`), Split by / Filter önerileri, trace ölçüleri,
   Compare. TR/EN katalog.
3. **Geçmiş doldurma** (karar 4 evet ise).
4. **Doğrulama:** yerel yığında `chsmoke`, bir anahtarla uçtan uca; prod'da bir anahtar, 24 saat sonra boyut ve
   sorgu süresi ölçümü.

## 5. Kararlar (operatöre)

1. **En çok kaç anahtar?** Önerim 20 (Dynatrace'te de sınırlı tutulur; her anahtar yazım maliyeti).
2. **Hangi span'lerden?** Önerim: trace'in **her span'inden** (alt span dahil — ihtiyacın kaynağı bu); servis
   kısıtı isteğe bağlı.
3. **Çok değerli trace:** önerim ilk görülen değer (giriş noktasına en yakın). Alternatif: trace her değerde sayılır.
4. **Geçmiş doldurma düğmesi:** önerim evet, en çok son 24 saat (ham span taraması pahalı).
5. **Örnekleme:** sayılar örneklenmiş trace sayısı olarak, bilgi panelinde not (önerim) — yoksa örnek oranıyla
   ölçeklenmiş tahmini toplam mı?
6. **İlk anahtarlar:** prod'da hangi anahtarlarla başlıyoruz (ör. kanal kodu, fonksiyon kodu, müşteri segmenti)?
   Operatör listeyi Settings'ten girer; spec ad önermez.
