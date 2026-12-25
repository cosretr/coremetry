# Host'lar listesi ve host sayfası: plan (2026-12-25)

Durum: **onaylandı** (operatör, 2026-12-25). Mockup: `docs/frontend/mockups/hostlar-sayfasi.html` (çift tıkla açılır).

| Dilim | Durum |
|---|---|
| 1 bellek toplamı, tek tazelik sınırı · 2 pod satırı → pod sayfası, yedeğiyle · 3 pod cümlesi | yapıldı |
| 4 liste: cümle, arama, süzgeç, birleşik hücre, Kolonlar | yapıldı; "dikkat isteyenler üstte" (karar 3) dilim 7'den buraya alındı |
| 5 node sayfası · 8 sunucu sayfası · 9 pod ayrıntıları | yapıldı; node cümlesindeki pod sayısı dilim 7'de |
| 6 listede pod sayıları Thanos'tan (karar 2) | **ertelendi**: prod maliyeti ölçülmedi |
| 7 listede yeniden başlama, CPU sınırı, bellek artışı, Linux sunucu diski | **yapılmadı**; cümle ve "?" bunu söyler |
| Node: servis başına istek/sn ve p95, başlıkta bölge | **yapılmadı**: pod özeti (`entity_seen_5m`) bütün span'leri sayar ve yüzdelik taşımaz, tabloda span/sn, hata % ve ortalama var. Bölge etiketi node kaydına alınmıyor; "toplanmayanlar"da yazar |
| Karar 6 (durmuş havuz ve dolu disk Problem açsın) | bu planın dışında, ayrı iş |

Kaynak: kod okuması. Prod'daki metrik adları, seri sayıları ve Thanos süresi **ölçülmedi**; mockup tarayıcıda bakılmadı.

**Hedef:** sayfa önce "sorun var mı, ne, ne zamandır" der; her sayının kime ait olduğu (pod, node, sunucu) yanında yazar.

**Veri kararı (operatör):** pod ve cluster sayıları önce Thanos'tan. Orada yoksa uygulamanın kendi metriklerinden
(VictoriaMetrics); yalnız bu yedek durumda sayının yanında "uygulamadan" yazar.

## 1. Memory'deki gariplik

Evet, bugün /hosts'tan açılan pod grafikleri VictoriaMetrics'ten, uygulamanın kendi metriğinden geliyor. Java'da bellek
havuz başına ayrı seridir; biz toplamı değil **en büyük havuzu** gösteriyoruz (`last` → `max(last_over_time)`,
`internal/vmetrics/promql.go`). Tırmanan ya da testere dişi çizen grafik tek bir havuz olabilir. Bu fotoğraflara uyuyor;
o pod'ların `jvm.memory.used` gönderdiği prod'da doğrulanmalı. Doğru toplansa bile bu sayı podun belleği değildir:
podun belleği Thanos'tan gelir. Düzeltme dilim 1 ve 2'de.

Yeni sayfada tek ana sayı podun belleğidir. Uygulamanın ölçtüğü sayı ona bağlanır: "JVM 1,4 GiB · podun 1,7 GiB'ının
içinde"; JVM bölümünde "heap 1,2 + heap dışı 0,2 = 1,4". "Havuz" sözcüğü yalnız IIS uygulama havuzu için kalır.

## 2. Karşılaştırma

