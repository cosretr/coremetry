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

## 2. Ayar dosyasını yazın

```powershell
New-Item -ItemType Directory -Force 'C:\ProgramData\Coremetry\Agent'
notepad 'C:\ProgramData\Coremetry\Agent\agent.yaml'
```

En kısa hâli:

```yaml
gateway:
  endpoint: otel-gateway.example.internal:4317
  ca_file: C:\ProgramData\Coremetry\Agent\ca.pem
environment: prep
```

`ca_file` yazılmazsa Windows'un güvendiği sertifikalar kullanılır. Tanınmayan bir anahtar hatadır. Tüm seçenekler (vekil sunucu, HTTP,
IIS, bellek sınırı) açıklamalarıyla `agent.example.yaml` dosyasındadır.

## 3. Denetleyin, kurun, başlatın

```powershell
.\coremetry-agent.exe check
.\coremetry-agent.exe install
Start-Service coremetry-agent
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
kalır; sunucu listede aynı sunucu olarak görünür. Bu sırada kısa bir veri boşluğu olur.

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
| `.\coremetry-agent.exe disable` | Servisi durdurur, sunucu yeniden başlasa da açılmaz |
| `.\coremetry-agent.exe enable` | Yeniden açar |
| `.\coremetry-agent.exe uninstall` | Servisi kaldırır. Program, ayar ve log klasörleri kalır; yerlerini yazar |

Komutları yönetici PowerShell'de, programın kurulu olduğu klasörde çalıştırın.

## Sık görülen sorunlar

| Belirti | Bakılacak yer |
|---|---|
| `service coremetry-agent already exists` | Ajan zaten kurulu. Yükseltme adımlarını izleyin |
| `config:` ya da `error: <anahtar>:` ile başlayan hata | Ayar dosyasında yanlış ya da eksik anahtar; mesaj adını yazar |
| Servis açılıp duruyor | Event Viewer → Windows Logs → Application, kaynak `coremetry-agent` |
| Veri toplama başlamıyor | `otelcol.log`'un son satırları. Ayarda `collector.path` varsa yol doğru mu, `sha256` dosyayla aynı mı |
| Servis çalışıyor, veri gelmiyor | `otelcol.log`. Zaman aşımı: güvenlik duvarı. `certificate signed by unknown authority`: `ca_file` |
