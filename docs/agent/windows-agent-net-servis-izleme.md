# .NET Framework servislerini izleme (Windows ajanı)

Ajan, seçtiğiniz Windows servislerinde çalışan .NET Framework uygulamalarının trace ve metriklerini kod değişikliği olmadan Coremetry'ye
gönderir. Seçmediğiniz servise hiçbir şey yazılmaz. IIS uygulamaları için: [windows-agent-iis-izleme.md](windows-agent-iis-izleme.md).
Java servisleri: [windows-agent-java-izleme.md](windows-agent-java-izleme.md). Kurulum: [windows-agent-kurulum.md](windows-agent-kurulum.md).

## Neler izlenir

| | |
|---|---|
| İzlenir | Sunucusunda .NET Framework 4.6.2 ve üstü (4.7, 4.8, 4.8.1…) kurulu, 64 ya da 32 bit servis; .NET kendi sürecinde ya da başlattığı süreçte olabilir |
| İzlenmez, listede nedeni yazar | .NET 6, 8 ve 9 (izleme bileşeni desteklemiyor); .NET 10 ve üstü (ajanda henüz yok); .NET Framework 2.0–3.5; .NET'ini kendi içinde taşıyan (self-contained) uygulama; OneAgent, Datadog gibi başka aracı ya da kendi OpenTelemetry'si olan; hem Java hem .NET Framework çalıştıran; sürecini başka servislerle paylaşan; seçildiği sırada çalışmayan servis |

Coremetry'de ne görüneceği servisin işine bağlıdır:

| Servisin işi | Görünen |
|---|---|
| WCF sunucusu | Gelen istek: istek sayısı, hata oranı ve süre dolar |
| Giden HTTP, SQL Server | Trace'te adım olarak |
| RabbitMQ.Client 5 ve 6 | Mesaj başına adım |
| Confluent.Kafka 1.4 ve üstü, 3.0'dan küçük | Mesaj başına adım. Süre mesajın alınma süresidir, işlenme süresi değil; mesaj işlenirken yapılan SQL ve HTTP çağrıları bu adıma bağlanmaz. 3.0 ve üstünde adım gelmez |
| MSMQ, IBM MQ, zamanlayıcı (`Timer`), dosya izleyici | Gelen iş görünmez, istek ölçümleri boş kalır; yalnız giden HTTP ve SQL adımları gelir |

Kuyruk satırları izleme bileşeninin kendi belgesine ve koduna dayanır; bu üründe ölçülmedi. Otomatik test yalnız WCF, HTTP ve SQL'i sınar.

Ajan servisi LocalSystem hesabıyla çalışmalı ve yerel OTLP alıcısı açık olmalı (ikisi de varsayılan).

## Servisleri seçme

Önce listeye bakın (yönetici PowerShell, ajanın kurulu olduğu klasörde). Komut hiçbir şeyi değiştirmez; çalışan Java ve .NET servislerini türü,
sürümü ve izlenemiyorsa nedeniyle yazar. Windows'un ve başka üreticilerin .NET servisleri de listede görünür.

```powershell
.\coremetry-agent.exe services
```

Seçim `agent.yaml` dosyasındadır. Varsayılan: hiçbiri. "Hepsi" seçeneği yoktur, her servis adıyla yazılır; `install` servisleri sormaz:

```yaml
service_tracing:
  services: [OrdersService, BillingService]    # "sc query" ile görünen ad, görünen uzun ad değil
  service_names: { BillingService: billing }   # isteğe bağlı: Coremetry'deki ad
```

Ajan dosyayı 5 dakikada bir okur; ajanı yeniden başlatmak gerekmez. Ad verilmezse servisin adı küçük harfle kullanılır.

**Yükseltmede:** bu listede bir .NET Framework servisi zaten yazılıysa (önceki sürümde izlenmiyordu) yeni ajan onu izlemeye alır. İstemiyorsanız
yükseltmeden önce listeden çıkarın.

## Ön kontrol

Ajan servise yazmadan önce programın klasörüne ve `<program>.exe.config` dosyasına bakar. Yalnız okur.

