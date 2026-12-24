// functionMap — v0.10.2671 (External / giden çağrı audit'i Dilim 4).
// "İşlev kaybı yok" kuralı (.claude/rules/calisma.md): audit'in F1–F15
// işlev dökümü (docs/audit/external-outbound-audit.md §"Bugünkü durum" 1)
// ve operatörün 2026-12-20 /external/host sayfasının (O1–O8) işlevleri →
// bugünkü yer. functionMap.test.ts her satırın `pin` iğnesinin `file`
// içinde GERÇEKTEN durduğunu doğrular — bir işlev sessizce silinirse test
// düşer. `EXTERNAL_FUNCTIONS_DROPPED` boş olmalı.
export interface ExternalFunctionMapping {
  id: string;
  /** İşlev (audit tablosu / operatör sayfası). */
  was: string;
  /** Bugünkü yeri / biçimi. */
  now: string;
  /** Kanıt: kaynak dosya (src/'ye göre) + içinde bulunması gereken iğne. */
  pin: { file: string; needle: string };
}

const LIST = 'pages/External.tsx';
const HOST = 'pages/ExternalHostDetail.tsx';
const SEC = 'pages/external/hostSections.tsx';

export const EXTERNAL_FUNCTION_MAP: readonly ExternalFunctionMapping[] = [
  { id: 'F1', was: "Zaman aralığı URL'de, timeRangeToNs useMemo içinde",
    now: 'Liste useUrlRange; detay usePageZoomRange (aynı ?range=, grafikte sürükle-yakınlaştır)',
    pin: { file: HOST, needle: 'useMemo(() => timeRangeToNs(range), [range])' } },
  { id: 'F2', was: 'Liste sorgusu staleTime 30 sn, keepPreviousData; polling yok',
    now: 'Aynen; anahtar env/kapsam/arama da taşır',
    pin: { file: LIST, needle: "queryKey: ['external', from, to, env, scope, q, view]" } },
  { id: 'F3', was: "Kayıt listesi (storageKey 'external', sıralanabilir + genişlik ayarlı), varsayılan calls desc",
    now: 'coremetry/DataTable (useDataTable gövdesi), aynı storageKey ve varsayılan',
    pin: { file: LIST, needle: 'storageKey="external"' } },
  { id: 'F4', was: 'Sütunlar Host, Category, Calls, Req/min, Error %, Avg, P99 (+ton), Callers',
    now: 'Aynı sütunlar + P50 / P95 / Trend (satır sparkline); başlıklar TR/EN',
    pin: { file: LIST, needle: "case 'rpm'" } },
  { id: 'F5', was: 'Host hücresi gerçek bağlantı; title top operasyonlar',
    now: 'Satır gerçek bağlantı → /external/host (entity modeli ext:<host>); title en sık yollar',
    pin: { file: LIST, needle: 'hostHref(r.host))}' } },
  { id: 'F6', was: 'Callers hücresi: sayı + ilk 3 servis EntityLink + "+N"; title tüm adlar',
    now: 'Aynen (ortam da taşınır)',
    pin: { file: LIST, needle: 'r.callerNames.slice(0, 3)' } },
  { id: 'F7', was: 'Klavye j/k/Enter satır açma (onOpen)',
    now: 'Aynen: onOpen detay sayfasına gider',
    pin: { file: LIST, needle: 'navigate(hostHref(r.host)))}' } },
  { id: 'F8', was: 'Yükleniyor / hata / boş tablonun içinde; boş metin hangi öznitelikler',
    now: 'Aynen (+ arama "eşleşme yok" + temizle); metin katalogda',
    pin: { file: LIST, needle: "message: t('outb.empty', lang)" } },
  { id: 'F9', was: '500 satıra kadar cv-row (content-visibility)',
    now: 'coremetry/DataTable contentVisibility (aynı cv-row)',
    pin: { file: LIST, needle: 'contentVisibility' } },
  { id: 'G1', was: 'Her hedef kendi satırında (düz liste, v0.10.2686 ve öncesi)',
    now: '"Liste" düğmesi (?view=list): aynı sorgu, aynı satırlar; varsayılan "Gruplu"',
    pin: { file: LIST, needle: "view: grouped ? 'grouped' : undefined" } },
  { id: 'F10', was: 'Çekmece DetailSheet, URL-first ?host=',
    now: 'Tam sayfa /external/host (operatör 2026-12-20); eski /external?host= yönlenir',
    pin: { file: LIST, needle: 'externalDrawerRedirect(search)' } },
  { id: 'F11', was: '"Explore\'da aç": peer.service = "<host>" DSL',
    now: 'Başlıkta Explore bağlantıları (peer.service + server.address; geçitte url.full) + örnek/hatalı trace',
    pin: { file: HOST, needle: 'externalExploreLinks(host, range)' } },
  { id: 'F12', was: 'Trafik: Calls / Errors / P99 5 dk',
    now: 'RED karoları + uPlot grafikler (çağrı/s, hata %, p50/p95/p99; sunucunun kovası — v0.10.2673: ≤ 1 sa canlı pencerede 10 sn trendBucketSec) + yol odağı trendi',
    pin: { file: HOST, needle: 'points={detail?.trend} bucketSec={detail?.trendBucketSec ?? detail?.bucketSec}' } },
  { id: 'F13', was: 'Çağıran servisler tablosu (storageKey external-host-callers): Service EntityLink, Calls, Err %, Avg, P99',
    now: 'Aynı storageKey ve sütunlar + P50 / P95',
    pin: { file: HOST, needle: 'storageKey="external-host-callers"' } },
  { id: 'F14', was: 'En çok çağrılan ≤10 yol, kırpılan pencere ve okuma hatası ayrı',
    now: 'Sunucu sayfalı yol tablosu (arama, sunucu sıralaması, metot süzgeci, ?path= odak); ham kaynak penceresi ve hata ayrı',
    pin: { file: SEC, needle: 'storageKey="external-host-paths"' } },
  { id: 'F15', was: 'Vendor sınıflandırma (Display/Category)',
    now: 'Listede host hücresi + kategori rozeti; detay başlığında',
    pin: { file: HOST, needle: 'data-testid="ext-category"' } },
  // Operatörün 2026-12-20 sayfasındaki işlevler (aynen korunur).
  { id: 'O1', was: 'Kırıntı: External APIs › host ayrıntısı', now: 'Aynen (+ "Tümü" kapsamı taşınır)',
    pin: { file: HOST, needle: "t('extd.crumb', lang)" } },
  { id: 'O2', was: 'Entity kaydı ext:<host>: canlılık rozeti + /entity bağlantısı', now: 'Aynen',
    pin: { file: HOST, needle: 'data-testid="ext-entity-link"' } },
  { id: 'O3', was: 'Görünen ad + ham host satırı', now: 'Aynen',
    pin: { file: HOST, needle: 'ext-head__raw mono' } },
  { id: 'O4', was: 'RED karoları (Stat): çağrı, istek/dk, hata, hata oranı, ort., P99', now: 'Aynı değerler + P50 / P95, üç karoda: çağrı (istek/dk), hata oranı (hatalı çağrı), P99 (ort. · P50 · P95)',
    pin: { file: HOST, needle: "tf('extd.tile.perMin', lang" } },
  { id: 'O5', was: 'Grafikte sürükle-yakınlaştır / sıfırla', now: 'Aynen (host ve yol odağı grafikleri)',
    pin: { file: SEC, needle: 'onZoom={onZoom} onZoomReset={onZoomReset}' } },
  { id: 'O6', was: 'Pencerede çağrı yoksa dürüst cümle; host yoksa boş durum', now: 'Aynen',
    pin: { file: HOST, needle: "t('extd.notInWindow', lang)" } },
  { id: 'O7', was: 'Topoloji düğüm kartı → /external/host', now: 'Aynen (aynı sorgu anahtarı biçimi)',
    pin: { file: 'components/topology/FocusedNeighborhood.tsx', needle: "['external-host', extHost, from, to, '', 'external']" } },
  { id: 'O8', was: 'Menüde "Yeni" etiketi', now: 'Aynen (dokunulmadı)',
    pin: { file: 'components/Sidebar.tsx', needle: "newUntil: '2027-01-20'" } },
];

/** Düşen işlevler — beklenen boş. Bir işlev bilerek kalkarsa gerekçesiyle buraya. */
export const EXTERNAL_FUNCTIONS_DROPPED: readonly { id: string; why: string }[] = [];
