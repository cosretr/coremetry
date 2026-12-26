# Explore: çok boyutlu analiz, A ile B karşılaştırması, hızlı bölme (Faz 0)

2026-12-25, güncelleme 2026-12-26; taban v0.10.2717. Mockup: `docs/frontend/mockups/explore-ab.html`. Ürün kodu değişmedi.

İstek: çok sayıda span'i hızlı sorgulamak, her özniteliğe göre bölüp listelemek, A ve B sorgusunu karşılaştırmak (örnek: cluster'a
göre yanıt süresi); öncelikli boyutlar cluster, namespace, servis, pod, endpoint; "Multidimension analiz gibi olsun". Son isteğin
yorumu teyit edilmedi (karar 1): birkaç boyuta bölme, değere basıp inme, "Fark nereden geliyor?", ölçülerin yan yana durması.

## Özet

Explore bugün birkaç alana birlikte bölebiliyor, ama sonuç tek sütunda `k=v, k=v` metni; değere basıp inilmiyor; A ile B'yi
karşılaştıran tablo yok; "başka ne farklı" incelemesi cluster'ı ve pod'u söyleyemiyor; cluster, namespace ve pod bölmesi hazır
kolonu okumuyor. Hızdan önemli bulgu örnekleme: ağırlık düzeltmesi kapalıysa ya da kuralı eksikse süre karşılaştırması yanlış çıkar.
Sıra: prod'da ölçüm, kolondan bölme, boyut sütunlu tablo ve inme, A/B farkı, "Fark nereden geliyor?". Yeni depolama yok.

## Bugünkü durum

**Yöntem.** Kod okundu; tarayıcı, API ve prod çalıştırılmadı. Yerel sayılar `clickhouse local` ile uydurma veride, iki turda
ölçüldü. Tur 1 (6 milyon span, 6 saat, tek parça, 3 koşunun ortancası): bölme hızı ve örnekleme; örnekleme tablosu ile cluster
bölmesi ayrı bir uydurma veriyle yeniden koşuldu, diğer sayılar koşulmadı. Tur 2 (20 milyon span, 6 saat, 28 parça, 1,4 GB; 4
cluster, 40 namespace, 1.000 servis, 20.000 pod, 15.000 endpoint; hatalar ağırlık 1, başarılar 20): çok boyut ve katkı; makine
yüklüydü, süreler 5 koşunun en küçüğüdür ve 2 kata kadar şaşabilir, okunan bayt ve bellek sabitti. MB = diskten okunan,
sıkıştırılmış bayt. Aşağıdaki sorgu biçimleri ayrıca 200.000 satırlık yerel tabloda yalnız "çalışıyor mu" diye denendi; bu maliyet
ölçümü değildir. Dağıtık kurulum ve prod'daki her şey **ölçülmedi**; yerel sayılar prod maliyetini kanıtlamaz.

### Var olanlar

- Dörde kadar sorgu (A'dan D'ye), formül, süzgeç grupları, bölme, URL ile paylaşım, CSV, satırdan trace'lere iniş
  (`sourceHref.ts:40-104`). Önceki dönem "Önceki" ve "Δ %" sütunlarını getirir (`GroupTable.tsx:129-150`); A ile B için yok. Doğru
  ilk N: sunucu grupları ölçüye göre sıralar, kalanı "Diğer" yapar (`spanmetric_topn.go:327-375`); Explore "Diğer"i çizmez.
- Birkaç alana birlikte bölme: API virgüllü liste alır, sayı sınırı yok (`span_metric.go:57`); SQL anahtarları tek metin dizisine
  katlar (`spanmetric.go:203-229`). Önyüzde tek "Seri" sütunu var, alanın sırası değişmez (`GroupTable.tsx:111`).
- "Yalnız bu" satırın çiftlerini süzgeç yapar; "bunu çıkar" yalnız tek alanlıda (`pivotQuery.ts:12-33`). Sıradaki boyuta geçiş yok.
- "Başka ne farklı" incelemesi yalnız span özniteliklerine bakar; hazır kolonlar (cluster, pod, namespace, servis) girmez
  (`bubbleup.go:221-230, 496-506`). En kötü durum yaklaşık 100 sn, önyüz 60 sn'de keser (`docs/audit/query-reliability.md:14`).
  Servis sayfası cluster başına p95'i hazır özetten okur: `service_env_summary_5m` = servis × cluster × ortam.

### Yanlış ya da yanıltan (koddan okundu, ekranda doğrulanmadı; Y10 yeniden üretilmedi)