| Dynatrace'te var | Bizde bugün | Yeni sürümde |
|---|---|---|
| Pod "Physical host" yazıyor | Liste (yayınlanmadı) pod / node / sunucu ayırıyor; sayfa ayırmıyor | Liste ve sayfa aynı türü söyler. Fiziksel / sanal bilgisi veride yok, yazılmaz |
| Durum cümlesi yok | Yalnız durmuş IIS havuzu ve dolu disk notu | Her sayfa tek cümleyle açılır; liste neyin denetlendiğini de söyler |
| Problem impact süzgeci, "No problems" | Host listesinde yok; pod sayfasında şerit var | Servisinde açık Problem olan host "Dikkat"te yazar, süzgece, sayıya ve sıraya girer; her sayfada tek satır. **Eksik kalan:** Problem'in host alanı yok (yalnız servis ve pod). Durmuş havuz ve dolu disk Problem açmaz, bildirim göndermez (karar 6) |
| Tek kutuda kategori süzgeci | Süzgeç ve arama yok | Tür, "Dikkat isteyen", "Veri göndermeyen", cluster; arama host, servis, node, namespace, cluster. **Yok:** etiket (listede etiket inmiyor), Monitoring mode (karşılığı yok). İşletim sistemi "Tür"de yazar ve aranır, ayrı süzgeci yok |
| Bellek "%10 / 5 GiB", kimin olduğu belirsiz | Üç ayrı kolon; pod'da sınır yok | Tek hücre: "%68 / 2,5 GiB sınır". Sınır yoksa node'un payı: "210 MiB sınırsız, node %0,1" |
| Pod sayfasında node'un belleği ve diski | Uygulama `system.*` gönderirse node sayısı "host" diye çıkabiliyor | Pod sayfasında yalnız podun sayıları; node bir tık ötede |
| "1.44k, showing 1k" | Sessizce kesilebiliyor | Kesildiyse cümlede yazar |
| Pod → node → servis → trace bağı yok | Host sayfasında yalnız servis bağı | Yol adlarıyla: Cluster › Node › Namespace › Deployment › Servis; trace bağı servis satırında |
| Bellek eğilimi yorumsuz | Yorumsuz | "En az 6 saattir artıyor, sınıra ~8 saat; o zaman uygulama yeniden başlatılır" / "inip çıkıyor, birikme yok" |
| Disk boş alanı | Windows'ta GB; node'da yalnız yüzde | Node'da da GB ve yaklaşık dolma süresi |
| Availability %0, "--", boş bölümler | "bayat" rozeti ile "2 dk önce görüldü" yan yana | Boş bölüm gizli; toplanmayanlar altta tek satır |
| 12+ eşit bölüm + "Scroll to" | 4-9 blok | Cümle, sayılar, 1-5 bölüm; gerisi kapalı |
| Süreç CPU'su %0,002 (node'un payı) | Süreç CPU'su, paydası yazmıyor | Payda hücrede: "%30 / 1 çekirdek". Süreç listesi yok |
| Konteyner CPU / bellek / throttling | Var, ama /hosts'tan ulaşılmıyor | Pod satırı oraya açılır; konteyner başına bellek eklenir |
| IOPS, disk gecikmesi | Okunmuyor | Windows'ta disk gecikmesi; Linux / node'da yok |
| Yük 1/5/15, CPU dökümü, bağlantı listesi, SLO, host sahibi | Yok | **Yapılmıyor**: veri ya da host bağı yok |

## 3. "Dikkat" ne demek

Pencereler sabittir, sayfadaki zaman seçiciye bağlı değildir. Liste ve sayfa aynı kuralı kullanır.

| Not | Koşul | Kaynak | Dilim |
|---|---|---|---|
| Servisinde açık problem | Pod'u yazılı Problem yalnız o pod'a, servis Problem'i servisi çalıştıran host'lara | Açık Problem listesi | 4 |
| IIS havuzu durmuş; Windows diski ≥ %85 | son 15 dk | var (`/api/hosts/attention`) | 4 |
| Node hazır değil / baskı / cordon; kök disk ≥ %85 | şimdi | inen node satırı | 4 |
| Veri kesildi | liste ve sayfada tek tazelik sınırı | son görülme | 4 |
| Pod yeniden başladı | son 15 dk | dedektör; OOM'suz olan için 1 sorgu | 7 |
| CPU sınırına takılıyor | dedektörün penceresi | dedektör sonucu | 7 |
| Bellek artıyor | son 6 saat, ≥ %20 ve ≥ 100 MiB | dedektör sonucu (varsayılan açık) | 7 |
| Linux sunucu diski ≥ %85 | son 15 dk | yeni sorgu | 7 |