| Ne bulursa | Ne olur |
|---|---|
| Programın klasöründe kendi OpenTelemetry'si | `izlenemez`: izleme açılsa uygulama hata verirdi |
| Sunucunun ortak kitaplık klasöründe (GAC) başka bir ürünün koyduğu, farklı sürüm OpenTelemetry | `izlenemez`: .NET izlemenin kitaplığı yerine onu yükler, uygulama `TypeLoadException` ile hata verirdi. Dosyanın yolu listede yazar. Ajan onu kendiliğinden silmez; elle kaldırmak için `coremetry-agent gac` ([IIS belgesi](windows-agent-iis-izleme.md), "GAC'taki yabancı OpenTelemetry") |
| `.exe.config` izlemenin kitaplığını eski bir sürüme yönlendiriyor (`bindingRedirect`) | `izlenemez`: aynı neden. `oldVersion` aralığını uygulamanın kullandığı sürüme kadar daraltırsanız izlenebilir |
| Dosyalar okunamıyor | `izlenemez`: uyumu görülemiyor |
| Uygulamanın kitaplıkları izlemenin taşıdığından eski | İzlenir, not düşülür: izlenirken yeni sürümle çalışır. Önce test ortamında deneyin |
| `Microsoft.Data.SqlClient` 3.x | İzlenir, not düşülür: SQL adımları görünmez |

Ayar yazıldıktan sonra da her turda yeniden bakar:

- Servis henüz yeniden başlamadıysa ve ilk iki satırdaki durum sonradan oluştuysa ajan ekini geri alır; neden listede yazar.
- Ajan yükselip izleme paketi değişince de aynıdır. Dosyalara bakılamıyorsa (okunamıyor ya da servis çalışmıyor) yeni paket yazılmaz, önceki kalır.
- Servis izlemeyle zaten çalışıyorsa ajan dokunmaz, nedeni not olarak yazar. **Not çıktıysa** servisi listeden çıkarın ve yeniden başlatın.
- Ajan durmuş serviste dosyalara bakamaz. Servisi durdurup yeni sürüm kurar ve hemen açarsanız geri alma yetişmez; açılıştan sonra listeye bakın.

## Yeniden başlatma

**Ajan hiçbir servisi başlatmaz, durdurmaz, yeniden başlatmaz.** Yazdığı ayar servisin bir sonraki açılışında geçerli olur; o zamana kadar
listede `bekleyen-restart` yazar. Uygun bir saatte servisi siz yeniden başlatırsınız.

