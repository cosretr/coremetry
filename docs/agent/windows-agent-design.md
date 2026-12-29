# Windows ajanı (`coremetry-agent`) — Faz 0 audit ve tasarım

Durum: TASLAK, operatör onayı bekliyor · Taban: v0.10.2637 · Tarih: 2026-12-15 · Yalnız belge, kod değişmedi.
Dış olgular belge tarihinde resmi kaynaktan okundu; kaynak olgunun yanında. Okunamayan nokta "doğrulanmadı".
**OpAMP sözleşmesi** (instance UID, agent description, capability seti, remote config şeması, sağlık modeli, paket
adları), OpAMP sunucusu ve ajan durumunun ClickHouse şeması bu belgede tanımlanmaz: bkz.
`docs/agent/opamp-server-design.md`, "Ortak sözleşme" bölümü. Bu belge yalnız ajanın kendi davranışını anlatır.

## Özet

Repo, Windows sunucudan gelecek telemetriyi bugün alabiliyor ama göremiyor: OTLP alıcısı ve `host.name` işleme hazır,
fakat host envanteri ve host entity'si yalnız span ya da süreç/JVM metriği taşıyan host'ları tanıyor; Faz 1'in "yalnız
host metrikleri + event log" kurulumu bugünkü kodla Hosts sayfasında da entity katmanında da görünmez. Brifteki
`internal/agent/...` yerleşimi mevcut runbook yürütücüsüyle (`internal/agent`, `COREMETRY_MODE=agent`) çakışıyor.
`opampsupervisor` Windows servisi olarak yerel SCM desteğiyle koşabiliyor ama v0.167.0'da hâlâ alfa ve Collector
yükseltmesi (paketler) çalışma anında kapalı; bu yüzden kendi ince Go supervisor'ımız öneriliyor. Dynatrace geçişi için
kural "süreç başına tek sahip": .NET Framework'te CLR profiler tek yuvalı olduğundan OneAgent'lı süreçte OTel
enjeksiyonu yapılmaz, .NET (Core)'da profiler'sız startup-hook kipi tek istisna adayıdır ve operatör kararına bağlıdır.
Ajan aynı repoda ayrı Go modülü (`hostagent/`) olur; Windows derleme/test/imza işleri mevcut CI'a adıyla eklenir.

## Bugünkü durum (bulgular)

### B1. OTLP ingest (ajanın Collector'ı kurum Collector katmanı üzerinden buraya ulaşır)
- OTLP/HTTP `POST /v1/{traces,logs,metrics}` auth'suz ayrı dinleyici `internal/otlp/http.go:258-260`, `:284`;
  gRPC `internal/otlp/grpc.go:112`; portlar `docs/ENV.md:68-69`.
- Span `host.name` `internal/otlp/convert.go:82`; `deployment.environment.name` → eski `deployment.environment`
  geri düşüşü `convert.go:83-91`; metrikte `host_name` + yazar kimliği zinciri `convert.go:312-325`. `service.name`
  yoksa `"unknown"` (`convert.go:306`): hostmetrics serileri servis kırılımında "unknown" görünür.
- `service.namespace` ve `host.id` ingest/entity/chstore'da hiç okunmuyor (grep `service.namespace|"host.id"`
  `internal/otlp internal/chstore internal/entity`: 0 eşleşme); yalnız `res_keys/res_values`'ta kalır.
- Pyroscope ingest `POST /ingest` `internal/api/api.go:606` (Faz 6 bunu kullanmaz, bkz. `iis-profiling-plan.md`).

### B2. Host ve entity modeli
- Entity tipleri `internal/entity/identity.go:62-66` (`TypeHost` `:34`); **süreç tipi yok**.
- Host entity'si yalnız span'den doğar: namespace'siz `entity_seen_5m` satırı aday, ≥24 sa kesintisiz görülünce
  kalıcı (`internal/entity/hosts.go:12-58`); kimlik `host:<ad>` (`:107`); host→svc `runs` (`:175`).
- `/api/hosts` (`internal/api/hosts.go:15-38`) → `chstore.GetHosts` (`internal/chstore/hosts.go:97-129`) yalnız
  `jvm.*`, `process.runtime.*`, `process.cpu.utilization`, `process.memory.usage` metriklerine bakar
  (`internal/chstore/service_instances.go:30-32`). hostmetrics `system.*` yok → **yalnız host metriği gönderen
  Windows host'u /hosts'ta görünmez.**
- Host anahtarı ad tabanlı, küresel; Windows kısa adları alanlar arası çakışabilir (ölçülmedi).

### B3. Remote Cluster deseni (ajan ayarları UI'ı için emsal)
- `internal/thanos/client.go:46-114`: sunucu sahipli opak `ID` (`:47-50`), `TokenRef` `env:`/`file:` (`:81-84`,
  `internal/secretref/secretref.go:27-33`), düz token yankılanmaz (`:79`). UI `frontend/src/pages/settings/
  ClustersTab.tsx`; sekmeler tembel `frontend/src/pages/Settings.tsx:24-55`.

### B4. Auth, rota, CH (sunucu belgesine girdi)
- `cmk_` servis token'ı, rol admin/editor/viewer, kapsam kavramı yok (`internal/auth/api_tokens.go:13-18`,
  `internal/chstore/api_tokens.go:22`); auth atlama listesi `internal/auth/auth.go:272-292`.
- Rota deseni `internal/api/route_registry.go:30-36`; Go DDL küme modunda `Replicated` + `ON CLUSTER` olur
  (`docs/clickhouse-cluster.md:40-64`); Keeper öneki `COREMETRY_CH_REPLICA_PATH` (`docs/ENV.md:141`,
  `internal/chstore/reset.go:142-158`). Bu konuların kararı `opamp-server-design.md`'de.

### B5. Ad çakışması ve mevcut CI
- `internal/agent` = runbook yürütücüsü (`internal/agent/runner.go:21`); `COREMETRY_MODE=agent` (`main.go:148-149`).
- `.github/workflows/ci.yml`: `frontend-build`, `frontend-test`, `frontend`, `backend` (`:86-186`, `go test -race`
  yalnız eşzamanlılık paketleri `:185`), `lint` (`:188-217`, golangci-lint v2.12.2), `security` (`:227-381`:
  govulncheck v1.8.0 `./...` `:262-269`, Trivy `scan-type: fs`, `scan-ref: .` `:338-356`). Hepsi `ubuntu-latest`.
- `.github/workflows/codeql.yml:20-60`: Go `build-mode: manual`, kökte `go build ./...`.
- `.github/workflows/release.yml`: `tags: ['v*.*.*']` (`:4-5`), `gate` → `docker-build` → `docker` (ghcr.io).
- `.github/dependabot.yml` var. Windows runner, `GOOS=windows`, MSI ve kod imzalama hiçbir işte yok; Go `1.26.0`
  (`go.mod:3`).

