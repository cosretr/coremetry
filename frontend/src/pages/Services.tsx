import { useEffect, useMemo, useRef, useState } from 'react';
import { sparkMaxSlotsForWidth, SPARK_DEFAULT_WIDTH } from '@/lib/sparkline';
import { useNavigate, useSearchParams } from 'react-router';
import { TrendDelta } from '@/components/TrendDelta';
import { Star } from 'lucide-react';
import { Topbar } from '@/components/Topbar';
import { passesLocalDisplayFilters } from '@/lib/serviceFilters';
import { ServicePicker } from '@/components/ServicePicker';
import { Sparkline } from '@/components/Sparkline';
import { ServiceRuntimeBadge, formatRuntime, friendlyLanguageName } from '@/components/ServiceRuntimeBadge';
import { useDataTable, DataTableColgroup, DataTableHead, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import { Button } from '@/components/ui/Button';
import { IconButton } from '@/components/ui/IconButton';
import { Badge } from '@/components/ui/Badge';
import {
  SERVICE_COLS, DEFAULT_SERVICES_SORT,
  sanitizeServicesSort, decodeLegacyServicesSort,
} from '@/lib/servicesTable';
import { useAllServiceRuntimes, useServicesMetadata } from '@/lib/queries';
import { useTableNav } from '@/lib/useTableNav';
import { api } from '@/lib/api';
import type { RangeParams, ServicesPageOpts } from '@/lib/api';
import type { ServiceRedMetricRow, ServiceRedSparkRow, ServicesMetricRankPage } from '@/lib/types';
import { servicesSortScope, servicesSortNote, resortByDisplayed, servicesAggregate, rowSpark, aggregateSpark, METRIC_SORT_COLS, FLEET_SORT_COLS, sparkIsMetric } from '@/lib/servicesMetricRed';
import type { ServicesRankInfo, ServicesSortNote } from '@/lib/servicesMetricRed';
import { t, tf, useLang, useT } from '@/lib/i18n';
import { fmtNum, fmtFixed, timeRangeToNs, rowClickHandlers, tsLong, fmtAgoNs } from '@/lib/utils';
import { teamOptionsCI } from '@/lib/teamOptions';
import { encodeRange, encodeFilters, buildQuery } from '@/lib/urlState';
import { useUrlParams } from '@/lib/urlParams';
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/coremetry/overlay'; // v0.10.2618 teknoloji süzgeci
import { SERVICES_URL_SPEC, SERVICES_FILTERS_EMPTY } from '@/lib/servicesUrlSpec';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useUrlPage } from '@/lib/useUrlPage';
import { getItem, setItem } from '@/lib/storage';
import { getPinnedServices, isServicePinned, toggleServicePin } from '@/lib/recentServices';
import type { Service, SparklineBucket, TimeRange, SpanAgg } from '@/lib/types';
import { PageControls } from '@/components/coremetry/PageControls';
import { serviceHref } from '@/lib/serviceHref';
import { PageShell } from '@/components/coremetry/PageShell';
import { HealthDot, healthFromServer } from '@/components/coremetry/HealthDot';
import { Pager } from '@/components/Pager';

// v0.8.251 — the page's hand-rolled SortKey/NATURAL_DIR/SortTh server-sort
// system moved into the shared DataTable primitive's serverSort mode. The
// column defs (ids double as the backend's ?sort= keys), the default sort,
// the stale-id sanitizer and the legacy ?sort=&dir= link bridge live in
// lib/servicesTable.ts so the node vitest harness pins them.