| # | Bulgu | Kanıt |
|---|---|---|
| Y1 | Bölünmüş p95'te formül grupları toplar; "A / B" p95 toplamlarının oranı olur | `formulaSeries.ts:19-29` |
| Y2 | "Ort" ve "Δ %" zaman dilimi p95'lerinin ağırlıksız ortalamasından çıkar; AI karşılaştırma araçlarında bu yasak (`DECISIONS.md:789`) | `GroupTable.tsx:91-101` |
| Y3 | A ve B başlıkları aynı yazılır: süzgeç adda yok | `model.ts:307-314` |
| Y4 | Etiket yalnız son parçayı yazar; servis ve cluster ikisi de "name" olur | `model.ts:340` |
| Y5 | Öneri listesi kaynak özniteliğini öneksiz verir; `k8s.cluster.name` seçilince tek boş grup gelir | `SplitByPicker.tsx:73` |
| Y6 | "İlk" kutusu 10 yazar, 50 seri çizilir | `Explore.tsx:825`, `model.ts:146-149` |
| Y7 | "Yanıt süresi" iç ve veritabanı span'lerini de katar | `spanmetric.go:272-299` |
| Y8 | Dakikadaki istek ve Apdex özet yoluna gönderiliyor, orada karşılığı yok. Özet kademesi seçilirse hata beklenir; ham yola düşerse çalışır | `resolverEligibility.ts:33-36`, `metricresolve.go:319-343` |
| Y9 | Süre ve oran ölçüsünde 20'den az isteği olan grup listeden sessizce düşer: sunucu "Diğer"e katar, önyüz ne "Diğer"i ne eşik altı sayısını okur | `spanmetric_topn.go:128-175`, `useExploreQueries.ts:172` |
| Y10 | Grup anahtarı değerleri `\|` ile birleştirir; değerinde `\|` olan iki birleşim çakışır, çok boyutta olasılık artar | `spanmetric.go:249, 480, 673` |
| Y11 | Her düzenleme adresi yerinde değiştirir: tarayıcının Geri düğmesi inmeyi geri almaz, sayfadan çıkar. Süzgeç kalkınca alan bölmeye dönmez | `Explore.tsx:357` |

### Örnekleme: süre karşılaştırmasını bozan asıl etken

Trace'ler tüm hatalar + başarıların yaklaşık %5'i olarak gelir. Ağırlık düzeltmesi yalnız Ayarlar, Pipeline, Gelişmiş kartında kip
"on" ise çalışır; varsayılan "off" (`sampling_weighted_read.go:387-389`, DECISIONS v0.10.2430). İlk turdaki deneme (20 milyon
uydurma istek, başarı süreleri iki tarafta aynı, hatalar yaklaşık 2 sn):
- A (hata %1): gerçek p95 162 ms, düzeltmesiz 2.080 ms, düzeltilmiş 162 ms; gerçek p50 40 ms, düzeltmesiz 49 ms.
- B (hata %6): gerçek p95 1.867 ms, düzeltmesiz 2.164 ms, düzeltilmiş 1.867 ms; gerçek p50 43 ms, düzeltmesiz 1.843 ms.

Düzeltmesiz p95 11 katlık farkı yok ediyor; p50 olmayan 37 katlık bir fark gösteriyor. Uç örnektir (hatalar yavaş); hatalar hızlı
dönüyorsa sapma ters yöne gider. Tur 2'de ortalama süre farkı: düzeltilmiş 4,7 ms, düzeltmesiz 36,5 ms, yalnız başarılılarla 1,8 ms.
Prod'daki etki ölçülmedi. Kipin "on" olması yetmez: kural yoksa her span 1 sayılır (kural collector'daki gerçek orana uymalı,
`docs/operator/tail-sampling-weights.md`); ağırlık yalnız kip açıldıktan sonra yazılan span'lerde vardır; hatalı trace'in başarılı
span'leri de saklanır, yalnız kendi durumuna bakan kural bunları yanlış ağırlıklar. **Az kayıtla p95 oynar** (400 tekrar; fark
yokken p95 farkı, ortanca / 10 denemeden 1'inde en az): taraf başına 20 saklanan kayıtla %32 / %87, 100 ile %17 / %41, 200 ile %13 /
%29, 1.000 ile %6 / %14; bugünkü 20 eşiği yetmez. Y2: 8 sakin ve 4 yoğun dilimde p95 ortalaması 116 ms, bütün aralığınki 290 ms.

### Yavaş olan

`groupKeyExpr` terfi kolonlarına ve `cluster` kolonuna bakmaz, pod adını da diziden okur (`spanmetric.go:1451-1512`); süzgeç kolona
bakar (`filterexpr.go:242-292`, `cluster_filter_col.go:59-64`). `k8s_namespace` ve `k8s_pod` kolonları yalnız 0011 göçü uygulanmış
kurulumda vardır (`migrations/0011_entity_layer.sql:51-57`). Tur 1, p95, 6 saat, bugün → kolondan: `cluster` 1.609 ms / 291,5 MB →
130 ms / 42,6 MB; `resource.k8s.cluster.name` 569 ms / 90,0 MB → 130 ms / 42,6 MB; özel öznitelik (8 değer) 783 ms / 240,6 MB → 148
ms / 44,6 MB (terfi edilirse), tek servis seçiliyken 29 ms. Kazanç öznitelik sayısına bağlıdır: 13 öznitelikli ikinci veride
`cluster` 504 ms / 308 MB, kolondan 108 ms / 64 MB; ilk veride 12, ikincide yaklaşık 5 kat, prod'daki kat ölçülmedi. Bölünmüş her
ham sorgu aralığı iki kez okur (sıralama + seri; doğru ilk N ayarı açıkken, varsayılan açık); her ölçü ayrı sorgu harfidir: p95 +
istek + hata = 6 okuma, A ve B = 4 okuma, önceki dönemle 8. Aşama başına sınır 25 sn; ilk bölümü gösterme yok. Hesapla (ölçüm
değil), günde 1 milyar span, saat başına: diziden yaklaşık 14 GB, kolondan 0,7 GB.

