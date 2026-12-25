# IIS havuzlarında CPU profili (plan)

Üst belge: `windows-agent-design.md` Faz 6; komşu belge: `iis-tracing-plan.md`. Kapsam: .NET Framework 4.6.2+ havuzları. Yalnız windows-2022'deki
.NET Framework ile denendi. 32 bitte çağrı ağacı henüz eksik (aşağıda), bu çözülene kadar 32 bit "destekleniyor" denmez.
Sabit kararlar: varsayılan KAPALI; havuz havuz seçilir; ajan profili pprof olarak HTTPS ile doğrudan Coremetry'ye gönderir (Collector'dan
geçmez); ajan hiçbir havuzu yeniden başlatmaz; sunucuya başka ürün kurulmaz; v0.10.2715 izlemesiyle birlikte
çalışması şarttır (span kaybı henüz ölçülmedi, dilim 1); OneAgent olan
havuz seçilemez.

**Sıra:** dilim 1 bir kapıdır. Yalnız yerel dosya yazar; gönderim ve arayüz yoktur. Sonraki dilimler onun sonuçlarını bekler.

## Seçilen yol
Ajan, seçilen havuzların CPU'yu nerede harcadığını Windows'un kendi izleme altyapısıyla (ETW) örnekler: çekirdek 1 ms'de bir örnek ve
çağrı yığını verir, metot adları CLR'ın olaylarından gelir. Saf Go, CGO yok. CLR profiler yuvası kullanılmaz, IIS'e bir şey yazılmaz.

Sonucu okurken bilinmesi gerekenler:
- Yalnız CPU'da geçen süre görünür; veritabanı ya da kilit beklemesi görünmez.
- Derleyicinin çağıranın içine gömdüğü (inline) küçük metotlar ayrı satır olmaz, süreleri çağıran metotta görünür.
- Bir havuzdaki bütün uygulamalar tek profilde birleşir.

