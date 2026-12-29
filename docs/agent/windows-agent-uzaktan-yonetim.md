# Windows ajanını Coremetry'den yönetme

Elle kurulan `coremetry-agent` varsayılan olarak Coremetry'ye bağlanmaz. Yerel yapılandırmaya `opamp` bloğu eklenince Settings → Agents
listesinde görünür ve oradan yayımlanan ayarları uygular. Telemetri yolu değişmez: veri yine kurum gateway'ine gider.
Ajanın kurulumu: [windows-agent-kurulum.md](windows-agent-kurulum.md). Sözleşme: `opamp-server-design.md` §S1–S6. Tasarım: `windows-agent-design.md`.

## Kurulum

**Settings → Agents → Sunucu ekle** paketiyle kurulan sunucu bağlı gelir (v0.10.2719); aşağıdaki adımlar gerekmez
([paketle kurulum](windows-agent-kurulum.md#paketle-kurulum)). Paketin token'ı Token'lar listesinde değil Kurulum bölümünde görünür. Elle:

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
     endpoint: https://coremetry-opamp.example.internal
     token_file: C:\ProgramData\Coremetry\Agent\opamp-token
     fleet: web
   ```
4. Ajanın klasöründe `.\coremetry-agent.exe check -config <dosya>` çalıştırın, ardından `Restart-Service coremetry-agent`. Ajan bir dakika içinde listede olmalıdır.

| Anahtar | Anlamı | Varsayılan |
|---|---|---|
| `endpoint` | `https://host[:port]` (`wss://` da olur); yol yazılmazsa `/v1/opamp` | — |
| `token_file` / `token_env` | Token'ın dosyası (tam yol) ya da ortam değişkeninin adı; tam olarak biri. Token'ı yapılandırmaya yazmak (`token:`) hatadır | — |
| `fleet` | Grup adı: küçük harf, rakam, `-`; en çok 63 | boş |
| `ca_file` | Kurum CA paketi (PEM) | `gateway.ca_file` |
| `proxy` | `http://host:port` ya da `https://host:port`; `none` = doğrudan. `gateway.proxy` bu bağlantıda kullanılmaz | makinenin `HTTPS_PROXY` / `NO_PROXY` değişkenleri |
| `no_proxy` | Proxy'siz gidilecek adresler, `NO_PROXY` yazımıyla | boş |
| `transport` | `auto`, `ws`, `http` | `auto` |
| `remote_config` | `off`: ajan yalnız bildirir. Coremetry'den gelen ayarlar ve kapatma, önceden alınmış olanlar dahil, yok sayılır | `on` |
| `insecure` | `http://` (`ws://`) izni; token düz metin gider, yalnız laboratuvar | `false` |

Bu blok uzaktan değiştirilemez.

## Uzaktan ne değişir

| Bugün uygulanır | Kabul edilir, saklanır, bu sürümde etkisiz | Hiçbir zaman |
|---|---|---|
| `agent: on/off`, `collection_interval`, `receivers` (hostmetrics, windowsperfcounters (Windows servislerinin durumuyla birlikte), iis, windowseventlog kanalları); seçili IIS havuzları için `instrumentation: off`, `exclude: iis:<havuz>`, `service_names: iis:<havuz>`; seçili Java ve .NET Framework servisleri için aynısı, `svc:<servis>` ile | `exclude` ve `service_names` içindeki `proc:` girdileri | gateway adresi, proxy, CA, `environment`, Collector yolu, yerel OTLP alıcısı, `opamp` bloğu |

Hangi havuzun izleneceği yalnız sunucuda seçilir ([windows-agent-iis-izleme.md](windows-agent-iis-izleme.md)). Uzaktan ayar bu seçimi
daraltır ya da adını değiştirir, genişletemez ve hiçbir havuzu yeniden başlatmaz.

Etkisiz alanlar ajanın sağlık bilgisindeki `remote-config` bileşeninde adıyla yazar. Belgede tek bir bilinmeyen anahtar ya da
yanlış tip varsa belgenin tamamı reddedilir. Belgede olmayan alan yerel yapılandırmadaki değerini korur.

Uygulama sırası: katmanlar birleştirilir, Collector YAML'ı üretilir, `otelcol validate` koşar, dosya değiştirilir, Collector
yalnız YAML değiştiyse yeniden başlar. Bu sırada kısa bir veri boşluğu olur.

| Durum | Anlamı |
|---|---|
| `APPLYING` | Uygulanıyor; Collector'ın sağlıklı kaldığı doğrulanıyor (en az 30 sn) |
| `APPLIED` | Çalışan yapılandırma budur |
| `FAILED` | Uygulanmadı ya da 2 dakika içinde sağlıklı olmadı ve önceki yapılandırmaya dönüldü; neden durumun yanında yazar |

`FAILED` olunca ne olur:

- **Ayar hatalıysa** (bilinmeyen anahtar, Collector'ın reddettiği dosya, açılmayan olay günlüğü kanalı) servis yeniden başlayana kadar bir daha
  denenmez; başlayınca bir kez daha denenir. Düzeltip yeni sürüm yayımlayın.
- **Neden sunucudaysa** (Collector dosyası `sha256` tutmadığı için reddedildi, dosya kilitli, disk dolu, doğrulama zaman aşımına
  uğradı, Collector değişiklikten önce de çalışmıyordu) metinde `not the fault of the settings` yazar. Ajan 5 dakikada bir
  kendiliğinden yeniden dener; yeni sürüm yayımlamak gerekmez. IIS havuzlarında izlemeyi kapatan ayarlar (`instrumentation: off`, `exclude`) bunu beklemez.

Açılamayan bir IIS ya da OTLP alıcısı ayarı geri aldırmaz: ayar `APPLIED` olur, öteki veriler gider, ajan sağlıksız görünür ve neden
`receivers` bileşeninde yazar ([Bir alıcı açılamazsa](windows-agent-kurulum.md#bir-alıcı-açılamazsa)).

Event Log: 102 ayarlar uygulandı ya da Collector uzaktan kapatıldı, 121 ayarlar uygulanamadı (neden metinde), 130 Coremetry'ye
bağlanılamıyor. `.\coremetry-agent.exe check` son ayarın durumunu `settings from Coremetry:` satırında yazar.

## Kapatma

- **Uzaktan:** `agent: off` Collector'ı durdurur ve IIS havuzlarındaki izlemeyi geri alır (havuz yeniden başlatılmaz). Servis çalışır ve bağlı kalır, `agent: on` ile geri açılır.
- **Yerel:** `.\coremetry-agent.exe disable` servisi durdurur ve devre dışı bırakır. Uzaktan geri açılamaz, yalnız `.\coremetry-agent.exe enable`.
- **Yalnız bağlantı:** `opamp` bloğunu silip servisi yeniden başlatın. Son uzak ayarlar da bırakılır, yerel yapılandırma geçerli olur.

## Coremetry'ye ulaşılamazsa

Collector etkilenmez. Son geçerli uzak ayar diskte durur ve servis yeniden başlasa da bağlantısız uygulanır. Ajan artan aralıkla
yeniden dener (en çok 1 dakika; token reddedilirse en çok 5 dakika). Event Log'a saatte en çok bir uyarı düşer (kimlik 130).

`transport: auto` iken WebSocket art arda üç kez geçemezse ya da açılıp 30 saniye cevap vermezse ajan HTTP'ye iner ve 30 saniyede bir sorar. WebSocket'i 1 dakika sonra
yeniden dener; her başarısız denemede bekleme ikiye katlanır (en çok 30 dakika). HTTP de kesilip geri gelirse bekleme yine 1 dakikaya iner. HTTP'de ayarlar 30 saniyeye kadar gecikir ve duran ajan listede geç çevrimdışı olur.

| `agent.log` / belirti | Bakılacak yer |
|---|---|
| `401` | Token iptal edilmiş ya da yanlış (paketle eklenmiş sunucu, paketin süresi dolunca bağlı kalır). Dosyaya yenisini yazın; servis yeniden başlatılmaz, en geç 5 dakikada bağlanır |
| `token file ...` | Dosya yok, boş, `cma_` token'ı değil ya da servis hesabı okuyamıyor |
| `certificate signed by unknown authority` | `ca_file` |
| `scope_mismatch` | Token'ın ortamı ile `environment` farklı |
| `WebSocket does not get through` | Aradaki proxy yükseltmeyi kesiyor; HTTP ile çalışır, bir şey yapmak gerekmez |

## Citrix / NetScaler arkasında

`endpoint` bir NetScaler sanal sunucusuna (vserver) bakıyorsa ağ ekibinden istenecekler:

- **WebSocket'i açın.** HTTP profilinde varsayılan olarak kapalıdır. vserver'a bağlı profilde:
  `set ns httpProfile <profil> -webSocket ENABLED`. Açılmazsa ajan yine çalışır, HTTP ile 30 saniyede bir sorar.
- **Boşta kalma süreleri:** istemci ve sunucu tarafında en az 90 saniye (ajan 30 saniyede bir mesaj yollar).
- **Başlıklar:** `Authorization`, `Coremetry-Agent-Process` ve `Coremetry-Host-Id` silinmeden geçmeli.
- **Host adı:** arkaya, OpenShift route'unun beklediği Host adı gitmeli.
- **Erişim:** yönetilen sunuculardan vserver'a 443 açık olmalı. Arada proxy varsa `opamp.proxy`.
- **Sertifika:** vserver sertifikasını imzalayan CA'nın PEM dosyası `opamp.ca_file` ayarına yazılır (boşsa `gateway.ca_file`).

vserver `SSL_BRIDGE` ise TLS'i NetScaler açmaz: WebSocket profili, başlık ve Host maddeleri geçerli değildir; `opamp.ca_file` arkadaki
route'un sertifikasını imzalayan CA'dır.

Kontrol: `agent.log` içinde `connected to Coremetry over WebSocket` yazmalı. `over HTTP polling` yazıyorsa WebSocket geçmiyordur.

## Bilinen sınırlar

- `coremetry-agent render` yalnız yerel yapılandırmayı gösterir. Çalışan hâli Settings → Agents'ta ve state klasöründeki
  `collector.yaml` dosyasındadır.
- Kimlik (`state` klasöründeki `opamp-instance-uid`) makineye bağlıdır: kopyalanan imaj ya da adı değiştirilen sunucu listeye
  yeni bir ajan olarak girer. Diskteki son ayarlar da makineye bağlıdır, kopyada kullanılmaz: kopya önce yerel yapılandırmayla
  başlar, bağlanınca ortam ve fleet ayarlarını alır. Asıl sunucunun kendi ayarları (kapatma dahil) kopyaya geçmez. Adı değiştirilen sunucunun eski satırı 7 gün sonra "Unutuldu" olur.
- Paket yükseltme, uzaktan yeniden başlatma ve süreç envanteri bu sürümde yoktur.
