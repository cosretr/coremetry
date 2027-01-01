// useServicesPage — /services liste durumu: URL süzgeçleri, sunucu sıralaması,
// sayfa isteği + satır istekleri, sabitleme. Görünüm Services.tsx.
import { isUnread } from '@/lib/unreadParts';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router';
import { sparkMaxSlotsForWidth, SPARK_DEFAULT_WIDTH } from '@/lib/sparkline';
import { formatRuntime } from '@/components/ServiceRuntimeBadge';
import { useDataTable } from '@/components/ui/DataTable';
import {
  DEFAULT_SERVICES_SORT, serviceColumns, sanitizeServicesSort, decodeLegacyServicesSort,
} from '@/lib/servicesTable';
import { useAllServiceRuntimes, useServicesMetadata } from '@/lib/queries';
import { api } from '@/lib/api';
import type { RangeParams, ServicesPageOpts } from '@/lib/api';
import type {
  Service, ServiceMetadata, ServiceRedMetricRow, ServiceRedSparkRow, ServicesMetricRankPage, SparklineBucket, TimeRange,
  WorkloadRollout,
} from '@/lib/types';
import { servicesSortScope, servicesSortNote, resortByDisplayed, METRIC_SORT_COLS, FLEET_SORT_COLS } from '@/lib/servicesMetricRed';
import type { ServicesRankInfo } from '@/lib/servicesMetricRed';
import { timeRangeToNs } from '@/lib/utils';
import { compact } from '@/lib/format/number';
import { encodeRange } from '@/lib/urlState';
import { useUrlParams } from '@/lib/urlParams';
import { SERVICES_URL_SPEC, SERVICES_FILTERS_EMPTY } from '@/lib/servicesUrlSpec';
import { SERVICES_SOURCE_SPEC, type ServicesSource } from '@/lib/servicesSource';
import { getItem } from '@/lib/storage';
import { getPinnedServices, isServicePinned, toggleServicePin } from '@/lib/recentServices';
import { useLang } from '@/lib/i18n';
import { useReturnSnapshot } from '@/lib/returnMemory';

// 50 servis / sayfa; tek seferde 10k+ servis tarayıcıyı kilitler.
export const PAGE_SIZE = 50;

// Metrik kaynağında RED sütunu + Last seen filo sırası ucundan (/api/services-metric-rank); span
// kaynağında yalnız Last seen (CH o sütunu sıralayamaz, metrik arka ucu gerekmez); diğerleri /api/services.
// 2026-12-18 — Problem sütunu da iki kaynakta o uçtan (sıra Go'da, services_problem_sort.go).
export const SPAN_FLEET_SORT_COLS = new Set(['lastSeen', 'problems']);
type ServicesPageResp = { services: Service[]; hasMore: boolean; total?: number } & Partial<Pick<ServicesMetricRankPage, 'ranked' | 'metricRanked' | 'notes' | 'notesMsgs' | 'failed'>>;
/** Sunucunun okuyamadığı bölüm → uyarıdaki adı. */
const FAILED_LABEL: Readonly<Record<string, string>> = {
  problems: 'unread.problemCounts', prior: 'unread.prior', seen: 'unread.lastSeen',
  namespace: 'unread.namespaces', namespaceCounts: 'unread.namespaces', servers: 'unread.servers',
};
function servicesPageFetch(fleetSort: boolean): (r: RangeParams, o: ServicesPageOpts) => Promise<ServicesPageResp> {
  return fleetSort ? api.servicesMetricRank : api.servicesPage;
}

interface ServicesReturn {
  data: Service[];
  scope: string | null;
  sparklines: Record<string, SparklineBucket[]>;
  redMetric: Record<string, ServiceRedMetricRow>;
  redSpark: Record<string, ServiceRedSparkRow>;
  lastDeploy: Record<string, WorkloadRollout>;
  lastDeployRangeNs: { from: number; to: number } | null;
  hasMore: boolean;
  total: number | null;
  rank: ServicesRankInfo | null;
}

