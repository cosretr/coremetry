# IIS havuzlarında otomatik izleme (Faz 3, dilim 1)

Üst belge: `windows-agent-design.md` K4–K8, K13. Bu dilim yalnız **.NET Framework (CLR v4) IIS havuzları**dır.
Operatör kararları (2026-12-25): havuzlar kurulumda sorulur (tek tek numara ya da hepsi, adlarıyla); seçilmeyene hiçbir
şey yazılmaz, sorunun varsayılanı hepsidir (sessiz kurulumda bayrak yoksa hiçbiri); kurulum "bekle / şimdi yeniden başlat" diye sorar,
varsayılan bekle; ajan arka planda ya da uzaktan gelen ayarla hiçbir zaman recycle etmez; servis adı havuz adıdır,
sunucu adı eklenmez, kurulumda değiştirilebilir. .NET Core havuzları listelenir, izlenmez. Profiling sonraki dilim.

## Ölçülenler (GitHub windows-2022 ve windows-2025, 2026-12-25)
| Ne | Sonuç |
|---|---|
| havuza değişken yazmak, koruma yok | havuz recycle OLUR; komşu havuz etkilenmez |
| aynı yazışta `recycling/@disallowRotationOnConfigChange="true"` | recycle olmaz (yazma da geri alma da) |
| yazar yazmaz recycle | havuz ESKİ ayarla açılır: WAS yeni dosyayı henüz okumamıştır |
| korumayı 3 sn sonra kaldırmak | bir denemede 4 havuzdan 2'sinin süreci yenilendi |
| 1.21.0, .NET Framework 4.8, 64 ve 32 bit havuz | trace + metrik + giden HTTP geldi; GAC'li ve GAC'siz |
| 64 bit süreçten 32 bit w3wp modül listesi | `LIST_MODULES_ALL` ister |

### Üçüncü deneme: koruma ve bekleme süresi (10 havuz, iki Windows sürümü)
| Ne | Sonuç |
|---|---|
| koruma 1, 3, 10, 20, 60 sn sonra kaldırıldı | 480 havuz-turunda 0 recycle |
| yazdıktan 0 sn sonra recycle | 2025 imajında 10/10, 2022'de 0/10 yeni ayarla (iki imajdan biri kaçırıyor) |
| yazdıktan 1–10 sn sonra recycle | 100/100 yeni ayarla |
| havuz yeniden başladıktan sonra koruma kaldırma | 0 recycle |
| WAS 5172 + 5053 ("could not read / process the change") | bir imajda 1 kez: dosya değiştirilirken okuyamadı |

**Bağlayıcı kural (son satırdan):** WAS bir yazışı kaçırabilir. O durumda korumanın kaldırıldığı yazış, WAS'ın gözünde
"değişken değişti, koruma yok" olur ve havuz recycle olur. Bu yüzden koruma, süreye bakılmaksızın, yalnız havuzun
süreci yazıdan SONRA başlamışsa (yazma ve geri alma için aynı) ya da havuzun hiç süreci yoksa kaldırılır; `guardHold` ek alt
sınırdır. Her yazıştan sonra `settle` içinde WAS 5053/5172 aranır; varsa aynı baytlar korumayla bir kez daha yazılır.
"Şimdi yeniden başlat" ancak bundan sonra çalışır ve sonucu modül kanıtıyla doğrular.

## Sunucuya yazılanlar
1. Paket: `<kurulum klasörü>\dotnet\1.21.0\` (Users okur). Exe'nin içinden açılır; indirme yok.
2. GAC: `netfx\*.dll` + `netfx\<fx>\*.dll` + `.dll.link` hedefleri (üretici kuralı: domain-neutral ve strong-named
   uygulamalar), sürümü hep `1.0.0.0` yazan 8 OpenTelemetry kitaplığı hariç (aşağıda "Ön kontrol"). Yalnız ilk .NET Framework havuzu seçilince. Kaldırmada GAC ve paket yerinde kalır (eski ortamla koşan
   süreç yüklüyor olabilir), yolları yazılır.
3. `applicationHost.config`: yalnız seçilen havuzun `environmentVariables` öğesi + geçici koruma.

Değişkenler: `COR_ENABLE_PROFILING=1`, `COR_PROFILER`, `COR_PROFILER_PATH_32/64`, `OTEL_DOTNET_AUTO_HOME`,
`OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:<otlp_http_port>`,
`OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`, `OTEL_LOGS_EXPORTER=none`,
`OTEL_RESOURCE_ATTRIBUTES=iis.application_pool=<yüzde kodlu ad>`,
`OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED=true` (sorgu metni; aşağıda "SQL adımları"). host.name ve ortam ajanın Collector'ında eklenir.

## Ayar (`agent.yaml`)
```yaml
tracing:
  iis_pools: [OrdersPool, "Payments Api"]   # ya da: all (sonradan açılan havuzlar dahil)
  service_names: { OrdersPool: siparis }     # isteğe bağlı
