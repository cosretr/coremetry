# IIS uygulamalarını izleme (Windows ajanı)

Ajan, seçtiğiniz IIS uygulama havuzlarındaki .NET Framework uygulamalarının trace ve metriklerini kod değişikliği olmadan
Coremetry'ye gönderir. Seçmediğiniz havuza hiçbir şey yazılmaz. Ajanın kurulumu: [windows-agent-kurulum.md](windows-agent-kurulum.md).

## Neler izlenir

| | |
|---|---|
| İzlenir | .NET Framework 4.6.2 ve üstü, CLR v4 havuzu, IIS 10 (Windows Server 2016 ve sonrası), 64 ve 32 bit havuz |
| İzlenmez, listede nedeni yazar | .NET Core / .NET 5+ ("No Managed Code") ve CLR v2 havuzları; başka izleme aracı (OneAgent, Datadog, New Relic…) olan havuz; paylaşılan IIS ayarı kullanan sunucu |

## Havuzları seçme

`install` yönetici PowerShell'de çalıştırılınca havuzları listeler ve sorar: hangileri izlensin, Coremetry'de hangi adla görünsün,
havuz şimdi mi yeniden başlasın. Bütün cevaplar verilmeden hiçbir şey yazılmaz. Sonradan, ajanın kurulu olduğu klasörde:

```powershell
.\coremetry-agent.exe pools            # havuzlar ve durumları
.\coremetry-agent.exe pools select     # seçimi değiştir
```

Soru sormadan (dağıtım aracıyla):

```powershell
.\coremetry-agent.exe install -endpoint otel-gateway.example.internal:4317 -env prep -iis-pools "OrdersPool,Payments Api"
.\coremetry-agent.exe pools select -iis-pools all -recycle-pools
```

- `-iis-pools`: `all` (sonradan açılan havuzlar dahil), `none` ya da virgülle ayrılmış havuz adları. Sunucuda olmayan ad hatadır,
  hiçbir şey kurulmaz. Adında virgül olan havuz yalnız sorudan seçilebilir.
- `-recycle-pools`: seçilen ve çalışan havuzları hemen yeniden başlatır. Yazılmazsa hiçbir havuz yeniden başlatılmaz.
- Seçim `agent.yaml` dosyasındaki `tracing` bölümünde durur. Bölüm varken `install` yeniden sormaz.

### Coremetry paketiyle kurulumda

Ayarlar → Agents → Sunucu ekle ile indirilen paketteki tek komut (`.\coremetry-agent.exe install`) önce Collector bağlantısını dener, ajanı
kurar ve başlatır; aynı soruları en son sorar.

- IIS yoksa bu adım atlanır. Konsol yoksa (dağıtım aracı) soru sorulmaz: `-iis-pools` yazılmadıysa hiçbir havuz izlenmez ve sonradan
  seçmenin komutu yazılır.
- `-iis-pools` ile verilen ad sunucuda yoksa hiçbir şey kurulmaz.
- Soruları Ctrl+C ile bırakmak ya da bu adımdaki bir hata ajanı kaldırmaz; ajan çalışmayı sürdürür, komut neyin tamamlanmadığını yazar.
  Aynı komutu yeniden çalıştırınca, seçim yapılmamışsa yeniden sorulur.
- Aynı komut kurulu ajanı yükseltir. `agent.yaml`, seçili havuzlar ve adları olduğu gibi kalır. Seçim varken farklı bir `-iis-pools`
  uygulanmaz ve hata olarak yazılır; seçim `pools select` ile değişir.

### Ön kontrol

Ajan havuza bir şey yazmadan önce uygulamanın `web.config` dosyasına ve `bin` klasörüne bakar. Yalnız okur, uygulamada hiçbir şeyi değiştirmez.
Seçimden önce sonucu görmek için `pools` yeter.

