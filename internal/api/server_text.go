package api

// server_text.go — sunucu metinlerinin dil anahtarı (docs/i18n/server-text-design.md).
//
// Sunucunun operatöre yazdığı Türkçe cümle DEĞİŞMEZ ve sözleşme olmaya devam
// eder. Yanına EK bir alan gider: `error` → `errorMsg`, `note` → `noteMsg`,
// `reason` → `reasonMsg` … ({k, a} = chstore.StdMsg). İngilizce arayüz metni
// katalogdan (`std.m.<k>`) çizer, Türkçe arayüz sunucu metnini aynen gösterir.
// Sunucuya dil gelmez; önbellek anahtarları değişmez.
//
// Neden kayıt tablosu: cümleler onlarca handler'da, vmetrics / forecast /
// logql gibi `api`yi göremeyen paketlerde ve sarılmış hatalarda (%w) üretilir.
// Tablo cümlenin BİÇİMİNİ tek yerde tutar; anahtar yanıtın yazıldığı yerde
// bulunur. Cümle değişip tablo unutulursa server_text_test.go kırılır (her
// parça Go kaynağında aranır); üründe sonuç yalnız eski hâl olur: anahtar
// yok → Türkçe metin.
//
// Biçim: ‹ad› = ham argüman. Adı M ile biten argüman iç cümledir (o da
// tablodan çözülür). ‹cls› = tek sözcük (sınıf ya da parametre adı). ‹x› =
// dış hata: tanınan bir cümleyse çevrilir ("xM" gider), değilse ham kalır;
// tanınmayan Türkçe metin taşıyorsa bütün cümle anahtarsız kalır.
//
// Kapsam dışı: CoSRE, MCP, yönetim ekranları, bildirim. Hata yazıcıları ortak
// olduğu için bu uçlar da genel bir cümlede (geçersiz JSON …) anahtar alabilir;
// CoSRE yollarında Türkçe metni istemci korur (serverText.ts isCosrePath).