```
Blok yoksa hiçbir havuz izlenmez (2709'dan yükselten sunucuda davranış değişmez). Ajan bu bloğu her turda dosyadan
yeniden okur; servis yeniden başlatılmaz. Uzaktan niyet yalnız DARALTIR ve adlandırır: `instrumentation: off` hepsini
geri alır (`agent: off` da), `exclude: iis:<havuz>` o havuzu çıkarır, `service_names` `iis:<havuz>` adını ezer; `auto` yerel seçimi genişletmez.

## Servis adı
Uzaktan ad > `tracing.service_names` > havuz adı (küçük harf; `[a-z0-9._-]` dışı `-`; art arda `-` tek; baş/son `-`
atılır; Türkçe harfler ASCII karşılığı). IIS'in hazır havuzları (`DefaultAppPool`, `.NET v4.5`, `.NET v4.5 Classic`,
`Classic .NET AppPool`): tek sitesi varsa site adı, yoksa `<sunucu>-<havuz>`. Aynı sunucuda iki havuz aynı ada düşerse
kurulum uyarır, ajan ikisini de olduğu gibi bırakır (aynı uygulamanın iki havuzu olabilir).

## İzlenmeyen durumlar (hiçbir şey yazılmaz, neden gösterilir)
CLR v4 değil (`v2.0` ya da No Managed Code) · IIS < 10 · .NET Framework < 4.6.2 (`Release` < 394802) · paylaşılan IIS
ayarı (`redirection.config` `enabled="true"`: yazı bütün çiftliğe giderdi) · havuz varsayılanlarında değişken var ·
başka profiler: havuz ortamında, `W3SVC`/`WAS` `Environment` değerinde ya da makine ortamında farklı `COR_PROFILER`,
ya da koşan w3wp'de bilinen izleme modülü (`oneagent*`, Datadog, New Relic, AppDynamics, Instana, Elastic) · uygulamanın
`bin` klasöründe kendi OpenTelemetry'si · `web.config`'i izlemenin kitaplığını eski sürüme yönlendiriyor · ajan LocalSystem değil · bu ajan derlemesinde paket yok.

## Akış
Her 5 dk'da, niyet değişince ve kurulum/`pools` komutunda, makine çapında tek kilitle:
1. Oku: `applicationHost.config`, `tracing` bloğu, niyet, durum dosyası `state\iis-tracing.json`.
2. Fark: istenen − yazılı → ekle; yazılı − istenen → geri al; ad/port/sürüm değiştiyse ikisi TEK yazışta.
3. Önce durum dosyası (geri alma bilgisi `iispool.Change`), sonra config: okunan baytlar hâlâ aynıysa `ReplaceFileW`
   (ACL korunur); ardından `appcmd list config -section:system.applicationHost/applicationPools` doğrulaması, başarısızsa eski
   ayar geri yazılır (hangi baytlarla: aşağıda "bölüm 3"). Çökmeden sonra durum dosyası ile config karşılaştırılıp gerçeğe göre düzeltilir.
4. Koruma: yazıyla (geri alma dahil) birlikte konur; yukarıdaki bağlayıcı kurala göre ayrı bir turda, yazıdan en az
   `guardHold` (5 dk) sonra kaldırılır. Operatörün kendi `disallowRotationOnConfigChange`
   değerine dokunulmaz: `true` ise öyle kalır; açıkça `false` ise havuz izlenmez, neden yazılır (sonradan `false` olursa: bölüm 3).
5. Kanıt: havuzun w3wp'si (komut satırı `-ap "<ad>"`) yazıdan sonra başlamış ve `OpenTelemetry.AutoInstrumentation.Native.dll`
   yüklü → `aktif`; eski süreç → `bekleyen-restart`; yeni süreç, modül yok → `hata` (CLR istek gelince yüklenir: 10 dk
   beklenir).
6. Emniyet: izleme açıldıktan sonra havuz kapanırsa (WAS 5002) ya da w3wp 10 dk içinde ≥3 kez çökerse (WAS 5009/5011,
   sayılır; Application Error 1000 yalnız çöken modülün adını ekler) o havuzun değişkenleri geri alınır, havuz `geri-alındı` olur ve operatör
   yeniden seçene kadar bir daha denenmez. Event Log uyarısı yazılır.

## Komutlar
- `install`: `tracing` yoksa ve ekran etkileşimliyse havuzları sorar. Sessiz: `-iis-pools all|none|"A,B"`; verilmezse
  hiçbir havuz seçilmez ve bunu söyler. `-recycle-pools` yoksa sessiz kurulum recycle etmez.
- `pools`: listeyi durumlarıyla gösterir; `pools select` aynı soruyu sonradan sorar (`-iis-pools`, `-recycle-pools` geçer).
- `check`: seçili havuzları ve engelleri yazar. `disable` ve `uninstall` önce bütün havuzları geri alır (recycle yok);
  geri alınamayanı adıyla ve nedeniyle yazar.
- Recycle yalnız bu komutlarda, operatör onayıyla: yazıdan en az `settle` sonra `appcmd recycle apppool`, yalnız çalışan
  ve seçilen havuzlar, sırayla; sonra kanıt adımı (5) ekrana yazılır.

## Ekran (Türkçe)
```
Bu sunucudaki IIS havuzları:

  No  Havuz          Durum      Site                 Coremetry'deki adı
   1  OrdersPool     çalışıyor  Orders, OrdersApi    orderspool
   2  Payments Api   çalışıyor  Payments             payments-api
   3  ReportsPool    durmuş     Reports              reportspool
   -  LegacyPool     izlenemez: başka bir izleme aracı var (OneAgent)

Hangileri izlensin? (Enter = hepsi; seçmek için: 1,3 ya da 1-3; hiçbiri): 1,2

  OrdersPool    -> orderspool
  Payments Api  -> payments-api
