import { Fragment, useEffect, useMemo, useState, type ReactNode } from 'react';
import { Pager } from './Pager';
import { rowActivation, stopRowClick } from '@/lib/a11y';
import { dbTracesHref } from '@/lib/pivotHref';
import { messagingTopicHref } from '@/pages/messaging/topicHref'; // v0.10.586
import { dbSeverityBadgeClass } from '@/pages/databases/databaseProblems'; // v0.10.1027
import { Link, useNavigate, useSearchParams } from 'react-router';
import { Sparkline } from './Sparkline';
import { TrendDelta } from './TrendDelta';
import { Button } from './ui/Button';
import { fmtNum, timeRangeToNs, rowClickHandlers, fmtMs, fmtPct, fmtFixed } from '@/lib/utils';
import { trendsEnabled, latencyPresent, depRowKey, resolveTrends, parseStoredOrder } from '@/lib/depsTable';
import { msgP99Delta } from '@/lib/msgBalance';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { depRowMatches, normalizeDepSearch } from '@/lib/depRowFilter';
import { stickyLeftOffsets } from '@/lib/dataTable';
import { reconcileColumnModel } from '@/lib/columnModel';
import { getRaw, setRaw, removeRaw } from '@/lib/storage';
import { DetailDrawer } from '@/features/dependencies/DetailDrawer';
import { useDepTrends } from '@/lib/queries/dependencies';
import type { DataTableColumn } from '@/lib/dataTable';
import { fmtSmart } from '@/lib/chartFmt';
import { svcListLabel, type KafkaTopicStat } from '@/pages/messaging/kafkaOverview'; // v0.10.1961
import type { TimeRange, DBTrend } from '@/lib/types';
import { t, tf, useLang, type Lang } from '@/lib/i18n'; // v0.10.2311 — tablo + çekmece metinleri arayüz dilinde (TR aynı)
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { ColumnsMenu } from '@/components/coremetry/ColumnsMenu';
import { Button as ShButton } from '@/components/shadcn/button';
import { duration } from '@/lib/format/duration'; // 2026-12-18 (Databases tur 1, D5)
import { percent } from '@/lib/format/percent';

// Row is the shape both /databases and /messaging hand to this
// component. We type-erase the row-specific labelling (Instance
// vs Destination, System vs System) via the props above; the
// table logic is otherwise identical.
/** v0.10.1959 — lag hücre tonu: servis Messaging sekmesindeki eşik (lib/kafkaMetrics `ge(1000, 10000)`). */
export function lagTone(lag: number | undefined): string {
  if (lag == null) return '';
  return lag >= 10_000 ? 'cell-err' : lag >= 1_000 ? 'cell-warn' : '';
}

/** v0.10.1961 — Kafka UI kolon hücreleri (Partitions · Producers · Consumers · Produce/s · Consume/s);
 *  v0.10.2205: kolon kimliğiyle tek hücre (kullanıcı kolon sırası).
 *  2026-12-19 (Messaging tur 3, M2) — `shared`: aynı topic adı listede birden çok satırda; okuma yalnız
 *  topic adına göre olduğundan değer bu satırın değil, o adı taşıyan bütün satırların ortak değeri. Değer
 *  soluk noktalı alt çizgi (genişlik almaz: dar sayı hücresi kırpılmaz) ve ipucu alır; renk / kolon / satır
 *  boyu değişmez. (Satır içi "Σ" glifi 1440 px'te "413 re…" / "Σ…" kırpıyordu — tarayıcıda görüldü.) */
function kafkaCell(id: string, k: KafkaTopicStat | undefined, lang: Lang = 'tr', shared = false): ReactNode {
  const none = <span className="cell-muted">—</span>;
  const mark = (v: ReactNode) => (shared ? <SharedMark>{v}</SharedMark> : v);
  const rate = (v: number | undefined) => (v == null ? none : mark(fmtSmart(v, 'reqps')));
  const tip = (base: string) => sharedTip(base, shared, 'total', lang);
  // v0.10.1974 — adlar yalnız görünen sayfa için okunur; gelmeden ya da adsız topic'te servis SAYISI.
  const svcs = (list: string[] | undefined, n: number | undefined, what: string) => (list?.length
    ? <td title={tip(`${what}: ${list.join(', ')}`)}><span className={shared ? 'cell-ellipsis mono dep-shared' : 'cell-ellipsis mono'} data-testid={shared ? 'dep-shared-mark' : undefined}>{svcListLabel(list)}</span></td>
    : n ? <td title={tip(tf('deps.svcLoading', lang, { n, what }))}>{mark(tf('deps.svcCount', lang, { n }))}</td>
    : <td title={tf('deps.noVmMetric', lang, { what })}>{none}</td>);
  switch (id) {
    case 'partitions': return (
      <td className="num" title={tip(t('deps.partitionsTip', lang))}>
        {k?.partitions != null ? mark(fmtNum(k.partitions)) : none}
      </td>
    );
    case 'producers': return svcs(k?.producers, k?.producerCount, 'producer');
    case 'consumers': return svcs(k?.consumers, k?.consumerCount, 'consumer');
    case 'kproduce': return <td className="num" title={tip(t('deps.kproduceTip', lang))}>{rate(k?.produce)}</td>;
    case 'kconsume': return <td className="num" title={tip(t('deps.kconsumeTip', lang))}>{rate(k?.consume)}</td>;
  }
  return <td />;
}

/** 2026-12-19 (M2) — ortak topic değeri: soluk noktalı alt çizgi; anlamı hücrenin ipucunda. */
function SharedMark({ children }: { children: ReactNode }) {
  return <span className="dep-shared" data-testid="dep-shared-mark">{children}</span>;
}

/** Lag hücresinin içeriği: değer yoksa soluk "—"; ortak topic ise işaretli (M2). */
function lagBody(r: { lag?: number; kafkaShared?: boolean }): ReactNode {
  if (r.lag == null) return <span className="cell-muted">—</span>;
  if (r.kafkaShared) return <SharedMark>{fmtNum(r.lag)}</SharedMark>;
  return fmtNum(r.lag);
}

/** 2026-12-19 (M2) — SAF: ortak topic hücresinin ipucu (ortak değilse taban metin aynen). */
export function sharedTip(base: string, shared: boolean, how: 'total' | 'max', lang: Lang): string {
  return shared ? `${t(how === 'max' ? 'deps.sharedMax' : 'deps.sharedTotal', lang)}\n${base}` : base;
}

export interface DepRow {
  system: string;
  /** v0.10.1959 — Kafka consumer lag (VM `kafka_consumer_records_lag_max`, topic başına en kötü partition); yoksa undefined. */
  lag?: number;
  /** v0.10.1961 — Kafka UI kolonları (VM, topic etiketli istemci metrikleri; pages/messaging/kafkaOverview). */
  kafka?: KafkaTopicStat;
  /** 2026-12-19 (Messaging tur 3, M2) — bu satırın topic adı listede başka satırda da var: `kafka` ve `lag`
   *  bütün o cluster'ların ortak değeri (okuma yalnız topic adına göre). Hücreler işaret + ipucu alır. */
  kafkaShared?: boolean;
  // Messaging-only — physical cluster identifier. Empty / undefined
  // for DB rows. Surfaced as a Cluster column when any row in
  // the set has it populated so a Kafka deployment with one
  // cluster doesn't gain an empty column.
  cluster?: string;
  // EITHER instance (DB) OR destination (messaging). Both are
  // optional on the type so the caller can wire whichever it
  // has — the table renders whichever is non-empty.
  instance?: string;
  destination?: string;
  // v0.5.315 — per-database split. One DB host can serve many
  // databases (Oracle SIDs, PostgreSQL / MongoDB / MSSQL DBs).
  // When present, surface as a chip next to the instance so
  // operator sees (host, database) as a single addressable
  // unit instead of collapsing every DB on a host into one row.
  dbName?: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  p99DurationMs: number;
  callers: string[];
  // source: where the row came from. 'receiver' rows are
  // surfaced with a badge and zero RED stats — the drill-down
  // panel (e.g. OracleDB receiver) is the actionable surface.
  source?: 'spans' | 'receiver';
  // v0.8.364 (Stage-2 M1) — messaging-only producer/consumer split,
  // p50, and prior-window deltas. The PAGE computes the /min rates
  // (it owns the window length); raw counts ride along for the
  // error-percentage tooltips. All optional — DB rows never set
  // them and the columns only render for kind='queue'.
  producePerMin?: number;
  consumePerMin?: number;
  produceCount?: number;
  consumeCount?: number;
  produceErrors?: number;
  consumeErrors?: number;
  p50DurationMs?: number;
  // v0.9.816 — kind'a ayrışmış p95: publish (üretim) ve process
  // (işleme) ayrı kolonlar. undefined = ölçüm yok → '—'.
  produceP95Ms?: number;
  consumeP95Ms?: number;
  // v0.9.259 — p95 rode the /api/messaging payload from the day the
  // MV shipped (dependencies.go:863, index 2 of the 3-wide state) and
  // was declared in types.ts, but DepRow never carried it so nothing
  // could render it. There is deliberately no priorP95Ms twin below:
  // MessagingInstance only computes PriorP50Ms / PriorP99Ms.
  p95DurationMs?: number;
  // Prior equal-length window (compare=prior) — undefined when the
  // row had no prior twin, so delta badges stay hidden.
  priorSpanCount?: number;
  priorErrorCount?: number;
  priorProducePerMin?: number;
  priorConsumePerMin?: number;
  priorAvgMs?: number;
  priorP50Ms?: number;
  priorP99Ms?: number;
  // v0.10.1027 — db-only: bu veritabanının ŞU AN açık problem sayısı ve en
  // ağır önemi (GET /api/databases/problems, biçim farkında eşleştirme
  // pages/databases/databaseProblems.ts rowProblemSummary; "problem değil"
  // işaretliler hariç). undefined = problem yok ya da okuma henüz
  // gelmedi/düştü → işaret çizilmez.
  openProblems?: number;
  topSeverity?: 'critical' | 'warning' | 'info';
  // 2026-12-19 (Messaging tur 4, M5) — queue: işaretin kendi adresi (Problems listesi / problem çekmecesi;
  // satırın tıkı çekmece açtığı için rowHref yok) ve ipucuna eklenen cümle (cluster notu + tık hedefi).
  problemHref?: string;
  problemTip?: string;
}