export default function ServicesPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const navigate = useNavigate();
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  // Global env filter (v0.8.385, env-separation Phase 2) — written by
  // the Topbar EnvPicker, read here and forwarded to /api/services.
  // Non-empty env forces the backend's bounded raw-spans path (the
  // service MV has no env dim — same trade-off as the cluster filter).
  const [env] = useUrlEnv();
  const [data, setData] = useState<Service[] | null | undefined>(undefined);
  // v0.8.479 (perf dalga-3 #9) — refetch'te tablo+filtre çubuğu ekranda
  // kalır (keep-data + solgunluk); skeleton yalnız ilk yüklemede.
  const [refreshing, setRefreshing] = useState(false);
  // v0.9.858 (UX denetimi K6) — hata dalına Retry verebilmek için nonce
  // (Traces'in listRetry deseni). Effect deps'ine girer.
  const [retryNonce, setRetryNonce] = useState(0);
  // Sunucunun söylediğini operatöre AYNEN göster — bu metinler yapıştırılıp
  // ticket'a düşüyor.
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const dataRef = useRef<Service[] | null | undefined>(undefined);
  dataRef.current = data;
  // Sayfa-sıfırlama çift fetch'i: page>0 iken range/sort/filtre değişince
  // hem fetch effect'i (eski page ile) hem reset→ikinci fetch koşuyordu.
  // İmza ref'i değişimi yakalar, ilk (boşa) fetch'i atlar
  // (AnomaliesPage sortSig emsali).
  const fetchSigRef = useRef<string | null>(null);
  const [sparklines, setSparklines] = useState<Record<string, SparklineBucket[]>>({});
  // v0.10.2434 (RED metrik-önce) — görünen servislerin örneklenmemiş RED'i
  // (GET /api/services-red-metric). Satır metrikte varsa İstek/Hata/Avg/P99
  // değerleri buradan; yoksa span değeri "örneklenmiş" rozetiyle.
  const [redMetric, setRedMetric] = useState<Record<string, ServiceRedMetricRow>>({});
  // v0.10.2437 — metrik kaynaklı satırların mini-grafikleri (GET
  // /api/services-red-metric-spark; aile başına 1 aralık sorgusu). Yoksa span.
  const [redSpark, setRedSpark] = useState<Record<string, ServiceRedSparkRow>>({});
  const lang = useLang();
  // Batch runtime fetch — one query for every service in the
  // listing, server-cached 5 min. The component renders per-row
  // ServiceRuntimeBadge inside the name cell.
  const runtimes = useAllServiceRuntimes().data;
  // v0.10.1089 — seçici satırının soluk ek etiketi ("Java 21 · 12.4K span").
  // YENİ İSTEK YOK: runtime eşlemesi ve bu sayfanın satırları zaten elde;
  // sayfada olmayan bir servis için etiket boş kalır.
  const pickerMeta = useMemo(() => {
    const spans = new Map((data ?? []).map(s => [s.name, s.spanCount]));
    return (name: string) => {
      const rt = runtimes?.[name] ? formatRuntime(runtimes[name]) : '';
      const n = spans.get(name);
      return [rt, n != null ? `${fmtNum(n)} span` : ''].filter(Boolean).join(' · ') || undefined;
    };
  }, [data, runtimes]);
  // Service-catalog metadata — pulled once, joined locally so
  // operators can filter the list by SRE team / owner team
  // and see "their" services. The endpoint is server-cached
  // for 60s so the per-page-load cost is bounded. Memoized on
  // the query data so the {} fallback keeps a stable identity
  // for the team-option useMemos below.
  const catalogQ = useServicesMetadata();
  const catalog = useMemo<Record<string, import('@/lib/types').ServiceMetadata>>(
    () => catalogQ.data ?? {}, [catalogQ.data]);
  // v0.5.276 — pinned services. localStorage Set; pinned rows
  // float to the top of the list regardless of sort, then sort
  // applies within both groups. Persists per-browser (per-
  // operator, basically) — no server state needed.
  //
  // v0.9.1046 (Faz 0.8) — anahtar TEKLEŞTİ. Bu sayfa kendi
  // 'coremetry-pinned-services' anahtarını yazıyordu; Service detayı +
  // ⌘K ise recentServices.ts'in 'coremetry.pinnedServices' anahtarını
  // okuyor. Aynı görünen yıldız iki ayrı depoya gidiyordu: buradan
  // pinlenen ⌘K'da çıkmıyor, detaydan pinlenen tabloda başa gelmiyordu.
  // Artık tek kaynak recentServices.ts; eski anahtardaki pinler bir
  // kez kanonik anahtara taşınır (veri kaybı yok), sonra eski anahtar
  // silinir.
  const [pinned, setPinned] = useState<Set<string>>(() => {
    const legacy = getItem<string[] | null>('coremetry-pinned-services', null);
    if (Array.isArray(legacy) && legacy.length > 0) {
      for (const name of legacy) {
        if (typeof name === 'string' && !isServicePinned(name)) toggleServicePin(name);
      }
    }
    try { localStorage.removeItem('coremetry-pinned-services'); } catch { /* private mode */ }
    return new Set(getPinnedServices());
  });
  const togglePin = (name: string) => {
    toggleServicePin(name);
    setPinned(new Set(getPinnedServices()));
  };
  // Page-based pagination — 50 services per page, ranked by span
  // count server-side. Prev/Next walk the long tail; no 'Load all'
  // anymore because a single fetch of 10k+ services stalls the
  // browser and isn't useful in practice.
  const PAGE_SIZE = 50;
  // v0.9.1017 — sayfa URL'de. Öncesinde düz `useState(0)` idi: bir
  // operatör 12. sayfadaki servisi bulup linki paylaştığında alıcı 1.
  // sayfayı açıyordu, ve kendi sekmesini yenilemek de yerini
  // kaybettiriyordu. /traces ve /anomalies bunu zaten yapıyordu; bu
  // sayfa üçlünün eksik ayağıydı.
  //
  // `prev`ten DEĞİL `window.location.search`ten tohumlanıyor — bu
  // sayfanın kendi paramları (cluster/namespace) ham okumayla geliyor ve
  // `useUrlRange` de aynı gerekçeyi taşıyor: router'ın `prev`i ham
  // yazımlardan sonra BAYAT bir alt küme olabilir ve yabancı paramları
  // sessizce silerdi.
  //
  // v0.10.827 (operatör-bildirimli: "alttaki Next/Last hiçbir şey
  // yapmıyor") — okuma+yazma `useUrlPage`e taşındı. Buradaki satır içi
  // sürüm `useCallback(…, [setSearchParams])` idi ve react-router 6.30
  // o setter'ın kimliğini HER URL yazımında değiştiriyor; aşağıdaki
  // sayfa-sıfırlama efekti `setPage`i deps'inde taşıdığı için (v0.9.1111)
  // tıkın KENDİ yazımı efekti yeniden tetikliyor ve `setPage(0)` sayfayı
  // geri alıyordu. Hook'un setter'ı kimliğini korur; gerekçe + ölçüm:
  // lib/useUrlPage.ts + lib/useUrlPage.test.tsx.
  const [searchParams, setSearchParams] = useSearchParams();
  const [page, setPage] = useUrlPage();
  const [hasMore, setHasMore] = useState(false);
  // v0.7.44 — distinct-service total (opt-in ?withTotal=1) drives the First/Last
  // pager. null when unknown (e.g. cluster filter → raw path returns no total).
  const [total, setTotal] = useState<number | null>(null);
  // v0.10.2444 — RED sütununda sayfa /api/services-metric-rank'ten: filo
  // geneli metrik sırası (ranked) ya da dürüst geri düşüş (notes).
  const [rank, setRank] = useState<ServicesRankInfo | null>(null);

  // Filters (in-memory — service list is small)
  // v0.10.1229 (paylaşılabilir URL, Faz 1-B) — filtreler URL'den TÜRETİLİR
  // (useUrlParams); yerel kopya yok, dolayısıyla paylaşılan link, yenileme,
  // geri/ileri ve kayıtlı görünüm kendiliğinden uygulanır. Eski yazıcı efekti
  // ve mount okuyucusu (v0.9.1336 / v0.10.1216) kaldırıldı. Param adları aynı.
  // Server-side takım filtreleri katalogdan service_name IN (...) olarak
  // uygulanır; cluster span'lerin cluster'ına daraltır; namespace
  // service_metadata'dan (v0.9.189).
  const [uf, setUf] = useUrlParams(SERVICES_URL_SPEC);
  const committedFilter = uf.q;
  const errorsOnly = uf.err;
  const minSpans = uf.minSpans;
  const minP99 = uf.minP99;
  const ownerTeam = uf.ownerTeam;
  const sreTeam = uf.sreTeam;
  const cluster = uf.cluster;
  const namespace = uf.namespace;
  const tech = uf.tech; // v0.10.2618
  const setErrorsOnly = (v: boolean) => setUf({ err: v });
  const setMinSpans = (v: string) => setUf({ minSpans: v });
  const setMinP99 = (v: string) => setUf({ minP99: v });
  const setOwnerTeam = (v: string) => setUf({ ownerTeam: v });
  const setSreTeam = (v: string) => setUf({ sreTeam: v });
  const setCluster = (v: string) => setUf({ cluster: v });
  const setNamespace = (v: string) => setUf({ namespace: v });
  const setTech = (v: string) => setUf({ tech: v });
  const [clusterOptions, setClusterOptions] = useState<string[]>([]);
  const [namespaceOptions, setNamespaceOptions] = useState<string[]>([]);

  // serviceFilter — seçicinin TASLAĞI (yazarken satırlar yerelde canlı
  // daralır); sunucu sorgusu yalnız commit'te (Enter / Ara / 350 ms boşta).
  // Commit edilen değer URL'deki `q`. Dış değişim (geri/ileri, link) taslağı
  // günceller; kendi commit'imizin yankısı lastQRef ile ayırt edilir, yoksa
  // yazmaya devam eden metni ezerdi.
  const [serviceFilter, setServiceFilter] = useState(uf.q);
  const lastQRef = useRef(uf.q);
  useEffect(() => {
    if (uf.q === lastQRef.current) return;
    lastQRef.current = uf.q;
    setServiceFilter(uf.q);
  }, [uf.q]);
  const setCommittedFilter = (v: string) => {
    if (v === lastQRef.current) return;
    lastQRef.current = v;
    setUf({ q: v });
  };

  // Sort runs server-side via ?sort/&dir; this only applies
  // local display filters (errors-only / min-spans / min-p99
  // / typed substring / team match). Server returns rows
  // already ordered by the chosen column. The substring
  // filter also matches against catalog `ownerTeam` /
  // `sreTeam` so an SRE can type "platform" in the picker
  // and see every service their team owns regardless of
  // service-name spelling.
  const sorted = useMemo(() => {
    if (!data) return data;
    // v0.9.345 — these three moved SERVER-side (HAVING). The local pass stays
    // as a second guard for the window between a filter change and the
    // refetch landing: without it the stale page would flash rows the
    // operator just excluded. It is no longer the only place they apply,
    // which is what made "Errors only" lie across pages.
    // Name + team filtering has been server-side since v0.7.29.
    const f = { errorsOnly, minSpans: parseFloat(minSpans), minP99: parseFloat(minP99) };
    const filtered = data.filter(s => passesLocalDisplayFilters(s, f));
    // v0.5.276 — pinned float to top. Server already sorted the
    // page by the chosen column; partition into [pinned, rest]
    // while preserving the server-side order within each group.
    if (pinned.size === 0) return filtered;
    const pinnedRows: typeof filtered = [];
    const restRows: typeof filtered = [];
    for (const row of filtered) {
      if (pinned.has(row.name)) pinnedRows.push(row);
      else restRows.push(row);
    }
    return [...pinnedRows, ...restRows];
  }, [data, errorsOnly, minSpans, minP99, pinned]);

  // v0.8.251 — sort state moved into the shared DataTable primitive,
  // serverSort mode: the hook owns the URL (`s_services`) + localStorage
  // persistence and the header click/arrow UX; the page owns the actual
  // ordering by forwarding dt.sort to /api/services (CH does the ORDER BY
  // before LIMIT/OFFSET, exactly as before — same column ids, same natural
  // directions). sortedRows stays the server's order verbatim, so the
  // pinned-partitioned `sorted` above renders unchanged. Legacy
  // `?sort=&dir=` links pre-date `s_services`; decodeLegacyServicesSort
  // bridges them in (above localStorage, below s_services) so old shared
  // links still land on the sender's sort. Read once at mount — the page
  // never writes the old params anymore.
  const legacySort = useMemo(() => decodeLegacyServicesSort(window.location.search), []);
  const dt = useDataTable<Service>({
    storageKey: 'services', columns: SERVICE_COLS, rows: sorted ?? [],
    serverSort: true,
    initialSort: DEFAULT_SERVICES_SORT,
    urlSortFallback: legacySort,
  });
  // Sanitized ?sort/&dir pair for the fetch below — a stale persisted id
  // (old column schema, hand-edited URL) never reaches the backend ORDER BY.
  const { sort: sortBy, dir: sortDir } = sanitizeServicesSort(dt.sort);
  // v0.10.2437 — metrik değeriyle sıralama YALNIZ tüm sonuç bu sayfadaysa
  // (lib/servicesMetricRed.ts başı): sayfalı listede istemci sıralaması
  // sayfayı küresel sıra gibi gösterirdi; orada sunucunun span sırası kalır.
  // v0.10.2444 — filo sırası geldiyse sayfanın üyeleri sunucudan gelir.
  // v0.10.2633 — sayfa İÇİ yine gösterilen değerle dizilir (yakın değer takası).
  const sortScope = rank?.ranked ? 'server' : servicesSortScope(page, total, hasMore, PAGE_SIZE);
  const displayRows = useMemo(
    () => resortByDisplayed(sorted ?? [], redMetric, sortBy, sortDir, sortScope, pinned, !!rank?.ranked),
    [sorted, redMetric, sortBy, sortDir, sortScope, pinned, rank?.ranked]);
  const metricSortNote = servicesSortNote(sortBy, Object.keys(redMetric).length > 0, sortScope, rank);
  // v0.9.1111 (Faz 5) — önceki-pencere kıyası. URL'den okunur
  // (?compare=prior, paylaşılan link aynı görünümü açar); p99Delta
  // sıralaması kıyası zorunlu kılar (sunucu da zorlar), o yüzden
  // checkbox o sıradayken kilitli-açık görünür.
  const compare = searchParams.get('compare') === 'prior' || sortBy === 'p99Delta';
  const setCompare = (v: boolean) => setSearchParams(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set('compare', 'prior'); else next.delete('compare');
    return next;
  }, { replace: true });

  // First-page fetch fires on mount. The v0.5.64 lazy-load gate
  // was removed in v0.5.72 because operators wanted the same
  // "top-N by span count" landing view every other APM ships —
  // a list view that doesn't render anything until the operator
  // commits a filter felt broken. The MV-backed page query
  // (service_summary_5m + 30s server cache + SWR) returns the
  // first 50 services in <300ms even on billion-span installs;
  // pagination handles the long tail without scaling cost.

  useEffect(() => {
    // v0.9.345 — errorsOnly/minSpans/minP99 joined the signature. They are
    // server filters now, so changing one has to refetch AND reset to page 0;
    // leaving them out would mean flipping "Errors only" changed nothing but
    // the local second pass, i.e. exactly the page-scoped behaviour this
    // release removes.
    const sig = JSON.stringify([committedFilter, range, sortBy, sortDir, ownerTeam, sreTeam, tech, cluster, env, namespace, errorsOnly, minSpans, minP99, compare]);
    if (page !== 0 && fetchSigRef.current !== null && fetchSigRef.current !== sig) {
      // Sayfa-dışı bir girdi değişti ama page hâlâ eski: reset effect'i
      // birazdan page=0 yapacak; bu turdaki fetch boşa gider — atla.
      fetchSigRef.current = sig;
      return;
    }
    fetchSigRef.current = sig;
    if (dataRef.current && dataRef.current.length) {
      setRefreshing(true);
    } else {
      setData(undefined);
    }
    setSparklines({});
    setRedMetric({});
    setRedSpark({});
    setRank(null);
    // v0.8.300 (quality bar S3) — cancelled flag: deps change on every
    // sort/filter/page click, and without cancellation an OLDER in-flight
    // response could resolve LAST and overwrite the fresh page
    // (stale-overwrite race).
    let cancelled = false;
    const r = timeRangeToNs(range);
    // Two-phase fetch: services list first, then sparklines scoped
    // to ONLY those names. Without the scope the sparklines payload
    // is one bucket array per service across all of them — multi-MB
    // at 10k+ services. Sparkline call is fire-and-forget so the
    // table renders even if the MV is empty.
    //
    // `committedFilter` is forwarded as ?name=… so the substring
    // search runs server-side across every service, not just the
    // current page.
    // v0.10.2444 — RED sütunu (İstek / Hata % / Avg / P99): aynı parametrelerle
    // filo geneli metrik sıralı sayfa; diğer sütunlar CH span sırası.
    // v0.10.2631 — 'lastSeen' de aynı uçtan (evren üstünde sunucu sırası).
    const rankByMetric = METRIC_SORT_COLS.has(sortBy);
    servicesPageFetch(FLEET_SORT_COLS.has(sortBy))(r, {
      limit: PAGE_SIZE,
      offset: page * PAGE_SIZE,
      name: committedFilter || undefined,
      // Sort runs server-side now — at 1000+ services a
      // client-side sort would only re-order the current
      // page, which made every page-load surface the same
      // top-50 by span_count even when the operator clicked
      // a different column. CH does the ORDER BY before the
      // LIMIT/OFFSET, so the page reflects the global rank.
      sort: sortBy,
      dir: sortDir,
      // Catalog-driven team filters — server resolves them
      // to a service-name allowlist, so the page is correct
      // across pagination (vs the local-only catalog match
      // that only narrowed the loaded page).
      ownerTeam: ownerTeam || undefined,
      sreTeam: sreTeam || undefined,
      tech: tech || undefined, // v0.10.2618 — sunucuda izin listesi (sayfalama doğru)
      // v0.9.345 — errors-only / min-spans / min-p99 are SERVER filters now
      // (HAVING on the grouped aggregates). They ran in the browser over the
      // 50 rows of this page, so "Errors only" could empty page 1 while
      // erroring services sat on page 7. Paging now walks the MATCHING
      // services.
      errorsOnly: errorsOnly ? '1' : undefined,
      compare: compare ? 'prior' as const : undefined,
      minSpans: minSpans ? Number(minSpans) : undefined,
      minP99: minP99 ? Number(minP99) : undefined,
      cluster: cluster || undefined,
      // Global Topbar env filter (v0.8.385) — server-side deploy_env
      // conjunct on the raw path, so the page is correct across
      // pagination, not just the loaded 50 rows.
      env: env || undefined,
      // Namespace filter (v0.9.189) — server resolves it to the
      // service-name allowlist (catalog ∪ entity_seen_5m membership), so the page is correct across
      // pagination and stays on the MV fast path (unlike cluster/env).
      namespace: namespace || undefined,
      withTotal: '1',
    }).then(resp => {
      if (cancelled) return;
      setData(resp?.services ?? []);
      setRefreshing(false);
      setHasMore(resp?.hasMore ?? false);
      setTotal(resp?.total ?? null);
      setRank(rankByMetric && resp ? { ranked: !!resp.ranked, metricRanked: resp.metricRanked ?? 0, notes: resp.notes } : null);
      const names = (resp?.services ?? []).map(s => s.name);
      // Sparklines ride the 5m summary MV, which has NO env dimension
      // (v0.8.385 kept it that way — cluster-parity raw-fallback, no
      // MV changes). Under an env filter an all-environment thumbnail
      // next to env-filtered numbers would silently mismatch, so we
      // skip the fetch and the cells degrade to value-only (the same
      // look as an empty MV window); the table footer says why.
      if (names.length > 0 && !env) {
        // v0.10.286 — sunucudan yalnız çizilebilecek kadar slot iste
        // (varsayılan 80 px sparkline → 80 slot; eski sabit 120).
        api.serviceSparklines(r, names, sparkMaxSlotsForWidth(SPARK_DEFAULT_WIDTH)).then(d => { if (!cancelled) setSparklines(d ?? {}); }).catch(() => {});
      }
      // v0.10.2434 — tek çağrı, sayfa başına (≤ PAGE_SIZE servis); başarısızsa span değerleri kalır.
      if (names.length > 0) {
        api.servicesRedMetric(r, names, { env, cluster }).then(d => {
          if (cancelled) return;
          const rm = d?.services ?? {};
          setRedMetric(rm);
          // v0.10.2437 — metrik kaynaklı satırların mini-grafikleri: yalnız
          // kaynağı çözülmüş (≤ görünen) servisler, aile başına 1 aralık
          // sorgusu (≤5), aynı env/cluster kapsamı; başarısızsa span kalır.
          const ms = Object.keys(rm).sort();
          if (ms.length === 0) return;
          api.servicesRedMetricSpark(r, ms, ms.map(n => rm[n].source), sparkMaxSlotsForWidth(SPARK_DEFAULT_WIDTH), { env, cluster })
            .then(sp => { if (!cancelled) setRedSpark(sp?.services ?? {}); }).catch(() => {});
        }).catch(() => {});
      }
    }).catch(e => {
      if (cancelled) return;
      setData(null); setRefreshing(false); setHasMore(false);
      setLoadErr(e instanceof Error ? e.message : String(e));
    });
    return () => { cancelled = true; };
  }, [range, page, committedFilter, sortBy, sortDir, ownerTeam, sreTeam, tech, cluster, env, namespace, errorsOnly, minSpans, minP99, compare, retryNonce]);

  // Reset to page 0 whenever the search filter, time range,
  // sort, or team / cluster / env filter changes — staying on page 5
  // of an old result set when the operator re-orders is jarring.
  // v0.9.1017 — İLK KOŞU ATLANIYOR. Bu efekt her filtre değişiminde
  // sayfayı sıfırlıyor (doğru), ama mount'ta da koşuyor — sayfa URL'e
  // taşındıktan sonra bu, gelen `?page=12`yi ilk render'da silerdi.
  // Yani paylaşılan link kendi kendini bozardı. Sıfırlama artık yalnız
  // GERÇEK bir değişimde.
  // v0.10.1430 — bağımlılık `range` NESNESİ değil, kodlanmış dizgesi: global
  // auto-refresh tik'i her 60 s'de range kimliğini yeniler (pencere kayar);
  // kimlik üzerinden bu efekt operatörü her tik'te 1. sayfaya fırlatırdı.
  // Sıfırlama yalnız pencerenin KENDİSİ değişince.
  const rangeSig = encodeRange(range);
  const filtersMounted = useRef(false);
  useEffect(() => {
    if (!filtersMounted.current) { filtersMounted.current = true; return; }
    setPage(0);
  }, [committedFilter, rangeSig, sortBy, sortDir, ownerTeam, sreTeam, tech, cluster, env, namespace, errorsOnly, minSpans, minP99, compare, setPage]);

  // Pre-fetch the cluster options on first mount and whenever
  // the time range changes. The /api/clusters response is
  // cached server-side (60s) so flipping ranges quickly is
  // free after the first hit.
  useEffect(() => {
    const { from, to } = timeRangeToNs(range);
    api.clusters(from, to).then(r => setClusterOptions(r?.clusters ?? []))
      .catch(() => setClusterOptions([]));
    api.namespaces(from, to).then(r => setNamespaceOptions(r?.namespaces ?? []))
      .catch(() => setNamespaceOptions([]));
  }, [range]);

  // Service combobox options come from the loaded data itself.
  const serviceOptions = useMemo(
    () => (data ?? []).map(s => s.name).sort(),
    [data]
  );

  const apply = () => setCommittedFilter(serviceFilter.trim());
  // v0.7.29 — auto-commit the typed filter after a short idle so the list
  // filters LIVE (server-side, across ALL services) without the operator having
  // to press Search. Operator-reported: typing showed "no services" because
  // only the loaded page was filtered locally until Search committed the server
  // query. Debounced (350ms) so we don't fan a ClickHouse query out per
  // keystroke; Enter / Search / dropdown-pick still commit immediately via
  // apply(). Idempotent if apply() already set the same committedFilter.
  useEffect(() => {
    const t = setTimeout(() => setCommittedFilter(serviceFilter.trim()), 350);
    return () => clearTimeout(t);
  }, [serviceFilter]);

  // Tek URL yazımı (ardışık yazımlar birbirini geri almasın). cluster /
  // namespace Reset'te KORUNUR (önceki davranış).
  const reset = () => {
    setServiceFilter('');
    lastQRef.current = '';
    setUf({ ...SERVICES_FILTERS_EMPTY, cluster, namespace });
  };

  // Distinct team values from the catalog — feeds the two
  // dropdowns. Sorted for stable rendering.
  // v0.8.330 — case-insensitive dedup ("orionSY"/"Orionsy" = one team).
  const ownerTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(catalog).map(m => m.ownerTeam)), [catalog]);
  const sreTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(catalog).map(m => m.sreTeam)), [catalog]);
  // v0.10.2618 (operatör 2026-12-07: ".NET, Java, Python gibi teknolojisine göre
  // filtrelensin") — seçenekler rozet eşlemesindeki dillerden (yeni istek yok);
  // seçili değer listede yoksa da (paylaşılan link) gösterilir.
  // Çoklu seçim (?tech=java,dotnet); boş = hepsi. Sayı = o dildeki servis sayısı.
  const techSel = useMemo(() => new Set(tech ? tech.split(',').filter(Boolean) : []), [tech]);
  const techOptions = useMemo(() => {
    const n = new Map<string, number>();
    for (const rt of Object.values(runtimes ?? {})) {
      const l = (rt.language ?? '').trim().toLowerCase();
      if (l) n.set(l, (n.get(l) ?? 0) + 1);
    }
    for (const v of techSel) if (!n.has(v)) n.set(v, 0);
    return [...n].map(([value, count]) => ({ value, label: friendlyLanguageName(value) || value, count }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [runtimes, techSel]);
  const techAll = techSel.size === 0;
  const [techOpen, setTechOpen] = useState(false);
  const setTechSet = (s: Set<string>) => setTech(s.size === 0 || s.size === techOptions.length ? '' : [...s].sort().join(','));

  // Aggregate row across the currently-visible (filtered) services.
  // v0.10.2437 — GÖSTERİLEN değerlerden (metrik varsa metrik): istek toplam,
  // hata / ortalama istek ağırlıklı, p99 en kötü servis, apdex span ağırlıklı.
  // Metrik + span satırı birlikteyse `mixed` (iki ölçek) — satırda rozetli.
  const agg = useMemo(() => servicesAggregate(displayRows, redMetric), [displayRows, redMetric]);

  // Aggregate sparkline — metrik ve span kovaları farklı ızgarada, karışmaz:
  // her satırın metrik eğrisi varsa metrik, yoksa span (servicesMetricRed.ts).
  const aggSpark = useMemo(() => aggregateSpark(displayRows, sparklines, redSpark), [displayRows, sparklines, redSpark]);
  const aggBuckets = aggSpark.buckets;
  // v0.10.922 (sade palet adım 1) — toplam hata serisi bir kez türetilir:
  // hem çizilir hem rengini (errSparkColor) belirler.
  const aggErrSeries = useMemo(
    () => aggBuckets.map(b => b.spans > 0 ? (b.errs / b.spans) * 100 : null),
    [aggBuckets]);

  const goToService = (svc: string) =>
    navigate(serviceHref(svc, { range }));

  // v0.10.967 — tablo standardı dilim 5 (T12 + P-1): yükleniyor / hata /
  // eşleşme yok / boş tablonun İÇİNDE, başlık durur; yenilemede satırlar
  // solgunlukla yerinde kalır (refreshing). Hata dalı v0.9.858'in dersini
  // taşır: sunucunun metni + "servislerin etkilenmedi, collector'a bakma"
  // + aynı ↻ (retryNonce). OTLP kurulum talimatı (kopyalanan uç nokta)
  // boş satırın detail yuvasında (P-1) — yalnız HİÇBİR süzgeç yokken.
  // Sunucuya giden bir süzgeç (arama, takım, cluster, namespace, env,
  // errors-only, min spans / p99) boş döndürdüyse "eşleşme yok": eskiden
  // burada da "No services yet — exporter'ı bağla" basılıyordu, yani süzgeç
  // enstrümantasyon eksikliği gibi okunuyordu. "Filtreleri temizle" =
  // sayfanın Reset'i; Reset cluster / namespace / env'i silmediği için
  // yalnız onlar seçiliyken düğme basılmaz (işe yaramayan eylem olmasın).
  const shown = displayRows;
  const serverFiltered = !!(committedFilter || ownerTeam || sreTeam || tech || cluster || namespace || env
    || errorsOnly || minSpans || minP99);
  const resettable = !!(committedFilter || ownerTeam || sreTeam || tech || errorsOnly || minSpans || minP99);
  const tableState: Omit<DataTableStateProps<Service>, 'dt'> =
    data === undefined ? { kind: 'loading', skeletonRows: 10 }
    : data === null ? {
        kind: 'error',
        onRetry: () => setRetryNonce(n => n + 1),
        message: `Servis listesi okunamadı${loadErr ? `: ${loadErr}` : ''} — bu bir okuma hatası; servislerin ve `
          + 'telemetrileri etkilenmedi, bu başarılı olana dek collector tarafında arama.',
      }
    : data.length > 0 || serverFiltered ? {
        kind: 'no-match',
        message: 'Geçerli süzgeçlerle eşleşen servis yok',
        ...(resettable ? { onClearFilters: reset } : {}),
      }
    : {
        kind: 'empty',
        message: 'Henüz servis yok',
        detail: (
          <span>
            OTLP exporter&apos;ını collector&apos;a yönelt — <code>OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:14318</code> (HTTP)
            ya da <code>:14317</code> (gRPC).
          </span>
        ),
      };

  // Per-session hover-prefetch dedupe. Once a service has
  // been hover-prefetched for the current (range) the L1 +
  // Redis tiers stay warm well past the cache TTL so we
  // don't need to refire on every mouseenter — that would
  // hammer CH when the operator drags across 50 rows. Reset
  // whenever the range changes (keys the L1 differently).
  const prefetchedRef = useRef<Set<string>>(new Set());
  useEffect(() => { prefetchedRef.current = new Set(); }, [range]);
  const prefetchService = (name: string) => {
    if (prefetchedRef.current.has(name)) return;
    prefetchedRef.current.add(name);
    const r = timeRangeToNs(range);
    // Fire-and-forget — the response just warms the cache.
    // Catch swallows errors so a transient blip doesn't show
    // up in the console on hover.
    api.serviceBundle(name, r).catch(() => {});
  };

  // j/k row navigation. Enter / o opens the service detail.
  const tableNav = useTableNav<Service>(displayRows, {
    pageId: 'services',
    onOpen: (svc) => goToService(svc.name),
    // v0.9.1018 — klavye sayfa sınırını GEÇİYOR. Öncesinde 50. satırda
    // `j` sessizce hiçbir şey yapmıyordu, oysa üç satır aşağıda bir
    // "Next" butonu vardı: klavye yolu fare yolunun yapabildiğini
    // yapamıyordu. Sayfa döndüğünde odak yeni sayfanın ilk (ileri) /
    // son (geri) satırına düşüyor.
    //
    // false dönmek "sınır YOK" demek ve seçim yerinde kalıyor — son
    // sayfada j'nin yalancı bir "başa atladım" hareketi yapmasındansa
    // durması dürüst.
    onPageBoundary: dir => {
      if (dir === 'next') {
        if (!hasMore) return false;
        setPage(p => p + 1);
        return true;
      }
      if (page === 0) return false;
      setPage(p => Math.max(0, p - 1));
      return true;
    },
  });

  // v0.6.55 — sparkline click drills to /explore carrying the
  // CLICKED metric's agg (throughput→rate, error→error_rate,
  // avg→avg, p99→p99), scoped to the service. History: v0.5.485
  // sent it to /metrics ("take me to the chart with toolbar"), but
  // v0.6.13 found /metrics renders nothing — it needs an OTel
  // metric_points key, and these sparklines are RED aggregates over
  // `spans`, not OTel metrics. v0.6.13 then routed to /service
  // detail, which dropped *which* metric the operator clicked.
  // /explore is the right surface: it renders span-aggregates AND
  // carries the agg, so the operator lands on the exact chart they
  // clicked, with the full toolbar. The service name / row body
  // still navigates to /service detail (rowClickHandlers below).
  // goToExplore('') (aggregate row) drills with no service filter
  // for the global view of that metric.
  const goToExplore = (svc: string, agg: SpanAgg) => {
    const filters = svc
      ? encodeFilters([{ k: 'service.name', op: '=', v: [svc] }])
      : '';
    const q = buildQuery([
      ['range', encodeRange(range)],
      ['filters', filters],
      ['agg', agg],
      ['field', 'duration_ms'],
      ['result', 'metric'],
    ]);
    navigate(`/explore?${q}`);
  };
  // v0.10.2605 — mini-grafik metrikten çiziliyorsa servisin Overview'u (aynı
  // kaynak, VM grafikleri); değilse bugünkü Explore (span) derinleşmesi.
  const sparkClick = (svc: string, agg: 'rate' | 'error_rate' | 'avg' | 'p99') => {
    if (sparkIsMetric(redSpark[svc], agg)) navigate(serviceHref(svc, { range }));
    else goToExplore(svc, agg);
  };

  return (
    <>
      <Topbar title={tn('nav.services')} range={range} onRangeChange={setRange} envApplies sampling="services" />
      <PageShell>
        {data != null && (
          <PageControls sticky>
            <ServicePicker value={serviceFilter} onChange={setServiceFilter}
              onEnter={apply}
              placeholder="Filter services…" width={220} optionMeta={pickerMeta} />
            {/* v0.10.1332 — Enter iki sayı kutusunda da Search'ü tetikler
                (v0.10.2217: görünür "Enter ↵" ipucu kalktı, davranış aynı). */}
            <input placeholder="Min spans" aria-label="Minimum spans" value={minSpans} type="number"
              onChange={e => setMinSpans(e.target.value)}
              onKeyDown={e => { if (e.key === 'Enter') apply(); }} style={{ width: 100 }} />
            <input placeholder="Min P99 (ms)" aria-label="Minimum P99 latency in milliseconds" value={minP99} type="number"
              onChange={e => setMinP99(e.target.value)}
              onKeyDown={e => { if (e.key === 'Enter') apply(); }} style={{ width: 110 }} />
            {/* Team dropdowns derived from the catalog. Server
                resolves the selection to a service-name
                allowlist so the filter is correct across all
                pages, not just the loaded 50 rows. */}
            <select value={ownerTeam}
              onChange={e => setOwnerTeam(e.target.value)}
              style={{ minWidth: 130 }}>
              <option value="">All owner teams</option>
              {ownerTeamOptions.map(t => (
                <option key={t} value={t}>{t}</option>
              ))}
            </select>
            <select value={sreTeam}
              onChange={e => setSreTeam(e.target.value)}
              style={{ minWidth: 130 }}>
              <option value="">All SRE teams</option>
              {sreTeamOptions.map(t => (
                <option key={t} value={t}>{t}</option>
              ))}
            </select>
            {/* v0.10.2619 — her zaman görünür (2618'de seçenek yokken gizliydi; prod'da
                runtime eşlemesi gecikince süzgeç hiç çıkmıyordu). */}
            <DropdownMenu open={techOpen} onOpenChange={setTechOpen}>
                <DropdownMenuTrigger asChild>
                  <Button variant="secondary" size="sm" aria-label={tn('services.f.tech')}>
                    {tn('services.f.tech')}: {techAll ? tn('services.f.techAll')
                      : techOptions.filter(o => techSel.has(o.value)).map(o => o.label).join(', ')} ▾
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start">
                  <DropdownMenuItem onSelect={() => setTech('')}>{tn('services.f.techAll')}</DropdownMenuItem>
                  {techOptions.map(o => (
                    <DropdownMenuCheckboxItem key={o.value} checked={!techAll && techSel.has(o.value)}
                      onSelect={e => e.preventDefault()}
                      onCheckedChange={() => {
                        const s = new Set(techSel);
                        if (s.has(o.value)) s.delete(o.value); else s.add(o.value);
                        setTechSet(s);
                      }}>
                      {o.label} <span className="cell-faint">{o.count}</span>
                    </DropdownMenuCheckboxItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
            {/* Cluster filter — pulled from /api/clusters, which
                derives the cluster name from any of
                k8s.cluster.name / openshift.cluster.name /
                cluster (resource attr first, then span attr).
                Selecting forces the raw-span path on the backend
                since the MV doesn't carry a cluster dim — slower
                but bounded by the chosen cluster's volume. */}
            <select value={cluster}
              onChange={e => setCluster(e.target.value)}
              style={{ minWidth: 160 }}
              title={clusterOptions.length === 0
                ? 'No clusters detected — set k8s.cluster.name / openshift.cluster.name on your OTel SDK resource attrs'
                : `${clusterOptions.length} cluster${clusterOptions.length === 1 ? '' : 's'} detected`}>
              <option value="">All clusters{clusterOptions.length > 0 ? ` (${clusterOptions.length})` : ''}</option>
              {clusterOptions.map(c => (
                <option key={c} value={c}>{c}</option>
              ))}
            </select>
            <select value={namespace}
              onChange={e => setNamespace(e.target.value)}
              style={{ minWidth: 160 }}
              title={namespaceOptions.length === 0
                ? 'No namespaces detected — set service.namespace / k8s.namespace.name on your OTel SDK resource attrs'
                : `${namespaceOptions.length} namespace${namespaceOptions.length === 1 ? '' : 's'} detected`}>
              <option value="">All namespaces{namespaceOptions.length > 0 ? ` (${namespaceOptions.length})` : ''}</option>
              {namespaceOptions.map(ns => (
                <option key={ns} value={ns}>{ns}</option>
              ))}
            </select>
            <label style={{ display: 'flex', alignItems: 'center', gap: 5,
                            color: 'var(--text2)', cursor: 'pointer' }}>
              <input type="checkbox" checked={errorsOnly}
                onChange={e => setErrorsOnly(e.target.checked)} />
              Errors only
            </label>
            {/* v0.9.1111 (Faz 5) — önceki-pencere kıyası: her satıra
                Prior* değerleri gelir, P99 Δ kolonu dolar. P99 Δ
                sıralaması kıyası zorunlu kılar → o sırada kilitli. */}
            <label style={{ display: 'flex', alignItems: 'center', gap: 5,
                            color: 'var(--text2)', cursor: 'pointer' }}
              title={sortBy === 'p99Delta'
                ? 'P99 Δ sıralaması önceki-pencere kıyasını zorunlu kılar'
                : 'Her satıra önceki eş-uzunluk pencerenin değerlerini getirir'}>
              <input type="checkbox" checked={compare} disabled={sortBy === 'p99Delta'}
                onChange={e => setCompare(e.target.checked)} />
              Δ prior
            </label>
            {/* v0.10.1332 (operatör onaylı mockup "Filtre barı · Search son
                filtrenin arkasında") — Search SON filtrenin hemen arkasında,
                md boy (üç barda tek Search boyu) + "Enter ↵" ipucu; Reset
                sağda. `data-pc-pin`: telefonda (≤640px) Search panele
                katlanmaz, "Filtreler (N)" düğmesinin yanında görünür kalır;
                Reset panelde. */}
            <span className="search-go" data-pc-pin>
              <Button variant="primary" onClick={apply}
                      title="Search server-side for matching services">Search</Button>
            </span>
            <Button variant="secondary" className="pc-push" onClick={reset}>Reset</Button>
            {/* v0.9.344 warned that these three only narrowed the visible
                page. v0.9.345 made that untrue — they are HAVING predicates
                now, so paging walks the matching services and the warning
                would itself be the lie. Removed rather than reworded. */}
            {/* v0.9.1015 — SAYFALAMA ŞERİDİ BURADAN ÇIKTI (K1+K2).
                İki kusuru vardı ve ikincisi ağırdı:
                (K1) Şerit filtre barının İÇİNDEYDİ, yani tablonun
                ÜSTÜNDE. Operatör 50 satırı taradıktan sonra "sonraki"yi
                aramak için yukarı geri dönüyordu.
                (K2) `PageControls` ≤640px'te katlanıp bir "Filtreler"
                popover'ına giriyor (v0.9.1001). Yani telefonda sayfalama
                bir popover'ın ARKASINDA kalıyordu — 23 sayfalık bir
                listede gezinmenin TEK yolu erişilemez durumdaydı.
                Şerit artık tablonun altında, yapışkan ve paylaşılan
                `Pager` sözleşmesinde (v0.9.1014). */}
          </PageControls>
        )}

        {/* v0.9.858 (UX denetimi K6) — BU sayfanın hata dalı denetimin en
            pahalı örneğiydi: /api/services hatası "No services yet — point
            your OTLP exporter…" basıyordu. Backend arızası INSTRUMENTATION
            eksikliği gibi sunuluyor, operatör saatlerce collector tarafında
            arıyordu. Hata artık hata olarak duruyor — v0.10.967'den beri
            tablonun İÇİNDE (tableState). */}
        {/* v0.10.1334 — rehberli tur çapası (features/tour/steps.ts TOUR_ANCHORS). */}
        <div className="table-wrap" data-tour="services-table"
          style={{ opacity: refreshing ? 0.55 : 1, transition: 'opacity 120ms' }}
          aria-busy={refreshing}>
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            {/* v0.8.251 — shared primitive header (serverSort mode): same
                click-to-re-fetch semantics as the old SortTh row, plus the
                URL/localStorage-persisted sort state and resize grips. */}
            {/* v0.10.1334 — tur çapaları: Spans / Error rate / P99 / P99 Δ başlıkları. */}
            <DataTableHead dt={dt} renderLabel={c => TOUR_COL_ANCHOR[c.id]
              ? <span data-tour={TOUR_COL_ANCHOR[c.id]}>{c.label}</span>
              : c.label} />
            <tbody>
              {shown.length === 0 && <DataTableState dt={dt} {...tableState} />}
              {agg && (
                <tr className="agg-row">
                  {/* v0.9.281 (operatör) — etiket "All (50)" idi ve YANILTICIYDI:
                      1125 servisli bir kurulumda bunu okuyan kişi toplamın 50
                      olduğunu ya da satırın hepsini kapsadığını sanıyor. Satır
                      zaten SAYFA kapsamlı — altındaki her hücrenin tooltip'i
                      "across visible services" diyor — sadece başlığı öyle
                      demiyordu. Toplam biliniyorsa ikisi yan yana gösteriliyor,
                      böylece sayı hem doğru hem bağlamlı okunuyor. */}
                  <td>
                    <span style={{ fontWeight: 700, color: 'var(--text)' }}>
                      This page ({shown.length})
                    </span>
                    {total != null && total > shown.length && (
                      <span style={{ color: 'var(--text3)', fontSize: 11, marginLeft: 6 }}
                            title={`${total} services match the current filters; this row sums only the ${shown.length} on screen.`}>
                        of {fmtNum(total)}
                      </span>
                    )}
                  </td>
                  {/* v0.10.922 (sade palet adım 1) — toplam satırının
                      mini-grafikleri de satırlarla aynı kuralda: nötr
                      SPARK_NEUTRAL, hata serisi yalnız >0 kovada kırmızı. */}
                  <td className="num">
                    <SparkCell value={fmtNum(Math.round(agg.requests))}
                               spark={aggBuckets.map(b => b.spans)}
                               color={SPARK_NEUTRAL}
                               title={aggSpark.metric
                                 ? 'Total requests per step across visible services (unsampled metrics)'
                                 : 'Total spans/5m across visible services (sampled spans)'}
                               onClick={() => goToExplore('', 'rate')} />
                  </td>
                  <td className="num">
                    <SparkCell value={<ErrRateValue pct={agg.errorRate} />}
                    spark={aggErrSeries}
                    color={errSparkColor(aggErrSeries)}
                    title="Aggregate error rate (weighted by requests)"
                    // v0.9.499 — çizgi moduna geri (operatör: "eskiden
                    // spans ile aynı şekilde chart'tı, bar görünümüne
                    // ihtiyaç yok"). M4'ün eşikli mini-bar'ı satırdaki
                    // diğer dört hücreyle farklı bir dil konuşuyordu;
                    // eşik sinyali zaten Err% rozetinde okunuyor.
                    onClick={() => goToExplore('', 'error_rate')} />
                  </td>
                  <td className="num">
                    <SparkCell value={`${fmtFixed(agg.avgMs, 1)}ms`}
                               spark={aggBuckets.map(b => b.avgMs)}
                               color={SPARK_NEUTRAL}
                               title="Aggregate avg latency (weighted by requests)"
                               onClick={() => goToExplore('', 'avg')} />
                  </td>
                  <td className="num">
                    <SparkCell value={`${fmtFixed(agg.p99Ms, 1)}ms`}
                               spark={aggBuckets.map(b => b.p99Ms)}
                               color={SPARK_NEUTRAL}
                               title="Worst-service P99 in each bucket"
                               onClick={() => goToExplore('', 'p99')} />
                  </td>
                  {/* P99 Δ — sayfa-toplamı satırında anlamsız, boş. */}
                  <td />
                  <td className="num">
                    <ApdexBadge value={agg.apdex} />
                  </td>
                  {/* Last seen — sayfa toplamının yaşam döngüsü yok. */}
                  <td />
                </tr>
              )}
              {shown.map((s, i) => {
                const rm = redMetric[s.name]; // v0.10.2434 — örneklenmemiş RED (yoksa span)
                // v0.10.2437 — mini-grafikler metrik eğrisinden (varsa; hata /
                // gecikme eğrisi ayrı ayrı span'e düşebilir), yoksa span kovaları.
                // v0.10.922 — hata serisi bir kez: hem çizilir hem rengini belirler.
                const sp = rowSpark(sparklines[s.name] ?? [], redSpark[s.name]);
                const errSeries = sp.err;
                const isSelected = tableNav.selected === i;
                return (
                  <tr key={s.name}
                      data-row-idx={i}
                      // v0.9.928 — kimlik damgası. Bu tablo kendi <tr>'sini
                      // basıyor (useDataTable rowProps'undan geçmiyor), o
                      // yüzden v0.9.926'nın KAPSAMLI oto-kaydırma sorgusu
                      // burada hiçbir şey bulamıyordu: seçim yürüyor ama
                      // satır görünüre kaydırılmıyordu. Aynı damga j/k
                      // arbitrajının da etkileşim sinyali.
                      data-table-id={tableNav.pageId}
                      className={isSelected ? 'row-selected' : undefined}
                      onMouseEnter={() => {
                        tableNav.setSelected(i);
                        // Hover prefetch — fire the bundle
                        // query for this service so by the
                        // time the operator clicks the row
                        // the L1 + Redis tiers are warm and
                        // the detail page mount lands on a
                        // HIT-L1. Dedupe via a Set so a
                        // mouse drag across 10 rows fires 10
                        // requests, not 100.
                        prefetchService(s.name);
                      }}
                      {...rowClickHandlers(serviceHref(s.name, { range }),
                                           () => goToService(s.name))}>
                    <td>
                      {/* v0.5.276 — pin star. Click toggles
                          localStorage; pinned services float to
                          the top of the list regardless of
                          sort. Operator's 3-5 daily-touched
                          services stay sticky. */}
                      <IconButton
                        aria-label={pinned.has(s.name)
                          ? `${s.name} sabitlemesini kaldır`
                          : `${s.name} servisini listenin başına sabitle`}
                        active={pinned.has(s.name)}
                        variant="bare" size="xs" className="ib-star"
                        style={{ marginRight: 6, verticalAlign: 'middle' }}
                        onClick={e => { e.stopPropagation(); togglePin(s.name); }}
                        tooltip={pinned.has(s.name)
                          ? 'Unpin — service falls back into the sorted list'
                          : 'Pin — float to top of the list'}
                        icon={<Star size={14} strokeWidth={1.75}
                          fill={pinned.has(s.name) ? 'currentColor' : 'none'} />} />
                      {/* v0.10.2488 — sağlık noktası yalnız açık Problem'den (A2).
                          Title sunucunun nedenini taşır. */}
                      <HealthDot level={healthFromServer(s.health)} data-tour="services-health-dot"
                        title={s.health ? healthTitle(s.health, s.healthReason, s.openProblems) : undefined}
                        style={{ marginRight: 8, verticalAlign: 'middle' }} />
                      {/* v0.10.2451 — metrik-yalnız servis: rozet YOK (v0.10.2445), yalnız ipucu. */}
                      <span style={{ fontWeight: 600 }} title={s.metricOnly ? METRIC_ONLY_TIP : undefined}>{s.name}</span>
                      {/* Runtime fingerprint pill — pulled from
                          the per-list batch fetch (one query
                          for every service vs N queries per
                          row). Compact mode = small font, no
                          glyph, just the language-coloured
                          text. Hidden when the SDK didn't
                          emit usable resource attributes. */}
                      {runtimes && runtimes[s.name] && (
                        <ServiceRuntimeBadge rt={runtimes[s.name]} compact
                                             style={{ marginLeft: 8 }} />
                      )}
                      {/* v0.10.1140 — namespace süzgeci açıkken servis birden çok
                          namespace'te koşuyorsa: service_summary_5m'de namespace
                          boyutu yok, satırın metrikleri TOPLAMdır — ilan et. */}
                      {namespace && (s.namespaceCount ?? 0) > 1 && (
                        <Badge tone="neutral" style={{ marginLeft: 8 }}
                          title={`Bu servis ${s.namespaceCount} namespace'te çalışıyor; metrikler toplamdır (yalnız ${namespace} değil).`}>
                          {s.namespaceCount} ns · toplam
                        </Badge>
                      )}
                    </td>
                    <td className="num">
                      <SparkCell value={rm ? fmtNum(Math.round(rm.requests)) : fmtNum(s.spanCount)}
                                 spark={sp.count}
                                 color={SPARK_NEUTRAL}
                                 title={sp.metric ? `Requests per step for ${s.name} (unsampled metric)` : `Spans/5m for ${s.name} (sampled spans)`}
                                 onClick={() => sparkClick(s.name, 'rate')} />
                    </td>
                    <td className="num">
                      <SparkCell value={<ErrRateValue pct={rm?.errorRate ?? s.errorRate} />}
                      spark={errSeries}
                      color={errSparkColor(errSeries)}
                      title={`Error rate (%) for ${s.name}`}
                      // v0.9.499 — çizgi moduna geri (bkz. agg satırı).
                      onClick={() => sparkClick(s.name, 'error_rate')} />
                    </td>
                    <td className="num">
                      <SparkCell value={`${fmtFixed(rm?.avgMs ?? s.avgDurationMs, 1)}ms`}
                                 spark={sp.avg}
                                 color={SPARK_NEUTRAL}
                                 title={`Avg latency (ms) for ${s.name}`}
                                 onClick={() => sparkClick(s.name, 'avg')} />
                    </td>
                    <td className="num">
                      <SparkCell value={`${fmtFixed(rm?.p99Ms ?? s.p99DurationMs, 1)}ms`}
                                 spark={sp.p99}
                                 color={SPARK_NEUTRAL}
                                 title={`P99 latency (ms) for ${s.name}`}
                                 onClick={() => sparkClick(s.name, 'p99')} />
                    </td>
                    <td className="num">
                      {compare
                        ? <TrendDelta cur={s.p99DurationMs} prior={s.priorP99Ms} kind="lowerBetter" />
                        : <span style={{ color: 'var(--text3)' }}
                            title="Önceki pencereyle kıyas için Δ prior'u aç ya da bu kolonu sırala">—</span>}
                    </td>
                    <td className="num">
                      <ApdexBadge value={s.metricOnly ? NaN : s.apdex} />
                    </td>
                    {/* v0.9.1317 — service_seen MV'sinden "Last seen".
                        firstSeen YOKSA "unknown" yazar: MV yalnız
                        ileri doldurduğu için henüz doğumunu görmediği
                        servisler var, ve backend o durumda alanı hiç
                        göndermiyor — burada uydurulacak bir tarih yok.
                        v0.9.1329 — başlık+gövde İngilizceye alındı
                        (sayfanın diğer yedi başlığıyla tutarlılık). */}
                    {/* v0.10.943 — hizası `num`dan; zaman damgası mono kalır (S2 yalnız sayı hücresi). */}
                    <td className="num">
                      {s.lastSeen
                        ? <span className="mono" title={`Last seen: ${tsLong(s.lastSeen)}\nFirst seen: ${
                            s.firstSeen ? tsLong(s.firstSeen) : 'unknown (this service was already running before we started recording)'}`}>
                            {fmtAgoNs(s.lastSeen)}
                          </span>
                        : <span className="mono" style={{ color: 'var(--text3)' }}
                            title="No lifecycle record yet — the service_seen MV fills in from a service's first span onward">—</span>}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        {/* v0.9.1015 — paylaşılan sözleşme (v0.9.1014). `count`
            bu sayfada KOŞULLU ve bu bilinçli: `total` opt-in
            `?withTotal=1`den geliyor ve bir cluster/env filtresi
            altında ham yol onu DÖNDÜRMÜYOR (v0.7.44). Sayı varsa
            KESİN — offset sayfalama gerçek, yani son sayfa hem
            türetilebilir hem ULAŞILABİLİR. Yoksa 'skip': uydurulmuş
            bir denominatör basmaktansa gezinmeyi hasMore'a bırakıyoruz.
            Eski şeritteki "⏮ First" düştü — sayfa girdisine "1" yazıp
            Enter aynı işi yapıyor ve sözleşme tek bir ileri/geri
            anatomisi tanımlıyor.
            v0.10.967 — şerit eskisi gibi yalnız satırlar varken. */}
        {shown.length > 0 && (total != null ? (
          <Pager mode="offset" count="exact" total={total}
            page={page} pageSize={PAGE_SIZE} onPage={setPage}
            lastReachablePage={Math.max(0, Math.ceil(total / PAGE_SIZE) - 1)}
            extras={<ServicesPagerExtras shown={shown.length} sortBy={sortBy} sortDir={sortDir} env={env} sortNote={metricSortNote} rank={rank} />} />
        ) : (
          <Pager mode="offset" count="skip"
            page={page} pageSize={PAGE_SIZE} hasMore={hasMore} onPage={setPage}
            extras={<ServicesPagerExtras shown={shown.length} sortBy={sortBy} sortDir={sortDir} env={env} sortNote={metricSortNote} rank={rank} />} />
        ))}
      </PageShell>
    </>
  );
}

// SparkCell renders the existing numeric value next to a small inline
// sparkline. The sparkline area drills to /service when clicked.
//
// v0.6.14 — pass onClick directly to <Sparkline> so the SVG element
// handles the click itself. Pre-v0.6.14 the wrapper <span> caught
// the click while Sparkline's SVG (with no onClick prop) styled
// itself `cursor: default`, sitting on top of the span and hiding
// the pointer cursor — operators reported "sparkline tıklanmıyor"
// (sparkline doesn't even appear clickable). The Sparkline
// component (v0.5.485) already supports onClick + cursor:pointer
// when set; using its native affordance is the fix.
//
// We still stop propagation on the wrapping span so a click on the
// thin gap between the value text and the SVG doesn't double-fire
// (row-level handler + sparkline handler).
function SparkCell({
  value, spark, color, title, onClick, mode, threshold,
}: {
  value: React.ReactNode;
  spark: (number | null)[]; // v0.10.386 — null = veri yok (Sparkline sözleşmesi)
  color: string;
  title: string;
  onClick: () => void;
  // M4 granular sparklines — trend cells ride the 'area' default
  // (gradyan + uç-nokta); the error-rate column opts into 'bars' with
  // a threshold so breach buckets read red/amber at a glance.
  mode?: 'area' | 'bars' | 'count';
  threshold?: number;
}) {
  return (
    // Whole-cell click target (value + sparkline) so the operator can
    // aim at the number or the spark and still land on the metric
    // chart. stopPropagation keeps the row-level nav (→ service
    // detail) from firing underneath — a click on the metric cell
    // means "chart this metric", not "open the service".
    <span
      onClick={(e) => { e.stopPropagation(); onClick(); }}
      style={{ display: 'inline-flex', alignItems: 'center', gap: 8, justifyContent: 'flex-end', cursor: 'pointer' }}>
      <span>{value}</span>
      <Sparkline
        values={spark}
        color={color}
        title={`${title} — click to chart in Explore`}
        onClick={onClick}
        mode={mode}
        threshold={threshold}
      />
    </span>
  );
}

// v0.10.922 (sade palet adım 1) — satır mini-grafiklerinin TEK nötr
// çizgisi. Spans/avg/p99 eskiden accent2 / accent / warn ile ayrı
// renklerdeydi: renk kolon KATEGORİSİNİ kodluyordu, sapmayı değil — p99
// yalnız p99 olduğu için amber okunuyordu. Kolon başlığı zaten ne
// olduğunu söylüyor; renk artık yalnız sapmaya ayrılıyor.
const SPARK_NEUTRAL = 'var(--text3)';

// v0.10.922 (sade palet adım 1) — hata serisi YALNIZ pencerede >0 bir
// kova varsa --err; düz sıfır seri nötr (K5: sağlıklı durum renk almaz).
// Kova yoksa/hepsi null ise de nötr — Sparkline zaten "—" basar.
function errSparkColor(series: (number | null)[]): string {
  return series.some(v => v != null && v > 0) ? 'var(--err)' : SPARK_NEUTRAL;
}

// v0.10.922 (sade palet adım 1) — Err% değeri. 0.00% sağlıklı/normal
// durum: K5 gereği yeşil `b-ok` rozeti YOK, düz --text3 metin. >0 eski ton
// kuralını (>5 err, >0 warn) aynen korur ve rozet TEK sinyaldir (hücreye
// ayrıca renkli değer/zemin eklenmez). Sayı her durumda yazılı — renk tek
// başına bilgi taşımaz.
function ErrRateValue({ pct }: { pct: number }) {
  if (!(pct > 0)) return <span style={{ color: 'var(--text3)' }}>{fmtFixed(pct, 2)}%</span>;
  return <span className={`badge ${pct > 5 ? 'b-err' : 'b-warn'}`}>{fmtFixed(pct, 2)}%</span>;
}

// Apdex score → yalnız ZAYIF skorlar sinyal taşır.
//   ≥ 0.94  Excellent (nötr --text2 metin)
//   ≥ 0.85  Good      (nötr --text2 metin)
//   ≥ 0.70  Fair      (warn rozet)
//   <  0.70 Poor      (err rozet)
// v0.10.922 (sade palet adım 1) — eski yeşil `b-ok` (≥0.94) ve mavi
// `b-info` (0.85–0.94) bantları kalktı: K5 gereği sağlıklı durum nötr,
// "iyi" ile "çok iyi" arasındaki fark renk değil sayı. Bant adı title'da
// yazılı — renk tek başına bilgi taşımasın.
// v0.10.2451 — metrik-yalnız satırın ad ipucu (görünür rozet yok, v0.10.2445).
const METRIC_ONLY_TIP = 'No traces in this window — this service is seen only in VictoriaMetrics RED (upstream tail sampling dropped its traces, or it is not traced). Values are unsampled metric; span columns (Apdex, lifecycle) are empty.';

function ApdexBadge({ value }: { value: number }) {
  if (value == null || isNaN(value)) return <span style={{ color: 'var(--text3)' }}>—</span>;
  const band = value >= 0.94 ? 'Excellent'
             : value >= 0.85 ? 'Good'
             : value >= 0.70 ? 'Fair'
             : 'Poor';
  const title = `Apdex ${fmtFixed(value, 2)} — ${band}`;
  if (value >= 0.85) {
    return <span style={{ color: 'var(--text2)' }} title={title}>{fmtFixed(value, 2)}</span>;
  }
  return <span className={`badge ${value >= 0.70 ? 'b-warn' : 'b-err'}`} title={title}>{fmtFixed(value, 2)}</span>;
}

// TOUR_COL_ANCHOR — v0.10.1334: rehberli turun kolon başlığı çapaları
// (features/tour/steps.ts TOUR_ANCHORS; targetPin.test literal'leri burada arar).
const TOUR_COL_ANCHOR: Record<string, string> = {
  spanCount: 'services-col-spans',
  errorRate: 'services-col-errors',
  p99:       'services-col-p99',
  p99Delta:  'services-col-delta',
};

// v0.10.2488 (entity tutarlılık dilim 4, A2) — yerel HealthDot kalktı; tek
// tanım components/coremetry/HealthDot (yalnız açık Problem'den). İpucu
// sunucunun nedenini taşımaya devam eder (rozet tartışılabilir kalsın).
function healthTitle(health: string, reason?: string, openProblems?: number): string {
  return reason
    ? `${health.toUpperCase()} · ${reason}${openProblems ? ` · ${openProblems} open problem${openProblems === 1 ? '' : 's'}` : ''}`
    : `${health.toUpperCase()} · healthy${openProblems ? ` · ${openProblems} open` : ''}`;
}

// ServicesPagerExtras — eski tablo-altı özet satırı, artık Pager'ın
// `extras` yuvasında. v0.9.1015'e kadar sayfalama tablonun ÜSTÜNDE
// (filtre barında) ve özet ALTINDA duruyordu: aynı sorunun iki yarısı
// ekranın iki ucundaydı. Tek şeritte birleştiler.
// v0.10.2444 — RED sütununda filo sırası ucu, diğerlerinde /api/services (aynı parametreler).
type ServicesPageResp = { services: Service[]; hasMore: boolean; total?: number } & Partial<Pick<ServicesMetricRankPage, 'ranked' | 'metricRanked' | 'notes'>>;
function servicesPageFetch(fleetSort: boolean): (r: RangeParams, o: ServicesPageOpts) => Promise<ServicesPageResp> {
  return fleetSort ? api.servicesMetricRank : api.servicesPage;
}

// v0.10.922 (sade palet adım 1) — sortBy/env vurgusu --accent2 idi ama
// ikisi de link DEĞİL (--accent2 yalnız linklere); vurgu kalın --text.
// v0.10.2437 — sortNote: metrik değerli sütunda sıralamanın gerçek tabanı
// ('metric' = tek sayfa, gösterilen değerle; 'spans' = sayfalı, sunucunun
// örneklenmiş span sırası — metrik sayfalar arası sıralanamaz).
function ServicesPagerExtras({ shown, sortBy, sortDir, env, sortNote, rank }: {
  shown: number; sortBy: string; sortDir: string; env: string; sortNote: ServicesSortNote; rank: ServicesRankInfo | null;
}) {
  return (
    <>
      {shown} services · sorted by <b style={{ color: 'var(--text)' }}>{sortBy}</b> {sortDir}
      {sortNote === 'metric' && (
        <span title="All matching services fit on this page, so rows are ordered by the values shown (unsampled metric where present, sampled spans otherwise).">
          {' '}(shown values)
        </span>
      )}
      {sortNote === 'fleet' && rank && (
        <span title={`Ranked across all pages by the value shown in the column: the unsampled VictoriaMetrics value for the ${fmtNum(rank.metricRanked)} services that have one, the sampled span value (marked sampled) for the rest.`}>
          {' '}(fleet rank on shown values)
        </span>
      )}
      {sortNote === 'spans' && (
        <span title={'The list is paged on the server and ranked by sampled span values before paging; metric values are read only for the visible page, so they cannot reorder across pages. Cells still show the unsampled metric where present.'
          + (rank?.notes?.length ? ' Fleet metric rank unavailable: ' + rank.notes.join('; ') : '')}>
          {' '}(server rank on sampled spans)
        </span>
      )}
      {/* v0.8.385 — empty-state honesty: the span sparkline source
          (5m summary MV) has no env dimension, so under an env
          filter those thumbnails are omitted. v0.10.2437 — rows with an
          unsampled metric source keep env-scoped metric sparklines. */}
      {env && (
        <span title="Span sparklines aggregate across all environments (their materialized view has no env dimension), so they are hidden while an environment filter is active. Metric sparklines are env-scoped and stay.">
          {' '}· env <b style={{ color: 'var(--text)' }}>{env}</b> — span sparklines hidden (all-environment source)
        </span>
      )}
    </>
  );
}
