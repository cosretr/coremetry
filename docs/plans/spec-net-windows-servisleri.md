# Windows servisi olarak çalışan .NET uygulamalarını izleme (IIS dışı)

Durum: dilim 1 ve 2 (.NET Framework) yazıldı, Windows'ta henüz denenmedi (CI işi `hostagent-windows-net`). Dilim 3 (.NET 10+) yapılmadı.
**Dilim 0 (ölçüm) ayrı yapılmadı;** Framework için bir bölümü aynı CI işine taşındı: GAC'sız WCF, HTTP ve SQL, 64 ve 32 bit, yeniden başlatmadan
sonraki ilk cevabın süresi, ilk açılışta çöken servis (kurtarma ayarı varken). Karar 4 (GAC) o iş geçene kadar varsayımdır. Testi olmayanlar: GAC'lı
kurulumla karşılaştırma, alt süreç, `Timer` servisi, kuyruk tüketicisi, SCM'ye geç cevap veren servis, kurtarma ayarı olmayan servis ve bütün .NET
(Core) maddeleri (eksik kanca dosyası dahil). §7 tablosu bu yüzden sayıyla dolmadı.
Aşağısı 2026-12-29 önerisidir, taban v1.0.9.
Kısaltmalar: `H/` = `hostagent/internal/`, `C/` = `hostagent/cmd/coremetry-agent/`. "Framework" = .NET Framework, ".NET" = .NET (Core).

## 1. Özet

Ajan bugün IIS havuzlarındaki Framework uygulamalarını ve Java servislerini izliyor; IIS dışındaki .NET servisleri belgede "bu sürümde yok"
(`docs/agent/windows-agent-java-izleme.md:13`). Gereken iki parça ayrı ayrı hazır:

- **Servise yazma, geri alma, güvenlik ağı:** `H/svctrace` (bugün yalnız Java).
- **.NET izleme paketi (1.21.0) ve Framework kuralları:** `H/dotnetauto` ve `H/tracing` (bugün yalnız IIS).

**Öneri:** `svctrace` motoru .NET'i de tanısın. Operatör servisi adıyla `agent.yaml`'a yazar; ajan yalnız o servisin
`Services\<ad>\Environment` değerine kendi değişkenlerini ekler, servisi yeniden başlatmaz, ilk açılışta hata olursa ekini siler. Önce
Framework, sonra .NET. Collector, MSI, kendini güncelleme yok; paket ve tek komut kurulum aynı kalır.

