# Windows ajanını Coremetry'den yönetme

`coremetry-agent` varsayılan olarak Coremetry'ye bağlanmaz. Yerel yapılandırmaya `opamp` bloğu eklenince Settings → Agents
listesinde görünür ve oradan yayımlanan ayarları uygular. Telemetri yolu değişmez: veri yine kurum gateway'ine gider.
Sözleşme: `opamp-server-design.md` §S1–S6. Tasarım: `windows-agent-design.md`.

## Kurulum

1. Settings → Agents'ta sunucunun ortamı için token oluşturun. Token'ın ortamı ile yapılandırmadaki `environment` aynı
   olmalıdır; değilse sunucu ajanı reddeder.
2. Token'ı ajanın veri klasöründe tek satırlık bir dosyaya yazın. Yalnız Administrators ve SYSTEM okuyabilsin (yönetici PowerShell):

   ```powershell
   $f = 'C:\ProgramData\Coremetry\Agent\opamp-token'
   Read-Host 'Token' | Set-Content -Encoding ascii $f
   icacls $f /inheritance:r /grant '*S-1-5-32-544:F' '*S-1-5-18:F'
   ```

   Servis `-account` ile başka bir hesapta koşuyorsa o hesaba da okuma izni verin.
3. `agent.yaml` dosyasına bloğu ekleyin:

   ```yaml
   opamp:
     endpoint: wss://coremetry.example.internal/v1/opamp
     token_file: C:\ProgramData\Coremetry\Agent\opamp-token
     fleet: web
   ```
4. `coremetry-agent check -config <dosya>` çalıştırın, ardından `Restart-Service coremetry-agent`. Ajan bir dakika içinde listede olmalıdır.

| Anahtar | Anlamı | Varsayılan |
|---|---|---|
| `endpoint` | `wss://host[:port]/v1/opamp`; yol zorunlu | — |
| `token_file` / `token_env` | Token'ın dosyası (tam yol) ya da ortam değişkeninin adı; tam olarak biri. Token'ı yapılandırmaya yazmak (`token:`) hatadır | — |
| `fleet` | Grup adı: küçük harf, rakam, `-`; en çok 63 | boş |
| `ca_file` | Kurum CA paketi (PEM) | `gateway.ca_file` |
| `proxy`, `no_proxy` | `http://host:port`; `none` = gateway proxy'sini kullanma | `gateway` değerleri |
| `transport` | `auto`, `ws`, `http` | `auto` |
| `insecure` | `ws://` izni; token düz metin gider, yalnız laboratuvar | `false` |

Bu blok uzaktan değiştirilemez.

## Uzaktan ne değişir

| Bugün uygulanır | Kabul edilir, saklanır, bu sürümde etkisiz | Hiçbir zaman |
|---|---|---|
| `agent: on/off`, `collection_interval`, `receivers` (hostmetrics, windowsperfcounters, iis, windowseventlog kanalları) | `instrumentation`, `exclude`, `service_names` | gateway adresi, proxy, CA, `environment`, Collector yolu, yerel OTLP alıcısı, `opamp` bloğu |

Etkisiz alanlar ajanın sağlık bilgisindeki `remote-config` bileşeninde adıyla yazar. Belgede tek bir bilinmeyen anahtar ya da
yanlış tip varsa belgenin tamamı reddedilir. Belgede olmayan alan yerel yapılandırmadaki değerini korur.

Uygulama sırası: katmanlar birleştirilir, Collector YAML'ı üretilir, `otelcol validate` koşar, dosya değiştirilir, Collector
yalnız YAML değiştiyse yeniden başlar. Bu sırada kısa bir veri boşluğu olur.

| Durum | Anlamı |
|---|---|
| `APPLYING` | Uygulanıyor; Collector'ın sağlıklı kaldığı doğrulanıyor (en az 30 sn) |
| `APPLIED` | Çalışan yapılandırma budur |
| `FAILED` | Uygulanmadı ya da 2 dakika içinde sağlıklı olmadı ve önceki yapılandırmaya dönüldü; neden durumun yanında yazar |

Başarısız aynı belge servis yeniden başlayana kadar tekrar denenmez; düzeltip yeni sürüm yayımlayın.

## Kapatma

- **Uzaktan:** `agent: off` Collector'ı durdurur. Servis çalışır ve bağlı kalır, `agent: on` ile geri açılır.
- **Yerel:** `coremetry-agent disable` servisi durdurur ve devre dışı bırakır. Uzaktan geri açılamaz, yalnız `coremetry-agent enable`.
- **Yalnız bağlantı:** `opamp` bloğunu silip servisi yeniden başlatın. Son uzak ayarlar da bırakılır, yerel yapılandırma geçerli olur.

## Coremetry'ye ulaşılamazsa

Collector etkilenmez. Son geçerli uzak ayar diskte durur ve servis yeniden başlasa da bağlantısız uygulanır. Ajan artan aralıkla
yeniden dener (en çok 1 dakika; token reddedilirse en çok 5 dakika). Event Log'a saatte en çok bir uyarı düşer (kimlik 130).

`transport: auto` iken WebSocket art arda üç kez geçemezse ajan HTTP'ye iner: 30 saniyede bir sorar, 30 dakikada bir WebSocket'i
yeniden dener. HTTP'de ayarlar 30 saniyeye kadar gecikir ve duran ajan listede geç çevrimdışı olur.

| `agent.log` / belirti | Bakılacak yer |
|---|---|
| `401` | Token iptal edilmiş ya da yanlış. Dosyaya yenisini yazın; servis yeniden başlatılmaz, en geç 5 dakikada bağlanır |
| `opamp.token_file: ...` | Dosya yok, boş ya da servis hesabı okuyamıyor |
| `certificate signed by unknown authority` | `ca_file` |
| `scope_mismatch` | Token'ın ortamı ile `environment` farklı |
| `WebSocket does not get through` | Aradaki proxy yükseltmeyi kesiyor; HTTP ile çalışır, bir şey yapmak gerekmez |

## Bilinen sınırlar

- `proxy: none` yalnız bu yapılandırmadaki proxy'yi kapatır. Makine genelinde `HTTPS_PROXY` tanımlıysa WebSocket yine onu
  kullanır; o durumda `transport: http` seçin ya da adresi makinenin `NO_PROXY` değerine ekleyin.
- `https://` şemalı proxy üzerinden WebSocket kurulamaz; `auto` HTTP'ye iner.
- `coremetry-agent render` yalnız yerel yapılandırmayı gösterir. Çalışan hâli Settings → Agents'ta ve state klasöründeki
  `collector.yaml` dosyasındadır.
- Sunucu imajını kopyalarken state klasöründeki `instance_uid` dosyasını silin. Kopya bağlanırsa sunucu ona yeni kimlik verir.
- Paket yükseltme, uzaktan yeniden başlatma ve süreç envanteri bu sürümde yoktur.
