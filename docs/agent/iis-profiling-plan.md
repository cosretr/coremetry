# IIS havuzlarında CPU profili (plan)

Üst belge: `windows-agent-design.md` Faz 6; komşu belge: `iis-tracing-plan.md`. Kapsam: .NET Framework 4.6.2+ havuzları, 64 ve 32 bit.
Sabit kararlar: varsayılan KAPALI; havuz havuz seçilir; ajan profili pprof olarak HTTPS ile doğrudan Coremetry'ye gönderir (Collector'dan
geçmez); ajan hiçbir havuzu yeniden başlatmaz; sunucuya başka ürün kurulmaz; v0.10.2715 izlemesiyle birlikte çalışır; OneAgent olan
havuza dokunulmaz.

## Seçilen yol
Ajan, seçilen havuzların CPU'yu nerede harcadığını Windows'un kendi izleme altyapısıyla (ETW) örnekler: çekirdek 1 ms'de bir örnek ve
çağrı yığını verir, metot adları CLR'ın olaylarından gelir. Saf Go, CGO yok. CLR profiler yuvası kullanılmaz, IIS'e bir şey yazılmaz.
Yalnız CPU'da geçen süre görünür; veritabanı ya da kilit beklemesi görünmez.

Elenenler: OpenTelemetry paketinin deneysel profilleyicisi (havuzun yeniden başlamasını ve w3wp içinde bizim kodumuzu ister), ikinci bir CLR
profiler (yuva dolu), EventPipe (.NET Framework'te yok), dışarıdan yığın okuma (32 bit için ayrı .NET yardımcısı, çok seyrek örnek).

## Kanıt
GitHub Actions `deney-iis-profil`, koşu **51840985411**, 2026-12-25, windows-2022, gerçek IIS, geçti (test 538 sn). Tek koşu. Deneme programı
atıldı, dal silindi. Örnek uygulama aynı işi 7'ye 3 böler: `Sample.Checkout.CalculateTotals` ve `RenderReport`.

| Ne | Sonuç |
|---|---|
| Metot adı ve payı | 8 profilin 8'inde iki metot da adıyla; `CalculateTotals` payı %69,2–70,1 (beklenen %70). 10 sn'de 10.071 örnek, aynı sürede sürecin CPU'su 10,4 sn |
| pprof geçerli mi | `go tool pprof` okudu; Coremetry'nin `BuildFlameAuto` işlevi 14 dosyayı da ağaca çevirdi |
| Yeniden başlatma | Dört profilde de öncesi/sonrası aynı w3wp PID'leri |
| 64 ve 32 bit | İkisi de çalıştı. 32 bitte çerçevelerin yaklaşık %5–6'sı adsız (`[unknown]`), 64 bitte yok denecek kadar az |
| Bir havuz seçili, diğeri değil | Seçilmeyen havuzun örnekleri atıldı, dosyası oluşmadı; CLR olaylarında seçilmeyen süreçten 0 olay |
| 2715 izlemesi açıkken | İki havuz `aktif` iken aynı sonuç |
| Yetki | LocalSystem olarak koştu; `SeSystemProfilePrivilege` açıldı |
| Kaybolan olay | Bütün pencerelerde 0 |
| HTTPS gönderim | Testin kendi TLS alıcısına, özel CA ile: 6 gönderim, 6 kez 200 |

**Maliyet** (4 çekirdekli CI makinesi, dakikada bir 10 sn pencere, iki havuz, üç tur; izleme açık):

| Ne | Ölçülen |
|---|---|
| Profil süreci | 3 turda 1,22 sn CPU (dakikada ~0,41 sn, bir çekirdeğin ~%0,7'si); en çok 51 MB bellek |
| Ajan servisi / ajanın ikinci süreci (Collector) | Aynı 131 sn'de 0,016 sn / 0,094 sn CPU; 27 MB / 47 MB |
| Giden veri | İki havuz birlikte dakikada 13 KB gövde, TLS ile 17 KB. Küçük örnek uygulama: gerçek uygulamada daha büyük olur |
| Yavaşlama, CPU tam doluyken, yalnız pencere açıkken | Profillenen havuz: medyan %5,2 (toplamda %12,2; 5 turdan 2'sinde pencere KAPALI ölçümü sıçradı). Profillenmeyen komşu: medyan %3,0 (toplamda %3,4) |
| CPU tam doluyken profil süreci | 13 sn'lik pencerede 1,0–1,4 sn CPU, en çok 65 MB |

**Kapanış ve ölüm** (deneme programının iki süreci: "ajan" yerine geçen bekçi + profil süreci; gerçek ajan öldürülmedi):

| Ne öldü | ETW oturumu | Dosya |
|---|---|---|
| Normal bitiş | kalmadı | kalmadı |
| Yalnız ajan süreci | 0,1 sn sonra yoktu (profil süreci kapattı) | kalmadı |
| Yalnız profil süreci | 0,1 sn sonra yoktu (ajan süreci kapattı) | kalmadı |
| **İkisi aynı anda** | **10 sn sonra hâlâ açıktı** | **`System32\LogFiles\WMI\RtBackup\EtwRTCoremetry-Profiler.etl` kaldı** |
| Sonraki başlatma | kalmadı | kalmadı |

**Framework metotlarının adı** (System.Web, mscorlib):
- İzlenmeyen havuzda yalnız derlenen metotların adları istenirse 275 olay gelir; uygulama kodu adıyla, framework modül adıyla görünür
  (`[system.web.ni.dll]`).
- Framework adları da istenirse 476.054 olay, 178 MB, 2,7 sn başlangıç, 125 MB bellek, profil sürecinde 1,6 sn CPU. Her turda yapılmaz.
- 2715 izlemesi açık havuzda framework adları ek istek olmadan geldi: ~23.000 olay, 8 MB, ilk 0,4 sn. Nedeni doğrulanmadı.

### Kanıtlanmayanlar
- Windows Server 2016, 2019, 2025 (yalnız 2022 koştu).
- Gerçek, büyük bir uygulama: metot sayısı, veri miktarı, yavaşlama ve framework adlarının maliyeti.
- Pencere açıkken recycle olan havuz; birden çok süreçli havuz (web garden); 8'den çok süreç.
- OneAgent ya da güvenlik ürünü olan sunucu; dolu sistem oturumu yuvaları (makinede en çok 8). CI'da başka sistem oturumlarıyla çakışma olmadı.
- Gerçek Coremetry alıcısı, belirteç denetimi, ClickHouse'a yazma ve arayüz.
- Gerçek ajanın servis olarak öldürülmesi ve SCM'in yeniden başlatması.

## Emniyet sınırları (varsayılan, ayar değil)
1. Tek oturum, sabit ad (`Coremetry-Profiler`), yalnız pencere açıkken: 60 sn'de 10 sn. Sunucular arasında başlangıç kaydırılır.
2. Pencere başına en çok 8 süreç (Windows'un PID süzgeci sınırı); fazlası sırayla sonraki pencerelere. Süreçler her pencerede yeniden bulunur.
3. Örnekleme aralığına (1 ms) dokunulmaz: makine çapındadır. Seçilmeyen süreçlerin örnekleri bellekte hemen atılır, diske ve ağa gitmez.
4. Tavanlar: 256 × 64 KB çekirdek tamponu; pencere başına farklı yığın, metot sayısı ve gönderim boyutu sınırlı; aşan kesilir ve sayısı gösterilir.
5. Ajan kendini durdurur ve nedenini yazar: profil süreci 200 MB'ı ya da üç pencere üst üste bir çekirdeğin %20'sini aşarsa; olay kaybolursa;
   Windows oturumu açmazsa. Yeniden deneme saatte bir. Sayılar başlangıç değeridir, dilim 1 gerçek uygulamada doğrular.
6. Profil ayrı süreçtir (aynı exe) ve ajanla birbirini bekler: biri ölünce öteki oturumu kapatır. Bu süreç Collector'ın job object'ine
   KONMAZ, yoksa ajanla birlikte ölür. İkisi birden ölürse SCM ajanı 10 sn sonra başlatır, ajan ilk iş olarak kendi adındaki oturumu kapatır.
   `disable` ve `uninstall` da önce bunu yapar. **Kalan açık:** ikisi birden ölür ve servis bir daha başlamazsa örnekleme sunucu yeniden başlayana kadar sürer.
7. OneAgent ya da başka profiler görülen havuz seçilemez (izlemenin denetimi, `internal/tracing`). Sunucuda OneAgent varsa pencere öncesi yeniden bakılır.

## Havuz nasıl açılır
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
yalnız daraltır; burada açabilmesi soru 1'dir. `agent: off` ve `exclude: iis:<havuz>` her zaman kazanır, yerel `profiling.remote: off` uzaktan açmayı engeller.
Bilinmeyen anahtar eski ajanda bütün niyeti geçersiz kıldığı için bu alan yalnız destekleyen sürüme gönderilir.

`profiling` bloğu olan dosyayı eski ajan kabul etmez; eski sürüme dönmeden önce blok silinir (`tracing` ile aynı kısıt).

## Verinin yolu ve belirteç
Profil süreci → pprof (gzip; ilk değer örnek sayısı, ikinci CPU ns) → HTTPS `POST /v1/agent/profiles`, ajanın zaten bağlandığı OpAMP
adresi (:4320), aynı CA ve proxy. Belirteç: ajanın `cma_` belirteci, `Authorization: Bearer`. Sunucuda karma olarak durur, ortama bağlıdır, iptal
edilebilir, arayüz yetkisi vermez. Sunucu belirteci mevcut doğrulayıcıyla denetler, ortamı belirteçten alır (ajanın sözüyle değil), gövdeyi
2 MB'ta reddeder (kesmez), pprof'u açamazsa 400 döner. Ajan başarısız gönderimi bir kez dener, sonra atar; diske kuyruk yazmaz.
- `opamp` bloğu olmayan ajanda profil açılamaz, nedeni yazılır.
- Chart'ta :4320'nin Route/Ingress'ine bu yol eklenir.
- Servis adı havuzun izlemedeki adıdır; böylece span ayrıntısındaki "Top methods" paneli profili bulur. Havuz ve ortam `labels_*` kolonlarına yazılır.
- Bugünkü `POST /v1/profiles` belirteç sormaz. Ajan onu kullanmaz; geleceği soru 4.

## Saklama
Mevcut `profiles` tablosu ve `retention.profiles`; ayrı değer yoksa span süresi (kurulum varsayılanı 7 gün). Ölçülen küçük örnekle havuz başına
günde ~10 MB ve 1.440 satır (hesap, ölçüm değil). Çok sunuculu kurulumda satır başına bir INSERT uygun değildir: alıcı toplu ya da async yazar.
`ListProfiles` ve `GetProfileBytes` sorgularına süre sınırı eklenir.

## Dilimler
| # | İş | Kanıt |
|---|---|---|
| 1 | Ajanda ETW toplayıcı + pprof, ayrı süreç, sınırlar, `coremetry-agent profile -pool X -out dosya` (yalnız yerel) | Windows CI: bu belgedeki tablo gerçek ajanla; ayrıca pencere içinde recycle, SCM öldürme/yeniden başlatma, iki süreçli havuz. Bir 2016 ve bir 2019 test sunucusunda elle |
| 2 | Sunucu: :4320'de alıcı, belirteç, sınırlar, toplu yazma, okuma süre sınırları, chart yolu | Go testleri: belirteçsiz/iptal 401, büyük 413, bozuk 400; yerel yığında yazılan profil `/profiling`'de |
| 3 | Kurulum sorusu, `pools`, `check`, `agent.yaml` bloğu, gönderim | Windows CI: seçili havuz gelir, seçilmeyen gelmez, `disable`/`uninstall` sonrası oturum ve dosya yok |
| 4 | Coremetry'den aç/kapat, süre, durum ve durma nedeni; .NET çerçevelerinin sınıflandırılması | Sözleşme testi (eski ajana gitmez), denetim kaydı; süre bitince pencere açılmadığı CI'da |
| 5 | İsteğe bağlı: izlenmeyen havuzda framework adları (süreç başına bir kez) | Gerçek uygulamada süre, bellek ve w3wp etkisi ölçülür; ağırsa modül adı kalır |

## Açık kararlar (operatör)
1. **Coremetry'den açılabilsin mi, yoksa yalnız sunucuda mı?** Öneri: açılabilsin; sunucuya kalıcı bir şey yazılmıyor, havuz yeniden başlamıyor.
2. **Pencere açıkken bütün makinenin örneklenmesi kabul mü?** Yalnız seçilen havuzun verisi tutulur, ama komşu da biraz yavaşlar (tam yükte medyan
   %3). Öneri: kabul, 60 sn'de 10 sn ile.
3. **Profil için uzaktan yönetim (`opamp` bloğu) şart olsun mu?** Öneri: evet; adres ve belirteç orada, ikinci bir belirteç gerekmez.
4. **Belirteç sormayan `POST /v1/profiles` ne olsun?** Öneri: bu işte dokunulmasın, ayrı karar.
5. **İkisi birden öldürülür ve servis bir daha başlamazsa kalan oturum riski kabul mü?** Öneri: kabul; belgeye elle kapatma komutu yazılır
   (`logman stop Coremetry-Profiler -ets`).
6. **2016 ve 2019 için test sunucusu verilebilir mi?** Öneri: verilmeden o sürümlerde "desteklenir" denmesin.
