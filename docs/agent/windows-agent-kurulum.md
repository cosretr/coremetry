# Windows ajanı kurulumu

`coremetry-agent`, Windows sunucusunun CPU, bellek, disk, ağ ve IIS ölçümlerini merkezi OpenTelemetry
Collector'a (gateway) gönderen Windows servisidir. Birkaç önemli Windows olayını da gönderir; olay günlüklerinin tamamı ve
uygulama logları istenirse gönderilir.
Sunucuya ayrıca Collector kurulmaz; veriyi ajan kendisi toplar.

İki yol vardır: Coremetry'den indirilen **paketle tek komut** (önerilen, v0.10.2719) ve [elle kurulum](#elle-kurulum).

## Paketle kurulum

### Gerekenler

- 64 bit Windows Server, yönetici olarak açılmış PowerShell.
- Sunucudan iki adrese erişim: merkezi Collector (genellikle 4317) ve Coremetry'nin ajan adresi (443).
- Coremetry'de admin rolü ve açık OpAMP dinleyicisi (chart: `deployment.roles.opamp.enabled`; `docs/ENV.md` → `COREMETRY_OPAMP_ENABLED`).

### 1. Adresleri bir kez girin

Ayarlar → Agents → Kurulum: Collector adresi, sunucuların bağlanacağı Coremetry adresi, gerekiyorsa kurum sertifikası ve vekil sunucu.
Sonraki her pakete kendiliğinden yazılır; değişiklik yalnız yeni paketleri etkiler. Prep ve prod ayrı Coremetry ise her birinde kendi
Collector adresi girilir.

### 2. Paketi indirin

Ayarlar → Agents → **Sunucu ekle**: ortamı ve isterseniz grubu seçip indirin. Paket 7 gün geçerlidir (1 ya da 30 gün de seçilebilir) ve bu sürede
istediğiniz kadar sunucuda kullanılır.

Paket sunucu ekleme yetkisi taşır: yetkisiz kişilerle paylaşmayın, işi bitince silin. Kurulum ekranından iptal edilebilir. Süresi dolan ya
da iptal edilen paketle yeni sunucu eklenemez; eklenmiş sunucular bağlı kalır.

**Paket çalınırsa** hemen iptal edin. Paketi ele geçiren kişi:

- iptale ya da süre sonuna kadar listeye sahte sunucu ekleyebilir ve o ortam ile grup için yayınlanan ajan ayarlarını okuyabilir,
- kimliğini (Instance UID) bildiği, aynı paketle eklenmiş bir sunucunun yerine geçebilir: o sunucu kapalıyken ayarlarını alır, durumunu
  yanlış gösterir. Bunu iptalden sonra da yapabilir,
- Coremetry ekranına, API'ye ve toplanan veriye erişemez; ayar yayınlayamaz.

İptal, daha önce eklenmiş sunucuların bağlantısını kesmez; bu sırada eklenmiş sahte sunucu da bağlı kalır. İptalden sonra Ajanlar
listesinde tanımadığınız sunucu olup olmadığına bakın (ayrıntıdaki `Token` satırı paketi gösterir). Tek bir sunucuyu engelleyen bir işlem henüz yoktur.

### 3. Sunucuda tek komut

ZIP'in tamamını geçici bir klasöre açın (ör. `C:\Temp\coremetry`; ajanın kendi klasörü olmaz) ve o klasörde çalıştırın:

```powershell
.\coremetry-agent.exe install
```

```text
Coremetry ajanı kuruluyor · prep / web

✓ Collector'a ulaşıldı     otel-collector.example.internal:4317
✓ Coremetry'ye ulaşıldı    coremetry-opamp.example.internal:443
✓ Servis kuruldu           D:\Coremetry\Agent
✓ Veri gidiyor

Kurulum tamam. app-win-01 bir dakika içinde Ayarlar › Agents'ta görünür.
Bu klasörü silebilirsiniz.
```

Servis kurulur ve başlatılır; ayrıca `Start-Service` gerekmez. Sunucuda IIS varsa son satırlardan önce hangi uygulama havuzlarının
izleneceği sorulur: Enter hepsi, `hiçbiri` hiçbiri. Hiçbir havuz siz istemeden yeniden başlatılmaz
([IIS uygulamalarını izleme](windows-agent-iis-izleme.md)).

