# CoSRE: uygulama çerçevesi olmayan yığında kod kök nedeni ve depo çözümü (Faz 0 audit)

Tarih 2026-12-23 · Durum: karar bekliyor · Yalnız belge, ürün koduna dokunulmadı · Taban `main` @ v0.10.2677.
Yöntem: kod okuması (file:line). Prod sayaçları, canlı Azure DevOps yanıtı ve tarayıcı görülmedi; bunlar
metinde "ölçülmedi" / "doğrulanmalı" diye geçer. Örnek adlar nötrdür (`com.acme`, `orders-api`, `edge-gateway`).

## 1. Vaka ve bugünkü akış

`edge-gateway` trace'i HTTP 500. Alt servis `orders-api` logunda `java.lang.StackOverflowError`; 873 çerçevenin
hepsi `java.util.function.Consumer.lambda$andThen$0(Consumer.java:65)`, uygulama çerçevesi 0. Gerçek neden (brif;
Spring `DefaultRestClientBuilder` kaynağından doğrulanmış, bu repoda kanıtı yok): paylaşılan `RestClient.Builder`
üzerinde her istekte `configureMessageConverters(...)`; zincir `andThen` ile uzar, `build()` sırasında yığın taşar.

| # | Adım | Bugün ne olur | Kanıt |
|---|---|---|---|
| 1 | Stack seçimi | LOGLAR bloğunda stack'i yazılan İLK log deseni ham stack olur; servis o log kaydının adıdır. Log stack'i yoksa ilk hata span'inin exception event'i | `internal/api/explain_trace_logs.go:499-534`, `explain_trace_input.go:438-450` |
| 2 | Kod yolunun servisi | `buildCodeContext(in.StackService, in.Stack, …)`. Zincirin kaynak servisi (gateway) kod yolunda hiç kullanılmaz; kök servis yalnız stack metni boşken | `copilot_code_operation.go:35-41`, `:58` |
| 3 | Pin + depo | Katalog pini o adla tam eşleşmeyle okunur; satır yoksa konvansiyon | `copilot_code.go:117-139`, `chstore/service_metadata.go:121` |
| 4 | `FetchCodeAt` | `java.` önekli çerçeveler elenir, aday 0, `CodeNoStack` ile HEMEN döner. Proje, dal, ağaç, arama: hiçbiri koşmaz | `stackparse/stackparse.go:78-88`, `devops/code.go:685-695`, `:2619-2620` |
| 5 | Operasyon yolu | Yalnız stack metni BOŞKEN açılır; burada dolu, koşmaz | `copilot_code_operation.go:29-31` |
| 6 | Modele giden stack | Aynı satır bayt bütçesine sığdığı kadar (en çok 40) + "… +N frame"; event yolunda segment başına 3 çerçeve satırı. Tekrarın anlamı yazılmaz | `explain_trace_log_attrs.go:39`, `:304-327`; `explain_trace_events.go:68`, `:600-606` |
| 7 | Operatörün gördüğü | "Kod okunamadı — kodsuz analiz. (stack yalnız çerçeve/JDK frame'leri taşıyor …)" | `frontend/src/components/CodeStatusNote.tsx:14` |

Bu vakada depo `orders-api` adından (yığını yazan logun servisi) çözülürdü, gateway'den değil; yani servis seçimi
doğru. Koşul: gateway aynı trace'te stack'li ERROR logu yazmadıysa (B7). Depo doğru çözülse de 4. adım hiçbir ağ
isteği atmadan çıkar. Dilim 1'in dosyası (`internal/stackparse/repeat.go`) bu çalışma ağacında henüz yok.

## 2. Bulgular (önem sırasıyla)

- **B1 (vakanın kökü).** Uygulama çerçevesi yoksa kod yolu depoya hiç gitmez: `code.go:685-695`. Çıkmaz ve ıska
  aramalarının üçü de çerçeve ister (`code.go:720`, `:742`, `:816-817`); operasyon yolu da kapalıdır (adım 5).