**Sürüm sınırı:** gömülü 1.21.0 paketi **yalnız .NET 10 ve üstünü** (Framework'te 4.6.2+) izler; .NET 6, 8, 9'dan trace gelmez [6][7] (karar 9).

**Ne görünür?** İstek sayısı, hata oranı ve süre `server` ve `consumer` span'lerinden sayılır (`internal/chstore/store.go:2099`). Sonuç
servisin kullandığı kitaplığa bağlıdır [5][8]:

| Servisin işi | Görünen |
|---|---|
| WCF sunucusu (Framework), ASP.NET Core, CoreWCF (.NET) | Gelen istek; ölçümler dolar |
| RabbitMQ.Client 5.0+ | 5 ve 6: mesaj başına `consumer` span'i, ölçümler dolabilir. 7+: izlenir, span türü doğrulanmadı |
| Confluent.Kafka 1.4+ (3.0'dan küçük) | Mesaj başına `consumer` span'i, ama yalnız **alımı** ölçer: süre işleme süresi değildir, işlemedeki SQL ve HTTP adımları ona bağlanmaz |
| NServiceBus 8 ve 9, MassTransit 8+ (yalnız .NET) | İzleme var; span türü doğrulanmadı |
| Quartz 3.4+ (4.x yalnız .NET 10+) | İş başına span, türü `internal`: trace görünür, ölçümler boş kalır |
| MSMQ, IBM MQ, `Timer` döngüsü, dosya izleyici | Listede yok: yalnız giden HTTP ve SQL gibi adımlar, her biri ayrı trace olabilir |

## 2. Bugünkü durum

| Konu | Bugün | Kanıt |
|---|---|---|
| Servis seçimi | `service_tracing.services`, ad ad; "hepsi" yok; Coremetry yalnız daraltır ya da adlandırır | `H/config/service_tracing.go:12-19` |
| Yazılan yer | Yalnız servisin `Environment` değeri; başlatma, durdurma, yeniden başlatma çağrısı yok | `H/svctrace/engine.go:1-9`, `:36-37` |
| Yazma güvencesi | Eski değer hâlâ aynıysa yazar, yazdığını okuyup denetler | `H/svctrace/system_windows.go:226-262` |
| Geri alma | Bayt bayt; değer değiştiyse yalnız bizim ekimiz çıkar | `H/svctrace/env.go:160-194` |
| İlk açılışta hata | Tek servis hatası yeter; 10 dk sorunsuz çalışınca sınır 10 dk'da 3 hata | `H/svctrace/facts.go:139-174` |
| İzlenen hatalar | SCM 7000, 7009, 7022, 7023, 7024, 7031, 7034 | `H/svctrace/facts.go:77-87` |
| Tanıma | Çalışan süreç ve alt süreçlerinde `jvm.dll`; .NET aranmaz | `H/svctrace/system_windows.go:364-424` |
| Java'ya bağlı yerler | `Change.Option`, `add`, `remove`, `holds`, `adopt`, `proven`, `evidence`, sunucu değişkenleri (`JAVA_TOOL_OPTIONS`, `OTEL_*`) | `H/svctrace/env.go:106-151`, `state.go:177-212`, `facts.go:187-227`, `system_windows.go:78-81` |
| .NET paketi | 1.21.0, sha256 sabit, exe'ye gömülü; `<kurulum>\dotnet\1.21.0` | `H/dotnetauto/dotnetauto.go:30-36`, `:78-87` |
| Paketin kurulumu | `Ensure` Framework 4.6.2+ ister ve GAC'a yazar; yalnız .NET olan sunucu için ayrı yol yok | `H/dotnetauto/dotnetauto.go:95-123`, `:131-143` |
| IIS değişkenleri | `COR_*`, `OTEL_DOTNET_AUTO_HOME`, `OTEL_*`; .NET için `CORECLR_*` ve `DOTNET_STARTUP_HOOKS` yok | `H/tracing/names.go:98-112` |
| Uygulama denetimi | Yalnız `web.config` ve `bin` klasörü | `H/tracing/precheck.go:49-99` |
| Başka izleme aracı | OneAgent, Datadog, New Relic, AppDynamics, Instana, Elastic modül adından | `H/tracing/facts.go:154-161` |
| "No Managed Code" (.NET) havuzu | İzlenmez | `H/tracing/plan.go:179-184` |
| CI | IIS ve Java için gerçek servisli ayrı işler; .NET servisi için iş yok | `.github/workflows/ci.yml:419`, `:501` |

Üst tasarım servisler için aynı yolu seçmişti: doğrudan `Environment` yazımı, yeniden başlatma yok, kanıt süreçteki modül
(`docs/agent/windows-agent-design.md:115-121`). 15 Aralık'taki "varsayılan auto, bulunan her .NET servisi" kararı (`:156`) IIS için 25 Aralık'ta
kalktı (`:157-158`); Java servisleri de ad ad seçiliyor (`docs/DECISIONS.md`, "2026-12-28 — Windows ajanı: Java servisleri").

**Kaynak kontrolü (OpenTelemetry .NET, v1.21.0 etiketi):**
- Framework en az 4.6.2. Üretici CI'ı Windows Server 2022 ve 2025 [1].
- **.NET en az 10.0:** .NET 8 ve 9 desteği v1.20.0'da kaldırıldı [6]. Açılış kancası 10.0 altında "is not supported" yazıp başlatmadan çıkar; bu
  kural zorunludur, `OTEL_DOTNET_AUTO_RULE_ENGINE_ENABLED=false` atlatmaz [7]. .NET 8 ve 9'u kabul eden son sürüm 1.19.1'dir (kuralı 8.0 ister).
- Framework'te profiler zorunlu; .NET'te SDK açılış kancasıyla (`DOTNET_STARTUP_HOOKS`) gelir, profiler yalnız bayt kodu izlemeleri içindir [2].
- Self-contained uygulama yalnız NuGet paketiyle desteklenir [1]; AOT desteklenmez [2]; trimmed uygulamada kanca varsayılan kapalıdır [3].
- Kanca dosyası yoksa .NET uygulaması açılışta `FileNotFoundException` verir [3]: **paket klasörü, değişkeni yazılı servis varken silinemez.**
- Üreticinin servis komutu da aynı `Environment` değerini yazar, ama servisi varsayılan olarak yeniden başlatır [4].

## 3. Seçenekler ve öneri

### 3.1 Değişkenler nereye yazılsın?

| Seçenek | Artı | Eksi | Sonuç |
|---|---|---|---|
| A. Servisin kendi `Environment` değeri | Yalnız o servis; motor hazır ve Java ile CI'da sınanıyor; bayt bayt geri alma | Yeniden başlatma bekler; alt süreçlere de geçer | **Öneri** |
| B. Üreticinin PowerShell komutu | Resmi yol | Varsayılan yeniden başlatır; eski OTel ve profiler kayıtlarını temizler, bizim defterimizi bilmez | Hayır |
| C. Makine geneli değişken | Tek yazım | Sunucudaki bütün .NET süreçleri etkilenir | Hayır |
| D. `.exe.config` ya da `runtimeconfig.json` | Servise özel | Uygulama dosyasını değiştirir, dağıtım üstüne yazar; profiler'ı açmaz | Hayır |

### 3.2 Yazılacak değişkenler

| Grup | Değişkenler |
|---|---|
| Framework | `COR_ENABLE_PROFILING=1`, `COR_PROFILER`, `COR_PROFILER_PATH_32`, `COR_PROFILER_PATH_64` (IIS ile aynı) |
| .NET | `CORECLR_ENABLE_PROFILING=1`, `CORECLR_PROFILER`, `CORECLR_PROFILER_PATH_32`, `CORECLR_PROFILER_PATH_64`, `DOTNET_STARTUP_HOOKS` [1] |
| Ortak | `OTEL_DOTNET_AUTO_HOME`, `OTEL_DOTNET_AUTO_EXCLUDE_PROCESSES=powershell.exe,pwsh.exe` (§3.4), `OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT` (yerel alıcı), `OTEL_EXPORTER_OTLP_PROTOCOL`, `OTEL_LOGS_EXPORTER=none`, `OTEL_RESOURCE_ATTRIBUTES=windows.service.name=…` |
| Framework, SQL metni | `OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED=true` (karar 5) |

- Yalnız süreçte görülen türün grubu yazılır, ikisi birden değil: bir servisin alt süreci öteki türden olabilir.
- Serviste ya da sunucuda zaten olan `OTEL_*` operatöründür ve kalır; bugünkü kural (`H/svctrace/plan.go:264-293`).
- Serviste ya da sunucu genelinde `COR_*`, `CORECLR_*` ya da `DOTNET_STARTUP_HOOKS` zaten varsa **yazılmaz**, nedeni listede görünür. Başkasının
  kancasına ekleme ilk sürümde yok. Bunun için sunucu değişkeni okuması genişler (`H/svctrace/system_windows.go:78-81`).
- `DOTNET_EnableDiagnostics=0` varsa profiler yüklenmez [1]: .NET servisi "izlenemez" görünür.

### 3.3 Hangi servisler seçilebilir?

Seçim yalnız operatörün; `agent.yaml` biçimi değişmez. `services` komutu artık çalışan .NET servislerini de, türü ve sürümüyle listeler.
Windows'un ve başka üreticilerin .NET servisleri de görünür; hiçbiri kendiliğinden seçilmez.

| Süreçte görülen | Karar |
|---|---|
| `clr.dll`, sunucuda Framework 4.6.2+ | İzlenir (dilim 2) |
| `coreclr.dll`, `dotnet\shared\Microsoft.NETCore.App\<sürüm>` altından, sürüm 10.0+ | İzlenir (dilim 3) |
| Aynı yol, sürüm 10.0'dan küçük (.NET 6, 8, 9 …) | **İzlenemez**; değişken yazılmaz, neden ve sürüm listede görünür (karar 9) |
| `coreclr.dll`, uygulamanın kendi klasöründen (self-contained) | İzlenemez: üretici yalnız NuGet yolunu destekliyor |
| `mscorwks.dll` (CLR v2) ya da tanınan modül yok (AOT, tek dosyalı) | İzlenemez |
| Başka izleme aracı, kendi OpenTelemetry'si | İzlenemez; süreç başına tek profiler |
| Paylaşılan süreç, çalışmayan servis, ajanın kendisi | İzlenemez; bugünkü kural (`H/svctrace/plan.go:188-200`) |
| Java ve .NET aynı serviste | İzlenemez; hangisinin istendiği belirsiz |

Framework için dosya denetimi IIS'tekiyle aynı kurallara dayanır (`H/tracing/precheck.go:200-227`), ama `<uygulama>.exe.config` ve exe'nin klasörü
okunur. .NET'te kitaplık çakışması `deps.json` üzerinden ayrıca ölçülmelidir; IIS sonuçları .NET'e taşınamaz.

### 3.4 Yeniden başlatmanın etkisi

- Ajan servisi yeniden başlatmaz; ayar servisin sonraki açılışında geçerli olur, o zamana kadar `bekleyen-restart` yazar.
- **Açılış uzar.** IIS ölçümünde ilk istek 64 bitte +4,0 sn, 32 bitte +2,5 sn oldu (`docs/agent/iis-tracing-plan.md:308`). Servis açılışta SCM'ye
  zamanında cevap vermezse 7009 ya da 7000 yazılır ve servis açılmaz. Güvenlik ağı eki siler (`H/svctrace/facts.go:158-161`), ama servis kurtarma
  ayarı yoksa **duruk kalır**. Bu yüzden ilk deneme bakım saatinde yapılmalı; ölçüm dilim 0'dadır.
- Alt süreçler değişkenleri devralır: servis `powershell.exe` ya da başka bir .NET programı başlatırsa o da aynı adla izlenebilir.
  `OTEL_DOTNET_AUTO_EXCLUDE_PROCESSES` listesindeki exe adlarını hem profiler [5] hem açılış kancası [7] atlar. *Öneri:* ajan listeye
  `powershell.exe,pwsh.exe` yazsın; başka alt programı operatör ekler, kendi değeri varsa o kalır. Servisin kendi exe adı listeye girmemeli:
  `dotnet Uygulama.dll` ile açılan serviste bu ad `dotnet.exe`'dir [5], yani öyle bir serviste `dotnet.exe` yazılırsa servis de izlenmez.

### 3.5 Çalıştığının kanıtı ve geri alma

- **Aktif** = süreç yazıdan sonra başlamış, ortamında bizim değerimiz var ve `OpenTelemetry.AutoInstrumentation.Native.dll` bizim klasörden
  yüklü. .NET'te modül tek başına yetmez: kanca kuralı reddederse trace gelmez; sürüm yazmadan önce denetlenir. Süreç ortamını okuma bugün var (`H/svctrace/system_windows.go:460-468`).
- Java'daki "süreç 3 dakika içinde ayakta mı" denetimi (`H/svctrace/facts.go:162-165`) .NET için de uygulanır.
- **Geri alma yolları aynı:** listeden çıkarmak, `disable`, `uninstall`, Coremetry'de `exclude: svc:<ad>` ya da `instrumentation: off`
  (`H/intent/intent.go:97-98`). Etkisi yine servisin sonraki açılışındadır.
- **Durum dosyası:** `service-tracing.json` kayıtları Java biçimindedir (`H/svctrace/state.go:36-52`). Yeni tür alanı eklenir; alanı olmayan kayıt
  Java sayılır. Eski ajana dönmeden önce `disable` gerekir, yoksa eski ajan .NET kaydını tanımaz.
- **Paket ve GAC yerinde kalır** (bugünkü kural, `docs/agent/iis-tracing-plan.md:36-38`). Belge, klasörü silmeden önce izlenen servisleri yeniden
  başlatmayı açıkça söyler.

### 3.6 Güvenlik

- Paket, servisin hesabıyla (LocalSystem olabilir) çalışır: klasörü yalnız yönetici yazar, kullanıcı okur (`H/hardening/hardening.go:56-64`); bu
  her yazımdan önce denetlenir (`H/dotnetauto/dotnetauto.go:105-107`).
- `Environment` değerine sır yazılmaz: adres yerel alıcıdır, belirteç yoktur. Servisin var olan değişkenleri sır taşıyabilir; geri alma dosyası
  yalnız yönetici ve SYSTEM'e açıktır (`H/svctrace/state.go:20-22`), değerler günlüğe ve ekrana yazılmaz.
- **GAC sunucudaki bütün Framework uygulamalarını ilgilendirir.** Uygulama bozan 8 kitaplık zaten dışarıda (`H/dotnetauto/dotnetauto.go:147-156`).
  Servisler GAC'sız çalışıyorsa hiç yazmamak daha güvenlidir; dilim 0 ölçer.
- Uzaktan izleme açılamaz, yalnız kapatılır. Prod yayınındaki ikinci admin onayı olduğu gibi kalır.
- SQL sorgu metni açılırsa aynı süreçteki .NET olay dinleyicileri tam metni görür (`docs/agent/iis-tracing-plan.md:264-265`).

## 4. Kapsam dışı

- "No Managed Code" IIS havuzları (ASP.NET Core): havuz yazımı ayrı motor, ayrı iş.
- Servis olmayan süreçler (zamanlanmış görev, elle başlatılan), paylaşılan süreçli (`svchost`) servisler, self-contained ve AOT uygulamalar, .NET 10'dan eski .NET (karar 9).
- OneAgent ile aynı süreçte çalışma; .NET'te profiler'sız kip (`docs/agent/windows-agent-design.md:142-145`).
- .NET servislerinde CPU profili, uygulama logu toplama, uygulama başına yeni arayüz sayfası; sunucuya Collector kurma, MSI, kendini güncelleme, Windows Java izlemesini genişletme.

## 5. Dilim planı

| # | İş | Çıkış ölçütü |
|---|---|---|
| 0 | **Ölçüm** (ürün kodu yok): GitHub Windows makinesinde elle yazılmış değişkenlerle Framework ve .NET servisi. GAC'lı ve GAC'sız, 32 ve 64 bit, açılış süresi, alt süreç, eksik kanca dosyası, istek almayan servis (`Timer`) ve kuyruk tüketicisi (RabbitMQ ya da Kafka) ne gösteriyor | §7'deki tablo sayıyla dolar; karar 3 ve 4 kesinleşir |
| 1 | `svctrace` türden bağımsız: Java kuralları bir uygulamaya, ortak yazma ve geri alma motora. Davranış değişmez | Java birim testleri ve `hostagent-windows-java` değişmeden geçer |
| 2 | Framework servisleri: tanıma, dosya denetimi, yazma, liste, `check`, belge | Yeni CI işi: elle yeniden başlatma, sonra trace; `disable` sonrası bayt bayt eski hâl |
| 3 | .NET servisleri: `CORECLR_*` ve kanca, sürüm ve self-contained tanıma, GAC'sız paket açma | Aynı kabul, .NET 10 ve 11 ile; .NET 8 servisi "izlenemez" görünür ve değeri değişmez |
| 4 | Kurulum belgesi, sorun giderme tablosu, `docs/DECISIONS.md` kaydı | Operatör bir test sunucusunda dener |

Dilim 1 ayrı yayınlanır: Java bozulursa tek başına geri alınır. Dilim 2 ve 3'te hiçbir servis kendiliğinden seçilmez.

## 6. Operatör kararları

1. **Java kodu:** 26 Aralık'ta "Windows Java izleme yapılmayacak" denmişti; Java servisleri yine de 28 Aralık'ta kaydedildi ve v0.10.2736'dan beri
   üründe. .NET aynı motoru kullanacak. *Öneri:* Java olduğu gibi kalsın, genişletilmesin. Kaldırılacaksa dilim 1'den önce söylenmeli.
2. **Seçim:** ad ad mı, "hepsi" de olsun mu? *Öneri:* ad ad (Java ile aynı). Tek yeniden başlatmada birçok servisi birden riske atmaz.
3. **Sıra:** önce Framework mü, .NET mi? *Öneri:* Framework; IIS'teki ölçümler ve kurallar hazır. Sıra yalnız
   **.NET 10 ve üstü** servis çoksa döner; .NET 6, 8 ve 9 servisleri dilim 3 ile de izlenmez. Önce sunuculardaki sürümler sayılmalı.
4. **GAC:** servis izlemesi için de yazılsın mı? *Öneri:* dilim 0'da GAC'sız çalışıyorsa yazılmasın.
5. **SQL sorgu metni** servislerde de açık mı gelsin? *Öneri:* evet, IIS ile aynı. Kapatma değişkeni belgede yazar.
6. **Kurulum sorusu:** `install` havuzlar gibi servisleri de sorsun mu? *Öneri:* hayır; liste uzun ve çoğu başka üreticinin. `services` komutu yeter.
7. **Listede zaten yazılı .NET servisi:** bugün `java-değil` görünür (`H/svctrace/plan.go:198-199`), yükseltmeden sonra kendiliğinden izlemeye aday olur.
   *Öneri:* kabul; operatör adını kendisi yazmıştır. Sürüm notunda belirtilir.
8. **İstek almayan servisler:** §1'deki tabloda desteklenen kuyruk kitaplıkları ek iş istemez. Desteklenmeyenlerde (MSMQ, IBM MQ, `Timer`) yalnız
   giden adımlar yeterli mi? *Öneri:* ilk sürümde evet. Uygulamaya ek adım koymak ayrı karardır.
9. **.NET 8 ve 9 servisleri:** eski paket (1.19.1) ikinci paket olarak taşınsın mı? *Öneri:* hayır; bu .NET sürümlerinin ve paketin desteği bitti,
   ajan büyür, iki paket ayrı sınanır. Bu servisler çoksa karar yeniden açılır. .NET 6 bu paketle de izlenmez.

## 7. GitHub Windows makinesinde test

| Test edilebilir (`windows-2022`) | Test edilemez, elle denenir |
|---|---|
| `sc.exe create` ile gerçek Framework servisi (`csc.exe` makinede; IIS testleri kullanıyor, `C/integration_iis_apps_windows_test.go:55`) | Gerçek, büyük kurum uygulaması |
| Gerçek .NET servisi (`actions/setup-dotnet` ile, 10 ve 11; reddedilen örnek olarak 8) | OneAgent'lı sunucu (lisans); yalnız sahte modül adıyla denenir |
| Yazma, elle yeniden başlatma, sahte OTLP alıcısında doğru `service.name` | Windows Server 2016 ve 2019 (barındırılan makine yok, `docs/agent/windows-agent-design.md:317`) |
| İlk açılışta çöken ve SCM'ye geç cevap veren servis; kurtarma ayarı varken ve yokken | Yüklü sunucuda açılışın 30 saniyeyi aşması |
| `disable`, `uninstall`, başkasının değişikliği: kayıt defteri bayt bayt | Etki alanı hesabı (gMSA) ile çalışan servis |
| 32 bit servis, self-contained, kendi OpenTelemetry'si, farklı `COR_PROFILER`: engellenir ve neden yazılır | Kurumun güvenlik yazılımının profiler'a tepkisi |
| Eksik kanca dosyası, alt süreç, kuyruk tüketicisi, GAC'sız çalışma (dilim 0) | Windows Server 2025 (operatör kararıyla CI'da yok, `ci.yml:416`) |

Yeni iş `hostagent-windows-java` düzenini izler (`ci.yml:501-557`): yalnız `hostagent/**` değişince. Sahte SCM'li testler Linux'ta da koşar (`H/svctrace/fake_test.go`).

## Kaynaklar

[1]-[2] ve [4]-[8]: github.com/open-telemetry/opentelemetry-dotnet-instrumentation, v1.21.0 etiketi. [1] `docs/README.md` · [2] `docs/design.md` ·
[4] `docs/windows-service-instrumentation.md` · [5] `docs/config.md` · [6] `CHANGELOG.md` (v1.20.0, "Removed") ·
[7] `src/OpenTelemetry.AutoInstrumentation.StartupHook/RulesEngine/`: `RuleEngine.cs`, `MinSupportedFrameworkRule.cs`, `ApplicationInExcludeListRule.cs` ·
[8] `src/OpenTelemetry.AutoInstrumentation/Instrumentations/`: `Kafka/KafkaInstrumentation.cs`, `RabbitMqLegacy/RabbitMqInstrumentation.cs`; Quartz için
opentelemetry-dotnet-contrib, main dalı, `QuartzDiagnosticListener.cs` · [3] github.com/dotnet/runtime/blob/main/docs/design/features/host-startup-hook.md