### B6. Dış olgular
| Konu | Olgu | Kaynak |
|---|---|---|
| windowseventlog / iis / windowsperfcounters | beta, yalnız contrib | github.com/open-telemetry/opentelemetry-collector-contrib `receiver/<ad>/metadata.yaml` |
| hostmetrics | metrics beta; `process` scraper Windows'ta var | aynı repo `receiver/hostmetricsreceiver/README.md` |
| Collector servis logu | Windows servisi olarak koşarken `output_paths` dosya değilse log Event Log'a gider | github.com/open-telemetry/opentelemetry-collector/blob/main/otelcol/collector_windows.go (`start`) |
| Collector MSI | servisi kurar + Application Event Log kaynağı kaydeder; son sürüm v0.167.0 | opentelemetry.io/docs/collector/install/binary/windows/ ; api.github.com/repos/open-telemetry/opentelemetry-collector-releases/releases/latest |
| opampsupervisor kararlılığı | **v0.167.0'da `alpha`** | github.com/open-telemetry/opentelemetry-collector-contrib/blob/v0.167.0/cmd/opampsupervisor/metadata.yaml |
| opampsupervisor Windows servisi | **yerel SCM desteği var**: `main_windows.go` `svc.Run("", supervisor.NewSvcHandler())`, SCM'den başlatılmazsa etkileşimli koşar; `supervisor_windows_service_test.go` var. Kurulum aracı/MSI yok: yalnız `.exe` yayınlanır, servis `sc.exe create`/`New-Service` ile elle kaydedilir | aynı etiket `cmd/opampsupervisor/main_windows.go`, `supervisor/` dizini, `README.md` "Windows" |
| opampsupervisor yetenekleri | `AcceptsPackages`/`ReportsPackageStatuses` yapılandırmada kabul, **çalışma anında kapalı** (#47272); "Updates the Collector binary" açık (#33947); config kısıtlama açık (#24310); `ReportsHealth` çekinceli | aynı etiket `README.md` "Status", `specification/README.md` |
| opampextension | alfa | aynı etiket `extension/opampextension/metadata.yaml` |
| .NET auto-instr | v1.20.0; .NET Framework ≥ 4.6.2; x86 + x64; CI'da Windows Server 2022/2025 (2016/2019 yok) | github.com/open-telemetry/opentelemetry-dotnet-instrumentation docs/README.md "Compatibility" |
| .NET'te profiler'sız kip | .NET (Core)'da SDK **host startup hook** ile yüklenir, CLR profiler **isteğe bağlı**, yalnız bytecode enstrümantasyonları (ör. Logger, MongoDB) için gerekir; .NET Framework'te profiler zorunlu; "yalnız tek CLR profiler kullanılabilir" desteklenmeyen senaryo | aynı repo docs/design.md "Unsupported scenarios", "Injecting the OpenTelemetry .NET SDK" |
| Profiler değişkenleri | `COR_*` (Framework) / `CORECLR_*` (.NET); OTel CLSID `{918728DD-259F-4A6A-AC2B-B85E1B658318}`; bitliğe özgü `_32/_64` yollar | aynı repo docs/README.md, docs/config.md "## .NET CLR Profiler" |
| CLR profiler tek yuva | süreç başına tek profiler | learn.microsoft.com/en-us/dotnet/framework/unmanaged-api/profiling/setting-up-a-profiling-environment |
| IIS kaydı | `Register-OpenTelemetryForIIS` IIS'i varsayılan yeniden başlatır (`-NoReset`), W3SVC/WAS düzeyinde tüm havuzlar; havuz bazında kapatma yalnız .NET Framework; havuz `environmentVariables` IIS 10+; ASP.NET Core havuzu "No Managed Code" olmalı; havuzdaki ilk uygulamanın `OTEL_*`/adı tüm havuza geçer | aynı repo docs/iis-instrumentation.md |
| Windows servisi kaydı | `Register-OpenTelemetryForWindowsService` varsayılan restart (`-NoReset`); `HKLM\SYSTEM\CurrentControlSet\Services\<ad>\Environment` REG_MULTI_SZ | aynı repo docs/windows-service-instrumentation.md |
| Çevrimdışı kurulum | `Install-OpenTelemetryCore -LocalPath <zip>`; yayın doğrulaması `gh` ister → `-SkipReleaseVerification` + kendi hash/imza kontrolümüz | aynı repo docs/README.md |
| OneAgent + başka profiler | resmi Dynatrace beyanı bulunamadı; kullanıcı raporu: OneAgent başka üreticinin `COR_ENABLE_PROFILING`'ini ezer (doğrulanmadı, tek rapor) | community.dynatrace.com/t5/Open-Q-A/Once-more-the-COR-ENABLE-PROFILING-issue/m-p/292502 |
| OneAgent OTel modu | "OpenTelemetry (.NET) [Opt-In]" OneAgent özelliği süreçteki OTel span'lerini **Dynatrace'e** yakalar; Coremetry'ye gönderim modu değil | docs.dynatrace.com/latest/ingest/oneagent/oneagent-and-opentelemetry/configuration |
| OTel Java agent | v2.34.0 | api.github.com/repos/open-telemetry/opentelemetry-java-instrumentation/releases/latest |
| WiX | v7.0.1; kullanım Open Source Maintenance Fee şartına bağlı (gelir üreten kullanım) | github.com/wixtoolset/wix README |

## Seçenekler ve önerilen kararlar

**K1. Supervisor: kendi Go ajanımız (önerilen).** Doğrulanan iki ölçüt (B6): opampsupervisor Windows servisi olarak
yerel SCM ile koşabilir (sarmalayıcı gerekmez, servis kaydı bizim kurulumumuzda), kararlılığı v0.167.0'da alfa.
| | Kendi ajan (Collector alt süreç) | opampsupervisor + ince keşif/enjeksiyon ajanı |
|---|---|---|
| Collector yükseltme | biz yaparız | supervisor'da kapalı (#47272) → yine biz, ama supervisor'ın yönettiği ikiliyi dışarıdan değiştirerek |
| Keşif/enjeksiyon | aynı süreç, tek OpAMP kimliği | ikinci servis + ikinci kimlik ya da custom message (spec: Development) |
| Config kısıtlama | sunucu niyet gönderir, ajan beyaz listeli şablondan üretir | ham Collector YAML; kısıtlama açık iş (#24310) |
| Olgunluk | opamp-go istemcisi | supervisor alfa + extension alfa |
| Dağıtım | tek imzalı ikili | iki ikili + Collector |
Gerekçe: alfa bileşen, kapalı paket yeteneği ve iki hareketli parça banka değişiklik yönetiminde maliyetli; paket ve
config kısıtlaması zaten bizde olmak zorunda. Yeniden değerlendirme tetiği: supervisor beta + #47272 kapanması.

**K2. Collector alt süreç, Windows servisi değil.** v0.10.2707'den beri alt süreç ajanın kendi exe'sidir
(`coremetry-agent collector`); `collector.path` yazılıysa eskisi gibi o `otelcol-contrib`. stdout/stderr ajanın dönen loguna; `service.telemetry.logs`
dosyaya. Servis kipindeki Event Log yolu (B6) devreye girmez; upstream MSI kullanılmaz. Export hatası gürültüsü
`sending_queue` + `retry_on_failure` sınırı ve log örneklemesiyle bastırılır; `memory_limiter` zorunlu. Collector
çökerse üstel geri çekilmeli yeniden başlatma (ajanın kendi Collector'ı; uygulama değil).

**K3. Remote config'in ajan tarafı.** Ajan "Coremetry ajanı" sınıfındadır; niyet belgesinin biçimi, beyaz listesi,
hash'leri, `RemoteConfigStatus` ve geri dönüş kuralı `opamp-server-design.md` §S4 "Coremetry ajanı"ndadır, burada
tekrarlanmaz. Kurum Collector adresi, proxy ve CA yolu niyette değil yerel yapılandırmadadır. Ajan tarafı: niyeti
yerel beyaz listeli şablona uygular, Collector YAML'ını üretir, doğrular (`otelcol validate`), atomik değiştirir.
Hash aynıysa Collector yeniden başlatılmaz. Enjeksiyon değişiklikleri `bekleyen-restart` olarak raporlanır, hiçbir
uygulama süreci yeniden başlatılmaz.

**K4. Enjeksiyon: hiçbir çağrı restart yapmaz.** Windows servisi: `Environment` REG_MULTI_SZ'ye doğrudan yazım
(yalnız kendi `OTEL_*`/`COR*`/`CORECLR*`/`DOTNET_STARTUP_HOOKS`/`JAVA_TOOL_OPTIONS` anahtarlarımız; önceki değer
`state\backup\` altında saklanır; hariç tutma ya da kapatma bayt bayt geri yükler) ya da `Register-OpenTelemetryForWindowsService
-NoReset`. IIS: soru S2. Java: yalnız ilgili servisin `Environment`'ına `JAVA_TOOL_OPTIONS=-javaagent:<yol>`, mevcut
değerle birleştirilir; makine geneli yok. Aktiflik kanıtı: süreç yeniden doğmuş (başlama zamanı > yazım zamanı) ve
beklenen modül yüklü (`OpenTelemetry.AutoInstrumentation.Native.dll` ya da startup hook DLL'i; Java'da JVM komut
satırında `-javaagent`).

**K5. Dynatrace geçiş dönemi — süreç başına tek sahip.**
- *Ne olur:* CLR süreç başına tek profiler yükler (B6). Değişkenler tek yuvalıdır; süreç başlarken ortamda hangi
  `COR_PROFILER`/`CORECLR_PROFILER` CLSID'i varsa o yüklenir. OneAgent kendi CLSID'ini süreç başlarken yazar (kullanıcı
  raporu, resmi beyan yok — doğrulanmadı) → bizim registry değerimiz etkisiz kalır. Sonuç: .NET Framework'te OTel SDK
  hiç yüklenmez (telemetri sıfır, uygulama etkilenmez); .NET (Core)'da `DOTNET_STARTUP_HOOKS` yine yüklenir, kaynak
  enstrümantasyonlar (ASP.NET Core, HttpClient, gRPC) çalışır, bytecode enstrümantasyonları çalışmaz. Ters durum (OTel
  kazanırsa) OneAgent'ın derin izlemesi o süreçte kaybolur.
- *Kural:* her süreç için sahip `dynatrace` ya da `otel`; iki profiler aynı süreçte hedeflenmez.
- *Tespit (iki kademe):* (1) host düzeyi: OneAgent servisinin varlığı SCM'den okunur (yetkisiz); (2) süreç düzeyi:
  hedef sürecin **yüklü modüllerinde** bizimki dışında bir profiler DLL'i ve süreç ortamındaki etkin `COR_PROFILER`/
  `CORECLR_PROFILER` CLSID'i ≠ `{918728DD-…}`. Başka kullanıcının sürecinin modül/ortam okuması
  `PROCESS_QUERY_INFORMATION | PROCESS_VM_READ` ister → yönetici/LocalSystem (K8). Ad listesine (Dynatrace DLL adı)
  bağlı kalınmaz; CLSID farkı üreticiden bağımsız kanıttır, Dynatrace adı yalnız etikete yazılır.
- *Rapor:* durum `engelli` + neden `başka-profiler` (CLSID, modül adı). Enjeksiyon yazılmaz; yazılmışsa ve restart
  sonrası bizim profiler yüklenmediyse durum `hata: profiler-yüklenmedi` olur ve kayıt geri alınır.
- *Geçiş prosedürü:* (1) OneAgent tarafında o süreç grubu için .NET derin izleme kapatılır (Dynatrace yönetimi;
  menü adı doğrulanmadı); (2) Coremetry'de o süreç ya da grup için hariç tutma varsa kaldırılır — `auto` açıkken
  ajan bir sonraki keşifte süreci `engelli`'den çıkarıp enjeksiyonu yazar; (3) bakım penceresinde restart; (4) ajan
  `aktif` doğrular. Geri dönüş tersi sırada (önce hariç tutma, sonra OneAgent derin izleme).
- *Desteklenen çoklu profiler modu:* CLR'de yok; OneAgent'ın "OpenTelemetry (.NET)" özelliği span'leri Dynatrace'e
  taşır, Coremetry'ye değil. Tek aday istisna .NET (Core)'da profiler'sız startup-hook kipi: OneAgent profiler'ı
  yerinde kalır, OTel SDK hook ile gelir. Çift izleme `traceparent` başlığını iki tarafın da yazması demektir (trace
  zinciri bozulabilir, doğrulanmadı) → risk kabulü S1.

**K6. Keşif ve politika (ajan tarafı veri modeli; sözleşmedeki alan adları sunucu belgesinden).**
| Alan | Değer |
|---|---|
| `process_key` | `iis:<apppool>` · `svc:<servis adı>` · `proc:<exe yolu hash>` (PID anahtar değil) |
| runtime | `dotnet-framework` · `dotnet` · `java` · `other` + bitlik `x86`/`x64` |
| kanıt | yüklü modül (`clr.dll`/`coreclr.dll`/`jvm.dll`), havuz `managedRuntimeVersion`/`enable32BitAppOnWin64`, servis `ImagePath` |
| önerilen `service.name` | **KARAR (operatör, 2026-12-15): app pool ve Windows servis adları esas**, Dynatrace adları ya da uygulama kodu standardı değil. Sıra: override > havuz adı > servis adı > exe adı; küçük harf, boşluk→`-`; havuzda >1 uygulama varsa uyarı |
| durum | `izlenmiyor` · `bekleyen-restart` · `aktif` · `hata` (neden kodlu) · `engelli` (ör. `başka-profiler`) · `desteklenmiyor` |
| resource | `host.id`, `host.name`, `deployment.environment.name` (kurulum parametresi), `service.namespace` (politika); `service.name` yoksa sunucu adı (v0.10.2708) |
**KARAR (operatör, 2026-12-15): varsayılan `instrumentation: auto`** — OpenShift'teki `opentelemetry.enabled: true` deneyiminin karşılığı. Açıkken bulunan her IIS app pool'u ve .NET/Java servisi otomatik enstrümante edilir; başka CLR profiler'ı (OneAgent) olan süreç atlanır ve `engelli` görünür; süreç ya da grup bazında hariç tutma vardır. Etki sürecin bir sonraki başlayışında (havuz geri dönüşümü / servis restart'ı); ajan restart tetiklemez. Keşif 5 dk'da bir, yalnız fark raporlanır.
**IIS havuzları için değişti (operatör, 2026-12-25):** "varsayılan hepsi" kalktı. Havuzlar kurulumda adlarıyla sorulur, seçilmeyene hiçbir
şey yazılmaz; uzaktan `auto` seçimi genişletmez. Yeniden başlatma yalnız konsolda, operatör isterse. Bağlayıcı belge: `iis-tracing-plan.md`.

**K7. Paket uygulama (ajan tarafı).** Sunucunun sunduğu paket için: iç repodan indir (proxy + kurum CA; internete
çıkış yok), sha256 + Authenticode (jar için ayrık imza) doğrula, yan yana dizine aç (`packages\<ad>\<sürüm>`),
Collector'da geçiş + 2 dk sağlık kontrolü, başarısızsa önceki sürüm. `.NET` çekirdeği `Install-OpenTelemetryCore
-LocalPath <zip> -SkipReleaseVerification` (doğrulama bizde). Kullanımdaki `.NET`/Java sürümü değişirse yeni sürüm
ancak süreç restart'ında devreye girer → `bekleyen-restart`.

**K8. Yetki (hangi işlem admin ister).**
| İşlem | Yetki |
|---|---|
| MSI kurulum, servis kaydı, `Program Files` yazımı | yerel admin (kurulum anı) |
| hostmetrics, perf counter | `Performance Monitor Users` (process scraper'ın başka kullanıcı süreçleri için ek ayrıcalığı doğrulanmadı) |
| Application/System event log | `Event Log Readers`; Security kanalı ek ayrıcalık (doğrulanmadı) |
| Servis listesi, OneAgent servis varlığı | yetkisiz |
| Başka süreç modül/ortam okuma, `applicationHost.config` okuma/yazma, `Services\<ad>\Environment` yazma, `.NET` çekirdek kurulumu | admin/LocalSystem |
Hesap modeli S3.

**K9. Log.** `%ProgramData%\Coremetry\Agent\logs`, 10 MB × 5 dönüş; Event Log'a yalnız servis başla/dur ve ölümcül
hata (saatte ≤1 tekrar). Uygulama loguna hiç yazılmaz; veri içeriğine dokunulmaz (maskeleme Collector katmanında).

**K10. Repo yerleşimi: aynı repo, ayrı Go modülü `hostagent/` (önerilen).**
| | Aynı repo, ayrı modül | Aynı repo, aynı modül | Ayrı repo |
|---|---|---|---|
| Ad çakışması (B5) | yok (`hostagent/...`, ikili `coremetry-agent.exe`) | `internal/agent` yeniden adlandırılmalı | yok |
| govulncheck/Trivy/CodeQL | Trivy kendiliğinden kapsar (`scan-ref: .`); govulncheck ve CodeQL'e birer adım | otomatik, ama `GOOS=windows` dosyaları derlenmez | sıfırdan |
| Bağımlılık | Windows/opamp istemci bağımlılıkları sunucu modülünden ayrık | birleşik | ayrık |
| Sürüm | `hostagent/vX.Y.Z` etiketi, `release.yml`'nin `v*.*.*` desenine uymaz → ayrı iş akışı | sunucu `v0.10.X` hızına kilitli | bağımsız |
| Sözleşme değişikliği | sunucu + ajan tek PR | tek PR | iki repo, sürüm eşlemesi |
Gerekçe: tek PR'da sunucu+ajan, mevcut güvenlik taramaları korunur, banka değişiklik yönetimi için ayrı ve yavaş
sürüm temposu. Sürümler main'e çıkar; değişiklik kaydı `docs/agent/migration-log.md` (`docs/frontend/migration-log.md`
biçimi: sürüm, kapsam, ne değişti, ölçüm).

**K11. CI eklemeleri (mevcut dosyalara adıyla).**
| Dosya / iş | Değişiklik |
|---|---|
| `ci.yml` yeni iş `hostagent-windows` | `runs-on: windows-2022`, yol süzgeci `hostagent/**` (job içi `dorny/paths-filter` ya da `if`); `go vet`, `go build`, `go test -race ./...` (CGO gerekir. Karar: runner'daki gcc'ye güvenilmez — windows-2022'de Strawberry Perl'ün MinGW'si PATH'te önde ve uyumsuz olabiliyor, actions/runner-images#5459 — işte `msys2/setup-msys2` ile mingw-w64-x86_64-gcc kurulur, `CC` açıkça verilir), `golangci-lint` aynı sürüm v2.12.2 |
| `ci.yml` yeni iş `hostagent-integration` | `needs: hostagent-windows`, `windows-2022` + `windows-2025` matrisi; IIS, .NET servis ve Java servis fikstürü (aşağıda) |
| `ci.yml` `security` işi | ek adım: `cd hostagent && GOOS=windows govulncheck ./...`; Trivy değişmez (`scan-ref: .` modülü kapsar) |
| `codeql.yml` `analyze` | Karar: matrise ayrı bir Go girdisi, `runs-on: windows-2022`, `build-mode: manual`, adım `cd hostagent && go build ./...`. Gerekçe: Go çıkarıcısı `go build` gibi derleme kısıtlarını uygular; Linux'ta `GOOS=windows` çapraz derlemenin izlendiğine dair resmi bir kaynak bulunamadı, hedef platformda çıkarma bu soruyu ortadan kaldırır (docs.github.com/en/code-security/reference/code-scanning/codeql/build-options-for-compiled-languages) |
| `dependabot.yml` | `package-ecosystem: gomod`, `directory: /hostagent` |
| yeni `agent-release.yml` | `on: push: tags: ['hostagent/v*']`; derle → MSI (WiX, S5) → imza (S4) → GitHub release varlığı `coremetry-agent-<sürüm>-x64.msi` + `SHA256SUMS`; iç repoya yükleme kurum tarafında |
Entegrasyon fikstürü (runner'da, internet CI'da serbest; hedef sunucu kısıtı yalnız prod için):
`Install-WindowsFeature Web-Server,Web-Asp-Net45,Web-Mgmt-Tools` (Server SKU runner; süre ölçülmedi), ASP.NET Core
Hosting Bundle, iki havuz (.NET Framework 4.8 sitesi 32-bit havuz + ASP.NET Core "No Managed Code"); `sc.exe create`
ile .NET Worker servisi; `actions/setup-java` + Apache procrun (`prunsrv`) ile Java servisi; sahte OTLP alıcısı
(ajanın test ikilisi, dosyaya yazar). Senaryo: kur → keşif (`instrumentation: auto`) → enjeksiyon → `bekleyen-restart` doğrula →
test elle restart eder → span alıcıda → hariç tutma ve ayrıca `instrumentation: off` / `coremetry-agent disable` →
registry ve `applicationHost.config` bayt kıyası (K13). Sahte OneAgent: farklı CLSID'li
boş profiler değişkeni + `engelli` beklentisi.
Taslak:
```yaml
  hostagent-windows:
    runs-on: windows-2022
    defaults: { run: { working-directory: hostagent, shell: bash } }
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with: { go-version: '1.26', cache-dependency-path: hostagent/go.sum }
      - run: go vet ./... && go build ./...
      - run: go test -race -count=1 ./...
      - uses: golangci/golangci-lint-action@v9
        with: { version: v2.12.2, working-directory: hostagent }
  hostagent-integration:
    needs: hostagent-windows
    strategy: { matrix: { os: [windows-2022, windows-2025] } }
    runs-on: ${{ matrix.os }}
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with: { go-version: '1.26' }
      - uses: actions/setup-java@v5
        with: { distribution: temurin, java-version: '21' }
      - shell: pwsh
        run: ./hostagent/test/fixtures/provision.ps1   # IIS + havuzlar + .NET servis + procrun Java servis
      - shell: pwsh
        run: go test -tags=integration -count=1 ./hostagent/test/integration/...
```
İmza adımı (`agent-release.yml`, S4'e göre): Azure Key Vault ise `AzureSignTool sign -kvu <vault> -kvc <sertifika>
-tr <RFC3161 zaman damgası> -td sha256` (sırlar: Key Vault erişim kimliği, GitHub OIDC ile); kurum HSM'iyse iş
`runs-on: [self-hosted, windows, signing]` kurum içi runner'da `signtool sign /fd sha256 /tr <kurum TSA> /td sha256
/sha1 <parmak izi>`. İmzalanan: `coremetry-agent.exe`, MSI; Collector/.NET/Java paketleri üretici imzasıyla dağıtılır,
hash listesi bizim imzamızla.

**K12. Coremetry tarafı (OpAMP dışı).** Faz 1 için: `/hosts` kaynak listesine hostmetrics `system.cpu.utilization`,
`system.memory.usage`/`utilization` eklenir (`internal/chstore/service_instances.go:30-32` deseni, ayrı sabit) ve host
entity'si metrik kaynağından da doğar (B2 kapıları korunur). Süreç düzeyi: yeni `process-group` entity tipi
(`pg:<host>/<process_key>`, PID entity değil), ilişki host→pg→svc; host anahtarı mevcut modelle `host:<host.name>`
kalır, `host.id` label olarak taşınır (değişmez: ad eşleştirmesi değil entity ilişkisi). UI: Settings → Agents
(admin, çevrilmez; `DataTable`: host, ortam, ajan/Collector/.NET/Java sürümü, sağlık, son görülme, bekleyen restart);
host sayfasında "Ajan" bölümü + süreç tablosu (process_key, runtime, önerilen ad, durum rozeti, hariç tut anahtarı —
varsayılan `auto`; viewer salt okur; `bekleyen-restart` satırında "restart sizde" notu). Ayrıntılı ekran sunucu belgesiyle ortak tasarlanır.

**K13. Devre dışı bırakma ve kaldırma (operatör gereksinimi, 2026-12-15).** Sorun olursa operatör Windows ajanını
kapatabilmeli ya da kaldırabilmeli. Dört düzey:
1. *Uzaktan kapatma (Coremetry → OpAMP):* host, ortam ya da fleet kapsamlı niyet `instrumentation: off` → ajan
   yaptığı her enjeksiyonu bayt bayt geri alır (K4 yedeği) ve süreç başına sonucu bildirir; isteğe bağlı
   `agent: off` Collector'ı da durdurur (ajan bağlı kalır, geri açılabilir). Niyet biçimi sözleşme §S4 "Coremetry
   ajanı".
2. *Yerel, Coremetry erişilemezken de çalışır:* `coremetry-agent disable` enjeksiyonları geri alır, Collector'ı
   durdurur, servisi devre dışı (`start= disabled`) yapar; `coremetry-agent enable` tersini yapar. Düz
   `sc stop` / `sc config coremetry-agent start= disabled` da güvenli olmalı: ajan durunca enjeksiyonlar yerinde
   kalır, Collector da durduğu için yerel OTLP dışa aktarımı başarısız olur ve veri düşer; uygulama çalışmaya devam
   eder (OTel SDK dışa aktarım hatasında uygulamayı durdurmaz). Kalıcı temizlik için `disable` ya da `uninstall`.
3. *Kaldırma:* `coremetry-agent uninstall` ve MSI kaldırma servisi silmeden önce enjeksiyonları geri alır;
   geri alamadığı her kaydı (süreç, anahtar, neden) ekrana ve Event Log'a listeler.
4. *Etki zamanı:* profiler / startup hook / `JAVA_TOOL_OPTIONS` ortamı süreç başlarken okunur; geri alma çalışan bir
   .NET ya da Java sürecinde ancak o sürecin bir sonraki restart'ında etkili olur. Ajan uygulama süreçlerini hiçbir
   zaman kendisi yeniden başlatmaz; geri alınmış ama hâlâ eski ortamla koşan süreç `bekleyen-restart` görünür.

**Sertleştirme (operatör onayı 2026-12-16, v0.10.2638).** Servis varsayılan olarak LocalSystem koştuğu için ajanın
güvendiği her dosyayı yazabilen, LocalSystem olarak kod çalıştırabilir. Bu yüzden: (1) `install` çalışan exe'yi
kurulum klasörüne (aşağıdaki "Kurulum düzeni") kopyalar ve servisi o yolla kaydeder (servis kuruluysa dokunmaz, önce
`uninstall`); klasörün DACL'ı korumalı: Administrators + SYSTEM tam, Users okuma + çalıştırma, kalıtım yok. D:\ ve
E:\ kökleri çoğu zaman `C:\Program Files` kadar korunmadığı için bu adım her klasörde zorunludur. (2) Veri klasörü
(config'in klasörü), log klasörü ve state klasörü (başka yerdeyse) korumalı DACL alır: Administrators + SYSTEM tam,
başka kimse yok — Users okuyamaz da: config ağ geçidi/proxy/CA yolunu, log Collector hatalarını taşır, okuyan zaten admin;
Event Log'daki birkaç yaşam döngüsü kaydı herkese açık kalır. `-account` sanal hesapsa ona ek olarak Modify verilir
(mevcut icacls adımı, DACL'dan sonra). (3) `check` ve servis başlangıcı config dosyası, veri, log ve state
klasörleri, Collector exe'si ve klasörü admin olmayan bir kimliğe yazılabilirse UYARIR (ajan logu + Event Log uyarısı, id 120); başlatmayı
reddetmez (mevcut pilotlar kilitlenmesin). (4) `collector.sha256` (hex) verilirse ajan otelcol-contrib.exe'nin
sha256'sını her başlatmadan ve `validate`'ten önce doğrular; uyuşmazlıkta Collector'ı başlatmaz, Event Log hatası
(id 110) yazar ve geri çekilmeyle yeniden dener. Kalan risk: hash ile başlatma arasındaki pencere (dosyayı o anda
değiştirebilen zaten yazma hakkına sahiptir, (3) bunu uyarır); `uninstall` kurulum ve log klasörlerini silmez, yerlerini yazar.
Event Log kimlikleri 100 başladı, 101 durdu, 110 ölümcül hata, 120 izin uyarısı: kaynak EventCreate.exe mesaj
dosyasıyla kayıtlı ve o dosya yalnız 1..1000'i tanımlar; dışındaki kimlik metinsiz görünür (2026-12-16'ya kadar
1000/1001/1100/1200 idi, yalnız 1000 okunuyordu).
**Kurulum düzeni (operatör 2026-12-16).** Kurumun Windows sunucularında uygulamalar D:\, loglar E:\ üzerindedir.
`install` varsayılanları kurulum anında seçer: D: sabit yerel disk (`GetDriveType` = `DRIVE_FIXED`; CD-ROM, çıkarılabilir
ve ağ sürücüsü sayılmaz) ise ikili `D:\Coremetry\Agent`, yoksa `%ProgramFiles%\Coremetry\Agent`; E: sabit diskse loglar
`E:\Logs\Coremetry\Agent`, yoksa `<config klasörü>\logs`. `-dir` ve `-log-dir` (mutlak yerel yol) varsayılanı ezer.
Seçilen log klasörü config'e `log_dir` olarak yalnız config bir değer vermiyorsa yazılır; operatörün `log_dir`'i hiç
değiştirilmez, onunla çelişen `-log-dir` hata verir. Config klasörü (agent.yaml, state) `%ProgramData%\Coremetry\Agent`
olarak kalır.

Sürüm dosyası için derleme kaynağı kanıtı (`gh attestation verify coremetry-agent.exe --repo cosretr/coremetry`) ve
SBOM `release.yml` `agent-windows` işinde üretilir; Authenticode imzası S4'e bağlı.

### OpAMP sözleşmesinden beklenenler
Ajanın ihtiyacı; sahibi `opamp-server-design.md` (Coremetry ajanı sınıfı: §S3, §S4, §S7). Burada tekrarlanmaz;
çelişki olursa açık soru olur.
1. Süreç envanteri taşıyıcısı ve ajan restart kapsamı: sözleşme §S7'de açık (Bekleyen: 2a / Windows Faz 3). Ajan
   tarafı isteği: restart komutu ya hiç olmamalı ya da yalnız ajanın kendi Collector'ını kapsamalı.
2. Süreç durum kümesi: `izlenmiyor`/`bekleyen-restart`/`aktif`/`hata`/`engelli`/`desteklenmiyor` + neden kodları
   (`başka-profiler`, `profiler-yüklenmedi`, `havuz-clr`, `paket-doğrulama`) — §S7 taşıyıcısının içeriği.
3. İstenen durum (politika `auto`/`off`, hariç tutmalar, `service.name` geçersiz kılmaları) niyet belgesinde (§S4).
   Süreç başına sahip `otel`/`dynatrace` ajan tarafında tespit edilir (K5), niyette değil.
4. Host özellikleri: `host.id` (kaynak: MachineGuid önerisi; resourcedetection ile aynı kaynak olduğu doğrulanmadı),
   OneAgent varlığı, Windows sürümü, IIS sürümü.
5. Paket adları sözleşme §S6'dadır: `otelcol` (exe), `dotnet-autoinstrumentation` (zip), `java-agent` (jar),
   `coremetry-windows-agent` (msi). İkili ve servis adı `coremetry-agent` olarak kalır.

## Riskler
| Risk | Etki | Azaltma |
|---|---|---|
| IIS restart | `Register-OpenTelemetryForIIS` varsayılanı tüm IIS'i yeniden başlatır | asla restartlı çağrı yok (K4, S2) |
| Aynı havuzda çok uygulama | ad ve `OTEL_*` ilk uygulamadan | keşif uyarısı, havuz adı önerisi |
| OneAgent çakışması | .NET Framework'te OTel sıfır telemetri; ters durumda OneAgent kör | K5 kuralı, `engelli`, geçiş prosedürü |
| 32/64-bit | 32-bit havuz/servis `_32` yol ister | bitlik keşifte; iki yol da kurulur |
| Server 2016/2019 | .NET auto-instr CI'da yok; barındırılan runner yalnız 2022/2025 | kurum laboratuvarında elle kabul testi (Faz 3 çıkışı) |
| `JAVA_TOOL_OPTIONS` | mevcut değeri ezmek; JVM stderr notu | birleştirme + yedek |
| Collector yükü | prod sunucuda CPU/bellek | `memory_limiter`; Faz 1'de ölçüm |
| `go test -race` Windows'ta | CGO/gcc gerekir | `msys2/setup-msys2` ile kurulan gcc (yukarıdaki karar); kurulum kırılırsa `-race` Linux'ta saf paketlerde |

## Test stratejisi
Saf mantık (politika, ad türetme, config üretimi, REG_MULTI_SZ birleştirme/geri alma, CLSID karşılaştırma) Linux'ta
da `-race`; Windows'a özgü paketler `//go:build windows` ile `hostagent-windows` işinde; uçtan uca senaryo
`hostagent-integration` işinde (K11). Sunucu tarafı testleri sunucu belgesinde.

## Kapsam dışı
OpAMP sunucusu, sözleşme ve CH şeması (sunucu belgesi); Linux ajanı; kurum Collector katmanı (maskeleme, log
yönlendirme); otomatik restart; kernel driver / DLL injection; event log içerik ayrıştırma.

## Faz planı
Sıra: 1 → 2 → 3 → 4; 5 Faz 1'den sonra paralel başlayabilir; 6 en son. Her faz tek sürüm hedefler, büyürse dilimlenir.

| Faz | Kapsam | Giriş | Kabul kriterleri | Koruma | Risk |
|---|---|---|---|---|---|
| 1 | `hostagent/` modülü, Windows servisi, yerel config, dönen log, Collector alt süreç (hostmetrics, windowsperfcounters, windowseventlog Application/System, iis) → kurum Collector; proxy + CA. CI: `hostagent-windows` + `security`/`codeql`/`dependabot` eklemeleri. Sunucu: K12 `/hosts` + host entity | S6 | Test host'u /hosts'ta 5 dk içinde CPU/bellekle görünür; Collector öldürülünce ≤30 sn'de geri gelir; hedef erişilemezken 1 saatte Event Log'a ≤1 kayıt, uygulama loguna 0; ajan logu ≤50 MB; K13: servis durdurma ve `uninstall` Collector'ı da sonlandırır (Windows entegrasyon testi `integration_windows_test.go`); `disable`/`enable` alt komutları ve `start= disabled` sonrası davranış bu testte | `-race` testleri, `/hosts` sorgu testi, Windows CI | host ad çakışması |
| 2 | OpAMP istemcisi (sunucu belgesinin sözleşmesiyle), remote config uygulama/geri dönüş, sağlık bildirimi, Collector paket yükseltme; Settings → Agents | sunucu belgesi Faz 1 | Ajan 60 sn içinde listede; config değişikliği effective hash'te; bozuk config 2 dk içinde geri alınır ve "uygulanamadı" görünür; bozuk paket kurulmaz; K13 uzaktan kapatma (`instrumentation: off` / `agent: off`, host/ortam/fleet kapsamı) ajana 60 sn içinde ulaşır | sözleşme testi (opamp-go sahte sunucu) | sözleşme çelişkisi |
| 3 | Keşif, `process-group` entity, .NET enjeksiyonu (servis + IIS, S2), K5 tespiti; `hostagent-integration` | Faz 2 + S1, S2, S3 | `instrumentation: auto` (varsayılan) ile keşfedilen süreç → `bekleyen-restart`; elle restart → `aktif` + span; hariç tutma → bayt bayt eski hâl; K13 `disable` ve `instrumentation: off` tüm enjeksiyonları geri alır, entegrasyon testinde bayt bayt doğrulanır; farklı CLSID'li süreçte `engelli`, yazım yok; hiçbir adımda restart yok; 2016/2019 laboratuvar kabulü | geri alma testi, restart yapılmadığını doğrulayan sahte SCM testi | IIS, profiler |
| 4 | Java keşfi + `JAVA_TOOL_OPTIONS` servis bazında | Faz 3 | Mevcut değer korunur; makine geneli env değişmez; restart sonrası span | birleştirme saf testi | JVM farkları |
| 5 | MSI (sessiz: `ENDPOINT`, `ENVIRONMENT`, `TOKEN`/`TOKEN_FILE`, `PROXY`, `CA_FILE`), imza, yükseltme/geri alma, SCCM/Intune dönüş kodları; `agent-release.yml` | S4, S5 | `msiexec /qn` kur/yükselt/kaldır; MSI kaldırma servisi silmeden önce enjeksiyonları geri alır, geri alamadıklarını listeler (K13); `signtool verify /pa` geçer | MSI duman testi CI'da | imza altyapısı |
| 6 (ops.) | IIS havuzlarında CPU profili, varsayılan kapalı → pprof, HTTPS `POST /v1/agent/profiles` (:4320); plan: `iis-profiling-plan.md` | Faz 3/4 | CLR profiler yuvasını kullanmayan yol (ETW) tek CI koşusunda çalıştı; 32 bitte çağrı ağacı eksik. Dilim 1 kapıdır: yalnız yerel dosya, kabul sınırları geçilmeden gönderim ve arayüz başlamaz | plandaki emniyet sınırları | makine çapında örnekleme, ölçülmemiş yavaşlama, sahipsiz kalan ETW oturumu |

**Faz 1 durumu (2026-12-15).** S6 için (a) varsayıldı: upstream `otelcol-contrib`,
yolu yerel config'ten, ajanla gelmez.
- *Yapıldı — ajan* (`hostagent/`, ayrı modül): `coremetry-agent run|check|render|install|uninstall|version`;
  Windows servisi (`svc.Run`, SCM yeniden başlatma eylemleri 10/30/60 sn, gecikmeli otomatik başlatma);
  katı (bilinmeyen anahtar = hata) yerel YAML config, örnek `hostagent/agent.example.yaml`; Collector alt süreç,
  job object (KILL_ON_JOB_CLOSE, yetim Collector kalmaz), geri çekilme 1 sn → 30 sn, 5 dk sağlıklı koşu sıfırlar;
  sabit şablondan Collector config'i (hostmetrics + `system.cpu/memory.utilization` açık, windowsperfcounters 3
  sayaç, windowseventlog Application/System, iis yalnız W3SVC kayıtlıysa ya da `iis: on`, resourcedetection
  system + `host.id`, resource `deployment.environment.name`/`service.namespace`/isteğe bağlı `host.name`,
  memory_limiter, sınırlı kuyruk + retry; OTLP gRPC ya da HTTP → **kurum gateway Collector'ı**, CA dosyası,
  proxy `HTTPS_PROXY`/`NO_PROXY` ile); `validate` geçmezse önceki config korunur; dönen log `agent.log` +
  `otelcol.log` (her biri 5 MB × (1+4), toplam ≤ 50 MB); Event Log yalnız başla/dur/ölümcül, anahtar başına
  saatte ≤ 1. Saf mantık testli (macOS'ta koşar); Windows dosyaları yalnız çapraz derlendi + `GOOS=windows vet`.
- *Yapıldı — CI:* `ci.yml` `hostagent-changes` (dorny/paths-filter) + `hostagent-windows` (windows-2022, msys2
  gcc + açık `CC`, vet/build/`-race` test/golangci-lint, imzasız `.exe` artefaktı); `security` işine
  `GOOS=windows govulncheck`; `codeql.yml` windows-2022 hostagent girdisi; `dependabot.yml` `/hostagent`.
- *Yapıldı — sunucu (ayrı commit, K12'nin Faz 1 kısmı):* `/hosts` host düzeyi `system.cpu.utilization`
  (1 − ort. idle), `system.memory.usage` (used; toplam used+free+buffered+cached), `system.memory.utilization`
  okur; yalnız hostmetrics basan host listede ve çekmecede trendle görünür. Host entity'si metrik kolundan da doğar
  (`system.memory.usage`, 15 dk'da bir sınırlı okuma; terfi yine ≥ 24 sa, kanıt metric_points'ten); KSM node adı
  host olmaz. Anahtar `host:<host.name>` değişmedi.
- *Yapılmadı / sonraki faz:* `hostagent-integration` işi (fikstür Faz 3); MSI + imza (Faz 5; şimdilik
  `install` alt komutu); hesap modeli (operatör, 2026-12-16, S3 (b)): `install` varsayılanı LocalSystem (OneAgent'la aynı); sanal hesap seçilirse kurulum onu SID ile Performance Monitor Users + Event Log Readers gruplarına ekler, veri klasörüne Modify verir (`-account "NT SERVICE\coremetry-agent"` ile);
  Collector'a Windows'ta nazik durdurma yok (konsolsuz alt süreç; kuyruktaki veri servis durunca düşer);
  `host.id` label'ı ve `process-group` entity'si (Faz 3); kabul kriterleri gerçek Windows sunucuda ölçülmedi;
  K13 yerel kapatma `05fbbb2ef` ile kodda: `disable` (durdur + başlangıç Disabled), `enable`, `uninstall` önce
  durdurur; entegrasyon testi disable → başlatılamaz → enable → çalışırken uninstall adımlarını kapsıyor
  (enjeksiyon geri alma Faz 3).

**Faz 2 durumu, ajan tarafı (2026-12-25).** Kullanım: `windows-agent-uzaktan-yonetim.md`. v0.10.2698'in yalnız bildiren
istemcisi ile yönetilen ajan tek istemcide birleşti; 2698 kurulu host `agent.yaml`'a dokunulmadan yükseltilir ve aynı kimlikle
listede kalır.
- *Yapıldı:* isteğe bağlı `opamp` bloğu (yoksa Faz 1 davranışı aynen); opamp-go v0.25.0 istemcisi (`internal/opampclient`: §S1
  kimlik, §S2 açıklama, §S3 yetenekler, §S5 sağlık); niyet belgesi (`internal/intent`, §S4 ortak vaka tablosu ve hash altın
  değerleri); uygulama motoru (`internal/control`: birleştir, üret, `validate`, atomik değiştir, 2 dk içinde sağlıksızsa geri
  dön); uzaktan `agent: off` / `on`; son geçerli niyet bağlantısız da uygulanır.
- *Taşıma kendiliğinden seçilir* (`transport: auto`, operatör 2026-12-25: aradaki yük dengeleyici WebSocket'i geçirmeyebilir):
  üç başarısız denemede ya da 30 sn cevapsızlıkta aynı adreste 30 sn'lik HTTPS poll'a geçer. Ölçüt bağlantının açılması değil
  cevabın gelmesidir: yükseltmeyi kabul edip çerçeveleri yutan ya da hemen kapatan ara katman da yakalanır. HTTPS'te tüm durum
  30 sn'de bir, WebSocket'te 5 dk'da bir yeniden gönderilir; opamp-go bunu çoğunlukla iki isteğe böler, istekler ayrı pod'lara
  düşerse bir pod birkaç tur eski sağlığı tutabilir. WebSocket 1 dk sonra yeniden denenir, bekleme 30 dk'ya kadar katlanır.
- *Telemetri bu bağlantıya bağlı değildir:* Collector → gateway yolu ayrıdır; OpAMP hatası Collector'ı durdurmaz. Hata
  `agent.log`'a (neden başına 15 dk'da ≤ 1 satır), 10 dk'dan uzun kesinti Event Log'a (130, saatte ≤ 1) yazılır.
- *Token* dosyadan ya da ortam değişkeninden okunur, config'e yazılamaz; dosya her bağlanışta yeniden okunur (döndürme yeniden
  başlatma istemez), yönetici olmayanlar okuyabiliyorsa uyarı verilir, Collector'a miras kalmaz, yönlendirme izlenmez.
- *Kimlik* `state_dir/opamp-instance-uid` (UUIDv7), yanında MachineGuid ve makine adı. İkisinden biri değişmişse (klonlanan
  imaj, adı değiştirilen sunucu) ajan yeni kimlik üretir. Sunucu "bu kimlik kullanımda" derse verdiği yeni
  kimlik saklanır; ajan bu çalışmada zaten bağlanmışsa ilkinde almaz (2700 ve öncesi sunucuda çoğunlukla kendi yarı açık kalmış
  bağlantısıdır), ~40 sn sonra eski kimlikle döner ve ancak aynı cevap yine gelirse değiştirir.
- *Proxy:* `opamp.proxy` (+ `no_proxy`; `none` = doğrudan), yoksa makinenin `HTTPS_PROXY`/`NO_PROXY` değişkenleri; `gateway.proxy`
  kullanılmaz. http:// ve https:// proxy iki taşımada da.
- *Sağlık:* yeniden başlayan Collector 30 sn sağlıksız sayılır (çökme döngüsü sağlıklı/sağlıksız titremez).
- *Sınandı (macOS):* gerçek opamp-go sunucusuyla süreç içi sözleşme testleri ve sahte Collector'la uçtan uca akış.
  *Sınanmadı:* gerçek Windows ve gerçek Collector; `integration_windows_test.go` yalnız derlendi.
- *Kimin hatası:* Collector'ın ya da beyaz listenin reddettiği ayar o çalışmada bir daha denenmez, servis yeniden başlayınca bir
  kez denenir. Sunucudan (host) gelen neden (reddedilen Collector dosyası, kilitli dosya, dolu disk, zaman aşımı, Collector'ın
  önceden de çalışmaması) hüküm sayılmaz, 5 dk'da bir yeniden denenir. Eski dosya geri yazılamazsa 10 sn'de bir denenir.
- *Durum dosyası* `state_dir/remote.json` MachineGuid + makine adı taşır; başka makinede yok sayılır. Son iyi niyet ile son sonuç
  ayrı tutulur: yeniden başlayan ajan son iyi hash'i bildirir, sunucu yenisini yine sunar.
- *`opamp.remote_config: off`:* `AcceptsRemoteConfig` ve `ReportsRemoteConfig` ilan edilmez, saklanan niyet kullanılmaz.
- *Event Log:* 102 uygulandı / kapatıldı, 121 uygulanamadı.
- *Kabul ediliyor, bu sürümde etkisiz:* `exclude` ve `service_names` içindeki `proc:` girdileri. Reddedilmez, sağlıktaki
  `remote-config` bileşeninde bildirilir. `iis:` ve `svc:` girdileri ile `instrumentation: off` IIS havuzlarında (`iis-tracing-plan.md`)
  ve Java ile .NET Framework servislerinde (`windows-agent-java-izleme.md`, `windows-agent-net-servis-izleme.md`) uygulanır.
- *Bilinen sınır:* HTTPS poll'da duran ajan sunucuda en çok ~6,5 dk "bağlı" görünür (düz HTTP'de veda mesajı yok).
- *Yapılmadı:* K7 paket yükseltme, restart komutu, süreç envanteri (sunucu belgesi açık kararları S5, S7).

**Dayanıklılık düzeltmeleri (2026-12-27).** İncelemede çıkan üç açık (operatör: "Agent'ı düzelt").
- *Alıcılar (`internal/embedcol/receivers.go`):* upstream Collector tek alıcının `Start` hatasında tümden kapanır. Gömülü Collector'da
  `otlp`, `hostmetrics`, `iis` ve `windowsperfcounters` sarmalandı: hata o alıcıda kalır, 2 sn'den 1 dk'ya katlanan aralıkla yenisi
  kurulup denenir. Durum `delivery.json`'a yazılır, ajan onu `agent.log`, Event Log (120) ve sağlığa (`receivers` bileşeni; kök
  sağlıksız, ama veri hiç gitmiyorsa `delivery:` önce gelir) taşır. `windowseventlog` bilerek dışarıda: açılmayan kanalda Collector'ın
  kapanması uzak ayarın geri alınma işaretidir. Bir IIS sayacı bozuksa bütün `iis.*` eksik kalır (upstream hepsini tek seferde açar).
- *Servis:* `SERVICE_CONFIG_FAILURE_ACTIONS_FLAG` açık: hata koduyla kapanış da 10/30/60 sn, sonra 5 dk'da bir yeniden başlatılır.
  `install`, paketle yükseltme ve `enable` yazar.
- *Log:* yeniden adlandırma başarısız olursa aynı dosyaya yazılır, dakikada bir yeniden denenir, dosya iki katına çıkarsa boşaltılır
  (disk sınırı akış başına en çok bir `LogMaxBytes` artar). Collector çıktısını kopyalayan boru yazma hatasında kapanmaz.

## Operatör kararları
1. **S1 — OneAgent'lı .NET (Core) süreçte startup-hook kipi (risk kabulü).** (a) Hayır: OneAgent'lı her süreç
   `engelli`, OTel'e geçiş yalnız OneAgent derin izleme kapatılınca **(öneri)**; (b) evet, profiler'sız hook kipi
   laboratuvarda `traceparent` davranışı doğrulanırsa izinli (bytecode enstrümantasyonları kaybı kabul); (c) geçişi
   host bazında yap: host'ta OneAgent .NET izlemesi tümden kapanmadan hiçbir sürece opt-in yok. Bekleyen: Faz 3.
2. **S2 — IIS modeli (brifteki komuttan sapma onayı).** (a) `Register-OpenTelemetryForIIS` hiç çağrılmaz; yalnız
   opt-in havuzun `applicationHost.config` `environmentVariables`'ına yazılır — gerçek havuz bazında opt-in, Framework
   ve Core **(öneri)**; (b) `Register-OpenTelemetryForIIS -NoReset` + opt-in olmayan havuzlara
   `Disable-OpenTelemetryForIISAppPool` (Core havuzları açık kalır, varsayılan-kapalı ilkesine aykırı). Bekleyen: Faz 3.
3. **S3 — Ajan hesap modeli (güvenlik).** (a) Ajan sanal servis hesabı `NT SERVICE\coremetry-agent`; admin gerektiren
   işler (K8) yalnız yerel, imzalı politika dosyasını uygulayan ayrı LocalSystem yardımcı serviste **(öneri)**;
   (b) tek servis LocalSystem (basit, geniş yetki). **KARAR (operatör, 2026-12-16): (b) — OneAgent'la aynı hesap ve
   yetki: servis varsayılan LocalSystem.** Sanal hesap `-account "NT SERVICE\coremetry-agent"` ile seçilebilir kalır.
4. **S4 — Kod imzalama altyapısı (kurum bilgisi).** Sertifika nerede: (a) kurum HSM'i + kurum içi self-hosted Windows
   runner'da `signtool` **(öneri: anahtar kurumdan çıkmaz)**; (b) Azure Key Vault + `AzureSignTool` (GitHub OIDC);
   (c) CI imzasız üretir, kurum paketleme ekibi imzalar. Sertifikayı ve zaman damgası sunucusunu kim sağlar?
   Bekleyen: Faz 5.
5. **S5 — MSI aracı (bütçe).** (a) WiX v7, Open Source Maintenance Fee ödenir **(öneri: SCCM/Intune için en yaygın
   yol)**; (b) ücret ödenmez, başka MSI aracı değerlendirilir (Faz 5'te ek iş). Bekleyen: Faz 5.
6. **S6 — Collector dağıtımı (güvenlik yüzeyi ve sahiplik).** (a) Upstream `otelcol-contrib` ikilisi olduğu gibi,
   üretici imzası + bizim hash listemiz **(öneri Faz 1)**; (b) OCB ile yalnız gerekli bileşenlerden kurum yapısı
   (daha küçük yüzey; derleme, CVE takibi ve imza bizde). **Karar (operatör 2026-12-25): sunucuya ayrı Collector
   kurulmaz.** (b)'nin bir adım ötesi: bileşenler ajan exe'sine derlenir (`hostagent/internal/embedcol`).
7. **S7 — İç artefakt deposu ve erişim (kurum altyapısı).** Paketler (Collector, .NET zip, Java jar, MSI) nereden
   dağıtılır: (a) kurum ikili deposu (Artifactory/Nexus türü) HTTPS, ajan proxy + CA ile çeker **(öneri)**;
   (b) SCCM dağıtım noktası / dosya paylaşımı (OpAMP paket yükseltmesi yerine SCCM); (c) Coremetry API'si paketleri
   kendisi sunar. Windows sunucuların bu hedefe ağ izni var mı? Bekleyen: Faz 2.

**Uzlaştırma (operatör onayı, 2026-12-15):** paket adları sözleşme §S6'ya uyar (`dotnet-autoinstrumentation`,
`coremetry-windows-agent`); ajan sözleşmedeki "Coremetry ajanı" yönetilen sınıfındadır (niyet belgesi, kendi
geri dönüşü; `opamp-server-design.md` §S3, §S4, §S7). Ayrıca K13 devre dışı bırakma / kaldırma gereksinimi
(operatör, 2026-12-15).

## Doğrulanamayanlar
OneAgent'ın başka CLR profiler varken davranışı (yalnız kullanıcı raporu) ve OneAgent'ta süreç grubu bazında .NET
derin izlemeyi kapatma menüsünün adı; hook kipi + OneAgent'ta `traceparent` davranışı; `host.id` için Windows
resourcedetection kaynağı; process scraper ve Security event log ayrıcalıkları; Go 1.21+ en az Server 2016 şartı (go.dev/doc/go1.21
açılmadı); OTel .NET ile aynı süreçte CPU profili (Faz 6): ETW yolu tek CI koşusunda çalıştı, span kaybı ve gerçek uygulama ölçülmedi.