### Çok boyutun maliyeti (tur 2, yerel; 20 milyon satırın tamamı okunur)

| Sorgu | Süre | Bellek | Okunan |
|---|---|---|---|
| 1 boyut (cluster, 4 grup): istek + toplam süre + hata | 310 ms | 16 MB | 362 MB |
| 3 boyut (cluster + servis + endpoint, 60.000 grup), aynı ölçüler | 633 ms | 215 MB | 427 MB |
| Aynı 3 boyut + p95; bugünkü anahtar biçimiyle (metin dizisi) | 759 ms; 1.034 ms | 367 MB; 359 MB | |
| Pod × endpoint (299.913 grup) + p95; 200 değerli öznitelik eklenince (7,86 milyon grup) | 1.190 ms; 8.643 ms | 1.047 MB; 3.898 MB | |
| Beş boyut tek taramada (`GROUPING SETS`), A ve B, p95 yok | 844 ms | 185 MB | 484,5 MB |
| Beş boyut tek taramada: yalnız son 1 saat; tek servis seçili | 161 ms; 38 ms | | 87 MB; 5,9 MB |
| Beş boyut başka yollarla: beş ayrı sorgu art arda; `ARRAY JOIN`; `UNION ALL` (her koşuda tek taramadan yavaş) | 1.973 ms; 1.267-1.341 ms; 2.548 ms | 17-70 MB (beş sorgu) | 1.934,6 MB (beş sorgu) |
| Ağaçta tek düğüm açmak (cluster = X, servise böl), servis süzgeci yokken | 355 ms | | 390 MB (tam okuma) |

- Üç ölçü tek taramadan çıkar; p95 süreyi değil belleği büyütür (grup başına ara durum p95 ile 274, onsuz 36 bayt). Bellek iş
  parçacığıyla da büyür (pod × endpoint: 2 ile 289 MB, 10 ile 1.047 MB); sorgu sınırı 4 GB (`store.go:788-796`).
- Önce toplanabilir ölçüyle sıralayıp p95'i yalnız ilk 50 satıra hesaplamak belleği yarıladı (988 → 480 MB), süre aynı kaldı.
  `max_rows_to_group_by` belleği 460 MB'a indirdi, ama en büyük grupları değil ilk görülenleri tuttu.
- p95 farkına göre sıralama 82-145 saklanan kaydı olan endpoint'leri başa koydu; katkıya göre sıralama 16.925 ve 12.568 kaydı olanı.
  Tek serviste ilk 3 endpoint farkın %90,3'ünü taşıdı; 143 servise yayılmışken hiçbir boyutta ilk 3 değer %20'yi geçmedi.

### Cluster adı kuralı

Operatöre söylenen kural, her yerde aynı: (1) Span'de açık cluster adı varsa o kullanılır (k8s ya da openshift cluster adı;
`cluster` kolonunun baktığı altı yazım, `repo.go:368-376`). (2) Boşsa ortam adı (`deployment.environment.name`, `deploy_env` kolonu)
**bilinen** cluster adlarıyla karşılaştırılır: düz ad, `prod-` + bilinen ad ve bilinen ad + `-prod` olarak; üç biçim
kendiliğinden tek cluster'dır, kimse eş ad yazmaz (sonek: operatör onayı 2026-12-26, S0 ölçümü). (3) Ad tireden bölünmez, önek ve
sonek tahminle kesilmez; eşleşme tam metin eşitliğidir. (4) Eşleşmeyen
değer (örneğin yalnız `prod`) "cluster belli değil" satırında toplanır.

Bilinen adlar iki hazır kaynaktan gelir: cluster kaydı (`system_settings` içinde `thanos_clusters`;
`internal/thanos/cluster_identity.go:74-97`) ve `cluster` kolonunda görülen dolu değerler (`ListClusters`, `repo.go:567`). Kural
okuma anında uygulanır: ad listesi sorguya sabit olarak girer; bölme, süzgeç ve trace bağlantısı aynı ifadeyi kullanır. İfade küçük
yerel tabloda dört durumla denendi (açık ad, düz ad, `prod-` + ad, yalnız `prod`); maliyeti ölçülmedi. Bugün `cluster` kolonu ortam
adına bakmaz. Collector adı ortam adından türetiyorsa kolon dolu, belki `prod-` önekli gelir (`docs/rollouts/v2-audit.md` §9.3);
türetmiyorsa boştur. Hangisi olduğunu S0 söyler.