- **Hücre:** boş = denetlendi, sorun yok. "—" = denetlenemedi, nedeni ipucunda. İkisi asla aynı görünmez.
- **Cümle kapsamını söyler.** Dilim 7'ye kadar: "3 sunucu ya da node dikkat istiyor. Pod'larda yalnız açık problemlere
  bakıldı." Kaynak düştüyse: "kume-b okunamadı, 412 pod denetlenmedi". İlgili dedektör kapalıysa o da yazar.
- Bir servis Problem'i onlarca pod'u işaretleyebilir. Cümle bu yüzden "kendi sorunu olan" ile "servisinde açık problem
  olan" host'ları ayrı sayar.
- Sayı, dikkat / tür / node okumaları bitince ya da düştüğü belli olunca yazılır. Satırlar ilk tam çizimden sonra
  kendiliğinden yeniden sıralanmaz.
- "Dikkat isteyen"in yanındaki tek ipucu denetlenenleri ve eşikleri sayar.

**Bellek cümlesi (pod sayfası).** Kendi sabit penceresi: son 6 saat. Artış yalnız bütün pencereye yayılıyorsa söylenir,
bu yüzden metin hep "en az 6 saattir". Sızıntı dedektörünün kuralı ve büyüme tabanları yeniden kullanılır (`leakRule`
bugün `internal/ml` içinde kapalı, ortak yere taşınır). Pencerede yeniden başlama ya da eksik veri varsa cümle susar.
"İnip çıkıyor" için en az 3 tam tur gerekir. Seçili aralığı kullanamayız: aynı kuralı kopyalayıp denedim, 15 dakikalık
pencerede 30 dakikalık testere dişi 30 başlangıcın 15'inde, 60 dakikalık 60'ın 45'inde "artıyor" çıktı; 6 saatte ikisi de 0.

**Eski değer güncel gösterilmez.** Süreç CPU / belleği tazelik sınırından eskiyse "— son veri 16 dk önce" yazar
(durmuş havuzun süreci gibi). `HostServiceRow.LastSeen` zaten geliyor, bugün gösterilmiyor.

**Öteki pod'larla kıyas** yalnız aynı cluster ve namespace içindedir.

## 4. Bugünkü işlevler nereye gidiyor

| Bugün | Yeni yeri |
|---|---|
| Host, Tür, Dikkat, Sunucu · küme, Servisler (+N ve ipucu) | Aynı; "Sunucu · küme" adı "Nerede" |
| CPU % | Aynı kolon, yanında payda |
| Memory + Mem % | Tek "Bellek" kolonu, yüzdeye göre. Sınırsız pod node'un payıyla sıralanır; payı bilinmeyen yüzdelerin ardında bayta göre, hiç verisi olmayan en sonda. Bayta göre sıralama "Kolonlar › Kullanılan bellek" |
| Total mem, Zone | "Kolonlar" menüsü. Namespace ve node ağı da burada (ikisi de iniyor, bugün gösterilmiyor) |
| Status + Last seen | Tek "Durum" kolonu; node'da hazır / hazır değil / baskı / cordon |
| Kolon sıralama ve genişlik, `?range`, `?s_hosts`, eski `?host=` | Aynı |
| Node kartı, "bu adda N pod var", okunamayan kaynak notu | Aynı; kaynak notu ayrıca üst cümlede |
| Host sayfası: OS, bölge, kaynak, son görülme | Başlık satırı ve "Teknik ayrıntı". Pod'da OS rozeti çıkar (node'un ya da imajın OS'u) |
| Şu an karoları, IIS tabloları ve grafikleri, diskler | Sunucu sayfası; en önemli iki IIS grafiği açık, ötekiler kapalı bölümde |
| CPU ve bellek grafikleri, host + süreç çizgisi | Aynı; toplam bellek kesik çizgi |
| Bellek % grafiği | Ayrı grafik kalkar: toplam çizgisi bellek grafiğinde, yüzde karoda (karar 4) |
| Disk / ağ grafikleri, Windows sayaçları | Kapalı bölümler |
| Olay günlüğü ("Göster" ile okunur) | Aynı davranış, kapalı bölüm |
| Süreç CPU / bellek servis başına | Sunucuda aynı tablo; pod'da "Uygulamanın ölçtüğü" sütunları |
| Servis › Sunucu sekmesi, sunucu seçici, grafik yakınlaştırma, `?at=` | Aynı, dokunulmaz |
| Node sayfası: servis, pod × servis, gecikme, etiketler | Aynı; üstüne cümle, problem satırı, disk, kapasite, en çok kullanan pod'lar |