Exe şimdilik imzasızdır. Windows indirilen dosyayı engellerse ZIP'i açmadan önce `Unblock-File .\coremetry-agent-prep.zip` çalıştırın.

### Mesajlar ne demek

| Mesaj | Anlamı ve yapılacak |
|---|---|
| `Yönetici hakkı gerekiyor.` | PowerShell'i "Yönetici olarak çalıştır" ile açın |
| `Collector'a ulaşılamadı` / `Coremetry'ye ulaşılamadı` | Sunucuda hiçbir şey değişmedi. `Neden:` satırı sebebi yazar (güvenlik duvarı, DNS, sertifika, vekil sunucu); düzeltip aynı komutu yeniden çalıştırın |
| `Bu paketin süresi … tarihinde doldu.` / `Coremetry paketi kabul etmedi` | Paketin süresi dolmuş ya da iptal edilmiş. Yeni paket indirin |
| `Yapılan değişiklikler geri alındı.` | Servis kurulamadı ya da başlamadı; sunucu eski hâlinde |
| `Önceki kurulumdan kalan ayar dosyası saklandı` | Kaldırılmış bir ajanın `agent.yaml` dosyası bulundu. Yazan adla duruyor, yeni kurulum onu kullanmaz; elle yaptığınız ayarları oradan alabilirsiniz |
| `Veri henüz gitmedi` | Ajan kurulu ve çalışıyor, Collector 2 dakikada veri kabul etmedi. Ajan kendiliğinden yeniden dener; neden ve günlüğün yeri altında yazar |
| `Coremetry ajanı zaten kurulu ve güncel` | Yapılacak bir şey yok. Altında `Ajan kapalı` yazıyorsa yazan `enable` komutuyla açın |
| `Kurulu sürüm daha yeni` | Paket kurulu ajandan eski; hiçbir şey değişmedi |
| `Coremetry listesinde görünmez` | Ajan çalışıyor ama Coremetry bağlantısı eklenmedi; neden ve yapılacak aynı satırda |
| `Paketteki şu ayarlar farklı ve uygulanmadı` | Kurulu sunucunun adresleri paketle değişmez. Gerekirse `agent.yaml`'da düzeltip servisi yeniden başlatın |
| `Paket, ajanın kendi klasörüne … açılmış.` | Paketin dosyalarını oradan silin, ZIP'i başka bir klasöre açın |
| `Kurulum kesildi` | Ctrl+C'ye basıldı; yapılan değişiklikler geri alındı |
| `Yükseltilemedi … Eski sürüm ve ayarları geri kondu.` | Sunucu eski sürümle çalışıyor; nedeni düzeltip yeniden deneyin |
| `… IIS havuzları için istenen tamamlanmadı.` | Ajan çalışıyor, yalnız havuz seçimi yarım kaldı. Yazan `pools select` komutunu çalıştırın |

### Vekil sunucu ve sertifika

- **Vekil sunucu:** Kurulum ekranındaki adres yalnız Collector'a giden veri içindir. Kullanıcı adı ve parola desteklenmez. Coremetry
  bağlantısı makinenin `HTTPS_PROXY` / `NO_PROXY` değişkenlerini kullanır. Sunucu Coremetry'ye yalnız vekil sunucuyla çıkıyorsa bunları
  kurulumdan **önce** makine genelinde tanımlayın; yalnız açık pencerede tanımlamak yetmez, servis onu görmez:

  ```powershell
  [Environment]::SetEnvironmentVariable('HTTPS_PROXY', 'http://proxy.example.internal:8080', 'Machine')
  [Environment]::SetEnvironmentVariable('NO_PROXY', '.example.internal', 'Machine')
  ```

  Sonra yeni bir yönetici penceresi açıp `install` çalıştırın. Bu değişkenler sunucudaki diğer programları da etkiler; Collector vekilsiz
  gidiyorsa adını `NO_PROXY`'ye yazın. Windows servisleri yeni değişkeni sunucu yeniden başlayana dek görmeyebilir: kurulan sunucu
  listede görünmezse `agent.yaml`'a [`opamp.proxy`](windows-agent-uzaktan-yonetim.md) yazıp servisi yeniden başlatın.
- **Kurum sertifikası:** Kurulum ekranına CA dosyasını (PEM, özel anahtarsız) ekleyin; pakete girer ve iki bağlantıda da kullanılır.
  Eklenmezse Windows'un güvendiği sertifikalar geçerlidir. `Karşı tarafın sertifikası bu sunucuda tanınmıyor` mesajı bunun eksik
  olduğunu gösterir; ekledikten sonra yeni paket indirin.