## Seçenekler ve önerilen karar

**Önerilen: Explore'un sonucu boyut sütunlu tabloyla açılır; A/B ve "Fark nereden geliyor?" aynı tablodan devam eder.** Sorgu
satırları, formül, "yalnız bu" ve "bunu çıkar", süzgeç çipleri, önceki dönem, kayıtlı görünüm ve CSV aynen kalır.

1. **Birkaç boyut birlikte: düz satır.** Birleşim başına bir satır, her boyut kendi sütununda, en çok 3 boyut (sunucuda da), sırası
   değişir. Açılır düzey (ağaç) önerilmiyor: arka uç zaten birleşim satırı, ilk N ve "Diğer" üretiyor; tablo tek taramadır, ağaçta
   her düğüm bir tarama daha ister; ağaç en kötü birleşimi ortalama görünen üst satırın altına saklar; açılır satır Traces'te
   reddedildi. Liste ilk 50 birleşim + "Diğer (N birleşim)"; istek ve hata sayıları alt satırların toplamıdır.
2. **İnme.** Bir değere basınca o değer görünür ve kaldırılabilir süzgeç olur, boyut bölmeden çıkar; bölme boş kalırsa öncelik
   sırasındaki ilk serbest boyut gelir (cluster, namespace, servis, pod, endpoint; servis seçilince namespace, pod seçilince
   cluster, namespace ve servis atlanır). Süzgeç kalkınca boyut bölmeye döner. Geri adım: ekrandaki "Geri" ve tarayıcının Geri
   düğmesi (karar 6). Durum adrestedir: süzgeç ve bölme bugünkü `q` alanlarında, A/B durumu `lib/urlSchema` ile.
3. **A ile B.** Bir satırda A'ya, ötekinde B'ye basılır; ortak değerler süzgece geçer, farklı olanlar A ve B olur; elle de seçilir.
   Üstte tek cümle. Tablo: boyut sütunları, A, B, fark (ms ve %), iki tarafın istek sayısı, hatası ve trace'leri; en büyük mutlak
   fark üstte; renk yalnız ±%20 üstünde (bugünkü kural). Bir tarafta yeterli **saklanan** kaydı olmayan satır sonda, "istek az"
   yazılı ve renksiz: p50 için 20, p95 için 200, p99 için 1.000. Düzeltme açıkken ölçüt etkin kayıt sayısıdır, (Σw)² / Σw²: 150 hata
   + 50 başarı 200 saklanan kayıttır ama 66 kayıt kadar bilgi taşır (yerel benzetim, fark yokken p95 farkı %19 / %51; 200 başarıyla
   %12 / %28). 200 kayıtta bile gürültü %20'yi aşabilir; istek sayıları bu yüzden hep görünür. Tek taraflı satır adıyla söylenir.
   Pod tek cluster'da çalışır: fark yerine her tarafın en yavaş pod'ları gelir.
4. **"Fark nereden geliyor?"** Düğmeyle açılır, sayfa açılışında koşmaz. Beş boyut alt alta, her birinde en çok katkı veren 3 değer
   ve "ilk 3 değer farkın %X'i"; değere basınca oraya inilir. A/B yokken aynı düğme yavaş isteklerin nerede yoğunlaştığını gösterir
   (değerin yavaş isteklerdeki payı eksi bütün isteklerdeki payı; bugünkü incelemenin puanı).
   - Parçalanan ölçüler: toplamlar ve iki toplamın oranı (ortalama süre, eşik üstü istek payı, hata oranı). p50, p95, p99 ve en
     büyük parçalanamaz. p95 yerine eşik = A'nın p95'i ve "eşiğin üstündeki pay": A'da %5, B'de %x.
   - Katkı(v) = pB(v) × (xB(v) − xA) − pA(v) × (xA(v) − xA). p: değerin o taraftaki istek payı; x(v): değerin içindeki ölçü; xA:
     A'nın geneli. Bir boyutta katkıların toplamı xB − xA'dır (tur 2, beş boyutta 4,68 ms = 4,68 ms; eşik üstü payda 0,783 puan).
     İki tarafta da olan değerde: kendi değişti = pB(v) × (xB(v) − xA(v)); trafik kaydı = (pB(v) − pA(v)) × (xA(v) − xA).
   - Az istekli değerler atılmaz (toplam bozulur), tek "Diğer" satırında toplanır. Tek taraflı değer "yalnız B'de" diye yazılır;
     hepsi tek taraflıysa (cluster'a karşı cluster'da pod: tur 2'de 10.000'de 10.000) katkı yerine "ortak değer yok" yazılır.
   - Boyutlar tek puanla sıralanmaz; ince boyut her zaman daha çok açıklıyor görünür. İlk 3'ün payı her boyutta küçükse cümle "fark
     tek bir yerde toplanmıyor" der. Katkı farkın yerini söyler, nedenini söylemez; A ile B yer değişince işaretler döner.