**Pod sayfası (`PodPage.tsx`).** Genel dışındaki 7 sekme, üstteki istek / hata / süre şeridi, ortam ve kaynak seçici, Trace'ler /
Loglar düğmeleri aynı kalır. Genel sekmesi ve başlık değişir:

| Bugün | Yeni yeri |
|---|---|
| Sekmelerin üstündeki açık problem şeridi | Aynı yerde; problem yoksa "Bu pod'un servisinde açık problem yok" |
| Başlık sayıları: CPU, bellek, yeniden başlama, ayakta kalma | İlk üçü karo; ayakta kalma başlık satırında |
| Ekip, cluster, namespace, yığın menüsü, "servise dön" bağı | Aynı; cluster ve namespace ayrıca yolda |
| "Trace göndermiyor" ve "artık görünmüyor" uyarıları | Aynı, cümlenin altında |
| Kimlik zinciri | Üstteki adlı yol |
| Durum sözcüğü (Sağlıklı / Dikkat / Sorunlu) | Başlık satırı; cümleyle aynı kuraldan, çelişemez |
| Durum cümlesi | Yeni cümle; eski gerekçeleri (bekliyor, OOM, yer yok) de söyler |
| Kubernetes durumu (phase), hazır konteyner | Hazır konteyner başlıkta; phase "Teknik ayrıntı", sorunluysa cümlede |
| Yeniden başlama, node, iş yükü | Karo; yol |
| İlk görülme, imaj sürümü | "Teknik ayrıntı" |
| Belleğin öteki pod'lara oranı | Cümlede ve grafikte öteki pod'ların çizgisi; oran "Öteki pod'lar" bölümünde |
| CPU / bellek sınır yüzdesi | Karolar |
| CPU ve bellek grafikleri, istek / sınır çizgileri, restart işaretleri | Aynı |
| Servisler tablosu: açılan endpoint satırı, yan panel, kardeş oranı | Aynı; iki "Uygulamanın ölçtüğü" sütunu eklenir |
| Konteynerler | Aynı; bellek eklenir |
| Son 3 olay + "bütün olaylar" | Aynı |
| CoSRE'ye sor | Başlık düğmesi |
| "Giden" kartı | **Kalkıyor mu?** Bugün hep boş ("doğrulanmalı" yazıyor), veri okumuyor (karar 7) |

## 5. Veri ve maliyet

