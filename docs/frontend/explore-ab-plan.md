# Explore: A ile B karşılaştırması ve her özniteliğe göre hızlı bölme (Faz 0)

2026-12-25, taban v0.10.2717. Mockup: `docs/frontend/mockups/explore-ab.html`. Ürün kodu değişmedi.

İstek: çok sayıda span'i hızlı sorgulamak, her özniteliğe göre bölüp listelemek, A ve B sorgusunu karşılaştırmak. Örnek:
cluster'a göre bölüp yanıt sürelerini karşılaştırmak. Aynı gün oturuma düşen notlar bölme listesine namespace, servis,
pod ve endpoint'i ekledi ve cluster adının ortam adından gelebileceğini söyledi; tasarım ikisini de karşılar.

## Özet

Bugün cluster'a bölünmüş p95 grafiği alınabiliyor, ama A ile B'yi grup grup karşılaştıran bir tablo yok. Cluster'a göre
bölme gereksiz yavaş: hazır `cluster` kolonu varken özniteliklerin tamamı okunuyor. Hızdan önemli bulgu örnekleme: ağırlık
düzeltmesi kapalıysa, hata oranı farklı iki cluster'ın süre karşılaştırması yanlış sonuç verir. Öneri: önce prod'da iki
ölçüm, sonra bölmeyi kolondan okumak, ardından tek sorguda hesaplanan fark tablosu. Yeni ClickHouse tablosu önerilmiyor.

## Bugünkü durum

**Yöntem.** Kod okundu; tarayıcı, API ve prod çalıştırılmadı. "Yerel" sayılar bu makinede `clickhouse local` 26.3 ile
uydurma veride ölçüldü (6 milyon span, 6 saat, tek parça, 3 koşunun ortancası). Prod maliyetini kanıtlamaz.
Prod süresi, okunan bayt ve örnekleme kipi **ölçülmedi**.

### Var olanlar

- Dörde kadar sorgu (A'dan D'ye), formül, süzgeç grupları, bölme, önceki dönem karşılaştırması, URL ile paylaşım, CSV.
- Önceki dönem "Önceki" ve "Δ %" sütunlarını getirir (`GroupTable.tsx:129-150`). A ile B arasında böyle bir sütun yok.
- Satırdan trace'lere iniş (`sourceHref.ts:40-104`).
- Doğru ilk N: sunucu grupları seçilen ölçüye göre sıralar, kalanı "Diğer" yapar (`spanmetric_topn.go:327-375`).
- Servis sayfası, Metrics sekmesi, Clusters kartı: tek servisin cluster başına p50, p95, p99 değeri. Uygunsa hazır
  özetten okunur: `service_env_summary_5m` = servis × cluster × ortam, 5 dakika, 90 gün (`store.go`, MV tanımı).

### Yanlış ya da yanıltan

| # | Bulgu | Kanıt |
|---|---|---|
| Y1 | Bölünmüş p95'te formül grupları toplar; "A / B" p95 toplamlarının oranı olur | `formulaSeries.ts:19-29` |
| Y2 | "Ort" ve "Δ %" dakikalık p95'lerin ağırlıksız ortalamasından çıkar; AI karşılaştırma araçlarında bu yasak (`DECISIONS.md:789`) | `GroupTable.tsx:91-101` |
| Y3 | A ve B başlıkları aynı yazılır: süzgeç adda yok | `model.ts:307-314` |
| Y4 | Etiket yalnız son parçayı yazar; servis ve cluster ikisi de "name" olur | `model.ts:340` |
| Y5 | Öneri listesi kaynak özniteliğini öneksiz verir; `k8s.cluster.name` seçilince tek boş grup gelir | `SplitByPicker.tsx:73` |
| Y6 | "İlk" kutusu 10 yazar, 50 seri çizilir | `Explore.tsx:825`, `model.ts:146-149` |
| Y7 | "Yanıt süresi" iç ve veritabanı span'lerini de katar | `spanmetric.go:272-299` |
| Y8 | Dakikadaki istek ve Apdex özet yoluna gönderiliyor, orada karşılığı yok; hata beklenir | `resolverEligibility.ts:33-36`, `metricresolve.go:319-343` |
| Y9 | 20'den az isteği olan grup sessizce "Diğer"e gider | `spanmetric_topn.go:128-175`, `useExploreQueries.ts:172` |

Hepsi koddan okundu, ekranda doğrulanmadı.

### Örnekleme: süre karşılaştırmasını bozan asıl etken