- **Sertifika değişirse:** paketle kurulmuş sunucuda yeni paketle aynı komut yeterlidir. Kurulu sertifika artık tanınmıyor, paketteki
  tanınıyorsa `ca.pem` yenilenir; çalışan sertifikaya dokunulmaz. Elle kurulmuş sunucuda sertifikayı `gateway.ca_file` dosyasına ekleyin.

### Soru sormadan (SCCM ve benzeri)

Aynı ZIP'i dağıtıp açılan klasörde yönetici ya da SYSTEM hesabıyla çalıştırın:

```powershell
.\coremetry-agent.exe install -iis-pools none
```

- `-iis-pools all`, `none` ya da `"OrdersPool,Payments Api"`. Ad sunucuda yoksa hiçbir şey kurulmaz. Yazılmazsa ve konsol yoksa hiçbir havuz izlenmez.
- `-recycle-pools` seçilen havuzları hemen yeniden başlatır; yazılmazsa havuzun kendi yeniden başlaması beklenir.
- `-dir`, `-log-dir` ve `-account` paketle de kullanılır. `-endpoint`, `-env`, `-service-name` ve `-ca-file` kabul edilmez; adresler paketten gelir.
- Komut başarısızsa çıkış kodu 0 değildir; veri 2 dakikada gitmediyse de öyledir, bu durumda ajan kurulu kalır.
- Dağıtım haftalara yayılacaksa 30 günlük paket seçin.

### Güncelleme ve kaldırma

Yeni paketi indirip aynı komutu çalıştırın. Ayar dosyası, seçili havuzlar ve ajanın kimliği korunur; sunucu listede aynı sunucu olarak
kalır. Yeni sürüm çalışmazsa eskisi geri konur. Paketteki ajan, Coremetry'nin kendi sürümüdür. Elle kurulmuş bir sunucuda da çalışır:
ortam aynıysa, Coremetry bağlantısı yoksa ve paketin süresi dolmamışsa bağlantıyı ekler, başka ayara dokunmaz. Kurulu ajan paketteki
sürümden yeniyse hiçbir şey değişmez; eski bir paketi yeniden dağıtmak ajanı geri götürmez.

