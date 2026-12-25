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
| Paketin .NET Framework kitaplıkları | Genel derleme önbelleği (GAC) |
| Seçilen havuzun 10 ortam değişkeni (`COR_…`, `OTEL_…`) | `applicationHost.config`, yalnız o havuz |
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

## Güvenlik önlemleri

- İzleme açıldıktan sonra havuz 10 dakikada 3 kez çökerse ya da IIS havuzu kapatırsa izleme o havuzdan geri alınır, Event Log'a uyarı
  (122) yazılır ve siz yeniden seçene kadar bir daha denenmez. Kapanan havuzu siz başlatırsınız.
- Ön koşullardan biri eksikse ya da okunamıyorsa hiçbir şey yazılmaz; nedeni `pools` ve `check` yazar.

## Durumlar

| Durum | Anlamı |
|---|---|
| `aktif` | Uygulama izleme bileşeniyle çalışıyor |
| `bekleyen-restart` | Yazıldı ya da geri alındı; havuzun yeniden başlaması ya da ilk istek bekleniyor |
| `izlenemez` | Hiçbir şey yazılmadı, neden yanında |
| `geri-alındı` | Çökme ya da elle silme yüzünden kaldırıldı |
| `hata` | Havuz yeniden başladı ama bileşen yüklenmedi, ya da paket kurulamadı |

## Bilinen sınırlar

- Ajan elle yükseltilirken (`uninstall`, `install`) değişkenler silinip yeniden yazılır; Coremetry paketiyle yükseltmede yerlerinde kalır. Havuzlar bir sonraki yeniden başlamaya kadar
  `bekleyen-restart` görünür; o sırada veri göndermeyi sürdürürler.
- Ajan dururken uygulama çalışır, gönderemediği izler kaybolur.
- `tracing` bölümü olan `agent.yaml` dosyasını v0.10.2714 ve öncesi ajan kabul etmez. Eski sürüme dönmeden önce bölümü silin.
- `receivers.otlp_http_port` değişirse servisi yeniden başlatın; havuzlar yeni portu kendi yeniden başlamalarında alır.
- Uygulama logları bu yolla toplanmaz. Bir havuzdaki bütün uygulamalar aynı adla görünür.
- Ajan servisi LocalSystem hesabıyla çalışmalıdır.