5. **Ölçüler yan yana.** Tek tarama istek sayısını, toplam süreyi, hata sayısını ve eşik üstü sayıyı verir; p95 yalnız listede kalan
   satırlar için hesaplanır. Düzeltme kapalıyken sayılar "saklanan istek" yazılır ve hata oranı yerine hata sayısı gösterilir (karar
   7): hataların tamamı saklanır, payda örneklenmiştir (emsal: "Hata nerede", DECISIONS v0.10.2388). Etiket varsa oran örneklenmeyen
   uygulama metriğinden gelir; etiket prod'da var mı, ölçülmedi. Aynı A/B'de bir taraf span, öteki metrik olamaz.

**Sunucu.** İki yeni okuma, her biri kendi dosyasında. `GET /api/spans/compare` tablo içindir; B verilmezse tek nüfus:

```sql
-- 1. adım, aday seçimi: yalnız toplanabilir ölçüler, tek taramada iki taraf (w: düzeltme açıksa sample_weight, değilse 1)
SELECT (<k1>, <k2>, <k3>) AS gk, countIf(<A>) AS na, countIf(<B>) AS nb, sumIf(w, <A>) AS ia, sumIf(w * duration, <A>) AS ta, …,
       multiIf(na >= 200 AND nb >= 200, 0, (na = 0 AND nb >= 200) OR (nb = 0 AND na >= 200), 1, 2) AS sinif, count() OVER () AS toplam_grup,
       sum(ia) OVER () AS toplam_ia, … -- her toplanabilir ölçünün genel toplamı: "Diğer" satırı = genel toplam − listedekiler
FROM spans WHERE time >= ? AND time <= ? AND ((<A>) OR (<B>)) AND <ortak süzgeç> GROUP BY gk
ORDER BY sinif, <sınıf 0: katkının büyüklüğü; 1: dolu tarafın toplam süresi; 2: na + nb> DESC, gk LIMIT 50 BY sinif LIMIT 150 SETTINGS max_execution_time = 25
-- 2. adım, p95: aynı WHERE; gk IN (<ilk adımın anahtarları>) AS listede; <p95If>(…, <A>), <p95If>(…, <B>)
--    GROUP BY listede, if(listede, gk, <boş>) WITH TOTALS LIMIT 151 SETTINGS max_execution_time = 25
--    (listede olmayanlar tek "Diğer" satırına katlanır, bugünkü ilk N yolu gibi; TOTALS cümledeki genel p95'tir)
```

(Sınıf 0 iki tarafta da yeterli, 1 tek taraflı, 2 az kayıtlı; her sınıfın kendi 50 satırı var. Tek `LIMIT 50` yerelde 5.000 istekli
tek taraflı grubu düşürdü, bu biçim düşürmedi. `na`, `nb` eşik içindir: düzeltme kapalıyken saklanan satır sayısı, açıkken etkin
kayıt sayısı (`sumIf(w, <A>)² / sumIf(w * w, <A>)`); gösterilen istek sayısı ağırlıklı olandır. Satırlar + "Diğer" her zaman üst
toplamı verir, çünkü "Diğer" çıkarmayla bulunur. Aday katkıyla seçildiği için p95'i çok ayrışan ama az trafikli satır ilk 50'ye
girmeyebilir; inince görünür. Tek taramanın kazancı doğruluktur, hız değil: iki ayrı ilk-50 listesi örtüşmeyebilir; tur 1'de iki
tarama 132 ms, birleşik 127 ms.)

- **`GET /api/spans/contribution`.** Önce iki tarafın toplamları ve eşik (A'nın p95'i), sonra beş hazır kolon üstünde tek `GROUP BY
  GROUPING SETS` taraması: değer ve taraf başına saklanan satır, ağırlıklı istek, toplam süre, eşik üstü sayı, hata sayısı; p95
  durumu taşımaz. Satırın hangi boyuta ait olduğunu `grouping()` söyler: boş değer gerçek bir değerdir (cluster belli değil), boş
  kolondan anlaşılmaz. Sorgu aralıkla sınırlıdır, boyut başına en çok katkı veren 50 değeri alır (`LIMIT 50 BY`, sonra `LIMIT 250`,
  `max_execution_time = 25`); kalanlar toplamdan çıkarılıp "Diğer" olur. Prod'daki dağıtık tabloda `GROUPING SETS` çalışmazsa
  sınırlı eşzamanlı beş sorguya düşülür (okunan bayt yaklaşık 4 kat). Önbellek 60 sn; anahtar iki süzgecin, aralığın, eşiğin ve
  boyut listesinin özetidir.