import (
	"regexp"
	"strings"
	"sync"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

type serverTextDef struct{ K, T string }

// serverTextDefs — sıra önemli: dar biçim geniş olandan önce.
var serverTextDefs = []serverTextDef{
	// ── genel istek hataları ──
	{"err.badJson", "geçersiz JSON: ‹d›"},
	{"err.badBody", "geçersiz gövde"},
	{"err.fromBeforeTo", "from, to'dan önce olmalı"},
	{"err.fromRequired", "from zorunlu ve to'dan önce olmalı"},
	{"err.serviceRequired", "service gerekli"},
	{"err.serviceName", "servis adı zorunlu"},
	{"err.codeLinkParams", "service ve class ya da file zorunlu"},
	{"err.logBackendOff", "log arka ucu yapılandırılmamış"},
	{"err.logBackendNone", "log arka ucu yok"},
	{"err.clusterMax", "cluster en çok ‹n› karakter"},
	{"err.envClusterMax", "env/cluster en çok ‹n› karakter"},
	{"err.podParam", "pod parametresi geçersiz"},
	{"err.groupParam", "group geçersiz"},
	{"err.toAfterFrom", "to from'dan sonra olmalı"},
	{"err.unixNs", "‹p› unix-ns tamsayı olmalı: ‹v›"},
	{"err.eventMissing", "bu olay için kayıt yok"},
	{"err.windowMaxHours", "pencere en çok ‹n› saat"},
	// ── metrik kaynağı ──
	{"err.vmNotConfigured", "‹p›=vm — VictoriaMetrics yapılandırılmamış (Settings → Metrik backend'i: bir base URL girin)"},
	{"err.metricSource", "‹p›=‹v› geçersiz — beklenen \"vm\" veya \"ch\""},
	{"err.vmOnly", "yalnız VictoriaMetrics kaynağında (metricsrc=vm)"},
	{"err.rank", "rank=‹v› geçersiz — avg, max ya da last"},
	{"err.metricName", "name (metrik adı) parametresi zorunlu"},
	{"err.labelParam", "label parametresi geçerli bir etiket adı olmalı"},
	{"err.focusLabel", "focusLabel geçerli bir etiket adı olmalı"},
	{"err.matchName", "match bir metrik adı içermeli (ör. http_server_request_duration_seconds_count{…} ya da {__name__=\"…\"})"},
	{"err.starMax", "en çok 50 sorgu yıldızlanır"},
	{"err.queryMax", "q 8 KiB sınırını aşıyor"},
	{"err.unfilteredBuckets", "‹classM› sorgusu servis ya da etiket filtresi olmadan bu VictoriaMetrics kurulumunda tüm kova serilerini taratır — sorguya bir servis ya da etiket filtresi ekleyin. Devredeki koruma: “Filtresiz yüzdeliklere izin ver” KAPALI (Settings → Metrik okuma backend’i); korumayı oradan açarak bu sorguyu olduğu gibi çalıştırabilirsiniz."},
	{"class.percentile", "Yüzdelik (p50/p95/p99)"},
	{"class.heatmap", "Histogram ısı haritası"},
	{"class.avg", "Histogram ailesinde avg"},
	{"err.podListMax", "pod listesi seçici tavanını (‹n› karakter) aşıyor"},
	{"err.thanosTimeout", "‹c›: Thanos ‹n› sn içinde yanıt vermedi (zaman aşımı)"},
	// ── alarm kuralı, anomali, problem ──
	{"err.ruleSeriesArgs", "kural, service ve metric zorunlu"},
	{"err.alertSourceArgs", "service ve metric zorunlu (kural servis başına değerlendirilir)"},
	{"err.noSeries", "bu metrik için dizi yok"},
	{"err.verdictAnomaly", "verdict 'anomaly' ya da 'not_anomaly' olmalı"},
	{"err.mlSeriesArgs", "detector, service ve code zorunlu"},
	{"err.noteToken", "not jetonu geçersiz ya da süresi dolmuş — soruyu yeniden sorun"},
	{"err.problemId", "problem id gerekli"},
	{"err.problemIdBad", "geçersiz problem kimliği"},
	{"err.problemMissing", "problem bulunamadı"},
	{"err.rcText", "kök neden metni zorunlu"},
	{"err.rcTextMax", "metin en çok ‹n› bayt"},
	{"err.rcCulprit", "suçlu bileşen tek satır, en çok ‹n› karakter"},
	{"err.rcLink", "bağlantı http(s) adresi olmalı (en çok ‹n› karakter)"},
	{"err.verdictCap", "karar tavanı doldu (5000 imza) — eski kararları kaldırın"},
	{"err.bulkIds", "ids ya da fingerprints gerekli"},
	{"err.bulkMax", "en çok 300 kayıt"},
	{"err.fingerprint", "fingerprint gerekli"},
	// ── pano, rollout, entity ──
	{"err.id128", "id 1-128 karakter olmalı"},
	{"err.templateMissing", "şablon bulunamadı"},
	{"err.rolloutArgs", "cluster, workload, revision ve startedAt (ms) zorunlu"},
	{"err.clusterParam", "cluster parametresi zorunlu (Remote Cluster id ya da adı)"},
	{"err.entityId", "geçersiz entity id"},
	{"err.podOnly", "yalnız pod varlıkları için"},
	{"err.podEntityId", "pod entity id gerekli"},
	{"err.clusterMissing", "cluster kaydı yok"},
	{"err.nodeNsEntityId", "node ya da namespace entity id gerekli"},
	{"err.pathHints", "en çok 200 ipucu"},
	// ── log, trace, messaging ──
	{"err.logScopeParam", "service ya da team parametresi zorunlu (kapsamsız filo taraması yok)"},
	{"err.logRef", "ref = <index>/<_id> gerekli"},
	{"err.logRowFull", "bu log arka ucu satırı tam döner; doküman okuması gerekmez"},
	{"err.logScope", "geçersiz kapsam (scope=mine | all)"},
	{"err.logScopeUnresolved", "kapsam çözülemedi (‹r›) — bir servis seçin"},
	{"err.logTeam", "geçersiz takım değeri"},
	{"err.cmpRange", "karşılaştırma aralığı gerekli (bfrom, bto)"},
	{"err.cmpRangeEmpty", "karşılaştırma aralığı ters ya da boş"},
	{"err.cmpRangeMax", "karşılaştırma aralığı en çok 31 gün"},
	{"err.traceHist", "traces histogram yalnız Errors + span-düzeyi çip, Errors + yalnız servis / ortam / küme ya da servis + ≥2 çip (Errors kapalı) içindir (arama / süre / services / traceId / NOT HAS yok; çipsiz Errors'ta Root yok); diğer hâller /api/spans/metric-batch"},
	{"err.traceNavStep", "service ve name gerekli (≤‹n› bayt)"},
	{"err.kafkaLabel", "label parametresi geçersiz: topic | client_id"},
	{"err.kafkaQ", "q en çok ‹n› karakter"},
	{"err.kafkaFilter", "süzgeç değeri en çok ‹n› karakter"},
	{"err.kafkaFilters", "topicFilter / clientFilter en çok ‹n› karakter"},
	{"err.kafkaScopeEmpty", "kapsam boş: bu topic için üretici/tüketici servisi yok (span ve topic etiketli metrik)"},
	{"err.kafkaView", "view parametresi geçersiz: toplam | pod"},
	// ── log sorgusu sözdizimi ──
	{"lq.esPos", "Sorgu sözdizimi hatalı (‹n›. karakter). Elasticsearch sorguyu ayrıştıramadı."},
	{"lq.es", "Sorgu sözdizimi hatalı. Elasticsearch sorguyu ayrıştıramadı."},
	{"lq.syntax", "sorgu sözdizimi (konum ‹n›): ‹dM›"},
	{"lq.quote", "kapanmamış tırnak"},
	{"lq.emptyParen", "boş parantez"},
	{"lq.star", "tek başına '*' anlamsız"},
	{"lq.exists", "_exists_: sonrasında alan adı bekleniyordu"},
	{"lq.rangeLow", "aralık alt sınırı bekleniyordu"},
	{"lq.rangeHigh", "aralık üst sınırı bekleniyordu"},
	{"lq.nestedField", "alan içinde alan: '‹f›:'"},
	{"lq.fieldValueGot", "'‹f›:' sonrasında değer bekleniyordu, ‹tM› geldi"},
	{"lq.fieldValue", "'‹f›' sonrasında değer bekleniyordu"},
	{"lq.noExprAfter", "'‹f›' sonrasında ifade yok"},
	{"lq.close", "')' bekleniyordu, ‹tM› geldi"},
	{"lq.exprEnd", "ifade bekleniyordu, sorgu bitti"},
	{"lq.to", "'TO' bekleniyordu"},
	{"lq.rangeClose", "']' ya da '}' bekleniyordu"},
	{"lq.badChar", "beklenmeyen karakter ‹c›"},
	{"lq.unexpected", "beklenmeyen ‹tM›"},
	{"lq.tok.end", "sorgu sonu"},
	{"lq.tok.range", "aralık ayracı"},
	{"lq.tok.phrase", "tırnaklı ifade"},
	{"lq.tok.field", "alan '‹f›:'"},
	{"lq.tok.term", "terim '‹f›'"},
	{"lq.tok.sign", "'‹f›'"},
	{"lq.emptyParenHint", "Boş parantez. İçine bir ifade yazın ya da () silin."},
	{"lq.extraParen", "Fazladan ). Bu ) karakterini silin ya da öncesine ( ekleyin."},
	{"lq.extraClose", "Fazladan ‹c›. Aralığı [ ile açın ya da bu karakteri silin."},
	{"lq.quoteOpen", "\" kapatılmamış. Sonuna \" ekleyin."},
	{"lq.unclosed", "‹c› kapatılmamış. ‹hM›"},
	{"lq.hint.paren", "Sonuna ) ekleyin."},
	{"lq.hint.bracket", "Aralığı ] ya da } ile kapatın."},
	{"lq.hint.brace", "Aralığı } ya da ] ile kapatın."},
	{"lq.opStart", "Sorgu ‹op› ile başlıyor. Önüne bir terim ekleyin ya da ‹op2› kelimesini silin."},
	{"lq.opEnd", "Sorgu ‹op› ile bitiyor. Sonuna bir terim ekleyin ya da ‹op2› kelimesini silin."},
	{"lq.opTwice", "Art arda iki operatör (‹ops›). Birini silin."},
	{"lq.opParen", "‹op› sonrasında ifade yok. ) önüne bir terim ekleyin ya da ‹op2› kelimesini silin."},
	{"lq.sortMax", "En çok ‹n› sıralama anahtarı seçilebilir."},
	{"lq.sortField", "Sıralama alanı adı geçersiz."},
	{"lq.sortDir", "Sıralama yönü asc ya da desc olmalı."},
	{"lq.sortTwice", "Aynı alan iki kez sıralanamaz."},
	{"lq.unsortable", "“‹f›” alanına göre sıralanamaz."},
	{"lq.sortCH", "ClickHouse log arka ucunda yalnız Time, service ve level sıralanır."},
	{"lq.sortDocValues", "Alanın doc_values'u kapalı."},
	{"lq.sortText", "Metin (text) alanı; keyword alt alanı yok."},
	{"lq.sortType", "Alan tipi (‹t›) sıralanamaz."},
	{"lq.sortNoField", "Bu arka uçta alan yapılandırılmamış."},
	{"lq.sortUnmapped", "Alan son 24 saatin indeks eşlemesinde yok."},
	// ── trace dış bağlantı kimliği ──
	{"tl.noSpan", "trace'te span yok — kimlik çözümlenemedi"},
	{"tl.logOff", "log arka ucu yapılandırılmamış — kimlik span attribute'larından"},
	{"tl.logFail", "log okuması başarısız (‹e›) — kimlik span attribute'larından"},
	{"tl.notFound", "loglarda request_id bulunamadı — kimlik span attribute'larından (function_id/channel_code)"},
	{"tl.looseSpan", "request_id log gövdesinden çözüldü — BİÇİM DOĞRULANAMADI (gevşek eşleşme) (span ‹s›)"},
	{"tl.loose", "request_id log gövdesinden çözüldü — BİÇİM DOĞRULANAMADI (gevşek eşleşme)"},
	{"tl.foundSpan", "request_id log gövdesinden çözüldü (span ‹s›)"},
	{"tl.found", "request_id log gövdesinden çözüldü"},
	{"tl.distinct", "okunan kayıtlarda ‹n› farklı kimlik var, span önceliğiyle seçildi"},
	{"tl.scanned", "‹n› span'in ilk ‹m› adayı tarandı"},
	{"tl.budget", "log adımı ‹d› sınırına çarptı — ‹a›/‹b› span sorgusu değerlendirildi"},
	{"tl.dropped", "+‹n› aday gösterilmiyor"},
	// ── servis listesi sırası ──
	{"sr.fleetFamily", "‹f›: filo sırası okunamadı (‹r›)"},
	{"sr.window", "pencere 24 saati aşıyor — filo geneli metrik sırası yapılmadı, sıra örneklenmiş span değerinden"},
	{"sr.problemCap", "‹n›'den fazla serviste açık Problem var — Problem sırası yapılmadı, sıra örneklenmiş span değerinden"},
	{"sr.problemFail", "açık Problem verisi okunamadı — sıra örneklenmiş span değerinden"},
	{"sr.notVM", "metrik kaynağı VictoriaMetrics değil — sıra örneklenmiş span değerinden"},
	{"sr.serviceCap", "‹n›'den fazla servis eşleşiyor — filo geneli sıra yapılmadı, sıra örneklenmiş span değerinden"},
	{"sr.seenFail", "son görülme verisi okunamadı — sıra örneklenmiş span değerinden"},
	{"sr.fleetFail", "filo geneli metrik sırası okunamadı — sıra örneklenmiş span değerinden"},
	{"sr.metricOnlyCut", "‹n› metrik-yalnız servis ‹m› servis tavanını aştığı için listelenmedi"},
	// ── metrik gezgini ──
	{"mx.vmOnly", "Yalnız VictoriaMetrics"},
	{"mx.vmApiMissing", "VictoriaMetrics bu API'yi sunmuyor (‹api›) — sürüm ya da proxy yolu"},
	{"mx.chScope", "ClickHouse: yalnız builder sorgusu kapsanır; ad/etiket seçicileri ve PromQL kapsanmaz"},
	{"mx.phase2", "Faz 2 (kod kipi)"},
	{"mx.emptyBucket", "Kova serisi bulunamadı — yüzdelikler histogram kova serisini (…‹s› + le etiketi) okur. Denenen yazımlar: ‹c›. Bu metrik histogram olmayabilir, pencerede veri olmayabilir, ya da write yolu kovaları başka bir adla yazıyor olabilir (VictoriaMetrics'te metrik adını …‹s2› ile arayın)."},
	{"mx.emptyName", "Seri bulunamadı — denenen yazımlar: ‹c›. Metrik bu pencerede hiç örnek almamış olabilir, ya da write yolu onu başka bir adla yazıyor olabilir. OTLP histogramlarında TABAN seri yoktur (yalnız …‹a› / …‹b› / …‹d›): avg, rate ve increase bu parçaları otomatik dener, min/max/sum/count/last denemez — histogram bir metrikte bu toplamaları avg ya da p95 ile değiştirin."},
	// ── rollout katmanı ve çekmece ──
	{"ro.runUnread", "koşu kaydı okunamadı (geçici CH hatası olabilir; ayrıntı: sunucu logları)"},
	{"ro.neverRan", "reconciler henüz koşmadı (lider worker + bayrak açık: /rollouts sayfasında \"Etkinleştir\"; dış Distributed'da Admin → ClickHouse → 0012)"},
	{"ro.runFailed", "son reconciler koşusu hata verdi — ayrıntı: /api/rollouts/runs (admin)"},
	{"ro.runPartial", "son koşu kısmi (eşlenmemiş cluster / tavan) — ayrıntı: /api/rollouts/runs (admin)"},
	{"ro.v2Unread", "dedektör koşu kaydı okunamadı (geçici CH hatası olabilir; ayrıntı: sunucu logları)"},
	{"ro.v2NeverRan", "KSM dedektörü (rollout-detector) son 24 saatte koşmadı — lider worker, bayrak açık ve kaynak v2 olmalı; dış Distributed'da Admin → ClickHouse → 0015"},
	{"ro.v2Failed", "son dedektör koşusu hata verdi — ayrıntı: /api/rollouts/runs (admin)"},
	{"ro.v2Partial", "son dedektör koşusu kısmi (okunamayan küme / kesik sonuç / toplu yokluk koruması) — ayrıntı: /api/rollouts/runs (admin)"},
	{"ro.servicesCut", "servis listesi kesildi (ilk 20)"},
	{"ro.noCluster", "cluster kaydı registry'de yok ya da kapalı — servisler çözülemez (Settings → Remote Clusters)"},
	{"ro.window6h", "karşılaştırma penceresi: deploy sonrası ilk 6 sa"},
	// ── servis GitOps sekmesi ──
	{"go.roOff", "Rollouts kapalı — bir admin /rollouts sayfasındaki \"Etkinleştir\" ile açar"},
	{"go.roUnread", "rollout listesi okunamadı (geçici CH hatası olabilir; ayrıntı: sunucu logları)"},
	{"go.argoOff", "Argo CD ayarları bu sunucuda bağlı değil"},
	{"go.noHub", "Argo CD hub'ı tanımlı değil (Ayarlar › Argo CD)"},
	{"go.hubUnknownMapper", "hub Remote Cluster bilinmiyor ya da devre dışı — eşleyici bu hub'ı okuyamıyor"},
	{"go.hubUnknown", "hub Remote Cluster bilinmiyor ya da devre dışı"},
	{"go.hubTokenMapper", "hub tokenRef'i çözülemedi — eşleyici bu hub'ı okuyamıyor"},
	{"go.hubToken", "hub tokenRef'i çözülemedi — kimliksiz istek gönderilmez"},
	{"go.budget", "bütçe doldu"},
	{"go.timeBudget", "zaman bütçesi doldu"},
	{"go.mapperUnused", "eşleyici tablosu kullanılmadı: ‹gM› — canlı sorgu"},
	{"go.gap.instanceOff", "instance ‹i› devre dışı — canlı sorgu hub'daki her Argo CD'yi görür, eşleyici yalnız etkin instance'ları"},
	{"go.gap.hubNoInstance", "hub ‹h›'in etkin instance'ı yok — eşleyici o hub'ı okumuyor"},
	{"go.gap.noRun", "argocd-metrics işçisi son 24 saatte koşmadı"},
	{"go.gap.stale", "son argocd-metrics koşusu ‹d› önce — işçi durmuş olabilir"},
	{"go.gap.status", "son argocd-metrics koşusu ‹s› (okunamayan hub/instance ya da eşleyiciye hazır olmayan instance)"},
	{"go.gap.settings", "Argo CD ayarı kaydedildikten sonra argocd-metrics henüz koşmadı"},
	{"go.gap.scope", "son koşunun kapsamı ‹a› instance, ayarda ‹b› etkin instance var"},
	{"go.gap.runUnread", "argocd-metrics koşu kaydı okunamadı"},
	{"go.edgesCut", "iş yükü eşleme kenarları ‹n› satırda kesildi — liste eksik olabilir"},
	{"go.weakCut", "aynı namespace'teki uygulama kenarları ‹n› satırda kesildi — \"eşleşmeyen\" sayısı alt sınır"},
	{"go.statusMissing", "‹n› eşlenmiş uygulamanın güncel durumu yok (silinmiş ya da henüz okunmadı) — gösterilmedi"},
	// ── kapasite tahmini ──
	{"fc.fewPoints", "az örnek (‹a›/‹b›)"},
	{"fc.few2h", "az örnek (son 2 saat)"},
	{"fc.fewHistory", "az veri (Thanos tarihçesi kısa)"},
	{"fc.noLimit", "limit yok"},
	{"fc.limitUnknown", "limit bilinmiyor"},
	{"fc.capacityUnknown", "kapasite bilinmiyor"},
	{"fc.badPoint", "geçersiz örnek (NaN/Inf)"},
	{"fc.sameTime", "tüm örnekler aynı anda"},
	{"fc.flat", "düz"},
	{"fc.falling", "azalıyor"},
	{"fc.constant", "sabit seri"},
	{"fc.weakFit", "uyum zayıf (R² ‹r›)"},
	{"fc.over24h", "24 saatten uzak"},
	{"fc.over30d", "30 günden uzak"},
	{"fc.noInstance", "bu instance için seri yok"},
	{"fc.noSeries", "seri yok"},
	{"fc.manyInstances", "birden çok instance — panel instance'ı seçili değil"},
	// ── servis pod'ları (Infra kaynak notu) ──
	{"pods.latCap", "latency yalnız en yoğun ‹n› pod için"},
	{"pods.latFail", "latency alınamadı (sunucu günlüğü)"},
	{"pods.statusCap", "‹c›: durum yalnız ilk pod'lar için (seçici tavanı)"},
	{"pods.statusFail", "‹c›: durum alınamadı"},
	{"pods.nsFilled", "‹c›: ‹n› pod'un namespace'i span'de yok (collector k8s.namespace.name basmıyor) — Thanos'tan tamamlandı"},
	{"pods.nsAmbiguous", "‹c›: ‹n› pod adı birden çok namespace'te — namespace'siz span satırı eşlenmedi"},
	{"pods.nsUnknown", "‹n› pod'un namespace'i bilinmiyor (span'de yok, Thanos'ta bulunamadı) — entity/workload linki yok"},
	// ── ortam kapsamı (metrik kipi) ──
	{"env.labelFail", "VM etiket sorgusu başarısız: ‹r›"},
	{"env.noMatch", "metrikte bu ortam yok (‹l› değerleri arasında ‹v› eşleşmedi)"},
	{"env.disjoint", "env ve cluster aynı etikette kesişmiyor"},
	{"env.noTerm", "süzgeç terimi yok"},
	// ── servis RED kaynağı (Overview rozeti) ve Kafka istemci notu ──
	{"red.source", "Kaynak: METRİK (‹s›)"},
	{"red.missingTried", "metrik bulunamadı (denenen: ‹t›); karolar ve grafikler span'a düşer."},
	{"red.missing", "metrik bulunamadı; karolar ve grafikler span'a düşer."},
	{"red.grpc", "Aile: gRPC sunucu histogramı (servis HTTP sunucu histogramı yazmıyor); route kırılımı rpc.method."},
	{"red.legacy", "Aile: ESKİ semconv HTTP sunucu histogramı (http.server.duration, ms; durum http_status_code)."},
	{"red.spanmetrics", "Aile: gateway spanmetrics connector'ı (traces_span_metrics_*, örneklemeden ÖNCE sayılır; yalnız SERVER/CONSUMER span'leri) — servis uygulama histogramı yazmıyor."},
	{"red.latencyNamed", "P50/P95/P99: grafik serileri adım başına histogram_quantile(rate[180s]); karolar pencere değeri (increase[W], HTTP/GRPC ile aynı); birim ‹u› (metrik adından)."},
	{"red.latency", "P50/P95/P99: grafik serileri adım başına histogram_quantile(rate[180s]); karolar pencere değeri (increase[W], HTTP/GRPC ile aynı); birim ‹u›."},
	{"red.unitUnknown", "Süre birimi BİLİNMİYOR: P50/P95/P99 metrikten verilmedi, karo span'a düşer."},
	{"red.infra", "Tesisat rotaları (health / readiness / Prometheus scrape / ping) toplamlardan DIŞLANDI (?infra=1 gösterir); rota etiketi olmayan seriler korunur."},
	{"red.status5xx", "Failure rate = ‹k› 5xx (4xx hata sayılmaz)."},
	{"red.statusSpan", "Failure rate = ‹k› status_code=STATUS_CODE_ERROR (sunucu span'inde OTel 5xx'i ERROR yazar; 4xx hata sayılmaz)."},
	{"red.statusGrpc", "Failure rate = ‹k› sunucu-hatası kodları ‹c› (UNKNOWN/DEADLINE_EXCEEDED/RESOURCE_EXHAUSTED/UNIMPLEMENTED/INTERNAL/UNAVAILABLE/DATA_LOSS; istemci kodları hata sayılmaz)."},
	{"red.statusAbsent", "Failure rate BİLİNMİYOR: metrikte durum-kodu etiketi yok (‹k›)."},
	{"red.statusFail", "Failure rate BİLİNMİYOR: durum sorgusu başarısız (‹r›) — etiket yok DEĞİL."},
	{"red.envApplied", "‹n› süzgeci metrikte ‹m› ile uygulandı."},
	{"red.envFailed", "‹n› süzgeci çözülemedi (‹rM›) — süzgeç uygulanmadı, seriler TÜM ortamları kapsıyor."},
	{"red.envUnapplied", "‹n› süzgeci uygulanamadı (‹rM›) — seriler TÜM ortamları kapsıyor."},
	{"red.envAmbiguous", "env filtresi bu depoda ifade edilemiyor, seriler TÜM ortamları kapsıyor."},
	{"red.partial", "Eksik: ‹d›."},
	{"kc.ok", "Kafka client metrikleri (OTel Java agent kafka-clients-metrics). Lag = bu istemcinin gördüğü partition lag'i; consumer group lag'i DEĞİL, broker tarafı ölçülmüyor."},
	{"kc.none", "Kafka client metriği bulunamadı: servis OTel Java agent ile enstrümante değil ya da kafka-clients-metrics kapalı; sayfa span türevli görünümde."},
	{"kc.noTopicService", "span tarafında da topic etiketli metrikte de bu topic için üretici/tüketici görülmedi; metrik sorgusu atılmadı."},
	{"kc.scopeCaveat", "Bu bloklar topic'e göre SÜZÜLEMEZ (bağlantı/gecikme/rebalance metrikleri `topic` label'ı taşımaz): kapsam bu topic'e dokunan servislerin istemcileridir, aynı istemcinin diğer topic trafiği de sayıya girer."},
	{"kc.discovered", "Kapsama topic etiketli metrikten keşfedilen ‹p› üretici / ‹c› tüketici eklendi (span'de görünmüyorlar)."},
	{"kc.scopeCut", "Kapsam ilk ‹n› servisle sınırlı (sorgu uzunluğu)."},
	{"kc.topicFilter", "topic=‹t› süzgeci uygulandı (seriler topic etiketi taşıyor); etiketi taşımayan seri panelde görünmez."},
	{"kc.clientFilter", "client_id=‹t› süzgeci uygulandı."},
	{"kc.podView", "Pod bazlı görünüm (‹p›): blok başına ilk ‹n› pod + \"diğer N\"."},
	{"red.metric", "‹m›, kimlik ‹b›."},
	// ── operasyon kartı: ağaç, kod yarısı, kullanımlar (internal/devops) ──
	{"oc.treeFail", "Çağrı ağacı okunamadı (örneklem sorgusu başarısız) — sayfanın diğer bölümleri geçerli."},
	{"oc.edgesShape", "Şekil kipinde pencere geneli çağrı sayısı yok (MV span adıyla tutuluyor)."},
	{"oc.edgesFail", "Pencere geneli çağrı sayısı okunamadı."},
	{"oc.offCard", "kod entegrasyonu yapılandırılmamış (Ayarlar → Kod entegrasyonu) — kart trace yarısıyla geçerli"},
	{"oc.offSettings", "kod entegrasyonu yapılandırılmamış (Ayarlar → Kod entegrasyonu)"},
	{"oc.off", "kod entegrasyonu yapılandırılmamış"},
	{"oc.searchOff", "giriş metodu için Code Search gerekli (Ayarlar → Kod entegrasyonu → Code Search kapalı) — kart trace yarısıyla geçerli"},
	{"oc.usageSearchOff", "kullanım araması için Code Search gerekli (Ayarlar → Kod entegrasyonu)"},
	{"oc.catalogFail", "servis kataloğu okunamadı — yanlış depoya düşmemek için kod bağlamı atlandı"},
	{"oc.noRepo", "servis için depo çözülemedi"},
	{"oc.noService", "servis adı yok"},
	{"oc.badService", "servis adı konvansiyona uymuyor: ‹s›"},
	{"oc.deadCol", "proje adı çözülemedi: Ayarlar → Kod entegrasyonu'nda Project boş, ‹pM› — Project'i doldurun, katalogdaki depo pinini proje bileşeniyle yazın (SHOP/depo ya da tam URL) ya da servis önekini Ayarlar → Kod entegrasyonu'na ekleyin, ‹cM›"},
	{"oc.dead", "proje adı çözülemedi: Ayarlar → Kod entegrasyonu'nda Project boş, ‹pM› — Project'i doldurun, katalogdaki depo pinini proje bileşeniyle yazın (SHOP/depo ya da tam URL) ya da servis önekini Ayarlar → Kod entegrasyonu'na ekleyin"},
	{"oc.pinNone", "katalogda depo pini yok, ‹nM›"},
	{"oc.pinName", "katalog pini yalnız depo adı taşıyor (proje bileşeni yok), ‹nM›"},
	{"oc.prefixList", "servis adı (‹s›) bilinen öneklerden (‹p›) hiçbiriyle başlamıyor"},
	{"oc.prefix", "servis adı (‹s›) bilinen öneklerden hiçbiriyle başlamıyor"},
	{"oc.colFail", "koleksiyon depo listesi okunamadı (‹x›)"},
	{"oc.colManyMore", "koleksiyonda '‹r›' adlı depo birden çok projede var (‹p› ve ‹n› proje daha); hangisi olduğu seçilmedi, katalog pinini proje bileşeniyle yazın"},
	{"oc.colMany", "koleksiyonda '‹r›' adlı depo birden çok projede var (‹p›); hangisi olduğu seçilmedi, katalog pinini proje bileşeniyle yazın"},
	{"oc.colCut", "koleksiyon depo listesinin okunan bölümünde '‹r›' adlı depo yok (liste tavanda kesildi)"},
	{"oc.colNone", "koleksiyonun depo listesinde '‹r›' adlı depo yok"},
	{"oc.colBad", "koleksiyon depo listesi çözümlenemedi"},
	{"oc.colUnread", "koleksiyon depo listesi okunamadı"},
	{"oc.deadline", "DevOps ‹t› içinde yanıt vermedi — kodsuz analiz"},
	{"oc.repoFixed", "depo adı sunucudan düzeltildi: ‹a› → ‹b›"},
	{"oc.emptyTree", "depo ağacı boş döndü (proje ‹p›, depo ‹r›, branş ‹b›)"},
	{"oc.revMissing", "çalışan sürüm ‹v› depoda bulunamadı (‹r›), ‹b› dalından okundu"},
	{"oc.revFail", "çalışan sürüm ‹v› okunamadı (‹x›), ‹b› dalından okundu"},
	{"oc.refFail", "ref sorgusu başarısız: ‹x›"},
	{"oc.commitSlow", "commit ağacı süre payında okunamadı: ‹s›"},
	{"oc.commitFail", "commit ağacı okunamadı: ‹s›"},
	{"oc.noSegment", "rotada aranabilir sabit parça yok (‹r›)"},
	{"oc.rpcShape", "RPC girişi Servis/Metot biçiminde değil — giriş metodu aranmadı"},
	{"oc.noEntryHit", "giriş metodu bulunamadı: Code Search bu operasyonun handler'ını döndürmedi"},
	{"oc.noEntry", "giriş metodu bulunamadı"},
	{"oc.entryCut", "giriş metodu ‹n› satır — ilk ‹m› satır modele verilir"},
	{"oc.dtoCap", "‹cls› okunmadı (DTO dosya tavanı ‹n›)"},
	{"oc.dtoMissing", "‹cls› tipi depoda bulunamadı"},
	{"oc.calleeMissing", "çağrılan ‹cls› dosyası okunan ağaçta yok"},
	{"oc.step.callee", "çağrılan ‹cls› okunamadı"},
	{"oc.calleesLeft", "‹n› çağrılan daha okunmadı (tavan ‹m›)"},
	{"oc.sitesCut", "‹n› çağrı yerinden ilk ‹m›'i gösteriliyor"},
	{"oc.cancelled", "istek iptal edildi — kod yarısı toplanamadı"},
	{"oc.badMethod", "metot adı aranabilir biçimde değil"},
	{"oc.genericMethod", "metot adı (‹m›) çok genel — ad bazlı arama gürültü olurdu, aranmadı"},
	{"oc.noUsage", "Code Search bu adla başka bir kullanım bulmadı"},
	{"oc.step.usage", "kullanım araması başarısız"},
	{"oc.step.entryFile", "giriş dosyası okunamadı"},
	{"oc.step.operation", "operasyon kodu araması başarısız"},
	{"oc.step.route", "rota araması başarısız"},
	{"oc.step.rpc", "RPC araması başarısız"},
	{"oc.step.type", "‹cls› araması başarısız"},
	{"oc.step.typeFile", "‹cls› dosyası okunamadı"},
	{"oc.cap", "‹wM›: kart istek tavanı doldu (≤‹a› arama, ≤‹b› dosya)"},
	// ── DevOps istemci hataları (‹x› içinde de geçer) ──
	{"dv.near", "‹x› (sunucudaki en yakın adlar: ‹n›)"},
	{"dv.noBranch", "depo ‹r›: ‹b› branşlarının hiçbiri yok ve varsayılan branş okunamadı"},
	{"dv.noRepo", "depo ‹r› bulunamadı"},
	{"dv.branches", "branş listesi çözümlenemedi"},
	{"dv.tree", "depo ağacı çözümlenemedi (çok büyük ya da beklenmeyen yanıt)"},
	{"dv.html", "dosya yerine HTML döndü — uç bir giriş sayfasının arkasında olabilir"},
	{"dv.searchHttp", "kod arama http ‹n›: ‹x›"},
	{"dv.searchParse", "kod arama yanıtı çözümlenemedi: ‹x›"},
	{"dv.body", "yanıt gövdesi okunamadı: ‹x›"},
	{"dv.refs", "refs yanıtı çözümlenemedi: ‹x›"},
	// ── öteki istek hataları (TestServerTextCoversRequestErrors tarar) ──
	{"err.logExc", "log exception groups okunamadı\n‹x›"},
	{"err.emptyReply", "boş cevap"},
	{"err.scopedRead", "ortam / cluster süzgeçli okuma başarısız: ‹x›"},
	{"err.ruleMissing", "kural bulunamadı"},
	{"err.ruleLog", "log sorgusu kuralı — metrik dizisi yok"},
	{"err.ruleWatcher", "watcher kuralı — metrik dizisi yok"},
	{"err.ruleTarget", "hedefli kural — metrik dizisi yok"},
	{"err.ruleWindow", "kuralın penceresi yok"},
	{"err.bizMax", "en çok ‹n› kod çözülür"},
	{"err.bizPair", "c biçimi: channel:KOD ya da function:KOD"},
	{"err.bizKind", "kind: channel ya da function"},
	{"err.stackMax", "stack çok uzun (‹n› bayt, tavan ‹m›)"},
	{"err.beforeNs", "before unix ns olmalı"},
	{"err.beforeId", "beforeId geçersiz"},
	{"err.badCursor", "geçersiz imleç"},
	{"err.entityIdMax", "entity id çok uzun"},
	{"err.entityWindow", "entity kapsamı zaman penceresi ister (from < to)"},
	{"err.entityWindowMax", "entity kapsamının penceresi en çok 7 gün"},
	{"err.entityConflict", "service ve entity kapsamı çelişiyor"},
	{"err.entityWorkload", "iş yükünün servisi çözülemedi (span görülmedi)"},
	{"err.entityCluster", "cluster'ın tek bir span cluster değeri yok"},
	{"err.msgSet", "set parametresi geçersiz: ‹v›"},
	{"err.histStatus", "status ok ya da error olmalı"},
	{"err.histNegative", "sayılar negatif olamaz"},
	{"err.fromToNs", "from/to (unix ns) zorunlu ve from < to olmalı"},
	{"err.instantVm", "instant=1 yalnız VictoriaMetrics kaynağında (metricsrc=vm)"},
	{"err.prefStore", "tercih deposu bağlı değil"},
	{"err.bodyKiB", "gövde ‹n› KiB'ı aşamaz"},
	{"err.prefSmp", "smp ‹n› olmalı"},
	{"err.prefOrder", "order 1-‹n›, hidden 0-‹m› giriş olmalı"},
	{"err.prefColumn", "geçersiz kolon kimliği ‹v›"},
	{"err.tourVersion", "version 1-65536 olmalı"},
	{"err.verdictSig", "signature geçersiz: p: (alarm kuralı), e: (exception grubu) ya da a: (anomali) önekiyle başlamalı"},
	{"err.verdictNoise", "verdict 'real', 'noise' ya da boş (kaldır) olmalı"},
	{"err.verdictReason", "reason geçersiz: ‹v› ya da boş olmalı"},
	{"err.verdictOther", "reason 'other' bir not (note) ister"},
	{"err.verdictPermanent", "permanent (kalıcı gizleme) yalnız yönetici"},
	{"err.resultType", "beklenmeyen sonuç türü ‹v›"},
	{"err.navDepth", "path en çok ‹n› halka"},
	{"err.navOrphan", "path: yetim işareti yalnız ilk halkada ve adsız"},
	{"err.navStep", "path halkası: service ve name gerekli (≤‹n› bayt)"},
	{"err.navSample", "path: örnek için grup halkası gerekli"},
	{"err.podsFormat", "pods: ‹v› ns/pod biçiminde değil"},
	{"err.podsName", "pods: ‹v› içinde pod adı boş"},
	{"err.podsNameMax", "pods: pod adı en çok ‹n› karakter"},
	{"err.podsNsMax", "pods: namespace en çok ‹n› karakter"},
	{"err.podsMax", "pods: istek başına en çok ‹n› pod"},
	{"err.podsNone", "pods: en az bir ns/pod gerekli"},
	{"err.listShape", "problem listesi beklenmeyen biçimde döndü"},
	{"err.listRows", "problem listesi satırsız döndü"},
	{"err.dashPanels", "pano en çok ‹n› panel taşır"},
	{"err.dashSize", "pano gövdesi 512 KiB tavanını aşardı"},
	{"err.dashJson", "panel JSON nesnesi değil"},
	{"err.dashType", "bilinmeyen panel türü ‹v›"},
	{"err.dashConfig", "panel config okunamadı: ‹d›"},
	{"err.dashQuery", "sorgu boş"},
	{"err.dashAgg", "spanmetric paneli agg ister"},
	{"err.maxLong", "‹cls› çok uzun"},
	{"err.maxBytes", "‹cls› en çok ‹n› bayt"},
	// ── Türkçeye özgü harf taşımayan istek hataları ──
	{"req.param", "‹cls› parametresi zorunlu"},
	{"req.destination", "system ve destination parametreleri zorunlu"},
	{"req.unixNs", "‹cls› zorunlu (unix ns)"},
	{"req.mlSignal", "signal (log|trace|metric) ve service zorunlu"},
	{"req.stdRef", "ref=<problem|exception|anomaly|incident>:<id> zorunlu"},
	{"req.mute", "muteNotifications zorunlu (true | false)"},
	{"req.rolloutId", "cluster, workload, revision, startedAt (ms) zorunlu"},
	{"req.rolloutV2", "cluster, namespace, kind, workload, incarnationAt (ms) ve generation zorunlu"},
	{"req.identity", "kimlik gerekli"},
	{"req.pod", "en az bir pod gerekli"},
	{"req.version", "v=1 bekleniyor"},
	{"req.date", "date=‹v› — YYYY-MM-DD bekleniyor"},
	{"req.dateFuture", "date gelecekte olamaz"},
	{"req.navPath", "path: JSON [{service,name}] bekleniyor: ‹d›"},
	{"req.logPattern", "bilinmeyen log deseni"},
	{"req.category", "bilinmeyen kategori ‹v›"},
	{"req.source", "bilinmeyen kaynak ‹v› (vm | ch)"},
	{"req.entityType", "desteklenmeyen entity tipi ‹v›"},
	{"req.noConfig", "panel config nesnesi yok"},
	{"req.vmOnlyQuery", "‹v› — MetricsQL sorgusu kaynak 'vm' ister"},
	{"req.notInCatalog", "katalogda yok"},
	{"req.settingsStore", "ayar deposu yok"},
	{"req.oracleOff", "oracle servisi bu podda yok"},
	{"req.need", "‹cls› zorunlu"},
	// en geniş biçim, hep son: tanınan adım + ham hata
	{"oc.stepErr", "‹wM›: ‹x›"},
}

var (
	serverTextPH      = regexp.MustCompile(`‹(\w+)›`)
	serverTextOnce    sync.Once
	serverTextLiteral map[string]string
	serverTextShapes  []serverTextShape
)

type serverTextShape struct {
	key   string
	re    *regexp.Regexp
	names []string
}

func serverTextCompile() {
	serverTextLiteral = map[string]string{}
	for _, d := range serverTextDefs {
		locs := serverTextPH.FindAllStringSubmatchIndex(d.T, -1)
		if len(locs) == 0 {
			serverTextLiteral[d.T] = d.K
			continue
		}
		sh := serverTextShape{key: d.K}
		var b strings.Builder
		b.WriteString(`(?s)^`)
		at := 0
		for _, l := range locs {
			b.WriteString(regexp.QuoteMeta(d.T[at:l[0]]))
			name := d.T[l[2]:l[3]]
			if name == "cls" {
				b.WriteString(`([\w.$<>\[\]]+?)`)
			} else {
				b.WriteString(`(.+?)`)
			}
			sh.names = append(sh.names, name)
			at = l[1]
		}
		b.WriteString(regexp.QuoteMeta(d.T[at:]) + `$`)
		sh.re = regexp.MustCompile(b.String())
		serverTextShapes = append(serverTextShapes, sh)
	}
}

// serverTextJoins — birleşik notların ayraçları → birleştirme anahtarı.
var serverTextJoins = []struct{ sep, keep, key string }{
	{"; ", "", "join.semi"},
	{" · ", "", "join.dot"},
	{" — ", "", "join.dash"},
	{". ", ".", "join.space"}, // nokta sol cümlede kalır
}

// serverTextMaxLen — bundan uzun metin çözülmez (ham arka uç hatası sınıfı).
const serverTextMaxLen = 4000

// serverTextMsg — SAF: sunucu cümlesi → anahtar + argümanlar; tanınmıyorsa nil
// (alan yazılmaz, arayüz Türkçe metni "TR" işaretiyle gösterir).
func serverTextMsg(s string) *chstore.StdMsg {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > serverTextMaxLen {
		return nil
	}
	serverTextOnce.Do(serverTextCompile)
	return serverTextJoined(s, map[string]*chstore.StdMsg{})
}

// serverTextJoined — tek cümle, olmazsa ayraçla birleşik cümleler. seen =
// aynı kuyruğu iki kez çözmemek için (kesim noktaları üstel büyümesin).
func serverTextJoined(s string, seen map[string]*chstore.StdMsg) *chstore.StdMsg {
	if m, ok := seen[s]; ok {
		return m
	}
	m := serverTextOne(s)
	for i := len(s) - 1; m == nil && i > 0; i-- { // en uzun baş önce
		for _, j := range serverTextJoins {
			if !strings.HasPrefix(s[i:], j.sep) {
				continue
			}
			head := serverTextOne(s[:i] + j.keep)
			if head == nil {
				continue
			}
			if tail := serverTextJoined(strings.TrimSpace(s[i+len(j.sep):]), seen); tail != nil {
				m = chstore.NewStdMsg(j.key, "xM", head, "yM", tail)
				break
			}
		}
	}
	seen[s] = m
	return m
}

// serverTextOne — tablodaki tek biçim.
func serverTextOne(s string) *chstore.StdMsg {
	if k, ok := serverTextLiteral[s]; ok {
		return chstore.NewStdMsg(k)
	}
next:
	for _, sh := range serverTextShapes {
		g := sh.re.FindStringSubmatch(s)
		if g == nil {
			continue
		}
		kv := make([]any, 0, 2*len(sh.names))
		for i, n := range sh.names {
			var v any = g[i+1]
			if strings.HasSuffix(n, "M") {
				in := serverTextOne(g[i+1])
				if in == nil {
					continue next
				}
				v = in
			} else if n == "x" {
				if in := serverTextOne(g[i+1]); in != nil {
					n, v = "xM", in
				} else if !serverTextRawOK(g[i+1]) {
					continue next
				}
			} else if serverTextSpansSentences(n, g[i+1]) {
				continue next
			}
			kv = append(kv, n, v)
		}
		return chstore.NewStdMsg(sh.key, kv...)
	}
	return nil
}

// serverTextSpansSentences — argüman birden çok cümleyi yutmuş mu? Yalnız serbest
// hata metni taşıyan ‹d› / ‹e› ayraç içerebilir; ötekilerde birleşik not demektir.
func serverTextSpansSentences(name, v string) bool {
	if name == "d" || name == "e" {
		return false
	}
	for _, j := range serverTextJoins {
		if strings.Contains(v, j.sep) {
			return true
		}
	}
	return false
}

// serverTextTRChars — Türkçeye özgü harfler.
const serverTextTRChars = "çğışöüÇĞİŞÖÜ"

// serverTextRawOK — ‹x› ham kalabilir mi: Türkçe metin taşımıyor ve ardındaki
// ayrı cümleyi yutmamış (ayraçtan sonraki parçalardan hiçbiri tabloda değil).
func serverTextRawOK(v string) bool {
	if strings.ContainsAny(v, serverTextTRChars) {
		return false
	}
	for _, sep := range []string{"; ", " · "} {
		for i, part := range strings.Split(v, sep) {
			if i > 0 && serverTextOne(part) != nil {
				return false
			}
		}
	}
	return true
}

// serverTextMsgs — dizi notlar için: msgs[i] ↔ texts[i] (nil = tanınmadı).
// Hiçbiri tanınmıyorsa nil: alan gövdeye girmez.
func serverTextMsgs(texts []string) []*chstore.StdMsg {
	out, any := make([]*chstore.StdMsg, len(texts)), false
	for i, t := range texts {
		out[i] = serverTextMsg(t)
		any = any || out[i] != nil
	}
	if !any {
		return nil
	}
	return out
}

// errorTextMsg — hata metni; sarmalayıcı önekleri (writeErr'in sınıf
// sentinelleri) cümlenin parçası değildir.
func errorTextMsg(s string) *chstore.StdMsg {
	for _, sentinel := range []error{errBadRequest, errUpstream, errNotFound, vmetrics.ErrUnfilteredBuckets} {
		s = strings.TrimPrefix(s, sentinel.Error()+": ")
	}
	return serverTextMsg(s)
}

// errorBody — hata gövdesi: `error` aynen, tanınan cümlede EK `errorMsg`.
func errorBody(msg string) map[string]any {
	b := map[string]any{"error": msg}
	if m := errorTextMsg(msg); m != nil {
		b["errorMsg"] = m
	}
	return b
}