Trace'ler tüm hatalar + başarıların yaklaşık %5'i olarak gelir. Ağırlık düzeltmesi hazır, ama yalnız
Ayarlar > Pipeline'da kip "on" ise çalışır; varsayılan "off" (`sampling_weighted_read.go:387-389`, DECISIONS v0.10.2430).
Yerel deneme (20 milyon uydurma istek, iki tarafta başarı süreleri aynı, hatalar yaklaşık 2 sn):

| | Gerçek p95 | Düzeltmesiz p95 | Düzeltilmiş p95 | Gerçek p50 | Düzeltmesiz p50 |
|---|---|---|---|---|---|
| A (hata %1) | 162 ms | 2.080 ms | 162 ms | 40 ms | 49 ms |
| B (hata %6) | 1.867 ms | 2.164 ms | 1.867 ms | 43 ms | 1.843 ms |

Düzeltmesiz p95 11 katlık farkı yok ediyor; p50 olmayan 37 katlık bir fark gösteriyor. Hataların yavaş olduğu uç bir
örnektir; prod'daki etki ölçülmedi. Ağırlık yalnız kip açıldıktan sonra yazılan span'lerde vardır, eskiler 1 sayılır.

Y2 için ikinci deneme: 8 sakin ve 4 yoğun saat diliminde p95 ortalaması 116 ms, bütün aralığın p95'i 290 ms.

### Yavaş olan

`groupKeyExpr` terfi kolonlarına ve `cluster` kolonuna bakmaz (`spanmetric.go:1451-1512`); süzgeç bakar
(`filterexpr.go:242-292`, `cluster_filter_col.go:59-64`). Yerel, p95, 6 saat:

| Bölme | Bugün | Kolondan |
|---|---|---|
| `cluster` | 1.609 ms / 291,5 MB | 130 ms / 42,6 MB |
| `resource.k8s.cluster.name` | 569 ms / 90,0 MB | 130 ms / 42,6 MB |
| Özel öznitelik (8 değer) | 783 ms / 240,6 MB | 148 ms / 44,6 MB (terfi edilirse) |
| Özel öznitelik, tek servis seçili | 29 ms | |

- Bölünmüş her ham sorgu aralığı iki kez okur (sıralama + seri). A ve B = 4 okuma, önceki dönemle 8.
- Aşama başına sınır 25 sn. İlk bölümü gösterme yok; ya hepsi gelir ya hata.
- Hesapla (ölçüm değil), günde 1 milyar span için saat başına: diziden yaklaşık 14 GB, kolondan 0,7 GB (sıkıştırılmamış).

### Cluster adı nereden geliyor

`cluster` kolonu altı yazıma bakar; ortam adına bakmaz (`repo.go:368-376`). Ortam adı `prod-<cluster>` biçiminde de
gelebiliyor (`docs/rollouts/v2-audit.md` §9.3); düz cluster adı olarak da gelebildiği not edildi. Bu isteklerde cluster boş kalır ve bölme tek boş grup
verir. Ortam adı ayrı ve dar bir kolondur (`deploy_env`), okuması ucuzdur. Cluster kaydında aynı cluster'ın birden çok
adını elle tanımlama zaten var (`internal/thanos/cluster_identity.go:74-97`).

## Seçenekler ve önerilen karar

**Önerilen: Explore'a "A / B farkı" adlı yeni sonuç görünümü.** Bugünkü görünümler aynen kalır.

1. **Akış.** Cluster'a böl, bir satırda A'ya, ötekinde B'ye bas. A ve B herhangi bir öznitelikle de elle seçilir. Sonra
   ikinci bölme: namespace, servis, pod, endpoint ya da başka öznitelik.
2. **Tek cümle.** "B, A'dan 134 ms yavaş. En büyük fark: POST /api/odeme, +760 ms."
3. **Grafik.** Aynı eksende iki çizgi. Grup adına basınca o grubun iki çizgisi.
4. **Tablo.** Grup, A, B, fark, fark %, iki tarafın istek sayısı, iki tarafın trace'leri. En büyük mutlak fark üstte.
   Renk yalnız ±%20 üstünde (bugünkü kural). Az istekli grup sonda, "istek az" yazılı. Tek taraflı grup adıyla söylenir.
5. **Pod.** Pod tek cluster'da çalışır, A ile B eşleşmez. Pod bölmesinde fark yerine en yavaş pod'lar gelir.

**Sunucu.** Yeni uç `GET /api/spans/compare`, kendi dosyasında. Tek taramada iki taraf:

```sql
SELECT <grup> AS gk, <p95If>(…, <A>) AS a, <p95If>(…, <B>) AS b, countIf(<A>) AS na, countIf(<B>) AS nb
FROM spans WHERE time >= ? AND time <= ? AND ((<A>) OR (<B>)) AND <ortak süzgeç>
GROUP BY gk ORDER BY (na >= 20 AND nb >= 20) DESC, abs(b - a) DESC LIMIT 50 SETTINGS max_execution_time = 25
```

(Taslak; ağırlıklı karşılıkları `aggToSQLW`'den gelir, `na` ve `nb` saklanan satır sayısı olarak kalır.) İki ayrı ilk-50
listesi örtüşmeyebilir; tek sorgu bunu çözer ve değer bütün aralığın p95'idir. Tek taramanın kazancı doğruluktur, hız değil:
yerelde iki tarama 132 ms, birleşik 127 ms. Çok değerli öznitelikte bellek kullanımı ölçülmedi.

**Hız için sıra.** (a) Bölme kolondan. (b) Aralık 1 saatten uzunsa önce son 1 saat, sonra tamamı; ekranda "Şimdilik yalnız
son 1 saat" yazar. Ek okuma aralığın son bölümü kadardır; ilk sonuç tahmin değil, o bölümün kendi sonucudur.
(c) Çok kullanılan öznitelik için kolon önerisi, yönetici onayıyla.

**Bakılan, önerilmeyen**

| Seçenek | Neden değil |
|---|---|
| Rastgele örnekleyip hızlı yanıt | Yerelde 6 kat hızlı, ama 200 servisin 117'si listeden düştü, servis p95 hatası %109'a çıktı |
| Trace kimliğine göre örnekleme | Daha az değil, daha çok okudu (342'ye karşı 241 MB) |
| Cluster boyutlu yeni özet tablo | Servis × cluster özeti var. İstek türü ve endpoint içermediği için önce S1 ölçülür |
| JSON kolonu | Hızlı (191-575 ms), ama yazma işlemcisi yaklaşık 8 kat (Map'e göre) ve bütün okuyucular değişir; ayrı deneme |
| Map kolonu, projection | Map hızlanmadı (954 ms). Projection yalnız sorgu metni birebir uyarsa çalıştı |
| Farkı yalnız önyüzde hesaplamak | Dakikalık p95 ortalaması ister (Y2) |

**Metrikten okuma.** Uygulama metrikleri örneklenmez. Cluster, servis ve endpoint sorusunda, etiket varsa en doğru kaynaktır.
Etiketin prod'da olup olmadığı ölçülmedi. Aynı A/B'de bir taraf span, öteki metrik olamaz.

## Dilim planı

Her dilim tek sürüm. S2 bağımsızdır. S3, S4 ve S7 S1'den sonra; S5 S4'ten, S6 S5'ten sonra gelir.

| # | Kapsam | Giriş | Çıkış kanıtı | Risk ve geri dönüş |
|---|---|---|---|---|
| S0 | Prod ölçümü, kod yok (sorgular aşağıda) | Operatör çalıştırır | Üç sorgunun çıktısı | Yalnız okuma |
| S1 | Bölme, süzgeçle aynı sırada kolon kullanır; öneriler doğru kapsamla gelir (Y5); cluster, namespace, pod önerilerde | Yok | Anahtar başına SQL testi, kolon yokken dizi yolu testi; `dev-ch` üstünde aynı sonuç, okunan bayt önce/sonra | Pod boşsa host adı gelir, birkaç grup değişebilir. Kod geri alınır |
| S2 | Y1, Y3, Y4, Y6, Y8, Y9 düzeltmeleri; trace bağlantısı cluster ve ortamı taşır | Yok | Y8 için önce kırmızı test; formül ve etiket testleri; iki temada ekran görüntüsü | Etiket değişince çizgi rengi ve panoya sabitlenen ad değişir |
| S3 | Cluster boşsa ortam adı; kayıttaki eş adlar tek satır | S1, karar 2, S0 | Dolu, boş, `prod-` önekli ve düz ad testleri; bölme, süzgeç ve trace listesi aynı sayıyı verir | Yanlış yazılmış ortam adı cluster gibi görünür; satır "ortam adından" der |
| S4 | `/api/spans/compare`: iki taraf, istek sayıları, toplam grup, ağırlık bilgisi; klasik tabloya da bütün aralığın değeri (Y2) | S1 | İki ayrı sorguyla aynı değer; önbellek anahtarı testi; `dev-ch` EXPLAIN | Ham okuma, 25 sn sınırı. Uç kaldırılır, veri değişmez |
| S5 | "A / B farkı" görünümü, URL'de durum, örnekleme uyarısı, trace'lere iniş | S4, mockup onayı, karar 1 ve 3 | Sıralama ve durum testleri; mockup ile iki temada karşılaştırma; klasik işlev dökümü | Yeni görünüm; kapatılınca bugünkü ekran kalır |
| S6 | Uzun aralıkta önce son 1 saat, sonra tamamı; 25 sn aşılırsa ilk bölüm kalır | S5, karar 4 | Testte sıra ve iptal; `dev-ch`'de ilk yanıt ve toplam okuma | Sıra değişebilir. Kapatılır |
| S7 | Sık bölünen öznitelikler sayılır, yöneticiye kolon önerilir (mevcut 16 sınırı) | S1 | Sayaç testi; öneri DDL'i mevcut üretecinkiyle aynı | Öznitelik başına span'de 0,8-2,1 bayt (yerel). Kolon düşürülür, veri kalır |

Sonraki aday, bu planda değil: "A ile B arasında başka ne farklı?" Bugünkü inceleme yalnız span özniteliklerine bakar,
cluster ya da pod'u hiç söyleyemez (`bubbleup.go:219-230`).

### S0 sorguları (salt okunur, prod)

```sql
-- 1. Cluster adı nerede dolu?
SELECT countIf(cluster != '') AS cluster_dolu, countIf(cluster = '' AND deploy_env != '') AS yalniz_ortam,
       countIf(cluster = '' AND deploy_env = '') AS ikisi_bos, count() AS toplam
FROM spans WHERE time >= now() - INTERVAL 15 MINUTE LIMIT 1 SETTINGS max_execution_time = 25;
-- 2. Kolondan cluster bölmesi ne kadar sürüyor? (S1 sonrasının beklenen hali)
SELECT cluster, count() AS n, quantileTDigest(0.95)(duration) / 1e6 AS p95_ms
FROM spans WHERE time >= now() - INTERVAL 1 HOUR AND kind IN ('server', 'consumer')
GROUP BY cluster ORDER BY n DESC LIMIT 50 SETTINGS max_execution_time = 25;
-- 3. Bugünkü Explore bölmeleri ne okuyor?
SELECT query_duration_ms, read_rows, formatReadableSize(read_bytes) AS okunan
FROM system.query_log WHERE type = 'QueryFinish' AND is_initial_query AND event_time >= now() - INTERVAL 1 DAY
  AND query LIKE '%AS gk%' AND query LIKE '%FROM spans%'
ORDER BY query_duration_ms DESC LIMIT 20 SETTINGS max_execution_time = 25;
```

`cluster` kolonu bulunamadı hatası gelirse kolon o kurulumda yoktur; bu da S1 için gerekli cevaptır.
Örnekleme kipi SQL istemez: Ayarlar > Pipeline, örnekleme ağırlığı kartı.

## Kapsam dışı

- Bütün öznitelikleri ayrı tabloya kopyalamak: prod ölçeğinde reddedildi (`docs/plans/spec-explore-trace-groupby.md:3-5`).
- Trace düzeyinde gruplama: 2026-12-07'de park edildi.
- Hazır soru kartları ve giriş ekranı: kaldırıldı (`Explore.tsx:751-765`).
- B için ayrı zaman aralığı ("A bugün, B dün"): önceki dönem karşılaştırması duruyor; ihtiyaç görülürse S5'ten sonra.
- Kapanmış dakikaları önbelleğe alma: ilk sorguyu hızlandırmaz.

## Operatör kararları

1. **Örnekleme düzeltmesi prod'da açılsın mı?** Seçenekler: kapalı kalsın, önce gölge sonra aç, hemen aç.
   Öneri: önce gölge, dağılım beklendiği gibiyse aç. Açılınca span'den sayılan bütün ekranların sayıları değişir. Cevapsızsa
   S5 yine çıkar, "bu farka güvenmeyin" uyarısı görünür kalır.
2. **Cluster adı boşsa ortam adından alınsın mı; `prod-kume-a` ile `kume-a` tek satır olsun mu?** Öneri: evet, yalnız
   Explore'da ve cluster boşken. Birleştirme yalnız cluster kaydında eş ad yazılıysa yapılır; önek tahminle kesilmez.
   Cevapsızsa S3 bekler.
3. **Yeni yanıt süresi sorgusu yalnız giriş isteklerini mi ölçsün?** Öneri: evet, görünür ve kaldırılabilir süzgeç olarak (Y7).
   Kayıtlı sorgular değişmez. Cevapsızsa S5 bugünkü gibi bütün span'leri ölçer.
4. **Uzun aralıkta önce son 1 saat gösterilsin mi?** Öneri: evet, üstünde yazarak. Cevapsızsa S6 bekler.
