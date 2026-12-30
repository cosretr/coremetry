import { useUrlParams, strParam, csvParam, intParam } from '@/lib/urlParams';
import { Fragment, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useTablePrefs } from '@/lib/queries/prefs';
import { isDefaultExcOrder, parseStoredExcOrder, resolveExcOrder } from './exceptionColumns';
import { ColumnFilterShell } from '@/pages/traces/ColumnFilter';
import { usePickerSearch } from '@/components/usePickerSearch';
import { useT, useLang, t as tl, tf, type Lang, uiT, stateText } from '@/lib/i18n'; // v0.10.2287 — exception bulunamadı metni arayüz dilinde; v0.10.2289 — liste de
import { uiRich } from '@/lib/i18nRich';
import { TabStrip } from '@/components/ui/TabStrip'; // v0.10.456 (D5)
import { rowActivation } from '@/lib/a11y'; // v0.10.451 (dış denetim D3 kalan)
import { Link, useLocation, useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { TriageCrumb } from '@/components/TriageCrumb';
import { Spinner, Empty } from '@/components/Spinner';
import { ServicePicker } from '@/components/ServicePicker';
import { useAuth } from '@/components/AuthProvider';
import { ChevronRight, ChevronDown } from 'lucide-react';
import { Button } from '@/components/ui/Button';
import { PriorityBadge } from '@/components/ui/PriorityBadge';
import { chronicLabel, prioReasonTitle } from '@/lib/problemStandardView'; // v0.10.2303 — öncelik ipucu EN anahtardan
import { Pager } from '@/components/Pager';
import { useServicesMetadata, keys } from '@/lib/queries';
import { useQueryClient } from '@tanstack/react-query';
import { api, type UserRow } from '@/lib/api';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { fmtNum, tsCompact, tsLong } from '@/lib/utils';
import { teamOptionsCI } from '@/lib/teamOptions';
import { readExceptionsTeamFilter } from '@/lib/exceptionsTeamHref'; // v0.10.1515
import { useDataTable, DataTableColgroup, DataTableHead, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import type {
  ExceptionGroup, ExceptionGroupState, ExceptionSample,
} from '@/lib/types';
import { SearchField } from '@/components/ui/SearchField';
import { ProblemDetail, TriageStatusBadge } from './ProblemDetail';
import { withProblemParam, withExcParam, excDetailHref } from './problemLink';
import { emptySamplesNote, type SampleScanEnvelope } from './exceptionSamples';
import { PageControls } from '@/components/coremetry/PageControls';
import { ExportButton } from '@/components/coremetry/ExportButton';
// v0.9.837 — the "Alert rules" section moved to /inbox ("Problems").
// The ?problem= deep-link host stays HERE too: notification e-mails
// point at /problems?problem=<id> and that contract is test-locked.
import { AlertProblemHost } from './ProblemsSection';
import { SampleTraceId } from './ExceptionSampleRow'; // v0.10.1369
import { QueryErrorInline } from '@/components/QueryError';
import { PageShell } from '@/components/coremetry/PageShell';
import { stripMarkdown } from '@/components/Markdown';
import { TriageTitleCell } from './TriageTitleCell'; // v0.10.1084 — Problems kuyruğuyla ortak
import { Badge } from '@/components/ui/Badge';
import { SegmentedControl } from '@/components/ui/SegmentedControl';
// v0.10.1092 — Oracle hata tablosu grupları (`ora:`) bu listede, aynı satır biçimiyle.
import {
  isOracleGroup, isSyntheticOracleService, oracleRowTitle, oracleRowDetail, oracleRowTooltip,
  parseOracleFacet, oracleFacetParam, oracleFacetLabels, type OracleFacet,
} from './oracleGroup';
import { useBranding } from '@/lib/branding'; // v0.10.1108 — Oracle grubu görünen adı

// v0.10.751 — sekmeler tek kaynaktan (tabs.ts): Inbox = ignored hariç her
// durum; eski `?tab=open` adresi ayrıştırıcıda inbox'a çevrilir.
import { EXCEPTION_TABS as TABS, EXCEPTION_TAB_DEFAULT, exceptionTabHint, resolveExceptionTab } from './tabs';
import { spreadOf, spreadTitle, defaultFloorTitle, spreadOffFloorTitle, readFloorMeta, type FloorMeta } from './spread'; // v0.10.949
import { useStripNotifySrc } from '@/lib/notifySrc'; // v0.10.2484 — bildirim kaynağı işareti yükten sonra düşer
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// Exception-inbox sort keys the SERVER understands (v0.8.318 — the
// ORDER BY runs in ClickHouse across the whole paginated set). The
// DataTable column ids below are exactly these values, so dt.sort.id
// forwards straight to the fetch after a sanitize.
type SortKey = 'priority' | 'state' | 'type' | 'service' | 'occurrences' | 'firstSeen' | 'lastSeen' | 'assignee';
const SORT_KEYS: readonly SortKey[] =
  ['priority', 'state', 'type', 'service', 'occurrences', 'firstSeen', 'lastSeen', 'assignee'];
// v0.10.703 (operatör 2026-09-13) — varsayılan ÖNCELİK idi (P1 patlamalar ilk
// sayfada). v0.10.1323 (operatör: "First seen son olacak şekilde sıralı gelsin
// default") — varsayılan artık FIRST SEEN DESC (en yeni grup üstte), her
// sekmede. Prio sütunu sıralanabilir kalır; URL / kayıtlı görünüm / operatörün
// kendi tıkladığı sıra bunu ezer. Sunucu da sort param'sız istekte aynı sırayı
// uygular (internal/api/exception_priority_sort.go exceptionListDefaultSort).
const DEFAULT_EXC_SORT = { id: 'firstSeen' as SortKey, dir: 'desc' as const };

// Exception inbox columns — shared DataTable primitive in serverSort
// mode (Services template, v0.8.251): the hook owns the sort UX, the
// `s_exception-inbox` URL param and the persisted widths; the backend
// owns the ordering, so `sortValue` is never invoked here (it is the
// sortable marker + naturalDir carrier). State's severity-style
// ordering (worst at top) stays server-side — see
// exceptionGroupsOrderBy's multiIf.
const EXC_COLS: ColumnDef<ExceptionGroup>[] = [
  // v0.10.703 — öncelik kendi sütununda (Problems inbox PRIO ile aynı anatomi);
  // sıralama sunucuda (exception_priority_sort.go), sortValue yalnız işaret.
  //
  // v0.10.1068 (operatör, ~1440px laptop: "Kolonlar kayıyor, sığmıyor") —
  // okunurluk tabanları (minWidth) + öncelik: kap tabanları taşıyamazsa önce
  // First seen, sonra Assignee, sonra Last seen gizlenir ("+N sütun");
  // Exception (esneyen) en az 200 px. Damgalar yılsız (tsCompact, tam damga
  // title'da): 13 px mono "03.10 06:26:09" 136 px'e kırpılmadan sığar —
  // eski 168 px tam damgayı (173 px isteyen) zaten 5 px kesiyordu.
  { id: 'priority',    label: 'Prio',        sortValue: g => g.priority ?? '', naturalDir: 'desc', width: 68, minWidth: 64, priority: 1 },
  { id: 'state',       label: 'State',       sortValue: g => g.state,       naturalDir: 'desc', width: 140, minWidth: 140, priority: 1 },
  // v0.10.1512 (operatör: "Service ile exception yer değiştirebilir") — Servis önce
  // (kolon + satır hücresi aynı sırada; hücre yorumu v0.10.1513'te buraya taşındı).
  { id: 'service',     label: 'Service',     sortValue: g => g.service,     naturalDir: 'asc',  width: 170, minWidth: 120, priority: 1 },
  { id: 'type',        label: 'Exception',   sortValue: g => g.type,        naturalDir: 'asc', flex: true, minWidth: 200, priority: 1 },
  { id: 'occurrences', label: 'Occurrences', sortValue: g => g.occurrences, numeric: true,      width: 100, minWidth: 92, priority: 2 },
  { id: 'firstSeen',   label: 'First seen',  sortValue: g => g.firstSeen,   width: 136, minWidth: 136, priority: 4 },
  { id: 'lastSeen',    label: 'Last seen',   sortValue: g => g.lastSeen,    width: 136, minWidth: 136, priority: 3 },
  { id: 'assignee',    label: 'Assignee',    sortValue: g => g.assignee,    naturalDir: 'asc',  width: 150, minWidth: 120, priority: 3 },
];
// v0.10.1323 (operatör: "Sağdaki Ack/Resolve/Ignore butonları çıkmasın, zaten
// içinden çıkıyor") — satır başı eylem kolonu (v0.10.945 EXC_COLS_ADMIN,
// `kind: 'actions'`) KALDIRILDI. Durum eylemleri satırın açtığı detayda
// (ProblemDetail detay çubuğu: Acknowledge / Reopen / Ignore / Resolve) —
// her durum için orada; satırdan erişilip detayda olmayan eylem kalmadı.

// v0.10.2023 — kullanıcı kolon sırası (/traces v0.10.1516 kalıbı): başlık
// sürükle-bırak + ⋯ "Sütun sırasını sıfırla". Kaynak önceliği sunucu tercihi
// (/api/preferences/exception-inbox-v3) > localStorage > tanım sırası.
const EXC_COL_IDS = EXC_COLS.map(c => c.id);
const EXC_PREF_KEY = 'exception-inbox-v3';
const EXC_COL_ORDER_LS_KEY = 'exception-inbox-col-order';

// v0.10.740 — varsayılan occurrence tabanı (sunucu inboxDefaultMinOcc ile aynı).
// v0.10.949 — 2 → 5, çoklu-servis istisnalı; varsayılan kipte istek tabanı
// göndermez, `floor: 'default'` ile sunucuya bırakır.
const DEFAULT_MIN_OCC = 5;

type ExceptionGroupsParams = Parameters<typeof api.exceptionGroups>[0]; // v0.10.949 — floor dahil

// v0.10.967 — tablo standardı T12 (dilim 5): sekme başına boş-durum metni.
// Eski Empty'nin başlığı + gövdesi tek cümle (Türkçe, anlam aynı): her
// sekmenin NEDEN boş olabileceğini söyler ki operatör "sayfa bozuk" sanmasın
// (v0.6.24).
// v0.10.2289 — metin katalogda (excl.empty.*), isteğe bağlı lang (varsayılan 'tr').
function excEmptyMessage(tab: string, lang: Lang = 'tr'): string {
  const head = tab === 'inbox' ? tl('excl.empty.inbox', lang) : tf('excl.empty.tab', lang, { tab });
  const why = tl(tab === 'resolved' || tab === 'ignored' || tab === 'acknowledged' ? `excl.empty.why.${tab}` : 'excl.empty.why.default', lang);
  return `${head} — ${why}`;
}


// v0.10.1232 — exception listesinin URL sözleşmesi (useUrlParams).
const EXC_URL_SPEC = { q: strParam(), exception: csvParam(), page: intParam(0) };
export default function ProblemsPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin' || user?.role === 'editor';
  // URL is the source of truth for tab + service + page so a
  // pasted link reproduces the exact triage view. ?service= was
  // already URL-driven (driven by the service-detail "Errors"
  // pill); v0.5.98 adds ?tab=…&page=N so the inbox is fully
  // shareable. Filter changes always reset page back to 0 so a
  // teammate's link can't land them on "page 4 of 2".
  const [searchParams, setSearchParams] = useSearchParams();
  useStripNotifySrc(); // v0.10.2484 — ?src=notify (RUM ölçüsü alındıktan sonra) adres çubuğundan silinir
  const location = useLocation(); // v0.10.221 — exception satır linkleri
  const tab     = resolveExceptionTab(searchParams.get('tab'));
  const service = searchParams.get('service') || '';
  // Owner (ug-team) / SRE (sy-team) team filter — URL-backed so a
  // triage link reproduces the exact team slice, mirroring /inbox's
  // ?owner=/?sre= (v0.8.310). Resolved server-side to member services
  // so the narrowing is correct across the whole paginated set.
  // v0.9.315 (operatör) — occurrence eşiği. Prod'da liste tek seferlik
  // exception'larla doluyordu: bir kez düşen Java socket timeout'u,
  // sürmekte olan bir kesintiyle aynı görünen bir satır üretiyordu.
  // Operatör: "gerçek sorun 5-10 adetten fazla occurrence olan
  // problemler". Varsayılan 5; ?minOcc= ile URL'de, yani kaydedilen
  // görünüm ve paylaşılan link eşiği de taşıyor.
  //
  // Süzgeç GİZLİ DEĞİL: şerit hangi eşiğin uygulandığını yazıyor ve
  // "show all" tek tık. Bir kez düşen nadir bir exception gerçekten
  // önemli olan olabilir; onu söylemeden saklamak bu deponun tekrar
  // eden hata sınıfı.
  // v0.9.417 (operatör kararı 2026-07-30, eski "1-2-3'lük grupları
  // gösterme" direktifini geri alır): varsayılan taban 0 — az sayıda
  // occurrence'lı gruplar da görünür (P3 olarak dibe sıralanır).
  // v0.10.740 (operatör: "1 tane geldiyse dahil etme") — varsayılan taban 2
  // (sunucu inboxDefaultMinOcc ile aynı): tek oluşumlu grup varsayılanda
  // yok, 2-3'lükler görünür. "show all" 0'ı URL'e YAZAR (silinirse
  // varsayılan geri gelir); paylaşılan link gördüğünü taşır.
  // v0.10.949 (operatör 2026-09-26) — varsayılan taban 5 (Inbox ile aynı
  // kural): aynı exception aynı anda ≥2 serviste görülüyorsa 5'in altında da
  // görünür. Param YOKSA varsayılan kip: istek `floor: 'default'` gönderir,
  // taban + istisna sunucuda. Açık ?minOcc=N istisnasız, bugünkü gibi.
  const floorDefault = searchParams.get('minOcc') === null;
  const minOcc = (() => {
    const raw = searchParams.get('minOcc');
    if (raw === null) return DEFAULT_MIN_OCC;
    const n = Number(raw);
    return Number.isFinite(n) && n >= 0 ? n : DEFAULT_MIN_OCC;
  })();
  const setFocusView = (on: boolean) => setSearchParams(prev => {
    const next = new URLSearchParams(prev);
    if (on) next.delete('view'); else next.set('view', 'all');
    next.delete('page');
    return next;
  }, { replace: true });
  const setMinOcc = (v: number) => setSearchParams(prev => {
    const next = new URLSearchParams(prev);
    if (v === DEFAULT_MIN_OCC) next.delete('minOcc'); else next.set('minOcc', String(v));
    next.delete('page');
    return next;
  }, { replace: true });
  // v0.10.1515 — okuyucu lib/exceptionsTeamHref'te (CoSRE takım seçicisinin
  // linkiyle gidiş-dönüş testi orada).
  const { owner: ownerTeam, sre: sreTeam } = readExceptionsTeamFilter(searchParams);
  // v0.10.1092 — "Oracle" çipi (?oracle=only|exclude); yok = Oracle grupları DAHİL.
  const oracleFacet = parseOracleFacet(searchParams.get('oracle'));
  // v0.10.1108 — kullanıcıya görünen ad (rozet / soluk satır / çip): branding
  // oracleGroupLabel, varsayılan "Teknik hata". title'lar Oracle'ı açıklamaya devam eder.
  const oraLabel = useBranding().oracleGroupLabel;
  const setOracleFacet = (v: OracleFacet) => setSearchParams(prev => {
    const p = new URLSearchParams(prev);
    if (v === 'all') p.delete('oracle'); else p.set('oracle', v);
    p.delete('page');
    return p;
  }, { replace: true });
  const page    = Math.max(0, parseInt(searchParams.get('page') || '0', 10) || 0);
  const setTab = (v: string) => setSearchParams(prev => {
    const p = new URLSearchParams(prev);
    p.set('tab', v); p.delete('page');
    return p;
  }, { replace: true });
  const setService = (v: string) => setSearchParams(prev => {
    const p = new URLSearchParams(prev);
    if (v) p.set('service', v); else p.delete('service');
    p.delete('page');
    return p;
  }, { replace: true });
  const setTeam = (key: 'owner' | 'sre', v: string) => setSearchParams(prev => {
    const p = new URLSearchParams(prev);
    if (v) p.set(key, v); else p.delete(key);
    p.delete('page'); // a filter change can't leave you on a now-missing page
    return p;
  }, { replace: true });
  const setPage = (next: number | ((p: number) => number)) =>
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      const v = typeof next === 'function' ? next(page) : next;
      if (v > 0) p.set('page', String(v)); else p.delete('page');
      return p;
    }, { replace: true });
  // v0.8.318 — search commits debounced and runs SERVER-side (q=): the old
  // client filter only searched the loaded 50-row page, so matches on
  // other pages read as "no results".
  // v0.10.1232 (paylaşılabilir URL, Faz 1-B) — commit edilen arama ve açık
  // satırlar URL'de (?q=, ?exception=a,b) ve oradan TÜRETİLİR: paylaşılan
  // link / geri-ileri / kayıtlı görünüm aynı listeyi açar. Taslak yerel;
  // kendi commit'imizin yankısı lastQRef ile ayırt edilir.
  const [ux, setUx] = useUrlParams(EXC_URL_SPEC);
  const committedSearch = ux.q;
  const [search, setSearch] = useState(ux.q);
  const lastQRef = useRef(ux.q);
  useEffect(() => {
    if (ux.q === lastQRef.current) return;
    lastQRef.current = ux.q;
    setSearch(ux.q);
  }, [ux.q]);
  useEffect(() => {
    const t = window.setTimeout(() => {
      const next = search.trim();
      if (next === lastQRef.current) return;
      lastQRef.current = next;
      setUx({ q: next, page: 0 }); // tek yazım: arama değişince 1. sayfa
    }, 300);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [search]);
  const [users, setUsers] = useState<UserRow[]>([]);
  const [data, setData] = useState<ExceptionGroup[] | null | undefined>(undefined);
  // v0.8.485 (sadeleştirme #3) — refetch'te tablo boşalmaz: önceki sayfa
  // solgunlaşarak kalır, skeleton yalnız ilk yüklemede (Traces/Services/
  // Service-detay ile aynı keep-data dili).
  const [refreshing, setRefreshing] = useState(false);
  // v0.9.858 — sunucunun hata metni; hata dalı bunu aynen gösterir.
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const dataRef = useRef<ExceptionGroup[] | null | undefined>(undefined);
  dataRef.current = data;
  const [total, setTotal] = useState(0);
  // v0.10.1092 — Oracle çipi hariç süzgeçlerden geçen Oracle grubu sayısı (-1 = kaynak yok → çip gizli).
  const [oracleCount, setOracleCount] = useState(-1);
  // v0.10.949 — yanıttaki taban alanları (etkin taban, gizlenen sayı, pencere).
  const [floorMeta, setFloorMeta] = useState<FloorMeta>({});
  // v0.10.949 — floorMeta kip değişiminde yeni yanıt gelene dek ÖNCEKİ (açık
  // kip) yanıttır: sunucu tabanına yalnız yanıt varsayılan kipteyse güven.
  // spreadOff = yayılım okunamadı (soft-fail), istisna uygulanmadı; undefined
  // (eski gövde) = var.
  const defFloor = floorMeta.floorDefault === true ? (floorMeta.minOcc ?? DEFAULT_MIN_OCC) : DEFAULT_MIN_OCC;
  const spreadOff = floorMeta.spreadAvailable === false;
  const PAGE_SIZE = 50;
  // Açılış görünümü (operatör 2026-12-25: "2-3 bin problem dikkat dağıtıyor"):
  // yalnız dikkat isteyen gruplar, kural sunucuda (chstore/exception_focus.go).
  // Bir şey arayan ya da kapsam seçen kullanıcıdan satır saklanmaz: arama,
  // servis, takım, taban, Oracle çipi, başka sekme, belli bir satıra gelen
  // bağlantı (?exception=) ya da ?view=all görünümü kapatır.
  const [rowLinked] = useState(() => ux.exception.length > 0);
  const focus = tab === EXCEPTION_TAB_DEFAULT && floorDefault && !service && !ownerTeam && !sreTeam
    && !committedSearch && oracleFacet === 'all' && !rowLinked && searchParams.get('view') !== 'all';
  // Expanded fingerprint(s) — multiple groups can be open at once for compare-and-contrast.
  // Seed with any ?exception=<fingerprint> the URL carries so a
  // deep-link (e.g. from /inbox) lands with the right row open.
  const expanded = useMemo(() => new Set(ux.exception), [ux.exception]);
  // Selected group for the full in-page detail view (null = list).
  const [detail, setDetail] = useState<ExceptionGroup | null>(null);
  // v0.8.443 (operator-reported): a specific exception-group problem
  // couldn't be shared as a link — this detail view only ever lived in
  // `detail` local state, never the URL, unlike the alert-rule problem
  // detail's ?problem=<id> (v0.8.256/426/428). ?exc=<fingerprint> gives
  // it the same both-ways contract: open/close write it, and it's
  // resolved back on mount/refresh — checking the loaded page first,
  // then falling back to a direct fetch so a shared link still works
  // even when the group isn't on the requester's current tab/filter/page.
  const excParam = searchParams.get('exc');
  const [excNotFound, setExcNotFound] = useState(false);
  const lang = useLang();
  useEffect(() => {
    if (!excParam) { setDetail(null); setExcNotFound(false); return; }
    if (detail?.fingerprint === excParam) return;
    const hit = (data ?? []).find(g => g.fingerprint === excParam);
    if (hit) { setDetail(hit); setExcNotFound(false); return; }
    let cancelled = false;
    api.getExceptionGroup(excParam)
      .then(g => { if (!cancelled) { setDetail(g); setExcNotFound(false); } })
      .catch(() => { if (!cancelled) { setDetail(null); setExcNotFound(true); } });
    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [excParam, data]);
  // v0.9.1149 — "▸ Ne oldu?" çipi + satır-altı insight yuvası bu
  // listeden KALDIRILDI (operatör kararı 2026-08-17: detaya girince
  // Explain zaten var, satırdaki buton kötü görünüyordu; v0.9.1133'te
  // gelmişti). Worker-yazımı pasif aiSummary satırı KALIYOR — o buton
  // değil, sıfır-fetch metin. Problems/desen yuvalarına dokunulmadı.
  const openExcDetail = (g: ExceptionGroup) => {
    setDetail(g);
    setExcNotFound(false);
    setSearchParams(prev => withExcParam(prev, g.fingerprint), { replace: true });
  };
  const closeExcDetail = () => {
    setDetail(null);
    setExcNotFound(false);
    setSearchParams(prev => withExcParam(prev, null), { replace: true });
  };

  // Sort lives in the shared DataTable hook, serverSort mode
  // (v0.8.251 Services template): the hook owns the header UX, the
  // `s_exception-inbox` URL param and localStorage persistence; the
  // fetch below forwards the sanitized pair so a stale persisted id
  // (old column schema, hand-edited URL) never reaches the backend
  // ORDER BY. Must precede the fetch effect that consumes it.
  // v0.10.2023 (operatör 2026-11-12: "kolonlar yer değiştirebilir değil,
  // traces'te gibi") — kolon sırası /traces ile aynı kalıp: null = tanım
  // sırası (varsayılan görünüm aynen); sunucu tercihi BİR KEZ benimsenir,
  // operatörün sonraki değişiklikleri debounce'lu PUT ile sunucuya, ayrıca
  // localStorage'a (varsayılansa silinir). Genişlik imzası bildirilen
  // kolonlardan: sürükleme genişlikleri sıfırlamaz. Sıfırlama başlık ⋯
  // menüsündeki "Sütun sırasını sıfırla" (dt.reorder.reset, /traces ile
  // ortak). /traces'in "Columns ▾" klavye eşi BİLEREK yok: ui/ColumnsPicker
  // donmuş atom (uiImportRatchet tavanı 2), yeni içe aktaran giremez.
  const [colOrder, setColOrder] = useState<string[] | null>(() => {
    try { return parseStoredExcOrder(localStorage.getItem(EXC_COL_ORDER_LS_KEY)); } catch { return null; }
  });
  const colOrderIds = useMemo(() => resolveExcOrder(EXC_COL_IDS, colOrder), [colOrder]);
  const applyColOrder = useCallback((next: readonly string[]) => setColOrder([...next]), []);
  useEffect(() => {
    try {
      if (isDefaultExcOrder(EXC_COL_IDS, colOrderIds)) localStorage.removeItem(EXC_COL_ORDER_LS_KEY);
      else localStorage.setItem(EXC_COL_ORDER_LS_KEY, JSON.stringify(colOrderIds));
    } catch { /* private mode */ }
  }, [colOrderIds]);
  const prefs = useTablePrefs(EXC_PREF_KEY);
  const prefsAdopted = useRef(false);
  useEffect(() => {
    if (prefs.model === undefined || prefsAdopted.current) return;
    prefsAdopted.current = true;
    if (prefs.model) setColOrder(resolveExcOrder(EXC_COL_IDS, prefs.model.order));
  }, [prefs.model]);
  useEffect(() => {
    if (!prefsAdopted.current) return;
    if (prefs.model && prefs.model.order.join(',') === colOrderIds.join(',')) return;
    if (!prefs.model && isDefaultExcOrder(EXC_COL_IDS, colOrderIds)) return;
    prefs.save({ v: 1, order: colOrderIds, hidden: [], sig: EXC_PREF_KEY });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [colOrderIds]);
  const colModel = useMemo(() => ({
    value: { v: 1 as const, order: colOrderIds, hidden: [], sig: EXC_PREF_KEY },
    onChange: (m: { order: string[] }) => applyColOrder(m.order),
  }), [colOrderIds, applyColOrder]);

  const dt = useDataTable<ExceptionGroup>({
    columnModel: colModel,
    reorderable: true,
    // v0.10.703 — anahtar v2: eski kalıcı sıra (lastSeen) yeni öncelik
    // varsayılanını gölgelemesin; genişlikler sıfırlanır (bilinçli).
    // v0.10.1323 — anahtar v3: v0.10.831 öncesi hook sıralamayı MOUNT'ta da
    // yazıyordu, yani v2 kaydı çoğu tarayıcıda operatör seçimi değil eski
    // `priority` varsayılanının izi — yeni First seen varsayılanını
    // gölgelerdi. URL parametresi ADI v2'de kalır (sortUrlKey): paylaşılan
    // link ve kayıtlı görünümlerin `?s_exception-inbox-v2=` sırası çalışmaya
    // devam eder. Genişlikler eylem kolonu kalktığı için zaten sıfırlanıyor.
    storageKey: 'exception-inbox-v3',
    sortUrlKey: 's_exception-inbox-v2',
    sortIds: SORT_KEYS,
    columns: EXC_COLS,
    rows: data ?? [],
    serverSort: true,
    initialSort: DEFAULT_EXC_SORT,
  });
  const sortOk = (SORT_KEYS as readonly string[]).includes(dt.sort.id ?? '');
  const sortBy: SortKey = sortOk ? dt.sort.id as SortKey : DEFAULT_EXC_SORT.id;
  const sortDir = sortOk ? dt.sort.dir : DEFAULT_EXC_SORT.dir;

  // Exception groups inbox — separate query because it depends
  // on tab + service filter; couldn't be folded into the shared
  // anomaly hooks above.
  const qc = useQueryClient();
  // v0.9.941 (UX denetimi B1/K8) — ORTAM SÜZGECİ. Topbar seçicisi bu
  // sayfada GÖRÜNÜYOR ama uygulanmıyordu (bayrak açıkça kapalıydı):
  // operatör prod'u seçip int/uat exception'larını listede görmeye devam
  // ediyordu — seçicinin varlığı yalan söylüyordu. Sunucu env'i üye
  // servislere çözüp `service IN (…)` ile daraltıyor, yani daraltma
  // limit/offset'ten ÖNCE ısırıyor (filter-after-LIMIT sınıfına
  // düşmüyoruz).
  const [env] = useUrlEnv();
  // v0.10.2692 — liste isteği ile CSV dışa aktarımı AYNI süzgeçleri taşır.
  const listParams = (): ExceptionGroupsParams => ({
    state: tab, service: service || undefined,
    ownerTeam: ownerTeam || undefined, sreTeam: sreTeam || undefined,
    env: env || undefined,
    // v0.8.318 — sort + search are server-side across the whole set;
    // the client-side sort of one server page mis-prioritized ("top by
    // occurrences" was really "most-recent 50, reordered").
    sort: sortBy, dir: sortDir,
    q: committedSearch || undefined,
    // v0.9.315 — açık taban; v0.10.949 — varsayılan kipte taban YOK,
    // floor: 'default' ile sunucu seçer (taban + çoklu-servis istisnası).
    minOccurrences: !floorDefault && minOcc > 0 ? minOcc : undefined,
    floor: floorDefault ? 'default' : undefined,
    oracle: oracleFacetParam(oracleFacet), // v0.10.1092
    focus: focus ? 1 : undefined,
  });
  const refreshExceptionGroups = () => {
    if (dataRef.current && dataRef.current.length) {
      setRefreshing(true);
    } else {
      setData(undefined);
    }
    api.exceptionGroups({ ...listParams(), limit: PAGE_SIZE, offset: page * PAGE_SIZE })
      .then(d => {
        setData(d.items ?? []); setTotal(d.total ?? 0); setFloorMeta(readFloorMeta(d));
        setOracleCount(typeof d.oracleCount === 'number' ? d.oracleCount : -1);
        setLoadErr(null); setRefreshing(false);
      })
      // v0.9.858 (UX denetimi K6) — null hiçbir render dalına girmiyordu:
      // exception listesinin sorgu hatası BOŞ EKRAN demekti ve "exception
      // yok, temiziz" diye okunuyordu. Sinyal kaybının en pahalı yeri.
      .catch(e => {
        setData(null); setRefreshing(false);
        setLoadErr(e instanceof Error ? e.message : String(e));
      });
  };
  // Page reset on filter change is owned by setTab/setService/setTeam
  // (they delete ?page=); search resets it itself. A SORT change also
  // invalidates the page offset — that reset lives INSIDE the fetch
  // effect, guarded by a sig ref, so (a) a deep-linked ?page= survives
  // mount, and (b) sorting while on page N doesn't fire a wasted fetch
  // for the stale offset first (refreshExceptionGroups has no
  // cancellation — two in-flight fetches would race). It can't ride
  // the hook's onSortChange either: the hook's URL write and setPage
  // are separate same-tick setSearchParams calls, and the second would
  // clobber the first (the v0.8.253 URL-overwrite class).
  const sortSig = `${sortBy}.${sortDir}`;
  const lastSortSigRef = useRef(sortSig);
  useEffect(() => {
    if (lastSortSigRef.current !== sortSig) {
      lastSortSigRef.current = sortSig;
      if (page !== 0) { setPage(0); return; } // effect re-runs with page 0
    }
    refreshExceptionGroups();
    // eslint-disable-next-line react-hooks/exhaustive-deps
    // env (v0.9.941) dep listesinde: Topbar'dan ortam değiştirildiğinde
    // liste yeniden okunmalı, yoksa süzgeç bir sonraki başka değişikliğe
    // kadar uygulanmamış görünür.
  }, [tab, service, ownerTeam, sreTeam, env, page, sortSig, committedSearch, minOcc, floorDefault, oracleFacet, focus]); // v0.10.949 — ?minOcc=5 ↔ param yok aynı minOcc, farklı kip; v0.10.1092 — Oracle çipi


  useEffect(() => {
    if (!isAdmin) return;
    api.listUsers().then(u => setUsers(u ?? [])).catch(() => {});
  }, [isAdmin]);

  // Team dropdown options come from the service catalog (not the loaded
  // page), so a pick never collapses the list of teams to choose from —
  // same source the alert-rules section + Services page use.
  const catalogQ = useServicesMetadata();
  // v0.8.330 — case-insensitive dedup: mixed-casing team attrs
  // ("orionSY"/"Orionsy") listed the same team twice.
  const ownerTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(catalogQ.data ?? {}).map(m => m.ownerTeam)),
    [catalogQ.data]);
  const sreTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(catalogQ.data ?? {}).map(m => m.sreTeam)),
    [catalogQ.data]);

  // v0.8.318 — the server owns filtering AND ordering now (q=/sort=/dir=
  // across the whole paginated set); the page renders rows verbatim. The
  // old client-side sort of one 50-row server page mis-prioritized, and
  // the client search read as "no results" for matches on other pages.
  const filtered = data ?? [];

  // v0.10.2025 (operatör 2026-11-12, öneri A) — başlık hunisi: /traces
  // v0.10.1511'in kabuğu (ColumnFilterShell: aynı tetik, etkin işaret,
  // Temizle). Gövdeler bu sayfanın MEVCUT süzgeç durumuna yazar — tek
  // doğruluk kaynağı URL: Service → `service` (setService), Exception →
  // `q` (üst satırdaki aramayla AYNI taslak; debounce aynı), State → `tab`
  // (setTab; Inbox varsayılanı ve minOcc dokunulmadı). Yeni parametre ve
  // yeni sorgu yok: servis listesi ServicePicker'ın sunucu araması
  // (/api/service-names). Huni başlığın içinde → kolonla birlikte taşınır.
  const renderExcHead = (c: { id: string; label: string }): ReactNode => {
    let shell: ReactNode = null;
    if (c.id === 'service') {
      shell = (
        <ColumnFilterShell label={c.label} active={!!service} summary={service}
          onClear={() => setService('')}>
          {close => <ExcServiceFilterBody value={service} onPick={v => { setService(v); close(); }} />}
        </ColumnFilterShell>
      );
    } else if (c.id === 'type') {
      shell = (
        <ColumnFilterShell label={c.label} active={!!committedSearch} summary={committedSearch}
          onClear={() => setSearch('')}>
          {close => (
            <SearchField value={search} onChange={setSearch} width="100%" autoFocus
              aria-label={uiT('ui.m.searchAnomalyTypeOrMessage')} placeholder={uiT('ui.m.searchTypeMessage')}
              onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); close(); } }} />
          )}
        </ColumnFilterShell>
      );
    } else if (c.id === 'state') {
      const cur = TABS.find(t => t.key === tab);
      shell = (
        <ColumnFilterShell label={c.label} active={tab !== EXCEPTION_TAB_DEFAULT} summary={cur?.label ?? tab}
          onClear={() => setTab(EXCEPTION_TAB_DEFAULT)}>
          {close => (
            <div className="tcf-list" role="radiogroup" aria-label={c.label}>
              {TABS.map(t => (
                <label key={t.key} className="tcf-row tcf-row--check" title={exceptionTabHint(t, lang)}>
                  <input type="radio" name="exc-state-filter" checked={tab === t.key}
                    onChange={() => { setTab(t.key); close(); }} />
                  <span>{t.label}</span>
                </label>
              ))}
            </div>
          )}
        </ColumnFilterShell>
      );
    }
    if (!shell) return c.label;
    return (
      <span className="tcf-th">
        <span className="tcf-th-l">{c.label}</span>
        {shell}
      </span>
    );
  };
  // v0.10.967 — tablo standardı T12 (dilim 5): yükleniyor / hata / eşleşme
  // yok / boş tablonun İÇİNDE; başlık, eşik şeridi ve Pager yerinde. Hata
  // aynı sunucu metnini ve aynı ↻ Retry'ı (refreshExceptionGroups) taşır;
  // hata `data`yı null'a çektiği için bayat sayfa hatayla yan yana kalmaz.
  // Eşleşme yok = isteğin kendisi kullanıcı süzgeci taşıdı (servis, takım,
  // arama — hepsi sunucuda); sekme ve occurrence tabanı süzgeç değil (taban
  // şeridi gizlenen sayıyı kendisi söyler).
  const excFiltered = !!(service || ownerTeam || sreTeam || committedSearch || oracleFacet !== 'all');
  const excTableState: Omit<DataTableStateProps<ExceptionGroup>, 'dt'> =
    data === undefined ? { kind: 'loading' }
    : data === null ? {
      kind: 'error', onRetry: refreshExceptionGroups,
      ...(loadErr ? { message: tf('excl.err', lang, { e: loadErr }) } : {}),
    }
    : excFiltered ? { kind: 'no-match', message: tf('excl.noMatch', lang, { tab }) }
    : { kind: 'empty', message: focus ? tl('excl.focus.empty', lang) : excEmptyMessage(tab, lang) };

  const userById = useMemo(() => {
    const m = new Map<string, UserRow>();
    users.forEach(u => m.set(u.id, u));
    return m;
  }, [users]);

  const setAssignee = async (g: ExceptionGroup, userId: string) => {
    try {
      await api.assignExceptionGroup(g.fingerprint, userId);
      refreshExceptionGroups();
    } catch (err) { alert(humanize(err)); }
  };
  const toggleExpand = (fp: string) => {
    const next = ux.exception.includes(fp) ? ux.exception.filter(x => x !== fp) : [...ux.exception, fp];
    setUx({ exception: next });
  };

  // Full in-page exception-group detail (prototype design-parity). Clicking a
  // row opens it; back returns to this list. Caret still toggles the inline
  // quick-peek (SamplesPanel) so both affordances coexist. Shareable via
  // ?exc=<fingerprint> (openExcDetail/closeExcDetail keep the URL in sync).
  if (detail) {
    return (
      <>
        <Topbar title={tn('nav.problems')} showEnv envApplies />
        <ProblemDetail
          group={detail}
          isAdmin={isAdmin}
          onBack={closeExcDetail}
          onChanged={() => { refreshExceptionGroups(); qc.invalidateQueries({ queryKey: keys.anomalies.all }); }}
        />
      </>
    );
  }
  // A shared ?exc=<fingerprint> link that doesn't resolve — the group
  // was purged, or the id is stale/malformed. Honest empty state
  // instead of silently falling through to the list.
  if (excParam && excNotFound) {
    return (
      <>
        <Topbar title={tn('nav.problems')} showEnv envApplies />
        <PageShell>
          <Empty icon="❓" title={uiT('ui.m.exceptionNotFound')}>
            {tl('exc.notFound', lang)}{' '}
            <Button variant="secondary" size="sm" onClick={closeExcDetail}>← {tn('nav.problems')}</Button>
          </Empty>
        </PageShell>
      </>
    );
  }
  if (excParam && !excNotFound) {
    return (
      <>
        <Topbar title={tn('nav.problems')} showEnv envApplies />
        <PageShell><Spinner /></PageShell>
      </>
    );
  }

  // v0.8.426/428 — a firing alert problem opens as a Variant-B
  // full-page detail on the same route (?problem=<id>). The classic
  // table list stays MOUNTED underneath (display:none) so facet /
  // team / bulk-selection state survives "← Exceptions" / Esc.
  const problemParam = searchParams.get('problem');

  return (
    <>
      {/* v0.9.323 — this list is exception GROUPS; "Problems" now names the
          merged triage queue at /inbox. Same page, same route, honest label. */}
      {!problemParam && <Topbar title={tn('nav.problems')} showEnv envApplies />}
      {/* Hidden (NOT unmounted) while the full-page detail is open — facet /
          team / bulk-selection state survives "← Exceptions" / Esc.
          v0.9.981 (D3.1) — kap artık `id="content"` YERİNE `.page-body`.
          Eski yorum "duplicate #content id burada inert" diyerek kendi
          gerekçesini yazıyordu: doğruydu AMA yalnız `useContentWidth`in
          bugünkü çağrı listesi (Dashboard / ServiceCharts / Explore)
          sayesinde. Bu sayfaya bir sparkline eklendiği gün
          `getElementById('content')` GİZLİ düğümü döndürür (clientWidth 0)
          ve grafik adımı sessizce yanlış hesaplanır. Sınıfa geçmek
          gerekçeyi çağrı listesine bağımlı olmaktan çıkarıyor. */}
      <div className="page-body" style={problemParam ? { display: 'none' } : undefined}>
        <TriageCrumb label={uiT('ui.m.crumbErrors')} />
        <SavedViewsBar page="problems" />

        {/* ── 1. Exception inbox (top of page) ─────────────────
            Per-group state machine the operator triages: New →
            Ack → Resolved/Ignored. Sits at the very top because
            it's the most actionable signal in the product —
            this is the assignable queue an SRE works through. */}
        <TabStrip ariaLabel={tl('excl.tabs.aria', lang)} value={tab} onChange={setTab}
          tabs={TABS.map(t => ({ key: t.key, label: t.label, title: exceptionTabHint(t, lang) }))} />

        <PageControls sticky actions={<ExportButton full={user?.role === 'admin'} onExport={() => api.exportExceptionGroupsCSV(listParams())} />}>
          <ServicePicker value={service} onChange={setService}
            placeholder={uiT('ui.m.service5')} width={170} />
          {/* v0.9.1003 (etkileşim denetimi O4) — `/` sayfanın ASIL
              aramasına iner. İşaretsizken GlobalShortcuts fallback'i
              bardaki ilk metin kutusunu (ServicePicker) seçiyordu. */}
          {/* v0.9.1004 (M2/O5) — dar ekranda yüzeyde kalan kontrol. */}
          <SearchField value={search} onChange={setSearch}
            data-shortcut-search data-pc-lead
            aria-label={uiT('ui.m.searchAnomalyTypeOrMessage')}
            hint="/"
            placeholder={uiT('ui.m.searchTypeMessage')} width={260} />
          {/* Owner (ug-team) / SRE (sy-team) team filter — plain <select>
              for these small catalog-derived sets (frontend-design-system
              §3, eski frontend-conventions), resolved server-side so the narrowing is correct across
              the whole paginated inbox, not just the loaded page. */}
          <select value={ownerTeam} onChange={e => setTeam('owner', e.target.value)}
            aria-label={uiT('ui.m.filterByOwnerTeam')} style={{ minWidth: 130 }}>
            <option value="">{uiT('ui.m.allOwnerTeams')}</option>
            {ownerTeamOptions.map(t => <option key={t} value={t}>{t}</option>)}
          </select>
          <select value={sreTeam} onChange={e => setTeam('sre', e.target.value)}
            aria-label={uiT('ui.m.filterBySreTeam')} style={{ minWidth: 130 }}>
            <option value="">{uiT('ui.m.allSreTeams')}</option>
            {sreTeamOptions.map(t => <option key={t} value={t}>{t}</option>)}
          </select>
          {/* v0.10.1092 — Oracle hata tablosu grupları: varsayılan DAHİL; tek tıkla
              yalnız onlar ya da onlarsız. Oracle kaynağı tanımlı değilse gizli. */}
          {(oracleCount >= 0 || oracleFacet !== 'all') && (
            <SegmentedControl<OracleFacet> size="sm" aria-label={tl('excl.ora.aria', lang)}
              value={oracleFacet} onChange={setOracleFacet}
              title={tl('excl.ora.title', lang)}
              options={[
                { value: 'all', label: tl('excl.ora.all', lang), title: tl('excl.ora.all.title', lang) },
                { value: 'only', label: oracleFacetLabels(oraLabel, oracleCount, fmtNum, lang).only, title: tl('excl.ora.only.title', lang) },
                { value: 'exclude', label: oracleFacetLabels(oraLabel, oracleCount, fmtNum, lang).exclude, title: tl('excl.ora.exclude.title', lang) },
              ]} />
          )}
          <span style={{ color: 'var(--text3)', fontSize: 12, marginLeft: 'auto' }}>
            {total > 0 && (
              <>
                {page * PAGE_SIZE + 1}–{Math.min((page + 1) * PAGE_SIZE, total)} {uiT('ui.m.ofGroups', { n: fmtNum(total) })}
                {search.trim() && <> · {uiT('ui.m.pageMatch', { n: filtered.length })}</>}
              </>
            )}
          </span>
        </PageControls>

        {/* v0.9.315 (operatör) — occurrence eşiği ŞERİDİ. Süzgecin
            kendisi kadar önemli: bir kez düşen nadir bir exception
            gerçekten önemli olan olabilir, ve onu söylemeden saklamak
            bu deponun tekrar eden hata sınıfı. Eşik yazılı, kaldırmak
            tek tık. */}
        {data && (
          <div style={{
            display: 'flex', alignItems: 'center', gap: 8,
            fontSize: 11.5, color: 'var(--text3)', marginBottom: 8,
          }}>
            {focus ? (
              <>
                <span title={tl('excl.focus.title', lang)}>
                  {tl('excl.focus.on', lang)}
                  {(floorMeta.hiddenByFocus ?? 0) > 0 && <> {tf('excl.focus.hidden', lang, { n: fmtNum(floorMeta.hiddenByFocus ?? 0) })}</>}
                </span>
                <Button variant="ghost" size="sm" onClick={() => setFocusView(false)}>{tl('excl.focus.showAll', lang)}</Button>
              </>
            ) : minOcc > 0 && floorDefault ? (
              // v0.10.949 — varsayılan kip (Inbox ile aynı şerit). Gizlenen
              // sayı sunucudan (tabansız sayım − toplam), yani "tabanın
              // altında, tek serviste" olanlar (v0.10.949 — regressed değil).
              <>
                <span title={spreadOff ? spreadOffFloorTitle(defFloor, lang) : defaultFloorTitle(defFloor, floorMeta.spreadWindowMin, lang)}>
                  {/* v0.10.949 — regressed istisnası her iki dilde (yayılımdan bağımsız, operatör kararı 2026-09-26). */}
                  {uiRich(spreadOff ? 'ui.m.floorPlain' : 'ui.m.floorSpread', {
                    a: <b style={{ color: 'var(--text2)' }}>{defFloor}+</b>,
                    b: floorMeta.spreadWindowMin ? ` (±${floorMeta.spreadWindowMin} ${uiT('ui.m.minUnit')})` : '',
                  })}
                  {floorMeta.floorDefault === true && (floorMeta.hiddenByMinOcc ?? 0) > 0 && <> · {uiRich(spreadOff ? 'ui.m.floorHidden' : 'ui.m.floorHiddenBelow', { a: <b style={{ color: 'var(--text2)' }}>{floorMeta.hiddenByMinOcc}</b>, b: defFloor })}</>}
                </span>
                <Button variant="ghost" size="sm" onClick={() => setMinOcc(0)}>{uiT('ui.m.showAll')}</Button>
                <Button variant="ghost" size="sm" onClick={() => setMinOcc(10)}>10+</Button>
              </>
            ) : minOcc > 0 ? (
              <>
                <span title={tl('inbox.minOcc.title', lang)}>
                  {uiRich('ui.m.floorOcc', { a: <b style={{ color: 'var(--text2)' }}>{minOcc}+</b> })}
                  {/* v0.10.949 — /problems da gizlenen sayıyı alıyor (yeni, ek alan). */}
                  {(floorMeta.hiddenByMinOcc ?? 0) > 0 && <> — {uiRich('ui.m.floorHidden', { a: <b style={{ color: 'var(--text2)' }}>{floorMeta.hiddenByMinOcc}</b> })}</>}
                </span>
                <Button variant="ghost" size="sm" onClick={() => setMinOcc(0)}>{uiT('ui.m.showAll')}</Button>
                {minOcc !== 10 && (
                  <Button variant="ghost" size="sm" onClick={() => setMinOcc(10)}>10+</Button>
                )}
              </>
            ) : (
              <>
                <span>{uiT('ui.m.floorAll')}</span>
                <Button variant="ghost" size="sm" onClick={() => setMinOcc(DEFAULT_MIN_OCC)}>{tf('inbox.minOcc.default', lang, { n: DEFAULT_MIN_OCC })}</Button>
              </>
            )}
            {searchParams.get('view') === 'all' && (
              <Button variant="ghost" size="sm" onClick={() => setFocusView(true)}>{tl('excl.focus.only', lang)}</Button>
            )}
          </div>
        )}
        <div className="table-wrap soft-wait"
          aria-busy={refreshing}>
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} leading={[24]} />
            <DataTableHead dt={dt}
              leading={<th style={{ width: 24 }}></th>}
              renderLabel={renderExcHead} />
            <tbody>
              {filtered.length === 0 ? <DataTableState dt={dt} leading={[24]} {...excTableState} /> : filtered.map(g => {
                const open = expanded.has(g.fingerprint);
                const spread = spreadOf(g); // v0.10.949
                const ora = isOracleGroup(g); // v0.10.1092
                // v0.10.221 — düz hücreler gerçek <Link> (orta tık yeni
                // sekme); caret/servis/assignee hücreleri kendi tıklarını
                // taşır, satır onClick'i kalan boşluk için kalıyor.
                const excHref = excDetailHref(location.pathname, searchParams, g.fingerprint);
                // v0.10.2023 — hücreler kullanıcı kolon sırasıyla (dt.visibleColumns,
                // başlıkla aynı liste; hideCss konumu da buna dayanır).
                const cells: Record<string, ReactNode> = {
                  priority: <td className="row-cell"><Link to={excHref} replace className="row-link" onClick={e => e.stopPropagation()}>{g.priority ? <PriorityBadge p={g.priority} reason={prioReasonTitle(g.priorityReason, g.priorityReasonMsg, lang)} label={chronicLabel(g.priorityReasonMsg, lang)} /> : <span style={{ color: 'var(--text3)' }}>—</span>}</Link></td>,
                  state: <td className="row-cell"><Link to={excHref} replace className="row-link" onClick={e => e.stopPropagation()}><StateBadge s={g.state} /></Link></td>,
                  service: <td>
                    {/* v0.9.966 — grubun KENDİ ömrü (firstSeen→
                        lastSeen). ProblemDetail aynı satır tipi için
                        zaten bu pencereyi kullanıyor; listeden ve
                        detaydan açılan servis sayfası aynı zamana
                        bakmalı. */}
                    {ora && isSyntheticOracleService(g.service) ? (
                      // v0.10.1092 — servisi çözülemeyen Oracle grubu: sentetik ad, link yok.
                      <span className="mono cell-faint" title={tl('exc.svc.unresolved', lang)}>{g.service}</span>
                    ) : (
                      <EntityLink to={{ kind: 'service', name: g.service, opts: { range: { fromNs: g.firstSeen, toNs: g.lastSeen } } }}
                        onClick={e => e.stopPropagation()}
                        className="mono">
                        {g.service}
                      </EntityLink>
                    )}
                    {/* v0.10.1092 — Oracle grubu: etkilenen servislerin ilk 3'ü (baskın yukarıda). */}
                    {ora && (g.oracle?.serviceCount ?? 0) > 1 && (
                      <div className="cell-faint" title={(g.oracle?.services ?? []).map(sv => sv.name).join(', ')}
                        style={{ marginTop: 2, fontSize: 10.5, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                        {tf('excl.moreSvc', lang, { n: (g.oracle?.serviceCount ?? 1) - 1 })}
                      </div>
                    )}
                    {/* v0.10.949 — aynı exception aynı anda N serviste (Inbox ile aynı işaret). */}
                    {spread && (
                      <div className="cell-faint" title={spreadTitle(spread.n, spread.partners, floorMeta.spreadWindowMin, lang)}
                        style={{ display: 'flex', alignItems: 'center', gap: 4, marginTop: 2, fontSize: 10.5, whiteSpace: 'nowrap' }}>
                        <span className="dot" aria-hidden="true"
                          style={{ width: 6, height: 6, borderRadius: '50%', background: 'currentColor', flex: 'none' }} />
                        {tf('inbox.spread', lang, { n: spread.n })}
                      </div>
                    )}
                  </td>,
                  type: <td className="row-cell">
                    <Link to={excHref} replace className="row-link" onClick={e => e.stopPropagation()}>
                    {/* v0.10.1084 — başlık hücresi Problems kuyruğuyla ORTAK
                        bileşen (TriageTitleCell; operatör: "Exceptions'taki
                        format güzel"): tip (mono, hata rengi) + mesaj + AI.
                        v0.10.1068 — tip "…" ile kırpılır (dt-trunc).
                        v0.9.1133 — AI özeti PASİF: payload'da zaten var, sıfır
                        fetch; yoksa hiçbir şey çizilmez. stripMarkdown ŞART
                        (kırpılmış yüzeyde `**` dökülür, v0.9.641/696). */}
                    <TriageTitleCell
                      title={ora ? oracleRowTitle(g) : g.type}
                      code
                      chips={<>
                        {/* v0.10.1092 — Oracle hata tablosu grubu rozeti. */}
                        {ora && (
                          <Badge tone="info" style={{ fontSize: 9, padding: '0 5px' }}
                            title={tl('exc.ora.title', lang)}>
                            {oraLabel}
                          </Badge>
                        )}
                        {/* First observed within the last hour — the
                           highest-signal marker for an SRE scanning the
                           list in the morning. v0.9.314 — "<1h", not
                           "NEW" (NEW is the STATE column's word). */}
                        {Date.now() - g.firstSeen / 1e6 < 60 * 60 * 1000 && (
                          <span className="badge b-warn" style={{ fontSize: 9, padding: '0 5px' }}
                            title={uiT('ui.m.firstSeenWithinTheLastHour')}>
                            {uiT('ui.m.x1h')}
                          </span>
                        )}
                      </>}
                      detail={ora ? oracleRowDetail(g, oraLabel, lang) : (g.message || '—')}
                      detailTitle={ora ? oracleRowTooltip(g, oraLabel, lang) : g.message}
                      detailMono={!ora}
                      ai={g.aiSummary ? stripMarkdown(g.aiSummary) : undefined} />
                    </Link>
                  </td>,
                  occurrences: <td className="num row-cell cell-strong cell-err">
                    <Link to={excHref} replace className="row-link" onClick={e => e.stopPropagation()}>{fmtNum(Number(g.occurrences))}</Link>
                  </td>,
                  // v0.10.739 — tarih damgası 13 px (.ib-when, Inbox 736 ile aynı).
                  // v0.10.1068 — yılsız damga (tsCompact), tam damga title'da.
                  firstSeen: <td className="mono row-cell ib-when cell-faint" title={tsLong(g.firstSeen)}><Link to={excHref} replace className="row-link" onClick={e => e.stopPropagation()}>{tsCompact(g.firstSeen)}</Link></td>,
                  lastSeen: <td className="mono row-cell ib-when cell-faint" title={tsLong(g.lastSeen)}><Link to={excHref} replace className="row-link" onClick={e => e.stopPropagation()}>{tsCompact(g.lastSeen)}</Link></td>,
                  assignee: <td onClick={e => e.stopPropagation()}>
                    {isAdmin ? (
                      // v0.10.1068 — seçici hücreye sığar (eskiden 160 px sabit, 120 px hücrede kesiliyordu).
                      <select value={g.assignee} onChange={e => setAssignee(g, e.target.value)}
                        style={{ fontSize: 11, maxWidth: '100%' }}>
                        <option value="">{uiT('ui.m.unassigned')}</option>
                        {users.map(u => (
                          <option key={u.id} value={u.id}>{u.email}</option>
                        ))}
                      </select>
                    ) : (
                      <span style={{ fontSize: 11, color: 'var(--text2)' }}>
                        {g.assignee ? (userById.get(g.assignee)?.email ?? g.assignee) : '—'}
                      </span>
                    )}
                  </td>,
                };
                return (
                  <Fragment key={g.fingerprint}>
                    <tr {...rowActivation(() => openExcDetail(g))}
                      // v0.10.925 — ayrı onKeyDown rowActivation'ınkini eziyordu
                      // (hedef denetimsiz): caret/eylem düğmesindeki Enter detayı
                      // açıyordu. Enter/Boşluk → detay, yalnız satır odaktayken.
                      // v0.10.924 — buton rolü rowActivation yayılımından geliyor
                      // (tıklanabilir <tr> sözleşmesi, D3); tekrar eden literal kalktı.
                      aria-expanded={open}>
                      <td className="cell-faint" style={{ textAlign: 'center' }}
                        title={open ? uiT('ui.m.hideOccurrences') : uiT('ui.m.peekOccurrences')}
                        onClick={e => { e.stopPropagation(); toggleExpand(g.fingerprint); }}>
                        {open
                          ? <ChevronDown size={13} strokeWidth={1.75} style={{ verticalAlign: 'middle' }} />
                          : <ChevronRight size={13} strokeWidth={1.75} style={{ verticalAlign: 'middle' }} />}
                      </td>
                      {dt.visibleColumns.map(c => <Fragment key={c.id}>{cells[c.id]}</Fragment>)}
                    </tr>
                    {open && (
                      <tr>
                        {/* v0.10.945 — `row-detail` değil: örnek kartları bg2, o zeminde kaybolurlar; bg1 bilerek. */}
                        <td colSpan={9} style={{
                          background: 'var(--bg1)', padding: '10px 16px',
                          borderTop: '1px solid var(--divider)',
                        }}>
                          <SamplesPanel fingerprint={g.fingerprint} occurrences={Number(g.occurrences)} />
                        </td>
                      </tr>
                    )}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
        {/* v0.9.1015 — paylaşılan sözleşme (v0.9.1014). Elle çizilmiş
            şerit üç yerde ayrışıyordu: sağa yaslıydı (Gutenberg'e göre
            "ileri" sağda olmalı ama şeridin KENDİSİ ortada/solda
            başlamalı), yapışkan değildi (50 satırlık bir tabloda Next
            ekranın dışında kalıyordu) ve İKİ butonu da ikincildi — yani
            baskın eylem yoktu. Sayı burada KESİN: /api/anomalies grup
            sayısını tam döndürüyor, tavan yok, dolayısıyla son sayfa hem
            türetiliyor hem ulaşılabiliyor. */}
        {data && total > PAGE_SIZE && (
          <Pager mode="offset" count="exact" total={total}
            page={page} pageSize={PAGE_SIZE} onPage={setPage}
            lastReachablePage={Math.max(0, Math.ceil(total / PAGE_SIZE) - 1)} />
        )}
      </div>
      {problemParam && (
        <>
          {/* Singular: this is ONE problem, reached from a notification deep
              link. Plural "Problems" is the merged queue (v0.9.323). v0.10.2170
              — Topbar host'tan buraya taşındı (görünüm aynı). */}
          <Topbar title={tn('page.problem')} showEnv envApplies />
          {/* v0.10.1032 (inceleme) — kimlikle anahtarlı: A'dan B'ye geçişte
              açılır bölümlerin ve triyajın meşgul/hata durumu taşınmaz. */}
          <AlertProblemHost
            key={problemParam}
            id={problemParam}
            isAdmin={isAdmin}
            backLabel={`← ${tn('nav.problems')}`}
            onBack={() => setSearchParams(prev => withProblemParam(prev, null), { replace: true })}
          />
        </>
      )}
    </>
  );
}

// ExcServiceFilterBody — v0.10.2025: Service hunisinin gövdesi. Liste
// ServicePicker'ın AYNI sunucu araması (usePickerSearch → /api/service-names,
// 180 ms debounce); tam katalog yok, sayfadaki örnekten doğrulama yok.
// ServicePicker'ın kendisi değil: onun açılır listesi body'ye portal ediliyor
// ve huni popover'ının dış-tık kapanışı seçimden önce onu söküyor.
function ExcServiceFilterBody({ value, onPick }: { value: string; onPick: (v: string) => void }) {
  const tr = useT();
  const lang = useLang();
  const [q, setQ] = useState('');
  const res = usePickerSearch(q.trim(), '', s => api.serviceNames(s, 50).then(r => ({ items: r.names, total: r.total })));
  const rows = value && !res.items.includes(value) && (!q || value.includes(q.trim())) ? [value, ...res.items] : res.items;
  return (
    <>
      <SearchField value={q} onChange={setQ} width="100%" autoFocus
        aria-label={tr('traces.colFilter.search')} placeholder={tr('traces.colFilter.search')}
        onKeyDown={e => { if (e.key === 'Enter' && rows[0]) { e.preventDefault(); onPick(rows[0]); } }} />
      <div className="tcf-list" role="radiogroup" aria-label={uiT('ui.m.service')} aria-busy={res.status === 'loading'}>
        {res.status === 'loading' && res.items.length === 0 && <div className="tcf-state"><Spinner /></div>}
        {res.status === 'error' && <div className="tcf-state tcf-err">{tr('traces.colFilter.error')}</div>}
        {res.status === undefined && rows.length === 0 && <div className="tcf-state">{tl('excl.svc.none', lang)}</div>}
        {rows.map(name => (
          <label key={name} className="tcf-row tcf-row--check" title={name}>
            <input type="radio" name="exc-service-filter" checked={name === value} onChange={() => onPick(name)} />
            <span className="mono tcf-v">{name}</span>
          </label>
        ))}
      </div>
      {res.total > res.items.length && (
        <p className="tcf-hint">{tf('excl.svc.more', lang, { total: fmtNum(res.total), n: res.items.length })}</p>
      )}
    </>
  );
}

// SamplesPanel — fetches recent occurrences for the group and lists them
// as collapsible cards. Stacktraces are folded by default; trace/span IDs
// link out to the waterfall.
function SamplesPanel({ fingerprint, occurrences }: { fingerprint: string; occurrences?: number }) {
  const lang = useLang(); // v0.10.2289 — boş örnek cümlesi arayüz dilinde
  const [samples, setSamples] = useState<ExceptionSample[] | null | undefined>(undefined);
  // v0.9.795 — boş listenin nedenini zarf söyler (tavan / pencere bitti /
  // gerçekten yok); tek bir "capped" bayrağı üçünü aynı cümleye sıkıştırıyordu.
  const [scan, setScan] = useState<SampleScanEnvelope>(null);
  const [limit, setLimit] = useState(10);
  const [err, setErr] = useState<string | null>(null);
  const [retry, setRetry] = useState(0);
  // v0.9.314 — the total the table no longer shows. Kept here rather
  // than dropped: how often a group fires is real context ONCE you are
  // looking at the group, it was only misleading as a scan-time column.

  useEffect(() => {
    setSamples(undefined);
    api.exceptionGroupSamples(fingerprint, limit)
      .then(r => { setSamples(r?.samples ?? []); setScan(r ?? null); setErr(null); })
      .catch(e => { setSamples(null); setErr(e instanceof Error ? e.message : String(e)); });
  }, [fingerprint, limit, retry]);

  if (samples === undefined) return <Spinner />;
  // v0.9.858 (UX denetimi K6) — hata "No sample occurrences found." olarak
  // sunuluyordu: taranmış-ama-boş ile sorgu-düştü ayırt edilemiyordu.
  if (samples === null) {
    return <QueryErrorInline text={err ? uiT('ui.m.samplesCouldNotBeLoaded', { a: err }) : uiT('ui.m.samplesCouldNotBeLoaded2')}
      onRetry={() => setRetry(n => n + 1)} />;
  }
  // v0.9.867 — `!samples ||` buradan SİLİNDİ: null dalı yukarıda kendi
  // dönüşüne kavuştuğu için (v0.9.858) artık ölü, ama null-yutan guard'ın
  // birebir yazım şekli olduğu için okuyanı yanıltıyor ve hata dalı bir gün
  // yer değiştirirse sınıfı sessizce geri getirir.
  if (samples.length === 0) {
    const note = emptySamplesNote(scan, 'No sample occurrences found.', lang);
    return (
      <div style={{ color: note.warn ? 'var(--warn)' : 'var(--text3)', fontSize: 12 }}>
        {note.text}
      </div>
    );
  }

  const distinct = new Set(samples.map(s => s.message)).size;

  return (
    <div>
      <div style={{ display: 'flex', alignItems: 'center', marginBottom: 8 }}>
        <span style={{ fontSize: 12, color: 'var(--text2)', fontWeight: 600 }}>
          {occurrences != null && occurrences > 0 && (
            <span style={{ color: 'var(--err)', marginRight: 6 }}
              title={uiT('ui.m.totalTimesThisExceptionGroupHas')}>
              {fmtNum(occurrences)}×
            </span>
          )}
          {uiT('ui.m.recentOccurrences')}
        </span>
        {distinct > 1 && (
          <span style={{ marginLeft: 8, fontSize: 11, color: 'var(--text3)' }}>
            · {distinct} {uiT('ui.m.distinctMessagesObservedInThisGroup')}
          </span>
        )}
        <span style={{ flex: 1 }} />
        <label style={{ fontSize: 11, color: 'var(--text3)', marginRight: 6 }}>{uiT('ui.m.show')}</label>
        <select value={limit} onChange={e => setLimit(parseInt(e.target.value))}
          style={{ fontSize: 11 }}>
          <option value={5}>5</option>
          <option value={10}>10</option>
          <option value={25}>25</option>
          <option value={50}>50</option>
        </select>
      </div>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {samples.map((s, i) => <SampleCard key={`${s.spanId}-${i}`} sample={s} index={i + 1} />)}
      </div>
    </div>
  );
}

function SampleCard({ sample, index }: { sample: ExceptionSample; index: number }) {
  const [showTrace, setShowTrace] = useState(false);
  const hasTrace = sample.stacktrace.trim().length > 0;
  return (
    <div style={{
      background: 'var(--bg2)', border: '1px solid var(--border)',
      borderRadius: 6, padding: 10,
    }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, fontSize: 12 }}>
        <span style={{ color: 'var(--text3)', fontFamily: 'var(--font-mono)' }}>#{index}</span>
        {/* v0.10.1104 — Oracle grubunda Coremetry'de olmayan trace linksiz.
            v0.10.1369 — tam id + kopyala; Tempo'da bulunan link + "Tempo". */}
        <SampleTraceId s={sample} chars={12} />
        <span style={{ color: 'var(--text2)', fontFamily: 'var(--font-mono)', fontSize: 11 }}>
          span <code>{sample.spanId.slice(0, 8)}</code>
          {sample.spanName && <> · <b>{sample.spanName}</b></>}
        </span>
        <span style={{ flex: 1 }} />
        <span style={{ color: 'var(--text3)', fontSize: 11 }}>{tsLong(sample.time)}</span>
      </div>
      {sample.message && (
        <div style={{ fontSize: 12, color: 'var(--text)', marginTop: 6,
                      fontFamily: 'var(--font-mono)', wordBreak: 'break-word' }}>
          {sample.message}
        </div>
      )}
      {sample.statusMsg && sample.statusMsg !== sample.message && (
        <div style={{ fontSize: 11, color: 'var(--text2)', marginTop: 4, fontFamily: 'var(--font-mono)' }}>
          {uiT('ui.m.status2')} {sample.statusMsg}
        </div>
      )}
      {hasTrace && (
        <>
          <Button variant="secondary" size="sm" style={{ marginTop: 8 }}
            onClick={() => setShowTrace(t => !t)}>
            {showTrace
              ? <><ChevronDown size={12} strokeWidth={1.75} /> {uiT('ui.m.hideStacktrace')}</>
              : <><ChevronRight size={12} strokeWidth={1.75} /> {uiT('ui.m.showStacktrace')}</>}
          </Button>
          {showTrace && (
            <pre style={{
              marginTop: 6, padding: 10, background: 'var(--bg)',
              border: '1px solid var(--border)', borderRadius: 4,
              fontSize: 11, lineHeight: 1.45, overflow: 'auto', maxHeight: 280,
              whiteSpace: 'pre',
            }}>{sample.stacktrace}</pre>
          )}
        </>
      )}
    </div>
  );
}

function StateBadge({ s }: { s: ExceptionGroupState }) {
  // v0.10.922 (sade palet adım 1) — ton artık tek sözlükten
  // (ProblemDetail STATUS_TONE, Inbox + Problems + detay ile aynı):
  // new/regressed amber (dikkat, alarm değil), acknowledged/ignored nötr,
  // resolved yeşil (geçiş). Eskiden new kırmızı, acknowledged maviydi —
  // aynı durum detay sayfasında başka tonda basılıyordu.
  //
  // v0.10.1037 (operatör: "Exceptions'ta NEW ile REGRESSED renkleri aynı,
  // düzelt.") — new artık NÖTR (triaj görmemiş grubun normal durumu, open
  // gibi; K5), amber yalnız regressed'te: neredeyse her satır amber NEW iken
  // çözülüp geri gelen grup göze çarpmıyordu. Değişiklik sözlükte
  // (statusTone.tsx STATUS_TONE); kelime ve NEW ipucu aynen.
  //
  // v0.9.314 (operatör) — untriaged reads NEW again, which is what the
  // column actually stores (exception_groups.state DEFAULT 'new').
  //
  // v0.8.382 had renamed it to OPEN for a real reason: the word
  // collided with the yellow first-seen-recently chip beside the
  // exception type, so a weeks-old untriaged group looked identical to
  // something that arrived this morning. Flipping the label back alone
  // would restore exactly that confusion — so the CHIP was renamed to
  // "<1h" in the same change. One word, one meaning: NEW = nobody has
  // triaged this; <1h = this did not exist an hour ago.
  const label = stateText(s, true);
  return <TriageStatusBadge s={s} label={label} title={s === 'new' ? uiT('ui.m.untriagedNobodyHasAcknowledgedResolvedOr') : undefined} />;
}

function humanize(err: unknown): string {
  const msg = err instanceof Error ? err.message : String(err);
  const body = msg.replace(/^HTTP \d+:\s*/, '');
  try {
    const j = JSON.parse(body);
    if (j && typeof j.error === 'string') return j.error;
  } catch {}
  return body || msg;
}