/** 2026-12-19 (D3) — System kolonunun genişliği tablo türüne göre (saf; kolon tanımı testi pinler).
 *  db: çip (mono 13 px, 10 harf + simge + dolgu) tarayıcıda ≈ 122 px ölçüldü → taban 132. Taban 150 iken 1440 px'te
 *  Trend kolonu sığmayıp gizleniyordu (tabanlar toplamı 1218 > 1180); db tablosunda Database ve Top callers
 *  tabanları da bu yüzden biraz indi. queue (/messaging) ve receiver eskisi gibi. */
export const DEP_SYSTEM_COL_W = {
  receiver: { width: 250, minWidth: 220 },
  db: { width: 160, minWidth: 132 },
  queue: { width: 150, minWidth: 110 },
} as const;

type SortKey = 'system' | 'cluster' | 'name' | 'spanCount' | 'errorRate' | 'avg' | 'p99';
const NATURAL: Record<SortKey, 'asc' | 'desc'> = {
  system: 'asc', cluster: 'asc', name: 'asc', spanCount: 'desc',
  errorRate: 'desc', avg: 'desc', p99: 'desc',
};

// DependenciesTable renders the system+instance+RED+callers grid
// shared by /databases and /messaging. Kind controls the column
// header label and the click-through DSL pre-filter so a row
// click lands on /explore scoped to that system+instance.
export function DependenciesTable({
  rows, kind, range, compare, extraControls, openRowKey, onOpenRowChange,
  rowHref, state, pageSize, onPageRows, reorderable = false, renderHeadLabel, storageKey,
  hideFilterStrip = false, receiverColumns = false, trendNote, head,
}: {
  rows: DepRow[];
  // 'db' → uses instance + filters by db.system; 'queue' → uses
  // destination + filters by messaging.system.
  kind: 'db' | 'queue';
  // Time range — drives the detail drawer's per-(service, pod)
  // breakdown query. Same window the parent /databases or
  // /messaging page uses for the overview.
  range: TimeRange;
  // v0.8.364 (Stage-2 M1) — when true, rows carry prior* fields and
  // the metric cells render TrendDelta badges (endpoints pattern).
  compare?: boolean;
  // Extra page-owned controls (e.g. the "Compare vs prior" toggle)
  // rendered inside the filter row so the page keeps one strip.
  extraControls?: ReactNode;
  // v0.8.364 — controlled drawer mode for URL-first pages. When
  // onOpenRowChange is provided the parent owns which row is open
  // (openRowKey, same `system|cluster|name` shape as the internal
  // key) and receives the clicked row (null = close). Uncontrolled
  // pages (/databases) keep the internal useState behaviour.
  openRowKey?: string | null;
  onOpenRowChange?: (row: DepRow | null) => void;
  // v0.9.840 — NAVIGATE MODE, opt-in and deliberately narrow.
  //
  // /databases retires the inline row drawer: a row click goes to the
  // full /database page. This table is SHARED (/databases, /messaging,
  // and any future consumer), so the retirement is a prop, not a
  // rewrite — pass it and the row navigates and grows no expander;
  // omit it and every existing consumer behaves exactly as before.
  // Both affordances move together: the mouse click and the keyboard
  // Enter/o must never disagree about what opening a row means.
  // v0.10.1027 — satırın detay sayfası adresi. Açık problem işareti bu
  // adrese bağlanır; verilmezse işaret bağlantısız çizilir.
  // v0.10.1414 — gezinme kipinin TEK anahtarı (eski `onRowNavigate`
  // sarmalayıcısı kalktı): verilince satırın ilk hücresi bu adrese GERÇEK
  // <Link> (Ctrl/⌘/orta tık yeni sekme, "bağlantıyı kopyala"), satırın boş
  // yeri rowClickHandlers, klavye Enter/o aynı adrese navigate.
  rowHref?: (row: DepRow) => string;
  // v0.10.954 — tablo standardı T12 (VirtualTable `state` emsali): `rows`
  // boşken tablonun İÇİNDE çizilecek durum (ebeveynin yükleniyor / hata /
  // boş'u). Verilmezse türe özgü boş satırı basılır.
  state?: Omit<DataTableStateProps<DepRow>, 'dt' | 'leading' | 'trailing'>;
  /**
   * v0.10.1974 (operatör: "en yoğun 200 yerine sayfalı yapı") — verilirse sıralanmış + süzülmüş satırlar
   * bu boyda sayfalanır (istemci; sıralama tüm kümede). Verilmezse bütün liste (eski davranış).
   */
  pageSize?: number;
  /** Görünen sayfanın satırları (ebeveyn yalnız onlar için ek veri okusun — Messaging servis adları). */
  onPageRows?: (rows: DepRow[]) => void;
  /** v0.10.2205 — başlık sürükle-bırak kolon sırası (/traces deseni; DataTable
   *  `reorderable` + columnModel). Sıra `deps-<kind>` storageKey'iyle
   *  localStorage'da; System sabit (stickyLeft). */
  reorderable?: boolean;
  /** v0.10.2205 — başlık etiketi (sayfanın huni süzgeçleri; DataTableHead renderLabel). */
  renderHeadLabel?: (c: { id: string; label: string }) => ReactNode;
  /** 2026-12-18 (Databases tur 1) — kolon genişliği / gizleme kaydının anahtarı
   *  (varsayılan `deps-<kind>`). /databases'te iki kind="db" tablosu var: aynı
   *  anahtarı paylaşınca biri yazınca öbürünün kolon seçimini eziyordu. */
  storageKey?: string;
  /** 2026-12-18 (Databases tur 2, madde 3) — tablonun kendi süzgeç şeridini
   *  (System seçicisi ?msys, arama ?q, "N of M" sayacı) çizme: /databases bu
   *  süzgeçleri sayfa şeridinde (arama) ve başlık hunilerinde (System) tek
   *  denetimle sunar. ?q / ?msys URL'den okunmaya DEVAM eder (eski bağlantılar
   *  süzer); "Kolonlar ▾" menüsü (türlü tabloda) ince bir satırda kalır.
   *  /messaging geçmez: şeridi aynen. */
  hideFilterStrip?: boolean;
  /** 2026-12-18 (tur 2, madde 2) — receiver satırları: RED / trend / çağıran
   *  kolonları tanım gereği boş (metric_points keşfi, span yok). Yalnız
   *  System · Instance · Problems çizilir. */
  receiverColumns?: boolean;
  /** 2026-12-18 (tur 2, madde 6) — Trend başlığına kapsam notu (ör. env
   *  seçiliyken "tüm ortamlar": trend okuması env'e göre daralmaz). */
  trendNote?: string;
  /** 2026-12-19 (tasarım turu D2) — yalnız şeritsiz kipte (`hideFilterStrip`): bölüm başlığı,
   *  `extraControls` ve "Kolonlar ▾" ile TEK satırda (tablo daha yukarıda başlar). Satır yokken
   *  de çizilir (başlık kalır). /messaging geçmez: görünümü aynı. */
  head?: ReactNode;
}) {
  // v0.9.813 — System filtresi + arama URL'e taşındı (?msys= / ?q=).
  //
  // Bunlar sayfanın GÖRÜNÜMÜNÜ belirleyen seçimlerdi ama yalnız bileşen
  // state'inde yaşıyordu: kopyalanan bir link filtrelenmemiş tabloyu
  // açıyor, SavedViewsBar ise "kaydedilmiş görünüm" diye filtresiz bir
  // görünüm kaydediyordu — yani kaydedilen şey ekranda duran şey
  // DEĞİLDİ.
  //
  // YEREL AYNA YOK, bu yüzden sig-guard'a da gerek yok (v0.8.253'ün
  // konusu URL→state kopyalayan desendi): tek doğruluk kaynağı URL,
  // okuma doğrudan oradan. replace:true — her tuş vuruşu geçmişe
  // girmemeli.
  const lang = useLang();
  const [tparams, setTparams] = useSearchParams();
  const systemFilter = tparams.get('msys') ?? '';
  const search = tparams.get('q') ?? '';
  const setParam = (key: string, v: string) => setTparams(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set(key, v); else next.delete(key);
    return next;
  }, { replace: true });
  const setSystemFilter = (v: string) => setParam('msys', v);
  // v0.10.704 — yalnız boşluktan oluşan değer parametre olarak yazılmaz
  // (URL/kayıtlı görünüm "q= " taşımasın); input'ta yazım aynen kalır.
  const setSearch = (v: string) => setParam('q', v.trim() === '' ? '' : v);
  // Which row's drawer is open. Stores `system|cluster|name` so the
  // drawer survives sort + filter changes (stable identifiers).
  // Controlled mode (v0.8.364) hands ownership to the parent so
  // /messaging can drive it from the ?destination= URL param.
  const [openKeyState, setOpenKeyState] = useState<string | null>(null);
  const controlled = onOpenRowChange !== undefined;
  const openKey = controlled ? (openRowKey ?? null) : openKeyState;
  const navigate = useNavigate();
  const setOpen = (row: DepRow | null, key: string | null) => {
    if (controlled) onOpenRowChange!(row);
    else setOpenKeyState(key);
  };
  // #1 sparkline + #6 health-chip source. One DBTrend per
  // (dbSystem, instance, dbName); we join to the overview rows
  // by (system, instance, dbName) — see trendFor below. null =
  // backend returned null / fetch failed (render the '—'
  // placeholder), undefined = not yet loaded.

  const systems = useMemo(() => {
    const s = new Set<string>();
    for (const r of rows) s.add(r.system);
    return Array.from(s).sort();
  }, [rows]);
  // Show the Cluster column only when at least one row carries
  // a non-default cluster. Single-Kafka-cluster deployments
  // skip the column entirely.
  // v0.10.1959 — lag kolonu yalnız en az bir satırda VM lag değeri varsa (Kafka metriği olmayan kurulumda boş kolon yok).
  const hasLagCol = useMemo(() => kind === 'queue' && rows.some(r => r.lag != null), [kind, rows]);
  // v0.10.1961 — Kafka UI kolonları yalnız VM'de topic etiketli Kafka metriği olan satır varsa.
  const hasKafkaCols = useMemo(() => kind === 'queue' && rows.some(r => r.kafka != null), [kind, rows]);
  const hasClusterCol = useMemo(
    () => rows.some(r => r.cluster && r.cluster !== '(default)'),
    [rows]);

  // v0.5.349 — when instance is the legacy 'unknown' sentinel
  // and a real db.name is available, surface the db.name as
  // the primary label. The MV migration in store.go rewrites
  // 'unknown' → server.address / net.peer.name / etc. for
  // fresh data, but past 5-min buckets keep the literal
  // 'unknown' until they roll out of the retention window.
  // This client-side fallback gives operators readable labels
  // on existing data immediately.
  const nameOf = (r: DepRow) => {
    const inst = r.instance ?? r.destination ?? '';
    if (inst === 'unknown' && r.dbName && r.dbName !== 'default') {
      return r.dbName;
    }
    return inst;
  };

  // v0.10.704 — predicate saf ve paylaşılan (lib/depRowFilter.ts): sayfa
  // başlığındaki "Called from services (X / N)" sayacı da aynı fonksiyonu
  // kullanır; db adı artık koşulsuz eşleşir (denetim bulgusu 1).
  const filtered = useMemo(() => {
    const term = normalizeDepSearch(search);
    return rows.filter(r => depRowMatches(r, term, systemFilter));
  }, [rows, systemFilter, search]);

  // Shared sortable + resizable table. Columns built per-render so the
  // name label (Instance vs Destination) + the optional Cluster column
  // track kind/hasClusterCol. Accessors mirror the prior sort keys.
  //
  // v0.10.1068 (operatör: "Kolonlar kayıyor, sığmıyor") — /messaging'de 16
  // kolon 1366 px'te ~55 px'e eziliyor, sayılar "12.5…" okunuyordu. Okunurluk
  // tabanları (minWidth) + öncelik: kap tabanları taşıyamazsa önce Trend /
  // P50 / P95, sonra Top callers / Avg / ayrışmış P95'ler düşer ("+N sütun").
  // Destination/Instance esneyen kimlik kolonu (artanı o alır).
  const depCols = useMemo<DataTableColumn<DepRow>[]>(() => [
    // 2026-12-19 (tasarım turu D3) — /databases span tablosunda System çipi ("postgresql" + simge) 110 px
    // tabanda kırpılıyordu ("postgresq"); genişlik DEP_SYSTEM_COL_W'de, /messaging (queue) aynı.
    { id: 'system', label: t('deps.col.system', lang), sortValue: r => r.system, naturalDir: NATURAL.system, ...DEP_SYSTEM_COL_W[receiverColumns ? 'receiver' : kind], priority: 1, stickyLeft: true },
    ...(hasClusterCol
      ? [{ id: 'cluster', label: 'Cluster', sortValue: (r: DepRow) => r.cluster ?? '', naturalDir: NATURAL.cluster, width: 120, minWidth: 100, priority: 3 } as DataTableColumn<DepRow>]
      : []),
    // db.name only makes sense for databases — Kafka/RabbitMQ/etc.
    // (kind === 'queue') have no db.name, so the column is db-only.
    // v0.8.368 (operator-requested): Database sits BEFORE Instance —
    // System | Database | Instance | Calls reads engine → logical DB
    // → physical host, matching how operators scan the page.
    ...(kind === 'db' && !receiverColumns
      ? [{ id: 'database', label: t('deps.col.database', lang), sortValue: (r: DepRow) => r.dbName ?? '', naturalDir: 'asc', width: 150, minWidth: 118, priority: 2 } as DataTableColumn<DepRow>]
      : []),
    // 2026-12-19 (Messaging tur 3, M5) — kuyrukta ad kolonu TÜRLÜ ('entity'): tablo türlüleşir, "Kolonlar ▾"
    // menüsü ve defaultHidden (P95) /messaging'de de çalışır. Açık minWidth türün tabanını ezer (180, eskisi
    // gibi); tür imzaya (columnLayoutSig) girmez → kayıtlı genişlikler korunur. db türlü zaten (problems).
    { id: 'name', label: t(kind === 'db' ? 'deps.col.instance' : 'deps.col.destination', lang), sortValue: r => nameOf(r), naturalDir: NATURAL.name, flex: true, minWidth: 172, priority: 1,
      ...(kind === 'queue' ? { type: 'entity' as const } : {}) },
    // 2026-12-18 (Databases tur 1, D8; Services hizası) — açık problemler ayrı
    // kolon (eski satır içi işaret Instance hücresinden buraya taşındı). ÖNEM
    // tonu + sayı (db yüzeyi öncelik değil önem gösterir, v0.10.1027 kararı).
    // Sıra: en ağır önem, eşitlikte çok problem; problemsiz satır null → hep
    // altta. `type` kolonu türlü yapar ("Kolonlar ▾" + defaultHidden); 2026-12-19'dan beri
    // /messaging de türlü (ad kolonu 'entity', M5).
    ...(kind === 'db'
      ? [{ id: 'problems', label: t('services.col.problems', lang), type: 'status', minChars: 14, width: 136, priority: 2, naturalDir: 'desc',
          sortValue: (r: DepRow) => dbProblemSortValue(r) } as DataTableColumn<DepRow>]
      : []),
    // 2026-12-19 (Messaging tur 4, M5) — /messaging'de de Problem kolonu, ama "Kolonlar ▾" menüsünde KAPALI başlar:
    // 1440 px'te (tablo 1180 px) bugün görünen kolonların tabanları yeri dolduruyor; varsayılan görünür olsaydı
    // System…Err % kümesinden biri "+N" arkasına düşerdi. Kuyruk öznesi gölgede olduğu için çoğu satır "—".
    // Taban 112: "12 problems" rozeti tarayıcıda ≈ 85 px + dolgu 24. Operatör açınca (öncelik 2, eşitlikte sağdaki
    // önce düşer) 1440 px'te Calls ve Err % "+N" arkasına geçer — ölçüldü; bu seçim operatörün.
    ...(kind === 'queue'
      ? [{ id: 'problems', label: t('services.col.problems', lang), type: 'status', width: 116, minWidth: 112, priority: 2, naturalDir: 'desc',
          defaultHidden: true, sortValue: (r: DepRow) => dbProblemSortValue(r) } as DataTableColumn<DepRow>]
      : []),
    // v0.10.1959 (operatör: lag olan topic'ler üstte) — yalnız lag verisi olan satır varsa; lag'siz satır -1 ile alta.
    // v0.10.1961 (Kafka UI düzeni, mockup onayı) — Topic · Partitions · Producers · Consumers · Produce/s ·
    // Consume/s · Lag. Span türevli Produce/min / Consume/min bu durumda önce düşer (öncelik 4).
    ...(hasKafkaCols
      ? [
          { id: 'partitions', label: 'Partitions', sortValue: (r: DepRow) => r.kafka?.partitions ?? -1, numeric: true, naturalDir: 'desc', width: 100, minWidth: 90, priority: 2 } as DataTableColumn<DepRow>,
          { id: 'producers', label: 'Producers', sortValue: (r: DepRow) => r.kafka?.producerCount ?? r.kafka?.producers.length ?? -1, naturalDir: 'desc', width: 190, minWidth: 130, priority: 2 } as DataTableColumn<DepRow>,
          { id: 'consumers', label: 'Consumers', sortValue: (r: DepRow) => r.kafka?.consumerCount ?? r.kafka?.consumers.length ?? -1, naturalDir: 'desc', width: 190, minWidth: 130, priority: 2 } as DataTableColumn<DepRow>,
          { id: 'kproduce', label: 'Produce/s', sortValue: (r: DepRow) => r.kafka?.produce ?? -1, numeric: true, naturalDir: 'desc', width: 104, minWidth: 90, priority: 1 } as DataTableColumn<DepRow>,
          // 2026-12-19 (Messaging tur 3, görünüm a) — 1440 px'te başlık "Consum…" kırpılıyordu: etiket 61 px +
          // dolgu 24 + sıralama oku ≈ 95 px > taban 90. Taban 98; artan 8 px Producers/Consumers'ın tabanüstü
          // payından gelir (137 → 133, taban 130): gizlenen kolon yok. Produce/s (55 px etiket) 90'da sığıyor.
          { id: 'kconsume', label: 'Consume/s', sortValue: (r: DepRow) => r.kafka?.consume ?? -1, numeric: true, naturalDir: 'desc', width: 104, minWidth: 98, priority: 1 } as DataTableColumn<DepRow>,
        ]
      : []),
    ...(hasLagCol
      ? [{ id: 'lag', label: 'Lag', sortValue: (r: DepRow) => r.lag ?? -1, numeric: true, naturalDir: 'desc', width: 96, minWidth: 80, priority: 1 } as DataTableColumn<DepRow>]
      : []),
    // 2026-12-18 (tur 2, madde 2) — receiver tablosunda RED / trend / çağıran
    // kolonları yok: o satırlar span taşımaz, hücreler hep 0 / '—' olurdu.
    ...(receiverColumns ? [] : [
      { id: 'spanCount', label: t('deps.col.calls', lang), sortValue: r => r.spanCount, numeric: true, naturalDir: NATURAL.spanCount, width: 96, minWidth: 72, priority: 2 },
      // v0.8.364 (Stage-2 M1) — messaging-only producer/consumer
      // split. Rates are precomputed by the page (it owns the window
      // length); zero-produce / zero-consume destinations sort to the
      // bottom naturally.
      ...(kind === 'queue'
        ? [
            { id: 'produce', label: 'Produce/min', sortValue: (r: DepRow) => r.producePerMin ?? 0, numeric: true, naturalDir: 'desc', width: 110, minWidth: 104, priority: hasKafkaCols ? 4 : 2 } as DataTableColumn<DepRow>,
            { id: 'consume', label: 'Consume/min', sortValue: (r: DepRow) => r.consumePerMin ?? 0, numeric: true, naturalDir: 'desc', width: 116, minWidth: 110, priority: hasKafkaCols ? 4 : 2 } as DataTableColumn<DepRow>,
            // v0.9.835 — v0.9.815'in "Denge" kolonu KALDIRILDI. Broker
            // metriği (consumer lag) OTel'e ingest edilmediği için
            // span-türevli denge yanıltıcı sayılar üretiyordu (canlıda
            // "boşalıyor %148"). Aşağıdaki P99 Δ sıralaması GECİKME
            // tabanlı, dengeden bağımsız — o duruyor.
            // v0.9.815 — P99 Δ. compare=prior açıkken önceki eşit pencereye
            // göre kötüleşme oranı; kapalıyken HER satır null döner, sortRows
            // hepsini kararlı bırakır ve sıra sunucudan gelen spanCount DESC
            // olarak kalır (brief'teki "prior yoksa spanCount DESC'e düş").
            { id: 'p99delta', label: 'P99 Δ', sortValue: (r: DepRow) => msgP99Delta(r.p99DurationMs, r.priorP99Ms), numeric: true, naturalDir: 'desc', width: 92, minWidth: 72, priority: 3 } as DataTableColumn<DepRow>,
            // v0.9.816 — GECİKME AYRIŞMASI. Aşağıdaki tek P95 kolonu
            // üretici + tüketici span'lerini TEK dağılımda topluyor:
            // publish (broker'a yazma, hızlı) ile process (iş mantığı,
            // yavaş) aynı sayıda eriyor ve "bu topic yavaş" deyip NEREDE
            // yavaş olduğunu söylemiyor. Bu ikisi soruyu bitiriyor.
            // sortValue null → ölçümsüz satırlar en alta (0 DEĞİL: 0 ms
            // "anında" diye okunurdu, v0.9.262 dersi).
            { id: 'producep95', label: 'Produce P95', sortValue: (r: DepRow) => r.produceP95Ms ?? null, numeric: true, naturalDir: 'desc', width: 110, minWidth: 104, priority: 3 } as DataTableColumn<DepRow>,
            { id: 'consumep95', label: 'Consume P95', sortValue: (r: DepRow) => r.consumeP95Ms ?? null, numeric: true, naturalDir: 'desc', width: 116, minWidth: 110, priority: 3 } as DataTableColumn<DepRow>,
          ]
        : []),
      { id: 'errorRate', label: t('deps.col.errorRate', lang), sortValue: r => r.errorRate, numeric: true, naturalDir: NATURAL.errorRate, width: 96, minWidth: 92, priority: 2 }, // "12.34%" rozeti + dolgu
      { id: 'avg', label: t('deps.col.avg', lang), sortValue: r => r.avgDurationMs, numeric: true, naturalDir: NATURAL.avg, width: 90, minWidth: 72, priority: 3 },
      // P50 + P95 alongside P99. v0.8.364 added P50 for queues only; v0.9.259
      // added P95 there; v0.9.262 opens both to the DB grid too, since
      // db_summary_5m carries the identical 3-wide TDigest state and
      // GetDatabases now projects indices 1 and 2 off the same merge — no extra
      // ClickHouse scan on either page. Order reads Avg → P50 → P95 → P99.
      { id: 'p50', label: 'P50', sortValue: (r: DepRow) => r.p50DurationMs ?? 0, numeric: true, naturalDir: 'desc', width: 84, minWidth: 72, priority: 4 },
      // 2026-12-18 (D8) — db'de varsayılan Avg · P50 · P99; P95 "Kolonlar ▾"da
      // kapalı başlar (seçilebilir, seçim kalıcı). 2026-12-19 (Messaging tur 3, M5) —
      // /messaging (queue) de aynı ev standardında. defaultHidden imzaya girmez.
      { id: 'p95', label: 'P95', sortValue: (r: DepRow) => r.p95DurationMs ?? 0, numeric: true, naturalDir: 'desc', width: 84, minWidth: 72, priority: 4,
        defaultHidden: true },
      { id: 'p99', label: 'P99', sortValue: r => r.p99DurationMs, numeric: true, naturalDir: NATURAL.p99, width: 90, minWidth: 72, priority: 2 },
      // #1 — non-sortable RED sparkline column. No sortValue so the
      // shared DataTable head renders it as a plain (un-clickable)
      // header. Body cell joins the row to its DBTrend via trendFor.
      //
      // v0.9.258 — DB-only. The trend data comes from
      // /api/databases/trends → db_summary_5m, whose MV is defined
      // `WHERE db_system != ''` (store.go:2513). A messaging span
      // carries messaging.system and leaves db_system empty, so a
      // queue row's join key (`kafka|orders-topic|`) can never exist
      // in that table. On /messaging this column rendered the muted
      // '—' 100% of the time while the page paid a LIMIT 200000 scan
      // for it on every range change.
      ...(trendsEnabled(kind)
        ? [{ id: 'trend', label: trendNote ? `${t('deps.col.trend', lang)} · ${trendNote}` : t('deps.col.trend', lang), width: 140, minWidth: 120, priority: 4 } as DataTableColumn<DepRow>]
        : []),
      { id: 'callers', label: t('deps.col.callers', lang), width: 240, minWidth: 128, priority: 3 },
    ] as DataTableColumn<DepRow>[]),
  ], [hasClusterCol, hasLagCol, hasKafkaCols, kind, lang, receiverColumns, trendNote]);

  // v0.10.2205 — kullanıcı kolon sırası (yalnız reorderable; kayıt yoksa tanım sırası).
  const orderKey = `deps-${kind}:col-order`;
  const [colOrder, setColOrder] = useState<string[] | null>(() => (reorderable ? parseStoredOrder(getRaw(orderKey)) : null));
  const colModel = useMemo(() => {
    if (!reorderable) return undefined;
    const ids = depCols.map(c => c.id);
    const order = colOrder ? reconcileColumnModel({ v: 1, order: colOrder, hidden: [], sig: '' }, ids.map(id => ({ id })), '').order : ids;
    return {
      value: { v: 1 as const, order, hidden: [], sig: `deps-${kind}` },
      onChange: (m: { order: string[] }) => {
        const next = m.order.join(',') === ids.join(',') ? null : [...m.order];
        setColOrder(next);
        try { if (next) setRaw(orderKey, JSON.stringify(next)); else removeRaw(orderKey); } catch { /* private mode */ }
      },
    };
  }, [reorderable, depCols, colOrder, kind, orderKey]);

  const dt = useDataTable<DepRow>({
    storageKey: storageKey ?? `deps-${kind}`,
    columnModel: colModel,
    reorderable,
    columns: depCols,
    rows: filtered,
    // v0.9.815 — /messaging varsayılanı "KÖTÜLEŞENLER ÖNCE" (Endpoints
    // v0.9.761 kararının messaging'e uygulanmışı): sayfayı açma sebebi
    // neredeyse hep "ne bozuldu", hacim bir tık uzakta.
    //
    // Fallback AYRI BİR KOD YOLU DEĞİL: p99delta'nın sortValue'su prior
    // yokken null döner, sortRows null'ları en alta koyar ve kendi
    // aralarında GELDİĞİ sırayı korur — yani sunucudan gelen spanCount
    // DESC. compare kapalıyken TÜM satırlar null olur ve tablo bugünkü
    // sırasında kalır.
    //
    // /databases DEĞİŞMEDİ: p99delta kolonu yalnız kind='queue' için
    // kuruluyor, DB tarafı spanCount varsayılanını koruyor.
    // v0.10.1959 — kuyrukta varsayılan lag (azalan); lag kolonu yoksa sıralama yok (sayfanın sırası).
    initialSort: kind === 'queue'
      ? { id: 'lag', dir: 'desc' }
      : { id: 'spanCount', dir: 'desc' },
    // v0.9.404 (desen paritesi) — j/k/Enter klavye gezinmesi: Enter satır
    // drawer'ını Endpoints'teki gibi açar/kapar. /databases + /messaging
    // bu tablo üzerinden aynı anda kazandı.
    onOpen: (row) => {
      if (rowHref) { navigate(rowHref(row)); return; } // v0.9.840; v0.10.1414 adres
      const rowKey = depRowKey(row);
      setOpen(openKey === rowKey ? null : row, openKey === rowKey ? null : rowKey);
    },
  });

  // v0.10.1974 — sayfalama: sıralama/süzgeç değişince başa dön; sayfa satırları ebeveyne bildirilir.
  const [page, setPage] = useState(0);
  const sortedKey = dt.sortedRows.length + '|' + systemFilter + '|' + search;
  useEffect(() => { setPage(0); }, [sortedKey]);
  const pageRows = useMemo(
    () => (pageSize ? dt.sortedRows.slice(page * pageSize, (page + 1) * pageSize) : dt.sortedRows),
    [dt.sortedRows, page, pageSize]);
  const pageKey = pageRows.map(depRowKey).join('\n');
  useEffect(() => { onPageRows?.(pageRows); }, [pageKey]); // eslint-disable-line react-hooks/exhaustive-deps -- yalnız sayfa kimliği değişince
  // v0.9.1256 — kimlik kolonu (System) sola sabit: /databases ve
  // /messaging geniş tabloda kaydırınca satır kimliği kayboluyordu
  // (operatör raporu). 24 = leading genişlet-oku hücresi; o da sabit.
  const leftOffs = stickyLeftOffsets(dt.visibleColumns, dt.colWidths, 120, 24);


  // Click-through DSL — pre-filters /explore by the chosen
  // system + instance. For DBs the key is db.system; for
  // messaging it's messaging.system + messaging.destination.name.
  const exploreHref = (r: DepRow) => {
    if (kind === 'db') {
      // v0.9.268 — this link was DEAD for any row the MV named from a rung
      // below peer_service, and it is the unfixed sibling of the messaging
      // bug repaired in v0.9.256, in this very function. It hard-coded
      // `peer.service = <instance>` while db_summary_5m resolves instance
      // through a SIX-way coalesce. Measured on live data: the clickhouse
      // row had 2201 spans in a 30-minute window and the link matched 0.
      // It also carried no window, so the destination fell back to its own
      // default range. Both fixed by the shared helper.
      return dbTracesHref({
        window: range,
        system: r.system,
        instance: r.instance ?? '',
        dbName: r.dbName,
      });
    }
    // v0.9.256 (operatör: "messaging kısmında tracelere erişemiyorum") —
    // bu link ÖLÜYDÜ. Yalnız `messaging.destination.name` filtreliyordu; MV
    // ise üç kademeli coalesce ile üretiyor ve canlı veride o alan SIFIR
    // satır (eski `messaging.destination` 1280). Üstüne `range=` de
    // taşımıyordu, yani hedef kendi 30dk varsayılanına düşüyordu. Artık
    // paylaşılan helper: üç adın hepsini OR'luyor + pencereyi taşıyor +
    // /traces'e gidiyor (opak /explore DSL'i yerine, orada operatör
    // filtreleri çip olarak GÖRÜP düzenleyebiliyor).
    //
    // v0.10.586 (operatör: "topic'e basınca doğrudan bu sayfaya gelebilir,
    // traces yerine") — topic ADI artık /messaging/topic detay sayfasına
    // gider; Traces pivotu detay sayfasında ve çekmecede duruyor. Satır
    // tıklaması değişmedi: çekmece açar (v0.10.575 kararı).
    return messagingTopicHref({
      system: r.system,
      cluster: r.cluster ?? '(default)',
      destination: r.destination ?? '',
      range,
    });
  };

  // #1 + #6 — fetch per-row RED trends on range change. Kept
  // unconditional (above every return) so the
  // hook order is stable. Stores two keys per trend in the Map:
  // the precise (system|instance|dbName) and a looser
  // (system|instance) fallback — db.name on the trend ('' /
  // 'default') doesn't always line up with the row's dbName, so
  // trendFor tries exact first then falls back to (system,
  // instance). cluster is empty for DB rows so it isn't part of
  // the join.
  // v0.10.576 — React Query. Eski hâli çıplak useEffect + `live` bayrağıydı:
  // bayrak yalnız SONUCU yok sayıyordu, istek sunucuda sonuna kadar koşuyordu.
  // Artık aralık/kind değişimi eskisini GERÇEKTEN iptal ediyor (signal).
  //
  // Hook koşulsuz kalır (hook sırası sabit); kapı `enabled`.
  // v0.10.954 — T12 tabloyu satırsız da bağlıyor (yükleniyor / hata / boş
  // artık tablonun İÇİNDE). Satır yokken trend taraması (msgTrends /
  // dbTrends) birleşecek satır bulamaz: ödenen ama okunmayan CH taraması.
  // Kapı satıra bağlı → HEAD'in zamanlaması (önce özet, sonra trend) geri gelir.
  const trendsOn = trendsEnabled(kind);
  const trendsWindow = useMemo(() => timeRangeToNs(range), [range]);
  const trendsQ = useDepTrends({
    kind, fromNs: trendsWindow.from, toNs: trendsWindow.to,
    enabled: trendsOn && rows.length > 0,
  });

  // Üç durum + join anahtarları SAF fonksiyonda (lib/depsTable.ts) ve testte
  // pinli: bileşenin içinde kalsalardı hiçbir kapı görmezdi.
  const trends = useMemo(
    () => resolveTrends({ enabled: trendsOn, pending: trendsQ.isPending, list: trendsQ.data?.list, kind }),
    [trendsOn, trendsQ.isPending, trendsQ.data, kind]);
  // 2026-12-18 (tur 2, madde 6) — trend okuması satır tavanına dayandı: trendi
  // olmayan satır "bu pencerede trend yok" değil "tavan" der.
  const trendsCapped = trendsQ.data?.capped === true;


  // trendFor — join one overview row to its DBTrend. Match on
  // (system, instance, dbName) exactly; fall back to
  // (system, instance) when dbName doesn't line up (trend's
  // db.name may be '' / 'default' while the row carries a real
  // one, or vice-versa). nameOf(r) is the instance/destination.
  const trendFor = (r: DepRow): DBTrend | undefined => {
    if (!trends) return undefined;
    if (kind === 'queue') {
      // v0.9.434 — messaging kimliği (system, cluster, destination).
      return trends.get(`${r.system}|${r.cluster ?? ''}|${r.destination ?? ''}`);
    }
    const inst = nameOf(r);
    const db = r.dbName ?? '';
    return trends.get(`${r.system}|${inst}|${db}`)
        ?? trends.get(`${r.system}|${inst}`);
  };

  // v0.10.954 — tablo standardı T12: `rows.length === 0` erken dönüşü
  // (Empty) kalktı; durum tablonun İÇİNDE, başlık durur. Satırlar varken
  // boşalma yalnız System / arama süzgecinden olabilir → eşleşme yok (tek
  // "temizle" eylemi yok: iki ayrı denetim, ikisi de üstte görünür).
  const tableState: Omit<DataTableStateProps<DepRow>, 'dt' | 'leading' | 'trailing'> =
    // 2026-12-18 (tur 2) — şeritsiz kipte süzgeçler sayfada: "temizle" eylemi
    // sayfanınki (state.onClearFilters). /messaging (şeritli) eskisi gibi.
    rows.length > 0 ? { kind: 'no-match', ...(hideFilterStrip && state?.onClearFilters ? { onClearFilters: state.onClearFilters } : {}) }
    : state ?? {
      kind: 'empty',
      message: t(kind === 'db' ? 'deps.empty.db' : 'deps.empty.queue', lang),
    };

  return (
    <>
      {/* Süzgeç şeridi eski koşulunda: satır yokken "All (0)" / "0 of 0" basmaz. */}
      {/* 2026-12-18 (tur 2, madde 3) — şeritsiz kipte yalnız "Kolonlar ▾" kalır. */}
      {/* 2026-12-19 (D2) — başlık (head) + sayfanın denetimleri (extraControls) aynı satırda. */}
      {hideFilterStrip && (head != null || extraControls != null || (rows.length > 0 && dt.typed)) && (
        <div className="dep-cols-row">
          {head}
          {extraControls}
          {rows.length > 0 && dt.typed && (
            <ColumnsMenu source={dt}>
              {n => (
                <ShButton variant="secondary" size="xs" aria-haspopup="menu">
                  {n > 0 ? tf('columnsMenu.triggerHidden', lang, { n }) : t('columnsMenu.trigger', lang)} ▾
                </ShButton>
              )}
            </ColumnsMenu>
          )}
        </div>
      )}
      {rows.length > 0 && !hideFilterStrip && (
        <div className="controls" style={{ marginBottom: 12, flexWrap: 'wrap' }}>
          <span style={{ color: 'var(--text2)', fontSize: 12 }}>{t('deps.strip.system', lang)}</span>
          <select aria-label={t('deps.strip.system', lang)} value={systemFilter} onChange={e => setSystemFilter(e.target.value)}
                  style={{ fontSize: 12 }}>
            <option value="">{tf('deps.strip.all', lang, { n: rows.length })}</option>
            {systems.map(s => <option key={s} value={s}>{s}</option>)}
          </select>
          <input value={search} onChange={e => setSearch(e.target.value)}
                 placeholder={t(kind === 'db' ? 'deps.strip.searchDb' : 'deps.strip.searchQueue', lang)}
                 style={{ width: 280 }} />
          {extraControls}
          <span style={{ color: 'var(--text3)', fontSize: 11, marginLeft: 'auto' }}>
            {tf('deps.strip.count', lang, { n: dt.sortedRows.length, total: rows.length })}
          </span>
          {/* 2026-12-18 (D8) — yalnız türlü tabloda; 2026-12-19 (M5) /messaging de türlü. */}
          {dt.typed && (
            <ColumnsMenu source={dt}>
              {n => (
                <ShButton variant="secondary" size="xs" aria-haspopup="menu">
                  {n > 0 ? tf('columnsMenu.triggerHidden', lang, { n }) : t('columnsMenu.trigger', lang)} ▾
                </ShButton>
              )}
            </ColumnsMenu>
          )}
        </div>
      )}

      {/* v0.10.943 (tablo standardı dilim 3) — sayı hücreleri `num` (arayüz
          fontu, S2); ikincil hücreler 11px yerine renkle (S3). */}
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} leading={[24]} />
          <DataTableHead dt={dt} stickyLeftBase={24} renderLabel={renderHeadLabel} leading={<th className="sticky-left" style={{ width: 24, left: 0 }} aria-label={t('deps.expand', lang)}></th>} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} leading={[24]} {...tableState} /> : pageRows.map((r, i) => {
              // v0.10.929 (K5) — %0 hata sağlıklı: nötr rozet.
              const errCls = depErrTone(r.errorRate, kind);
              // Key includes cluster so two rows with the same
              // (system, destination) but different physical
              // Kafka clusters don't collide in expansion state.
              // v0.9.821 — db.name da kimliğe girdi (depRowKey): eskiden
              // bir host'taki N veritabanı AYNI anahtarı üretiyordu, yani
              // bir satıra tıklamak hepsinin çekmecesini birden açıyordu
              // (canlı: oracle/oracle üzerinde 6, postgres üzerinde 9).
              const rowKey = depRowKey(r);
              // v0.9.840 — navigate mode never has an open row: there is
              // no inline drawer to be open.
              const href = rowHref ? rowHref(r) : null;
              const isOpen = !href && openKey === rowKey;
              return (
                <Fragment key={`${rowKey}|${i}`}>
                  {/* scale-audit v0.8.203 — skip off-screen rows (cv-row); at a
                      bank with many DB schemas this list reaches 1000s. */}
                  {/* v0.10.1414 — gezinme kipinde satır gerçek link (rowClickHandlers +
                      ilk hücrede <Link>); çekmece kipi (/messaging) rowActivation'da. */}
                  <tr {...(href
                        ? rowClickHandlers(href, () => navigate(href))
                        : rowActivation(() => setOpen(isOpen ? null : r, isOpen ? null : rowKey)))}
                      className="cv-row"
                      style={isOpen ? { background: 'var(--bg2)' } : undefined}>
                    {/* v0.10.943 — genişlik 24 colgroup'ta (leading); ortalama ve sabit ofset satır içi kalır. */}
                    <td className="sticky-left cell-faint" style={{ textAlign: 'center', left: 0 }}>
                      {href
                        ? <Link to={href} onClick={stopRowClick} className="cell-link cell-link--block"
                            title={t('deps.openDetail', lang)} aria-label={tf('deps.openDetailAria', lang, { name: nameOf(r) || r.system })}>›</Link>
                        : isOpen ? '▾' : '▸'}
                    </td>
                    {/* v0.10.2205 — hücreler başlıkla aynı kullanıcı sırasında (dt.visibleColumns; kolon yer değiştirme). */}
                    {dt.visibleColumns.map(col => <Fragment key={col.id}>{(() => {
                      switch (col.id) {
                        case 'system': return (
                    <td className="sticky-left" style={{ left: leftOffs['system'] }}>
                      <SystemBadge system={r.system} kind={kind} />
                      {r.source === 'receiver' && (
                        <span title={t('deps.viaReceiverTip', lang)}
                              style={{
                                marginLeft: 6, fontSize: 9, padding: '1px 6px',
                                borderRadius: 3, fontWeight: 600,
                                background: 'color-mix(in srgb, var(--accent) 15%, transparent)',
                                color: 'var(--accent2)',
                                fontFamily: 'var(--font-mono)',
                                textTransform: 'uppercase', letterSpacing: '.5px',
                                verticalAlign: 'middle',
                              }}>{t('deps.viaReceiver', lang)}</span>
                      )}
                    </td>
                        );
                        case 'cluster': return (
                      <td className="mono cell-muted">
                        {r.cluster === '(default)' ? (
                          <span style={{ color: 'var(--text3)' }}>—</span>
                        ) : (
                          r.cluster
                        )}
                      </td>
                        );
                        case 'database': return (
                      <td>
                        {r.dbName && r.dbName !== 'default' ? (
                          <span title={`db.name = ${r.dbName}`}
                            style={{
                              // v0.10.714 (operatör) — 10 → 13, System rozetiyle aynı ölçek.
                              fontSize: 13,
                              padding: '2px 8px', borderRadius: 3,
                              background: 'var(--bg3)',
                              border: '1px solid var(--border)',
                              color: 'var(--text2)',
                              fontFamily: 'var(--font-mono)',
                              verticalAlign: 'middle',
                            }}>
                            ⛁ {r.dbName}
                          </span>
                        ) : (
                          <span style={{ color: 'var(--text3)' }}>—</span>
                        )}
                      </td>
                        );
                        case 'name': return (
                    <td onClick={e => e.stopPropagation()}>
                      {/* v0.10.1027 açık problem işareti 2026-12-18'de (D8) kendi
                          `problems` kolonuna taşındı — aynı bileşen, aynı bağlantı. */}
                      {/* v0.10.2205 (operatör) — gezinme kipinde (db) ad satır tıkıyla AYNI
                          detay SAYFASINI açar; Traces pivotu detay sayfasında. */}
                      <Link to={kind === 'db' && href ? href : exploreHref(r)} className="mono"
                            style={{ fontWeight: 500 }} onClick={kind === 'db' && href ? stopRowClick : undefined}
                            title={kind === 'db' && href ? t('deps.openDbDetail', lang) : r.instance === 'unknown'
                              ? tf('deps.unknownLabelTip', lang, { src: r.dbName && r.dbName !== 'default' ? 'db.name' : 'fallback' })
                              : kind === 'queue'
                                ? t('deps.openTopicDetail', lang)
                                : t('deps.openExplore', lang)}>
                        {nameOf(r) || <span style={{ color: 'var(--text3)' }}>{t('deps.anonymous', lang)}</span>}
                      </Link>
                      {/* v0.9.257 — the destination label WAS the only
                          trace pivot on the row, and a bare monospace
                          name does not read as an action; the tooltip
                          still said "Explore" after v0.9.256 moved the
                          target to /traces. The glyph makes the
                          affordance visible without adding a column. */}
                      {kind === 'queue' && (
                        <span aria-hidden style={{ marginLeft: 4, fontSize: 10, color: 'var(--text3)' }}>↗</span>
                      )}
                      {/* v0.5.349 — surface a small chip when the
                          label is a fallback so the operator
                          knows the peer.service attribute is
                          missing on the source spans (actionable:
                          tell the SDK team to set it). Hidden
                          for fresh rows that carry a real
                          instance identifier. */}
                      {r.instance === 'unknown' && (
                        <span title={t('deps.fallbackTip', lang)}
                          style={{
                            marginLeft: 6, fontSize: 9,
                            padding: '1px 5px', borderRadius: 3,
                            background: 'var(--bg3)',
                            border: '1px solid var(--border)',
                            color: 'var(--text3)',
                            verticalAlign: 'middle',
                            fontWeight: 700,
                          }}>
                          {t('deps.fallback', lang)}
                        </span>
                      )}
                    </td>
                        );
                        case 'problems': return (
                      <td onClick={e => e.stopPropagation()}>
                        {(r.openProblems ?? 0) > 0
                          ? <OpenProblemsMark row={r} href={r.problemHref ?? rowHref?.(r)} extraTip={r.problemTip} />
                          : <span style={{ color: 'var(--text3)' }}>—</span>}
                      </td>
                        );
                        case 'partitions': return kafkaCell('partitions', r.kafka, lang, r.kafkaShared);
                        case 'producers': return kafkaCell('producers', r.kafka, lang, r.kafkaShared);
                        case 'consumers': return kafkaCell('consumers', r.kafka, lang, r.kafkaShared);
                        case 'kproduce': return kafkaCell('kproduce', r.kafka, lang, r.kafkaShared);
                        case 'kconsume': return kafkaCell('kconsume', r.kafka, lang, r.kafkaShared);
                        case 'lag': return (
                      <td className={`num ${lagTone(r.lag)}`} title={r.lag != null ? sharedTip(t('deps.lagTip', lang), !!r.kafkaShared, 'max', lang) : t('deps.noLag', lang)}>
                        {lagBody(r)}
                      </td>
                        );
                        case 'spanCount': return (
                    <td className="num">
                      {fmtNum(r.spanCount)}
                      {/* v0.10.1025 (R2) — burada zeroPrior gerekmez: eşleşen satırın
                          prior çağrısı ≥ 1 (prior GROUP BY yalnız span'i olan grubu
                          döndürür, sunucu ölçeklemesi tabanı 1), eşleşmeyende alan
                          yok (omitempty). Gecikme hücreleri de omitempty → undefined. */}
                      {compare && <TrendDelta cur={r.spanCount} prior={r.priorSpanCount} kind="neutral" />}
                    </td>
                        );
                        case 'produce': return <KindRateCell perMin={r.producePerMin} count={r.produceCount} errors={r.produceErrors} priorPerMin={r.priorProducePerMin} compare={compare} what="produce" />;
                        case 'consume': return <KindRateCell perMin={r.consumePerMin} count={r.consumeCount} errors={r.consumeErrors} priorPerMin={r.priorConsumePerMin} compare={compare} what="consume" />;
                        case 'p99delta': return <P99DeltaCell cur={r.p99DurationMs} prior={r.priorP99Ms} compare={compare} />;
                        case 'producep95': return <KindP95Cell v={r.produceP95Ms} what="produce (publish)" />;
                        case 'consumep95': return <KindP95Cell v={r.consumeP95Ms} what="consume (process)" />;
                        case 'errorRate': return (
                    <td className="num">
                      <span className={`badge b-${errCls}`}>{percent(r.errorRate, lang, { from: 'pct' })}</span>
                      {/* v0.10.1025 (inceleme R2) — zeroPrior="was-zero". Sayfalar
                          (Databases toRow, Messaging rows) EŞLEŞEN satırın omitempty
                          priorErrorCount'unu 0'a onarıyor; yani burada prior 0 =
                          "satır önceki pencerede VARDI, hatası yoktu". Varsayılan
                          kip ise "listede yeni" basıyordu ve ipucu satırın önceki
                          listede OLMADIĞINI söylüyordu — 0 → N hata regresyonu
                          mavi bir "yeni" rozetiyle görünüyordu. Eşleşmeyen satırda
                          prior undefined → rozet hiç yok; "listede yeni" bu tabloda
                          hiçbir satır için doğru değil. */}
                      {compare && <TrendDelta cur={r.errorCount} prior={r.priorErrorCount} kind="lowerBetter" zeroPrior="was-zero" />}
                    </td>
                        );
                        case 'avg': return (
                    <LatencyCell v={r.avgDurationMs} row={r}
                      delta={compare && <TrendDelta cur={r.avgDurationMs} prior={r.priorAvgMs} kind="lowerBetter" />} />
                        );
                        case 'p50': return (
                    <LatencyCell v={r.p50DurationMs} row={r}
                      delta={compare && r.p50DurationMs !== undefined
                        && <TrendDelta cur={r.p50DurationMs} prior={r.priorP50Ms} kind="lowerBetter" />} />
                        );
                        case 'p95': return (
                    <LatencyCell v={r.p95DurationMs} row={r} />
                        );
                        case 'p99': return (
                    <LatencyCell v={r.p99DurationMs} row={r}
                      delta={compare && <TrendDelta cur={r.p99DurationMs} prior={r.priorP99Ms} kind="lowerBetter" />} />
                        );
                        case 'trend': return (
                      <td onClick={e => e.stopPropagation()}>
                        {/* v0.9.821 — RECEIVER SATIRI TREND ÖDÜNÇ ALMAZ.
                            trendFor'un gevşek anahtarı (system|instance)
                            aynı (system, instance) için SPAN türevli bir
                            trendi de yakalıyordu: receiver satırı — ki
                            tanımı gereği uygulama trafiği YOK — komşusunun
                            sparkline'ını, p99'unu ve hata rozetini kendi
                            satırında gösteriyordu. LatencyCell'in
                            v0.9.262'de öğrendiği dersin aynısı: bir ölçüm
                            yokluğu, başkasının ölçümüyle doldurulmaz. */}
                        {r.source === 'receiver'
                          ? <span style={{ color: 'var(--text3)', fontSize: 11 }}
                              title={t('deps.receiverNoTrend', lang)}>—</span>
                          : <TrendCell kind={kind} trend={trendFor(r)} loading={trends === undefined} capped={trendsCapped} />}
                      </td>
                        );
                        case 'callers': return (
                    <td className="cell-muted" onClick={e => e.stopPropagation()}>
                      {r.callers.length === 0
                        ? <span style={{ color: 'var(--text3)' }}>—</span>
                        : r.callers.slice(0, 3).map((c, idx) => (
                            <span key={c}>
                              <EntityLink to={{ kind: 'service', name: c, opts: { range } }} className="mono">{c}</EntityLink>
                              {idx < Math.min(2, r.callers.length - 1) && <span style={{ color: 'var(--text3)' }}>, </span>}
                            </span>
                          ))}
                      {r.callers.length > 3 && (
                        <span style={{ color: 'var(--text3)' }}> +{r.callers.length - 3}</span>
                      )}
                    </td>
                        );
                        default: return <td />;
                      }
                    })()}</Fragment>)}
                  </tr>
                  {isOpen && (
                    <tr>
                      {/* v0.9.258 — derived from the column list instead of
                          hand-counted. The old arithmetic (base 9 + cluster
                          + Database + produce/consume/p50) was already one
                          too high — db without cluster gave 10 for 9 real
                          columns — which browsers silently clamp, so it
                          never showed. Making the Trend column conditional
                          would have skewed it again; depCols is the single
                          source the header and colgroup already use.
                          v0.10.943 — `row-detail` DEĞİL: zemin bg1 (sınıf bg2
                          çizer; çekmecenin bg2 karoları o zeminde kaybolurdu). */}
                      <td colSpan={depCols.length} style={{
                        background: 'var(--bg1)', padding: '12px 16px',
                        borderTop: '1px solid var(--divider)',
                      }}>
                        {/* v0.8.364 — explicit ✕ affordance (pairs with
                            the page-level Esc handler on /messaging;
                            row re-click still toggles too). */}
                        <div style={{ display: 'flex', justifyContent: 'flex-end', marginBottom: 2 }}>
                          <Button variant="ghost" size="sm" aria-label={t('deps.closeDetail', lang)}
                            title={t('deps.closeDetailTip', lang)}
                            onClick={() => setOpen(null, null)}>✕</Button>
                        </div>
                        {/* v0.9.821 — KİMLİK, ETİKET DEĞİL. nameOf(r)
                            instance 'unknown' iken db.name'i ETİKET olarak
                            basıyor; çekmeceye onu vermek instance=<db.name>
                            sormak demekti ve MV'de instance='unknown' olduğu
                            için hiçbir şey eşleşmiyordu — sessizce boş bir
                            çekmece. dbName ise satır kimliğinin ÜÇÜNCÜ
                            alanı: olmadan bir host'taki her veritabanı aynı
                            çekmeceyi açıyor ve host TOPLAMINI gösteriyordu. */}
                        <DetailDrawer
                          system={r.system}
                          cluster={r.cluster ?? '(default)'}
                          name={nameOf(r)}
                          instance={kind === 'db' ? (r.instance ?? '') : undefined}
                          dbName={kind === 'db' ? r.dbName : undefined}
                          kind={kind}
                          source={r.source ?? 'spans'}
                          range={range} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
      </div>
      {pageSize && dt.sortedRows.length > pageSize && (
        <Pager mode="offset" count="exact" total={dt.sortedRows.length}
          page={page} pageSize={pageSize} onPage={setPage} />
      )}
    </>
  );
}

// fmtPerMin — Produce/min · Consume/min cells (v0.8.364). Sub-10
// rates keep one decimal so a trickle topic doesn't read "0";
// larger rates round to locale ints (the endpoints fmtRate shape).
// '—' when the backend predates the split (rolling deploy).
function fmtPerMin(v?: number): string {
  if (v === undefined || v === null) return '—';
  return v < 10 ? fmtFixed(v, 1) : fmtNum(Math.round(v));
}

// KindRateCell — one Produce/min or Consume/min cell (v0.8.364,
// Stage-2 M1). Renders the rate, a per-kind error % badge when that
// side errored (percentage, not raw count: scale-free and it reads
// on the same axis as the row's Err % column — the raw counts live
// in the tooltip), and the compare=prior delta badge.
function KindRateCell({ perMin, count, errors, priorPerMin, compare, what }: {
  perMin?: number;
  count?: number;
  errors?: number;
  priorPerMin?: number;
  compare?: boolean;
  what: 'produce' | 'consume';
}) {
  const errPct = count && count > 0 && errors ? (errors / count) * 100 : 0;
  const errTone = errPct > 5 ? 'err' : errPct > 0 ? 'warn' : null;
  return (
    <td className="num">
      {fmtPerMin(perMin)}
      {errTone && (
        <span className={`badge b-${errTone}`} style={{ marginLeft: 4, fontSize: 9 }}
          title={`${fmtNum(errors ?? 0)} of ${fmtNum(count ?? 0)} ${what} spans errored`}>
          {fmtPct(errPct, 1)}
        </span>
      )}
      {/* v0.10.1025 (R2) — Messaging.tsx eşleşen satırın prior üretim/tüketim
          sayısını 0'a onarıyor: prior 0 = "önceki pencerede bu yönde trafik
          yoktu", "listede yeni" değil. */}
      {compare && <TrendDelta cur={perMin ?? 0} prior={priorPerMin} kind="neutral" zeroPrior="was-zero" />}
    </td>
  );
}

// KindP95Cell — kind'a ayrışmış p95 hücresi (v0.9.816).
//
// undefined → '—', ASLA "0.0ms". İki ayrı yokluk aynı işarete iner
// (bu pencerede o kind'da span yok / payload eski bir backend'den) ve
// ikisi de "anında tamamlandı" demek değil — LatencyCell'in v0.9.262'de
// öğrendiği ders, yeni kolonlarda tekrarlanmasın.
function KindP95Cell({ v, what }: { v?: number; what: string }) {
  const lang = useLang();
  if (v === undefined || v === null || !(v > 0)) {
    return (
      <td className="num">
        <span style={{ color: 'var(--text3)' }}
          title={tf('deps.p95None', lang, { what })}>—</span>
      </td>
    );
  }
  return (
    <td className="num"
      title={tf('deps.p95Tip', lang, { what })}>
      {fmtMs(v)}
    </td>
  );
}

// P99DeltaCell — önceki eşit pencereye göre p99 kötüleşmesi.
// compare kapalıyken prior HİÇ gelmez, o yüzden hücre '—' der ve
// "değişmedi" demez: ölçülmeyen ile değişmeyen aynı şey değil.
function P99DeltaCell({ cur, prior, compare }: {
  cur: number; prior?: number; compare?: boolean;
}) {
  const lang = useLang();
  const d = msgP99Delta(cur, prior);
  if (d === null) {
    return (
      <td className="num">
        <span style={{ color: 'var(--text3)' }}
          title={t(compare ? 'deps.p99d.noPrior' : 'deps.p99d.off', lang)}>—</span>
      </td>
    );
  }
  const pct = d * 100;
  // v0.10.929 (K5) — iyileşme nötr --text2 (Sparkline emsali); kötüleşme renkli kalır.
  return (
    <td className={`num ${pct >= 20 ? 'cell-err' : pct >= 5 ? 'cell-warn' : 'cell-muted'}`}
      title={tf('deps.p99d.tip', lang, { cur: fmtMs(cur), prior: fmtMs(prior ?? 0) })}>
      {pct > 0 ? '+' : ''}{fmtPct(pct, Math.abs(pct) < 10 ? 1 : 0)}
    </td>
  );
}

// LatencyCell — one right-aligned (`num`) duration cell, with the honest
// no-data case built in (v0.9.262).
//
// Two distinct absences collapse to the same '—':
//   · source === 'receiver' — the row came from discoverReceiverInstances,
//     which reads metric_points and has no duration data at all. The Go
//     fields are plain float64, so they marshal as 0 and the cell used to
//     print "0.0ms": a database with zero application traffic rendering as
//     the fastest row on the page, directly contradicting its own badge.
//   · undefined — a warm cached payload from a backend that predates the
//     field (rolling deploy).
//
// Both mean "no measurement", and neither is 0 ms.
function LatencyCell({ v, row, delta }: {
  v?: number;
  row: DepRow;
  delta?: React.ReactNode;
}) {
  const lang = useLang();
  const present = latencyPresent(row.source, v);
  return (
    <td className="num">
      {present
        ? <>{duration(v, lang)}</>
        : <span style={{ color: 'var(--text3)' }}
                title={t(row.source === 'receiver' ? 'deps.latency.receiver' : 'deps.latency.missing', lang)}>—</span>}
      {present && delta}
    </td>
  );
}

// depErrTone — hata oranı rozetinin tonu. Veritabanında sarı %1'in üstünde
// başlar (lib/health ile aynı): bir iki hata her satırı sarı yapıyordu.
// Mesajlaşmada her hata sarı kalır.
export function depErrTone(pct: number, kind: 'db' | 'queue'): 'err' | 'warn' | 'gray' {
  return pct > 5 ? 'err' : pct > (kind === 'db' ? 1 : 0) ? 'warn' : 'gray';
}

// TrendCell renders the #1 RED sparkline + #6 latest-bucket
// health chips for one overview row. Plots the call-rate (rps)
// series; the sparkline tints red when the trend's CURRENT error
// rate is high (>5) / amber (>1) reusing the badge tone vars.
// Under the sparkline, compact p99 + err chips surface the
// latest-bucket gauge (curP99Ms tinted by threshold; the err
// chip only shows when curErrorRate > 0). A missing trend (no
// join / failed / still loading) renders a muted '—'.
function TrendCell({ kind, trend, loading, capped = false }: {
  kind: 'db' | 'queue';
  trend: DBTrend | undefined;
  loading: boolean;
  /** 2026-12-18 (tur 2) — trend okuması tavana dayandı. */
  capped?: boolean;
}) {
  const lang = useLang();
  if (!trend) {
    return (
      <span data-trend-missing={loading ? 'loading' : capped ? 'capped' : 'none'}
        title={t(loading ? 'deps.trend.loading' : capped ? 'deps.trend.capped' : 'deps.trend.none', lang)}
        style={{ color: 'var(--text3)', fontSize: 11 }}>—</span>
    );
  }
  const rps = trend.points.map(p => p.rps);
  // Health tone from the latest-bucket gauge — drives both the
  // sparkline colour and the err chip.
  // v0.10.929 (K5) — satırın Err% hücresiyle (errCls) BİREBİR aynı eşik:
  // ikisi de depErrTone okur, ayrışamaz.
  // Sağlıklı (%0) dal nötr — yeşil değil.
  const errTone = depErrTone(trend.curErrorRate, kind);
  const sparkColor =
    errTone === 'err' ? 'var(--err)'
    : errTone === 'warn' ? 'var(--warn)'
    : undefined; // undefined → Sparkline's default --accent2
  // 2026-12-18 (Databases tur 2, madde 1) — p99 çipi NÖTR. Eskiden mutlak
  // eşikle boyanıyordu (>500 ms kırmızı, >200 ms sarı): doğal olarak 200 ms
  // üstünde çalışan bir veritabanı taban çizgisinden bağımsız olarak hep
  // "uyarı" görünüyordu. Tablo kuralı: renk yalnız sapan değerde — burada
  // sapmayı ölçen bir taban yok. Renk hata çipinde ve Err % rozetinde kalır.
  const p99Tone = 'gray' as const;
  // v0.9.820 — rozetler artık son TAM kovadan (backend
  // applyDBTrendCurrent). Tooltip'ler bunu SÖYLÜYOR, çünkü "şu an" ile
  // "son kapanmış 5 dakika" arasındaki fark bir olay sırasında kritik:
  // rozet eskiden dolmakta olan kovayı okuyordu ve her sayfa
  // yenilemesinde "trafik durdu / gecikme düzeldi" diye parlıyordu.
  //
  // curFromPartial: pencerede TEK bir tam kova bile yoktu (çok dar
  // aralık) — o zaman rozet dolmakta olandan okunuyor ve bunu ilan
  // ediyor. Yanlış bir sayıyı sessizce basmaktansa "henüz oturmadı".
  // v0.10.2450 — messaging trendi kısa pencerede 1 dk kovadan gelir
  // (backend bucketSec). 2026-12-18 (tur 2 inceleme) — /databases liste
  // trendi uzun pencerede 3 sa / 12 sa adımla çizer ama çipler son TAM 5 dk
  // kovadan okunur: backend curBucketSec=300 yollar, not onu söyler.
  const bucketNote = tf(trend.curFromPartial ? 'deps.bucket.partial' : 'deps.bucket.full', lang,
    { min: Math.round((trend.curBucketSec ?? trend.bucketSec ?? 300) / 60) });
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
      <Sparkline
        values={rps}
        width={120}
        height={20}
        color={sparkColor}
        unit="/s"
        title={tf('deps.spark', lang, { rps: fmtFixed(trend.curRps, 1), note: bucketNote })} />
      <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
        <span className={`badge b-${p99Tone}`} style={{ fontSize: 9 }}
          title={`p99 · ${bucketNote}`}>
          {duration(trend.curP99Ms, lang)}
        </span>
        {trend.curErrorRate > 0 && (
          <span className={`badge b-${errTone}`} style={{ fontSize: 9 }}
            title={tf('deps.errRate', lang, { note: bucketNote })}>
            {percent(trend.curErrorRate, lang, { from: 'pct' })}
          </span>
        )}
      </div>
    </div>
  );
}

// dbProblemSortValue — 2026-12-18 (D8): Problems kolonunun sıra anahtarı.
// En ağır önem önce (critical > warning > info), eşitlikte çok problem önce;
// problemsiz satır null → sortRows onu iki yönde de en alta koyar.
const SEVERITY_RANK: Record<NonNullable<DepRow['topSeverity']>, number> = { critical: 3, warning: 2, info: 1 };
export function dbProblemSortValue(r: DepRow): number | null {
  const n = r.openProblems ?? 0;
  if (n <= 0) return null;
  return (r.topSeverity ? SEVERITY_RANK[r.topSeverity] : 0) * 1e6 + n;
}

// OpenProblemsMark — v0.10.1027: db satırının ad hücresinde "2 problem"
// işareti, en ağır öneme göre tonlu (critical err, warning warn, gerisi nötr).
// İpucu pencere vaadi VERMEZ: işaret "şimdi"yi sayar, detay kartı ise seçili
// pencereyi listeler. aria-label görünen metinle BAŞLAR (WCAG label-in-name).
// Bağlantı satırın kendi tıkını tetiklemesin diye yayılımı keser — hücre de
// keser, ama işaret kendi başına doğru davranmalı (testi hücresiz çizer).
export function OpenProblemsMark({ row, href, extraTip }: { row: DepRow; href?: string; extraTip?: string }) {
  const lang = useLang();
  const open = row.openProblems ?? 0;
  const text = tf('deps.prob.count', lang, { n: open });
  // extraTip (queue, M5) tık hedefini kendisi söyler; yoksa db cümlesi ("veritabanı detayı açılır").
  const tip = tf('deps.prob.tip', lang, { n: open })
    + (extraTip ?? (href ? t('deps.prob.click', lang) : ''));
  const badge = <span className={dbSeverityBadgeClass(row.topSeverity)}>{text}</span>;
  return href
    ? <Link to={href} className="dep-prob-mark" title={tip}
        aria-label={tf('deps.prob.aria', lang, { text })}
        onClick={e => e.stopPropagation()}>{badge}</Link>
    : <span className="dep-prob-mark" title={tip}>{badge}</span>;
}

// SystemBadge — sistemin adı, nötr çip (2026-12-18, Databases tur 2, madde 1).
//
// v0.8'den beri teknolojinin "geleneksel rengi"yle boyanıyordu (Oracle ve
// Redis kırmızı, ClickHouse sarı …). Oracle ağırlıklı bir kurulumda System
// sütununun neredeyse tamamı hata rengine yakın çiplerle doluyor, gerçek Err %
// rozeti ve problem işareti gürültüde kayboluyordu. Tablo kuralı: renk yalnız
// sapan değerde. Teknoloji adı + ikon tanıma için yeter; /messaging de aynı
// çipi kullanır (Kafka / RabbitMQ rozetleri de nötr).
function SystemBadge({ system, kind }: { system: string; kind: 'db' | 'queue' }) {
  return (
    <span className="dep-sys-badge">
      <span aria-hidden className="dep-sys-badge__icon">{kind === 'db' ? '⛁' : '⌬'}</span>
      {system}
    </span>
  );
}