| Ne bulursa | Ne olur |
|---|---|
| Uygulama kendi OpenTelemetry'sini taşıyor | `izlenemez`: izleme açılsa uygulama hata verirdi |
| Sunucunun ortak kitaplık klasöründe (GAC) başka bir ürünün koyduğu, farklı sürüm OpenTelemetry | `izlenemez`: .NET izlemenin kitaplığı yerine onu yükler, uygulama `TypeLoadException` ile hata verirdi. Dosyanın yolu listede yazar. Ajan onu kendiliğinden silmez: başka bir uygulama kullanıyor olabilir. Elle kaldırmak için aşağıda "GAC'taki yabancı OpenTelemetry" |
| `web.config` izlemenin kitaplığını eski bir sürüme yönlendiriyor (`bindingRedirect`) | `izlenemez`: aynı neden. `oldVersion` aralığını uygulamanın kullandığı sürüme kadar daraltırsanız izlenebilir |
| `web.config` ya da `bin` okunamıyor | `izlenemez`: uyumu görülemiyor |
| Uygulamanın kitaplıkları izlemenin taşıdığından eski | İzlenir. Listenin altına not düşülür: uygulama izlenirken bu kitaplıkların yeni sürümüyle çalışır. Önce test ortamında deneyin |
| Uygulama `Microsoft.Data.SqlClient` 3.x kullanıyor | İzlenir. Not düşülür: bu sürümün SQL çağrıları trace'te görünmez (aşağıda "SQL adımları") |