Elenenler: OpenTelemetry paketinin deneysel profilleyicisi (havuzun yeniden başlamasını ve w3wp içinde bizim kodumuzu ister), ikinci bir CLR
profiler (yuva dolu), EventPipe (.NET Framework'te yok), dışarıdan yığın okuma (32 bit için ayrı .NET yardımcısı, çok seyrek örnek).

## Kanıt
GitHub Actions `deney-iis-profil`, koşu **51840985411**, 2026-12-25, windows-2022, gerçek IIS, geçti (test 538 sn). Tek koşu. Deneme programının
kaynağı yerel `yedek-iis-profil-deneme` dalında (752bfec95) durur; uzak dal silindi, koşunun dosyaları 2026-12-28'de düşer. Toplayıcı ve test
dilim 1'e buradan taşınır. Örnek uygulama aynı işi 7'ye 3 böler: `Sample.Checkout.CalculateTotals` ve `RenderReport`, ikisi de `Spin`'i çağırır.

| Ne | Sonuç |
|---|---|
| Metot adı ve payı | Denetlenen 8 profilin 8'inde iki metot da adıyla; `CalculateTotals` payı %69,2–70,1 (beklenen %70). 10 sn'de 10.071 örnek, aynı sürede sürecin CPU'su 10,4 sn. Elverişli durum: üç metot da `NoInlining` işaretli |
| 64 bit | Çağrı zinciri tam: iki metodun bütün örnekleri `Spin` üzerinden geçiyor |
| **32 bit** | Adlar ve dış metotların payı doğru, ama **örneklerin %46–54'ünde `Spin` kayıp**: `[clr.dll]` doğrudan `CalculateTotals`/`RenderReport` altında görünüyor. `Spin` örneklerin %43–47'sinde görünüyor, doğrusu %89–99 (dış metotların toplamı). Test yalnız dış metotlara baktığı için bunu yakalamadı. Olası neden (kanıtlanmadı): 64 bitlik çarpmayı yapan CLR yardımcısı çağıranını gizliyor |
| 32 bitte adsız çerçeve | Çerçevelerin %5–6'sı `[unknown]`; örnek başına bakılınca örneklerin çoğunda (%90–99) en az bir tane var. 64 bitte yok denecek kadar az |
| pprof geçerli mi | `go tool pprof` okudu; Coremetry'nin `BuildFlameAuto` işlevi 14 dosyayı da ağaca çevirdi |
| Yeniden başlatma | Dört profilde de öncesi/sonrası aynı w3wp PID'leri |
| Bir havuz seçili, diğeri değil | Seçilmeyen havuzun örnekleri bellekte atıldı, profil dosyası oluşmadı; CLR olaylarında seçilmeyen süreçten 0 olay |
| 2715 izlemesi açıkken | İki havuz `aktif` iken profil aynı sonucu verdi. Pencere sırasında span'lerin eksiksiz geldiği DENETLENMEDİ |
| Yetki | LocalSystem olarak koştu; `SeSystemProfilePrivilege` açıldı. Başka hesap denenmedi |
| Kaybolan olay | Bütün pencerelerde 0 |
| HTTPS gönderim | Testin kendi TLS alıcısına, özel CA ile: 6 gönderim, 6 kez 200 |

**Maliyet** (4 çekirdekli CI makinesi, dakikada bir 10 sn pencere, iki havuz, üç tur; izleme açık):

| Ne | Ölçülen |
|---|---|
| Profil süreci | 3 turda 1,22 sn CPU (dakikada ~0,41 sn, bir çekirdeğin ~%0,7'si); en çok 51 MB bellek |
| Ajan servisi / ajanın ikinci süreci (Collector) | Aynı 131 sn'de 0,016 sn / 0,094 sn CPU; 27 MB / 47 MB |
| Giden veri | İki havuz birlikte dakikada 13 KB gövde, TLS ile 17 KB. Küçük örnek uygulama: gerçek uygulamada daha büyük olur |
| Yavaşlama (10 sn'de biten istek sayısı), CPU tam doluyken, yalnız pencere açıkken | Profillenen havuz: 5 çiftin medyanı **%6,1**, toplamda **%12,2** (çiftler: 3,6 · 14,3 · 6,1 · 26,7 · 5,4; iki yüksek değer açıklanamadı, atılamaz). Komşu havuz: medyan %3,0, toplamda %3,4 |
| CPU tam doluyken profil süreci | 13 sn'lik pencerede 1,0–1,4 sn CPU, en çok 65 MB |

Yavaşlama ölçümü zayıftır: tek koşu, 5 çift, hep önce "kapalı", yük üreteci aynı makinede, gecikme ölçülmedi, başlangıçtaki yükün bir bölümü dışarıda
kaldı, izlenmeyen havuz ölçülmedi. Gerçek uygulama ya da çok çekirdekli sunucu için tahmin değildir.

**Kapanış ve ölüm** (deneme programının iki süreci: "ajan" yerine geçen bekçi + profil süreci; gerçek ajan öldürülmedi):

| Ne öldü | ETW oturumu | Dosya |
|---|---|---|
| Normal bitiş | kalmadı | kalmadı |
| Yalnız ajan süreci | ilk bakışta (0,1 sn) yoktu, profil süreci kapattı | kalmadı |
| Yalnız profil süreci | ilk bakışta (0,1 sn) yoktu, ajan süreci kapattı | kalmadı |
| **İkisi aynı anda** | **10 sn sonra hâlâ açıktı** | **`System32\LogFiles\WMI\RtBackup\EtwRTCoremetry-Profiler.etl` kaldı** |
| Sonraki başlatma | kalmadı | kalmadı |

Son dosyayı Windows yazar: okuyanı kalmayan oturumun olaylarını diske alır. Oturum bütün makineyi örneklediği için dosyada **her sürecin** yığın
adresleri ve seçilen havuzların metot adları bulunabilir. Boyutu, büyümesi ve okuma izinleri ölçülmedi. Microsoft'a göre okuyanı olmayan oturum
CPU, bellek ve disk harcar; diske alma sınırlıdır ama sınırı yazılı değildir (`EVENT_TRACE_PROPERTIES`, "real-time").

**Framework metotlarının adı** (System.Web, mscorlib):
- İzlenmeyen havuzda yalnız derlenen metotların adları istenirse 275 olay gelir; uygulama kodu adıyla, framework modül adıyla görünür
  (`[system.web.ni.dll]`).
- Framework adları da istenirse 476.054 olay, 178 MB, 2,7 sn başlangıç, 125 MB bellek, profil sürecinde 1,6 sn CPU. Her turda yapılmaz.
- 2715 izlemesi açık havuzda framework adları kendiliğinden gelir. Nedeni: OpenTelemetry .NET 1.21.0 profiler'ı hazır derlenmiş (NGEN) kodu
  kapatır (`cor_profiler.cpp`, `COR_PRF_DISABLE_ALL_NGEN_IMAGES`), framework de çalışırken derlenir. **Bedeli:** derlenmiş bütün metotların
  listesi her pencerede yeniden gelir; bu küçük uygulamada ~23.000 olay, 8 MB. Büyük uygulamadaki boyutu bilinmiyor.

### Kanıtlanmayanlar
- Windows Server 2016, 2019, 2025 (yalnız 2022 koştu); .NET Framework'ün 4.6.2'den başlayan eski sürümleri.
- Gerçek, büyük bir uygulama: metot sayısı, veri miktarı, yavaşlama, framework adlarının maliyeti, gömülen metotların etkisi.
- Pencere açıkken recycle olan havuz; birden çok süreçli havuz (web garden); 8'den çok süreç.
- OneAgent ya da güvenlik ürünü olan sunucu; dolu sistem oturumu yuvaları (makinede en çok 8). CI'da başka sistem oturumlarıyla çakışma olmadı.
- Gerçek Coremetry alıcısı, belirteç denetimi, ClickHouse'a yazma ve arayüz.
- Gerçek ajanın servis olarak öldürülmesi ve SCM'in yeniden başlatması. LocalSystem dışındaki hesap.

## Sunucudan ne çıkar, ne çıkmaz
Bu bir bilgilendirmedir, veri maskelenmez. Liste deneme kodunun okunmasına ve tasarıma dayanır; testi dilim 1'dedir. Sınıf ve sayfa adları iş ya da müşteri adı taşıyabilir; açmadan önce bilinmelidir.
- **Çıkar:** ad alanı, sınıf ve metot adları; ASP.NET sayfa adları (`ASP.siparis_aspx` gibi); DLL dosya adları (klasör yolu olmadan); havuz/servis
  adı, sunucu adı, ortam; örnek sayıları, CPU süresi, başlangıç zamanı ve pencere süresi.
- **Çıkmaz:** metot argümanları, SQL, URL, istek içeriği, bellek içeriği, dosya yolları, seçilmeyen süreçlerin örnekleri.

Dilim 1'de bir test pprof'un bütün metinlerini okur; dosya yolu ya da URL görürse kırılır.

## Emniyet sınırları (varsayılan, ayar değil)
Bunlar tasarımdır. Denemede yalnız şunlar koştu: sabit adlı tek oturum, 10 sn'lik pencere, iki sürecin birbirini beklemesi, sonraki başlatmada temizlik.
1. Tek oturum, sabit ad (`Coremetry-Profiler`), yalnız pencere açıkken: 60 sn'de 10 sn. Sunucular arasında başlangıç kaydırılır.
2. Pencere başına en çok 8 süreç (Windows'un PID süzgeci sınırı); fazlası sırayla sonraki pencerelere. Süreçler her pencerede yeniden bulunur.
3. Örnekleme aralığına (1 ms) dokunulmaz: makine çapındadır. Seçilmeyen süreçlerin örnekleri bellekte hemen atılır, ağa gitmez. **Diske de gitmez, tek
   istisna:** iki süreç birden ölürse Windows'un yazdığı `RtBackup` dosyası. Ajan bu dosyayı başlarken, `disable` ve `uninstall` sırasında siler.
4. Tavanlar: ETW tamponu işi gören en küçük değerde (deneme 64–256 × 64 KB kullandı; dilim 1 küçültür ve dosya boyutu sınırı işe yarıyor mu bakar);
   pencere başına farklı yığın, metot olayı, metot baytı ve gönderim boyutu sınırlı; aşan kesilir ve sayısı gösterilir.
5. Metot listesi süreç başına tutulur. Tam liste yalnız süreç ilk görüldüğünde ve adsız çerçeve oranı yükselince istenir, her pencerede değil.
6. Ajan kendini durdurur ve nedenini yazar: profil süreci 200 MB'ı ya da üç pencere üst üste bir çekirdeğin %20'sini aşarsa; olay kaybolursa;
   Windows oturumu açmazsa. Yeniden deneme saatte bir. Sayılar başlangıç değeridir, dilim 1 gerçek uygulamada doğrular.
7. Profil ayrı süreçtir (aynı exe) ve ajanla birbirini bekler: biri ölünce öteki oturumu kapatır. Bu süreç Collector'ın job object'ine
   KONMAZ, yoksa ajanla birlikte ölür. İkisi birden ölürse SCM ajanı ilk ölümde 10, ikincide 30, sonrakilerde 60 sn bekleyip başlatır (sayaç 24
   saatte sıfırlanır); ajan ilk iş olarak kendi adındaki oturumu kapatır, dosyayı siler. `disable` ve `uninstall` da önce bunu yapar.
8. **Üçüncü emniyet (dilim 1'de seçilir):** servis hiç başlamazsa oturum sunucu yeniden başlayana kadar CPU, bellek ve disk harcar. Denenecek yollar:
   okuyanı kalmayan oturumu kapatan ikinci bir gözcü ya da pencere başında kurulan zamanlanmış durdurma. Hiçbiri uygun çıkmazsa soru 5 açıkça sorulur.
9. OneAgent ya da başka profiler görülen havuz seçilemez (izlemenin denetimi, `internal/tracing`). Sunucuda OneAgent varsa pencere öncesi yeniden
   bakılır. Bu yalnız seçimi engeller: aynı sunucuda başka havuz profillenirken OneAgent'lı süreçler de örneklenir, verileri atılır (soru 7).
10. **Hesap:** ajan LocalSystem dışında bir hesapla kurulmuşsa (`install -account …`) yetki denetlenir; yoksa profil açılmaz, nedeni
    yazılır. Ajan hesabın yetkisini kendiliğinden genişletmez.
11. **Yalnız HTTPS:** `opamp` adresi `http://` ya da `opamp.insecure: true` ise profil gönderimi başlamaz, nedeni yazılır.

## Dilim 1: kapı
Ajanda ETW toplayıcı ve pprof, ayrı süreç, yukarıdaki sınırlar. `coremetry-agent profile -pool X -out dosya` elle çalışır; servis denemesi için
`agent.yaml`'daki `profiling` bloğu da okunur ama sonuç yine yalnız yerel klasöre yazılır, son 10 dosya tutulur. Ağa hiçbir şey gitmez, arayüz yok.

**Kabul sınırları. Hepsi ÖNERİDİR; ölçümden önce operatör onaylar, ölçümden sonra gevşetilmez.**

| # | Ne ölçülür | Nerede | Önerilen sınır |
|---|---|---|---|
| 1 | Tam zincir (sayfa → `CalculateTotals`/`RenderReport` → `Spin`), 64 ve 32 bit; 32 bitte 64 bitlik çarpması olan ve olmayan iki örnek | CI | Dış metodu içeren örneklerin en az %95'inde tam. Denemede 64 bit %100, 32 bit %45–48 |
| 2 | Pay doğruluğu; ayrıca `NoInlining` işareti olmayan sıradan metotlu bir sayfa | CI | %70'ten en çok 2 puan sapma; gömülen metodun süresi çağıranda |
| 3 | Yavaşlama: rastgele aç/kapa sırası, en az 20 çift, başlangıç yükü dahil, yük üreteci ayrı makinede; izlenen ve izlenmeyen havuz | Test sunucusu, en az 16 çekirdek; CI'da 4 çekirdek | Pencere içinde medyan: profillenen havuz en çok %5, komşu en çok %3; p95 gecikme artışı en çok %10 |
| 4 | Profil sürecinin yükü, gerçek uygulamada | Test sunucusu | Dakika ortalaması bir çekirdeğin en çok %2'si; bellek en çok 200 MB; art arda 30 pencerede 0 kayıp olay |
| 5 | Metot listesi, en az 50.000 metotlu uygulama, izleme açık | CI + test sunucusu | İlk liste en çok 100 MB ve 5 sn; sonraki pencereler ilkinin en çok %10'u |
| 6 | Profil boyutu | Test sunucusu | Havuz ve pencere başına en çok 2 MB (sıkıştırılmış) |
| 7 | Pencere içinde recycle; iki süreçli havuz; 9 süreç | CI | Ajan hatasız; yeni süreç en geç sonraki pencerede, 9 sürecin hepsi iki pencerede görünür; başka sürecin örneği karışmaz |
| 8 | Gerçek servis öldürülür (ajan, profil süreci, ikisi) | CI | Oturum ve dosya: ilk ölümde en geç 30 sn, üçüncüde en geç 90 sn sonra yok |
| 9 | İki süreç ölü, servis başlatılmıyor. Önce üçüncü emniyet kapalı, `RtBackup` dosyası 10 dk izlenir; sonra emniyet açık tekrar | CI | Dosya en çok 64 MB; yalnız Administrators ve SYSTEM okur; emniyet açıkken oturum en geç 5 dk'da kapanır |
| 10 | 2715 izlemesiyle birlikte: pencereden önce, içinde ve sonra span sayısı | CI | Gönderilen istek sayısı = gelen istek span'i sayısı; 0 kayıp |
| 11 | pprof metinleri; LocalSystem dışı hesap | CI | 0 dosya yolu, 0 URL; anlaşılır nedenle ret, yetki değişmez |

Deneme 3. satırı bugünkü sayılarla geçmezdi (medyan %6,1), 1. satırı da 32 bitte geçmez. Bir satır geçmezse sonraki dilim başlamaz; sonuç
operatöre götürülür (örneğin 32 biti dışarıda bırakmak ya da pencereyi seyreltmek).
32 bit düzelmezse ve yine de istenirse 32 bit profilin üstünde kalıcı not durur: "32 bit havuzda bazı çağıranlar eksik olabilir".
2016 ve 2019 için "desteklenir" yalnız o sürümde bu tablo koştuktan sonra yazılır.

## Havuz nasıl açılır (dilim 3–4)
Kurulumda ve sonradan, izlemeden ayrı bir soru; varsayılan cevap HİÇBİRİ:
```
Hangi havuzların CPU profili alınsın? Yeniden başlatma gerekmez. (Enter = hiçbiri; 1,3 ya da 1-3; hepsi):
```
Sessiz: `install -profile-pools "OrdersPool"`, sonradan `pools select -profile-pools …`. Ayar dosyası:
```yaml
profiling:
  iis_pools: [OrdersPool]   # blok yoksa kapalı
```
Coremetry'den: sunucu sayfasındaki havuz listesinde "CPU profili al" düğmesi; süre seçilir (15 dk, 1 saat, sürekli), yönetici yetkisi, denetim
kaydı ve konfig yayınının mevcut onay kuralı. Ajana `profiling: { pools: ["iis:OrdersPool"], until: … }` niyeti gider. İzlemede uzak ayar
yalnız daraltır; burada açabilmesi soru 1'dir. `agent: off` ve `exclude: iis:<havuz>` her zaman kazanır, yerel `profiling.remote: off` uzaktan açmayı
engeller. Bilinmeyen anahtar eski ajanda bütün niyeti geçersiz kıldığı için bu alan yalnız destekleyen sürüme gönderilir.

`profiling` bloğu olan dosyayı eski ajan kabul etmez; eski sürüme dönmeden önce blok silinir (`tracing` ile aynı kısıt).

## Verinin yolu ve belirteç (dilim 2–3)
Profil süreci → pprof (gzip; ilk değer örnek sayısı, ikinci CPU ns) → HTTPS `POST /v1/agent/profiles`, ajanın zaten bağlandığı OpAMP
adresi (:4320), aynı CA ve proxy. Belirteç: ajanın `cma_` belirteci, `Authorization: Bearer`. Sunucuda karma olarak durur, ortama bağlıdır, iptal
edilebilir, arayüz yetkisi vermez. Sunucu belirteci mevcut doğrulayıcıyla denetler, ortamı belirteçten alır (ajanın sözüyle değil), gövdeyi
2 MB'ta reddeder (kesmez), pprof'u açamazsa 400 döner. Ajan başarısız gönderimi bir kez dener, sonra atar; diske kuyruk yazmaz.
- `opamp` bloğu olmayan ajanda profil gönderilmez, nedeni yazılır.
- Chart'ta :4320'nin Route/Ingress'ine bu yol eklenir. TLS şarttır ve belgeye yazılır: chart'ta Route'un TLS'i varsayılan açık ama kapatılabilir,
  Ingress'inki varsayılan boştur.
- Bugünkü `POST /v1/profiles` belirteç sormaz. Ajan onu kullanmaz; geleceği soru 4.

**Span ayrıntısında ne beklenmeli:** servis adı havuzun izlemedeki adıdır, "Top methods" paneli de profili servis adı ve zamanla arar. 60 saniyenin
yalnız 10'u örneklendiği için kısa span'lerin çoğu profil bulmaz; o zaman panel "bu zaman aralığında profil yok" der. Aynı adlı havuz birden çok
sunucuda varsa profil başka sunucudan gelebilir: arama sunucu adını da eşler, eşleşme yoksa profilin sunucusu yazılır.

## Saklama ve okuma sınırları (dilim 2)
Mevcut `profiles` tablosu ve `retention.profiles`; ayrı değer yoksa span süresi (kurulum varsayılanı 7 gün). Ölçülen küçük örnekle havuz ve sunucu
başına günde ~10 MB ve 1.440 satır (hesap, ölçüm değil). Çok sunuculu kurulumda satır başına bir INSERT uygun değildir: alıcı toplu ya da async yazar.
- `ListProfiles` ve `GetProfileBytes` sorgularına `max_execution_time` eklenir. `GetProfileBytes` bugün yalnız `profile_id` ile arar; zaman koşulu da
  eklenir, profil bağlantısı başlangıç zamanını taşır.
- Bugünkü tavanlar: span başına 20 profil, servis özeti 200 (en çok 500), liste 100. Dakikada bir profille tek sunucuda özet 3 saat 20 dakikada,
  liste 1 saat 40 dakikada dolar; 10 sunucuda bunun onda biri. Dilim 2 özeti zaman aralığına yayar ya da önceden birleştirir; kesildiyse yazar.

## Dilimler
| # | İş | Kanıt |
|---|---|---|
| **1 (kapı)** | Yukarıdaki bölüm; yalnız yerel dosya | Kabul tablosu, Windows CI + test sunucusu |
| 2 | Sunucu: :4320'de alıcı, belirteç, sınırlar, toplu yazma, okuma sınırları, chart yolu | Go testleri: belirteçsiz/iptal 401, büyük 413, bozuk 400; yerel yığında yazılan profil `/profiling`'de |
| 3 | Kurulum sorusu, `pools`, `check`, HTTPS gönderim | Windows CI: seçili havuz gelir, seçilmeyen gelmez; `http://` ya da `insecure` ile gönderim başlamaz; `disable`/`uninstall` sonrası oturum ve dosya yok |
| 4 | Coremetry'den aç/kapat, süre, durum ve durma nedeni; span panelinin notu ve sunucu eşlemesi; .NET çerçevelerinin sınıflandırılması | Sözleşme testi (eski ajana gitmez), denetim kaydı; süre bitince pencere açılmadığı CI'da |
| 5 | İsteğe bağlı: izlenmeyen havuzda framework adları (süreç başına bir kez) | Gerçek uygulamada süre, bellek ve w3wp etkisi ölçülür; ağırsa modül adı kalır |

## Açık kararlar (operatör)
1. **Coremetry'den açılabilsin mi, yoksa yalnız sunucuda mı?** Öneri: açılabilsin; sunucuya kalıcı bir şey yazılmıyor, havuz yeniden başlamıyor.
2. **Pencere açıkken bütün makinenin örneklenmesi kabul mü?** OneAgent'lı havuzlar dahil sunucudaki her süreç örneklenir; yalnız seçilen havuzun verisi
   tutulur. Komşu da biraz yavaşlar (tam yükte medyan %3). Öneri: dilim 1 için kabul; sürekli kullanım dilim 1 sonucuna göre.
3. **Profil için uzaktan yönetim (`opamp` bloğu) şart olsun mu?** Öneri: evet; adres ve belirteç orada, ikinci bir belirteç gerekmez.
4. **Belirteç sormayan `POST /v1/profiles` ne olsun?** Öneri: bu işte dokunulmasın, ayrı karar.
5. **Kalan oturum riski:** iki süreç birden ölür ve servis bir daha başlamazsa, sunucu yeniden başlayana kadar CPU, bellek ve disk harcanır ve bütün
   süreçlerin yığın adresleri `RtBackup` dosyasına yazılabilir. Öneri: şimdi kabul edilmesin; dilim 1 boyutu ve üçüncü emniyeti ölçsün, sonra
   sorulsun. Üçüncü emniyet sunucuya zamanlanmış görev yazacaksa ayrıca onay ister. Elle kapatma: `logman stop Coremetry-Profiler -ets`.
6. **2016, 2019 ve en az 16 çekirdekli bir test sunucusu verilebilir mi?** Dilim 1'in 3–6. satırları bunsuz tamamlanmaz.
7. **OneAgent olan sunucuda profil tümden reddedilsin mi?** Birlikte çalışması denenmedi. Öneri: evet, denenene kadar reddedilsin.
8. **Dilim 1'in kabul sınırları uygun mu?** Tablodaki sayılar öneridir; ölçüm başlamadan onay gerekir.