- **Dağıtık kurulum.** Her düğüm bütün grupların ara durumunu sorguyu alan düğüme yollar; `LIMIT` ve sıralama birleştirmeden sonra
  çalışır, ilk N düğümlere itilemez. Çok değerli alanda (pod, endpoint) bellek ve ağ yükü büyür; ölçülmedi. Önlemler: en çok 3
  boyut, önce toplanabilir ölçü, geniş okumada p95 yok. S4 bellek sınırı koyar, aşılınca yarım liste değil açık hata verir.
  Pencere toplamı, `LIMIT BY`, `WITH TOTALS` ve `GROUPING SETS` + `grouping()` yalnız yerel tek tabloda denendi. Dağıtık tabloda
  bugün koşan biçim pencere işlevini dış alt sorguda tutar (`spanmetric_topn.go:336-348`); yeni sorgular da öyle yazılır.
- **Depolama.** Bu plan yeni depolama istemez: yeni tablo, kolon, özet tablo ya da `system_settings` anahtarı yok. Okunanlar ham
  `spans` ve hazır kolonlarıdır (`cluster`, `k8s_namespace`, `k8s_pod`, `service_name`, `name`, `deploy_env`, `sample_weight`);
  cluster kuralı bilinen adları mevcut cluster kaydından okur, eş ad yazılmaz; görünüm durumu adreste, kayıtlı görünüm mevcut
  `saved_views` içinde, önbellek mevcut Redis'te durur. `k8s_namespace` ve `k8s_pod` kolonu yoksa S1 dizi yoluna düşer; 0011 göçü bu
  planın işi değildir. Tek istisna S9: kolon ekler, ayrı onay ister.