- **B2 (yanlış depo: pin atlanır).** Depo, LOGUN servis adından çözülür. ES kaydında ad önce yapılandırılmış alandan,
  sonra `service.name`, sonra `kubernetes.container_name`'den okunur (`logstore/elasticsearch.go:3209-3212`); filoda
  span adı ortam ekli, iş yükü adı eksiz olabiliyor (`logstore/env_suffix.go:9-16`). Katalog satırı span adıyla
  anahtarlıdır; log adıyla satır bulunmaz, "satır yok" konvansiyona düşer (`copilot_code.go:188-190`). Operatörün pinle
  kapattığı yanlış depo geri açılır; fail-closed gerekçesi (`copilot_code.go:166-173`) bu yolda işlemez. Sıklığı ölçülmedi.
- **B3 (ölçüm körlüğü).** "Depo bulunamadı" kendi kovasında sayılmıyor. `repo-unresolved` pratikte yalnız "servis adı
  boş" demek: boş olmayan her ad bir depo adı üretir (`devops/repo_resolve.go:148-161`, `:188-198`, `:250-257`). Sunucuda
  olmayan depo `backend-error`'a düşer (`code.go:1153`), PAT/5xx ile aynı kova; yanlış depo `tree-miss` / `empty-tree`.
  Bu vaka `no-stack` kovasında, "hiç stack yok" ile karışık: erken çıkış `Stats` doldurmaz (`code.go:694`, `:914`).
- **B4 (ortam eki).** Küme `-prod -int -uat -prep` (`repo_resolve.go:36`), koşulsuz soyulur. Listede olmayan ek
  (`-preprod`, `-test`) 404 üretir; adın parçası olan ek (`billing-int`) başka bir depoya götürebilir (§3, satır 2-3).
- **B5 (proje).** Ayarlar'da Project doluysa koleksiyon depo listesi hiç okunmaz (`devops/project_lookup.go:208-211`);
  başka projedeki servis 404 alır, kurtarma yalnız çerçeveli organizasyon aramasıdır (`code.go:740-744`).
- **B6 (sohbet araması).** `search_code` yolu depo adı düzeltmesi yapmaz, projeyi koleksiyon listesinden çözmez
  (`api/chat_code_search.go:50-68`, `devops/search_service_code.go:60-66`, `:115`). Ayraç farklı depoda "eşleşme yok"
  döner; `read_source_code` aynı servis için düzeltir (`source_read.go:767-785`). İki araç aynı serviste ayrışabilir.
