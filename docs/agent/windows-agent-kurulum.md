# Windows ajanı kurulumu

`coremetry-agent`, Windows sunucusunun CPU, bellek, disk, ağ ve IIS ölçümlerini merkezi OpenTelemetry
Collector'a (gateway) gönderen Windows servisidir. İstenirse Windows olay günlüklerini ve uygulama loglarını da gönderir. Bu belge tek sunucuya elle kurulumu anlatır.

## Gerekenler

- 64 bit Windows Server ve yönetici PowerShell.
- Sunucuya ayrıca Collector kurulmaz; veriyi ajan kendisi toplar ve gönderir.
- Sunucudan merkezi Collector adresine erişim (gRPC için genellikle 4317).
- Kurum sertifikası kullanılıyorsa CA dosyası (PEM).
- Settings → Agents'tan yönetilecekse Coremetry adresine 443 erişimi. İsteğe bağlıdır.

## 1. Dosyaları indirin

[GitHub Releases](https://github.com/cosretr/coremetry/releases) sayfasındaki sürümden `coremetry-agent.exe`, `agent.example.yaml` ve
`SHA256SUMS.txt` dosyalarını sunucuda geçici bir klasöre alın. Özeti `SHA256SUMS.txt` içindeki satırla karşılaştırın:

```powershell
Get-FileHash -Algorithm SHA256 .\coremetry-agent.exe
```

## 2. Kurun ve başlatın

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
  [IIS uygulamalarını izleme](windows-agent-iis-izleme.md).
- Hiç seçenek yazmadan `install` çalıştırırsanız ve dosya yoksa doldurulacak bir `agent.yaml` oluşturur, yerini yazar ve durur.
  Adresi yazıp aynı komutu yeniden çalıştırın.

İlk dört seçenek v0.10.2709 ile geldi.

## 3. Ayar dosyası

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

## 4. Çalıştığını doğrulayın

```powershell
Get-Service coremetry-agent
Get-Content 'E:\Logs\Coremetry\Agent\agent.log' -Tail 20
```

Servis `Running` olmalıdır. Log klasörünün yerini `install` çıktısındaki `logs:` satırı gösterir. Aynı klasördeki `otelcol.log`,
merkezi Collector'a gönderim hatalarını içerir.

## 5. Coremetry'den yönetin (isteğe bağlı)

Sunucunun Settings → Agents listesinde görünmesi ve ayarlarının oradan değişmesi için:
[Windows ajanını Coremetry'den yönetme](windows-agent-uzaktan-yonetim.md).

## Yükseltme

`install` kurulu servisin üzerine yazmaz; önce kaldırılır. Yeni `coremetry-agent.exe` dosyasının bulunduğu klasörde:

```powershell
.\coremetry-agent.exe uninstall
.\coremetry-agent.exe install
Start-Service coremetry-agent
```

Kurulumda `-dir`, `-account` ya da `-config` kullandıysanız aynı seçenekleri yeniden yazın. Ayar dosyası, token ve ajanın kimliği yerinde
kalır; sunucu listede aynı sunucu olarak görünür. Bu sırada ölçümlerde kısa bir boşluk olur; olay günlüğü için aşağıya bakın.
İzlenen IIS havuzu varsa `uninstall` 5 dakika kadar bekleyebilir; Ctrl+C beklemeyi keser.

### Daha önce ayrı Collector kurulmuş sunucular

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

## Loglar (varsayılan kapalı)

Ajan log göndermez. Açmak için ayar dosyasındaki `receivers:` bölümüne `logs: on` yazıp servisi yeniden başlatın:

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

Bu bölüm loglar açıkken geçerlidir.

Ajan her olay günlüğünde (Application, System) nerede kaldığını ayar dosyasının yanındaki `state\eventlog` klasöründe tutar (`state_dir`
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
| `service coremetry-agent already exists` | Ajan zaten kurulu. Yükseltme adımlarını izleyin |
| `config:` ya da `error: <anahtar>:` ile başlayan hata | Ayar dosyasında yanlış ya da eksik anahtar; mesaj adını yazar |
| Servis açılıp duruyor | Event Viewer → Windows Logs → Application, kaynak `coremetry-agent` |
| Veri toplama başlamıyor | `otelcol.log`'un son satırları. Ayarda `collector.path` varsa yol doğru mu, `sha256` dosyayla aynı mı |
| Servis çalışıyor, veri gelmiyor | `otelcol.log`. Zaman aşımı: güvenlik duvarı. `certificate signed by unknown authority`: `ca_file` |