Adlar doğru mu? (Enter = evet, h = değiştir):

İzleme, havuz yeniden başlayınca devreye girer.
  1) Bekle: havuzun kendi yeniden başlamasında devreye girsin
  2) Şimdi yeniden başlat: OrdersPool, Payments Api
     (ilk istekler yavaşlar, bellekte tutulan oturumlar düşer)
Seçiminiz [1]:
```

## Paket
`hostagent/internal/dotnetauto`: derleme etiketi `dotnetauto` ile üretici zip'i exe'ye gömülür; etiketsiz derlemede paket
yoktur. Zip repoya girmez; `hostagent/scripts/fetch-dotnet-auto.sh` sabit sürüm + sabit sha256 ile indirir (release.yml ve
Windows CI). Açılış: geçici klasör, yol denetimi, sonra yeniden adlandırma; tamamlandı işareti hash taşır.

## Uygulamada netleşenler (bölüm 1: motor)
Planın sustuğu ya da yanlış çıktığı yerler; kod `hostagent/internal/tracing`.
- **Geri alma iki yazıştır.** Değişkenler hemen gider, koruma havuz yeniden başlayınca. "Bayt bayt eski hâl" ancak o zaman
  olur; `disable`/`uninstall` çalışan havuzda korumayı bırakmak zorundadır ve adıyla yazar. Koruma durdukça IIS o havuzu
  operatörün kendi ayar değişikliğinde de kendiliğinden yeniden başlatmaz. Durum dosyası kalır, sonraki geri alma sürdürür.
- **Korumanın kalkması kuraldan bir adım sıkıdır.** Yeni süreç tersini gösteriyorsa (izlenende `clr.dll` var, bileşen yok;
  geri alınanda bileşenimiz hâlâ yüklü), süreç okunamıyorsa ya da IIS'in son yazışı okuduğu doğrulanmadıysa kalkmaz.
- **Yazış doğrulaması** `settle` (15 sn) sonra olay günlüğünden yapılır, sonucu durum dosyasında durur (ajan o arada
  durursa sonraki tur sorar). İkinci kez de kaçarsa Event Log uyarısı yazılır, bir saat yeniden yazılmaz, recycle reddedilir.
- **Yazıdan sonraki `settle` içinde açılan süreç** eski ortamla açılmış sayılır.
- **.NET Runtime 1026 okunmaz:** ne havuz ne süreç adı taşır; aynı çöküşü WAS ikisiyle birlikte bildirir.
- **`hata`** yalnız `clr.dll` yüklüyken ve 10 dk sonra; istek almamış havuz `bekleyen-restart` (`istek-bekliyor`) kalır.
- **Ek engeller:** ajanın OTLP alıcısı kapalı; olay günlüğü, süreç ya da uygulama klasörü okunamıyor (LocalSystem'in
  erişemediği ağ paylaşımı dahil); son uzaktan ayar bilinmiyor; kurulum klasörü korumalı değil; değişkenlerimizden biri
  havuzda zaten var. OneAgent varsa duran havuz da izlenmez (yüklenip yüklenmeyeceği görülemez).
- **İzlenen havuzda sonradan başka araç görülürse** bizimki geri alınır.
- **Elle silinen değişken** yeniden yazılmaz, havuz yeniden seçilene kadar `elle-silindi`.
- **Kimsenin seçmediği servis adı** yazıldığı gibi kalır (havuza ikinci site eklenince ad değişmez).
- **`appcmd` dosyayı kabul etmezse** iki kez daha sorulur, sonra eski ayar konur; havuzlar yeniden seçilene kadar durur.
- **Klonlanan sunucu:** yazılanlar kayıtta kalır (config de klonlandı), geçmiş silinir. Bozuk durum dosyası `.damaged` olur,
  bizim değişkenler config'ten tanınır; korumanın kimin olduğu bilinemeyeceği için o durur.
- **Blok da durum dosyası da yoksa** IIS'e hiç bakılmaz.
- **Port değişikliği** ajan yeniden başlayınca geçerlidir: havuzun değişkeni ile Collector'ın alıcısı aynı dosyayı okur.
- Windows'ta KOŞMADI (yalnız derlendi ve vet edildi): `ReplaceFileW`, kilit, `appcmd`/`wevtutil` çıktıları, WAS olay alan
  adları, modül listesi, GAC kaydı. Entegrasyon testi bunları doğrulayana kadar varsayımdır.

## Uygulamada netleşenler (bölüm 2: ekran, komutlar, paket)
Kod `hostagent/cmd/coremetry-agent/pools*.go`, `internal/config/tracing_edit.go`; operatör belgesi `windows-agent-iis-izleme.md`.
- **Soru servis kurulduktan sonra, başlamadan önce sorulur.** `-iis-pools` adları ise kurulumdan önce denetlenir: olmayan ad varsa
  hiçbir şey kurulmaz. Blok varken bu seçenekler reddedilir (`-endpoint` ile aynı kural); değiştirmenin yolu `pools select`.
- **`hepsi` = `all`:** sonradan açılan havuzlar da izlenir; ekran bunu seçimden hemen sonra yazar.
- **Boş cevap hepsidir** (operatör, 2026-12-25: OneAgent gibi); yeniden seçimde boş cevap bugünkü seçimi korur. `hiçbiri` `iis_pools: []` yazar,
  sonraki kurulum yeniden sormaz. Sessiz kurulumda bayrak yoksa blok yazılmaz.
- **`pools select` eski seçimin yerine geçer;** seçimden çıkacak havuz varsa adıyla sorulur, Enter = hayır. Şu an izlenemeyen ama
  seçili havuz numarasını korur. `geri-alındı` havuzun nedeni listenin altında yazar: yeniden seçmek yeniden denemektir.
- **Yeniden başlatılan** yalnız ekranda (ya da bayrakla) adı geçen, seçili, değişkeni yazılmış ve eski süreçle çalışan havuzdur. Seçimden
  çıkarılan havuz başlatılmaz.
- **`pools select` yalnız kurulu exe'den** (başka derleme başka paket taşıyabilir) ve ajan `disable` edilmemişken çalışır.
- **`agent.yaml` düzenlemesi** yalnız `tracing` satırlarını değiştirir; sonuç geri okunur, başka ayar değişmişse dosyaya dokunulmaz.
- **`uninstall` ikinci kez,** servis yokken de çalışır: yeniden başlamış havuzlarda kalan korumayı kaldırır. İlk çalıştırmada değişken
  silinemeyen havuz varsa servis yine kaldırılır (operatör 2026-12-15: ajan her zaman kaldırılabilmeli), adı yazılır, çıkış kodu 1.
- **Yükseltme** (`uninstall` + `install`) havuzları geri alıp yeniden yazar: süreçler gönderdiği hâlde `bekleyen-restart` görünür.
- **Yönlendirilen çıktı** konsolun kod sayfasıyla yazılır (PowerShell 5.1 öyle okur); konsol yoksa UTF-8.
- **Açık soru (operatör):** `uninstall`, yeniden başlamamış havuzda korumayı bırakıp adını yazıyor. Bunun yerine o anda "şimdi yeniden
  başlatılsın mı" diye sorsun mu? Motor ikisini de destekler; plan "recycle yok" dediği için sorulmuyor.
- Windows'ta KOŞMADI: ekran, `pools`, kod sayfası, entegrasyon testi (`hostagent-windows-iis` işi, iki imaj, ~15 dk). Etkileşimli soru
  CI'da da koşmaz (konsol yok); yalnız saf testle doğrulandı.

## Uygulamada netleşenler (bölüm 3: inceleme)
Planın kendi bağlayıcı kuralıyla çeliştiği ya da sustuğu yerler.
- **Eski ayara dönüş de bir yazıştır.** Plan "eski baytlar geri yazılır" diyordu; değişkenler ile koruma aynı yazışta giderse havuz
  recycle olur. Dönüşte değişkeni değişen her havuza koruma konur, sonra bağlayıcı kurala göre kalkar. Çıplak eski baytlar yalnız WAS o
  yazışı okuyamadığını (5053/5172) bildirmişse yazılır. Aynı kural, son anda araya giren başka bir programın dosyası geri konurken de
  geçerlidir. Dosya her denemede, değiştirmeden hemen önce yeniden karşılaştırılır.
- **İzlenen havuzda koruma sonradan açıkça `false` yapılırsa** koruma yazılamaz. Değişkenler yalnız geri alınır ve yalnız: havuzun süreci
  yoksa (yazıdan hemen önce yeniden bakılır). Çöken havuz için de istisna yoktur: ajan hiçbir havuzu kendiliğinden yeniden başlatmaz.
  Süreci olan havuza dokunulmaz, adı ve nedeni yazılır; havuz durunca ya da ayar kaldırılınca geri alınır.
- **Değişkenlerimizden biri bile elle silinmişse** (yalnız `COR_ENABLE_PROFILING` de olabilir) hepsi silinmiş sayılır: kalanlar geri alınır,
  havuz `elle-silindi` olur. Uzaktan ad, port ya da yükseltme geri getirmez. Değeri değiştirilen değişkenin üstüne yazılmaz.
- **Durum dosyası kaybolursa** duran korumanın kimin olduğu bilinemez: durur ve `disable`/`uninstall` onu her seferinde adıyla yazar.
  Durum dosyası, config değişmeden önce diske yazdırılır (fsync).
- **Paket klasörü** yalnız içeriği üretici arşiviyle bayt bayt aynıysa, fazladan dosya yoksa ve her öğenin sahibi yöneticiyse kabul edilir;
  değilse yeniden açılır. Kurulum klasörünün sahibi kurulumda Administrators yapılır; başkasınınsa hiçbir havuz izlenmez.
- **Kilit** mutex değil, `inetsrv\config\coremetry-agent.lock` dosyasıdır (yalnız yöneticiler açabilir, tutan süreçle silinir): adlı bir
  mutex'i herhangi bir kullanıcı önce açıp geri almayı engelleyebilirdi.
- **Uzaktan kapatma Collector'ı beklemez.** Geçerli bir ayar bu sunucu yüzünden uygulanamazsa (Collector dosyası reddedildi, disk dolu)
  yalnız kapattıkları (`instrumentation: off`, `exclude`) hemen geçerli olur ve diskte durur; açtıkları ve adlar Collector'la gelir.
- **`PSModulePath`** GAC kaydını yapan Windows PowerShell'e geçirilmez: PowerShell 7'den başlatılan kurulumda modüller yüklenemezdi.
- **Kalan risk:** kurulum klasörünün ÜST klasörü (ör. `D:\Coremetry`) denetlenmez; ona yazabilen biri, ajan dururken alt klasörü değiştirebilir.
  Veri klasörüne kurulumdan önce konmuş dosyaların sahibi de değişmez. İkisi de bu dilimden eskidir ve ajanın exe'si için de geçerlidir.
- Windows'ta KOŞMADI: kilit dosyası, sahip değiştirme ve okuma, tek denemelik `ReplaceFileW`, 5.1'in ortamı (testleri var, CI koşacak);
  koruması `false` olan havuzun geri alınması gerçek IIS'te hiç denenmedi.

## Hızlı çökme koruması ve birleşme testi (2026-12-27)
- **Neden:** çökmelere 5 dakikada bir bakılıyordu; IIS varsayılanı 5 dakikada 5 çökmede havuzu kapatır ve havuz kapalı kalır.
- **Nasıl:** servis System günlüğündeki WAS 5002, 5009 ve 5011 kayıtlarına abonedir (`EvtSubscribe`, `watch_windows.go`; yoklama ve araç
  çalıştırma yok). Kayıt, değişkenlerimiz yazılı bir havuzunsa hemen bir tur koşar. Karar kuralı aynı: 10 dakikada 3 çökme. Üçüncü çökmeden
  sonraki süreç eski ortamla açılabilir; geriye bir çökmelik pay kalır.
- **Değişmeyen:** ajan havuzu yeniden başlatmaz, kapanan havuzu açmaz. Abonelik kurulamazsa bir kez loga yazılır, 5 dakikada bir yeniden denenir;
  5 dakikalık turlar sürer.
- **Sınır:** `rapidFailProtectionMaxCrashes` değeri 5'ten küçük olan havuz ve bir saniyeden sık çöken uygulama. Çökmeden hata dönen ya da
  yavaşlayan uygulama görülmez.
- **Hızlı yol (2026-12-30, `rescue.go`):** CI'da geri alma 11 koşunun hepsinde 4. çökmeden sonra yetişti, bir koşuda 5. süreç de
  değişkenlerle açıldı. O koşunun günlüğü: 3. çökme 20:45:01, dosyanın yazılması 20:45:04–05 (20:45:20'deki satır, yazımdan sonra IIS'in
  okuması için beklenen 15 saniyenin sonudur), 4. çökme 20:45:05. Yani 3–5 saniye yazımdan önceki işlere gitti: süren turun bitmesi,
  süreç dökümü, iki `wevtutil`, `appcmd` ön kontrolü. Bunların payı günlükten ayrılamıyor.
  - Üçüncü çökmeyi abonelik kendisi sayar (kural aynı: `tripped`), süren turu keser ve yalnız çöken havuzun değişkenlerini siler. Okunan:
    `agent.yaml`, ajanın kaydı, sunucu bilgisi, `applicationHost.config`. Kilit, "dosya değiştiyse baştan" ve IIS reddederse eskisini geri
    koyma aynı. `appcmd` kontrolü, çöken modülün adı ve 15 saniyelik doğrulama yazımdan sonradır; doğrulamayı ardından gelen tur yapar.
  - Hızlı yolun yapamadığını tur yapar: `disallowRotationOnConfigChange="false"` olan havuz, okunamayan `agent.yaml`, meşgul dosya. Bir
    yazım için bir kez denenir.
  - Geri alma yazımı bozulursa (IIS reddeder ya da son anda başkası yazar) çökme kararı kayıtta kalır; eskiden sayım sıfırdan başlıyordu.
  - Aynı yazımda açılan iki havuzdan biri geri alınınca, o yazım henüz doğrulanmamış olsa da ötekinin çökme sayımı sürer (kayıtta
    `counting`). Sayım yalnız havuzun kendisi yazılınca ya da Windows, IIS'in yazımı okumadığını bildirince baştan başlar.
  - Sınır: konsol komutu (`pools select`) kilidi 15 saniyeyi aşkın tutabilir; hızlı yol başka süreci kesmez, bekler.
  - `agent.log`: `variables taken out … after the last crash (noticed, lock, read, written)`; test aynı satırı `RESULT` olarak yazar.
- **Birleşme testi** (`integration_iis_join_windows_test.go`): dışarıdan `traceparent` ile gelen istek 64 bit havuza girer; oradan
  HttpWebRequest ve WCF ile 32 bit havuza, HttpClient ile sunucu dışındaki servise gider. Bütün span'ler tek trace'te ve kopuksuz olmalı.
  Çağıran "kaydetme" (`00`) derse kimlik yine taşınır ama span oluşmaz: örnekleyici varsayılanı böyledir.

## SQL adımları (2026-12-28)
**Şikâyet:** izlenen uygulamanın trace'inde SQL adımı hiç çıkmıyor; veritabanı SQL Server. Uygulamanın hangi sürücüyü kullandığı bilinmiyor.
Gerçek IIS'te (windows-2022, paket 1.21.0, .NET Framework 4.8, SQL Server LocalDB) sürücü sürücü denendi:

| Uygulamanın sürücüsü | Adım | Sorgu metni |
|---|---|---|
| `System.Data.SqlClient` (.NET Framework'ün içindeki ve NuGet 4.9.0), Entity Framework 6.5.1 | var | bu değişiklikten önce yalnız saklı yordam adı; şimdi var |
| `Microsoft.Data.SqlClient` 1.1.4, 2.1.7, 4.1.1, 5.2.2, 6.0.2 | var | var |
| `Microsoft.Data.SqlClient` 3.0.1, 3.1.7 | **yok** | - |
| `System.Data.OleDb`, `System.Data.Odbc`: `OleDbCommand.ExecuteReader()`, `OleDbDataAdapter.Fill()`, `OdbcCommand.ExecuteReader()` | **yok** | - |
| Aynı ikisi, ortak türle (`DbCommand`) çağrılınca (ExecuteReader, ExecuteScalar, ExecuteNonQuery) | var, `db.system.name=other_sql` | var |

Adımı hiç göstermeyen ölçülen durumlar 3. ve 4. satırdır. Collector adımı süzmüyor, ekran da gizlemiyor.

- **3.x neden yok:** bu sürüm .NET Framework'te sorguyu bileşenin beklediğinden başka biçimde bildiriyor, bileşen de atıyor; üretici 4.0'da
  düzeltti, 3.x'te düzeltmedi. Hiçbir ayar değiştirmiyor. Kalan yol uygulamanın sürecine kendi kodumuzu koymak ya da kitaplığını
  değiştirmekti; uygulamayı riske attığı için yapılmadı. `pools` ve kurulum sorusu bu uygulamaları not olarak yazar, izlemeyi engellemez.
  Yalnız uygulamanın `bin` klasöründeki DLL görülür.
- **OleDb / Odbc neden yok:** bileşen yalnız `DbCommand`'dan devralınan metotları izliyor; bu iki sürücünün kendi `ExecuteReader()`'ı onlardan
  değil. İkisi de .NET Framework'ün içinde olduğu için uygulamanın kullanıp kullanmadığı dosyalardan anlaşılmaz, not yazılamaz.
- **Metin:** `OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED=true`. Bileşen bellekte, yalnız `System.Data`'nın sorguyu bildiren tek metodunu
  değiştirir; değiştiremezse olduğu gibi bırakır, adım metinsiz çıkar.

**Değerler gitmez.** Metindeki sabitleri bileşen `?` yapar, parametrelerin yalnız adı kalır (`@p`). `READER 4111` gibi değerler konarak denendi: metin,
`N'…'`, tırnaklı metin (`quoted_identifier off`), sayı, onaltılık, `IN (…)`, `sp_executesql` değerleri, yorum satırı, hata veren sorgu, ASMX, WCF,
async. Değer hiçbir span'in hiçbir alanında çıkmadı. Tablo ve kolon adları kalır; adın içinde değer varsa (`siparis_4111`) o da kalır.

**İstek başına yük.** Aynı uygulamanın dört kopyası; istek başına 5 sorgu, 100 istek/sn, ısınmış, sıra rastgele, 10 tur. Fark tur tur alınır, köşeli
parantez %95 aralığıdır. İşlemci süresi göndermeyi de kapsar.

| | izlenmiyor | izleniyor, metin yok | izleniyor, metin var | metnin payı |
|---|---|---|---|---|
| kısa sorgu, ortanca | 1,10 ms | 1,26 ms | 1,26 ms | 0,00 ms [-0,02; 0,11] |
| kısa sorgu, p95 | 1,26 ms | 1,40 ms | 1,38 ms | +0,01 ms [-0,09; 0,43] |
| kısa sorgu, işlemci | 0,57 ms | 0,73 ms | 0,73 ms | +0,01 ms [0,00; 0,12] |
| kısa sorgu, span başına veri | - | 111 bayt | 208 bayt | +97 bayt |
| uzun sorgu, ortanca | 20,8 ms | 20,9 ms | 20,9 ms | -0,01 ms [-0,13; 0,26] |
| uzun sorgu, p95 | 27,0 ms | 26,0 ms | 26,7 ms | +0,7 ms [-1,1; 3,4] |
| uzun sorgu, işlemci | 0,74 ms | 0,94 ms | 1,24 ms | +0,31 ms [0,27; 0,32] |
| uzun sorgu, span başına veri | - | 111 bayt | 558 bayt | +447 bayt |

- Uzun sorgu kötü durumdur: 30'dan çok sabit, her seferinde başka metin; bileşen temizlediği metni önbellekten bulamaz. Payı sorgu başına 0,06 ms işlemci.
- İzlenmeyen iki kopyanın işlemci farkı (ölçümün gürültüsü) 0,01 ms. 200 olmayan cevap 0. Veri, sıkıştırılmadan önce ve öznitelik metinleridir.
- Ölçüm yaklaşık 25 dakika sürdü; bir dakikalık koşu 0,01 ms'lik farkları ayıramaz. Yük üreten program aynı makinedeydi.

**Zaten izlenen havuz.** Yeni ajan 11. değişkeni korumayla yazar, havuz yeniden başlamaz; metin havuzun bir sonraki yeniden başlamasıyla gelir. O zamana
kadar listede `bekleyen-restart` yazar ve geçici koruma durur, izleme eskisi gibi sürer. Ölçülen: önceki sürümün ajanı beş havuzu izlerken exe
değiştirildi, hiçbir havuzun süreci değişmedi. Geri alma (`disable`, `uninstall`) `applicationHost.config`'i bayt bayt eski hâline getirdi. Bu değişkenle çöken
uygulamada geri alma koruması aynıdır (birim testi).

**Sizin değeriniz kalır.** Değişken havuzda, IIS servislerinde ya da makinede zaten yazılıysa ajan yazmaz, geri alırken de silmez. Metni kapatmak için
havuzda değeri `false` yapın. Silmeyin: ajanın değişkenlerinden birini silmek izlemeyi kapatır.

**Kimi etkileyebilir.** Ayar, `System.Data`'nın `Microsoft-AdoNet-SystemData` olaylarını değiştirir: önceden yalnız saklı yordam adı taşıyan alan artık sorgunun
tamamını, değerleriyle taşır. Olay sunucudan çıkmaz, ama aynı süreçte ya da ETW ile bu olayları dinleyen başka bir araç (örneğin Application
Insights SDK'sı ya da uygulamanın kendi `EventListener`'ı) artık tam metni alır. Böyle bir uygulamada değeri `false` yapın. Birlikte çalışmaları denenmedi.

**Ölçülmeyen:** operatörün uygulaması, gerçek SQL Server (LocalDB kullanıldı), 8.192 karakterden uzun sorgular, SQL Server dışındaki sürücüler.

## Ön kontrol ve ortak kitaplıklar (2026-12-28)
Kod `internal/tracing/precheck.go`, `internal/netasm`, `internal/dotnetauto` (`shadows`, `Shadowing`).

**Ölçülen** (gerçek IIS, windows-2022, paket 1.21.0; örnek uygulamalar .NET Framework 4.7.2):
| Uygulama | İzlenmiyor, paket GAC'ta | İzleniyor |
|---|---|---|
| kendi OpenTelemetry'si 1.3.2, 1.9.0, 1.15.0 | **500** (`FileLoadException`, DiagnosticSource 11.0.0.0) | çalışır; 8 kitaplık GAC'ta değilse **500** |
| kendi OpenTelemetry'si 1.21.0, 1.22.0 | çalışır | çalışır |
| `bindingRedirect` 0–65535 → 8.0 | çalışır | **500** (`TypeLoadException`) |
| DiagnosticSource 5, 6, 8; Extensions 2.1, 6, 8; Json 4.7, 6, 8; Protobuf 3.6–3.25 | çalışır | çalışır, trace ve metrik gelir |
| Protobuf 3.37.1 (paketten yeni) | çalışır | çalışır |

- **Neden:** OpenTelemetry .NET'in çekirdek kitaplıkları her 1.x sürümünde `1.0.0.0` yazar. .NET bu yüzden GAC'taki kopyayı uygulamanın
  `bin` klasöründekinin yerine koyar, uygulama izlenmese de.
- **Düzeltme:** bu 8 kitaplık GAC'a hiç konmaz; bileşen kendi klasöründekini yükler. Öteki kitaplıklar üreticinin kuralıyla kalır.
- **Eski kayıt:** v0.10.2734 ve öncesinin koyduğu kopyalar servisin ilk turunda çıkarılır, havuz seçili olmasa da. Yalnız bizim dosyamızla
  bayt bayt aynı olan silinir. Ölçülen: temiz izlenen havuz kesilmez ve yeniden başlayınca trace göndermeyi sürdürür; bozulmuş uygulama kendi havuzu
  yeniden başlayınca düzelir. **İstisna:** kendi OpenTelemetry'si olan ve eski ajanın izlemeye aldığı havuz (değişkeni yazılı ya da süreci
  bileşenimizle çalışıyor). O uygulama kopyalar silindiği anda 500 verir; ajan bir şey silmez, `pools` havuzun adını yazar.
- **Yükseltme (ölçülen, `uninstall` + `install`, v0.10.2734'ten):** bozuk uygulama, kopyalar silindikten sonraki ilk yeniden başlamada düzeldi;
  temiz havuz aynı süreçle sürdü, yeniden başlayınca da trace gönderdi. İstisna havuzunda hiçbir şey silinmedi, uygulamalar çalışmayı sürdürdü;
  izlemesi geri alındığı için kendisi de bir sonraki yeniden başlamada hata verebilir, `pools` bunu yazar.
- **Denetim** yalnız okur: `web.config` (`runtime/assemblyBinding`) ve `bin` klasöründe adı pakettekilerle aynı olan DLL'lerin kimliği. Sonuç üçtür:
  izlenemez (kendi OpenTelemetry'si; paketteki sürümü daha eskiye yönlendiren `bindingRedirect`; dosyaları okunamıyor), not (izlenirken yeni ana
  sürümle çalışacak kitaplıklar; SQL adımı görünmeyecek `Microsoft.Data.SqlClient` 3.x), sessiz.
- **Hazır derlenmiş kod:** havuzda `OTEL_DOTNET_AUTO_CLR_ENABLE_NGEN` açıksa izlenemez. Ölçülen: bu ayarla bileşen `OpenTelemetry` kitaplığını
  bulamıyor ve uygulama 500 veriyor. Varsayılan kapalıdır.
- **Ne zaman:** `pools`, kurulum sorusu ve havuza ilk yazıştan hemen önce. Paket sürümleri exe'nin içindeki arşivden okunur.
- **İzlenen havuz geri alınmaz:** çalıştığı görülmüştür; bulunan şey not olarak yazılır.
- **Görülmeyen:** `machine.config` ve üst klasörün `web.config`'i, `bin` dışından yüklenen ya da kodla seçilen kitaplık (`AssemblyResolve`,
  `probing`), birleştirilmiş (ILMerge) kitaplık, karıştırılmış (obfuscated) kod.

## Yük ölçümü (2026-12-28)
`TestWindowsTracingLoad`, elle başlatılan iş `IIS izleme yükü` (`.github/workflows/iis-load.yml`). Aynı uygulamanın izlenmeyen iki kopyası ve izlenen
bir kopyası; her tur havuz soğuk açılır, sıra rastgele, makinede o an tek uygulama çalışır. Fark tur tur alınır, köşeli parantez %95 aralığıdır
(bootstrap). İzlenmeyen iki kopyanın farkı ölçümün gürültüsüdür. windows-2022, 4 işlemci, 16 tur.

| İzleme açıkken fark | 64 bit | 32 bit |
|---|---|---|
| açılışta ilk istek | 0,24 → 4,25 sn (+4,00 [3,99; 4,01]) | 0,21 → 2,66 sn (+2,45 [2,45; 2,45]) |
| iş isteği (5 ms dış çağrı + hesap), ortanca | 6,65 → 6,77 ms (+0,15 [0,04; 0,20]) | 5,97 → 6,03 ms (+0,06 [0,05; 0,06]) |
| aynı istek, p95 | 7,45 → 7,58 ms (+0,14 [0,02; 0,20]) | 6,44 → 6,50 ms (+0,06 [0,05; 0,07]) |
| aynı istek, işlemci | 1,41 → 1,52 ms (+0,10 [0,07; 0,12]) | 0,90 → 0,97 ms (+0,08 [0,07; 0,08]) |
| boş istek, işlemci | 0,39 → 0,46 ms (+0,07 [0,05; 0,10]) | 0,29 → 0,33 ms (+0,05 [0,05; 0,05]) |
| boş isteğin tavanı (4 işlemci dolu) | %22 düşük | %20 düşük |
| özel bellek (64 bitte çöp toplayıcının ayırdığı alana göre oynuyor) | +22 MB [11; 147] | +32 MB [26; 33] |
| çalışma kümesi | +62 MB [62; 64] | +67 MB [66; 67] |

- **Yükten fazlası yok:** iki bitte de 200 olmayan cevap 0, çökme ve kapanan havuz 0; 15 dakikalık sürekli yükte bellek iki kopyada da düz.
- **Trace kaybı yok:** sabit yükte iş isteği başına 2, boş istek başına 1 span'in hepsi alıcıya vardı.
- **Göndermenin payı** 6 turluk ikinci koşuda ölçüldü (64 bit): gönderme dahil iş isteğinde +0,10 ms [0,08; 0,11], boş istekte +0,10 ms [0,09; 0,11]
  işlemci. Ajanın iki sürecinin payı istek başına 0,01–0,03 ms.
- **Ağır olan tek yer açılış.** Süre bütünüyle işlemci zamanıdır: bileşen .NET Framework'ün hazır derlenmiş kodunu kapatır, uygulama ilk istekte
  yeniden derler. Hazır kodu açmak çare değil, uygulama 500 veriyor (yukarıda). Büyük uygulamada daha uzun sürmesi beklenir.
- **Çaresi ölçüldü, varsayılan değiştirilmedi:** havuz 20 istek/sn altında yeniden başlatıldı, 64 bit, 8'er kez. En uzun cevap izlemesiz 0,19 sn,
  izlemeyle 4,4 sn (her yeniden başlamada 70 kadar istek 1 sn'yi geçti), izleme ve IIS ön yüklemesiyle 0,03 sn. Ön yükleme IIS'in Application
  Initialization özelliğidir: havuzda `startMode="AlwaysRunning"`, sitede `preloadEnabled="true"`, `web.config`'te `<applicationInitialization>` ile
  uygulamanın çok kod çalıştıran bir sayfası. Yeni süreç istekleri ancak o sayfa cevap verince alır.

**Ölçülmeyen:** gerçek, büyük bir uygulama; veritabanı çağrısı (SQL izlemesi); aynı anda birkaç izlenen havuz; başka profiler ya da güvenlik ürünü;
Windows Server 2016, 2019, 2025. Yük üreten program, ajan ve alıcı aynı makinedeydi: mutlak sayılar değil farklar okunmalıdır.

## Kabul (Windows entegrasyon testi)
Seçili havuz: yazıda pid değişmez, komşu havuz değişmez → elle recycle → `aktif`, sahte OTLP alıcısında doğru
`service.name` ve `iis.application_pool` → seçimden çıkar → pid değişmez, değişkenler yok, koruma var → elle recycle ve
`guardHold` → config bayt bayt eski hâl. 32 bit havuz.
Farklı `COR_PROFILER`, kendi OpenTelemetry'si, her sürümü eskiye yönlendiren `web.config` → yazım yok, neden ekranda, uygulama çalışır. Eski
ajanın GAC kopyaları → seçilmeyen uygulama 500 verir, ajanın turu kopyaları siler, izlenen havuz kesilmez. Art arda çöken uygulama → beşinci çökmeden önce otomatik geri alma, havuz açık kalır. `disable`/`uninstall` → değişken kalmaz; yeniden
başlamamış havuzda yalnız koruma kalır ve adıyla yazılır. SQL Server'a üç çağrı yapan sayfa → üçü de istek trace'inde, metniyle; sorgulardaki
değerler hiçbir span'in hiçbir alanında yok. `bin`'inde `Microsoft.Data.SqlClient` 3.x olan uygulama → `pools` adını yazar.