**İlk yeniden başlatmayı bakım saatinde yapın.** İzlenen uygulama birkaç saniye geç açılır (IIS'te ölçülen: 64 bitte 4,0 sn, 32 bitte 2,5 sn).
Servis Windows'a 30 saniye içinde cevap vermezse Windows onu açılmamış sayar.

## İlk açılışta hata

Ajanın ayarıyla ilk açılan servis hata verir ya da çökerse ajan kendi ekini hemen siler, Windows olay günlüğüne yazar (kaynak
`coremetry-agent`, 122) ve o servisi bir daha denemez. Listede `geri-alındı` ve nedeni görünür.

- Servis durmuş kaldıysa **siz başlatırsınız**. Servise Windows'un "kurtarma" (yeniden başlat) seçeneği verilmişse Windows başlatır.
- Yeniden denemek için: `coremetry-agent services retry "<servis>"`. Servisi listeden çıkarıp yeniden eklemek de aynıdır.
- On dakika sorunsuz çalışan servis denenmiş sayılır. Ondan sonra tek bir hata izlemeyi kapatmaz; 10 dakikada 3 hata kapatır.

## Sunucuya ne yazılır

| Ne | Nerede |
|---|---|
| İzleme paketi (OpenTelemetry .NET 1.21.0, exe'nin içinden açılır, indirme yok) | `<kurulum klasörü>\dotnet\1.21.0` |
| En çok 12 ortam değişkeni (`COR_…`, `OTEL_…`) | Yalnız seçilen servisin kendi ayarı: `HKLM\SYSTEM\CurrentControlSet\Services\<ad>\Environment` |
| Geri alma bilgisi | `state` klasöründeki `service-tracing.json` |

- Servisler için **genel derleme önbelleğine (GAC) bir şey yazılmaz**, makine geneli ayar değişmez. Aynı sunucuda IIS havuzu da izleniyorsa paketin
  kitaplıkları GAC'a havuz için yazılır.
- Serviste var olan değişkenler yerinde kalır. Serviste ya da sunucu genelinde siz bir `OTEL_…` değişkeni verdiyseniz sizinki geçerlidir.
  `OTEL_EXPORTER_OTLP_…` sizdeyse veri sizin yazdığınız adrese gider ve liste bunu not eder.
- Serviste ya da sunucu genelinde `COR_…`, `CORECLR_…`, `DOTNET_STARTUP_HOOKS` ya da `OTEL_DOTNET_AUTO_HOME` zaten varsa ajan yazmaz.
- Servisin başlattığı programlar değişkenleri devralır ve aynı adla izlenebilir. `powershell.exe` ve `pwsh.exe` hariçtir. Başkasını hariç tutmak için
  servisin `Environment` değerine tam listeyi siz yazın: `OTEL_DOTNET_AUTO_EXCLUDE_PROCESSES=powershell.exe,pwsh.exe,arac.exe`.
- **SQL metni** IIS'teki gibi açıktır; metindeki değerler sunucudan çıkmadan `?` olur. İstemiyorsanız servisin `Environment` değerine
  `OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED=false` yazın ve servisi yeniden başlatın. Uygulamada .NET'in SQL olaylarını kendisi dinleyen
  bir araç (Application Insights gibi) varsa o araç sorgunun tamamını, değerleriyle görür.

## Geri alma

| Komut | Etkisi |
|---|---|
| Servisi `services` listesinden çıkarmak | O servisin ayarı en geç 5 dakikada eski hâline döner |
| `disable` ya da `uninstall` | Bütün servislerin ayarı eski hâline döner, sonra ajan kapanır ya da kaldırılır |
| Coremetry'de `instrumentation: off`, `agent: off` ya da `exclude: svc:<servis>` | Aynısı, uzaktan |

- Değer bayt bayt eski hâline döner. Bu arada başkası değiştirdiyse onun değişikliği kalır, yalnız ajanın eki çıkar.
- Başka bir izleme aracı `COR_PROFILER` ya da yolunu kendininkiyle değiştirdiyse ajan ekini çıkarır ve neden olarak başka aracı yazar.
  `COR_ENABLE_PROFILING=1` iki araçta da aynıdır ve öteki araç için kalır.
- Hiçbiri servisi yeniden başlatmaz. Çalışan uygulama kendi yeniden başlamasına kadar veri üretmeyi sürdürür.
- `COR_…` değişkenlerinden birini ya da `OTEL_DOTNET_AUTO_HOME`'u elle silmek de izlemeyi kapatır; servis yeniden istenene kadar yazılmaz.
- Paket klasörü kalır. **Klasörü silmeden önce izlenmiş servisleri ve havuzları yeniden başlatın.**
- **Eski ajana dönmeden önce `disable` çalıştırın:** eski ajan .NET kaydını tanımaz, izlemeyi kendisi geri alamaz.

## Sorun giderme

| Listede | Ne yapmalı |
|---|---|
| `çalışmıyor` | Ajan yalnız çalışan servise yazar: türü ve içinde başka araç olup olmadığı ancak o zaman görülür. Servisi başlatın |
| `serviste COR_… zaten tanımlı` | Başka bir profiler kurulmuş ya da kalıntısı var. Kullanılmıyorsa değişkeni siz silin |
| `ayar .NET sürecine ulaşmadı` | Servisi başlatan program (WinSW'nin `<env>` satırı, bir `.bat`) değişkenleri değiştiriyor. Ajan karışmaz |
| `başka bir izleme aracı var` | Aynı süreçte iki araç çalışmaz; ajan ekini çıkarmıştır. Öteki aracı kaldırırsanız ajan yeniden yazar |
| `izleme bileşeni yüklenmedi` | `C:\ProgramData\OpenTelemetry .NET AutoInstrumentation\logs` klasörüne ve Windows Uygulama günlüğündeki `.NET Runtime` kayıtlarına bakın |
| `hem Java hem .NET Framework süreci var` | Ajan hangisinin istendiğini bilemez ve yazmaz. WinSW'nin kendisi .NET sayılmaz |
| `aktif` ama Coremetry'de trace yok | Servis istek almış ya da dışarı çağrı yapmış mı bakın (yukarıdaki tablo); sonra `check` ve `agent.log` |