- **B7 (stack servisi sıraya bağlı).** Sıra: seviye, odak (hatalı span'ler + zincir kaynağı), çapaya yakınlık
  (`explain_trace_logs.go:129-148`, `:433-449`, `:876`). Gateway de stack'li ERROR yazdıysa onun stack'i seçilebilir.
- **B8 ("Çözümü dene" sınırı).** Operatör span adını yazar, canlı yol log adını kullanır; arama adımı denenemez
  (`devops/resolve_dryrun.go:200-205`, `:236-242`). Yeşil prova canlıda başarısız olabilir.

## 3. Depo çözümü: kurallar ve örnek adlar

Sıra: katalog pini > önek soyma (ilk eşleşen, harf duyarlı) > ortam eki soyma (tek ek, harf duyarlı). Proje: Ayarlar >
pin bileşeni > önek > koleksiyon listesi > organizasyon araması (`docs/DECISIONS.md:16660`). Varsayım: önek `acme-`.

| # | Servis adı | Çözülen depo | Sonuç | Kanıt |
|---|---|---|---|---|
| 1 | `acme-orders-api-prod` | `orders-api`, proje önerisi `ACME` | doğru | `repo_resolve.go:105-111`, `:176-198` |
| 2 | `orders-api-preprod`, `-test`, `-dev` | ad aynen | 404; ad kurtarma tutmaz, "en yakın adlar: orders-api" ile `backend-error` | `repo_catalog.go:105-126`, `code.go:1139-1154` |
| 3 | `billing-int`, `data-prep` (ek adın parçası) | `billing`, `data` | YANLIŞ DEPO riski: adaş depo varsa onun kodu okunur | `repo_resolve.go:250-257` |
| 4 | `orders-server` (depo `orders`) | `orders-server` | soyulmaz; 404 + en yakın adlar | `repo_catalog.go:154-200` |
| 5 | `Orders-API-PROD` | ad aynen | ek/önek harf duyarlı; 404 | `repo_resolve.go:193`, `:252` |
| 6 | `orders_api` (depo `Orders.Api`) | `orders_api` | 404 sonrası listeden düzeltilir; yalnız yürürlükteki projenin listesinde | `repo_catalog.go:135-146`, `:223-241`, `:278` |
| 7 | `acme-pay-orders`, önekler `acme-`, `acme-pay-` | `pay-orders` | ilk eşleşen önek kazanır, en uzun değil | `repo_resolve.go:188-198` |
| 8 | mono-repo: `orders-api`, `orders-worker` (depo `orders-platform`) | `orders-api` | 404; pin şart | `repo_resolve.go:126-146` |
| 9 | span `acme-orders-api-prod`, log `acme-orders-api` | `orders-api` | depo tutar; katalog pini ATLANIR (B2). Log adı önek de taşımıyorsa proje önerisi de düşer | `elasticsearch.go:3209-3212`, `copilot_code.go:119` |
| 10 | log servis alanı boş | yok | "servis adı yok", `repo-unresolved` | `repo_resolve.go:148-150` |
| 11 | Ayarlar'da Project dolu, servis başka projede | doğru ad | Ayar kazanır; 404 (B5) | `code.go:976-984` |
| 12 | aynı adlı depo iki projede | doğru ad | seçim yapılmaz, çıkmaz cümlesi (bilinçli) | `project_lookup.go:185-193` |

## 4. Operatör bugün nerede görüyor, baskın başarısızlığı nasıl ölçer

| Yüzey | Gösterdiği | Sınırı | Kanıt |
|---|---|---|---|
| Explain kod notu | çağrı başına gerekçe, depo, kaynak (pin/konvansiyon), depo linki | tek çağrı; gerekçe metni saklanmaz | `CodeStatusNote.tsx:14`, `copilot_code.go:198-207` |
| Admin → Stats, "CoSRE kod bağlamı" | deneme, isabet, sınıf sayıları, son hata metni (yapışkan) | süreç içi, restart sıfırlar, yanıtlayan POD'un sayacı | `devops/code_stats.go:14-22`, `api.go:1976-1989`, `adminstats/panels.tsx:72-143` |
| Ayarlar → Kod entegrasyonu, "Çözümü dene" | pin, depo, proje, dal, ağaç adımları; türetilen adım işaretli | LLM ve sayaç yok; B8 | `settings/DevOpsTab.tsx:480-498`, `api.go:1160` |
| Kendi trace'leri (`ai.explain`) | `coremetry.ai.code.outcome`, `.source`, çerçeve ve pencere sayıları | gerekçe metni yok | `api/ai_span.go:169-184` |
| `/ai` çağrı kaydı | maskeli kopyada `[kod alınamadı: <sınıf>]` | yalnız sınıf | `code.go:2579-2588` |

Ölçüm yolu (yeni kod gerekmez): Traces'te Coremetry'nin kendi servisinde `coremetry.ai.code.requested=true` span'leri
`coremetry.ai.code.outcome`'a göre 7 gün gruplanır (tüm pod, kalıcı). Okuma kılavuzu B3'tedir. Mevcut yüzeylerle
AYRILAMAYAN iki pay: `backend-error` içinde 404 (depo yok) ve `no-stack` içinde "çerçeve var, hepsi kütüphane" (bu vaka).
Prod'da hangisinin baskın olduğu ölçülmedi.

## 5. Seçenekler ve öneri

**Karar A: Dilim 3'ün ekleme noktası**

| Seçenek | Artı | Eksi |
|---|---|---|
| A1: `FetchCodeAt` içinde, aday 0 dalında | sayaç tek geçişte doğru sınıfı yazar | 14 çıkışlı fonksiyon büyür; imzaya ham stack/özet girer; mevcut davranışın bayt bayt korunması zorlaşır |
| A2: `buildCodeContext`'te `FetchCodeAt`'ten sonra kanca + ayrı `FetchPatternCode` | operasyon yolunun emsali (`operation_code.go:691-799`); trace, exception ve sohbet "Kodu da incele" tek kancadan geçer (`copilot_code.go:94`, `copilot_exception.go:81`, `trace_explain_handler.go:128`); `FetchCodeAt` değişmez | desen isabeti Admin sayaçlarına girmez (istek `no-stack` sayıldı); izi span özniteliğinde kalır |
| A3: model güdümlü (sohbet döngüsünde `search_code` + `read_source_code` ipucu) | sunucu kodu az | Explain düğmesinde çalışmaz; küçük yerel modelde 2 arama tavanı ve sıralama güvenilmez; B6'ya takılır |

**Karar B: depo çözümü.** B1: önce ölç (Dilim R1), sonra düzelt. B2: ek kümesini hemen genişlet (dört yüzeyin
aynası: `chstore/job_service.go:127`, `logstore/env_suffix.go:41`, `thanos/pod_family.go:54`, ön yüz). B3: pin
eşlemesini hemen düzelt (davranış değişikliği).

**Öneri: A2 + B1.** "Sunucu toplar, model anlatır" ilkesine (`stackparse/appframes.go:15-17`) ve onaylı kararlara uyar
(yalnız servisin deposu, en çok 2 arama, yeni uç/tablo/ayar yok). Depo tarafında neyin baskın olduğu bilinmeden ek
kümesine ya da pin kuralına dokunmak yanlış depo riskini büyütebilir.

## 6. Dilim 3 tasarımı

**6.1 Akış.** Tetik (hepsi birlikte): `FetchCodeAt` boş + `CodeNoStack`; stack metni dolu; Dilim 1 özeti "tek çerçeve
× N, uygulama çerçevesi 0"; çerçeve desen tablosunda; `CodeSearchEnabled()` açık. Sonra `fetchOperationCode` sırası:
`resolveProject` → `sourceChain` (kanonik depo adı, dal, ağaç, çalışan sürümün commit'i) → `SearchServiceCode(proje,
depo, metin, 20)` en çok 2 kez → `treePathFor` → en çok 2 dosya çekimi → doğrulama + sıralama → pencere
(`operation_code.go:719-802`, `source_read.go:767-785`). Süre `operationDeadline` (≤15 sn), bütçe ≤6000 karakter, 10 dk
önbellek (`operation_code.go:40-42`, `:753-759`). Organizasyon araması ve internet yok. Güvenlik sınırları aynen: yerel
profil kapısı kancadan önce (`copilot_code.go:106-110`), kod bloğu yalnız yerel profile ve ai_calls'ta maskeli
(`copilot_code.go:447-450`), okuma yasak listesi (`source_read.go:360`).

**6.2 Desen → arama metni.** Tablo ikili içinde sabit bilgidir. "Doğrulandı" olmayan satır mekanizma cümlesi taşımaz.

| Yığın imzası (tekrar eden çerçeve) | Arama 1 | Arama 2 (1 boşsa) | Durum |
|---|---|---|---|
| `StackOverflowError` + `java.util.function.Consumer.lambda$andThen$0` | `configureMessageConverters ext:java` | `andThen ext:java` | `RestClient.Builder.configureMessageConverters` birikimi doğrulandı (brif). Hangi Spring sürümlerinde var: doğrulanmalı |
| aynı imza, ek aday | `defaultRequest ext:java` (Arama 1'e `OR` ile) | aynı | `RestClient`/`WebClient` builder `defaultRequest` birikimi doğrulanmalı; `OR` işleci on-prem'de doğrulanmalı |
| `java.util.function.Function.lambda$andThen$…` / `lambda$compose$…` | `andThen ext:java` | `compose ext:java` | biriktiren kütüphane metodu bilinmiyor: doğrulanmalı |
| Reactor `Hooks` zinciri tekrarı | `onEachOperator ext:java` | `onLastOperator ext:java` | anahtarsız çağrıda birikim: doğrulanmalı; ilk sürümde tabloya girmez |
| kendini çağıran UYGULAMA çerçevesi | arama yok | | stack yolu zaten pencere keser (`code.go:1257-1260`) |

Sözdizimi emsali: `"…" ext:java` (`operation_code.go:80-82`), `ref:<metot>` prod'da doğrulanmış (`method_usages.go:5-6`).

**6.3 Sıralama (saf, dosya OKUNDUKTAN sonra).** Arama parçası sıralama için yetmez; puan okunan içerikten hesaplanır:

| Sinyal | Puan | Nasıl |
|---|---|---|
| Birikim çağrısının alıcısı sınıf ALANI (yerel değişken değil) | +3 | `FieldType` (`operation_code.go:482`) |
| Alan tipi `…Builder` ve enjekte / `final` | +2 | alan bildirimi satırı |
| Çevreleyen metot istek yolu: kurucu, `@Bean`, `@PostConstruct`, statik blok DEĞİL | +2 | `EnclosingSignature` (`code.go:2040`) + üstündeki anotasyon |
| Sınıf `@Service` / `@Component` / `@RestController` | +1 | sınıf başlığı |
| Aynı ifadede `.clone()`, `.mutate()`, `RestClient.builder()` (taze builder) | −3 | maskeli gövde (`maskJava`, `operation_code.go:167`) |
| Test yolu, yasak liste, kaynak dışı uzantı | elenir | `isTestPath`, `ClassifySourcePath` |

Eşik 5: üstü "olası yer" penceresi alır (en çok 2). Altı için KOD GÖSTERİLMEZ; gerekçeye "N dosyada geçti, paylaşılan
alan + istek yolu koşulu görülmedi" ve dosya yolları yazılır (soru 4).

**6.4 Pencere ve modelin girdisi.** Pencere: çevreleyen metot (`CalleeMethodWindow` kalıbı, `operation_code.go:503`) +
alıcının alan bildirimi satırı. `CodeWindow`'a `Pattern` bayrağı; `PromptBlock`'ta operasyon penceresi gibi ayrı dal:
">>>" hata satırı işareti YOK (`code.go:2323-2336`). Başlık: "olası yer i/n — yığında uygulama çerçevesi yok; bu konum
desen aramasıyla bulundu, kesin değil". Bloğa tablo satırından DESEN BİLGİSİ eklenir: tekrarın anlamı, (doğrulandıysa)
mekanizma ve düzeltme seçenekleri ("istemciyi bir kez kur" / "istek başına `builder.clone()`"). Kapanış talimatı
blokta durur, sistem istemi değişmez (golden pinleri korunur): "Kesin deme, 'olası yer' de. Birikim çağrısını pencerede
GÖRÜNEN satır numarasıyla göster. Düzeltmeyi DESEN BİLGİSİ seçeneklerinden pencerede görünen koda uyanla, o satırları
yeniden yazarak öner. Alanın paylaşıldığı ya da metodun istek başına çağrıldığı pencerede görünmüyorsa bunu söyle."

**6.5 Yanlış kod gösterme riskine karşı önlem.** (1) Yalnız servisin deposu: Project + Repository süzgeci ve yanıtta
depo elemesi (`search_service_code.go:43-48`, `:115`). (2) İsabet, ÇALIŞAN sürümün dosyasında birikim çağrısını birebir
taşımıyorsa düşer (arama dizini varsayılan dalı görür). (3) Eşik altına kod yok. (4) Tetik dar: exception türü VE tekrar
eden çerçeve birlikte tutmalı. (5) Etiket, depo kaynağı (pin/konvansiyon) ve depo linki her cevapta görünür
(`copilot_code.go:204-207`). (6) Model yalnız pencerede görüneni yeniden yazar; öneri "derlenmedi" notuyla çıkar.
(7) B2 açıkken depo pin atlanarak çözülmüş olabilir; R2 kararı gelene dek kaynak satırı bu yüzden zorunlu.

## 7. Genelleme

Aynı yol, yığının kendisi desen taşıdığında işe yarar. Jackson döngüsel serileştirme: çerçeveler `com.fasterxml.`,
ama `IsAppClass` bunları uygulama sayar (`stackparse.go:78-88`; kütüphane tablosu ayrı, `appframes.go:41-63`), akış
`no-stack` değil `tree-miss` olur; öte yandan mesajdaki "reference chain" sınıf adlarını verir, depo içi aramayla
yüksek isabet beklenir; ayrı bir çıkarıcı ister, bu tabloya girmez. Reaktif zincir: yığında "observed at the following
site(s)" / checkpoint satırı varsa çerçeve gibi çözümlenebilir; yoksa desen araması gürültüdür. Havuz tükenmesi:
yığın çoğu zaman uygulama çerçevesi taşır ama o çerçeve kurbandır, sızdıran yer tek yığından çıkmaz; metrik işidir, bu
yolla çözülmez. Öneri: ilk sürüm yalnız 6.2'nin doğrulanmış satırı; yeni satır ancak gerçek bir vaka ile eklenir.

## 8. Dilim planı

| Dilim | Dosyalar | Test | Risk |
|---|---|---|---|
| R1 Ölçüm | `devops/code_stats.go` (`repo-not-found` sınıfı), `devops/code.go` (dal adımında 404 sınıfı; `no-stack` çıkışında `Stats.FramesTotal`), `adminstats/panels.tsx` (etiket) | `code_stats_test.go`, zincir tablosu, `CodeFetchPanel.test.tsx` | `backend-error` sayısı düşer; 404'ü metinden okumak kırılgan (emsal `repo_catalog.go:248-254`) |
| 1 Tekrar özeti (onaylı) | `stackparse/repeat.go` (yeni), `explain_trace_log_attrs.go`, `explain_trace_events.go` | `repeat_test.go` (873× tek çerçeve, kısa döngü, tekrar yok), trace golden'ları | golden pinleri ve cevap önbelleği anahtarı değişir |
| 2 "Uygulama hatası" türü (onaylı) | onaylı spec'te; bu belgede tasarlanmadı | | B7 ile birlikte ele alınmalı |
| 3a Desen tablosu + sıralayıcı | `devops/pattern_table.go`, `devops/pattern_rank.go` (yeni, saf) | tablo testleri (`com.acme` fikstürü: paylaşılan alan + istek metodu eşik üstü; `@Bean` içi, `.clone()`, test yolu eşik altı / elenir) | regex sezgisi, AST yok (`code.go:2020-2027`) |
| 3b Çekim + kanca | `devops/pattern_code.go` (yeni `FetchPatternCode`), `api/copilot_code.go` (kanca), `devops/code.go` (`CodeWindow.Pattern`, `PromptBlock` dalı) | sahte arama + çekimle: 2 arama tavanı, başka depo isabeti elenir, çalışan sürümde yoksa düşer, eşik altı pencere yok; mevcut `FetchCodeAt` testleri değişmeden geçer | ≤15 sn ek süre; kod bloğu değişince önbellek anahtarı |
| 3c Yüzey | `api/copilot_code.go` (`codeFileKind` "pattern"), `components/codeSourceRef.ts`, TR + EN katalog | vitest | i18n kapısı |
| R2 Ad eşleme (karara bağlı) | `api/copilot_code.go` (pin okuması), `api/chat_code_search.go` (ad düzeltmesi, proje) | tablo testleri | davranış değişikliği: soru 1-2 |

Önerilen sıra: R1 → 1 → 2 → 3a → 3b → 3c; R2 karardan sonra. Her dilim tek commit, kapı `scripts/gate.sh all` +
`golangci-lint`. Doğrulama yerel yığında sahte DevOps yanıtıyla yapılır; gerçek Azure DevOps Server'da doğrulanmadı.

## 9. Operatöre açık sorular

1. Prod servis adlarında `-preprod`, `-test`, `-dev` gibi ekler var mı? Varsa küme genişletilsin mi (dört yüzeyi birden
   etkiler), yoksa yalnız depo çözümünde mi ele alınsın? `-int` / `-prep` ile BİTEN ama ortam olmayan servis var mı?
2. Log adıyla katalog satırı bulunamadığında (B2), aynı trace'in span servis adlarından aynı normal ada inen satırın
   pini kullanılsın mı? Bugün konvansiyona düşüyor; değişiklik yanlış depoyu kapatır ama davranışı değiştirir.
3. Azure DevOps Server'da Code Search `OR` işleci çalışıyor mu (tek elle sorgu yeter)? Çalışmıyorsa Arama 1 tek terim.
4. Eşik altı isabetlerde kod gösterilmeyip yalnız dosya yolu listelenmesi uygun mu, yoksa "zayıf aday" etiketiyle
   pencere de verilsin mi?
5. Desen yolu isabetleri Admin → Stats sayaçlarına da girsin mi (A1'in getirisi), yoksa span özniteliği yeterli mi?
6. Gateway de stack'li log yazdığında hangi stack seçilsin: uygulama çerçevesi taşıyan mı, tekrar deseni taşıyan mı,
   bugünkü sıra mı (B7)?
7. R1 `backend-error` sayısını ikiye böler; pano okuması değişir. Onay?