Kaldırmak ve geçici durdurmak: [Durdurma ve kaldırma](#durdurma-ve-kaldırma).

## Elle kurulum

Paket kullanılamıyorsa (Coremetry'ye erişimi olmayan sunucu, özel ayar dosyası) aşağıdaki adımlar geçerlidir.

### Gerekenler

- 64 bit Windows Server ve yönetici PowerShell.
- Sunucudan merkezi Collector adresine erişim (gRPC için genellikle 4317).
- Kurum sertifikası kullanılıyorsa CA dosyası (PEM).
- Settings → Agents'tan yönetilecekse Coremetry adresine 443 erişimi. İsteğe bağlıdır.

### 1. Dosyaları indirin

[GitHub Releases](https://github.com/cosretr/coremetry/releases) sayfasındaki sürümden `coremetry-agent.exe`, `agent.example.yaml` ve
`SHA256SUMS.txt` dosyalarını sunucuda geçici bir klasöre alın. Özeti `SHA256SUMS.txt` içindeki satırla karşılaştırın:

```powershell
Get-FileHash -Algorithm SHA256 .\coremetry-agent.exe
```

### 2. Kurun ve başlatın

Tek komut ayar klasörünü ve dosyasını oluşturur, servisi kaydeder:

```powershell
.\coremetry-agent.exe install -endpoint otel-gateway.example.internal:4317 -env prep -ca-file .\ca.pem
Start-Service coremetry-agent
```

- `-ca-file` kurum sertifikasını ayar dosyasının yanına kopyalar; kurum sertifikası yoksa yazılmaz.
- `-service-name <ad>` isteğe bağlıdır; yazılmazsa servis adı bilgisayarın adıdır.
- Kurulum başarısız olursa oluşturduğu dosyaları geri alır.
- Ayar dosyası zaten varsa bu dört seçenek kabul edilmez; dosya değişmeden kullanılır.
- Sunucuda IIS varsa hangi uygulama havuzlarının izleneceğini sorar; Enter hepsidir, istemezseniz `hiçbiri` yazın. Ayrıntı:
  [IIS uygulamalarını izleme](windows-agent-iis-izleme.md). Java servisleri (Tomcat, WinSW…):
  [Java servislerini izleme](windows-agent-java-izleme.md). .NET Framework servisleri:
  [.NET servislerini izleme](windows-agent-net-servis-izleme.md).
- Hiç seçenek yazmadan `install` çalıştırırsanız ve dosya yoksa doldurulacak bir `agent.yaml` oluşturur, yerini yazar ve durur.
  Adresi yazıp aynı komutu yeniden çalıştırın.

İlk dört seçenek v0.10.2709 ile geldi.

### 3. Ayar dosyası

`C:\ProgramData\Coremetry\Agent\agent.yaml`, en kısa hâliyle:

```yaml
gateway:
  endpoint: otel-gateway.example.internal:4317
  ca_file: C:\ProgramData\Coremetry\Agent\ca.pem
environment: prep
```

`ca_file` yazılmazsa Windows'un güvendiği sertifikalar kullanılır. Tanınmayan bir anahtar hatadır. Tüm seçenekler (vekil sunucu, HTTP,
IIS, bellek sınırı) açıklamalarıyla `agent.example.yaml` dosyasındadır.

Dosyayı değiştirdikten sonra:

```powershell
.\coremetry-agent.exe check
Restart-Service coremetry-agent
```

`check` `config ok` yazmalıdır. `warning:` satırları kurulumu durdurmaz. `install` servisi kaydeder ama başlatmaz; sunucu yeniden
başladığında servis kendiliğinden açılır.

| Ne | Varsayılan yer | Değiştirmek için |
|---|---|---|
| Program | D: sabit diskse `D:\Coremetry\Agent`, değilse `C:\Program Files\Coremetry\Agent` | `install -dir <klasör>` |
| Loglar | E: sabit diskse `E:\Logs\Coremetry\Agent`, değilse ayar dosyasının yanındaki `logs` | `install -log-dir <klasör>` |
| Ayar dosyası | `C:\ProgramData\Coremetry\Agent\agent.yaml` | `-config <dosya>` |
| Servis hesabı | LocalSystem | `install -account "NT SERVICE\coremetry-agent"` |

### 4. Çalıştığını doğrulayın

```powershell
Get-Service coremetry-agent
Get-Content 'E:\Logs\Coremetry\Agent\agent.log' -Tail 20
```

Servis `Running` olmalıdır. Log klasörünün yerini `install` çıktısındaki `logs:` satırı gösterir. Aynı klasördeki `otelcol.log`,
merkezi Collector'a gönderim hatalarını içerir.

### 5. Coremetry'den yönetin (isteğe bağlı)

Paketle kurulan sunucuda bu hazırdır. Elle kurulan sunucunun Settings → Agents listesinde görünmesi ve ayarlarının oradan değişmesi için:
[Windows ajanını Coremetry'den yönetme](windows-agent-uzaktan-yonetim.md).

### Elle yükseltme

Paketle yükseltmek daha kolaydır (yukarıda). Paketsiz `install` kurulu servisin üzerine yazmaz; önce kaldırılır. Yeni `coremetry-agent.exe` dosyasının bulunduğu klasörde:

```powershell
.\coremetry-agent.exe uninstall
.\coremetry-agent.exe install
Start-Service coremetry-agent
```

Kurulumda `-dir`, `-account` ya da `-config` kullandıysanız aynı seçenekleri yeniden yazın. Ayar dosyası, token ve ajanın kimliği yerinde
kalır; sunucu listede aynı sunucu olarak görünür. Bu sırada ölçümlerde kısa bir boşluk olur; olay günlüğü için aşağıya bakın.
İzlenen IIS havuzu varsa `uninstall` 5 dakika kadar bekleyebilir; Ctrl+C beklemeyi keser.

#### Daha önce ayrı Collector kurulmuş sunucular

Ayar dosyasında `collector.path` duruyorsa yükseltmeden sonra da o program kullanılır, hiçbir şey değişmez. Ajanın kendi toplamasına
geçmek için `collector:` bölümünden `path` ve varsa `sha256` satırlarını silin (bölüm boş kalıyorsa başlığını da), sonra servisi yeniden
başlatın:

```powershell
.\coremetry-agent.exe check
Restart-Service coremetry-agent
```

Sunucu Coremetry'de aynı sunucu olarak kalır. Veri geldiğini gördükten sonra `otelcol-contrib.exe` kaldırılabilir.

## Veride görünen adlar

- Sunucunun kendi verisinde (işlemci, bellek, disk, IIS, olay günlükleri) hem sunucu adı hem servis adı bilgisayarın adıdır.
- Servis adını değiştirmek için ayar dosyasına `service_name: <ad>` yazıp servisi yeniden başlatın (v0.10.2709 ve sonrası; önce ajanı
  güncelleyin, eski ajan bu satırı tanımaz ve başlamaz). Aynı ad birden çok sunucuda kullanılabilir. Sunucu adı `host_name` ile değişir.
- Uygulamanın servis adını uygulama verir (`OTEL_SERVICE_NAME`); ajan bu adı değiştirmez, yalnız ad hiç yoksa `service_name` değerini, o da yoksa bilgisayarın adını yazar.

## Ekip bilgisi ve dolan disk

Ayar dosyasına sunucunun ekipleri yazılabilir (v0.10.2728 ve sonrası; önce ajanı güncelleyin, eski ajan bu satırları tanımaz ve başlamaz):

```yaml
ug_team: Payments Dev      # sahibi olan ekip
sy_team: Web Operations    # işletim (SRE) ekibi
```

İkisi de isteğe bağlıdır; yazılmayabilir ya da boş bırakılabilir. Ajanı yeniden başlatın (`Restart-Service coremetry-agent`). Podlardaki `ug-team` /
`sy-team` ile aynı bilgidir: sunucunun ve üstündeki IIS uygulamalarının ekibi olarak servis kataloğuna yazılır, Problem'lerinde görünür. Uygulama kendi
ekibini gönderiyorsa o kalır; katalogda elle yazılmış ekip değişmez. Aynı servis adını kullanan sunuculara aynı ekipleri yazın.

Bir Windows diski %85 dolunca Coremetry o sürücü için Problem açar, %83'ün altına inince kapatır. Bildirim göndermez. CD ve ISO sürücülerine bakılmaz.
Metriklerin VictoriaMetrics'te olması gerekir.

## Önemli Windows olayları (varsayılan açık)

Ajan bir siteyi ya da sunucuyu durduran birkaç olayı gönderir. Süzmeyi Windows yapar: başka hiçbir olay okunmaz, gönderilmez.

| Günlük | Kaynak ve kimlik | Ne demek |
|---|---|---|
| System | `Microsoft-Windows-WAS` 5002 · 5057 · 5059 | Uygulama havuzu durdu, site cevap vermez |
| System | `Microsoft-Windows-WAS` 5009 · 5010 · 5011 · 5012 | Havuzun çalışan süreci çöktü ya da yanıt vermedi |
| System | `Microsoft-Windows-WAS` 5074–5080 · 5117 | Havuz yenilendi (süre, istek sayısı, saat, bellek, elle, ayar değişikliği) |
| System | `Service Control Manager` 7031 · 7034 | Bir Windows servisi beklenmedik biçimde kapandı |
| System | `Microsoft-Windows-Kernel-Power` 41, `EventLog` 6008 | Sunucu düzgün kapanmadan yeniden başladı |
| Application | `Application Error` 1000 | Bir program çöktü |
| Application | `.NET Runtime` 1026 | Bir .NET programı yakalanmayan istisnayla kapandı (metinde istisna ve yığın izi vardır) |

Kaynak: Microsoft Learn —
[WAS havuz](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-server-2008-r2-and-2008/cc735151(v=ws.10)),
[WAS yenileme](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-server-2008-r2-and-2008/cc735206(v=ws.10)),
[WAS süreç](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-server-2008-r2-and-2008/cc735119(v=ws.10)),
[süreç çökmesi](https://learn.microsoft.com/en-us/troubleshoot/developer/webapps/iis/site-behavior-performance/process-termination-crash),
[7031](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-server-2008-r2-and-2008/cc756337(v=ws.10)),
[7034](https://learn.microsoft.com/en-us/archive/technet-wiki/1363.windows-server-2008-event-id-7034-service-stop-operations),
[41 ve 6008](https://learn.microsoft.com/en-us/troubleshoot/windows-client/performance/event-id-41-restart).
WAS'ın "havuz yeniden açıldı" olayı yoktur; Coremetry bunu havuzun durum ölçümünden okur.

- **Kapatmak:** `receivers:` bölümüne `events: "off"` yazıp servisi yeniden başlatın. Coremetry'den olay günlüğü "hiçbiri"
  seçilirse bu olaylar da gitmez.
- **`logs: on` ya da Coremetry'den seçilmiş kanal** o günlüğü bütün olarak gönderir; seçilmiş olaylar o günlük için ayrıca
  gönderilmez, aynı olay iki kez gelmez.
- **Merkezi Collector log kabul etmiyorsa** olaylar gitmez, başka hiçbir şey değişmez: ölçümler ve istek izleri gider, ajan
  sağlıklı görünür. `coremetry-agent.exe check` bunu "Windows olayları:" satırında söyler, `agent.log` bir kez yazar. Collector'da
  log hattı açılınca (`docs/operator/server-logs.md`, 2. adım) servis yeniden başlatılmadan gitmeye başlar; o ana kadarki olaylar gelmez.
- `collector.path` ile ayrı Collector kullanan sunucuda bu özellik yoktur.
- Önce ajanı güncelleyin: eski ajan `events` satırını tanımaz ve başlamaz.

Olayların Coremetry'de saklanması, site sayfasında görünmesi ve duran site için Problem kuralı: `docs/operator/server-logs.md`.

## Loglar (varsayılan kapalı)

Ajan yukarıdaki olaylar dışında log göndermez. Açmak için ayar dosyasındaki `receivers:` bölümüne `logs: on` yazıp servisi yeniden başlatın:

```yaml
receivers:
  logs: on
```

Bu satır Windows olay günlüklerini (Application, System) ve sunucudaki uygulamaların ajana verdiği logları birlikte açar. Ölçümler ve
istek izleri bu satırdan etkilenmez. Coremetry'den olay günlüğü kanalı seçilirse `logs: off` iken de yalnız o kanallar gönderilir.
Önce ajanı güncelleyin: eski ajan bu satırı tanımaz ve başlamaz. Önceki sürümlerde olay günlükleri açıktı; güncellemeden sonra
sürmesini istiyorsanız bu satırı ekleyin.

Ajanın log hattından çıkan her kayıt `coremetry.agent.kind = windows-agent` etiketini taşır; Coremetry sunucu loglarını bu etiketle tanır.
Ölçümlere ve istek izlerine bu etiket eklenmez. Logları Coremetry'de saklamanın adımları: `docs/operator/server-logs.md`.

## Ajan kapalıyken yazılan olaylar

Bu bölüm önemli Windows olayları ve açıksa olay günlükleri için geçerlidir.

Ajan her olay günlüğünde (seçilmiş olaylar için ayrıca bir tane) nerede kaldığını ayar dosyasının yanındaki `state\eventlog` klasöründe tutar (`state_dir`
yazılıysa onun altında). Güncelleme, yeniden başlatma ya da çökme sırasında yazılan olaylar, servis yeniden açılınca kendi zamanlarıyla
gönderilir. Ayar gerekmez.

- İlk kurulumda (ve bu özelliği getiren ilk güncellemede) okuma o andan başlar; eski olaylar gönderilmez. Bir günlükte ilk olay
  okunana kadar kayıtlı yer yoktur.
- Uzun süre kapalı kalan bir ajan açılınca, günlükte hâlâ duran bütün olayları gönderir. Bunu istemiyorsanız servis kapalıyken
  `state\eventlog` klasörünü silin.
- Windows'un üzerine yazdığı ya da silinen olaylar geri gelmez; okuma sıradaki olaydan sürer.
- Servis durduğu anda okunmuş ama henüz gönderilmemiş olaylar (en çok son 10 saniye; merkezi Collector'a ulaşılamıyorsa bekleyen
  kuyruk) kaybolur.
- Merkezi Collector'a uzun süre ulaşılamazsa olaylar yine kaybolabilir: gönderilemeyen veri 5 dakika sonra bırakılır.
- Her günlüğün ayrı dosyası vardır. Bir dosya kilitli ya da yazılamaz durumdaysa ajan yine çalışır ve ölçüm gönderir; yalnız o günlükte
  kapalıyken yazılan olaylar atlanır. Dosya her dakika yeniden denenir, açılınca yer yine saklanır. Hiç açılmazsa eski yer kalır ve
  sonraki başlangıçta o günlüğün olayları ikinci kez gelebilir. Bozuk dosya `.damaged` adıyla kenara alınır, yenisi açılır.
  `otelcol.log` bunları `event log position` ile başlayan satırla yazar.
- Ayar dosyasında `collector.path` olan sunucularda bu özellik yoktur; okuma her başlangıçta o andan başlar.
- Eski yer şu durumlarda kullanılmaz, okuma o andan başlar: `collector.path`'ten ya da eski bir ajan sürümünden dönüş, Coremetry'den
  kapatılıp yeniden açılan günlük, imajdan kopyalanan sunucu, bilgisayar adının değişmesi. `agent.log` bunu yazar.

## Windows servisleri

Ajan sunucuyla birlikte başlayan servislerin ve Windows'un parçası olmayan servislerin durumunu dakikada bir okur. Hiçbir servisi
başlatmaz, durdurmaz, değiştirmez. Coremetry'de sunucu sayfasındaki **Windows servisleri** bölümünde görünür.

Düzenli çalışan bir servis hatayla durur ya da sunucu yeniden başlayınca ayağa kalkmazsa Problems sayfasında bir satır açılır, bildirim
gönderilmez. Duruşta 10 dakika, açılışta yaklaşık 20 dakika beklenir. Elle durdurulan servis satır açmaz.

Kapatmak için ayar dosyasındaki `receivers:` bölümüne `services: "off"` yazıp servisi yeniden başlatın. Coremetry'den "Performans
sayaçları" kapatılınca bu da kapanır. `collector.path` ile ayrı Collector kullanan sunucuda bu bölüm yoktur.

## Bağlantılar (varsayılan kapalı)

Açılırsa ajan hangi sürecin hangi adres ve porta bağlandığını dakikada bir Windows'un TCP tablosundan okur. Yalnız okur; komut satırı ve
bağlantının içeriği gönderilmez. İstemci bilgisayarların IP'leri de gönderilir. Coremetry'de henüz sayfası yoktur; şimdilik tek bir test
sunucusunda ölçüm içindir. Tasarım: [baglanti-haritasi-tasarim.md](baglanti-haritasi-tasarim.md).

**Açmak:** önce bu özelliği içeren ajan sürümünü kurun. `agent.yaml` içindeki `receivers:` bölümüne satırı ekleyin, sonra servisi yeniden başlatın:

```yaml
receivers:
  connections: "on"
```

```powershell
.\coremetry-agent.exe check
Restart-Service coremetry-agent
```

**Bir gün sonra bakılacaklar:** log klasöründeki `otelcol.log`. İlk okumada ve sonra saatte bir `connections read` satırı yazılır; içinde adres
ya da ad yoktur.

```powershell
Select-String -Path E:\Logs\Coremetry\Agent\otelcol*.log -Pattern 'connections read' | Select-Object -Last 24
```

| Alan | Anlamı | Beklenen |
|---|---|---|
| `rows` | TCP tablosundaki satır | sunucuya göre |
| `targets` | birleştirmeden sonra kalan hedef, son satırdan beri en yüksek | sunucuya göre; tavan kararı buna bakar |
| `series` | gönderilen ya da yeri bir saat tutulan hedef | en çok 200 |
| `new_series` | son satırdan beri ilk kez ya da yerini kaybettikten sonra yeniden gönderilen seri | ilk saatten sonra küçük; bir günün toplamı o gün açılan farklı serinin üst sınırıdır |
| `left_out_out`, `left_out_in` | tavana sığmayan giden, gelen hedef, son satırdan beri en yüksek | 0 |
| `left_out_idle` | yer bulamayan, istemcisi olmayan port; eksik istemci demek değildir | 0 olması gerekmez |
| `read_ms`, `slowest_read_ms` | bu okumanın ve son saatin en yavaş okumasının süresi | 200'ün altında |

Metrikler: `host.process.connections` ve yalnız tavan dolunca `host.process.connections.left_out`. Sunucunun kendisiyle ve ajanın kendi
bağlantıları gönderilmez. İki okuma arasında açılıp kapanan bağlantı görülmez.

**Kapatmak:** satırı `"off"` yapıp ya da silip servisi yeniden başlatın. Coremetry'den "Performans sayaçları" kapatılınca bu da kapanır.
`collector.path` ile ayrı Collector kullanan sunucuda çalışmaz.

**Eski sürüme dönmeden önce satırı silin:** bu ayarı tanımayan ajan dosyanın tamamını reddeder ve başlamaz (`"off"` yazsa bile).

## Bir alıcı açılamazsa

Ajanın kendi toplamasında bir alıcının açılamaması ötekileri durdurmaz. Örnekler: uygulamaların veri gönderdiği 4317 ya da 4318
portunu başka bir program kullanıyor; bir IIS sayacı eksik ya da bozuk.

- İşlemci, bellek, disk ve öteki veriler gitmeye devam eder. Yalnız açılamayan alıcının verisi eksik kalır.
- `otlp` alıcısı iki portu birlikte açar: biri doluysa ikisi de açılmaz. Başka port seçmek için ayar dosyasındaki `receivers:`
  bölümüne `otlp_grpc_port` / `otlp_http_port` yazın.
- `agent.log` ve Event Log (kimlik 120) alıcının adını ve nedeni yazar: `receiver otlp does not run`. Coremetry'de ajan sağlıksız
  görünür, neden `receivers` bileşenindedir. `install` da bunu ekrana yazar.
- Ajan önce birkaç saniyede bir, sonra dakikada bir yeniden dener. Neden ortadan kalkınca alıcı servis yeniden başlatılmadan açılır
  ve `agent.log`'a `runs again` yazılır.
- Seçilmiş Windows olayları da böyledir (`windowseventlog/coremetry_events`).
- Olay günlüğü kanalları bunun dışındadır: açılamayan bir kanal Collector'ı durdurur (Coremetry'den gelen hatalı kanal ayarı böyle
  anlaşılır ve geri alınır).
- Ayar dosyasında `collector.path` olan sunucularda bu özellik yoktur.

## Servis hatayla kapanırsa

Ajan bir hatayla kapanırsa (log klasörünün diski geç geldi, ayar dosyası okunamıyor) Windows onu 10 saniye, 30 saniye ve 1 dakika sonra,
ardından 5 dakikada bir yeniden başlatır. Neden Event Log'da yazar. `disable`, `Stop-Service` ve sunucunun kapanması hata sayılmaz.

Eski sürümler yalnız çökmeden sonra yeniden başlıyordu. Kurulu sunucuda yeni ayarı paketle yükseltme, elle yükseltme
(`uninstall` + `install`) ya da `enable` komutu yazar; yalnız `coremetry-agent.exe` dosyasını değiştirmek yazmaz.

## Durdurma ve kaldırma

| Komut | Etkisi |
|---|---|
| `.\coremetry-agent.exe disable` | Servisi durdurur, sunucu yeniden başlasa da açılmaz. IIS havuzlarına yazılanları geri alır |
| `.\coremetry-agent.exe enable` | Yeniden açar |
| `.\coremetry-agent.exe uninstall` | IIS havuzlarına yazılanları geri alır, servisi kaldırır. Program, ayar ve log klasörleri kalır; yerlerini yazar |

Komutları yönetici PowerShell'de, programın kurulu olduğu klasörde çalıştırın. Hiçbiri IIS havuzunu yeniden başlatmaz; geri alınamayan
havuzu adıyla yazar.

## Sık görülen sorunlar

| Belirti | Bakılacak yer |
|---|---|
| `service coremetry-agent already exists` | Ajan zaten kurulu. Yeni paketle `install` ya da elle yükseltme adımları |
| `config:` ya da `error: <anahtar>:` ile başlayan hata | Ayar dosyasında yanlış ya da eksik anahtar; mesaj adını yazar |
| Servis açılıp duruyor | Event Viewer → Windows Logs → Application, kaynak `coremetry-agent`. Windows en geç 5 dakikada bir yeniden dener |
| `receiver ... does not run` | O alıcının verisi eksik, ötekiler gidiyor: "Bir alıcı açılamazsa" bölümü |
| `logrotate: this file cannot be rotated` | Log dosyasını başka bir program açık tutuyor. Log aynı dosyaya yazılmaya devam eder, dosya bırakılınca kendiliğinden döner |
| Veri toplama başlamıyor | `otelcol.log`'un son satırları. Ayarda `collector.path` varsa yol doğru mu, `sha256` dosyayla aynı mı |
| Servis çalışıyor, veri gelmiyor | `otelcol.log`. Zaman aşımı: güvenlik duvarı. `certificate signed by unknown authority`: `ca_file` |