export function useServicesPage(
  range: TimeRange, env: string, page: number, setPage: (next: number | ((p: number) => number)) => void,
) {
  // undefined = ilk yükleme, null = okuma hatası.
  // Servisten geri dönünce son satırlar hemen durur, okuma arkada yenilenir.
  const [back, keepForReturn] = useReturnSnapshot<ServicesReturn>('services');
  const [data, setData] = useState<Service[] | null | undefined>(back?.data);
  // Yenilemede tablo ve süzgeç satırı yerinde kalır (solgun); iskelet yalnız ilk yüklemede.
  const [refreshing, setRefreshing] = useState(false);
  const [retryNonce, setRetryNonce] = useState(0);
  // Sunucunun metni AYNEN gösterilir: operatör onu ticket'a yapıştırıyor.
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const dataRef = useRef<Service[] | null | undefined>(undefined);
  dataRef.current = data;
  // Sayfa>0 iken bir girdi değişince eski sayfayla atılacak boşa isteği atlamak için imza.
  const fetchSigRef = useRef<string | null>(null);
  // Yan verilerin ait olduğu kapsam (aralık / ortam / cluster / kaynak).
  const sideScopeRef = useRef<string | null>(back?.scope ?? null);
  const [sparklines, setSparklines] = useState<Record<string, SparklineBucket[]>>(back?.sparklines ?? {});
  // Görünen servislerin örneklenmemiş RED'i ve metrik mini-grafikleri; yoksa span değeri.
  const [redMetric, setRedMetric] = useState<Record<string, ServiceRedMetricRow>>(back?.redMetric ?? {});
  const [redSpark, setRedSpark] = useState<Record<string, ServiceRedSparkRow>>(back?.redSpark ?? {});
  // 2026-12-18 — "Son deploy": sayfadaki servislerin son rollout'u (tek istek; yoksa / hata "—").
  const [lastDeploy, setLastDeploy] = useState<Record<string, WorkloadRollout>>(back?.lastDeploy ?? {});
  // Noktanın ölçütü: listeyi getiren İSTEĞİN aralığı (ns). Render'da memo'lanan
  // aralık ön ayarlı pencerede (Son 1 sa) eski 'to'da kalır ve sonradan
  // başlayan rollout noktasız çıkardı (inceleme bulgusu 2026-12-18).
  // Listeyi düşürmeyen yan okumalar: düşen parça boş değil, adıyla söylenir (i18n anahtarları).
  const [sideMissing, setSideMissing] = useState<readonly string[]>([]);
  const miss = (key: string) => setSideMissing(m => (m.includes(key) ? m : [...m, key]));
  const [lastDeployRangeNs, setLastDeployRangeNs] = useState<{ from: number; to: number } | null>(back?.lastDeployRangeNs ?? null);
  const lang = useLang();
  const runtimes = useAllServiceRuntimes().data;
  // Seçici satırının ek etiketi ("Java 21 · 12.4K span"); yeni istek yok, yalnız eldeki veri.
  const pickerMeta = useMemo(() => {
    const spans = new Map((data ?? []).map(s => [s.name, s.spanCount]));
    return (name: string) => {
      const rt = runtimes?.[name] ? formatRuntime(runtimes[name]) : '';
      const n = spans.get(name);
      return [rt, n != null ? `${compact(n, lang)} span` : ''].filter(Boolean).join(' · ') || undefined;
    };
  }, [data, runtimes, lang]);
  // Takım süzgeçlerinin seçenekleri katalogdan; {} yedeği kimliğini korusun diye memo.
  const catalogQ = useServicesMetadata();
  const catalog = useMemo<Record<string, ServiceMetadata>>(
    () => catalogQ.data ?? {}, [catalogQ.data]);
  // Sabitlenen servisler tek kaynakta (recentServices); eski anahtardaki pinler bir kez taşınır, anahtar silinir.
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
  const [searchParams, setSearchParams] = useSearchParams();
  const [hasMore, setHasMore] = useState(back?.hasMore ?? false);
  // Kesin toplam (?withTotal=1); cluster/env süzgecinde ham yol döndürmez → null.
  const [total, setTotal] = useState<number | null>(back?.total ?? null);
  const [rank, setRank] = useState<ServicesRankInfo | null>(back?.rank ?? null);
  useEffect(() => {
    keepForReturn(data ? { data, scope: sideScopeRef.current, sparklines, redMetric, redSpark, lastDeploy, lastDeployRangeNs, hasMore, total, rank } : undefined);
  }, [data, sparklines, redMetric, redSpark, lastDeploy, lastDeployRangeNs, hasMore, total, rank, keepForReturn]);

  // Süzgeçler URL'den türetilir (yerel kopya yok): paylaşılan link, yenileme ve geri/ileri aynen uygulanır.
  const [uf, setUf] = useUrlParams(SERVICES_URL_SPEC);
  const committedFilter = uf.q;
  const errorsOnly = uf.err;
  const minSpans = uf.minSpans;
  const minP99 = uf.minP99;
  const ownerTeam = uf.ownerTeam;
  const sreTeam = uf.sreTeam;
  const cluster = uf.cluster;
  const namespace = uf.namespace;
  const tech = uf.tech;
  // Liste kaynağı URL'de (varsayılan span; lib/servicesSource.ts).
  const [{ source }, setSourceUrl] = useUrlParams(SERVICES_SOURCE_SPEC);
  const setSource = (v: ServicesSource) => setSourceUrl({ source: v });
  const metricSource = source === 'metric';
  // Kaynak değişince (düğme, geri / ileri, derin link) öbür kaynağın satırları yeni etiketle
  // bir an bile görünmesin: veri render sırasında temizlenir, iskelet yeni yanıta kadar durur.
  const [shownSource, setShownSource] = useState(source);
  if (shownSource !== source) {
    setShownSource(source);
    setData(undefined);
    setRefreshing(false);
    setRedMetric({});
    setRedSpark({});
  }
  const [clusterOptions, setClusterOptions] = useState<string[]>([]);
  const [namespaceOptions, setNamespaceOptions] = useState<string[]>([]);

  // Seçicinin taslağı; sunucu sorgusu yalnız commit'te (Enter / Search / 350 ms boşta).
  // Dış değişim taslağı günceller; kendi commit'imizin yankısı lastQRef ile ayrılır.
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

  // Sıra ve bütün süzgeçler sunucuda (HAVING). Yeni sayfa gelene dek eski satırlar OLDUĞU
  // GİBİ kalır (soft-wait söyler): yerel süzme listeyi önce kısaltıp sonra uzatıyordu.
  // Sabitlenenler önde.
  const sorted = useMemo(() => {
    if (!data || pinned.size === 0) return data;
    const pinnedRows: Service[] = [];
    const restRows: Service[] = [];
    for (const row of data) {
      if (pinned.has(row.name)) pinnedRows.push(row);
      else restRows.push(row);
    }
    return [...pinnedRows, ...restRows];
  }, [data, pinned]);

  // Sıralama durumu DataTable'da (serverSort): sütun kimliği = sunucunun ?sort= anahtarı.
  // Eski ?sort=&dir= linkleri yalnız açılışta okunur.
  const legacySort = useMemo(() => decodeLegacyServicesSort(window.location.search), []);
  // P99 Δ yalnız kıyas açıkken çizilir; p99Delta sıralaması kıyası açar (önceki sıra bir sonraki render'a taşınır).
  const [deltaSorted, setDeltaSorted] = useState(false);
  const showDelta = searchParams.get('compare') === 'prior' || deltaSorted;
  const dt = useDataTable<Service>({
    storageKey: 'services', columns: serviceColumns(showDelta, lang, metricSource), rows: sorted ?? [],
    serverSort: true,
    initialSort: DEFAULT_SERVICES_SORT,
    urlSortFallback: legacySort,
  });
  // Bayat kalıcı sütun kimliği sunucunun ORDER BY'ına ulaşmaz.
  const { sort: sortBy, dir: sortDir } = sanitizeServicesSort(dt.sort);
  if ((sortBy === 'p99Delta') !== deltaSorted) setDeltaSorted(sortBy === 'p99Delta');
  // Her sayfa kendi içinde gösterilen değerle dizilir; kapsam yalnız alt şerit notunu seçer.
  // Span kaynağında sıra sunucunun (CH ORDER BY, tüm sayfalar); istemci yeniden dizmez.
  const sortScope = rank?.ranked ? 'server' : servicesSortScope(page, total, hasMore, PAGE_SIZE);
  const displayRows = useMemo(
    () => (metricSource ? resortByDisplayed(sorted ?? [], redMetric, sortBy, sortDir, pinned) : sorted ?? []),
    [metricSource, sorted, redMetric, sortBy, sortDir, pinned]);
  const metricSortNote = metricSource ? servicesSortNote(sortBy, Object.keys(redMetric).length > 0, sortScope, rank) : null;
  // Önceki-pencere kıyası URL'de; p99Delta sıralaması onu zorunlu kılar (sunucu da zorlar).
  const compare = searchParams.get('compare') === 'prior' || sortBy === 'p99Delta';
  const setCompare = (v: boolean) => setSearchParams(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set('compare', 'prior'); else next.delete('compare');
    return next;
  }, { replace: true });

  useEffect(() => {
    // Sunucu süzgeçleri imzada: değişim hem yeniden çeker hem sayfa 0'a döner.
    const sig = JSON.stringify([committedFilter, range, sortBy, sortDir, ownerTeam, sreTeam, tech, cluster, env, namespace, errorsOnly, minSpans, minP99, compare, metricSource]);
    if (page !== 0 && fetchSigRef.current !== null && fetchSigRef.current !== sig) {
      // Sayfa-dışı girdi değişti, page hâlâ eski: sıfırlama efekti page=0 yapacak; bu tur boşa — atla.
      fetchSigRef.current = sig;
      return;
    }
    fetchSigRef.current = sig;
    if (dataRef.current && dataRef.current.length) {
      setRefreshing(true);
    } else {
      setData(undefined);
    }
    setLoadErr(null);
    // Yan veriler (mini grafik, metrik RED, son deploy) istek başında SİLİNMEZ: eski satırlar
    // eksiksiz kalır. Kapsam (aralık / ortam / cluster / kaynak) değiştiyse yeni sayfayla aynı
    // anda silinir: eski aralığın eğrisi yeni sayıların yanında durmaz.
    const scope = JSON.stringify([encodeRange(range), env, cluster, metricSource]);
    // Eski bir yanıt en son gelip taze sayfayı ezmesin.
    let cancelled = false;
    const r = timeRangeToNs(range);
    // İki aşama: önce sayfa, sonra yalnız o adlar için satır istekleri (tümü için çok MB olurdu).
    const rankByMetric = metricSource && METRIC_SORT_COLS.has(sortBy);
    servicesPageFetch(metricSource ? FLEET_SORT_COLS.has(sortBy) : SPAN_FLEET_SORT_COLS.has(sortBy))(r, {
      limit: PAGE_SIZE,
      offset: page * PAGE_SIZE,
      name: committedFilter || undefined,
      // Sıra CH'de LIMIT/OFFSET'ten önce: sayfa genel sıralamayı yansıtır.
      sort: sortBy,
      dir: sortDir,
      // Takım / teknoloji / namespace sunucuda ad izin listesine çözülür: sayfalama doğru kalır.
      ownerTeam: ownerTeam || undefined,
      sreTeam: sreTeam || undefined,
      tech: tech || undefined,
      errorsOnly: errorsOnly ? '1' : undefined,
      compare: compare ? 'prior' as const : undefined,
      minSpans: minSpans ? Number(minSpans) : undefined,
      minP99: minP99 ? Number(minP99) : undefined,
      cluster: cluster || undefined,
      env: env || undefined,
      namespace: namespace || undefined,
      withTotal: '1',
    }).then(resp => {
      if (cancelled) return;
      setData(resp?.services ?? []);
      setRefreshing(false);
      setHasMore(resp?.hasMore ?? false);
      setTotal(resp?.total ?? null);
      setRank(rankByMetric && resp ? { ranked: !!resp.ranked, metricRanked: resp.metricRanked ?? 0, notes: resp.notes, notesMsgs: resp.notesMsgs } : null);
      const names = (resp?.services ?? []).map(s => s.name);
      setSideMissing(m => [...new Set([...m.filter(k => k === 'unread.scopeFilters'), ...(resp?.failed ?? []).flatMap(k => FAILED_LABEL[k] ?? [])])]);
      if (sideScopeRef.current !== scope) {
        sideScopeRef.current = scope;
        setSparklines({}); setRedMetric({}); setRedSpark({}); setLastDeploy({});
      }
      // Span sparkline MV'sinde env boyutu yok: env süzgecinde istenmez (alt şerit nedenini söyler).
      if (names.length > 0 && !env) {
        api.serviceSparklines(r, names, sparkMaxSlotsForWidth(SPARK_DEFAULT_WIDTH)).then(d => { if (!cancelled) setSparklines(d ?? {}); }).catch(() => { if (!cancelled) { setSparklines({}); miss('unread.spark'); } });
      }
      // Son deploy: sayfa başına TEK istek, iki kaynakta da (metrik ucu yok); hata → "—".
      if (names.length > 0) {
        api.servicesLastDeploy(names).then(d => {
          if (cancelled) return;
          setLastDeploy(d?.enabled ? d.services ?? {} : {});
          setLastDeployRangeNs(r);
        }).catch(() => { if (!cancelled) { setLastDeploy({}); miss('unread.lastDeploy'); } });
      }
      // Metrik kaynağında sayfa başına tek RED çağrısı; başarısızsa span değerleri kalır.
      if (metricSource && names.length > 0) {
        api.servicesRedMetric(r, names, { env, cluster }).then(d => {
          if (cancelled) return;
          const rm = d?.services ?? {};
          setRedMetric(rm);
          // Metrik mini-grafikleri yalnız kaynağı çözülmüş servisler için, aynı env/cluster kapsamı.
          const ms = Object.keys(rm).sort();
          if (ms.length === 0) { setRedSpark({}); return; }
          api.servicesRedMetricSpark(r, ms, ms.map(n => rm[n].source), sparkMaxSlotsForWidth(SPARK_DEFAULT_WIDTH), { env, cluster })
            .then(sp => { if (!cancelled) setRedSpark(sp?.services ?? {}); }).catch(() => { if (!cancelled) { setRedSpark({}); miss('unread.spark'); } });
        }).catch(() => { if (!cancelled) { setRedMetric({}); setRedSpark({}); miss('unread.redMetric'); } });
      }
    }).catch(e => {
      if (cancelled) return;
      setData(null); setRefreshing(false); setHasMore(false); setTotal(null); setRank(null);
      setLoadErr(e instanceof Error ? e.message : String(e));
    });
    return () => { cancelled = true; };
  }, [range, page, committedFilter, sortBy, sortDir, ownerTeam, sreTeam, tech, cluster, env, namespace, errorsOnly, minSpans, minP99, compare, metricSource, retryNonce]);

  // Girdi değişince sayfa 0. İlk koşu atlanır (paylaşılan ?page= silinmesin); range
  // kimliği değil dizgesi: auto-refresh tik'i operatörü 1. sayfaya fırlatmasın.
  const rangeSig = encodeRange(range);
  const filtersMounted = useRef(false);
  useEffect(() => {
    if (!filtersMounted.current) { filtersMounted.current = true; return; }
    setPage(0);
  }, [committedFilter, rangeSig, sortBy, sortDir, ownerTeam, sreTeam, tech, cluster, env, namespace, errorsOnly, minSpans, minP99, compare, source, setPage]);

  // Cluster / namespace seçenekleri aralık değişince (sunucuda 60 s önbellekli).
  useEffect(() => {
    const { from, to } = timeRangeToNs(range);
    setSideMissing(m => m.filter(k => k !== 'unread.scopeFilters'));
    api.clusters(from, to).then(r => setClusterOptions(r?.clusters ?? []))
      .catch(() => { setClusterOptions([]); miss('unread.scopeFilters'); });
    api.namespaces(from, to).then(r => setNamespaceOptions(r?.namespaces ?? []))
      .catch(() => { setNamespaceOptions([]); miss('unread.scopeFilters'); });
  }, [range]);

  const apply = () => setCommittedFilter(serviceFilter.trim());
  // Yazılan süzgeç 350 ms boşta kendiliğinden commit olur (tuş başına CH sorgusu yok).
  useEffect(() => {
    const t = setTimeout(() => setCommittedFilter(serviceFilter.trim()), 350);
    return () => clearTimeout(t);
  }, [serviceFilter]);

  // Tek URL yazımı; cluster / namespace Reset'te korunur.
  const reset = () => {
    setServiceFilter('');
    lastQRef.current = '';
    setUf({ ...SERVICES_FILTERS_EMPTY, cluster, namespace });
  };

  return {
    data, refreshing, loadErr, sideMissing: isUnread(catalogQ) ? [...sideMissing, 'unread.teams'] : sideMissing,
    retry: () => { setRetryNonce(n => n + 1); if (isUnread(catalogQ)) void catalogQ.refetch(); },
    sparklines, redMetric, redSpark, lastDeploy, lastDeployRangeNs, runtimes, pickerMeta, catalog,
    pinned, togglePin, hasMore, total, rank,
    uf, setUf, clusterOptions, namespaceOptions,
    serviceFilter, setServiceFilter, apply, reset,
    source, setSource,
    dt, sortBy, sortDir, showDelta, displayRows, metricSortNote, compare, setCompare,
  };
}