| İhtiyaç | Durum | Beklenen maliyet |
|---|---|---|
| Arama, süzgeç, birleşik bellek, namespace, node ağı / diski / kapasitesi | Var, zaten iniyor | Ek sorgu yok |
| Açık Problem'ler listede | Uç var (`/api/problems?status=open`) | 1 önbellekli okuma; tavana çarparsa cümlede yazar |
| **Tek podun yeri** | `/api/hosts/kinds` bütün filoyu okur ve anahtarı aralığa bağlı; sayfada kullanılmaz | `Resolver.PodsNamed`, host başına küçük uç; anahtar host, aralık değil. Birden çok eşleşmede yer yazılmaz |
| **Pod sayfası** | Bugün bütün cluster'ın pod listesini okuyor: 14 sıralı sorgu, 6 sn bütçe; CPU / bellek ilk 500, sınır / durum / restart sıralanmamış 1000 seri. Kesilen pod cümlesini ve sınırını kaybeder | Aynı uç, `podRe` = tam pod adı (hazır, tam eşleşir): sorgu başına 1-2 seri. Namespace listesi yalnız "Öteki pod'lar" açılınca |
| Bellek cümlesi | Yeni, Thanos | 1 aralık sorgusu, tek pod, 6 saat, 1 dk adım (361 nokta), 5 dk önbellek. Artış kuralı 5 dk'ya indirilmiş seride |
| Yedek grafikler (Thanos'ta yoksa) | Var (`/api/hosts/detail`) | Bugünkü host sayfası okuması, yalnız Thanos boşsa |
| JVM heap yüzdesi | Yeni; bugünkü pay heap dışını da sayabilir | 2 sorgu (heap kullanılan, heap sınırı) |
| **Listede pod CPU / bellek / sınır** | Yeni, Thanos | Cluster başına 3 sorgu; 2.000 pod için ~8.000 seri. `WorkerQuery` (POST, 50.000 seri), 60 sn önbellek, listeyi bekletmez |
| Listede pod dikkat notları | Dedektör sonuçları ClickHouse'da | 1 küçük okuma. OOM'suz yeniden başlama: cluster başına 1 sorgu |
| Linux sunucu diskleri listede | Yeni | 1 VictoriaMetrics sorgusu, 50'şer adlık parçalar |
| Konteyner başına bellek, öteki pod çizgisi, pod ağ grafiği | Yeni | Bölüm başına 1 sorgu, tek iş yükü ya da tek pod |
| Node: en çok kullanan pod'lar | `NodeTopPodsQuery` **olduğu gibi kullanılamaz**: namespace süzgeci yok, node yüzdesi döner | 3-4 sorgu, tek node: çekirdekle ilk 5, bellekle ilk 5, bu pod'ların sınırları. Süzgeç argümanı şart; sınama: dışlanan namespace hiç görünmez |
| Node diski: GB, eğilim | Yeni; bugün yalnız yüzde geliyor | 2 sorgu, tek node |
| Windows disk gecikmesi | Ajan gönderiyor (koddan çıkarım; adı prod'da doğrulanmalı) | 2 sorgu, tek sunucu |

**Listenin bugünkü sessiz tavanları.** Hiçbiri sayfada görünmüyor: metrik başına 1000 seri (`promapi.MaxSeriesParsed`);
CPU'ya göre ilk 2000 satır (`foldHostRows`, `MergeHostSystem`, ClickHouse yolu); span'den pod dizini 5000; susmuş host 200;
disk notu 500 sunucu. Satır tavanı en düşük CPU'yu, yani **susmuş host'ları önce atar**.

## 6. Dilimler (her biri tek başına yayınlanır)

1. **Bellek doğru görünsün.** Toplama kuralı kaynağa bağlanır: `jvm.memory.used` ve `process.runtime.jvm.memory.usage`
   toplanır, ötekiler aynı kalır. Düz `sum` olmaz: sorgu katmanında "son değerlerin toplamı" yok, eklenir. Uygulama yeniden
   başlayınca biten örnek ile yeni örnek aynı kovada iki kez sayılmaz; aynı anda yaşayan iki JVM ise toplanır. Kapsam:
   liste, susmuş host okuması, servis tablosu, grafik. ClickHouse okuyucuları (`hosts.go`, `service_instances.go`) değişmez:
   metrikler yalnız VictoriaMetrics'te. Adı "JVM belleği"; yüzde yalnız heap için. Liste ve sayfanın "bayat" kuralı birleşir;
   pod adı altında `system.*` "host" diye çizilmez. Sınama: iki havuz, yeniden başlama çakışması, JVM + .NET aynı host'ta.
2. **Pod satırı pod sayfasını açsın, yedeğiyle birlikte.** Yeri kesin pod `/pod`'a gider; eski host adresi bağ verir.
   Thanos'ta seri yoksa ya da okunamadıysa sayfa uygulamanın CPU ve belleğini çizer ve bunu söyler. Yedek blok ortaktır:
   cluster'ı kayıtlı olmayan pod bugünkü sayfada kalır ama "Bu bir pod; hangi cluster'da olduğu bilinmiyor" diye açılır.
   Ayrı yayınlanamaz: yoksa yalnız span'den bilinen pod bugünkü grafiklerini kaybeder. Sayfa tek pod okumasına iner.
   Sınama: yalnız span'den bilinen pod + boş Thanos; ilk 500'ün dışında kalan pod. *(Karar 1, 7)*
3. **Pod cümlesi.** Bellek artıyor / inip çıkıyor, problem satırı. Sınama: 20, 30 ve 60 dakikalık testere dişi.
4. **Liste: arama, süzgeç, birleşik hücre, Kolonlar, kapsamını söyleyen cümle.** Önce tavanlar: ortak sabit büyütülmez, bu
   okumaya kendi tavanı verilir; yanıt gövdesine `total` ve `truncated` girer, cümlede yazar. Satır atılacaksa susmuş ve
   dikkat isteyenler kalır. Sınama: 300'ü susmuş 2.500 host. *(Karar 4)*
5. **Node sayfası.** Cümle, problem satırı, kök disk, kapasite; ardından en çok kullanan pod'lar ve disk eğilimi. Pod'ların
   sayısı ("41 pod'dan 2'si") dilim 7'yle gelir.
6. **Listede pod sayıları Thanos'tan.** Önce prod ölçümü, sonra açılış kararı. *(Karar 2)*
7. **Listede pod ve Linux disk notları; tam cümle; dikkat isteyenler üstte.** *(Karar 3, 5)*
8. **Sunucu sayfası.** Yeni sıra, kapalı bölümler, eski süreç değeri kuralı, disk gecikmesi. Disk / ağ grafikleri CPU verisi
   olmadan da görünür. *(Karar 6 ayrı iş)*
9. **Pod ayrıntıları.** Konteyner başına bellek, öteki pod'ların çizgisi, ağ grafiği. Kalan süre, sınırı en erken dolan
   konteynere göre yazılır (o zamana kadar pod toplamına göre, dedektörle aynı).

Her dilimde TR + EN metin, 10 sn'den sık yenileme yok, düşen kaynak yalnız kendi alanını boş bırakır.

## 7. Operatör kararları

| # | Soru | Öneri |
|---|---|---|
| 1 | Pod satırı `/pod` sayfasını açsın mı? | Evet. Yeri belirsiz pod bugünkü sayfada kalır ve bunu söyler |
| 2 | Pod sayıları liste açılışında Thanos'tan okunsun mu? | Önce ölç. Soğuk okuma 1 sn altındaysa evet; değilse arka planda dakikada bir toplanır, liste hazırı okur |
| 3 | Varsayılan sıra dikkat isteyenler mi, bugünkü gibi CPU mu? | Dikkat isteyenler üstte, içinde CPU; pod'lar da denetlenince (dilim 7). Kullanıcının kendi sırası korunur |
| 4 | Bölge ve toplam bellek "Kolonlar" altına insin, ayrı bellek % grafiği kalksın mı? | Evet; değerler kaybolmaz |
| 5 | Listede "bellek artıyor" notu bildirim de açsın mı? | Hayır, yalnız ekranda. Bildirim kuralları değişmez |
| 6 | Durmuş IIS havuzu ve dolu disk Problem açıp bildirim göndersin mi? | Evet, ayrı iş olarak; bugün gece kimse haberdar olmaz. Bildirim metni ayrıca onaya gelir |
| 7 | Pod sayfasındaki hep boş "Giden" kartı kalksın mı? | Evet |
