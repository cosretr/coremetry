# OpAMP sunucusu — Faz 0 tasarım ve audit

Taban: `v0.10.2637` · Tarih: 2026-12-15 · Kapsam: yalnız belge, kod değişmez.
Kardeş belge: `docs/agent/windows-agent-design.md` (Windows ajanı; bu belgenin **Ortak sözleşme** bölümüne uyar,
veri modelini yeniden tanımlamaz). Dış kaynak satır numaraları 2026-12-15 tarihli `main` dalına aittir.

## Özet

Coremetry'de bugün hiçbir OpAMP kodu, bağımlılığı ya da belgesi yok (`go.mod`'da opamp-go yok; repo genelinde
"opamp" araması boş). OpAMP spesifikasyonu Beta, Collector tarafındaki iki istemci (opamp extension ve
opampsupervisor) ise alpha düzeyinde; supervisor remote config'i, Windows servisi olarak çalışmayı ve restart
komutunu destekliyor ama paket dağıtımını henüz tamamlamadı. Bulguların en önemlisi şu: OpenShift'teki
extension'lı Collector'lar remote config **alamaz**. Bu yüzden ortak yönetim düzlemi iki sınıfa ayrılıyor:
gözlenen ajanlar (envanter, sağlık, efektif konfig) ve yönetilen ajanlar. Yönetilenlerin iki alt sınıfı var:
supervisor'lı Collector'lar (VM ve diğer Collector'lar) ve Coremetry ajanı (Windows ajanı, opamp-go istemcisi;
katmanlı Collector YAML'ı değil, beyaz listeli bir niyet belgesi alır, §S3-S4).
Önerilen yapı şu: opamp-go `server.Attach` ile, ayrı bir `opamp` rolünde, `:4320/v1/opamp` adresinde,
WebSocket öncelikli ve aynı uçtan düz HTTP de destekleyen bir sunucu. Ajan kimliği `internal/auth`'a dokunmadan,
`api_tokens` desenini kopyalayan ayrı bir kayıt token'ıyla doğrulanır. Durum ClickHouse'ta altı
`ReplacingMergeTree`/`MergeTree` tablosunda tutulur; Redis yalnız geçici koordinasyon (pub/sub, pod kirası)
için kullanılır. Remote config, sıralı adlandırılmış katmanlardan (`AgentConfigMap`) oluşur ve birleştirmeyi
ajan yapar (supervisor'lı Collector'da supervisor, Coremetry ajanında ajanın kendisi). Fazlar şöyle: önce salt gözlem, sonra remote config, sonra paketler, en son sertleştirme.

## Bugünkü durum

**Roller.** `parseRunModeValue` (`main.go:137-155`) şu rolleri tanır: `all|ingest|api|worker|agent|sre`.
`agent` adı runbook yürütücüsüne ait (`main.go:797-802`), OpAMP için kullanılamaz. Chart'ta dağıtık mod rol
başına bir Deployment'tır; worker `replicas: 1` sabit, çünkü lider seçimli işleri taşır
(`charts/coremetry/values.yaml:70-93`). OTLP/HTTP için ayrı bir dinleyici emsali var: `:4318`, yalnız `/v1/*`,
uygulama içinde TLS yok, TLS kenarda (Route/Ingress) sonlanır (`main.go:602-617`).

**Kimlik doğrulama.** `/api/` dışındaki her yol `SkipPath` catch-all'ı yüzünden kimliksiz kalır
(`internal/auth/auth.go:339`; `/api-route` skill'i "/api dışı yol sessizce public" uyarısını veriyor).
`/v1/opamp` `:8088` mux'ına bağlanırsa oturum katmanı onu korumaz; doğrulamayı OpAMP işleyicisinin kendisi
yapmalıdır. Servis token emsali `cmk_` öneki, sha256 hash'i, 30 sn'de tazelenen bellek cache'i ve istek yolunda
ClickHouse olmamasıdır (`internal/auth/api_tokens.go:13-18,83-105`; DDL `internal/chstore/api_tokens.go:31-43`).
`cmk_` token'ı bir UI/API rolü taşır (`api_tokens.go:96-100`), dolayısıyla ajan için yeniden kullanılması ajana
API erişimi verir.

**Koordinasyon.** Redis pub/sub soyutlaması hazır (`internal/cache/cache.go:63-69`). SSE köprüsü tek bir kanal
kullanıyor (`internal/sse/sse.go:58,163`). Lider kilidi `cache.LeaderHolder` ile alınıyor
(`internal/cache/leader.go:53,155`). Redis yoksa Noop çifti devreye girer: pub/sub ölü, kilit her zaman lider
(`main.go:619-622`).

**ClickHouse, küme ve paylaşımlı küme.** Durum tabloları `ReplacingMergeTree(version)`, okuma `FINAL`,
düşük hacimli durumda PARTITION yok (P1) (`.claude/skills/clickhouse-schema/SKILL.md` §1, §4). Küme kipinde
`adaptDDL` motoru Replicated'a çevirir. State tablolarının Keeper yolu
`<replica_path>/state/<tablo>` biçimindedir ve **veritabanı adını içermez**
(`internal/chstore/state_replication.go:54,63,140-150`). Ortamlar `COREMETRY_CH_DATABASE` ile ayrılır
(`internal/config/config.go:644-646`); Keeper yolu `COREMETRY_CH_REPLICA_PATH` ile ayrılır (`config.go:669-670`).
Prep ve prod aynı kümede onlarca state tablosunu bugün çakışmadan taşıdığına göre iki ortamın replica_path'i
zaten ayrıdır [V varsayım; çakışsaydı ikinci ortamın her CREATE'i "replica already exists" ile düşerdi]. Yeni
tablolar bu ayrımı aynen miras alır, yeni bir mekanizma gerekmez. Küme kipinde, şema yerindeyken boot DDL'i
arka plana ertelenir (`internal/chstore/ddl_defer.go:17-27,45-47`). Yükseltmeden sonraki ilk boot'ta OpAMP
tabloları birkaç dakika yok olabilir.

**Entity modeli.** Tipler `node`, `pod`, `host` vb. (`internal/entity/identity.go:18-34`); kimlikler
`pod:<cid>/<ns>/<pod>` ve `node:<cid>/<node>` (`identity.go:79-85`). K8s dışı host `host:<ad>` biçimindedir ve
kalıcı katmana ancak 24 saat kesintisiz span kanıtıyla terfi eder, tavanı 5000'dir
(`internal/entity/hosts.go:12-34,36-55`). Cluster kökü Remote Cluster kaydının kimliğidir
(`identity.go:1-8`); span'dan gelen cluster değeri `same_as` ile kayda bağlanır (`identity.go:44`).

**UI.** Settings sekmeleri `frontend/src/pages/Settings.tsx:75` haritasında; emsal `ApiTokensTab`. Admin
ekranları çevrilmez (operatör kuralı).

**Dış gerçekler (resmî kaynak, 2026-12-15'te okundu):**

| # | Bulgu | Kaynak |
|---|---|---|
| X1 | Spesifikasyon `Status: [Beta]`. Varsayılan yol `/v1/opamp`. HTTP'de sunucu itme yapamaz, ajan yoklar (varsayılan 30 sn). `instance_uid` 16 bayt UUIDv7 (SHOULD). Önerilen heartbeat 30 sn | [specification.md](https://github.com/open-telemetry/opamp-spec/blob/main/specification.md) satır 15, 366, 552-586, 683, 2332 |
| X2 | `ReportsHeartbeat`, `ReportsAvailableComponents`, `ConnectionSettingsStatus`, `CommandStatus` Development; config, paket ve health alanları Beta | aynı belge, 725-800 |
| X3 | `DownloadableFile{content_hash, signature}`; imza biçimi serbest (örnek: ayrık GPG) | aynı belge, 3162-3185 |
| X4 | opamp-go son sürüm `v0.25.0` (2026-09-29, `go 1.25.0`; Coremetry `go 1.26.0`). `Server.Attach` var olan bir mux'a takılır; aynı işleyici `application/x-protobuf` POST'u düz HTTP olarak, diğerlerini WebSocket (gorilla) olarak karşılar. `OnConnecting` HTTP durum kodu ve başlıkla reddedebilir | [server.go](https://github.com/open-telemetry/opamp-go/blob/main/server/server.go), [serverimpl.go](https://github.com/open-telemetry/opamp-go/blob/main/server/serverimpl.go) 211-249, [callbacks.go](https://github.com/open-telemetry/opamp-go/blob/main/server/types/callbacks.go) |
| X5 | opamp extension **alpha**. Yetenekleri: effective config, health, available components, heartbeat, restart (Windows'ta yok). **Remote config almaz.** Kimlik `service.name/.version/.instance.id`; varsayılan non-identifying `os.type, host.arch, host.name, os.description`; `include_resource_attributes` ile resource eklenir | [opampextension README](https://github.com/open-telemetry/opentelemetry-collector-contrib/blob/main/extension/opampextension/README.md), `opamp_agent.go` 419-449 |
| X6 | opampsupervisor **alpha**. AcceptsRemoteConfig, EffectiveConfig, OpAMPConnectionSettings, Restart ✅; ReportsHealth ⚠️; **AcceptsPackages tamamlanmadı** (issue #47272); `automatic_config_rollback` var | [opampsupervisor README](https://github.com/open-telemetry/opentelemetry-collector-contrib/blob/main/cmd/opampsupervisor/README.md) |
| X7 | Supervisor `AgentConfigMap` anahtarlarını **sözlük sırasına** dizip sırayla birleştirir; `""` anahtarı en sona eklenir. Dosya sırası: `$OWN_TELEMETRY_CONFIG`, kullanıcı dosyaları, `$OPAMP_EXTENSION_CONFIG`, `$REMOTE_CONFIG` | `supervisor/supervisor.go` 1236-1265; [specification/README.md](https://github.com/open-telemetry/opentelemetry-collector-contrib/blob/main/cmd/opampsupervisor/specification/README.md) 276-310 |
| X8 | Supervisor Windows'ta SCM altında `svc.Run` ile servis olarak koşar; depolama dizini `%ProgramData%/Otelcol/Supervisor`. Servis kurulumu ya da MSI resmî olarak sunulmuyor (**doğrulanmadı**) | `cmd/opampsupervisor/main_windows.go`; README "Persistent data storage" |
| X9 | Supervisor paket doğrulaması yalnız **Sigstore keyless** (Fulcio kimliği + TUF kök, açılışta indirilir); tek, adsız, üst düzey paket (Collector ikilisi) | specification/README.md 786-860 |

## Seçenekler ve önerilen karar

**K1 — Taşıma: WebSocket öncelikli, aynı uçtan düz HTTP.** WS sunucunun itme yapmasını sağlar: konfig, yeniden
başlatma ve token iptali anında uygulanır. Bağlantı kopması anında görünür. Düz HTTP poll ise proxy dostudur ama
itme yoktur ve her poll ayrı bir pod'a düşebilir. opamp-go ikisini aynı işleyicide karşılar (X4), seçim ajan
tarafındadır. Sözleşmede varsayılan `ws`; ara katmanı WS'yi kesen ortamlar için `http` ve 30 sn poll. Windows ajanı
bunu kendisi seçer (`transport: auto`, 2026-12-25): WS'den cevap gelmezse `http`'ye geçer.
Reddedilen: yalnız HTTP (konfig gecikmesi 30 sn'ye kadar çıkar, kopma 3 poll sonra anlaşılır).

**K2 — Rol: yeni `opamp` rolü, ayrı Deployment, ayrı Service/Route, `:4320`.** `all` rolü bunu da içerir, ancak yalnız `COREMETRY_OPAMP_ENABLED=true` ile (opt-in,
operatör kararı 2026-12-15); bayraksız `all` pod'unda dinleyici ve CH/Redis döngüleri başlamaz.

| Seçenek | Artı | Eksi |
|---|---|---|
| **A — `opamp` rolü (önerilen)** | Uzun ömürlü bağlantılar OTLP yük ölçeğinden ve HPA'dan ayrılır; ingest rollout'u binlerce ajanı koparmaz; ayrı Route zaman aşımı | `parseRunModeValue`'ya bir dal ve bir chart şablonu |
| B — ingest pod'unda ek dinleyici | Chart'a dokunulmaz | ingest HPA küçüldükçe ajanlar kopar; OTLP ile aynı rollout fırtınası |
| C — api rolü, `:8088` | Port yok | `/v1/*` api pod'unda 501 kuralıyla çatışır (`api.go:535-545`); UI ve ajan aynı süreçte |

Uygulama: opamp-go `Attach` ayrı bir `http.Server`'a takılır (`:4320`, yalnız `/v1/opamp` ve `/livez`). TLS
kenarda sonlanır (`main.go:602-608` emsali). Bağlantının sahibi, onu kabul eden pod'dur; sticky oturum gerekmez.
Pod başına bağlantı tavanı (`opamp.maxConnsPerPod`, varsayılan 5000 [V]) ve kabul hızı tavanı (token bucket,
50/sn [V]) vardır; aşılırsa `OnConnecting` `503 + Retry-After` döner (X4; spec UNAVAILABLE ve RetryInfo).
SIGTERM gelince yeni bağlantı alınmaz, mevcutlar 30 sn'ye yayılmış rasgele sırayla kapatılır. Böylece yeniden
bağlanma fırtınası komşu pod'lara yayılır. Chart: `deployment.roles.opamp {enabled:false, replicas:2}`, PDB
`maxUnavailable: 1`, Route'ta `haproxy.router.openshift.io/timeout: 5m` (HAProxy'nin WS tunnel varsayılanı
**doğrulanmadı**; heartbeat 30 sn bağlantıyı zaten canlı tutar).

**K3 — Pod'lar arası itme: Redis pub/sub ve uzlaştırma döngüsü; lider yalnız süpürücü için.** Konfig yayınlanınca
önce ClickHouse'a yazılır, ardından `coremetry:<db>:opamp` kanalına `{kind:"config"|"revoke"|"restart",
selector|uids, rev}` yayınlanır. Kanal adına CH veritabanı adı eklenir, böylece Redis paylaşılsa bile ortamlar
karışmaz (`sse.go:58` sabit adlı, bu tasarım onu kopyalamaz). Her pod kendi bağlantı haritasında eşleşen ajanlara
`ServerToAgent` iter. Pub/sub kaybına karşı her pod 60 sn'de bir kendi ajanlarının `desired_hash` ile
`applied_hash` değerlerini karşılaştırır (CH'den tek bir toplu FINAL okuması, yalnız bağlı UID'ler için).
Redis yoksa en geç 60 sn'de yakınsar. Pod kirası Redis'te tutulur: `opamp:<db>:pod:<id>`, TTL 30 sn. Lider
(`LeaderHolder`, anahtar `opamp-sweeper`) kirası düşen pod'un ajanlarını "bağlantı yok" yapar ve HTTP ajanlarında
`last_seen > 3×poll` olanları çevrimdışı işaretler. Reddedilen: ajan→pod eşlemesi tutup hedefli yayın yapmak
(konfig değişikliği seyrek, yayın ucuz, eşleme ek bir bayat durum kaynağı olurdu).
*Uygulama (2a):* tik 30 sn'dir (30 + 30 sn HTTP poll = 60 sn). Pod CH'den ajan satırı değil yalnız katmanları okur;
karşılaştırma bellekteki satırdandır, çünkü satırın tek yazarı o poddur. Redis yoksa bildirim aynı süreçteki sunucuya
doğrudan verilir (`notify.go`). Aynı hash bir bağlantıda en çok 3 kez, 60 sn arayla gönderilir.
*Kademeli yayılma* (operatör, 2026-12-25; `rollout.go`): genel, ortam ve fleet değişikliği her ajana UID'sinden türeyen sabit bir
gecikmeyle (0–60 sn; HTTP ajanında 0–30 sn + poll) gider. Beklemeyenler: bağlantının ilk konfigi, host katmanındaki değişiklik,
geri alma (katman satırında `last_action = rollback`), sonucu `agent: off` olan konfig. Bekletme sunucudadır: gövde saklanmaz, süre dolunca o anki katmanlar yeniden çözülür; araya giren
yayın eskisinin yerini alır ama süreyi baştan başlatmaz, kopan ajan yeniden bağlanınca güncel konfigi hemen alır. Beklerken
`desired_hash` değişmez, durum `pending` kalır. Ajanın kendi geri dönüşü yereldir, gecikmesi yoktur.
*Yeniden bağlanan ajan* (v0.10.2705, `staleLocked`): pod'un elindeki katmanlar ajanın kaydından eskiyse ve uyguladığından başka bir
konfig veriyorsa gönderilmez; pod katmanları hemen yeniden okur. Yoksa başka pod'da kapatılan ajan 30 sn'ye kadar yeniden açılırdı.
Konfig aynıysa okuma yapılmaz.

**K4 — Kimlik: ayrı kayıt token'ı (`cma_`), `internal/auth`'a dokunulmaz.** `internal/opamp/token.go`
`api_tokens` desenini kopyalar: sha256, 30 sn tazeleme, iptalde pub/sub ile anında invalidate. `OnConnecting`
`Authorization: Bearer cma_…` başlığını doğrular, yoksa 401 döner. Token bir kapsam taşır:
`{env, fleet?}`. İlk `AgentToServer` mesajındaki `deployment.environment.name` kapsamla uyuşmazsa bağlantı
`ServerErrorResponse` ile kapatılır. Token iptal edilince o token'la bağlanmış bağlantılar en geç 1 sn'de
kapanır. İstisna: kurulum paketinin token'ı (`pkg_`, v0.10.2719). İptal ya da süre dolumu yeni sunucuyu durdurur, eklenmiş
sunucular bağlı kalır ve aynı token'la yeniden bağlanır; bu, bağlantı açılırken değil her mesajda denetlenir. Kapanmış paketle dakikada
20'den çok sunucu geri çevrilirse o paketin yeni bağlantıları saniyede 5'e iner (`refusals.go`). Her ajan satırı `token_id` taşır. Ajan başına kimlik bilgisi (supervisor `AcceptsOpAMPConnectionSettings`
ile başlık rotasyonu, X6) Faz 4'e kalır. Denetim kayıtları: `opamp.token.create|revoke`,
`opamp.config.publish|rollback`, `opamp.agent.forget|restart`, `opamp.package.approve`. Hepsi `s.audit`
üzerinden geçer ve sırrın hiçbir parçasını içermez. Reddedilen: `cmk_` kullanmak; ajan token'ı sızarsa UI/API
erişimi verir (`api_tokens.go:96-100`) ve rol kümesine ajan rolü eklemek `internal/auth`'u genişletir.
**BAYAT:** brifteki "internal/auth'ta test yok" ifadesi bugünkü kodla uyuşmuyor; pakette 15 `_test.go` var
(`ls internal/auth/*_test.go | wc -l`). Asıl boşluk şu: `Authenticate`, `tokenFromRequest` ve
`trustedHeaderClaims` için paket içi birim testi yok (yalnız `internal/api` testleri `Middleware` üzerinden
dolaylı kapsıyor). K4 bu fonksiyonlara dokunmadığı için zorunlu test planı doğmuyor. Faz 4'te paylaşılan doğrulayıcı
gerekirse önce şu testler yazılır: (1) `cmk_` geçerli/iptal/bilinmeyen; (2) JWT geçerli, silinmiş
kullanıcı 401; (3) cookie Bearer'a üstün; (4) trusted-header yalnız CIDR içinden; (5) `cma_` değeri
`Authenticate`'te hiçbir rol açmaz; (6) `SkipPath` `/v1/opamp` için `:8088`'de true, dolayısıyla opamp mux'ı
`:8088`'e takılmaz (koruma testi).

**K5 — Şema: altı tablo, tek veritabanı, boot DDL (`internal/chstore/opamp.go`).** `migrations/*.sql`
kullanılmaz; tablolar düşük hacimli durum tablosudur. Okuma ve yazmalar her zaman tablo var-yok probe'una
bağlıdır. Tablo yoksa (küme kipi DDL ertelemesi) sunucu ajanlara `503 + Retry-After: 60` döner ve çökmez.

| Tablo | Motor / anahtar | İçerik |
|---|---|---|
| `opamp_agents` | RMT(version), `ORDER BY instance_uid`, PARTITION yok | Kimlik ve sözleşme alanları; `agent_kind`, `env`, `fleet`, `host_name`, `host_id`, `k8s_cluster`, `k8s_namespace`, `k8s_pod`, `k8s_pod_uid`, `entity_id`, `description_json`, `capabilities UInt64`, `first_seen`, `last_seen`, `connected UInt8`, `pod`, `transport`, `token_id`, `health Int8(-1/0/1)`, `health_json`, `last_error`, `config_status`, `desired_hash`, `applied_hash`, `effective_hash`, `packages_json`, `forgotten UInt8` |
| `opamp_agent_events` | MergeTree, `PARTITION BY toYYYYMM(time)`, `ORDER BY (instance_uid, time)`, TTL 90 gün (soru 7) | Yalnız değişiklik: connected, disconnected, health, config_status, description, package |
| `opamp_config_blobs` | RMT, `ORDER BY hash` | İçerik adresli gövde (desired ve effective); binlerce özdeş Collector tek satır yazar |
| `opamp_config_layers` | RMT, `ORDER BY layer_id` | Katmanın geçerli işaretçisi: `scope`, `selector_json`, `file_key`, `revision`, `body_hash`, `active` |
| `opamp_config_revisions` | MergeTree, `ORDER BY (layer_id, revision)`, TTL yok | Değişmez geçmiş: yazar, zaman, yorum, `body_hash` |
| `opamp_agent_tokens` | RMT, `ORDER BY id` | `api_tokens` şekli + `scope_env`, `scope_fleet`, `expires_at` |

İki konfig tablosunun var-yok kapısı diğerlerinden ayrıdır (`OpampConfigTables`): DDL gecikirse envanter çalışmaya devam eder.

Faz 3'te `opamp_packages` (RMT, `ORDER BY (package, platform, version)`) eklenir. Tam satır değişimi kuralı
(invariant 4) geçerlidir: bağlantının sahibi olan pod satırı bellekte tutar ve tek yazar odur. HTTP ajanında
bellekte satır yoksa önce anahtar okuması yapılır (`FINAL WHERE instance_uid=?`). `LowCardinality` yalnız
`agent_kind`, `env`, `transport`, `config_status` için kullanılır (C2-C3); UID, ad ve hash'te kullanılmaz.
Heartbeat yazılmaz. `last_seen` 5 dakikalık kovaya yuvarlanır ve kova değişince yazılır. Ayarlar
`system_settings` içindeki `opamp` anahtarında tutulur (heartbeat, tavanlar, varsayılan token kapsamı).

**K6 — Remote config: katmanlar, sunucu birleştirmez.** Bir ajan için `AgentConfigMap` şu katmanlardan kurulur:
seçicisi eşleşen şablonlar, servis override'ı ve host override'ı. Anahtar adları sırayı belirler, birleştirmeyi
supervisor yapar (X7). Sunucu YAML sözdizimini ve dosya anahtarı kurallarını doğrular. Collector anlamını
birleştirmez (confmap bağımlılığı alınmaz). Önizleme olarak ajanın bildirdiği `EffectiveConfig` gösterilir.
Sürümleme katman başınadır (`revision` artar). Geri alma, eski gövdeyi yeni bir revizyon olarak yazar; geçmiş
silinmez. `config_hash` (sözleşme §S4) desired değerdir. `RemoteConfigStatus.last_remote_config_hash` ve `status`
alanları `applied_hash` ile `config_status`'u günceller. Supervisor `automatic_config_rollback` ile son çalışan
konfige dönerse APPLIED bildirir ama hash desired'a eşit olmaz. Bu durum UI'da "geri döndü" olarak gösterilir.
Yayın yetkisi admin'dedir. Prod için ikinci onay soru 6'ya bağlıdır. Yayın hedefleri seçici ve önizleme sayısıyla
seçilir ("N ajan etkilenecek"). Kanarya (ilk %N) Faz 2b'de gelir.
Coremetry ajanı sınıfında katman deseni, sürümleme, yayın ve geri alma aynıdır; yalnız katman gövdesi Collector
YAML'ı değil niyet belgesidir ve birleştirme ile Collector YAML üretimi ajandadır (§S4 "Coremetry ajanı"). Önizleme
yine ajanın bildirdiği `EffectiveConfig`'tir (ajanın ürettiği Collector YAML'ı).

**K7 — Paketler: Faz 1-2'de yalnız sürüm sapması, dağıtım Faz 3'te ve koşullu.** Supervisor paket alamıyor ve
yalnız Sigstore keyless doğruluyor (X6, X9). .NET ve Java ajanları için supervisor'da paket yolu yok. Bu yüzden
ajanlar kurulu sürümleri sözleşme §S2'deki `coremetry.package.*` öznitelikleriyle bildirir. Sunucu iç depodaki
kataloğu (`opamp_packages`: URL, sha256, imza referansı) "istenen sürüm" ile karşılaştırır ve sapmayı gösterir.
`PackagesAvailable` yalnız `AcceptsPackages` bildiren ve doğrulayıcısı soru 5 kararıyla uyumlu ajana gönderilir.

**K8 — UI: Settings → Agents (salt tasarım).** `Settings.tsx:75` haritasına `agents` sekmesi eklenir. Liste
`DataTable`, sunucu sayfalı, `storageKey`. Sütunlar: ana bilgisayar/pod (entity bağlantısı), tür, sürüm, ortam,
durum (§S5), konfig (kısa hash + durum), son görülme, pod. Süzgeçler sunucu tarafında (tür, ortam, fleet, durum).
Çekmecede şunlar var: öznitelikler (`KeyValue`), bileşen sağlık ağacı, efektif konfig, uygulanan katmanlar, olay
zaman çizelgesi. Ayrıca "Konfigler" (katman listesi, revizyon farkı, yayın/geri al) ve "Token'lar" alt sekmeleri.
Entity bağlantısı ad eşleştirmesi yapmaz: K8s ajanında `k8s.cluster.name` cluster kaydına `same_as` yoluyla,
`k8s.namespace.name` ve `k8s.pod.name` ise `entity.PodID`'ye çözülür. Windows ajanı `host:<host.name>`'e bağlanır,
ama yalnız entity katmanında o kimlik varsa (24 sa terfi, `hosts.go:12-34`). Yoksa bağlantısız düz metin
gösterilir. Yeni bir `agent` entity tipi Faz 4'e kalır (ilişki `runs_on`); Faz 1'de `entity_id` yalnız
`opamp_agents`'ta tutulur. Viewer listeyi görür (boş ekran yok), yazma admin'dedir.

**K9 — Rotalar.** Rotalar `internal/api/opamp_routes.go` dosyasında, `registerOpampRoutes` ile,
`init()` içinden `registerRoutesExtra("opamp", …)` (`route_registry.go:29`) ile kaydedilir; `api.go`'ya satır
eklenmez. `GET /api/opamp/agents`, `GET /api/opamp/agents/{id}`, `…/{id}/events`, `…/{id}/effective-config`,
`GET /api/opamp/summary` (viewer, `serveCached` 10 sn, anahtar tüm süzgeçlerin fnv'si);
`GET|POST /api/opamp/configs`, `POST /api/opamp/configs/{id}/revisions`, `POST …/{id}/rollback` (admin);
`GET|POST|DELETE /api/admin/opamp/tokens` (admin, düz token yalnız oluşturma yanıtında bir kez);
2a'da eklenenler: `GET /api/opamp/configs/{id}` (viewer), `POST …/configs/preview`, `POST …/configs/{id}/approval|approve|reject`,
`POST /api/opamp/agents/{id}/switch` (admin). Denetim: `opamp.config.publish|rollback|request|reject`;
`POST /api/opamp/agents/{id}/restart` (admin, Faz 4). Protokol ucu `/v1/opamp` yalnız `:4320`'dedir.

**Ölçek [V, Faz 1'de ölçülecek].** 5000 ajan ve 30 sn heartbeat ile toplam yaklaşık 167 mesaj/sn düşer. CH'ye
heartbeat yazılmaz. `last_seen` kovası 5000/300 sn ile yaklaşık 17 satır/sn eder (async insert). Olaylar
değişikliğe bağlıdır. Bağlantı başına bellek gorilla tamponları, iki goroutine ve durumla 30-60 KB arası
tahmin ediliyor; 5000 bağlantı 150-300 MB eder. Pod başına 5000 tavan ve 2 replika ile 10 bin ajana kadar
N+1 kalınır.

## Ortak sözleşme (sahibi bu belge; Windows ajanı ve tüm Collector'lar uyar)

**S1 — Instance UID.** 16 bayt UUIDv7, kanonik 36 karakterlik metin (X1, X5). Ajan ilk kurulumda üretir ve
kalıcı saklar. Supervisor'da depolama dizinindedir (Windows: `%ProgramData%/Otelcol/Supervisor`), extension'da
`instance_uid` ayarındadır, Coremetry ajanında ajanın durum dizinindedir (`%ProgramData%\Coremetry\Agent\state`;
ajanın alt süreç olarak koşturduğu Collector'ın ayrı bir OpAMP kimliği yoktur, host başına tek UID). Sunucu, klon dışında UID üretmez ve değiştirmez. Aynı UID'yi iki canlı ajan
kullanıyorsa sonrakine `AgentIdentification.new_instance_uid` gönderilir ve `duplicate_uid` olayı yazılır. K8s
pod'larında UID pod ömrüne bağlıdır (kalıcı disk yok). Envanter pod başına bir satır tutar ve gruplama iş yükü
entity'si üzerinden yapılır. Çevrimdışı pod satırları 7 gün sonra `forgotten` olarak işaretlenir.

*Yeniden bağlanma mı, klon mu (2026-12-25).* Aradaki aracı (NetScaler, OpenShift Route) bağlantıyı sunucuya haber vermeden
düşürebilir. Ajan bu yüzden WebSocket yükseltmesine ve her HTTP isteğine iki başlık koyar: `Coremetry-Agent-Process` (süreç
başına bir kez üretilen rasgele kimlik) ve `Coremetry-Host-Id` (S2 `host.id`; Windows: MachineGuid, okunamazsa gönderilmez).
Taşıyıcı başlıktır, çünkü opamp-go aynı oturumda yeniden bağlanınca ilk mesajda description göndermez. Başlık göndermeyen
(v0.10.2698–2700 ajanı, düz Collector) yoklamayla ayrılır. Kod: `internal/opamp/opampsrv/claim.go`.

| UID'nin sahibi | Gelen bağlantı | Karar |
|---|---|---|
| 1×heartbeat'ten (30 sn) uzun sessiz ya da `AgentDisconnect` gönderdi | herhangi | devralır |
| son 30 sn'de konuştu | başlık yok | WebSocket: yoklama. HTTP: karşılaştırılmaz, ayrı kayıt |
| son 30 sn'de konuştu | aynı süreç kimliği | yeniden bağlanma: hemen devralır |
| 2 dk'dan sık aralıklarla üst üste 3 kez devralındı | aynı süreç kimliği | yoklama (bellekle kopyalanmış makine olabilir) |
| son 30 sn'de konuştu | süreç farklı, iki makine kimliği de biliniyor ve farklı | klon: yeni UID |
| son 30 sn'de konuştu | süreç farklı, makine aynı ya da bilinmiyor | yoklama (makine ya da servis yeniden başlamış olabilir) |

*Yoklama:* sahibinden tam durum istenir (`ReportFullState`). 10 sn içinde yanıt gelirse iki ajan da canlıdır, gelen yeni UID alır;
gelmezse eski bağlantı ölüdür, gelen devralır. HTTP sahibi yoklanamaz: süreç değişimi kabul edilir ve tam durum yeniden istenir (satır öbür sürecin description'ında kalmasın), eski süreç yeniden sorarsa
ikisi de canlıdır ve sonraki yeni UID alır. Devreden bağlantının geç mesajı ve geç kapanışı satıra yazılmaz.

*Başka pod:* satırı başka pod'da WS ile bağlı görünen ajan burada kaydolursa bu Redis'le duyurulur; eski pod aynı tabloyu uygular,
bağlantısını bırakır ya da klonu bildirir. Bildirim kaybolursa klon ayrılmaz (önceki davranış), ama eski pod'un geç kapanışı yeni
bağlantıyı çevrimdışı göstermez: kopma satırı yazılmadan önce CH'deki sahibine bakılır.

*Kapatma UID ile kaybolmaz:* eski UID'nin yayındaki host katmanında `agent: off` ya da `instrumentation: off` varsa sunucu aynı
gövdeyi yeni UID'nin host katmanı olarak **önce** yayınlar (yazan `coremetry (yeni kimlik)`), sonra yeni UID'yi verir. Yazamazsa yeni
UID de vermez, sonraki mesajda yeniden dener. İkinci onay istenmez: yeni bir karar değil, onaylı kapatmanın sürmesidir;
açmak normal onay yolundan geçer. Kapatmayan host katmanı taşınmaz.

*Kalan sınırlar:* başlıkları silen bir aracıda ajan başlıksız sayılır; başka pod'a bağlanan başlıksız klon ayrılmaz. Yalnız HTTP kullanan, bellekle
kopyalanmış iki makine ayırt edilemez.

**S2 — Agent description öznitelikleri.**

| Tür | Anahtar | Zorunlu | Not |
|---|---|---|---|
| identifying | `service.name` | evet | `otelcol-contrib`, `coremetry-windows-agent` … |
| identifying | `service.version` | evet | ajanın kendi sürümü |
| identifying | `service.instance.id` | hayır (uyarı) | = S1 UID metni beklenir; farklı ya da yoksa `uid_mismatch` uyarısı, bağlantı reddedilmez — kimlik OpAMP `instance_uid`'dir (operatör kararı 2026-12-15: varsayılan extension'da v7 uid ile v4 service.instance.id farklı çıkıyor) |
| non-ident. | `os.type`, `host.arch`, `host.name`, `os.description` | evet | extension varsayılanı (X5) |
| non-ident. | `deployment.environment.name` | **evet** | token kapsamıyla karşılaştırılır (K4) |
| non-ident. | `coremetry.agent.kind` | **evet** | `collector` \| `windows-agent` \| `collector-gateway` |
| non-ident. | `coremetry.fleet` | hayır | şablon seçicisi; küçük harf, `[a-z0-9-]{1,63}` |
| non-ident. | `host.id` | Windows/VM'de evet | semconv `host.id` (Windows: MachineGuid) |
| non-ident. | `k8s.cluster.name`, `k8s.namespace.name`, `k8s.pod.name`, `k8s.pod.uid`, `k8s.node.name` | K8s'te evet | Downward API env'i ve `non_identifying_attributes` |
| non-ident. | `coremetry.package.<ad>.version` | kurulu her paket için | `<ad>` §S6'daki adlar |

Bilinmeyen öznitelikler `description_json`'da olduğu gibi saklanır (invariant 1).

**S3 — Yetenek kümesi.**

| Sınıf | Zorunlu | Olursa kullanılır |
|---|---|---|
| Gözlenen (extension'lı Collector) | ReportsStatus, ReportsEffectiveConfig, ReportsHealth, ReportsHeartbeat | ReportsAvailableComponents |
| Yönetilen (supervisor) | yukarıdakiler + AcceptsRemoteConfig, ReportsRemoteConfig, AcceptsOpAMPConnectionSettings | AcceptsRestartCommand, ReportsOwnMetrics, AcceptsPackages + ReportsPackageStatuses (Faz 3) |
| Yönetilen (Coremetry ajanı; `coremetry.agent.kind=windows-agent`) | ReportsStatus, ReportsEffectiveConfig, ReportsHealth, ReportsHeartbeat, AcceptsRemoteConfig, ReportsRemoteConfig | AcceptsOpAMPConnectionSettings (Faz 4), AcceptsPackages + ReportsPackageStatuses (Faz 3, kendi doğrulayıcısıyla, soru 5); AcceptsRestartCommand ve süreç envanteri §S7'ye bağlı (açık) |

Sınıfı sunucu `coremetry.agent.kind`'dan okur, yetenek bitlerinden tahmin etmez: iki yönetilen sınıfın yetenek kümesi
örtüşür ama remote config gövdeleri farklıdır (§S4). Sunucu yeteneği olmayan bir ajana o mesajı göndermez. `ReportsHeartbeat` ajanına
`heartbeat_interval_seconds=30` önerilir.

**S4 — Remote config şeması.** `AgentConfigMap` anahtarları `NN-<kapsam>-<ad>.yaml` biçimindedir; `NN` iki
haneli sıradır: `10-base-*` şablon, `40-fleet-<fleet>`, `60-service-<service.name>`, `80-host-<host.id|uid>`.
`""` anahtarı kullanılmaz (supervisor onu en sona koyar, X7). `content_type` `text/yaml`. Birleştirmeyi
supervisor yapar (map'ler derin birleşir, listeler değiştirilir). Ajanın yerel dosya sırası şudur: yerel taban,
`$OWN_TELEMETRY_CONFIG`, `$OPAMP_EXTENSION_CONFIG`, `$REMOTE_CONFIG`, ardından yerel `zz-guard.yaml` (OpAMP ve
dışa aktarım uç noktası, remote tarafından ezilemez). `config_hash` = sha256(anahtar sırasıyla
`key \0 content_type \0 body \0` dizisi). Supervisor'da `automatic_config_rollback: true` olur. Boş map
gönderilmez (supervisor boş map gelince Collector'ı durdurur, specification/README.md 478-480).

*Coremetry ajanı sınıfı — S4'ten farklar.* Supervisor sınıfı yukarıdaki gibi kalır; Coremetry ajanına Collector
YAML'ı gönderilmez.
- **Gövde:** niyet belgesi, `content_type` `application/vnd.coremetry.intent+yaml`. Anahtar deseni aynıdır
  (`NN-<kapsam>-<ad>.yaml`, `""` yok). Ajan katmanları anahtar sırasıyla alan düzeyinde birleştirir (sonraki
  kazanır; map'ler derin, listeler değiştirilir) — sunucu yine birleştirmez (K6).
- **Beyaz liste:** alıcılar aç/kapa (hostmetrics, windowsperfcounters, windowseventlog kanalları, iis), toplama
  aralıkları, enstrümantasyon politikası (`instrumentation: auto|off`), süreç/grup hariç tutmaları, `service.name`
  geçersiz kılmaları, ajan kapatma (`agent: on|off`). Listede olmayan anahtar ya da tip hatası tüm belgeyi
  geçersiz kılar (kısmi uygulama yok). Dışa aktarım uç noktası, proxy, CA yolu ve OpAMP bağlantısı niyette
  **yoktur**; ajanın yerel yapılandırmasında kalır (supervisor sınıfındaki `zz-guard.yaml`'ın karşılığı).
- **Üretim:** ajan Collector YAML'ını kendi beyaz listeli şablonundan üretir ve `otelcol validate` ile doğrular.
  Supervisor'daki dosya sırası (`$OWN_TELEMETRY_CONFIG` …) bu sınıfta yoktur.
- **Hash'ler:** `config_hash` (desired) aynı formülle niyet map'i üzerinden hesaplanır. `EffectiveConfig` ajanın
  ürettiği Collector YAML'ıdır; `effective_hash` onun hash'idir. `RemoteConfigStatus` supervisor sınıfıyla aynı
  alanları taşır (`last_remote_config_hash`, `status`, `error_message`).
- **Geri dönüş:** `automatic_config_rollback` yerine ajanın kendi geri dönüşü: doğrulama ya da uygulamadan sonra
  2 dk içinde sağlık başarısızsa son iyi üretime döner ve `FAILED` + neden bildirir; `effective_hash` son iyi
  üretimi gösterir. UI'da "geri döndü" (§S5 Konfig hatası).
- **Boş map** gönderilmez (aynı kural). Ajan kapatma `agent: off` ile açıkça istenir, boş map'le değil.
- **Uzaktan kapatma:** `instrumentation: off` ajanın yaptığı tüm enjeksiyonları geri alır, `agent: off` ayrıca
  Collector'ı durdurur; host, ortam ya da fleet kapsamındaki bir katmanla verilir. Ayrıntı ve yerel yollar
  `windows-agent-design.md` K13 (operatör gereksinimi, 2026-12-15).

**S4 — Niyet belgesi: alan sözleşmesi (kesin adlar, 2026-12-25).** Sunucu (`internal/opamp/intent.go`) ve ajan
(`hostagent/`) aynı tabloyu uygular; ikisinin testi de aşağıdaki `intent-cases` bloğunu bu dosyadan okur.

| Alan | Tip / değer | Kural | Yoksa |
|---|---|---|---|
| `agent` | `on` \| `off` | `off`: Collector durur, enjeksiyonlar geri alınır, ajan bağlı kalır | `on` |
| `instrumentation` | `auto` \| `off` | `off`: enjeksiyonlar geri alınır | `auto` |
| `collection_interval` | metin `^[1-9][0-9]{0,3}(s\|m\|h)$` | 10 sn – 1 sa (uçlar dahil); hostmetrics, windowsperfcounters ve iis için ortak | yerel yapılandırma |
| `receivers.hostmetrics` | `on` \| `off` | | yerel yapılandırma |
| `receivers.windowsperfcounters` | `on` \| `off` | | yerel yapılandırma |
| `receivers.iis` | `on` \| `off` | `auto` yalnız yerel yapılandırmada vardır | yerel yapılandırma |
| `receivers.windowseventlog` | kanal adı listesi | en çok 32; `^[A-Za-z0-9][A-Za-z0-9 ._/()-]{0,254}$`; büyük/küçük harf ayrımsız tekrar yok; `[]` = kapalı | yerel yapılandırma |
| `exclude` | `process_key` listesi | en çok 500; `^(iis\|svc\|proc):[^*[:cntrl:]]{1,256}\*?$`; sondaki tek `*` grup demektir; eşleşme harf ayrımsız | hariç tutma yok |
| `service_names` | `process_key` → `service.name` | en çok 500; anahtar yukarıdaki desen, `*` yok; değer `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` | geçersiz kılma yok |

Belge kuralları: tek YAML belgesi, UTF-8, en çok 64 KiB; kök bir map'tir ve en az bir alan içerir. Bilinmeyen anahtar
(her düzeyde), yinelenen anahtar, `null` değer, yanlış tip (`true`, `1`, tırnaksız sayı dahil), YAML çapası / takma adı ya da
ikinci belge bütün niyeti geçersiz kılar. `on`/`off` YAML 1.2 metnidir, bool değildir. Boş `receivers: {}` geçerli,
etkisizdir. Birleştirme: anahtar sırasıyla, `receivers` ve `service_names` derin; `exclude` ve `windowseventlog` son katmanınki.
`agent: off` uygulanınca kök sağlık `healthy=true` kalır (istenen durum), Collector bileşeni durumunu `disabled` bildirir.
Geçersiz niyette ajan çalışanı değiştirmez, `FAILED` + neden bildirir. Uygulama başlarken `APPLYING`, bitince `APPLIED`.
Aynı `config_hash` yeniden gelirse ajan yeniden uygulamaz, son durumunu bir kez daha gönderir (cevap kaybolmuştur). Yeniden
başlayan ajan son iyi hash'i `APPLIED` bildirir (yoksa boş hash, `UNSET`); sunucu istenen hash'i yine sunar ve ayar bir kez daha denenir.
Neden host'taysa ajan 5 dk'da bir kendisi dener ve `FAILED` sonradan `APPLIED`'a dönebilir.

Anahtarlar bu sınıfta: `10-base-<ad>.yaml`, `20-env-<ortam>.yaml`, `40-fleet-<fleet>.yaml`, `80-host-<instance_uid>.yaml`
(`<ad>` `[a-z0-9-]{1,63}`; ortam adı küçük harfe çevrilir, diğer karakterler `-` olur). `20-env` K13'ün "ortam" kapsamı için eklendi.
`60-service` bu sınıfta kullanılmaz (`service.name` her ajanda aynıdır). Ajan anahtarın kapsamına bakmaz, yalnız sıralar.
Son katman da kalkınca boş map yerine `00-base-default.yaml` gövdesi gider: `agent: on` + `instrumentation: auto`.
Hiç konfig almamış, hiçbir katmanın da eşleşmediği ajana hiçbir şey gönderilmez.

```intent-cases
{"name":"tam belge","ok":true,"body":"agent: on\ninstrumentation: auto\ncollection_interval: 30s\nreceivers:\n  hostmetrics: on\n  windowsperfcounters: off\n  iis: on\n  windowseventlog: [Application, System]\nexclude: ['iis:DefaultAppPool', 'svc:Legacy*']\nservice_names:\n  'svc:OrderService': order-service\n"}
{"name":"varsayılan niyet","ok":true,"body":"agent: on\ninstrumentation: auto\n"}
{"name":"ajan kapalı","ok":true,"body":"agent: off\n"}
{"name":"olay günlüğü kapalı","ok":true,"body":"receivers:\n  windowseventlog: []\n"}
{"name":"boş receivers","ok":true,"body":"receivers: {}\n"}
{"name":"tırnaklı on","ok":true,"body":"agent: \"on\"\n"}
{"name":"aralık alt uç","ok":true,"body":"collection_interval: 10s\n"}
{"name":"aralık üst uç","ok":true,"body":"collection_interval: 1h\n"}
{"name":"aralık çok kısa","ok":false,"body":"collection_interval: 9s\n"}
{"name":"aralık çok uzun","ok":false,"body":"collection_interval: 61m\n"}
{"name":"aralık birimsiz","ok":false,"body":"collection_interval: 60\n"}
{"name":"aralık bileşik","ok":false,"body":"collection_interval: 1m30s\n"}
{"name":"boş gövde","ok":false,"body":""}
{"name":"boş map","ok":false,"body":"{}\n"}
{"name":"kök liste","ok":false,"body":"- agent\n"}
{"name":"bilinmeyen kök anahtar","ok":false,"body":"agent: on\nexporters: {}\n"}
{"name":"dışa aktarım ucu niyette yok","ok":false,"body":"gateway:\n  endpoint: example.invalid:4317\n"}
{"name":"bilinmeyen alıcı","ok":false,"body":"receivers:\n  filelog: on\n"}
{"name":"bool","ok":false,"body":"agent: true\n"}
{"name":"null","ok":false,"body":"agent:\n"}
{"name":"büyük harf","ok":false,"body":"agent: On\n"}
{"name":"iis auto niyette yok","ok":false,"body":"receivers:\n  iis: auto\n"}
{"name":"instrumentation on yok","ok":false,"body":"instrumentation: on\n"}
{"name":"yinelenen anahtar","ok":false,"body":"agent: on\nagent: off\n"}
{"name":"ikinci belge","ok":false,"body":"agent: on\n---\nagent: off\n"}
{"name":"çapa ve takma ad","ok":false,"body":"exclude: &x ['svc:A']\nreceivers:\n  windowseventlog: *x\n"}
{"name":"kanal metin","ok":false,"body":"receivers:\n  windowseventlog: Application\n"}
{"name":"kanal tekrarı","ok":false,"body":"receivers:\n  windowseventlog: [System, system]\n"}
{"name":"kanal enjeksiyonu","ok":false,"body":"receivers:\n  windowseventlog: [\"System\\nexporters:\"]\n"}
{"name":"kanal ${env}","ok":false,"body":"receivers:\n  windowseventlog: ['${env:SECRET}']\n"}
{"name":"kanal sayı","ok":false,"body":"receivers:\n  windowseventlog: [1]\n"}
{"name":"exclude öneksiz","ok":false,"body":"exclude: ['DefaultAppPool']\n"}
{"name":"exclude ortada yıldız","ok":false,"body":"exclude: ['svc:A*B']\n"}
{"name":"exclude yalnız yıldız","ok":false,"body":"exclude: ['svc:*']\n"}
{"name":"service_names yıldızlı","ok":false,"body":"service_names:\n  'svc:A*': a\n"}
{"name":"service_names boş ad","ok":false,"body":"service_names:\n  'svc:A': ''\n"}
{"name":"service_names boşluklu ad","ok":false,"body":"service_names:\n  'svc:A': 'order service'\n"}
```

**S5 — Sağlık modeli.** Ham veriler `ComponentHealth` (kök `healthy`, `last_error`, `component_health_map`),
`RemoteConfigStatus` ve bağlantıdır. UI'daki tek durum şu öncelikle türetilir: **Çevrimdışı** (bağlantı yok ve
`last_seen > 3×heartbeat`) > **Konfig hatası** (FAILED ya da "geri döndü") > **Sağlıksız** (`healthy=false`) >
**Uyguluyor** (APPLYING, 5 dk'dan kısa) > **Sağlıklı** > **Bilinmiyor** (ReportsHealth yok). Saf fonksiyon
`internal/opamp/health.go` içindedir; tablo testi zorunludur. Coremetry ajanı aynı modele uyar: alt süreç
Collector `component_health_map`'te bir bileşen olarak, kendi geri dönüşü "geri döndü" olarak (FAILED) görünür.

**S6 — Paket adları.** `otelcol` (Collector ikilisi), `dotnet-autoinstrumentation`, `java-agent`,
`coremetry-windows-agent`. Sürüm SemVer, `v` öneki yok. Platform `windows-amd64|linux-amd64|linux-arm64`.
`content_hash` sha256 olur; imza biçimi soru 5 kararıyla belirlenir. Bu adlar paket adıdır; ikili ve Windows
servis adı `coremetry-agent` paket adı olarak kullanılmaz.

**S7 — Coremetry ajanı: süreç envanteri ve restart kapsamı (AÇIK, karar yok).** Bekleyen: 2a / Windows Faz 3.
- *Envanter taşıyıcısı* (`process_key`, runtime, bitlik, önerilen ad, durum + neden kodu; Windows belgesi K6):
  (a) OpAMP `CustomMessage`, yetenek `com.coremetry.process-inventory` (spec'te Development, X2); (b) non-identifying
  öznitelikler (boyut ve kardinalite sorunu, description her değişimde yeniden yazılır); (c) OTLP üzerinden
  log/metrik olarak telemetri yolu (OpAMP dışı, kimlik eşlemesi `host.id` ile); (d) ayrı HTTP rapor ucu.
- *Restart kapsamı:* (a) `AcceptsRestartCommand` hiç bildirilmez; (b) yalnız ajanın kendi Collector alt sürecini
  yeniden başlatır; (c) ajan servisinin kendisini yeniden başlatır. Hiçbir seçenekte uygulama süreci yeniden
  başlatılmaz (Windows belgesi K4).

### Windows ajanı için notlar

- OpAMP veri modelini kendi belgende tanımlama. S1-S6'ya atıf ver; çelişki görürsen kendi açık sorun olarak yaz.
- `coremetry.agent.kind=windows-agent`, `host.id` (MachineGuid), `deployment.environment.name` ve kurulu her paket
  için `coremetry.package.<ad>.version` göndermek zorunlu. `coremetry.fleet` önerilir.
- Windows ajanı opampsupervisor kullanmaz; kendi Go supervisor'ı ve opamp-go istemcisiyle **Coremetry ajanı**
  sınıfındadır (§S3, §S4 "Coremetry ajanı", §S7). Supervisor sınıfının kuralları (dosya sırası, `zz-guard.yaml`,
  `automatic_config_rollback`) ona uygulanmaz.
- `AcceptsPackages` Faz 3'e kadar yok (X6, X9). .NET ve Java ajan güncellemesi ajan belgesindeki yerel
  güncelleyicinin işi. Sunucu yalnız sapmayı gösterir.
- Taşıma `wss://<opamp-uç>/v1/opamp`; WS kesilirse `http` ve 30 sn. Token `Authorization: Bearer cma_…`,
  ajanın yerel yapılandırmasında env ya da dosya referansıyla verilir, düz metin olarak yazılmaz.

## Kapsam dışı

- .NET profiler çakışması (Dynatrace ile birlikte çalışma), Windows build, imzalama ve CI: kardeş belgenin konusu.
- OpenTelemetry Operator OpAMP Bridge ile CR yazımı: Soru 1'in cevabı "OpAMP yazsın" olursa ayrı bir audit gerekir
  (bridge'in kararlılığı **doğrulanmadı**).
- Collector'ın kendi telemetrisini OpAMP üzerinden bağlamak (`ReportsOwn*` → `ConnectionSettingsOffers.own_*`):
  mevcut OTLP uçları yetiyor, Faz 4.
- Sunucu tarafı `otelcol validate`: confmap ve bileşen kümesi bağımlılığı getiriyor; Faz 2b'de değerlendirilir.

## Dilim planı

| # | Kapsam | Giriş ölçütü | Çıkış (kabul) ölçütü | Koruma | Risk |
|---|---|---|---|---|---|
| 1a | `internal/opamp` çekirdeği: description→satır eşleme, UID ayrıştırma, sağlık türetme (S5), `cma_` doğrulayıcı; CH DDL (`opamp_agents`, `opamp_agent_events`, `opamp_config_blobs`, `opamp_agent_tokens`) | Soru 2, 4, 7 cevaplı | `/tdd` ile saf fonksiyonların tablo testleri yeşil; `chsmoke` tabloları kuruyor; küme kipinde ertelenen DDL'de sunucu 503 dönüyor (test) | `partition_dedup_test` taraması; hash parite testi | Düşük |
| 1b | `opamp` rolü + `:4320` dinleyici + opamp-go `Attach`; pub/sub, pod kirası, süpürücü lider | 1a | Yerel yığında extension'lı `otelcol-contrib` ve `opampsupervisor` bağlanıyor, envanter 10 sn içinde dolu; kopma 1 sn'de görünür; pod öldürülünce ≤ 60 sn'de çevrimdışı; iptal edilen token 1 sn'de kopuyor; opamp-go istemcisiyle 5000 sahte ajan tek pod'da: bellek, CPU ve CH satır/sn ölçülüp belgeye yazılıyor; `parseRunModeValue` testi `opamp`'ı kapsıyor | `main_test.go` rol tablosu; `TestMuxRoutePatterns` | Orta (yeni rol) |
| 1c | Chart: `roles.opamp`, Service 4320, Route (zaman aşımı notu), PDB | 1b | `helm template` iki kipte; rollout sırasında 5000 sahte ajanın hepsi ≤ 2 dk'da geri bağlanıyor, 503 Retry-After gözleniyor | `/helm-chart-coremetry` kontrol listesi | Orta |
| 1d | API (K9, okuma ve token) + Settings → Agents (liste, çekmece, token'lar) | 1b | `TestApiGoDoesNotGrow` yeşil; viewer okuyor, admin token oluşturup iptal ediyor ve denetim satırı düşüyor; her sekmenin ekran görüntüsü | cache key testi; `tableUnityRatchet` | Düşük |
| 2a | Konfig katmanları + revizyonlar + yayın/geri al + push/uzlaştırma + RemoteConfigStatus geri bildirimi | 1d, soru 1 | Supervisor katmanlı konfigi uyguluyor, APPLIED ve hash eşleşiyor; bozuk YAML FAILED + hata metni UI'da; geri al bir push ile önceki hash'e dönüyor; yayın anında pod öldürülünce ajan yeniden bağlanıp konfigi alıyor; Redis kapalıyken ≤ 60 sn'de yakınsıyor; Coremetry ajanı niyet katmanlarını uygulayıp effective hash bildiriyor, beyaz liste dışı niyet FAILED oluyor; host/ortam/fleet kapsamlı `instrumentation: off` 60 sn içinde ajana ulaşıyor | `config_hash` altın testi | Orta-yüksek (prod telemetri yolu) |
| 2b | Kanarya (ilk %N), "N ajan etkilenecek" önizlemesi, prod ikinci onay (soru 6'ya göre) | 2a | Kanarya hata verince kalan dalga durdurulup olay yazılıyor | — | Orta |
| 3 | `opamp_packages` kataloğu, istenen sürüm ve sapma; koşullu `PackagesAvailable` | 2a, soru 5 | Sapma listesi doğru; uyumsuz doğrulayıcılı ajana paket gönderilmiyor (test) | — | Orta |
| 4 | Ajan başına kimlik bilgisi rotasyonu, restart komutu, `agent` entity tipi | 3, soru 2 | Rotasyonda kesinti yok; K4 test listesi yazılmış | K4 testleri | Orta |

Sıra bağımlılığı: 1a → 1b → (1c ∥ 1d) → 2a → 2b → 3 → 4. Her dilim tek sürümdür.

**Dilim durumu (2026-12-25).** 1a, 1b, 1c, 1d: çıktı. 2a ve 2b'nin önizleme + ikinci onay parçası: kod dalda, sürüm yok.

- Hedef yalnız Coremetry ajanıdır (`windows-agent`). 2a satırındaki supervisor'lı Collector ölçütleri bu yüzden
  **karşılanmadı**; o sınıf ayrı bir dilim ister (gövde Collector YAML'ı, `60-service` katmanı, kimlik bilgisi taşıma riski).
- Gerçek ikiliyle denendi (macOS'ta `coremetry-agent run` + sahte Collector, yerel ClickHouse, Redis yok): `all` modunda yayın
  ajana 0,5 sn'de; ayrık `api` + `opamp` rolünde 19 sn'de; `opamp` süreci yayın öncesi `kill -9` edilince yeniden başlayan
  sürece bağlanan ajan yeni konfigi alıyor. `APPLIED` ajanın 2 dakikalık deneme penceresinden sonra gelir.
- Denenmedi: gerçek Redis ile iki pod arasında itme (yalnız bellek içi pub/sub testi), gerçek Windows sunucusu, küme kipi.
- Kalan 2b: kanarya. Kalan K9: `effective-config` rotası (Collector konfigi sır taşıyabilir, önce maskeleme kararı).

## Operatör kararları

1. **OpenShift Collector'larında konfig sahibi kim?** (a) GitOps/Helm kalır, OpAMP yalnız gözler; (b) OpAMP Bridge
   ile OpAMP yazar; (c) gateway Collector'lar supervisor'a geçer, DaemonSet'ler gözlenir. **KARAR (operatör,
   2026-12-15): (a) — konfig GitOps'ta kalır, OpAMP OpenShift'te yalnız envanter / sağlık / etkin konfig gözler.** Extension
   remote config almıyor (X5) ve iki kaynak birbiriyle yarışır. Bekleyen: 2a'nın hedef kümesi.
2. **Ajan kimlik doğrulama politikası.** ~~(a) kapsamlı kayıt token'ı + kenarda TLS; (b) iç CA ile mTLS; (c) (a) şimdi,
   (b) Faz 4.~~ **KARAR (operatör, 2026-12-15): (a), mTLS yok** — "Collector'ları biz yönetiyoruz". Kapsamlı `cma_`
   token + kenarda TLS kalıcı model; Faz 4'ten mTLS çıktı.
3. **Ağ yolu.** Windows sunuculardan ve diğer kümelerden yeni bir `opamp` Route hostname'ine 443 üzerinden
   WebSocket açılabiliyor mu, yoksa arada WS'yi kesen bir proxy/F5 var mı? (a) Yeni hostname + WS; (b) mevcut OTLP
   hostname'inde path; (c) yalnız HTTP poll. **Öneri: (a), WS kesilen segmentte (c).** Bekleyen: 1c.
4. **Ortam kapsamı.** (a) Her Coremetry kurulumu yalnız kendi ortamının ajanlarını yönetir (prep→prep,
   prod→prod), int/uat ajanları prep'e bağlanır; (b) prod tek yönetim düzlemi olur; (c) (a) ama int/uat yönetilmez.
   **KARAR (operatör, 2026-12-15): (a).** Token kapsamı `env` ile zorlanır.
5. **Paket imzası ve anahtar sahipliği.** Supervisor yalnız Sigstore keyless doğruluyor ve açılışta TUF kökünü
   internetten alıyor (X9; çevrimdışı kök **doğrulanmadı**). (a) Bankanın iç imza altyapısı (Authenticode/GPG)
   + ajan tarafında kendi doğrulayıcı, supervisor paketleri kapalı; (b) iç Sigstore kurulumu; (c) imzasız, yalnız
   sha256 (önerilmez). **Öneri: (a).** Bekleyen: 3.
6. **Konfig yayın onayı.** (a) Tek admin; (b) prod'da ikinci kişi onayı (mevcut onay jetonu deseni,
   `internal/auth/approval_token.go:3-11`); (c) değişiklik kaydı numarası zorunlu. **Öneri: (b) + isteğe bağlı
   (c) alanı.** Operatör kararı hâlâ **AÇIK**; 2a öneri (b)'yi temkinli varsayılan olarak uygular: ortamı üretim olan ya da
   ortamı boş bırakılan (dolayısıyla üretime ulaşabilen) her katman ikinci bir yöneticinin onayını bekler, tek host
   kapatması dahil. Karar değişirse tek yer: `opamp.NeedsSecondApproval` (`internal/opamp/layers.go`).
7. **Ölçek ve saklama.** Hedef ajan sayısı (≤ 5k / ≤ 20k / daha fazla) ve olay geçmişi saklaması (30 / 90 /
   400 gün, denetim gereği). **KARAR (operatör, 2026-12-15): ≤ 20k tasarım hedefi, 90 gün.** Bekleyen: 1c replika sayısı.

**Uzlaştırma (operatör onayı, 2026-12-15):** (1) paket adlarında §S6 adları geçerli, Windows belgesi onlara
uyar; (2) ikinci yönetilen sınıf "Coremetry ajanı" eklendi (§S3, §S4, §S7). Süreç envanteri ve restart kapsamı
açık kaldı (§S7).

## Doğrulanmamış noktalar

- OpenShift HAProxy WS tunnel zaman aşımı varsayılanı (K2): Route annotation'ıyla ve 1c ölçümüyle kapatılacak.
- opamp-go istemcisinin yeniden bağlanma geri çekilmesi ve jitter'ı (K2 fırtına varsayımı): 1b yük testi.
- Supervisor'ın resmî Windows servis kurulumu ya da MSI'ı (X8): kardeş belgeye devredildi.
- Sigstore TUF kökünün çevrimdışı verilebilmesi (X9): soru 5.
- OpAMP Bridge kararlılığı: kapsam dışı, soru 1 (b) seçilirse.
- Bağlantı başı bellek ve pod tavanı sayıları [V]: 1b ölçümü.

## Bayat satırlar

- Brif ("internal/auth'ta test yok") → `internal/auth/*_test.go` 15 dosya; boşluk yalnız
  `auth.go:381` `Authenticate`, `auth.go:582` `tokenFromRequest` ve `trustedHeaderClaims` için paket içi test.
