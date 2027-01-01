# Problem motoru v2 — tasarım (Faz 0, inceleme sonrası)
Tarih 2026-12-30 · taban `origin/main` 5efe9e4b5 · yalnız kod ve belge okundu; test, sorgu, derleme, benzetim, tarayıcı bu oturumda KOŞMADI. Girdi: dört keşif dosyası ve iki bağımsız inceleme (29 bulgu; kod dayanakları yeniden okundu, sonuç §10).
Yollar `internal/` köküne göre. "Ölçülmedi" = prod'da ya da testte sayısı alınmadı. "Öneri" = gölgede ölçülmeden kesinleşmez. Kodlayan ajan yalnız bu belgeyi okur: §8'deki imzalar ve dosya sınırları bağlayıcıdır.

## 0. Karar özeti
| Seçenek | Ne | Ödünleşim |
|---|---|---|
| A. Yamala | Bugünkü üreticilere kapı ve süzgeç eklemeye devam | En ucuz. Aynı yol altı kez denendi (`api/inbox.go:1422-1437`); sorun süzgeç değil model |
| B. Her şeyi sıfırdan | Tespit dahil yeni kod | Testli saf çekirdekler (5'te 3 kuralı, takvim, bağ kuralları) boşa gider; aylar sürer |
| **C. Önerilen** | Olay sözleşmesi + yeni birleştirme, kök neden, yaşam döngüsü, öncelik çekirdeği. Tespit kuralları taşınır, eski üreticiler önce olay kaynağı olur | Geçiş boyunca iki motor yan yana; kısa süre kod ikizliği |

Hedef: bir arıza = bir Problem. Başlığı düz cümle; kök neden varlığı, etkilenenler ve zaman çizgisi belli; gürültü yok. Dört katman: **ölçüm** (1 dk örnek) → **olay** (bir varlıkta bir ölçünün sapması; başı ve sonu var) → **Problem** (birbirine bağlı olaylar) → **bildirim** (Problem başına). Dedektör yalnız olay üretir; Problemi, kökü, önceliği ve bildirimi tek çekirdek belirler. Bugün her üretici dördünü de kendi yapıyor.

## 1. Bugünkü motorun kusurları
1. **Exception hep açık, anomali kapalı.** Exception yolları mutlak eşikli ve hep çalışır; anomali üreten ML'in ana anahtarı kod varsayılanında kapalı (`chstore/ml_settings.go:363`). Prod değeri ölçülmedi.
2. **Tek arıza çok satır.** Birleşme yalnız üç aileyi kapsar (`chstore/problem_owner.go:72-93`). Exception, kural, fırtına, dış kaynak kümeye giremez (`evaluator/problem_graph.go:133-150`).
3. **Kümeleme yalnız görünüm.** Bildirim tutması kod sabitiyle kapalı (`chstore/problem_graph_enforce.go:31`); her üye ayrı bildirim yoluna girer. 50 çağıranlı DB arızasında koddan türetilen sayı 50 bildirim; ölçülmedi.
4. **Hub kuralı ters.** Ortak bağımlılığı 20'den çok servis çağırıyorsa bağ kurulmaz (`evaluator/problem_graph.go:26,302`). En büyük arızada birleşme yok.
5. **Çağrı bağı kanıt istemez.** Çağrı kenarı ve 30 dk yakınlık yeter; bağımlılık kanıtı ölçülür ama şart değil (`evaluator/problem_graph.go:272-279`).
6. **İki kök neden motoru, çelişir.** Graf kökeni deploy'u ilk sıraya koyar (`evaluator/problem_graph_origin.go:155-184`). Hipotez deploy'a 0,80, yayılıma 0,70 verir (`correlator/hypothesis.go:50,58`) ve hata yoksa yayılım üretmez (`correlator/propagation.go:100`): yavaşlamaya kör.
7. **Bağımlılık özne değil.** DB üç ayrı adla anılır (`chstore/identity.go:378-386`, `ml/dependency.go:61`); eşleşme kesin eşitlik (`evaluator/problem_graph.go:211-235`). HTTP bağımlılığında hata oranı hiç ölçülmez (`ml/dependency.go:60`).
8. **İki öncelik, ikisi de etkiye bakmıyor.** Liste exception dışını P3'e zorlar (`api/inbox.go:1148`). Hatasız serviste %1 hata doğrudan P1 olur (`ml/svc_shadow.go:113,134`); etkilenen istek sayısı sorulmaz.
9. **Kimlik sabit, geçmiş eziliyor.** Kimlik `anomaly-auto:svc:<servis>` (`ml/svc_shadow.go:516-518`), tablo `ORDER BY id` (`chstore/store.go:3235`): ikinci arıza birincinin satırının üstüne yazar.
10. **Sessiz kapsama tavanları, sınama zemini yok.** 15.000 seri anahtarı dolunca yeni seri sessizce atılır (`ml/trace_red.go:42,501`); bağımlılık olayları dedektör başına günde 200'de kesilir (`chstore/ml_settings.go:365`, `ml/change_point.go:232-242`). Aşılıp aşılmadığı ölçülmedi. Ham seriden tek Probleme giden yolu koşan test yok.

## 2. Hedef davranış
### 2.1 Olay sınıfları (ağırdan hafife)
| Sıra | Sınıf | Örnek | Tek başına Problem açar mı |
|---|---|---|---|
| 1 | İzleme kesildi | Veri alımı durdu, VM ya da bir cluster'ın Thanos'u yanıt vermiyor | Evet, kaynak × cluster başına tek kayıt; yalnız o kapsamdan beslenen olaylar dondurulur |
| 2 | Erişilemezlik | Hazır pod yok, sonda düştü, dış kaynak yoklaması, host servisi durdu | Evet; teyit beklemez |
| 3 | Hata | Hata oranı artışı, bağımlılık hatası, OOM ya da çökme döngüsü | Evet |
| 4 | Yavaşlama | Yanıt süresi, bağımlılık gecikmesi, Kafka lag | Evet |
| 5 | Kaynak | CPU kısma, GC, heap, havuz, disk, node baskısı | Hayır; istisna: disk dolmak üzere, kapasite kritik |
| 6 | Özel | Kullanıcı kuralı, SLO, watcher | Evet, kendi yolundan; kök neden analizi almaz |
| 7 | Bilgi | Deploy, rollout, exception grubu, log şablonu, yük değişimi | Hayır; açık Probleme kanıt olur |

Problem içindeki en ağır olayın sınıfını alır. Sınıf ve öncelik yalnız yükselir (Davis ile aynı; "P1 yapışkan" kararıyla uyumlu).
### 2.2 Ortak tespit kuralı
- **Pencere ve eşik:** 1 dakikalık örnek; son 5 dakikanın en az 3'ü ihlal ve en yeni dakika da ihlal (`ml/impact_rule.go:111-161`). Eşik = `max(alt sınır, taban × göreli, taban + mutlak)` (`impact_rule.go:74-79`).
- **Hata ölçülerinde üç şart birlikte:** (1) 5'te 3 ihlal; (2) 5 dakikalık havuz oranı ≥ eşik; (3) havuzdaki başarısız istek sayısı, tabandan beklenene göre tek kuyruk Poisson p < 1e-6 (öneri). Neden: bugünkü hata kuralında havuz da güven de yok (`impact_rule.go:63`; havuz yalnız yanıt süresinde, `:201-213`). Elle hesap: 100 istek/dk, taban %2 (eşik %3) → tek dakikanın eşiği aşma olasılığı 0,32; "5'te 3 ve en yenisi" her dakika 0,13 olasılıkla sağlanır. İnceleme benzetimi (bu oturumda yeniden koşmadı) arızasız seride servis başına günde 8–21 olay, üç şartla 30 günde 0 buldu. Bedel: 20 istek/dk ve taban %2'de açılış havuzda ≥ 13 başarısız istek ister, 100 istek/dk'da ≥ 29; daha küçük artış o hacimde görülmez.
- **Oynak seri:** dakikadan dakikaya oynayan sağlıklı hata oranında Poisson yanlıştır (benzetim: sigma 0,3–0,8 oynaklıkta 7 günde her seri Problem açtı). Güven şartı, serinin kendi son 3 günlük 5 dakikalık havuzlarından ölçülen fazla oynaklıkla negatif binoma genişler: varyans = E + oynaklık × E², oynaklık 0–1. Sapma tabandan ölçülür, yani taban kestirim hatası da girer. 250 havuzdan az geçmiş varsa oynaklık bilinmiyor sayılır ve Poisson kalır. Geçmişteki bilinen arıza dönemlerini okuyucu çıkarır (Faz 2). Yalnız hata ölçülerinde var; yanıt süresinin oynaklığı ölçülmedi, kapsanmadı.
- **Aralıklı arıza:** 5'te 3 kuralı "2 dk bozuk, 3 dk sağlam" düzenini hiç görmez. İkinci yol: son dakika ihlal, pencerede ≥ 2 ihlal, ve art arda iki 5 dakikalık havuzun ikisi de eşik, asgari başarısız istek ve güven şartını sağlıyor. Kararı 10 dakikalık kanıt ister.
- **Taban:** haftanın saatine göre q50 bandı (`ml/baseline_band.go:43`, tablo `ml_baseline_obs`); yoksa 21 günlük takvim sınıfı × saat medyanı. En az 20 taban örneği yoksa göreli kural susar, servis "öğreniyor" sayılır; yalnız mutlak kural çalışır: havuzda hata ≥ %20 ve ≥ 30 başarısız istek (karar 4).
- **Durum bildirimi:** kaynak her tikte her olay için dört durumdan birini söyler: sürüyor, temiz, ölçülemedi, kapandı. Partide hiç gelmeyen olay "ölçülemedi" sayılır; yokluk temizlik değildir.
- **Kapanış:** 5 ölçülmüş temiz dakika. Ölçülmemiş dakika ne ihlal ne temiz; yük kapısına takılan yüksek dakika da öyle. Hata ölçüsünde, serinin olağan oynaklığıyla açıklanabilen (p ≥ 0,001) yüksek dakika temiz sayılır: tek başarısız istek ne kapanışı ne teyidi bozar.
- **Kaynak:** yalnız örneklemesiz metrik (VM, Thanos). Collector başarılı trace'lerin %5'ini gönderdiği için span'den oran hesaplanmaz (`docs/anomaly/detector-roles-audit.md:562`). Metrik yoksa motor "ölçülemedi" der, span'e düşmez.
- **Davis'ten ortak fark:** taban 7 gün yerine 21 gün ve takvim sınıflı (hafta içi, hafta sonu, resmî tatil). 15 dakikalık ikinci pencere yok; yerine havuz, güven şartı ve teyit (§3.1 adım 5) var.
### 2.2a Ağır arızanın hızlı yolu (2027-01-01)
Yalnız hata ölçülerinde. Dizi üç dakika sürmüş, etkisi P1 ölçüsünde (§2.5) ve rastlantıyla açıklanamıyorsa iki dakikalık teyit beklenmez (`detect/fast.go`). İki ağır dakika görülünce üçüncüsü bir dakika erken okunur (`problemdetect/early.go`); gelmemiş ölçüm "0 hata" sayılmaz, dakika yeniden istenir. Tik dakika sınırından 3 sn sonra koşar.

| Parça | Önce | Şimdi |
|---|---|---|
| İhlal dakikaları | 3 | 3 |
| Veri gecikmesi | 2 | 1 (yalnız üçüncü ağır dakika erken okunur) |
| Teyit | 2 | 0 |
| **Toplam, medyan / en kötü** | **7 / 8 dk** | **4 / 5 dk** |

Üç dakikadan kısa ağır arıza Problem açmaz; geçmişe bildirimsiz tek satır düşer. Ek sorgu yoktur: erken okuma o dakikanın sırasını öne alır.
### 2.2b Az trafikte süren hata (2027-01-01)
Dakikada 12 istekte %5 hata, 5 dakikada en az 5 hata kapısını hiç geçemez ve saatlerce görünmez kalırdı. 30 dakikalık toplam da karar verir (`detect/steady.go`): üç 10 dakikalık dilimin her biri eşiğin üstünde, en az 10 başarısız istek, en az 6 dakikada hata, olağana göre p < 1e-6, son 5 dakikada hata var. Kapanış beklenen 15 hatalık sessizlik ister (5–30 dk). Bedel: bu arızalar 15–40 dakikada açılır.
### 2.3 Sinyal kuralları
| Sinyal · özne | Kaynak | Eşik (taban üstü) | Asgari hacim | Rol | Davis'ten fark ve neden |
|---|---|---|---|---|---|
| Yanıt süresi · servis, endpoint | VM giriş histogramı | Medyan ≥ 1,5× VE +100 ms, YA DA p90 ≥ 2× VE +1 sn; havuz yüzdeliği de eşiğin üstünde | 10 istek/dk; endpoint ayrıca servis yükünün ≥ %1'i | Açar | Sayılar aynı. Havuz şartı tek yavaş isteği eler |
| Hata oranı · servis, endpoint | Aynı. Başarısız = 5xx, gRPC 2/4/12/13/14/15, span ERROR | ≥ max(%1, 1,5×, +1 puan); üç şart (§2.2) | 10 istek/dk VE havuzda ≥ 5 başarısız istek | Açar | Davis örneği mutlak 0 puan. Bizde alt sınır ve güven şartı: sabit %2 hatalı sağlıklı servis Problem olmaz |
| Yük düşüşü · servis | VM istek sayısı | Beklenenin ≤ %50'si, 5 dk; taban ≥ 100 istek/5 dk ve ≥ 7 gün | — | Kanıt (karar 4). Açık Problemi olan serviste kapanışı durdurur, önceliği bir kademe artırır | Davis açar. Bizde servis sessizliği bilerek kapalı |
| Yük artışı · servis | Aynı | Beklenenin ≥ %200'ü, 5 dk | — | Kanıt; batch profilinde hiç değerlendirilmez (`ml/batch.go:115`) | Davis'te de isteğe bağlı |
| Kafka lag · tüketici servis × topic | VM `kafka_consumer_records_lag_max`; broker tarafı `kafka_consumergroup_lag` varsa o (`api/metric_chart_templates.go:136`) | lag ≥ max(1.000, 2× taban) VE (tahmini erime > 10 dk YA DA artış ≥ 10 dk sürüyor). Erime = lag ÷ (tüketim − üretim hızı); hız yoksa son 10 dk eğimi. "Azalıyor" = dakikada ≥ %2 düşüş. Erime süresi art arda iki dakikada da > 10 dk olmalı (tepede tek dakikanın hızı yanıltır); süren artış sayılmaz, eğer hız biliniyor, lag 10 dk'lık tüketimin altında ve pencerede tepesinden ≥ %20 inmişse | — | Açar | Davis'te hazır eşik yok. 1.000 tabanı operatör kararı, kalır. 10 dk'da eriyen gece dalgası olay değildir |
| Tüketici ölçümü kesildi · aynı özne | Aynı seri | Seri ≥ 10 dk yok VE son lag > 0 | — | Açar (karar 10). Batch profilinde ve broker metriği varken yalnız kanıt | Yeni. Tüketici ölürse istemci metriği kesilir; lag büyür ama görünmez |
| DB · veritabanı örneği | VM `db_client_operation_duration`, çağıran tarafından | Hata ≥ %1 (üç şart); p95 ≥ 2× VE +100 ms | 10 çağrı/dk, ≥ 5 hata | Çağıranda bağımlılık olayı (açar). DB'nin kendi olayı ve kök adaylığı §3.2 B-ORTAK ile | Davis DB servisini kendi tabanıyla ölçer. Bizde DB ajanı yok |
| DB kapasite, yavaş SQL | VM alıcı gauge'ı; CH ifade özeti | %85 uyarı, %90 kritik; 1 sn, 5 sn | ≥ 20 yürütme | Kapasite kritik: açar (P3). SQL: kanıt | Sabit eşik; Davis önerisiyle aynı |
| Dış bağımlılık · hedef host | VM `http_client_request_duration` | Hata ve süre: servis kuralıyla aynı | 10 çağrı/dk, ≥ 5 hata | Açar; çağıranın girişi 200 dönse de. Kök olarak adıyla gösterilir | Davis dış servisi kök göstermez. Hata oranı bugün ölçülmüyor: yeni (Faz 2) |
| İş yükü · ayakta değil, OOM, çökme döngüsü | Thanos hazır pod, restart ve neden | 15 dk içinde ≥ 10 dk hazır pod yok → erişilemezlik. Öncelik servise etkisinden: olağan istekleri kesilen ya da bağlı servisi bozulan P1, isteği süren servis P2, telemetrisi olmayan uygulama P3; telemetri göndermeyen namespace (platform) yalnız kanıt (`detect.Reached`, 2027-01-01). 30 dk'da ≥ 3 kill ya da pod'ların ≥ %50'si → hata. Tek kill → P3 | — | Açar (karar 5) | İlki Davis önerisiyle aynı. OOM Davis'te uyarı; bizde operatör kararı 2026-11-26 (`ml/pod_oom.go:7-43`) |
| Node, host | Thanos `kube_node_*`; VM ajan | Node hazır değil: 20 dk içinde ≥ 10 dk; üstünde aynı anda bozuk ≥ 2 varlık (servis ya da çağıranlarında hatası görünen hedef) varsa 5 dk içinde ≥ 3 dk. CPU > %95 ya da bellek > %90: 3/5 dk. Disk boş < %3 ya da 24 saatte doluyor | — | Hazır değil ve disk: açar. CPU, bellek: kanıt | Node dedektörü bugün yok: yeni |
| Host servisi, IIS havuzu | VM ajan, `server_logs` | Servis ≥ 10 dk duruk (üstünde bozuk ≥ 2 varlık varsa 5 dk içinde ≥ 3 dk); 15 dk'da ≥ 3 çökme | — | Açar | Bildirimsizlik kararı korunur (`evaluator/evaluator.go:657-659`) |
| Kaynak baskısı · iş yükü, servis × pod | Thanos; VM (JVM, .NET) | CPU kısma: 30 dakikanın ≥ 25'inde ≥ %50. GC duraklama ≥ 3 sn, 5 dk; GC payı ≥ %25; GC sonrası heap ≥ %90; havuz ≥ %90 ve bekleyen > 0 | — | Kanıt; kök nedeni yalnız §3.3 K-KAYNAK şartlarıyla. Tek başına açmaz (karar 5) | Mevcut kritik eşikler (`chstore/runtime_alerts.go:36-47`) |
| Sonda, dış kaynak yoklaması | Monitor, yoklayıcı | 3 başarısız yoklama | — | Açar, P1 | Aynı |
- Davis sütunundaki sayılar Dynatrace'in örnek değerleridir; resmî varsayılan doğrulanamadı (keşif C §4.2).
- Yalnız kanıt olan ek ölçüler: 4xx oranı (3× VE +5 puan), yavaş istek payı (3× VE +2 puan), bellek artışı (6 saatte ≥ %20 ve ≥ 100 MiB).
- Kapanış istisnaları: iş yükü ve node 10 temiz dakika; OOM son kill'den 30 dk sonra; sonda ilk başarılı yoklamadan 5 dk sonra; kapasite 2 puan histerezis.
- Batch servis (profil `ml/profile.go:99`, ad kuralı yedek): yük değerlendirilmez; hata oranı ve süre değerlendirilir. Servis sessizliği dedektörü kapalı kalır.
### 2.4 Exception'ın rolü
Exception bilgi olayıdır, **Problem açmaz**. Açık Problemin etkilenen servislerindeki yeni ya da artan gruplar o Probleme kanıt olarak bağlanır (en çok 5, artışa göre). Ömür boyu sayaç hiçbir karara girmez. Problem açan üç dar durum:
- **Ölçüm körlüğü yedeği:** servisin giriş metriği yok VE grup yeni ya da geri dönmüş VE patlama var (≥ 100/dk ve ≥ 1.000 toplam). Başlık "hata oranı ölçülemiyor" der.
- **Altyapı-ölümcül tip** (`chstore/fatal_exception.go:40-42`): 5 dk'da ≥ 3 oluşum. Bugün tek oluşum yetiyor (karar 6).
- **Fırtına:** 10 dk'da yeni grup görülen servis sayısı ≥ max(8, son 7 günün aynı saatindeki 10 dakikalık sayının 3 katı) VE en az 2 kat patlama. Servislerinin ≥ %50'si açık bir Problemin üyesiyse o Probleme kanıt; değilse tek "çok serviste yeni hata" olayı (hata, P2). Olağan hız ölçülmedi.
### 2.5 Öncelik: tek değer, etkiye göre
Liste ve bildirim aynı değeri okur. Sayılar öneri; dayanak bildirim etki tabanlarıdır (5 dk'da 30 başarısız istek, %1; `chstore/notify_policy.go:148-155`).
- **P1:** erişilemezlik; ya da 5 dk'da ≥ 300 başarısız istek ve hata oranı ≥ %5; ya da ≥ 30 başarısız istek ve oran ≥ %50 (az trafikte tam kesinti); ya da medyan ≥ 3× ve ≥ +1 sn ve ≥ 300 istek/5 dk; ya da güçlü bağla bağlı ≥ 5 servis ve toplam ≥ 300 etkilenen istek/5 dk. Zayıf bağlı üye sayıma girmez.
- **P2:** Problem açan diğer hata, yavaşlama ve lag. **P3:** yalnız kaynak ya da tek OOM kökenli; servis belirtisi yok.
- Serviste açık yük düşüşü olayı varken (istek gelmiyorsa hata oranı ölçülemez; durum kötüleşmiştir) öncelik bir kademe artar.

## 3. Birleştirme ve kök neden
### 3.1 Adım işlevi (saf)
```
Adım(durum, şimdi, parti{olaylar, körKapsamlar}, topoloji):
 1 OLAY   sürüyor → açık aynı (varlık, ölçü) varsa uzat. Yoksa: son 10 dk'da kapanan aynısı var VE sahibi Problem kapanmamış (ya da olay
          sahipsiz) ise onu yeniden aç (titreme); değilse yeni olay, yeni başlangıç
          temiz | kapandı → kapat (bitiş, neden). ölçülemedi ya da partide yok → dokunma; 3 saat sonra "ölçülemedi" notuyla kapat
          kör kapsam (kaynak × cluster) → o kapsamın açık olayları donar: kapanmaz, yeni karar üretmez. Başka kapsamlar etkilenmez
 2 BAĞ    her yeni olay e için adaylar: aynı varlık, dikey komşu, çağrı komşusu (en çok 64) üzerindeki açık ya da son 5 dk'da kapanmış olaylar
          her aday a için Bağ(e, a) → (kural, güçlü | zayıf) ya da adlı ret (§3.2)
          e bağımlılık olayı ve hedefi çözülmüşse hedef X'in çağıran kümesine girer; B-ORTAK kademesi sağlanınca X sentetik varlık olur
 3 KÜME   bağ yok → e açar türdense yeni Problem (durum: analiz), değilse sahipsiz olay (kayıtlı, Problem yok)
          bağ var → e sıralamadaki ilk Probleme üye: güçlü bağ > zayıf bağ; sonra e'nin çağırdığı taraf; sonra en erken başlayan
            yaş istisnası: Problem 90 dk'dan yaşlı VE e açar VE (e başka varlıkta YA DA e'nin sınıfı o varlığın üye sınıflarından farklı ya da
            ağır) → yeni Problem, eskisine "ilgili" bağı. Aynı sınıfın uzaması üye kalır
          e birden çok Probleme bağlıysa çiftler tek tek denenir; iki Problem ancak iki şart birlikte sağlanırsa birleşir:
            (a) kökleri aynı varlık, ya da birinin kökü ötekinin kökünü geçerli bir bağla çağırıyor
            (b) bağ güçlü, ya da iki Problem de "analiz" durumunda (zayıf bağ duyurulmuş iki Problemi birleştirmez)
            sağlanmazsa: iki Problem "ilgili" olur, e ötekinde yalnız "etkilenen" görünür. Ortak çağıran köprü değildir
          iki dip kuralı: iki Problemde de çağıranlarının hedef gösterdiği, kendisi kimseyi suçlamayan ayrı bir varlık varsa ve aralarında
            çağrı yolu ya da bozuk ortak host yoksa birleşmez, olay sırası ne olursa olsun. Bir hedef kendi Problemini açınca yalnız onun
            yüzünden bozuk olan çağıranlar oraya geçer; ikisine de bağımlı çağıran üye kalır, ötekinde etkilenen görünür
          birleşmede en erken başlayan kalır (eşitlikte küçük kimlik); öteki "birleşti → kalan"
 4 ÖZET   değişen her Problem: başlangıç = en erken üye; sınıf = en ağır üye; kök = KökSeç; öncelik yalnız artar; başlık = Cümle
 5 DURUM  analiz → açık: erişilemezlik hemen. Ötekiler TEYİT bekler: açar olaydan sonra 2 ölçülmüş dakika gelince karar verilir;
          açar üyelerin hepsinde son 2 ölçülmüş dakika temizse Problem "geçici" olur (açılmaz, bildirilmez; olay kayıtta kalır)
          son dakika ihlalse açılır; yalnız son dakika temizse bir dakika daha beklenir. İhlaller 7 dk'dan uzun aralığa yayılmışsa ya da aynı
          varlık ve ölçü son 10 dk'da bir kez geçici sayılmışsa temiz dakikalar elemez, Problem açılır
          olay doğalı 5 dk olmuş ve hâlâ karar yoksa açılır (veri kesildiyse susmak yerine bildirmek). Sayaç tabanlı kurallarda (OOM,
          çökme, yoklama) temiz dakika sayacı kapanış şartı dolana kadar 0'dır: teyit onları elemez, yalnız bekletir
          açık → kapalı: bütün üyeler kapalı ve üstünden 10 dk geçti. Serviste açık yük düşüşü olayı varken kapanmaz (en çok 3 saat)
 6 ÇIKTI  işlemler: Aç, Güncelle, ÖncelikArttı, KökDeğişti, Birleşti, Kapandı, Geçici. Bildirim kararı ayrı saf işlev (§3.4); çağıran kabuk
```
### 3.2 Bağ kuralları
| Kural | Koşul |
|---|---|
| B-AYNI | Aynı varlıkta başka ölçü. Bağlanır; 90 dk yaş istisnası §3.1 adım 3 |
| B-DİKEY | Pod → iş yükü → servis; servis → node ya da host. **Node "hazır değil":** o node'da olay veren ≥ 2 servis ya da `PodShare` ≥ %50. **Node CPU ya da bellek:** yalnız servisin o node'daki pod'unda pod düzeyi olay varsa ya da `PodShare` ≥ %50 (bugün: bütün pod'lar tek node'da, `problem_graph.go:325`) |
| B-ÇAĞRI | A, B'yi çağırıyor. **olay** → güçlü bağ; her sınıf çifti uyumlu (çağrılan yavaş + çağıran zaman aşımı hatası; çağrılan erişilemez + çağıran yalnız yavaş dahil; bugün de sınıf şartı yok, `problem_graph.go:272-279`). Zaman ölçütü örtüşme: B'nin olayı A'nınki başladığında açık ya da en çok 5 dk önce kapanmış. **Neden sonuçtan sonra gelmez:** A'nın kendi belirtisi, B'ye ait ilk kanıttan (B'nin olayı ya da A'daki B hedefli olay) 5 dk'dan önce başladıysa B, A'nın kökü olmaz: iki arıza, iki Problem, "ilgili" bağ. **temiz** → ret. **bilinmiyor** → zayıf bağ: başlangıç farkı ≤ 15 dk; tek ret "çağrılan hata, çağıran yalnız yavaş". HTTP istemcisinde hata oranı ölçülene kadar servis → servis hata bağı bilinmiyor sayılır (`ml/dependency.go:60`) |
| B-ORTAK | Hedef X tek varlığa çözülmüş olmalı; olaylar aynı anda açık. **Zayıf kademe:** ≥ 2 çağıranda X hedefli bağımlılık olayı, başlangıç farkı ≤ 5 dk → X zayıf kök adayı. **Güçlü kademe:** olay veren çağıranların payı ≥ %30 ya da sayısı ≥ 5 → X'in kendi olayı doğar (açar), bağ güçlü; doğuşta yalnız son dakikası ihlal olan çağıranlar sayılır (sırayla kısa süre bozulan servisler ortak arıza değildir). **Tek çağıranlı DB ya da kuyruk:** çağıran sayısı 1 olarak biliniyorsa ve çağıranın bozuk tek bağımlılığıysa kendi olayı doğmaz ama dış bağımlılık gibi zayıf kök adayıdır; çağıran sayısı bilinmiyorsa ya da 1'den çoksa kök çağıran kalır. **Çağıran sayısı üst sınır değildir** (bugün 20, `problem_graph.go:26`). Çözülemeyen ya da birden çok varlığa uyan hedefte kademe en çok zayıftır ve ortak kök adı verilmez |
| B-BİLGİ | Deploy, exception, log şablonu, yük değişimi: aynı varlığın Problemine, başlangıcından 30 dk önce ile kapanışı arasında |
- Temel bugünkü `judgePair` (`evaluator/problem_graph.go:255`); her ret adlı kalır. Bağımlılık durumu çekirdekte üç değerlidir: A'da hedefi B olan açık bağımlılık olayı varsa **olay**; yoksa ve `Measured(A, B, B'nin sınıfı)` doğruysa **temiz**; değilse **bilinmiyor** (ölçülmüyor ya da hedef varlığa eşlenemedi).
- Zayıf bağ penceresi 30 dk'dan 15 dk'ya iner (`problem_graph.go:25`). Emme sınırı 90 dk kalır (`chstore/problem_graph_enforce.go:77`) ve aynı varlığa da uygulanır.
### 3.3 Kök neden: tek motor, sıralı kurallar, puan yok
Adaylar: üye varlıklar, sentetik ortak bağımlılıklar, bilgi olayları. Sıra "çağrılan yönünde en derin olay taşıyan varlık" üstüne kuruludur; ilk tek aday çıkaran kural kazanır. Güven üç kademe: **güçlü** (≥ 2 kural aynı adayı gösteriyor ve yol güçlü bağlardan), **zayıf** (tek kural, zayıf bağ ya da çözülemeyen hedef), **belirsiz** ("kök neden belirsiz; ilk bozulan X"). Yüzde gösterilmez. Tek varlıklı Problem de kök alır. Hipotez motorunun kanıt toplayıcıları girdi olarak kalır; puanlaması emekli olur (karar 8).
1. **K-ALT:** erişilemezlik olayı taşıyan en alttaki dikey varlık (node, iş yükü, host servisi, DB), başlangıcı diğerlerinden en çok 5 dk sonra. Kaynak olayı bu kurala girmez.
2. **K-DERİN:** çağrı zincirinde olay taşıyan başka bir üyeyi çağırmayan üye; sentetik ortak bağımlılık da düğümdür. Yön: hata ve yavaşlamada neden çağrılandır; kaynak darlığı + yük artışında neden yükü getiren çağırandır.
3. **K-ORTAK:** yalnız aynı derinlikteki adaylar arasında eşitlik bozar; yalnız gelen (çağıran → çağrılan) kenarlar sayılır. Tek lider yoksa sonraki kural.
4. **K-KAYNAK:** seçilen varlığın kendisindeki ya da dikey altındaki kaynak olayı "neden" yazılır, ancak üçü birlikte: o varlıkta daha derin bağımlılık olayı yok; başlangıcı servis belirtisinden 30 dk önce ile aynı dakika arasında; kronik değil (`Chronic` yanlış). Havuz, thread ve GC olayı, açık bağımlılık olayı varken her zaman "sonuç" yazılır.
5. **K-DEPLOY:** seçilen (ya da tek varlıklı Problemin) servisinde başlangıçtan önceki 30 dk'da deploy ya da rollout var VE ölçülen gerileme ya da takılı/geri alınmış rollout var → "deploy sonrası". Daha derinde bozuk bağımlılık varken deploy kök olmaz. Çağrılanın deploy'u da aranır.
6. **K-İLK:** başlangıcı diğerlerinden ≥ 5 dk önce olan. Ölçü olayın ilk ihlal dakikasıdır, Problemin açılış anı değil.
### 3.4 Yaşam döngüsü kuralları
- **Kararlı kimlik:** `pm:<fnv64(tohum olayın varlığı | ölçüsü)>:<tohumun başlangıç dakikası>`; tohum = Problemi açan olay. Kimlik açılışta bir kez üretilir, saklanır ve bir daha hesaplanmaz (lider devri dahil). Kök değişse, Problem büyüse, başlangıç geriye çekilse de aynıdır.
- **Titreme penceresi = kapanış beklemesi = 10 dk.** Olay yalnız sahibi Problem kapanmamışken yeniden açılır. Problem kapandıysa geri gelen arıza yeni olay, yeni başlangıç, yeni kimlik ve yeni bildirim alır ("tekrar" bağıyla); kapanmış satır ezilmez (§1 madde 9).
- **Geç gelen olay:** başlangıcı daha erkense Problemin başlangıcı geriye çekilir. Kapanış beklemesindeki Probleme katılır.
- **Birleşme:** en erken başlayan kalır. Diğeri "birleşti" durumuna geçer ve kalana işaret eder; silinmez, yeni açılış bildirimi gitmez, zaman çizgisine yazılır.
- **Kapanma:** bütün üyeler kapalı + 10 dk. Veri yoksa ne açılır ne kapanır; 3 saat sonra "ölçülemedi" notuyla kapanır (`ml/no_data.go`).
- **Sık tekrar:** önceki 24 saatte ≥ 3 bölüm ya da 7 günde ≥ 4 ayrı gün (bugünkü kural, `chstore/problem_frequent.go:128-173`); imza = kök varlık, sınıf, yön. Problem listede işaretli görünür, bildirim tutulur. Tutma açık Problem için her tikte yeniden değerlendirilir ve üç nedenden biriyle kalkar: öncelik arttı; büyüklük ≥ 2× (bugünkü baypas, `chstore/notify_policy.go:479-491`); **açık süre, penceredeki en uzun bölümün 2 katını ve 30 dakikayı geçti** (bugün süre hiç sorulmuyor).
- **Deploy:** bilgi olayıdır; açmaz, bastırmaz. Kısa sıçramayı 5'te 3 değil teyit eler: 120 saniyelik %50 hata dakika hizasına göre üç dakikaya yayılıp kuralı sağlar; ardından gelen 2 temiz dakika Problemi "geçici" yapar.
- **Bakım penceresi:** tespit sürer; olay "bakımda" işaretlenir (`chstore/maintenance.go:135`). Bütün açan olayları bakımda olan Problem bildirilmez; pencere bitince hâlâ açıksa o an bildirilir.
- **İzleme kesildi:** kapsam kaynak × cluster. O kapsam için tek Problem açılır, yalnız o kaynaktan beslenen olaylar dondurulur; öteki cluster'larda tespit sürer.
### 3.5 Karmaşıklık ve tavanlar
- Adım maliyeti O(yeni olay × 64 komşu); kümeleme union-find, tam çift tarama yok. Tavanlar: 5.000 açık olay, 500 açık Problem, olay başına 64 komşu, zayıf bağla kökten 3 adım (güçlü bağda her halka ölçülmüştür, zincir uzunluğu sınırsız). Açık üye sayısı sınırsız; uzun süren Problemde yeniden açılamayacak kadar eski kapanmış üyelerin en yenileri tutulur (100 bilgi, 200 öteki), kalanı "etkilenen" listesine geçer ve rapora `old` olarak sayılır. Bugünkü motorda üye sınırı 25'tir (`problem_graph.go:27`); ekranda ilk 25 ve "N servis daha". Yeni tespitte olay başına günlük tavan yok; koruma Problem ve bildirim düzeyindedir.
- Hiçbir tavan sessiz değil: aşımda önce bilgi olayları düşer, düşen sayı rapora yazılır. Kesilmiş topoloji ya da olay okuması o tikte bağ kurmaz ve rapora "eksik" notu düşer. Kimlik ya da satır tavanına takılan topoloji okuması her tikte değil 5 dakikada bir yinelenir (yeni bir servis olay verirse hemen); okuma hatası sonraki tikte yinelenir. Yalnız bilgi olayı veren servisin topolojisi okunmaz.

## 4. Mimari
| Paket | İçerik | Kural |
|---|---|---|
| `problemcore` | Olay ve Problem modeli, adım işlevi, bağ, kök, öncelik, başlık, bildirim kararı | Saf. Yalnız standart kütüphane; `chstore` ve `ml` içe aktarılmaz |
| `problemcore/detect` | Kural tablosu, 5'te 3 kararı, havuz, güven şartı, lag, hacim kapıları | Saf. Kurallar `ml/impact_rule.go`'dan kopyalanır; geçiş bitene kadar `ml` kendi kopyasını kullanır (eski motor bayt bayt aynı kalmalı) |
| `problemcore/sim` | Dünya üreticisi, senaryo kataloğu, puanlayıcı | Saf, sabit tohum. Yalnız test ve eval |
| `problemengine` | Olay kaynakları, hedef çözücü, topoloji okuyucu, durum yazıcı, lider tiki | G/Ç burada. Çekirdeği çağırır, karar vermez |
- **Atılanlar (silme ayrı onayla, karar 8):** `anomaly/anomaly.go` ana döngüsü (örneklenmiş kaynak); `anomaly/clustering.go` (üyeleri kapatır, grafla çelişir); hipotez puanlaması (§1 madde 6); `forceNonExceptionP3`.
- **İşçi:** yalnız worker rolünde (evaluator gibi, `main.go:739-750`), tek lider, Redis kilidi; tik 60 sn. Lider değilken sıfır iş. Tik 60 sn'yi aşarsa sonraki atlanır ve sayılır.
### 4.1 Durum (şema değişmez; var olan tablo bozulmaz, silinmez)
| Veri | Gölgede | `on` kipinde |
|---|---|---|
| Motor durumu | Bellekte. Yeni lider açık olayları kaynaktan yeniden okur ve `Restore` ile kurar. O an ölçülemeyen olay da devralınır, ama yalnız dizinde adı geçiyorsa; 3 saatlik "ölçülemedi" süresi son ölçümünden işler | Asıl kayıt açık `pm:` satırları + `ml_events` üyeleri (`evidence.problem_id`, emsal `chstore/problem_member.go:160-179`). *Yapılan: üyelik kimlik dizinindedir, `ml_events`'e yazılmaz.* Yeni lider önce bunları okur; okuyamadan karar üretmez, bildirim göndermez |
| Kimlik dizini | `system_settings` anahtarı `problem_engine_index`: ≤ 500 Problem × ≤ 4 olay kimliği | Kimlik satırdan okunur |
| Rapor (kök, etkilenenler, karşılaştırma, sayaçlar) | `problem_engine_shadow` blob'u, ≤ 256 KB (emsal `chstore/problem_graph_shadow.go:33`); sığmayan Problem sayısı raporda | Kök ve zaman çizgisi `root_cause_hypotheses` JSON alanlarında (30 gün) |
| Olay | Yazılmaz; kaynağı zaten `ml_events` | `ml_events` (`record` JSON'unda varlık, cluster, namespace) |
| Problem | Yazılmaz | `problems` satırı; `rule_id` ve `id` öneki `pm:` |
| "Bildirildi" | "Gönderirdim" sayacı raporda | `notification_log`'dan okunur; kanalların tekrar defteri süreç belleğindedir ve yeniden başlatmada silinir (`notify/problem_dedup.go:65-70`) |
- Blob'lar yalnız içerik değişince ve en çok 5 dakikada bir yazılır; rapor, değişmese de 15 dakikada bir ve kaynak anahtarı değişince hemen yazılır (emsal `evaluator/problem_graph_shadow.go:47,261`): her `PutSetting` bütün pod'larda ayar önbelleğinin neslini düşürür (`chstore/settings.go:85`). Dizin kaybı en çok 5 dk'lık Problemi etkiler; tohum olay açıksa kimlik aynı çıkar, değilse rapor "yeniden tohumlandı" sayar. Yazılamayan blob sayılır (`writeFailures`), sonraki tikte yeniden denenir; dizin yazılamasa da rapor yazılır. Dizine ya da blob'a sığmayan Problem varken motor `on` kipine geçmez.
### 4.2 Sorgu bütçesi
- **Faz 1 (gölge, olay kaynağı eski motor):** VM sorgusu 0. Dakikada: `ml_events` için ayrı okuyucu (açıklar + son 15 dk'da kapananlar, yalnız gereken kolonlar, karar okuması yok, `LIMIT` + 1, 5 sn; mevcut `ListMLEvents` 2.000'de keser, kapalıları da getirir ve ayrıca karar okur, `chstore/ml_events.go:34,396-433`); açık `problems` (bellek görüntüsü, `chstore/problem.go:1877`); son 30 dk'da çözülen `problems` (`chstore/notify_resolved.go:237`; açık görüntü kapanışı göstermez, `problem.go:1898`). 5 dakikada bir: açık olayların varlık kümesi için en çok 4 `entity_relations` okuması (`chstore/entity_relations.go:39`; ≤ 500 kimlik, `LIMIT` 5.000, dolan okuma "kesildi"), Redis canlı dizin görüntüsü, dedektör başına günlük olay sayımı. Graf gölgesinin hatırlaması kullanılmaz: özel alan, yalnız birleşen aileler, < 2 birimde okuma yok (`evaluator/problem_graph_shadow.go:156-176,217`). Exception grubu Faz 1'de okunmaz.
- **Faz 2 (kendi tespiti):** taban saatte bir belleğe; tikte taban okuması 0. VM'de yalnız anlık sorgu. Servis düzeyi her dakika; endpoint düzeyi iki kademe: 5 dk'da bir tam tarama, dakikalık okuma yalnız eşiğe yakın ya da servisi ihlaldeki rotalar. Aile başına backoff ve 1e9 örnek sınırı korunur (`ml/vm_budget.go`). Hedef (öneri): tik ≤ 20 sn, dakikada ≤ 8 VM sorgusu.
- Kapsama her tikte raporlanır: kapsanan / toplam servis ve rota, tabanı olmayan, yük kapısı altında kalan, okunan satır ve süre.
- **Yük altında:** VM ailesi backoff'taysa yalnız o ailenin olayları dondurulur. CH yazılamıyorsa durum bellekte kalır, sonraki tikte yazılır; `on` kipinde yazılamayan Problem bildirilmez (satır yoksa devir de yok).

## 5. Eski motorla geçiş
Tek ayar: `system_settings` anahtarı `problem_engine`, kip `off`, `shadow` ya da `on`. Hiçbir veri silinmez. Kayıt yokken kip `shadow`; ayar hiç okunamadıysa ya da bozuksa `off`. Kipi yönetici değiştirir: Ayarlar → Problem motoru ya da `GET`/`PUT /api/admin/problem-engine`, denetim kaydı `problem_engine.mode`. `on` yalnız elle açılır; açık Problemler kimlik dizinine sığmıyorsa 409 ile reddedilir, ölçüt dolmadıysa ekran uyarır ve onay ister. Rapor: `GET /api/admin/problem-engine/shadow`.

| Kip | v2 ne yapar | Bildirim kimden |
|---|---|---|
| `off` | Koşmaz | Eski motor |
| `shadow` | Koşar; yalnız kendi üç ayarına yazar (rapor, kimlik dizini, geçmiş). `problems` tablosuna yazmaz, liste değişmez | Eski motor; bugünküyle bayt bayt aynı. v2 "gönderirdim" diye sayar |
| `on`, `notify` kapalı (varsayılan; alanı olmayan eski kayıt da) | `pm:` Problem satırlarını yazar, liste onları gösterir; kanala hiçbir şey gitmez | Eski motor, bugünkü gibi. v2'nin göndereceği her açılış ve yükseliş `notification_log`'a `pm:would_send` / `pm:would_raise` koduyla düşer (gönderim sayılmaz) |
| `on`, `notify` açık | Yazar ve bildirir | Sahiplendiği ailelerde v2; kullanıcı kuralı, SLO ve öz sağlıkta eski yol |
- **Bildirim anahtarı ayrıdır (2027-01-01).** Neden: eski anomali aileleri "Anomali" türündedir, `pm:` satırı "Problem" türünde; Anomali türü kapatılmış bir kanalda kipi açmak tek başına mail başlatırdı. Anahtar yalnız yöneticinin PUT'uyla değişir (denetim kaydında `notify` / `previousNotify`), kip `on`dan inince kapanır. Açıldığı an açık olan Problemler bildirilmiş sayılır: yalnız P1'e yükselişleri ve sonradan açılanlar gider. Kapanınca, açıkken düşmüş ve v2'nin bildirmediği eski açılışlar bir kez geri verilir. v1.0.51'de elle `on` kaydedilmiş kurulumda alan yoktur, yani yükseltmeden sonra v2'nin maili durur, eski ailelerinki geri gelir; kayıt kendiliğinden değiştirilmez.
- "Gönderilirdi" sayısı gün gün Ayarlar → Problem motoru'nda durur; bakım, susturma ve kanal süzgeci düşülmemiştir, yani üst sınırdır.
- **Faz 1 gölgesi neyi ölçer:** yalnız birleştirme ve kök kalitesini. Olay kaynağı 5 dakikalık ML tikidir (`chstore/ml_settings.go:364`) ve kapanış 3 kaçırma ister (`ml/quality.go:97`): tespit gecikmesi, kapanış süresi ve kapsama Faz 1'de ölçülmez; eski hattın kapsama tavanları gölgeye aynen taşınır. Faz 1'de `Measured` hep yanlıştır (hangi çağıran × hedef serisinin var olduğunu yalnız Faz 2 okuyucusu bilir): gölge fazla birleştirir, rapor zayıf bağ payını ayrı yazar. Karşılaştırma raporu iki motorun birlikte görmediğini "aynı" diye değil "ölçülmedi" diye yazar.
- **`on` kipinin dokunduğu yerler (Faz 3); hepsi tek yüklemden geçer: `chstore.IsEngineProblem` (`pm:` öneki).** (1) `SendProblemAlert` girişi (`notify/notify.go:484`): v2'nin sahiplendiği ailenin eski bildirimi düşer, düşen açılış kaydedilir. (2) Exception P1 anons maili o kapıdan geçmez, `sendOne`'ı doğrudan çağırır (`notify/exception_notifier.go:586`); aynı sahiplik yüklemine bağlanır (karar 1). (3) Bayat süpürme 3 tik tazelenmeyen satırı kapatır (`evaluator/evaluator.go:1143-1197`): `pm:` muaf. (4) Yaşla yükseltme şiddeti artırıp yeniden bildirir (`evaluator.go:1278-1328`): `pm:` muaf. (5) `ProblemMergeClass` (`chstore/problem_owner.go:72`) ve `ProblemNotifyKind` (`chstore/notify_kind.go:68`) `pm:` için açık değer döner. (6) Graf kümesi görünümü ve hipotez işçisi `pm:` satırını atlar. (7) Problems listesi aynı aileleri varsayılandan süzer. (8) ÇÖZÜLDÜ döngüsü kapanışları `problems`'tan okur (`notify/resolved_notify.go:81-95`): "motor kapatıldı" kapanışı adlı nedenle muaf. Eski üreticiler hesaplamayı ve satır yazmayı **sürdürür**.
- **Yapılan ile tasarımın farkı (2026-12-31):** (2) numara yapılmadı, operatör kararı: exception gruplarının kendi bildirimi ve P1 anons maili `on` kipinde de bugünkü gibi gider; tek yer `chstore/problem_engine_owner.go` `engineOwnsExceptions`. Kök ve zaman çizgisi `root_cause_hypotheses`'e değil satırın açıklamasına yazılır. Sahiplenilen eski satırlar listede gizlenir, `?old=1` getirir (`api/inbox_engine_on.go`).
- **Motor karar veremezse (2027-01-01):** rapor 30 dakika yazılmazsa ya da tespit 30 dakika hiçbir servisi ölçemezse `self-problem-engine` öz sağlık Problemi açılır ve eski öz sağlık yolundan bildirilir (`evaluator/selfhealth_engine.go`); motorun yeniden gördüğü kanıtlanınca kapanır. Kendiliğinden eski motora dönüş yoktur.
- **Açılış (`shadow` → `on`):** ilk tikte, açık ve bildirilmiş eski satırların kapsadığı v2 Problemleri `PreNotified` işaretiyle açılır: açılış bildirimi gitmez, öncelik artışı gider. Neden: eski kimlik `anomaly-auto:svc:…`, yeni kimlik `pm:…`; tekrar defteri bunu aynı arıza saymaz.
- **Geri dönüş (`on` → `shadow`):** v2 açık `pm:` satırlarını "motor kapatıldı" nedeniyle çözer. Kapı (1)'de düşen açılışlar kayıttan okunur; hâlâ açık olup v2'nin bildirmediği (kanıt saydığı, sık tekrar diye tuttuğu, teyitte bekleyen) eski satırlar bir kez bildirilir. Neden: eski motor yalnız açılışta ve P1'e yükselişte bildirir, tazelemede bildirmez (`ml/group_live.go:482-511`); düşen açılış kendiliğinden geri gelmez.
- **v2 bildirimi** aynı `SendProblemAlert` yolundan gider: bakım, susturma, onay, politika kapıları aynen çalışır.
- **İki kez ya da hiç bildirilmeyenler (bildirim açıkken, koddan, 2027-01-01):**
  - *İki kez:* `metric_anomaly` ya da `service_slowdown` anahtarı elle açılmışsa `anomaly:<servis>:*`, `anomaly-cluster:<servis>`, terfi ve `svc-slowdown:` satırları; yerleşik kuralı ya da aynı ölçüde kendi kuralı açık olan servis; hatası exception grubu da açan arıza (karar 1: grup maili sürer). Anahtarların ikisi de varsayılan kapalıdır.
  - *Tek başına hiç:* eski ailenin maili düşer, v2 kanıt sayar: `runtime:*`, `db-slow-stmt`, kritik olmayan `db-capacity`, ML'in bellek sızıntısı, CPU kısma, uç nokta ve yayılım sinyalleri, platform iş yükleri, açılmadan biten kısa arıza. Host diski, servisi ve IIS havuzu operatör kararıyla zaten bildirimsizdir.
  - *İşaret taşınmaz:* eski satırda verilen "problem değil" kararı eski kural kimliğine bağlıdır; yeni motorun aynı servisteki Problemi bir kez daha işaretlenmelidir.
  - *Değişmeyen:* kullanıcı kuralı, ES log kuralı, watcher, SLO, `self-*`, exception bildirimi.
- **`on` ölçütü (karar 3; süre 2027-01-01'de operatörce 2-3 güne indi):** Faz 2 tespiti gölgede açıldıktan sonra kesintisiz 2-3 gün (ekran 3 günü bekler, açmayı engellemez); operatörün bildiği gerçek arızaların tümü yakalanmış; eski motorun P1'lerinden v2'nin hiç açmadıkları tek tek gözden geçirilmiş; v2'nin günlük Problem sayısı eskisinden az; §7 sentetik eşikleri geçmiş. Kesintisiz gün, v2'nin açmadığı P1'ler (son 7 gün) ve iki motorun günlük Problem sayısı gölge raporunda birikir (`transition`; `problemengine/ledger.go`) ve Ayarlar → Problem motoru ekranında düz cümleyle durur. Birikim lider değişiminde son rapordan sürer; bir saatten uzun kesinti ya da `detect=legacy` dönemi baştan başlatır. Exception gruplarının P1'leri `problems` tablosunda olmadığından bu listeye girmez. Açılış, geri dönüş ve "tik ortasında lider değişimi, 320 açık Problem" `on` diliminin kabul testleridir.

| Eski üretici | Gölgede | `on` kipinde |
|---|---|---|
| ML `svc_error_rate`, `svc_response_time`, `endpoint_impact`, `metric_kafka` | Olay verir | v2 sahiplenir; `anomaly-auto:svc` ve `group` bildirimi susar. Faz 2'de tespit v2'ye taşınır |
| ML `svc_breadth`, `op_latency`, `new_template`, ES log dedektörleri, gölge `endpoint_tail` | Olay verir | Kanıt |
| ML `dependency_error_rate`, `dependency_latency`, gölge `svc_downstream_error` | Hedefli olay verir; hedef `ResolveTarget` ile varlığa çözülür | DB, kuyruk, dış bağımlılık öznesi bunlardan doğar |
| ML `pod_oom`, `pod_cpu_throttle`, `pod_mem_leak` | Olay verir | v2 sahiplenir (§2.3) |
| `exception-storm`, `exception:shared-dependency`, `exception:fatal-infrastructure` | Olay verir | Susar; §2.4 kuralları geçerli |
| Exception grupları (liste satırı, kendi bildirimi, P1 anons maili) | Okunmaz (Faz 2: bilgi olayı) | Hatalar sayfası aynen kalır; liste varsayılanı ve bildirimi değişmez (karar 1) |
| `anomaly:<servis>:*`, `anomaly-cluster:`, özne terfisi, `svc-slowdown` | Kapalı, beslemez | Silme adayı (karar 8) |
| `db-health`, `db-capacity`, `db-slow-stmt`, `runtime:jvm-gc*`, `runtime:dotnet-*` | Açıksa olay verir | Kapasite ve çalışma zamanı kaynak olayı; yavaş SQL kanıt |
| `monitor:*`, `anomaly:ext-down:*`, dış kaynak serileri (Oracle, Influx), `ext-cap`, host diski, host servisi, IIS havuzu | Olay verir | v2 sahiplenir; Oracle'ın gölge kipi kuralı ve host bildirimsizliği korunur |
| Kullanıcı kuralı, ES log kuralı, watcher, hedefli kural, `builtin-*`, `slo:*` | Özel olay | **Değişmez:** kendi Problemi, kendi bildirimi. Açık bir v2 Problemine üye olarak bağlanabilir |
| `self-*` | "İzleme kesildi" olayı ve kör kapsam (satırda cluster yoksa kaynağın tümü) | Değişmez; ek olarak yalnız kendi kapsamını dondurur |
| Graf kümesi görünümü, hipotez işçisi | Koşar | Graf v2'nin bağ katmanına taşınır; hipotez puanlaması emekli (karar 8) |

## 6. Arayüz
Mevcut liste ve detayın işlev dökümü önce çıkarılır, sonra eşlenir; düşen her işlev gerekçesiyle listelenir. Önce mockup, onaydan sonra kod. **Hatalar sayfasına dokunulmaz.** Gölgede kullanıcıya görünen hiçbir şey değişmez; yalnız admin için iki motoru yan yana gösteren karşılaştırma raporu eklenir.
- **Liste:** bir satır = bir v2 Problemi. Sütunlar: öncelik · başlık (düz cümle) · kök neden · etkilenen (N servis) · başladı · süre · durum. Örnek başlıklar: "Sipariş servisinde hata oranı %0,2'den %8'e çıktı", "Ortak veritabanı yavaşladı, 8 servis etkileniyor", "Ödeme kuyruğunda bekleyen kayıt birikiyor".
- İşaretler: sık tekrar, bakımda, deploy sonrası, birleşti, ilgili. Renk yalnız sapan değerde. Tek öncelik. Varsayılan süzgeç yalnız Problem (karar 1); exception ve anomali çipleri sayılarıyla kalır.
- **Detay** (iskelet `frontend/src/features/anomalies/ProblemDetail.tsx`): (1) düz cümle: ne oldu, ne zamandan beri, kimi etkiliyor, sürüyor mu; (2) kök neden: varlık bağlantısı, tek cümle gerekçe, güven; tek anlatım; (3) etkilenenler, en çok 10 satır, her varlık kendi sayfasına gider; (4) zaman çizgisi; (5) teknik kanıt, kapalı gelir: taban ve eşik sayıları, bağ kuralları ve ret nedenleri, exception grupları, örnek trace.

## 7. Ölçme
### 7.1 Sentetik senaryolar (benzetimci, `go test`, sabit tohum)
| # | Senaryo | Problem | Beklenen kök / not (elle hesap) |
|---|---|---|---|
| 2 | Servis geneli hata %0,2 → %8, 1.000 istek/dk | 1 | Servis; P1 (5 dk'da 400 başarısız). 2b: 50 istek/dk'da %100 hata → P1 (250 başarısız, oran ≥ %50) |
| 3 | DB p95 20 → 800 ms; 8 çağıran × 60 istek/dk yavaşlıyor | 1 | DB; P1 (8 güçlü bağlı servis, 2.400 istek/5 dk). 3b: bir çağıranın havuzu 2 dk sonra %90 → kök yine DB. 3c: bir çağıranda 3 gündür CPU kısma → kök yine DB |
| 4 | DB çöktü, 50 çağıran; 1. tikte 3, 2. tikte 20 çağıran eşiği aşıyor | 1 | DB; açılış bildirimi 1. 4b: 20 çağıranlı DB'de 4 çağıran bozuk → 1, kök DB "zayıf" |
| 5 | 3 + çağıranlardan birinde 20 dk önce ilgisiz deploy | 1 | DB; deploy yalnız bilgi |
| 17 | Zincir A → B → C, C bozuk | 1 | C. 17b: A1, A2, A3 → B → C → kök C. 17c: bağımlılık ölçülmüyor (bilinmiyor) → 1, kök C "zayıf" |
| 18 | Aynı anda iki ilgisiz arıza, çağrı bağı yok | 2 | Ayrı kökler. 18b: bir ağ geçidi ikisini de çağırıyor (09:00 deploy, 09:06 disk) → yine 2; ağ geçidi birinde üye, ötekinde etkilenen |
| 19 | İki arıza, çağrı kenarı var, hedef ölçülüyor ve temiz | 2 | Ayrı kökler (B-ÇAĞRI ret) |
| 20 | Arıza 20 dk sürüp kapanıyor, 2 saat sonra aynısı | 2 | İkincisi "tekrar". 20b: olay 10:00'da kapandı, arıza 10:12'de döndü → 2 Problem, 2 kimlik, 2 bildirim. 20c: 10:08'de döndü → 1 |
| 21 | Geç gelen olay, kökü aynı iki Problemi bağlıyor | 1 | Biri "birleşti" |
| 23 | Her gün 5 kez aynı kısa yavaşlama, 4. gün | 1 | "Sık tekrar"; bildirim 0 |
| 24 | Bakım penceresinde DB yeniden başlatma | 1 | "Bakımda"; bildirim 0 |
| 25 | 1300 servis × 10 rota, eşzamanlı 3 arıza | 3 | Kapsama tam; adım bütçe içinde |
| 39 | Çağrılan medyan 200 ms → 6 sn; çağıranın süre sınırı 3 sn, girişi %40 hata | 1 | Çağrılan |
| 40 | Tüketicide lag Problemi 5 gündür açık; 3. gün aynı serviste hata %0,2 → %4,5, 2.000 istek/dk | 2 | İkincisi "ilgili"; bildirim 2 |
| 41 | B 08:00'de yavaş; az trafikli A 08:20'de eşiği aşıyor, A'da B hedefli olay açık | 1 | B (örtüşme; başlangıç farkı sorulmaz) |
| 42 | Tüketici öldü: lag serisi kesildi, son lag 4.000 | 1 | Tüketici × topic (karar 10, onaylı) |
| 43 | Gün içinde 3 × 6 dk yavaşlama, akşam aynı büyüklükte 180 dk | 4 | Bildirim 4: ilk üçü ve sonuncusu 30. dakikada |
| 44 | K8s dışı giriş servisi 3.000 istek/dk iken asılıyor; çağıranlarda o hedefe hata | 1 | Servis, erişilemezlik (karar 4, onaylı) |
| 45 | Yeni servis ilk gün %100 hata, 60 istek/dk | 1 | Mutlak kural (karar 4, onaylı) |
| 46 | Bir cluster'ın Thanos'u yanıt vermiyor; başka cluster'da hata artışı | 2 | "İzleme kesildi" + arıza; öteki cluster donmaz |
| 103 | 2 dk %60 hata, 3 dk sağlam, 60 dk boyunca. 103b: 5 dk bozuk, 7 dk sağlam | 1 | Servis. 103'ün kararı iki pencere ister: tespit ≤ 16 dk |
| 104 | İki DB aynı anda çöktü, 10 çağıranın 2'si ortak. 150: 1 ortak. 151: 3 dk arayla | 2 | DB'ler; bildirim 2 |
| 106 | A kendi hatasıyla bozuk; çağırdığı D 20 dk sonra ayrıca bozuluyor. 152: 8 dk sonra | 2 | A ve D; bildirim 2 |
| 111 | 11, ama servis hataları node ile aynı anda başlıyor | 1 | Node; bildirim 1 |
| 118 | Host durdu, üstünde iki DB, her birinin 3 çağıranı var | 1 | Host, P1; bildirim 1 |
| 120 | Tek çağıranlı DB çöktü. 148: yavaşladı | 1 | DB "zayıf" |
| 134 | Oynak seride (sigma 0,5, taban %2) gerçek arıza: %15 hata | 1 | Servis; 47-oynak'ın duyarlılık karşılığı |
| 145 | Ön yüz → 6 orta servis → DB. 145b: 2 orta servis. 145c: 1 orta servis | 1 | DB; 145c "zayıf" |
| 146 | 5, 6 ve 9 halkalı zincir, en alttaki bozuk, her halka ölçülüyor | 1 | En alttaki servis |
- 103 ve sonrası bağımsız incelemenin senaryolarıdır; hepsi altı kaymayla koşar.
- **Ayarlanmış kurgular:** 11 (servis hatası node'dan 5 dk sonra başlıyor), 20b ve 20c (dönüş, kapanış beklemesinin 2 dk dışında ve içinde), 21 (çağıranlar B-ORTAK'ın iki kademesini de önce kaçıracak dakikalarda), 44 (çağıranların kendi girişi sağlam). Geçmeleri kuralın sınırda doğru işlediğini gösterir, sahadaki isabeti göstermez; katalog çıktısında işaretlidir (`sim.Tuned`).
- Tek Problem, kök belli: **1** tek endpoint p90 3×, 20 dk, 60 istek/dk → servis, başlıkta endpoint, P2 · **6** kötü deploy, 3 dk sonra hata %5 → servis, deploy sonrası · **7** çağrılana kötü deploy, 3 çağıran → çağrılan, deploy sonrası · **8** lag 200 → 50.000, 30 dk → tüketici × topic, P2 · **9** dış API zaman aşımı, giriş 200 → dış bağımlılık · **10** 8 pod'dan biri %100 hata → pod · **11** node hazır değil, 6 servisin pod'u → node · **12** 30 dk'da 4 OOM + hata → iş yükü · **13** 12 dk hazır pod yok → iş yükü, P1 · **14** iki cluster'dan birinde servis bozuk → başlıkta cluster · **15** host servisi durdu + IIS havuzu çöküyor → host · **16** GC payı %30 + servis yavaş → servis, neden GC · **22** batch serviste yük 10× ve hata %0 → %6 → servis.
- Gürültü; beklenen Problem sayısı **0**: **26** gece batch yükü 10×, hata ve süre normal · **27** mesai açılışı: yük 4×, süre +%20 · **28** resmî tatilde trafik düşüşü · **29** dakikada 2 istek, 1 hata · **30** dakikada 20 istekli serviste tek 6 sn'lik istek · **31** rollout sırasında 90 sn %3 hata; 31b: 90 sn %20 hata · **32** 120 sn %50 hata, sonra normal · **33** VM 10 dk veri vermiyor (açık olan da kapanmaz) · **34** Collector yeniden başlıyor, sayaç sıfırlanıyor · **35** lag 0 → 12 · **36** kalıcı %30 4xx, taban aynı · **37** bir saatlik sağlıklı yeni servis · **38** günde 20 kez bilinen exception, hata oranı normal · **47** arızasız sabit hata: yük {20, 100, 200} istek/dk × taban {%0,5, %2, %5}, 30 gün · **48** gece dalgası: topic'e 5 dk'da 40.000 kayıt, 10 dk'da eriyor · **47-oynak** dakikadan dakikaya oynayan sağlıklı hata oranı: sigma {0,3, 0,5, 0,8} × {200, 500} istek/dk, taban %2 ve %20 düşük kestirilmiş, 7 gün · **130** tepede 2 dk düzlük yapan, 8 dk'da eriyen lag dalgası; 130b: iki tepeli · **131** 3 dk %5 hata, sonra normal · **133** 10 serviste sırayla 90 sn %10 hata.
- 20 dakikadan kısa her senaryo (en az 31, 31b, 32, 20b, 20c) altı dakika kaymasıyla koşar: 0, 10, 20, 30, 45, 59 sn. Tek hizayla geçen test kabul sayılmaz.
### 7.2 Kabul eşikleri (sentetik; veri payı 2 dk (`chstore/ml_settings.go:366`), tik 1 dk)
| Sınıf | Tespit: arıza başı → Problem açık | Kapanış: arıza sonu → kapalı | Elle hesap |
|---|---|---|---|
| Hata, yavaşlama, hız ölçülü lag | medyan ≤ 8 dk, en kötü ≤ 10 dk | ≤ 20 dk | 3–4 ihlal dk + 2 pay + 1 tik + 2 teyit; 5 temiz + 2 + 1 + 10 |
| İş yükü, node, hız ölçüsüz lag | ≤ 16 dk | ≤ 25 dk | 10 kanıt + 2 + 1 (+ 2 teyit); 10 temiz + 3 + 10 |
| OOM döngüsü | 3. kill'den sonra ≤ 6 dk | ≤ 45 dk | 2 pay + 1 tik + 2 teyit; son kill + 30 + 10 + 3 |
| Sonda, dış kaynak yoklaması | 3 yoklama + 1 tik | ≤ 20 dk | ilk başarılı yoklama + 5 + 10 + 3 |
- Yakalama: açması gereken senaryoların tümü. Problem sayısı: her senaryo, varyant ve kaymada tam beklenen. Gürültüde 0; ek tohumlarda da pay yoktur (`TestCatalogSeeds`).
- Kök isabeti ≥ %90; yanlış kök ≤ %5 (kalanı "belirsiz"). Arızasız 7 günlük 1300 servislik koşuda (yük 20–500 istek/dk, taban hata %0,2–%5 karışık) ≤ 2 Problem/gün. Bu koşunun hataları binomdur, oynaklık yoktur: sayı prod'daki günlük Problem sayısı için kanıt değildir.
- Bildirim: arıza başına 1 açılış, en çok 1 öncelik artışı. Ölçek: 5.000 açık olay ve 500 Problemde adım p99 ≤ 200 ms.
### 7.3 Ancak prod verisiyle ölçülecekler
- Taban kapsaması ve giriş metriği olmayan servis payı; seri tavanları ve dedektör günlük tavanı gerçekleşiyor mu.
- 20–200 istek/dk ve taban hata %0,5–%5 aralığındaki servis sayısı (güven şartının bedeli); hedef çözülme oranı (`ResolveTarget` n = 1 payı); ortak bağımlılık çağıran dağılımı (%30 ve 5 eşikleri); 10 dakikalık yeni exception grubu servis sayısının olağan dağılımı.
- Hata oranlarının gerçek oynaklığı (§2.2; benzetimdeki sigma değerleri seçimdir) ve yanıt süresininki.
- Günlük Problem sayısı ve eski motorla fark. Depodaki tek kayıtlı not: 7 günde 291 Problem (`api/inbox.go:1435`).
- Operatörün bildiği gerçek arızalarda yakalama ve kök isabeti; liste operatörden gelmeli. Sentetik başarı gerçek isabeti kanıtlamaz. P1 eşikleri ve tik maliyeti de burada ölçülür.
### 7.4 Sınav (2027-01-01)
Beklenti önce yazıldı, motor sonra koştu (`sim/exam.go` 201–220; `e2e/exam_test.go`, `problemengine/exam_test.go`; eski motor: `ml/motor_exam_test.go`). Süreler dakika. Eski motorda yalnız `svc_error_rate` ve grup kapısının karar işlevleri koştu; uç nokta, pod, exception ve log dedektörleri o koşuda yoktur.

| Vaka | Yeni: açılış / kapanış, Problem | Eski: açılış, Problem |
|---|---|---|
| Servis hata patlaması, 15 çağıran | 4 / 17, 1 Problem | 5, 16 Problem |
| Tek uç nokta | 7 / 17, 1 | 5, 1 |
| Dış adres, veritabanı | 4–5 / 17, 1 | 5, 30 (her çağıran ayrı) |
| Bağımsız iki arıza | 4–5, 2 | 5, 2 |
| Yavaş yükselen hata | 7 / 17, 1 | 16, 1 |
| Gidip gelen hata | 5 / 18, 1; 8 dalga 8 Problem 3 mail | 8 mail |
| Yük düşüşü, az trafik, gece, tatil, `-batch` | 0 | az trafikte 6, platform benzeri yükte 3 yanlış P1 |
| Ölçüm boşluğu | boşlukta kapanmaz; 3 saat sonra "ölçülemedi" | boşlukta kapanır |
| Az trafikte süren hata (219b, 219c) | 27 ve 40, 1 | 20 ve 7, 1 |
| İş yükü ayakta değil | 12, P2/P3; platformda 0 | bu girdiyle koşmadı |

- **Hız (doğrulama tohumu 101–110, ağır arıza):** önce medyan 7, en kötü 8; sonra medyan 4, p95 5, en kötü 6. Problem beklenmeyen koşularda yanlış açılış önce 0 (1.220 koşu), sonra 0 (1.460 koşu). Son hâliyle 4.570 koşunun 9'u düştü: 219c bir tohumda iki Problem'e bölünüyor (6 koşu), 1, 21 ve 201 birer koşu (201: 6 dakika, sınır 5).
- **Geç veri:** 1, 2, 3 dakika gecikmede tespit 4, 5, 6 dakika; Problem sayısı değişmez.
- **Sayılar (gerçek dedektör ve motor, `vmtest`):** oran, en yüksek, toplam başarısız istek, etkilenen sayısı, başlangıç ve bitiş %0 sapma; olağan değer +%0,1. Sayaç sıfırlanması ve çok pod sorgunun biçimiyle güvence altında (önce seri başına `increase`, sonra toplam); ayrı benzetimi yok.
- **Servis sayfasıyla fark:** motor VictoriaMetrics'teki GİRİŞ isteklerini sayar, servis sayfasının VM grafikleriyle aynı metrik aileleri (`anomaly.REDFamilyPins`). ClickHouse özeti (`service_summary_5m`) bütün hatalı span'leri sayar, istemci ve iç span dahil: iki sayı eşit olmaz.
### 7.5 Dışa aktarma ve çevrimdışı koşu (2027-01-01)
Ayarlar → Problem motoru → Dışa aktar (1, 7, 14, 30 gün; yalnız yönetici; `GET /api/admin/problem-engine/export`). Tek JSON, gzip; denetim kaydı başta ve sonda, `no-store`.

- **Gölgede de doludur:** `problems` tablosuna satır yazılmadığından açılan ve biten Problemler `problem_engine_history` ayarında durur (30 gün, en çok 512 KiB, sığmayan en eskiler düşer; açılış ve P1 oluş anıyla). Yalnız açılış, öncelik değişimi ve kapanışta yazılır. Ayar bu sürümle başlar: daha eski gölge Problemleri dosyada yoktur.
- **İçinde:** sürüm ve ayar; `pm:` Problemleri ve ilişkileri; aynı dönemin eski satırları; motorun okuduğu olaylar; kullanıcı değerlendirmeleri; karşılaştırma raporu (türe göre günlük sayılar dahil); "gönderilirdi" ve gerçek gönderim kayıtları (alıcı, konu, gövde yok); Problemlerin çevresindeki ölçüm dakikaları.
- **Dakikalar saklanmaz, o an yeniden okunur:** en çok 40 pencere × 6 aralık sorgusu + yaklaşık 10 keşif sorgusu, sırayla, toplam 60 sn. Dakikada 8 sorguluk bütçenin dışındadır, yalnız elle istenince koşar. Pencere en çok 3 saat ve 40 servis; önce P1'ler ve kaçanlar.
- **Tavan:** 20.000 olay, 20.000 gönderim, açılmış hâli 128 MiB. Kesilen her bölüm `truncated` altında nedeniyle durur.
- **Yazılmaz:** anahtar, parola, belirteç, mail adresi; serbest metin ve kanıt alanları da süzülür (`problemexport/clean.go`).
- **Çevrimdışı koşu:** `go run ./cmd/problem-replay dosya.json.gz` gerçek dedektörü ve motoru kayıtlı dakikalarla koşar, Problem başına "aynı / değişti / artık açılmıyor / yeni açılıyor / ölçümü dosyada yok" yazar. Örnek: `internal/problemreplay/testdata/ornek.json`.
- **Koşulamayan:** uç nokta, iş yükü, pod, node, host, Kafka lag ve bağımlılık süresinin dakikaları dosyada yoktur ("ölçümü dosyada yok"). Olağan değer koşuda sabittir: gece ve hafta içi farkı sınanmaz.

## 8. Faz planı ve bu gecenin dilimleri
Faz 0 bu belge → **Faz 1 (bu gece): ortak tipler + çekirdek + tespit kuralları + benzetimci + gölge kabuk** → Faz 2: kendi tespiti gölgede, prod ölçümü → Faz 3: `on` kipi ve arayüz → Faz 4: eski kodun silinmesi.
Sıra: **D0 önce ve tek başına.** Sonra D1, D2, D3 birlikte. D4, D0 ve D1'i; D5, D1–D3'ü bekler. Her dilim yalnız kendi dosya sınırına yazar; var olan hiçbir üretici dosyasına dokunulmaz. D0 dosyaları D0'dan sonra dondurulur: değişiklik gerekirse düzenlenmez, raporlanır.
Doğrulama dilim başına yalnız kendi paketinde: `go build`, `go vet`, `go test`, `golangci-lint run`; tam kapı koordinatörde. Sonuç gerçek çıktının son satırıyla yazılır; koşmayan "koşmadı". Fikstürde gerçek ad yok.
### D0 — Ortak tipler · dosya sınırı: aşağıdaki üç dosya (yeni). Yalnız tip, sabit ve `DefaultConfig`; mantık yok
```go
// internal/problemcore/types.go — yalnız standart kütüphane
type Class uint8   // ClsMonitor = 1, ClsUnavail, ClsError, ClsSlow, ClsResource, ClsCustom, ClsInfo
type EvState uint8 // StOpen (sürüyor), StClean (ölçüldü, temiz), StBlind (ölçülemedi), StClosed (kaynağı kapattı)
const (MErr = "error_rate"; MMedian = "resp_median"; MP90 = "resp_p90"; MDepErr = "dep_error"; MDepLat = "dep_latency"; MLag = "lag"; MLagCut = "lag_cut"; MLoad = "load")
type Event struct {
	ID, Entity, Kind, Cluster, Namespace, Service, Measure, Source string // Kind: service|endpoint|pod|workload|node|host|db|queue|ext
	Target, TargetRaw string     // bağımlılık olayı: çözülmüş hedef varlık kimliği; çözülemediyse Target "" ve TargetRaw dolu
	Class Class; State EvState
	Opens, Maint, Chronic bool   // Chronic: son 24 saatte aynı (varlık, ölçü) olayı vardı ya da 24 saattir açık
	StartNs, LastNs, EndNs int64 // LastNs = son ölçülmüş dakikanın sonu; EndNs 0 = açık
	CleanRun int                 // sondan art arda ölçülmüş temiz dakika; son ihlal = LastNs − CleanRun dk; sayaç tabanlı kuralda kapanışa dek 0
	Base, Observed, Threshold, Peak, Affected, Failed, Load float64 // Affected, Failed: son 5 dk
	EndReason string
}
type Scope struct{ Source, Cluster string }                 // Cluster "" = kaynağın tümü
type Batch struct{ Events []Event; Blind []Scope }
type Root struct{ Entity, Rule, Confidence, Reason string } // Confidence: strong | weak | unclear
type Problem struct {
	ID, Status, Priority, Title, MergedInto string // Status: analysis | open | closed | merged | transient
	Class Class; StartNs, OpenNs, EndNs int64
	Members, Affected, Related []string            // üye olay kimlikleri; yalnız etkilenen varlıklar; ilgili Problem kimlikleri
	Root Root; Frequent, Maint, Notified, PreNotified bool
}
type Op struct{ Kind, ProblemID, Other, Note string; AtNs int64 } // Kind: open | update | prio_up | root_changed | merged | closed | transient
type Episode struct{ StartNs, EndNs int64; Priority string; Magnitude float64 }
type IndexEntry struct{ ProblemID, SeedEvent string; StartNs, OpenNs int64; Notified bool; Events []string } // Events ≤ 4
type Config struct{ ConfirmMin, ConfirmMaxMin, CloseWaitMin, FlapMin, AbsorbMin, BlindMaxMin, WeakWindowMin, MaxEvents, MaxProblems, MaxNeighbors int }
func DefaultConfig() Config // 2, 5, 10, 10, 90, 180, 15, 5000, 500, 64
type Topology interface {
	Callees(entity string) []string                             // en çok 64, sıralı
	Callers(entity string) (n int, ok bool)                     // ok = false: bilinmiyor
	Parents(entity string) []string                             // pod → iş yükü → node; servis → iş yükü, host
	Measured(caller, callee string, calleeClass Class) bool     // çağıranın o hedefe istemci ölçüsü var VE hedef varlığa eşlendi
	PodShare(service, node string) (onNode, total int, ok bool) // servisin canlı pod'ları
	Truncated() bool
}
// internal/problemcore/detect/types.go
type Sample struct{ Value, Load, Failed float64; OK bool }           // 1 dk
type Pool struct{ Value, Calls, Failed, Expected, Spread float64; OK bool } // 5 dk; Expected = max(taban, 0,001) × Calls; çağıran doldurur
type Rule struct{ Rel, Abs, Floor, MinLoad, MinFailed float64; Pooled, Tail bool }
type Verdict struct{ Fire, Hold, Clear bool; Reason string; Violations, Measured, Onset, CleanRun int; Threshold, Observed, Peak, PValue float64 }
// internal/problemcore/sim/types.go
type Fact struct{ Minute, DurMin int; Kind, Entity, Detail string } // Kind: deploy | rollout_stuck | exception_new | oom_kill | node_notready | node_pressure | workload_down | host_service_down | probe_fail | maintenance | source_cut | series_cut
type Entity struct{ ID, Kind, Cluster, Service, Profile string }    // Profile: "" | batch
type Expect struct{ Problems, Notifications int; Root, RootConfidence, Priority string; DetectMaxMin, CloseMaxMin int }
type Scenario struct{ ID int; Variant, Name, Needs string; Seed int64; Minutes int; OffsetsSec []int; Noise bool; Expect, ExpectDenied Expect } // Needs: bekleyen karar ("" | "4" | "10")
type Outcome struct{ Problems []problemcore.Problem; Notifications, DetectMin, CloseMin, Dropped int; StepMax time.Duration }
type Report struct{ ID int; Variant, Name string; OffsetSec int; Pass bool; Fails []string }
```
### D1 — Çekirdek · dosya sınırı: `internal/problemcore/*.go` (yeni; `types.go` hariç)
```go
func NewState(cfg Config) *State
func Restore(idx []IndexEntry, open []Event, topo Topology, cfg Config, now time.Time) *State // kimlik dizinden alınır, yeniden hesaplanmaz
func (st *State) Index() []IndexEntry
func (st *State) Problems() []*Problem // kimliğe göre sıralı
func (st *State) Events(problemID string) []*Event
func (st *State) Dropped() map[string]int // tavan aşımında düşenler, türüne göre
func Step(st *State, now time.Time, in Batch, topo Topology, cfg Config) []Op
func Link(st *State, a, b *Event, topo Topology, cfg Config) (rule string, strong bool, reason string)
func RootCause(p *Problem, evs []*Event, topo Topology) Root
func Priority(p *Problem, evs []*Event) (prio, reason string)
func Title(p *Problem, evs []*Event) string
func ProblemID(seed *Event) string
func ShouldNotify(p *Problem, hist []Episode, now time.Time) (send bool, reason string) // bakım, sık tekrar tutması ve üç baypas
```
Kabul (standart kütüphane dışında içe aktarma yok; elle kurulmuş olaylarla tablo testleri): senaryo 3, 3b, 3c, 4, 4b, 5, 17, 17b, 17c, 18, 18b, 19, 20, 20b, 20c, 21, 39, 40, 41, 43, 46. Ek: dört olay durumu ve partide olmayan olay; kör kapsam yalnız kendi kaynak × cluster'ını dondurur; teyit (2 temiz dakika → `transient`; veri gelmezse 5 dk'da `open`; erişilemezlik hemen; sayaç tabanlı olay elenmez); öncelik (5 servis × 10 istek/dk +110 ms → P2; zayıf bağlı üye P1 sayımına girmez; yük düşüşü bir kademe artırır); `Restore` (320 açık Problem, tohumu kapanmış olanlar dahil → aynı kimlikler, sıfır `open` işlemi). Aynı parti karışık sırada aynı çıktı. `State` JSON gidiş dönüşü eşit. 5.000 olay / 500 Problem benchmark'ı; ölçülen süre rapora yazılır.
### D2 — Tespit kuralları · dosya sınırı: `internal/problemcore/detect/*.go` (yeni; `types.go` hariç). `internal/ml` değişmez, içe aktarılmaz
```go
func RuleOf(measure string) (Rule, bool)
func Decide(measure string, samples []Sample, base float64, pool Pool) Verdict // hata ölçülerinde üç şart; Expected ≤ 0 ise ateşlemez
func DecideAbsolute(pool Pool) Verdict                                          // tabansız servis: hata ≥ %20 ve ≥ 30 başarısız istek
func TailP(failed, expected float64) float64                                    // tek kuyruk Poisson P(X ≥ failed | λ = expected)
func TailNB(failed, expected, spread float64) float64                           // fazla oynaklıklı kuyruk; spread 0 → TailP
func Spread(past []Pool) float64                                                // geçmiş 5 dakikalık havuzlardan oynaklık, 0–1
func DownEvidence(window, need, brokenOnIt int) (int, int)                      // node ve host kanıt süresi
func Emit(v Verdict, open bool) bool
func RunStart(end time.Time, n, onset int, openStartNs int64) int64
func EndpointEligible(routeLoad, serviceLoad float64) bool
func Lag(samples []Sample, base, consumeRate, produceRate float64, ratesOK bool) Verdict // samples: son 10 dk
func LagCut(samples []Sample, batch bool) Verdict                                        // seri ≥ 10 dk yok ve son lag > 0
func LoadShift(samples []Sample, expected float64, profile string) Verdict
```
Kabul: `ml/impact_rule_test.go` ve `ml/svc_response_time_pooled_test.go` vakaları kopyalanır ve aynı sonuçla geçer. `TailP`: (13, 2) < 1e-6 < (12, 2) ve (29, 10) < 1e-6 < (28, 10). Hata kuralı sabit tohumlu rastgele seride: yük {20, 100, 200} istek/dk × taban {%0,5, %2, %5}, 30 gün, arıza yok → 0 ateşleme; %2 → %8, 100 istek/dk, 200 deneme → ≥ %95'inde en geç 5. dakikada ateşler. Lag: 0 → 12 ateşlemez; 5 dk'da 1.000 → 40.000 olup 10 dk'da eriyen dalga ateşlemez; 50.000 → 49.900 (dakikada < %2 düşüş) 10 dk sonra ateşler; seri kesildi + son lag 4.000 → `LagCut` ateşler, batch'te ateşlemez. 10 istek/dk'da 1 hata ateşlemez; batch profilinde yük ateşlemez; ölçülmemiş dakika ne ihlal ne temiz.
### D3 — Benzetimci · dosya sınırı: `internal/problemcore/sim/*.go` (yeni; `types.go` hariç)
```go
func Build(sc Scenario, offsetSec int) *World // saf, sabit tohum; offsetSec arızayı dakika sınırına göre kaydırır
func (w *World) Entities() []Entity
func (w *World) Minute(entity, measure string, minute int) detect.Sample
func (w *World) Pool(entity, measure string, minute int) detect.Pool
func (w *World) Baseline(entity, measure string, minute int) (float64, bool)
func (w *World) Rates(entity string, minute int) (consume, produce float64, ok bool)
func (w *World) Facts(minute int) []Fact
func (w *World) Topology(minute int) problemcore.Topology // Measured ve PodShare gerçeği senaryodan
func Catalog() []Scenario                                  // §7.1'in bütün satır ve varyantları
func Score(sc Scenario, offsetSec int, o Outcome) Report
```
Kabul: aynı tohum aynı baytı üretir. Eğride gün, hafta ve tatil var; istek sayısı Poisson, hata sayısı binom (tam sayı). Katalog §7.1'in tümünü içerir; kısa senaryolarda `OffsetsSec` altı değer taşır. 1300 × 10 dünyası kurulur; ölçülen süre ve bellek rapora yazılır.
### D4 — Gölge kabuk · dosya sınırı: `internal/problemengine/*.go`, `internal/chstore/problem_engine_setting.go`, `internal/chstore/problem_engine_read.go` (hepsi yeni); `main.go`'da worker bloğunda tek bağlama bloğu
```go
// chstore/problem_engine_setting.go
type ProblemEngineSetting struct{ Mode string `json:"mode"` } // off | shadow; "on" bu dilimde reddedilir
func CurrentProblemEngine() ProblemEngineSetting
func (s *Store) LoadProblemEngine(ctx context.Context)                                    // emsal LoadProblemGraphMerge, main.go:762-763
func (s *Store) ReadProblemEngine(ctx context.Context) (ProblemEngineSetting, error)
func (s *Store) SaveProblemEngine(ctx context.Context, c ProblemEngineSetting) error        // geçersiz kip yazılmaz
func (s *Store) SaveProblemEngineShadow(ctx context.Context, r ProblemEngineShadow) error // anahtar problem_engine_shadow, ≤ 256 KB
func (s *Store) SaveProblemEngineIndex(ctx context.Context, raw []byte) error             // anahtar problem_engine_index, ≤ 256 KB
func (s *Store) GetProblemEngineIndex(ctx context.Context) ([]byte, bool, error)
// chstore/problem_engine_read.go — salt okuma; ikisi de FINAL, max_execution_time = 5
func (s *Store) ProblemEngineMLEvents(ctx context.Context, now time.Time, limit int) (rows []MLEvent, truncated bool, err error)
func (s *Store) ProblemEngineDetectorCounts(ctx context.Context, dayStart time.Time) (map[string]int, error)
// problemengine
func ResolveTarget(targetRaw string, callees []string) (id string, n int) // SAF; n = uyan varlık sayısı, yalnız n == 1 çözülmüş
func FromMLEvent(e chstore.MLEvent, callees []string) (problemcore.Event, bool)
func FromLegacyProblem(p chstore.Problem, resolved bool) (problemcore.Event, bool)
func NewTopology(rels []entity.Relation, views []*entity.LiveView, truncated bool) problemcore.Topology // SAF; Measured Faz 1'de hep false
func New(r Reader, live Live, w Writer, leader interface{ IsLeader() bool }) *Engine
func (e *Engine) Start(ctx context.Context) // 60 sn tik
func (e *Engine) Tick(ctx context.Context, now time.Time) error
func Compare(old []chstore.Problem, cur []*problemcore.Problem, now time.Time) chstore.ProblemEngineShadow
```
`Reader` = iki yeni okuma + `OpenProblemsSnapshot`, `ResolvedProblemsBetween`, `EntityRelationsFor`, `GetProblemEngineIndex`, `GetProblemEngineShadow` (yalnız devirde, son başlık için), `GetMLConfig`. `Writer` = iki `Save…`. `Live` = `ClusterViews`, `HostView` (imzalar `evaluator/problem_graph_shadow.go:71-75` ile aynı; `evaluator` içe aktarılmaz, `main.go` var olan nesneyi verir). Kilit anahtarı `coremetry:lock:problem-engine` (emsal `notify/resolved_notify.go:62`). `ProblemEngineMLEvents`: `last_seen ≥ now − 3 saat VE (stage ≠ closed YA DA last_seen ≥ now − 15 dk)`; kolonlar id, detector, signal, stage, service, pod, code, started_at, last_seen, baseline, observed, direction, evidence; `ORDER BY id LIMIT limit + 1`, limit ≤ 5.000. `FromMLEvent`: `stage = closed` → `StClosed`; kanıtta `noDataSince` → `StBlind`; kanıtta `endReason` → `EndReason` (`ml/no_data.go:65-66`); bağımlılık dedektöründe hedef `code`'dan alınır ve `ResolveTarget` ile çözülür. `self-*` satırı `ClsMonitor` olayı olur ve `Tick` kapsamını `Batch.Blind`'a ekler.
Kabul: §5 tablosundaki her aile için eşleme testi; eşlenemeyen aile sayılır. Üç durum eşlemesi. `ResolveTarget`: ad, "@" sonrası örnek adı ve port'suz host eşleşir; iki varlığa uyan ad n = 2 döner (kural emsali `evaluator/problem_graph.go:211-235`). Kesilen okuma o tikte bağ kurdurmaz ve rapora yazılır. Yazma arayüzünde yalnız iki metot var, ikisi de yalnız `problem_engine_*` anahtarına yazar; test kilitler. Blob yalnız içerik değişince ve en çok 5 dakikada bir yazılır. `off` kipinde sıfır okuma; lider değilken sıfır iş. Lider devri: dizin + açık olaylardan `Restore`, kimlikler aynı. Bildirim ve `problems` yazımı yok. Kod varsayılanı `shadow`. Rapor alanları: okunan satır ve süre, kesilme, zayıf bağ payı, günlük tavana değen dedektörler, dizine sığmayan Problem, "gönderirdim" sayısı.
### D5 — Uçtan uca kabul · dosya sınırı: `internal/problemcore/e2e/*.go` (yeni)
`func Run(sc sim.Scenario, offsetSec int) sim.Outcome`: dünya → `detect` → `Batch` → `Step` → `ShouldNotify`; veri payı 2 dk, tik 1 dk. Kabul: katalog her satır, varyant ve kaymada §7.2 eşikleriyle koşar; beklenen ve bulunan tablo olarak yazılır. Geçmeyen senaryo gizlenmez, adıyla raporlanır; `Needs` dolu senaryo iki beklentiyle (onaylı, onaysız) koşar. Arızasız 7 günlük 1300 servis koşusu ayrı testtir (`-short` ile atlanır; atlandıysa "koşmadı" yazılır).
**Test kabuğunda kalan kural.** Asılı servis (yük düşüşü + çağıranlarda hata) `e2e/detector.go`'dadır, `detect`'te değil: e2e sonucu bu parça için ürün kodunu değil test kabuğunu sınar. Ötekiler (OOM ve çökme sayımı, süren olgular, tabansız servisin temiz dakikaları, node/host üstündeki bozuk varlık sayımı) Faz 2'de `detect`'e taşındı.
### Sonraya kalanlar (sırayla)
Admin gölge karşılaştırma ekranı · prod'da kapsama sorgusu · v2 tespit kabuğu (VM okuyucu, saatlik taban bandı, `Measured` gerçeği, kapsama sayaçları) · kuyruk tüketen servisin giriş metriği · HTTP istemci hata oranı · node dedektörü · exception'ın Probleme bağlanması ve fırtına tabanı · `on` kipi (§5'teki sekiz yer, açılış ve geri dönüş adımları, `pm:` yazımı, satırdan devir) · arayüz mockup ve kod · cluster boyutu · sessiz ara halkayı trace kanıtıyla geçme · bakım verisinin tabandan çıkarılması · eski kodun silinmesi.

## 8b. Faz 2 uygulama
Plan 2026-12-30, taban v1.0.20. Motor metrikleri kendisi okur ve §2 kurallarıyla sorunu kendisi bulur. Problems listesi, bildirimler ve eski dedektörler değişmez; yazım yine yalnız `problem_engine_*` ayarlarına gider. Aşağıdaki seri ve sorgu sayıları **elle hesaptır**; prod VM yükü, `le` sayısı ve hangi metrik ailesinin dolu olduğu ölçülmedi.

### Koddan çıkan iki bulgu
1. **Eski okuma 1.000 seride kesiliyor ve bunu fark etmiyor.** `QueryPromQLInstant` cevabı `promapi.MaxSeriesParsed` = 1.000'de keser (`promapi/promapi.go:79`, `promapi/meta.go:77`, `vmetrics/histogram.go`); kesildiği yalnız `ResultRecorder`'a yazılır ve `ml` paketi onu hiç kullanmaz. `servis × le` 1.300 servis × 15 `le` = 19.500 seridir: eski yanıt süresi dedektörü bunun ilk 1.000'ini, yaklaşık 67 servisi görür. `servis × rota` sayımı da aynı tavana takılır. Bu, koddan çıkarımdır; prod'da kesilen sorgu sayısı ölçülmedi. Eski dedektörler bu işte değişmez (operatöre soru, aşağıda).
2. **Bu yüzden taban `ml_series`'ten okunmaz.** Tablodaki `svc_count` ve `svc_p50/p90` aynı kesik cevaplardan yazılıyor (`ml/trace_red.go` `agg.add`). Faz 2 tabanını kendisi, VM'den kurar.

### Anahtar
`problem_engine` ayarına `detect` alanı eklenir: `legacy` ya da `own`. Boş ya da yok = `own` (karar 2026-12-31; önce `legacy`); açıkça `legacy` kaydedilmişse ona uyulur; başka değer reddedilir. `{"mode":"shadow"}` geçerli kalır. PUT'ta `detect` yoksa kayıtlı değer korunur; kayıt okunamıyorsa yalnız `off` yazılır (`detect` boş kalır), `shadow` reddedilir. Denetim kaydına eski ve yeni değer yazılır. `own` değilken okuyucu hiç çağrılmaz: VM ve Thanos sorgusu 0 (test kilitler).
`own` iken v2'nin devraldığı ailelerin eski olayı motora verilmez; kalan aileler (monitör, sonda, ES log, exception, `db-*`, `runtime:*`, kullanıcı kuralı, SLO, `self-*`) eskisi gibi gelir. Anahtar dönünce bellek sıfırlanır; devreden kaynağın açık olayları "kaynak değişti" nedeniyle kapanır.

### Metrik aileleri ve kurallar
Adlar ve seçiciler yalnız var olan yardımcılardan gelir. `S` = servis, `P` = çağıran × hedef, `T` = servis × topic, `C` = cluster sayısı.

| Ölçü (kural) | Kaynak ve ad | Sorgu (hepsi anlık, son tam dakika) | Seri |
|---|---|---|---|
| `error_rate`, istek sayısı | RED aileleri, `anomaly.REDFamilyPins()`: http, grpc_legacy, grpc_stable, http_legacy, spanmetrics (giriş span'i) | Hata: `sum by (svc) (increase(<count>{durum}[60s]))`, dolu aileler tek sorguda `or` + `label_set(…, "cm_q", …)` | ≤ S × aile |
| `resp_median`, `resp_p90`, yük | aynı ailelerin `_bucket`'ı | `sum by (svc, le) (increase(<bucket>[60s]))`; p50, p90 ve istek sayısı (+Inf) Go'da | S × le ≈ 19.500 |
| `dep_error_rate` | `ml` `depFamilies`: HTTP istemcisi, DB, kuyruk; hata = `error_type` dolu | sayı + hata tek sorguda; servis başına en yoğun 20 hedef | ≤ 2 × P |
| `dep_latency` (DB p95), HTTP istemci p50/p90 | aynı ailelerin `_bucket`'ı | VM'de hesaplanan yüzdelik, `[60s]` ve havuz için `[300s]`; yalnız sayıdan seçilen hedefler | ≤ 6 × P |
| `lag` | `kafka_consumer_records_lag_max` (`runtimesig.SigKafkaLag`) | `max by (svc, topic)`; servis başına 20 topic | T |
| `pool_saturation` | yalnız Hikari: `hikaricp_connections_active / hikaricp_connections_max` (`runtimesig`) | `max by (svc, pool)`; lag ile aynı sorguda | servis × havuz |
| `workload_down` | KSM: istenen ve hazır kopya (Deployment, StatefulSet; adlar `rollout`'taki) | Thanos, cluster başına 1 | bozuk iş yükü kadar |
| `oom`, `crash_loop` | KSM: yeniden başlama + son sonlanma nedeni (`ml/pod_oom.go`) | Thanos, cluster başına 1 + yalnız sonuç varsa 1 | ≤ 200 |
| endpoint `error_rate`, `resp_*` | RED aileleri, servis × rota | sayı, hata, p50, p90 tek sorguda; tam taramada ayrıca `[300s]` havuz ve servis başına rota sayısı | aile başına ≤ 6 × 2.000 + S; hata kolu yalnız hatası olan rotalar, ayrı tavanı yok |
| `load`, `hung` | istek sayısından türetilir | ek sorgu yok | 0 |

- OTel DB havuzunun kodda yalnız "kullanılan" ve "bekleme" adı var, üst sınırı yok (`chstore/ml_settings.go:109`). Doluluk yüzdesi Hikari dışında **ölçülemez**; tahmin edilmez.
- Tüketim ve üretim hızının çağrı biçimi doğrulanmadı: `Lag` hız olmadan (`ratesOK = false`) yargılar.
- Servis başına ilk dolu aile kazanır (pin sırası). Üst aile o dakika okunamadıysa alt ailesi olan servis o dakika "ölçülemedi"dir. spanmetrics ayrıca hata kolu olarak, kendi tabanıyla kalır (`ml/svc_error_source.go`).

### Dakikalık bütçe (sert tavan 8 VM sorgusu, tik ≤ 20 sn)
Sıra önceliktir; yer yetmeyen iş o dakika atlanır, ölçüsü "ölçülemedi" sayılır ve rapora yazılır.

| Sıra | İş | Sorgu/dk |
|---|---|---|
| 1 | Servis hata sayısı, tüm aileler | 1 |
| 2 | Servis bucket: en dolu iki aile ayrı, kalanı birleşik | 1–3 |
| 3 | Bağımlılık sayısı ve hatası | 1 |
| 4 | Doygunluk (lag + havuz) | 1 |
| 5 | Taban doldurma ve saatlik okuma, etiket keşfi | kalan yer |
| 6 | Bağımlılık süresi | 1 |
| 7 | Endpoint: 5 dk'da bir tam tarama, arada dar okuma | 1 |

Kararlı durumda 6–8. Thanos ayrı sayılır: ≤ 2 × C /dk. En çok 2 sorgu yan yana, sorgu başına 10 sn. Aile başına geri çekilme eskisiyle aynıdır (5 dk × 2ⁿ, en çok 1 sa) ama bellek ayrıdır: yeni motorun hatası eskisini bekletmez.
- **Yeni istemci metodu gerekir:** seri tavanını çağıran verir (40.000), kesilen ya da kısmi cevap **hata** döner. Gövde sınırı 8 MiB aynen kalır; aşarsa sorgu servis gruplarına (hash) bölünür. 19.500 satır yaklaşık 2–3 MB (hesap).
- **Tamamlanan dakika bir kez okunur** ve bellekteki 12 dakikalık halkaya yazılır. Veri payı 120 sn. Atlanan dakika en çok 2 tik geri tamamlanır.

### Ölçülemedi
Sorgu düştü, kesildi, kısmi geldi, beklemede, etiket yok ya da aile yok → örnek `OK = false`; açık olay `StBlind`, kapanmaz ve temiz sayılmaz. Sorgu tam geldi ama serinin satırı yoksa yine "ölçülemedi"dir; 0 yalnız VM 0 dönünce 0'dır. Hata sorgusunda satırı olmayan ama isteği ölçülen servis 0 hatalıdır, yalnız hata sorgusu o dakika başarılıysa ve durum etiketi varsa.

### Taban ve oynaklık (bellekte, saatlik)
- Servis ve ölçü başına 168 yuva (haftanın saati, takvim saat dilimi). Taban = aynı saatin son 7 gününden **medyan**; en az 3 gün gerekir. Hafta sonu ve tatil sınıfı için aynı sınıf günler yeterse onlar kullanılır.
- **Arıza ayıklama, iki kat:** (1) o saatte aynı serviste P1 ya da P2 kayıt varsa gün atılır (eski çözülmüş Problemler + motorun kendi kapanışları); (2) medyan, kaçan tek kötü günü etkisiz bırakır. Ayıklama 3 günden az bırakırsa taban "zayıf" işaretlenir ve göreli kural çalışmaz.
- Okuma: saat bitince `[1h]` pencereli tek anlık tur. Soğuk açılışta önce şimdiki ve sonraki saatin 1–7 gün öncesi `offset` ile okunur: 7 gün × 2 saat × ~5 sorgu = 70 sorgu. Sıra: şimdiki saatin 3 günü (15 sorgu), oynaklık (32), kalanı (55). Boş yer 2/dk ise yanıt süresi ~8 dk, hata oranı ~24 dk, tamamı ~50 dk sonra hazır olur (hesap).
- **Oynaklık** (`detect.Spread`) 5 dakikalık havuzlardan; en az 250 havuz ister. Soğuk açılışta anlık sorguya 8 `offset` konur: 32 sorguda 256 havuz (~21 saat), sonra 3 güne kadar bellekte birikir. 1.300 servis × 2 ölçü × 8 = 20.800 seri; tavana sığmayan ailede `offset` sayısı düşer. O saatlerin tabanı henüz yoksa beklenen değer serinin kendi medyan oranından hesaplanır; arızalı saat atılır. 250'ye varmadan `Spread` 0 döner, yani kural düz Poisson olur ve oynak serviste fazla öter; bu sürede göreli hata kararı **verilmez**, seri "öğreniyor" sayılır.
- Lider devri ve yeniden başlatma soğuk açılıştır: belleğe geri dönülür, blob'a yazılmaz; yalnız açık olayların tabanı devredilir (aşağıda, "Açık olayların devri"). Öğrenme bitene dek tabanı gelmeyen açık olaylar `StBlind` taşınır, yeni göreli olay açılmaz. Mutlak kural bu sürede yalnız kanıt üretir.
- Bellek (hesap): 1.300 servis × 168 × 16 B ≈ 3,5 MB; bağımlılık çifti tavanı 5.000 ≈ 10 MB. Tavana takılan çift sayılır.

### Temiz bağımlılık
`Measured(çağıran, hedef, sınıf)` yalnız şu durumda doğrudur: çiftin istemci serisi son 5 dakikada en az 3 dakika ölçüldü, yükü ≥ 10 istek/dk, hedef `ResolveTarget` ile **tek** varlığa çözüldü ve sınıfın ölçüsü var (hata için `error_type` etiketi, yavaşlık için bucket). Biri eksikse "bilinmiyor". Yanlış "temiz" gerçek bağı reddeder, o yüzden kuşkuda "bilinmiyor" denir.

### Karar 4, 5, 6 ve 10'un kuralları (onay 2026-12-31)
Yük düşüşü tek başına açmaz; çağıranlar o hedefe hata alıyorsa servis erişilemezdir ve P1 açar (4a, 4b). Tabanı olmayan seride hata ≥ %20 ve 5 dakikada ≥ 30 başarısız istek açar (4c); serinin geçmişi hâlâ okunuyorsa (her lider değişiminde ilk dakikalar) bulgu yalnız kanıttır, okuma bitince ya açar ya kapanır. Mutlak kuralın açtığı arıza kendi tabanına girmez. Lag serisi 10 dakika kesilir ve son lag > 0 ise açar (10). OOM bugünkü gibi açar, CPU kısma yalnız kanıttır (5). Çözülemeyen ad (`UnknownHost`) 5 dakikada ≥ 3 oluşumla P1 açar, altı bilgi olayıdır; sayı eski kuralın ömür boyu sayacının dakikalık farkıdır, eski kural değişmez (6). `-batch` serviste yük hiçbir yönde, lag kesilmesi hiçbir durumda açmaz; yüklem `IsBatchService`. Lag tabanı 1.000 kalır.

### Dilimler (sırayla; her biri tek başına derlenir ve test edilir)
1. **F2-1 Anahtar, okuyucu çekirdeği, servis düzeyi.** `detect` anahtarı; tavanlı VM metodu; bütçe, geri çekilme, halka; taban ve oynaklık; hata oranı, p50, p90, yük (yalnız kanıt). Mutlak kural `e2e`'den `detect`'e taşınır.
2. **F2-2 Bağımlılık ve doygunluk.** Çağıran × hedef hata ve süre, `Measured`, lag ve lag kesilmesi, Hikari havuzu; Thanos'tan iş yükü ayakta değil, OOM, çökme döngüsü. OOM ve çökme sayımı `detect`'e taşınır.
3. **F2-3 Endpoint ve asılı servis.** İki kademeli rota okuması, yük düşüşü, asılı servis; kapsama satırı ve ekranda `detect` seçimi.

Kabul, her dilimde: sahte VM ile uçtan uca tik testi (dakikada ≤ 8 sorgu sayılır), kesik cevapta `StBlind`, `legacy`'de sıfır sorgu, eski motor testleri değişmeden geçer. `e2e` kataloğu dilim öncesiyle aynı sonucu verir.

**F2-1 uygulandı** (`internal/problemdetect`, `internal/problemengine/source.go`). Plandan sapanlar:
- Birleşik hata sorgusu ağır gelip düşerse aile aile bölünür; yalnız düşen aile bekler.
- Etiket keşfi aile başına en çok 2 istek sayılır ve dakikalık tavana dahildir; süresi dolan etiket yer yoksa sonraki dakika tazelenir.
- 8 MiB ya da 40.000 seri aşılınca bölme hash ile değil, servis adının bir karakterine göre `regex` ile yapılır; adlar VM'den listelenir. Listede olmayan ad da tam bir gruba düşer.
- Lider devrinde açık olaylar kimlik dizininden alınır (`varlık|ölçü|başlangıç dakikası`) ve başlıkta "yeniden ölçülüyor" denir. Dizinde öncelik yoktur; devralınan Problemin önceliği yeniden ölçülünce hesaplanır.
- Arıza ayıklama eski motorun P1/P2 kayıtlarını gün gün okur. Bir gün 2.000 satır tavanına takılırsa liste hiç kullanılmaz, yalnız medyan kalır ve kapsama `incidentsUnknown` der.
- Sahte VM'de 4 servisle öğrenme 17, 1.400 servis × 2 bağımlılık × 2 rotayla 25 dakikada bitti; dakikada en çok 8 (ortalama 7,5) sorgu, tik ortancası 1,3 sn, en uzunu 2,7 sn (`fleet_test.go`; süreye sahte VM'in işi dahil, gerçek VM'in cevap süresi değil). Prod'daki süre ve yük ölçülmedi.

**F2-2 uygulandı** (`problemdetect/{sources,dependency,saturation,workload}.go`, `problemcore/detect/fact.go`). Plandan sapanlar ve sınırlar:
- `own` iken `dependency_error_rate`, `dependency_latency`, `svc_downstream_error`, `metric_kafka` ve `pod_oom` eski yoldan okunmaz. `metric_kafka`'nın "fetch kısıtlaması" kanıtı da bu kipte yoktur. `metric_pool` kanıtı yalnız kendi havuz olayımız olan serviste alınmaz.
- Bağımlılık süresi taban doldurmadan sonra gelir ama ona bir sorgu ayrılır; yoksa öğrenme bitene dek hiç ölçülmezdi. Kuyruk istemcisinin p95'i de DB kuralıyla yargılanır.
- "Temiz bağımlılık" ayrıca taban ister ve son 5 dakikada tek ihlale izin vermez; yalnız hata ve yavaşlık sınıfında söylenir.
- Tabanı ya da 250 havuzu olmayan çift ve 3 günlük geçmişi olmayan topic yeni olay üretmez, "öğreniyor" sayılır.
- Çift ve topic tabanı yalnız şimdiki ve sonraki saat için bellekte tutulur, oynaklık havuzu 2 gündür. Aynı hedef iki istemci ailesinde görünürse yalnız yoğun olan izlenir.
- Havuz sorgusu bekleyen bağlantıyı da okur (§2.3 şartı: ≥ %90 ve bekleyen > 0).
- Lag kesilmesi: VM anlık sorgusu son örneği birkaç dakika daha döndürdüğü için olay kesilmeden 10 dakikadan geç görünür. 3 saat dönmeyen seride olay kapanır.
- Thanos: tek sorguda veri varlığı, ayakta değil, yeni OOM ve çökme kolları; yalnız yeni OOM varsa ikinci sorgu. `kube_*_replicas` hiç yoksa cluster "ölçülemedi"dir. Canlı dizinde servisi bulunmayan iş yükü de olay üretir, servisi boş kalır.
- Tek pod'lu iş yükünde tek OOM döngü sayılmaz (bugünkü `chstore.OOMPriority` ile aynı). OOM, çökme, "ayakta değil" ve node üstündeki bozuk varlık sayımı `e2e`'den `detect`'e taşındı; katalog sonucu değişmedi.
- Sahte VM'de 3 servis, 3 istemci ailesi, lag ve havuzla öğrenme 144 dakikada bitti (test); bunun çoğu çiftlerin oynaklığıdır. Prod süresi ve yükü ölçülmedi. Birleşik Thanos ifadesi gerçek bir Thanos'ta koşmadı.

**F2-3 uygulandı** (`problemdetect/endpoint.go`, `problemcore/detect/hung.go`, ekranda `ProblemEngineTab`). Plandan sapanlar ve sınırlar:
- `own` iken `endpoint_impact` da eski yoldan okunmaz. `endpoint_tail`, `op_latency` ve `svc_breadth` kanıt olarak gelmeye devam eder.
- Dar okumaya "eşiğe yakın" diye giriş ölçüsü, eşiğin düz yarısı değil taban ile eşiğin ortasıdır. Düz yarı, 100 ms'den yavaş her rotayı sürekli dar kümede tutardı.
- Dar okuma yalnız izlenen rotaları sorar; sorgu 6.000 karakterle sınırlıdır, sığmayan rota sayılır. Olayı açık rota önce gelir ve tavana takılmaz.
- Rota sorgusu bağımlılık süresinden de sonra, en sondadır. Tarama dakikasında taban doldurma ve etiket tazelemesi ona yer bırakır; dar okuma ancak taban doldurmaya da yer kalıyorsa koşar. Birleşik tarama ağır gelirse aile aile bölünür ve ardışık dakikalara yayılır.
- Rota, servisinin yargılandığı ailede okunur; spanmetrics'in ayrı hata kolu rotada yoktur. Mutlak kural rotaya uygulanmaz.
- Rota oynaklık havuzu yalnız tam taramadan ve geçmişten dolar. Okunan ama süresi gelmeyen rota yalnız hata oranında yargılanır.
- Kök, katalogdaki gibi servistir; rota başlıkta görünür.
- Asılı servis kararı `e2e`'den `detect.Hung`'a taşındı; `e2e` katalog çıktısı taşımadan öncekiyle aynı. Üründe hedefler çözüldükten sonra, yalnız `own` iken üretilir, `Opens = false` gider ve karar bekleyen sayılır (karar 4). Çağıranın hatası yalnız açılışta aranır; olay yük düşüşü bitince kapanır.
- Sahte VM'de 3 servis, 4 rota, 3 istemci ailesi, lag ve havuzla rotaların öğrenmesi 293 dakikada bitti (test); servisler 84 dakikada. Yalnız rotası bozulan serviste olay 9 dakikada doğdu (test, tek servis). Prod'daki süre, sorgu yükü ve `histogram_quantiles` biçimi gerçek VM'de ölçülmedi.

**İnceleme düzeltmeleri uygulandı** (yukarıdaki maddelerle çelişen yerde bu liste geçerlidir):
- **Süren arıza kendi tabanına girmez.** Açık olayın başlangıcından sonrası, kapanmış arıza gibi tabandan ve oynaklıktan çıkarılır. Geçmiş böylece yetmez olursa olay, bölüm sırasında görülen son sağlam tabanla (önce aynı saat, yoksa en son görülen) ve oynaklıkla yargılanır. Yük olayında aynı saatin bölümdeki ilk tabanı kalır.
- **Olay yalnız kendi ölçüsünü ayıklar.** Hata olayı hata tabanını ve oynaklığını, yavaşlama olayı süre tabanını siler; servisin olayı çiftin ve rotanın tabanını silmez. Öteki sınıfın ya da servisin olayı süren günler "kuşkulu"dur: sağlam gün 3'ün (havuz 250'nin) altına inince kullanılır. Son sağlam taban ve oynaklık bölümde değil seride tutulur; olay kapandıktan sonra da, günleri bellekten çıkana dek geçerlidir. Test: 1, 2, 3, 5 ve 8 gündür süren yavaşlamada gelen %15 hata servis, çift ve rotada açılır; 6. günde devralan liderde de.
- **Havuzu yetmeyen çift ve rota** için de saklama süresinin (2 gün) tamamı okunur, en son sırada; devralınan olay bu okuma bitene dek bekler. Test: devirden 20, 60, 180 ve 720 dakika önce başlayan arıza aynı kimlikle, 105 dakika içinde yeniden ölçüldü.
- **Eski kayıtlar.** Tabandan yalnız hata ve yavaşlama sınıfı ile çok sinyalli ML grubu çıkarılır; 24 saatten uzun kayıt hiç çıkarılmaz (medyan iki kötü günü eler). Bedeli: günlerce süren gerçek bir arızanın saatleri, motor onu kendi olayı olarak tanımıyorsa tabanda kalır.
- **Yük 0** ölçülmüş sayılır: servis son bilinen ailesinde yargılanır, olay kapanana dek açık kalır.
- **180 dakika ölçülemeyen olay** "ölçülemedi" nedeniyle kapanır, sessizce düşmez. Asılı servis de yük olayı kaybolunca ya da artışa dönünce kapanır.
- **Devralınan olay**, tabanı devirle gelmediyse, taban okunurken bekler, 180 dakika sayacı öğrenme bitince başlar (`Event.Learning`); en çok 12 saat.
- **`error_type`** yalnız başarısız çağrıda görünür. Hata kolu bu yüzden hep sorulur; bir kez görülünce kabul edilir, geri alınmaz. Hiç görülmeyen ailede hata "ölçülemedi"dir. Eksik (kısmi) etiket cevabı bilinen etiketi silmez; etiket değişince yalnız o kaynağın tabanı yeniden okunur.
- **Bölünen sorgu yeniden birleşir:** 10 dakika, her tekrarda iki katı, en çok 6 saat. Dakikanın işleri sığmıyorsa sıra kayar. Bağımlılık süresi ya da rotaya her dakika bir istek ayrılır; bütçe dar ve geçmiş eksikse geçmişe de bir istek ayrılır, bu sürede bağımlılık aileleri sırayla okunur ve sırası gelmeyen "ölçülemedi"dir.
- **Bağımlılık süresi** çift sayısına göre servis gruplarına bölünür (sorgu başına 2.000 çift, aile başına en çok 16 grup), gruplar dakikalara yayılır ve her biri son 5 dakikayı birlikte okur. Sırasını bekleyen çiftin açık olayı son ölçümüyle taşınır. Bölünmüş ailede taban 4 günden okunur.
- **Saatlik bucket sorgusu** dakikalıktan ayrı bölünür (en çok 8 grup); 422 ve zaman aşımında da bölünür.
- **Çift tavanı:** izlenen çift havuz tavanına takılmaz, izlenmeyenlerin havuzu bırakılır. Tavanda düşen çift tam sayılır.
- Sahte VM'de ölçülen: 3 servis, 2 rota, 3 istemci ailesi, lag ve havuzla tek 422'den sonra öğrenme 171. dakikada bitti; birleşik sorguların **hepsi sürekli** 422 dönerken servisler 159., rotalar 1.373. dakikada. 1.300 servis × 9 HTTP hedefinde süre 8 gruba bölündü ve izlenen 5.000 çiftin hepsi 25 dakikada en az bir kez okundu.
- Kalan sınırlar: bütün aileleri sürekli ağır gelen büyük filoda rota öğrenmesi saatler sürer. 12 saatte öğrenilemeyen devralınmış olay "ölçülemedi" ile kapanır. Tabanı devirle gelmeyen (önceki sürümün yazdığı ya da tavana sığmayan) olayda yeni lider, 3 sağlam günü kalmayan eski bir arızayı yeniden ölçemez; çift ve rota hatasında sınır daha kısadır, yaklaşık bir gün (2 günlük havuzun 250 dilimi sağlam olmalı; 25 saatlik arızada çift ölçüldü, rota ölçülemedi). Böyle bir olay "ölçülemedi" ile kapanır ve arıza sürerken yeniden açılmayabilir. **Seviye kalıcı değişirse** (deploy sonrası) gecikme ve yük olayı 3 gün kararlı seviyeden sonra "yeni olağan" nedeniyle kapanır (aşağıda); hata oranı olayı değer eski olağana dönene dek açık kalır. Rota taraması ve rota tabanı servis gruplarına bölünmez, ağır gelirse yalnız bekler. Prod VM yükü ölçülmedi.

### Açık olayların devri
Uzun süren arızada yeni lider iki yoldan yanılıyordu (sahte VM'de yeniden üretildi): sağlam geçmişi VM'de kalmayan olay, ölçümü geldiği hâlde öğrenmeden 180 dakika sonra "ölçülemedi" ile kapanıyor, arıza sürerken 18 saat sonra yeni kimlikle açılıyor ya da hiç açılmıyordu; dizin Problem başına 4 olay kimliği taşıdığı için 5. ve sonraki çağıranların olayı devirden yarım saat sonra yeni kimlikle doğuyor, aynı arızaya ikinci Problem açıyordu. Kusur servis, çift ve rotanın hata ve gecikme olaylarında ortaktı; iş yükünde yalnız dizine sığmayan olay kayboluyordu.
- Problem açabilen bütün açık olaylar, dizinin sonundaki devir satırında (`e`) kimlik, aile, son sağlam taban ve oynaklıkla taşınır; bir günden eski yük olayı da saat saat tabanıyla. Olağanı gün içinde %10'dan çok değişen hata ve sürede bilinen saatlerin tabanı da gider; tek değer her saate uygulanınca olay arıza sürerken "temiz" kapanıp yeniden açılıyordu. Olağanı düz seride yalnız tabanın hangi saatlerde görüldüğü gider: o saatlerde öteki ölçünün arızasıyla geçen kuşkulu günler tabanın yerine geçmez, görülmeyen saatte yeni liderin kendi okuması kullanılır. En çok 1.000: önce Problem açabilenler, sonra yük; içlerinde en eskiler önce. Mutlak kuralın olayı devirden sonra da Problem açmaz (karar 4).
- Yeni lider bu olayı ilk ölçülen dakikada, geçmişi beklemeden yargılar; "ölçülemedi" yalnız ölçümün gerçekten gelmediği süredir. Kendi okuduğu sağlam taban varsa o öne geçer.
- Önceki sürüm alanı atlar, bu sürüm alanı olmayan dizini eskisi gibi okur. Yer darsa önce bu liste kısalır (eski yük olayları, saatlik tabanlar, en genç olaylar); yeni olağanların ve yük kimliklerinin yeri değişmez. Ek VM sorgusu yoktur.
- Test: 5 saat ile 6 gün süren hata ve yavaşlama, üç kısa liderlikten sonra aynı kimlikle sürdü ve bitince en çok 20 dakikada kapandı; 7 çağıranlı arıza tek Problem kaldı, asılı servis kanıtının kimliği değişmedi. Olağanı günde 10 kat dalgalanan servis, çift ve rotada 5 günlük arıza öğlen, akşam ve gece devrinden sonra tek olay kaldı. Dört gün hata ve hafif yavaşlıktan sonra başlayan yavaşlama serviste, çiftte ve rotada, tersi (önce yavaşlama, sonra hata) çiftte ve rotada devirden sonra bir gün boyunca kapanmadan sürdü. Sınır: dizin 5 dakikada bir yazılır, son 5 dakikada açılan olay devredilmeyebilir. Prod'da ölçülmedi.

### Yeni olağan (operatör kararı, 2026-12-30)
Gecikme (servis, rota, bağımlılık) ya da yük olayı **3 gün kararlı** bir seviyede durursa olay `yeni olağan` nedeniyle kapanır ve taban o seviyeye geçer (`problemdetect/level.go`, `problemcore/detect/settled.go`).

**Hata oranı bu kuralın dışındadır.** Üç gün süren yüksek hata oranı hâlâ kullanıcıya dönen hatadır; "olağan" sayılırsa taban yükselir, göreli eşik onunla birlikte çıkar ve arıza bir daha görünmez. Mutlak eşik (%20 ve 30 başarısız istek) bunu karşılamaz: yalnız tabansız serviste çalışır ve %20'nin altını hiç görmez. Aynı serinin ya da servisinin hata olayı açıkken gecikme ve yük de kabul edilmez. Mutlak kural, doluluk, lag, iş yükü ve asılı servis kapsam dışıdır; asılı sayılan servisin yük düşüşü kabul edilmez.

"Kararlı", olayın içindeki en yeni **72 ölçülmüş saat** için şu dört şarttır:

| Şart | Neyi dışarıda bırakır |
|---|---|
| En çok 3 saat, medyanın 1,5 katının dışında (iki yönde) | Dalgalanan arıza. Her saatten 15 dakika okunur ve pencere saatten saate kayar; saat içindeki dalga ortalamaya saklanmaz |
| İlk ve son 24 ölçülmüş saatin medyanı en çok %10 farklı | Kötüleşen (ya da düzelen) seviye. Bucket çözünürlüğü artışı küçük gösterdiği için sınır dardır |
| Gecikmede günün saatleri seviyelerine göre üç öbeğe ayrılır; her öbekte en yeni ve en eski gün en çok %15 farklı (saat başına en az iki gün varsa) | Yalnız günün bir bölümünde kötüleşen seviye: ötekiler günlük medyanı yerinde tutar. Tek saate değil 8 saatin medyanına bakılır, saatlik gürültü kararı bozmasın diye |
| En yeni 3 saatin her biri medyana %25'ten yakın | Tam kapanacakken gelen yeni sıçrama |

- p50 ve p90'ın ikisi de kararlı olmalıdır (DB çiftinde yalnız p95). Yükte her saat aynı saatin öteki günleriyle kıyaslanır; hafta sonu düşen yük bu yüzden 3 benzer günü bekler. Gecikme düz medyana göre kararlı değilse aynı kıyas onda da denenir (saat başına en az iki gün) ve taban saat saat tutulur: gün içinde dalgalanan serviste kalıcı yavaşlama da kapanır. Komşu saatler arasında günde 4'ten çok 1,5 kat sıçrama varsa dalga değil arızadır, kapanmaz. Her gün aynı saatlerde 1–2 kez gelen yavaşlama ise dalga sayılır.
- **Ölçüm tavanı:** yüzdelik en büyük sonlu bucket sınırını (çoğu ailede 10 sn) aşamaz; ondan yavaş ve kötüleşen servis düz çizgi görünür. Tavana %2'den yakın saat bandın dışında sayılır. Kabul edilince eşiği tavanı aşacak seviye de (ilk yüzdeliğe göre; saat saat tutulan tabanda günün en yüksek saati) kabul edilmez, çünkü sonraki yavaşlama ölçülemezdi. Bu olaylar açık kalır. Tavanı okunamayan seri kabul edilmez.
- **Boşluk sayılmaz:** satırı olmayan, yükü dakikada 10'un (yük olayında 15 dakikada 10 isteğin) altında kalan ya da sorgusu düşen saat 72'ye girmez; daha eskisi aranır, en çok 14 gün geriye. Son iki saat ölçülmediyse karar verilmez. Yalnız mesaide trafik alan serviste "3 gün" bu yüzden daha uzundur: günde 10 ölçülmüş saatle kapanış 7,1. günde geldi (test); 14 günde 72 saati dolmayan (günde ~5 saatten az trafikli) servisin olayı kendiliğinden kapanmaz.
- **Lider devri:** 72 saat bellekten değil VM geçmişinden okunur, olayın başlangıcı kimliğindedir; süre baştan sayılmaz. Kabul edilen seviyeler ve bir saatten eski açık yük olayları `problem_engine_index` blob'unun sonunda, kimliği boş bir satırda taşınır (en çok 300 + 300); önceki sürüm bu satırı atlar. Tavan (256 KB) dolarsa önce Problem kimlikleri yazılır, devir kalan yere sığdığı kadar girer. Devralınan yük olayı yargılanmadan ve geçmiş okunurken kabul edilmez. Çağıranın hatası ölçülemiyorsa ya da "ölçülemedi" ile kapandıysa bitmiş sayılmaz: hedefin yük düşüşü, hata temiz görülene ya da 3 gün hiç görülmeyene dek kabul edilmez. "Ölçülemedi" ile kapandıktan sonra ikinci bir devir olursa, kapanmış hata dizinde olmadığından koruma taşınmaz. Şema değişmez. Kaynak `legacy`'ye alınınca seviyeler atılır.
- **Yeni taban:** kararlı dönemin ilk saatinden öncesi tabana girmez. O saatin 3 günü henüz yoksa sürede kabul edilen medyan kullanılır, yükte karar verilmez. Yeni seviyenin üstüne gelen yavaşlama yine olaydır.
- **Eski seviyeye dönüş:** süre kuralı yalnız artışı gördüğü için sessizdir. Yükte son iki eski olağan saat saat 30 gün tutulur; birine ±%25 yakın yük sapma sayılmaz. Daha büyük düşüş olaydır. Çağıranı hata alan ya da asılı serviste eskiye dönüş de susturulmaz: asılı servis tespiti yük olayına bağlıdır. Üç ve daha çok kez kabul edilen yükte daha eski seviyeye dönüş yeni olaydır (tek başına Problem açmaz).
- **Sorgu:** yalnız 3 günü doldurmuş olay varsa, dakikada en çok 1 ve 8'lik tavanın içinde: artan yerden; her 10 dakikanın birinde geçmiş doldurmadan önce, dolu bütçede de sıra gelsin diye. Sorgu başına 5 seri; ilk okuma birkaç sorgudur, sonra saatte bir. En uzun süredir sorulmayan grup öndedir. Ağır gelen sorguda (422, zaman aşımı) önce saat, sonra seri sayısı yarıya iner; tek serisi de ağırsa yalnız o seri bekler. `legacy`'de hiç sorgu yoktur.
- Sahte VM'de kapanış 3 günden 43–53 dakika sonra geldi (test; servis, çift, rota). Prod'da ölçülmedi.
- **Bedeli:** düzeltilmemiş ama sabit bir yavaşlama 3 günde kapanır. İki günde %10'dan (günün yalnız bir bölümünde %15'ten) yavaş kötüleşme de kararlı sayılır; kabulden sonra ancak yeni seviyenin eşiğini aşarsa yeniden olay olur. Hata şartı yalnız karar anına bakar: her gün birkaç saat açılıp kapanan hata olayının arasında gecikme kabul edilebilir; hata olayının kendisi yine açılır. Yükte sapma saat öbeklerine göre ayrıca sınanmaz. İsteği 0'a inip öyle kalan servis kabul edilmez, yük olayı açık kalır.
- Karşılaştırma ekranı kapanan Problemleri ve kapanış nedenini göstermez; ekrana ve bildirime metin eklenmedi.

### Bu gece dışarıda
*2026-12-31: `on` kipi, kayıt kuralı dosyası ([vm-kayit-kurali.md](vm-kayit-kurali.md)), karar 9'un ölçümü ve eski dedektörlerin 1.000 seri düzeltmesi yapıldı; kalanı geçerli.*

Node, host ve disk tespiti (olayları eski yoldan gelir) · JVM bellek, GC, CPU kısma · OTel havuz yüzdesi (üst sınır metriği yok) · kuyruk tüketen servisin giriş metriği · cluster boyutu (karar 9) · VM kayıt kuralı (karar 7) · exception · bakım verisini tabandan ayrıca çıkarma · tabanı diske yazma · `on` kipi ve yeni liste arayüzü · eski dedektörlerdeki 1.000 seri kesilmesinin düzeltilmesi · prod yük ölçümü.

### Operatöre üç soru (3. karara bağlandı)
1. Eski yanıt süresi dedektöründeki 1.000 seri tavanı düzeltilsin mi? Kapsama artar; bugün görünmeyen servislerden yeni Problem ve bildirim gelir. *Öneri: önce prod'da kesilme sayılsın.*
2. `detect: own` prod'da ne zaman açılsın? *Öneri: önce prep'te bir gün, VM sorgu süresi ve taranan örnek ölçülerek.*
3. ~~Kalıcı seviye değişimi ne zaman yeni olağan sayılsın?~~ **Karar (2026-12-30): 3 gün kararlı seviye**, yalnız gecikme ve yük; hata oranı hariç. Tanımı ve bedeli yukarıda, "Yeni olağan".

## 9. Operatöre kalan kararlar
**2026-12-31: önerilerin hepsi onaylandı.** Tek istisna karar 1'in bildirim kısmı: exception'ın kendi bildirimi ve P1 maili `on` kipinde de **bugünkü gibi devam eder** (kesin karar). Karar 8'in listesi: [eski-motor-silme-listesi.md](eski-motor-silme-listesi.md); karar 9'da yalnız ölçüm rapora girdi.

1. **Exception'ın yeri.** Problems varsayılanında yalnız Problem görünsün; exception ve anomali çipleri kalsın. `on` kipinde exception'ın kendi P1/P2 bildirimi ve P1 anons maili kapansın, yalnız §2.4'teki üç durum bildirsin. *Öneri: evet.* Mevcut işlev ve bildirim değişir.
2. **Gölge varsayılan açık gelsin mi.** Görünen hiçbir şey değişmez; dakikada üç sınırlı CH okuması, 5 dakikada bir topoloji okuması ve en çok iki blob yazımı ekler. *Öneri: evet.* Karar gelene dek varsayılan `off`; yönetici `PUT /api/admin/problem-engine` ile açabilir.
3. **`on` kipine geçiş ölçütü** (§5). *Öneri: Faz 2 tespiti gölgedeyken 7 gün + gözden geçirilmiş P1 farkı. Motor kendiliğinden geçmez; kararı sen verirsin.*
4. **Trafiği kesilen ve tabanı olmayan servis.** Servis sessizliği kapalı kalır. (a) Yük düşüşü tek başına açmasın. *Öneri: açmasın.* (b) Yük düşüşü + çağıranlarda o hedefe hata ya da sonda düşmesi birlikteyse erişilemezlik Problemi açılsın. *Öneri: evet.* (c) Tabanı henüz olmayan serviste mutlak kural (hata ≥ %20 ve ≥ 30 başarısız istek/5 dk) açsın. *Öneri: evet.*
5. **Tek OOM ve CPU kısma.** Bugün ikisi de Problem açıyor (kararlar 2026-11-26, 2026-12-18). *Öneri: OOM kalsın (tek kill P3, döngü P2/P1); CPU kısma tek başına açmasın, kanıt olsun.*
6. **`UnknownHost` tek oluşumda P1.** *Öneri: 5 dk'da ≥ 3 oluşum.*
7. **Prod VM'de kayıt kuralı** (servis × rota, 1 dk: sayı, hata, p50, p90). Tahmini 52 bin seri; motor onsuz da çalışır. *Öneri: Faz 2'den önce kur.*
8. **Eski kodun silinmesi:** hipotez puanlaması, `anomaly-cluster:`, özne terfisi, incident artıkları, kapalı yerleşik dedektörler. *Öneri: `on` kipinde 30 sorunsuz günden sonra, ayrı onayla.*
9. **Aynı adlı servis iki cluster'da:** cluster başına ayrı Problem, VM seri sayısını artırır. *Öneri: yalnız birden çok cluster'da koşan servislerde, maliyet ölçüldükten sonra.*
10. **Tüketici ölçümü kesildi.** Lag serisi 10 dk kesilir ve son lag sıfırdan büyükse Problem açılsın mı? Servis sessizliğinin dar bir benzeridir; batch tüketicide açmaz. *Öneri: evet.*

## 10. İnceleme bulguları
İki inceleme, 17 (S) + 12 (R) bulgu. Kod dayanakları bu oturumda yeniden okundu ve doğru çıktı; reddedilen bulgu yok. Okunmayan iki ayrıntı: bildirim tekrar anahtarının tam biçimi (yalnız dosya başlığı okundu) ve keşif dosyalarına yapılan Davis atıfları. S1'in benzetim sayıları yeniden koşmadı; yön elle hesapla doğrulandı (§2.2).
İşlendiği yer: S1 §2.2, D2 · S2, S3 §3.3 · S4, S15, R1 §3.2 · S5, S12 §3.1 adım 3 · S6, S10 §3.1 adım 5 ve B-ORTAK · S7, S14 §3.4 · S8, R8 §4.1, `Restore` · S9 §2.3 · S11 §2.5 · S13 §2.1, §2.4, §3.4 · S16 §2.2, §2.5, karar 4 · S17, R6 §7.2 · R2, R9, R10, R11 §5 · R3 `EvState`, D4 · R4, R7, R12 D4 · R5 D0, D3.
Önerilen değişiklikten sapılan yerler, birer satır gerekçeyle:
- **S7:** 15/15 yerine 10/10. Eşitlik yetiyor; 15 dk kapanışı 20 dk eşiğinin dışına iterdi. Yeniden açma ayrıca sahibi Problemin kapanmamış olmasına bağlandı.
- **S6, S10, S17, R6:** "hata P1'i 2 tik bekler" ile "P1'de 1 dk teyit" tek kurala indi: erişilemezlik dışındaki her Problem 2 ölçülmüş dakika bekler. Bu yüzden servis ölçüsünde "en kötü ≤ 10 dk" korundu ama medyan 6'dan 8'e çıktı; hız ölçüsü olmayan lag 10 dk eğim beklediği için ikinci sınıfa (≤ 16 dk) alındı.
- **S12:** "zayıf bağ birleştiremez" kuralına "ikisi de analiz durumundaysa birleştirir" istisnası eklendi; yoksa bağımlılığı ölçülmeyen zincir (17c) geliş sırasına göre 1 ya da 2 Problem verirdi. Birleşme şartı "kökler aynı ya da biri ötekini çağırıyor" diye yazıldı; ortak çağıran bu şartı sağlamaz.
- **S4:** zayıf bağda tam sınıf eşliği yerine tek adlı ret kaldı (çağrılan hata, çağıran yalnız yavaş). Tam eşlik, metrik yokken "çağrılan yavaş, çağıran zaman aşımı" vakasını yine bölerdi.
- **S9, S11:** "tüketici ölçümü kesildi" olayının Problem açması karar 10'a bağlandı (servis sessizliği operatör kararıyla kapalı). "≥ 5 servis ve ≥ 300 istek" şartında 5 servis × 12 istek/dk tam 300 eder ve P1 verir; test vakası 10 istek/dk ile yazıldı.
- **R7:** DB tek kimliği `dbEntityID` ile değil, çağıranın `calls` kenarları üzerinden çözülüyor. `dbEntityID` bilerek hiçbir okuma yoluna bağlı değil ve bunu bir test kilitliyor (`chstore/identity.go:388-396`).
- **R1, R3, R4:** Faz 1'de "temiz" bağımlılık durumu üretilmiyor; hangi çağıran × hedef serisinin var olduğunu yalnız Faz 2 okuyucusu bilir ve yanlış "temiz" gerçek bağı reddederdi. İlişki ve canlı dizin okuması için yeni depo metodu yazılmadı: var olan `EntityRelationsFor` ve `entity.LiveIndex` görüntüsü (`entity/live.go:280,364`) yetiyor.

Uygulama sonrası bağımsız inceleme (17 bulgu; hepsi yeniden üretildi) tasarımda şunları değiştirdi: oynak seride güven şartı ve aralıklı arıza yolu (§2.2) · lag'da iki dakikalık erime (§2.3) · node ve host kanıt süresi (§2.3) · iki dip kuralı ve teyit ayrıntısı (§3.1) · "neden sonuçtan sonra gelmez" ve tek çağıranlı hedef (§3.2) · güçlü zincirde adım sınırının kalkması ve eski üyelerin bırakılması (§3.5) · kör olayların devri, yazım hatası sayacı, kip rotası (§4.1, §5).
