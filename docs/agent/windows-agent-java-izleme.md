# Java servislerini izleme (Windows ajanı)

Ajan, seçtiğiniz Windows servislerinde çalışan Java uygulamalarının trace ve metriklerini kod değişikliği olmadan Coremetry'ye
gönderir: Tomcat, WinSW ya da benzeri bir programla servis yapılmış `java -jar`. Seçmediğiniz servise hiçbir şey yazılmaz.
IIS uygulamaları için: [windows-agent-iis-izleme.md](windows-agent-iis-izleme.md). .NET Framework servisleri:
[windows-agent-net-servis-izleme.md](windows-agent-net-servis-izleme.md). Kurulum: [windows-agent-kurulum.md](windows-agent-kurulum.md).

## Neler izlenir

| | |
|---|---|
| İzlenir | Kendi sürecinde ya da alt sürecinde Java 8 ve üstü (HotSpot: OpenJDK, Oracle, Temurin…) çalışan servis |
| İzlenmez, listede nedeni yazar | Kendi Java agent'ı (`-javaagent`, `-agentpath`) ya da OneAgent'ı olan; OpenJ9 (IBM) ile, Java Security Manager ile ya da Java 7 ve öncesiyle çalışan; aynı serviste .NET Framework süreci de olan (WinSW'nin kendisi sayılmaz); sürecini başka servislerle paylaşan; seçildiği sırada çalışmayan servis |
| Bu sürümde yok | Python; servis olmayan (elle ya da zamanlanmış görevle başlatılan) Java |

Ajan servisi LocalSystem hesabıyla çalışmalı ve yerel OTLP alıcısı açık olmalı (ikisi de varsayılan).

## Servisleri seçme

Önce listeye bakın (yönetici PowerShell, ajanın kurulu olduğu klasörde). Komut hiçbir şeyi değiştirmez:

```powershell
.\coremetry-agent.exe services
```

Seçim `agent.yaml` dosyasındadır. Varsayılan: hiçbiri. "Hepsi" seçeneği yoktur, her servis adıyla yazılır:

```yaml
service_tracing:
  services: [Tomcat10, OrdersApi]      # "sc query" ile görünen ad, görünen uzun ad değil
  service_names: { Tomcat10: shop }    # isteğe bağlı: Coremetry'deki ad
```

Ajan dosyayı 5 dakikada bir okur; ajanı yeniden başlatmak gerekmez. Ad verilmezse servisin adı küçük harfle kullanılır; adı yalnız
programı söyleyen servisin (`Tomcat10`) önüne sunucu adı gelir.

## Yeniden başlatma

**Ajan hiçbir servisi başlatmaz, durdurmaz, yeniden başlatmaz.** Yazdığı ayar servisin bir sonraki açılışında geçerli olur; o zamana kadar
listede `bekleyen-restart` yazar. Uygun bir saatte servisi siz yeniden başlatırsınız.

## İlk açılışta hata

Ajanın ayarıyla ilk açılan servis hata verir ya da çökerse ajan kendi ekini hemen siler, Windows olay günlüğüne yazar (kaynak
`coremetry-agent`, 122) ve o servisi bir daha denemez. Listede `geri-alındı` ve nedeni görünür.

- Servis durmuş kaldıysa **siz başlatırsınız**. Servise Windows'un "kurtarma" (yeniden başlat) seçeneği verilmişse Windows başlatır.
- Neden kesin değilse ajan kendi ekini suçlu sayar: izlemenin eksik kalması, açılmayan bir servisten iyidir.
- Yeniden denemek için: `coremetry-agent services retry "<servis>"`. Servisi listeden çıkarıp yeniden eklemek de aynıdır.
  `disable` ve ardından `enable` yeniden denemez.
- On dakika sorunsuz çalışan servis denenmiş sayılır. Ondan sonra tek bir hata izlemeyi kapatmaz; 10 dakikada 3 hata kapatır.

## Sunucuya ne yazılır

| Ne | Nerede |
|---|---|
| OpenTelemetry Java agent 2.34.0 (exe'nin içinden açılır, indirme yok) | `<kurulum klasörü>\java\2.34.0` |
| `JAVA_TOOL_OPTIONS` sonuna `-javaagent:…` ve beş `OTEL_…` değişkeni | Yalnız seçilen servisin kendi ayarı: `HKLM\SYSTEM\CurrentControlSet\Services\<ad>\Environment` |
| Geri alma bilgisi | `state` klasöründeki `service-tracing.json` |

- Serviste var olan değişkenler ve `JAVA_TOOL_OPTIONS` değeri yerinde kalır; ajanınki sona eklenir.
- Serviste ya da sunucu genelinde siz bir `OTEL_…` değişkeni verdiyseniz sizinki geçerlidir. `OTEL_EXPORTER_OTLP_…` sizdeyse veri sizin
  yazdığınız adrese gider ve liste bunu not eder.
- Makine geneli ayar yazılmaz.
- Java, açılırken `Picked up JAVA_TOOL_OPTIONS: …` satırını hata çıktısına yazar; bu bir hata değildir.

OpenTelemetry Java agent, uygulamanın başlatma satırını (`process.command_line`) kaynak bilgisi olarak gönderir. Başlatma satırında parola
geçiyorsa Coremetry'de de görünür. İstemiyorsanız servisin `Environment` değerine şu satırı siz ekleyin:
`OTEL_JAVA_DISABLED_RESOURCE_PROVIDERS=io.opentelemetry.instrumentation.resources.ProcessResourceProvider`

## Geri alma

| Komut | Etkisi |
|---|---|
| Servisi `services` listesinden çıkarmak | O servisin ayarı en geç 5 dakikada eski hâline döner |
| `disable` ya da `uninstall` | Bütün servislerin ayarı eski hâline döner, sonra ajan kapanır ya da kaldırılır |
| Coremetry'de `instrumentation: off`, `agent: off` ya da `exclude: svc:<servis>` | Aynısı, uzaktan |

- Değer bayt bayt eski hâline döner. Bu arada başkası değiştirdiyse onun değişikliği kalır, yalnız ajanın eki çıkar.
- Hiçbiri servisi yeniden başlatmaz. Çalışan uygulama kendi yeniden başlamasına kadar veri üretmeyi sürdürür.
- `-javaagent` parçasını elle silmek de izlemeyi kapatır; servis yeniden istenene kadar yazılmaz.
- Java dosyasının klasörü kalır: çalışan bir uygulama ondan okuyor olabilir. **Klasörü silmeden önce izlenmiş servisleri yeniden başlatın.**

## Sorun giderme

| Listede | Ne yapmalı |
|---|---|
| `çalışmıyor` | Ajan yalnız çalışan servise yazar: Java mı, içinde başka araç var mı ancak o zaman görülür. Servisi başlatın |
| `Java süreci JAVA_TOOL_OPTIONS değişkenini servisin ayarından almıyor` | Servisi başlatan program (WinSW'nin `<env>` satırı, bir `.bat`) kendi değerini koyuyor. Ajan karışmaz |
| `ayar Java sürecine ulaşmadı` | Aynı neden, yeniden başlatmadan sonra |
| `aktif` ama Coremetry'de trace yok | Uygulamaya istek gelmiş mi bakın; sonra `check` ve `agent.log` |