Zaten izlenen havuz bu yüzden geri alınmaz; bulunan not olarak yazılır. Uygulama hata veriyorsa havuzu `pools select` ile seçimden çıkarın (ya da
Coremetry'de `exclude: iis:<havuz>` yazın) ve havuzu yeniden başlatın.

## SQL adımları

SQL Server çağrıları trace'te ayrı adım olarak, sorgu metniyle görünür. Metindeki değerler sunucudan çıkmadan `?` olur, parametrelerin yalnız adı kalır.
Trace'te SQL adımı hiç yoksa uygulamanın sürücüsüne bakın:

| Sürücü | SQL adımı |
|---|---|
| `System.Data.SqlClient`, Entity Framework 6 | Çıkar |
| `Microsoft.Data.SqlClient` 1.x, 2.x, 4.x ve üstü | Çıkar |
| `Microsoft.Data.SqlClient` 3.x | Çıkmaz. `pools` uygulamanın adını yazar. 4.x ya da üstüne geçince çıkar |
| `System.Data.OleDb`, `System.Data.Odbc` | Çoğu kullanımda çıkmaz (`OleDbCommand.ExecuteReader()`, `OleDbDataAdapter.Fill()`). `pools` bunu göremez |

- v0.10.2735 ve öncesinden yükseltmede sorgu metni, havuz bir sonraki kez yeniden başlayınca gelir. O zamana kadar listede `bekleyen-restart` yazar; izleme
  eskisi gibi sürer.
- Metni istemiyorsanız havuzun `OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED` değişkenini `false` yapın ve havuzu yeniden başlatın. Değişkeni silmeyin: silmek
  izlemeyi kapatır.
- Uygulamada Application Insights gibi, .NET'in SQL olaylarını kendisi dinleyen bir araç varsa o araç artık sorgunun tamamını, değerleriyle görür.
  İstemiyorsanız aynı değişkeni `false` yapın.

## Yeniden başlatma

İzleme, havuz yeniden başlayınca devreye girer; o zamana kadar listede `bekleyen-restart` yazar.

- **Bekle (varsayılan):** havuzun kendi yeniden başlaması beklenir (IIS varsayılanı 29 saatte bir).
- **Şimdi:** IIS yeni süreci açar, eskisi elindeki istekleri bitirip kapanır. İlk istekler yavaşlar; bellekte tutulan (InProc) oturumlar düşer.

Ajan arka planda, yükseltmede ya da Coremetry'den gelen ayarla hiçbir havuzu yeniden başlatmaz. Yalnız siz bu komutta istediğinizde ve
yalnız ekranda adı yazan havuzları başlatır.

## Sunucuya ne yazılır

| Ne | Nerede |
|---|---|
| İzleme paketi (OpenTelemetry .NET 1.21.0, exe'nin içinden açılır, indirme yok) | `<kurulum klasörü>\dotnet\1.21.0` |
| Paketin .NET Framework kitaplıkları (OpenTelemetry'nin çekirdek kitaplıkları hariç) | Genel derleme önbelleği (GAC) |
| Seçilen havuzun 11 ortam değişkeni (`COR_…`, `OTEL_…`) | `applicationHost.config`, yalnız o havuz |
| Geçici `disallowRotationOnConfigChange="true"` | Aynı havuz; bu yazışın havuzu yeniden başlatmasını önler |
| Geri alma bilgisi | `state` klasöründeki `iis-tracing.json` |

Geçici ayar, havuz yeniden başladıktan ve en az 5 dakika geçtikten sonra kendiliğinden kalkar. O ayar dururken **sizin o havuzda
yaptığınız ayar değişikliği de havuzu kendiliğinden yeniden başlatmaz**; değişikliğin geçerli olması için havuzu siz yeniden başlatın.

## Geri alma

| Komut | Etkisi |
|---|---|
| `pools select`, havuzu seçmeden | O havuzun değişkenleri silinir |
| `disable` ya da `uninstall` | Önce bütün havuzların değişkenleri silinir, sonra ajan kapanır ya da kaldırılır |
| Coremetry'de `instrumentation: off`, `agent: off` ya da `exclude: iis:<havuz>` | Aynısı, uzaktan; Collector çalışmıyorsa da |

- Hiçbiri havuzu yeniden başlatmaz. Çalışan uygulama yeniden başlayana kadar izleme bileşenini yüklü tutar.
- `disable` ve `uninstall` geçici ayar için en çok 5 dakika bekler. Ctrl+C beklemeyi keser.
- Henüz yeniden başlamamış havuzda geçici ayar kalır ve komut o havuzun adını yazar. Havuz yeniden başladıktan sonra aynı komutu bir daha
  çalıştırın: ayar kalkar, `applicationHost.config` eski hâline döner. `uninstall` ajan kaldırıldıktan sonra da bunun için çalışır.
- İzlenen havuzda `disallowRotationOnConfigChange` ayarını siz `false` yaptıysanız, değişkenleri silmek çalışan havuzu yeniden başlatırdı.
  Ajan bunu yapmaz, adını yazar. Havuzu durdurun (ya da o ayarı kaldırın): ajan çalışıyorsa 5 dakika içinde, `disable` ya da `uninstall`
  için komutu yeniden çalıştırınca silinir.
- Ajanın kaydı (`iis-tracing.json`) kaybolduysa geçici ayarın kimin olduğu bilinmez. Ajan ona dokunmaz, adını yazar; siz yazmadıysanız
  IIS'ten kaldırın.
- Değişkenlerden birini elle silmek de izlemeyi kapatır: kalanları ajan siler ve havuz yeniden seçilene kadar yazmaz.
- Paket klasörü ve GAC kayıtları kalır, çünkü çalışan bir uygulama kullanıyor olabilir.

## GAC'taki yabancı OpenTelemetry

Yönetici olarak açılmış komut penceresinde, sunucuda:

| Komut | Ne yapar |
|---|---|
| `coremetry-agent gac` | Yalnız listeler: dosya yolu, dosya sürümü, tarih, kimlik, şu an kullanan havuz ve servisler, GAC'taki kurulum kaydı |
| `coremetry-agent gac -remove` | İzlemeye engel olanları yedekler, yedeği doğrular, sorar, kaldırır |
| `coremetry-agent gac restore` | Yedekten aynı kopyaları geri koyar ve doğrular. Birden çok yedek varsa sorar ya da `-backup <ad>` ister |

- Konsol yoksa (dağıtım aracı) `-remove` ve `restore` yalnız `-yes` ile çalışır.
- Kaldırılan yalnız izlemeye engel olandır: OpenTelemetry'nin sürümünü `1.0.0.0` yazan çekirdek kitaplıkları. Ajanın kendi kaydına, öteki sürümlere ve
  Windows Installer gibi bir kurucunun GAC'ta kaydı olan kopyaya dokunulmaz; son durumda o ürünü kaldırın ya da güncelleyin.
- **Kitaplığı yalnız GAC'tan alan bir uygulama, kaldırıldıktan sonraki ilk yeniden başlamasında hata verir.** Önce listede kimin kullandığına bakın.
  Liste o an çalışanları gösterir, duran havuzu göstermez.
- Hiçbir şey yeniden başlatılmaz. Seçili havuza izleme 5 dakika içinde yazılır; `pools` listesinde `bekleyen-restart` görününce, sakin bir saatte
  havuzu yeniden başlatın.
- Uygulamanın `bin` klasöründeki ya da .NET Framework klasöründeki kopya için yalnız uyarı yazılır.
- Yedekler `<kurulum klasörü>\gac-backup` altındadır, ajan onları silmez. Kaldırma ve geri koyma Event Log'a yazılır (`coremetry-agent`, 123).
- Ajan servisi bu komutları çalıştırmaz, Coremetry'den de başlatılamaz.

## Eski sürümden kalan ortak kitaplıklar

v0.10.2734 ve öncesi, bir havuz izlemeye alınınca OpenTelemetry'nin çekirdek kitaplıklarını da GAC'a koyuyordu. Kendi eski OpenTelemetry'sini
taşıyan uygulama, izleme için seçilmemiş olsa da, havuzu yeniden başlayınca 500 hatası verir. `disable` ve `uninstall` bu kopyaları silmez.

**Yeni sürüm** kopyaları servis başlayınca kendisi siler. Hata veren uygulamanın havuzunu sonra siz yeniden başlatın. Tek istisna: kendi
OpenTelemetry'si olan bir havuz eski sürümde izlemeye alınmışsa ajan hiçbir şeyi silmez ve `pools` o havuzun adını yazar. O havuz çalışmaya
devam eder. Ajan elle yükseltildiyse (`uninstall`, `install`) izlemesi geri alınmıştır ve bir sonraki yeniden başlamasında o da hata verebilir.
Bunu beklemeden, sakin bir saatte:

1. Adı yazan havuzu seçimden çıkarın (`pools select`).
2. Kopyaları silin (yönetici Windows PowerShell; `KURULUM_KLASORU` yerine ajanın klasörü). Sunucuda OpenTelemetry'yi GAC'a kendisi koyan başka bir
   ürün varsa bunu çalıştırmayın.
3. Hemen ardından o havuzu ve hata veren havuzları yeniden başlatın. Adı yazan havuz, ikinci adımla yeniden başlaması arasında hata verir.

```powershell
Add-Type -AssemblyName System.EnterpriseServices
$p = New-Object System.EnterpriseServices.Internal.Publish
Get-ChildItem 'KURULUM_KLASORU\dotnet\1.21.0\netfx\OpenTelemetry*.dll' |
  Where-Object { [Reflection.AssemblyName]::GetAssemblyName($_.FullName).FullName -like '*Version=1.0.0.0*7bd6737fe5b67e3c' } |
  ForEach-Object { $p.GacRemove($_.FullName) }
```

Aynı üç adım, yeni sürüme geçmeden v0.10.2734 kurulu sunucuyu da düzeltir. İzlenen öteki havuzlara dokunmak gerekmez.

## Güvenlik önlemleri

- İzleme açıldıktan sonra havuz 10 dakikada 3 kez çökerse ya da IIS havuzu kapatırsa izleme o havuzdan geri alınır, Event Log'a uyarı
  (122) yazılır ve siz yeniden seçene kadar bir daha denenmez. Kapanan havuzu siz başlatırsınız.
- Ajan servisi çalışırken çökmeyi olduğu anda görür: geri alma, IIS havuzu kapatmadan yapılır (IIS varsayılanı 5 dakikada 5 çökme). Havuzu
  daha az çökmede kapanacak biçimde ayarladıysanız ya da uygulama saniyede birkaç kez çöküyorsa yetişmeyebilir.
- Yalnız çökme sayılır. Çökmeden hata dönen ya da yavaşlayan uygulamada izlemeyi siz kapatırsınız (`pools select`).
- Ön koşullardan biri eksikse ya da okunamıyorsa hiçbir şey yazılmaz; nedeni `pools` ve `check` yazar.

## Durumlar

| Durum | Anlamı |
|---|---|
| `aktif` | Uygulama izleme bileşeniyle çalışıyor |
| `bekleyen-restart` | Yazıldı ya da geri alındı; havuzun yeniden başlaması ya da ilk istek bekleniyor |
| `izlenemez` | Hiçbir şey yazılmadı, neden yanında |
| `geri-alındı` | Çökme ya da elle silme yüzünden kaldırıldı |
| `hata` | Havuz yeniden başladı ama bileşen yüklenmedi, ya da paket kurulamadı |

## CPU profili alma

Bir havuzun CPU'yu hangi metotlarda harcadığını görmek için, yönetici PowerShell'de:

```powershell
.\coremetry-agent.exe profile -pool "OrdersPool"
.\coremetry-agent.exe profile -pool "Payments Api" -out C:\Temp\payments.pb.gz -duration 30s
.\coremetry-agent.exe profile -pool "OrdersPool" -send
```

- Komut yalnız siz çalıştırınca çalışır; ajan kendiliğinden profil almaz. `-send` yazmazsanız dosya sunucuda kalır, hiçbir yere gönderilmez.
- `-send` profili Coremetry'ye de gönderir; Profiling sayfasında havuzun servis adıyla görünür. Profil ajanın yönetim bağlantısından gider
  (`opamp` bloğundaki adres, belirteç, CA ve proxy), Collector'dan geçmez. "Sunucu ekle" paketiyle kurulan ajanda bu bağlantı vardır. Gönderilemezse
  nedeni yazılır ve dosya sunucuda kalır.
- IIS'e bir şey yazılmaz, havuz yeniden başlatılmaz. Havuzun izleme için seçilmiş olması gerekmez; ajan servisinin çalışması da gerekmez.
- Süre varsayılan 10 saniyedir, 1 ile 60 saniye arasında olabilir (`-duration 30s` ya da `-duration 30`).
- `-out` yazmazsanız dosya ajanın log klasörüne yazılır (`log_dir`; E: sabit diskse `E:\Logs\Coremetry\Agent`), adı havuzu ve saati taşır:
  `profile-OrdersPool-20260102-030405.pb.gz`. Bu dosyalar kendiliğinden silinmez. `-out` ile başka yer verirseniz klasör önceden var
  olmalıdır; var olan dosyanın üzerine yazılmaz.
- Ctrl+C komutu keser: oturum kapanır, dosya yazılmaz.

Dosya pprof biçimindedir (gzip). pprof okuyan her araç açar, örneğin `go tool pprof -top C:\Temp\payments.pb.gz`. Komut bitince en çok CPU
harcayan beş yeri ekrana da yazar.

**Dosyada ne var:** ad alanı, sınıf ve metot adları, ASP.NET sayfa adları, DLL dosya adları (klasör yolu olmadan), havuz adı, sunucu adı,
örnek sayıları ve süreler. Metot argümanları, SQL, URL, istek içeriği, dosya yolu ve başka süreçlerin verisi yoktur. Sınıf ve sayfa adları iş
adı taşıyabilir; dosyayı paylaşmadan önce bunu bilin.

**Okurken:**

| Görünen | Anlamı |
|---|---|
| Yalnız CPU süresi | Veritabanı, ağ ya da kilit beklemesi görünmez |
| Küçük metot yok | Derleyicinin çağıranın içine gömdüğü (inline) metot ayrı satır olmaz, süresi çağıranında görünür |
| `[system.web.ni.dll]` gibi köşeli ad | .NET Framework'ün ya da Windows'un kodu, modül adıyla. İzlenen (`aktif`) havuzda framework metotları da adıyla görünür |
| `[çağıran okunamadı]` | Yalnız 32 bit havuzda. Yığında o noktada bir ya da birkaç çağıran eksik; altındaki ve üstündeki metotlar doğrudur. Profilin notu hangi metotta ve kaç örnekte olduğunu yazar |
| `[yığın kesik]` | Yığın iş parçacığının başına kadar okunamadı; örnek doğru metotta sayılır ama çağıranları yoktur. 64 bitte arayüz (interface) çağrısı çok olan kodda örneklerin onda birine varabilir |
| `[arayüz çağrısı: X]` | CLR'ın arayüz çağrısını X metoduna götüren ara kodu |
| `[adı alınmadı]` | Metot listesi sınırı aştı (aşağıda); adı alınamayan metot |

Bir havuzdaki bütün uygulamalar ve havuzun bütün süreçleri (web garden) tek profilde birleşir.

**Sunucuya etkisi.** Pencere açıkken Windows bütün makineyi 1 ms'de bir örnekler (bu aralık Windows'un ayarıdır, ajan değiştirmez).
Seçilmeyen süreçlerin örnekleri bellekte hemen atılır; diske ya da dosyaya yazılmaz.
Ölçüm (4 çekirdekli Windows Server 2022, bütün çekirdekler dolu): profili alınan havuzda en kötü ortanca istek kaybı %4,56, komşu havuzda
%1,74; oturumun kapanması 31 ms. 16 ve daha çok çekirdekli sunucuda ölçülmedi; ilk denemeyi sakin bir saatte, kısa pencereyle yapın.

**Komutun reddettiği durumlar** (hiçbir şey açılmaz, nedeni yazılır):

| Durum | Ne yapılır |
|---|---|
| Hesapta "Profile system performance" (`SeSystemProfilePrivilege`) hakkı yok | Yönetici olarak açılmış konsoldan çalıştırın. Ajan hesabın haklarını değiştirmez |
| Havuzda başka bir profiler ya da izleme aracı var (OneAgent, Datadog, New Relic…) | O havuzun profili alınmaz; izlemedeki denetimin aynısıdır. Ajanın kendi izlemesi engel değildir |
| Havuzun çalışan süreci yok | Havuza istek gelince süreç açılır; sonra yeniden deneyin |
| "No Managed Code" ya da CLR v2 havuzu; .NET Framework 4.6.2'den eski | Desteklenmez |
| Başka bir CPU profili alınıyor | Sunucuda aynı anda yalnız bir tane alınır; bitince yeniden deneyin |
| Süre 1–60 saniye dışında, dosya zaten var, klasör yok | Komutu düzeltin |

**Sınırlar** (ayar değildir):

- Bir pencerede en çok 8 süreç. Havuzun daha çok süreci varsa en eski 8'i örneklenir ve bu yazılır.
- En çok 400.000 örnek. Dolarsa pencere erken kapanır ve profil bunu yazar (16 çekirdeği tam dolu bir sunucuda 25 saniye eder).
- En çok 250.000 metot adı ya da 64 MB. Aşan metotlar `[adı alınmadı]` görünür.
- Pencere pencere açılıp kapanan bir Windows izleme oturumu kullanılır (`Coremetry-Profiler`). Windows'ta bu türden en çok 8 oturum
  olabilir; hepsi doluysa komut bunu yazar.

**Komut yarıda ölürse.** Oturum açık kalmaz:

- Komut, oturumu açmadan önce Windows'un kendi programlarıyla (`cmd`, `waitfor`, `logman`) bağımsız bir durdurma kurar. Komut ve başlattığı
  her şey öldürülse bile oturum, pencerenin bitmesi gereken andan 15 saniye sonra kendiliğinden kapanır. Zamanlanmış görev yazılmaz.
- Ajan servisi başlarken, sonraki `profile` komutu, `disable` ve `uninstall` de kalan oturumu kapatır ve Windows'un yedek dosyasını siler.
- Elle kapatmak için: `logman stop Coremetry-Profiler -ets`.

## Yükü

Ölçülen (küçük test uygulaması, windows-2022): istek başına 0,1 ms kadar işlemci süresi, havuz başına 60–70 MB bellek, 15 dakikalık yükte
hata ve bellek artışı yok. Ağır olan yer açılıştır: havuz yeniden başlayınca ilk istek 0,2 saniye yerine 2,5–4 saniye sürdü, büyük uygulamada daha
uzun sürebilir. Kullanıcı bunu beklemesin diye IIS'in ön yüklemesini açın (Application Initialization özelliği kurulu olmalı):

1. Havuzda **Start Mode**: `AlwaysRunning`.
2. Sitede **Preload Enabled**: `True`.
3. `web.config`'te, `<system.webServer>` içinde, uygulamanın çok kod çalıştıran ve bir şey değiştirmeyen bir sayfası:

```xml
<applicationInitialization doAppInitAfterRestart="true"><add initializationPage="/sayfa" /></applicationInitialization>
```

Bu ayarları ajan yazmaz. Yazınca IIS havuzu ya da uygulamayı yeniden başlatabilir, sakin bir saatte yapın. Ölçümün tamamı: `iis-tracing-plan.md`, "Yük ölçümü".

## Bilinen sınırlar

- Ajan elle yükseltilirken (`uninstall`, `install`) değişkenler silinip yeniden yazılır; Coremetry paketiyle yükseltmede yerlerinde kalır. Havuzlar bir sonraki yeniden başlamaya kadar
  `bekleyen-restart` görünür; o sırada veri göndermeyi sürdürürler.
- Ajan dururken uygulama çalışır, gönderemediği izler kaybolur.
- `tracing` bölümü olan `agent.yaml` dosyasını v0.10.2714 ve öncesi ajan kabul etmez. Eski sürüme dönmeden önce bölümü silin.
- `receivers.otlp_http_port` değişirse servisi yeniden başlatın; havuzlar yeni portu kendi yeniden başlamalarında alır.
- Uygulama logları bu yolla toplanmaz. Bir havuzdaki bütün uygulamalar aynı adla görünür.
- Ajan servisi LocalSystem hesabıyla çalışmalıdır.
