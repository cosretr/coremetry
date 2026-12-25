# Windows ajanı kurulumu

`coremetry-agent`, Windows sunucusunun CPU, bellek, disk, ağ ve IIS ölçümlerini ve Event Log kayıtlarını merkezi OpenTelemetry
Collector'a (gateway) gönderen Windows servisidir. Bu belge tek sunucuya elle kurulumu anlatır.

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
kalır; sunucu listede aynı sunucu olarak görünür. Bu sırada kısa bir veri boşluğu olur. İzlenen IIS havuzu varsa `uninstall` 5 dakika
kadar bekleyebilir; Ctrl+C beklemeyi keser.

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