**Bakılan, önerilmeyen.** Rastgele örnekleme: yerelde 6 kat hızlı, ama 200 servisin 117'si listeden düştü, servis p95 hatası %109'a
çıktı. Trace kimliğine göre örnekleme: daha çok okudu (342'ye karşı 241 MB). Cluster boyutlu yeni özet tablo: servis × cluster özeti
var; istek türü ve endpoint içermediği için önce S1 ölçülür. JSON kolonu: hızlı (191-575 ms), ama yazma işlemcisi yaklaşık 8 kat
(Map'e göre) ve bütün okuyucular değişir; ayrı deneme. Map kolonu hızlanmadı (954 ms); projection yalnız sorgu metni birebir uyarsa
çalıştı. Farkı yalnız önyüzde hesaplamak: dakikalık p95 ortalaması ister (Y2). Açılır düzey ve p95 farkına göre seçim: yukarıda.

## Dilim planı

Her dilim tek sürüm. S2 bağımsızdır. S3, S4 ve S9 S1'den sonra; S5 S4'ten, S6 S5'ten, S7 ve S8 S6'dan sonra gelir.

| # | Kapsam | Giriş | Çıkış kanıtı | Risk ve geri dönüş |
|---|---|---|---|---|
| S0 | Prod ölçümü, kod yok (sorgular aşağıda) | Operatör çalıştırır | Altı sorgunun çıktısı | Yalnız okuma |
| S1 | Bölme, süzgeçle aynı sırada kolon kullanır (cluster, namespace, pod dahil); öneriler doğru kapsamla gelir (Y5); sunucuda en çok 3 boyut; anahtar ayırıcı düzeltmesi (Y10) | Yok | Anahtar başına SQL testi, kolon yokken dizi yolu testi; `dev-ch` üstünde aynı sonuç, okunan bayt önce/sonra | Pod boşsa host adı gelir, birkaç grup değişebilir. Kolon sarmalayıcı tabloda yoksa dizi yolu kalır, hız kazancı olmaz. 3'ten çok alanlı kayıtlı sorgu ilk 3'e iner; önce kaç tane olduğu sayılır. Kod geri alınır |
| S2 | Y1, Y3, Y4, Y6, Y8, Y9 düzeltmeleri; trace bağlantısı cluster ve ortamı taşır | Yok | Y8 için önce kırmızı test; formül ve etiket testleri; iki temada ekran görüntüsü | Etiket değişince çizgi rengi ve panoya sabitlenen ad değişir |
| S3 | Cluster adı kuralı: boşsa ortam adı bilinen adlarla eşleşir, eşleşmeyen "cluster belli değil" | S1, karar 3, S0 | Dolu, boş, `prod-` önekli, düz ad, yalnız `prod` ve tireli ad testleri; bölme, süzgeç ve trace listesi aynı kümeyi gösterir | `cluster` kolonunun kendisi `prod-` önekli geliyorsa aynı eşleme ona da uygulanır mı: S0 böyle değer gösterirse sorulur. Kayıtta olmayan cluster eşleşmez. Kod geri alınır |
| S4 | `/api/spans/compare`: en çok 3 anahtar, ölçü seti tek yanıtta, isteğe bağlı B, toplam grup, ağırlık bilgisi; klasik tabloya da bütün aralığın değeri (Y2) | S1 | İki ayrı sorguyla aynı değer; tek taraflı ve az kayıtlı satır testi; önbellek anahtarı testi (boyut sırası değişince aynı anahtar); iki parçalı kümede çok değerli alanla bellek ölçümü; `dev-ch` EXPLAIN | Ham okuma, aşama başına 25 sn. Uç kaldırılır, veri değişmez |
| S5 | Boyut sütunlu tablo ve inme: sütunlar, sıra değişimi, değere basınca süzgeç + sıradaki boyut, geri adım (Y11), üç ölçü yan yana, "Diğer" satırı | S4, mockup onayı, karar 1, 4, 6, 7 | Toplam testi (alt satırlar üst satırı verir); inme ve geri adım testleri; mockup ile iki temada karşılaştırma; klasik işlev dökümü | Yeni görünüm; kapatılınca bugünkü ekran kalır |
| S6 | "A / B farkı" görünümü, adreste durum, örnekleme uyarısı (kip kapalı, kural yok ya da aralık kipin açılışından önce başlıyor), trace'lere iniş | S5, karar 2 | Sıralama ve durum testleri; mockup ile iki temada karşılaştırma | Yeni görünüm; kapatılır |
| S7 | "Fark nereden geliyor?": `/api/spans/contribution` ve panel; A/B yokken yavaş istek yoğunlaşması | S6, S0'ın 4. ve 5. sorgusu, karar 8 | Katkı toplamı = fark testi (beş boyut); tek taraflı, ortak değersiz ve az istekli değer testleri; `GROUPING SETS` yoksa beş sorgu yolu testi; `dev-ch`'de süre, bellek, okunan bayt | Açılışta bir ham tarama daha; düğmeyle açılır, 60 sn önbellek. Ham endpoint adı kimlik taşıyıp listeyi parçalayabilir; hazır `op_group` varsa o kullanılır (`spanmetric.go:1466-1474`), yeni sadeleştirme kuralı yazılmaz. Uç ve panel kaldırılır |
| S8 | Uzun aralıkta önce son 1 saat, sonra tamamı; ekranda "Şimdilik yalnız son 1 saat" yazar (tahmin değil, o bölümün kendi sonucu; ek okuma o bölüm kadar); 25 sn aşılırsa ilk bölüm kalır | S6, karar 5 | Testte sıra ve iptal; `dev-ch`'de ilk yanıt ve toplam okuma | Sıra değişebilir. Kapatılır |
| S9 | Sık bölünen öznitelikler sayılır, yöneticiye kolon önerilir (mevcut facet ayarı, en çok 16; `trace_facets.go:38`) | S1, ayrı onay | Sayaç testi; öneri DDL'i mevcut üretecinkiyle aynı; yazma süresi kolondan önce/sonra | Yazma yükü artar: kolon ve dizini her span yazımında hesaplanır, prod etkisi ölçülmedi. Disk: öznitelik başına span'de 0,8-2,1 bayt (yerel). Dış dağıtık kurulumda betiği operatör elle koşar, pod'lar yeniden başlar; eski veri diziden okunmaya devam eder. Kolon düşürülür, veri kalır |

### S0 sorguları (salt okunur, prod; her sorgunun sonuna `SETTINGS max_execution_time = 25` eklenir)

```sql
-- 1. Cluster adı nerede dolu?
SELECT countIf(cluster != '') AS cluster_dolu, countIf(cluster = '' AND deploy_env != '') AS yalniz_ortam, countIf(cluster = '' AND deploy_env = '') AS ikisi_bos, count() AS toplam FROM spans WHERE time >= now() - INTERVAL 15 MINUTE LIMIT 1;
-- 2. Cluster'ı boş span'lerde hangi ortam adları var? (kuralın eşleyeceği değerler)
SELECT deploy_env, count() AS n FROM spans WHERE time >= now() - INTERVAL 15 MINUTE AND cluster = '' GROUP BY deploy_env ORDER BY n DESC LIMIT 30;
-- 3. Kolondan cluster bölmesi ne kadar sürüyor? (S1 sonrasının beklenen hali)
SELECT cluster, count() AS n, quantileTDigest(0.95)(duration) / 1e6 AS p95_ms FROM spans WHERE time >= now() - INTERVAL 1 HOUR AND kind IN ('server', 'consumer') GROUP BY cluster ORDER BY n DESC LIMIT 50;
-- 4. Beş boyut tek taramada çalışıyor mu? (S7'nin sorgu biçimi; `hangi` satırın boyutunu söyler; `AS gk` 6. sorgunun bulması için)
SELECT grouping(cluster, k8s_namespace, service_name, k8s_pod, name) AS hangi, cluster, k8s_namespace, service_name, k8s_pod, name AS gk, count() AS n, sum(duration) AS t FROM spans WHERE time >= now() - INTERVAL 15 MINUTE AND kind IN ('server', 'consumer') GROUP BY GROUPING SETS ((cluster), (k8s_namespace), (service_name), (k8s_pod), (name)) ORDER BY n DESC LIMIT 8 BY hangi LIMIT 40;
-- 5. Pod ve endpoint çeşitliliği (bellek ve ağ yükünü bu belirler; `uniq` yaklaşık sayar, durumu sınırlıdır)
SELECT uniq(k8s_pod) AS pod, uniq(name) AS endpoint FROM spans WHERE time >= now() - INTERVAL 1 HOUR AND kind IN ('server', 'consumer') LIMIT 1;
-- 6. Bugünkü Explore bölmeleri ve 4. sorgu ne okudu?
SELECT query_duration_ms, read_rows, formatReadableSize(read_bytes) AS okunan, formatReadableSize(memory_usage) AS bellek FROM system.query_log WHERE type = 'QueryFinish' AND is_initial_query AND event_date >= yesterday() AND event_time >= now() - INTERVAL 1 DAY AND query LIKE '%AS gk%' AND query LIKE '%FROM spans%' AND query NOT LIKE '%query_log%' ORDER BY query_duration_ms DESC LIMIT 20;
```

Kolon bulunamadı hatası o kolonun kurulumda olmadığını gösterir; bu da S1 için gerekli cevaptır. `system.query_log` düğüme özeldir:
6. sorgu her düğümde ayrı koşulur ya da `clusterAllReplicas('<küme>', system.query_log)` yazılır. Örnekleme kipi ve kuralları SQL
istemez: Ayarlar, Pipeline, Gelişmiş, "Upstream sampling weight" kartı (yönetici). İlk beş sorgu küçük yerel tabloda çalıştı,
altıncı yalnız ayrıştırıldı; hiçbiri prod'da koşulmadı.

## Kapsam dışı

- Bütün öznitelikleri ayrı tabloya kopyalamak: prod ölçeğinde reddedildi (`docs/plans/spec-explore-trace-groupby.md:3-5`). Trace
  düzeyinde gruplama: 2026-12-07'de park edildi. Hazır soru kartları ve giriş ekranı: kaldırıldı (`Explore.tsx:751-765`). Kapanmış
  dakikaları önbelleğe alma: ilk sorguyu hızlandırmaz.
- B için ayrı zaman aralığı ("A bugün, B dün"): önceki dönem karşılaştırması duruyor; ihtiyaç görülürse S6'dan sonra.
- Açılır düzeyli tablo ve 3'ten çok boyut; p95'in kendisini parçalara ayırmak; boyutları tek puanla sıralamak; nedeni kendiliğinden
  söylemek; panele beş boyut dışındaki öznitelikleri katmak (bugünkü "başka ne farklı" incelemesi olduğu gibi kalır).

## Operatör kararları

1. **"Çok boyutlu analiz" bu dört şey mi; çok boyut düz satır mı olsun?** Birkaç boyuta birlikte bölme, inme, "Fark nereden
   geliyor?", ölçüler yan yana. Öneri: evet; açılır düzey değil düz satır. Cevapsızsa S5 ve S7 bekler.
2. **Örnekleme düzeltmesi prod'da açılsın mı?** Öneri: önce kuralları yaz ve gölgeye al, dağılım beklendiği gibiyse aç. Açılınca
   span'den sayılan bütün ekranların sayıları değişir. Cevapsızsa S6 yine çıkar, "bu farka güvenmeyin" uyarısı görünür kalır.
3. **Cluster adı kuralı nerede başlasın?** Kural yukarıdaki gibi. Seçenekler: yalnız Explore ve onun trace bağlantısı; cluster
   okuyan bütün yüzeyler. Öneri: önce Explore, diğer yüzeyler ayrı iş. Cevapsızsa S3 yalnız Explore için çıkar.
4. **Yeni yanıt süresi sorgusu yalnız giriş isteklerini mi ölçsün?** Öneri: evet, görünür ve kaldırılabilir süzgeç olarak (Y7).
   Kayıtlı sorgular değişmez. Cevapsızsa S5 bugünkü gibi bütün span'leri ölçer.
5. **Uzun aralıkta önce son 1 saat gösterilsin mi?** Öneri: evet, üstünde yazarak. Cevapsızsa S8 bekler.
6. **İnme adımı tarayıcı geçmişine yazılsın mı?** Bugün Geri sayfadan çıkar (Y11). Öneri: yalnız inme adımları yazılsın, diğer
   düzenlemeler bugünkü gibi kalsın. Cevapsızsa geri adım yalnız ekrandaki "Geri" ile yapılır.
7. **Düzeltme kapalıyken span'den hata oranı yerine hata sayısı mı gösterilsin?** Öneri: evet, yalnız yeni tabloda; oran etiket
   varsa metrikten gelir. Cevapsızsa yeni tablo bugünkü oranı uyarıyla gösterir.
8. **Düzeltme kapalıyken "Fark nereden geliyor?" süreyi yalnız başarılı isteklerden mi hesaplasın?** İkisi de yanlıdır (tur 2: 4,7
   ms yerine 36,5 ve 1,8 ms). Öneri: yalnız başarılılar, üstünde yazarak. Cevapsızsa bütün isteklerle, uyarıyla.
