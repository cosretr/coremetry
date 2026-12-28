import { useMemo } from 'react';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1356 R4
import { rowClickHandlers, fmtMs, fmtPct } from '@/lib/utils';
import { useQuery } from '@tanstack/react-query';
import { Link, useNavigate } from 'react-router';
import { api } from '@/lib/api';
import { encodeRange } from '@/lib/urlState';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import { Sparkline } from '@/components/Sparkline';
import { settledSlots } from '@/lib/sparkline';
import type { DataTableColumn } from '@/lib/dataTable';
import type { OperationSummary, DBQueryStat, TimeRange } from '@/lib/types';
import { operationTracesHref } from '@/lib/pivotHref';
import { tracesURL } from '@/components/DBQueriesPanel';
import { databasesFilterHref } from '@/pages/databases/databaseParam';
import { t, tf, useLang, type Lang } from '@/lib/i18n'; // v0.10.2315 — DbCard boş satırı arayüz dilinde (TR aynı)
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { LazyMount } from '@/components/LazyMount';
import { useCardScope } from './useCardScope';
import { compact } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { errorTone } from '@/lib/format/tone';

// Service Overview tables (v0.7.96) — the compact Operations + Top DB
// statements pair from the design handoff. Both use the shared
// useDataTable primitive (sortable + resizable). Operations comes from the
// already-fetched service bundle; DB statements fetch once here.

// v0.10.929 (K5) — sağlıklı dal nötr (b-gray); eşikler değişmedi, renk yalnız sapmaya.
function errBadge(rate: number): string {
  return `badge ${rate > 5 ? 'b-err' : rate > 1 ? 'b-warn' : 'b-gray'}`;
}

// ── Operations (compact) ────────────────────────────────────────────────
const OP_COLS: DataTableColumn<OperationSummary>[] = [
  { id: 'name', label: 'Operation', sortValue: r => r.name, naturalDir: 'asc', width: 280 },
  { id: 'calls', label: 'Calls', sortValue: r => r.spanCount, numeric: true, width: 80 },
  { id: 'err', label: 'Err %', sortValue: r => r.errorRate, numeric: true, width: 76 },
  { id: 'p99', label: 'P99', sortValue: r => r.p99DurationMs, numeric: true, width: 80 },
  { id: 'trend', label: 'Trend', width: 96 },
];

// overviewOpHref — v0.9.861 (UX denetimi Ö6). Overview'un Operations
// kartından /traces'e operasyon pivotu.
//
// Öncesi: `search=<op>` — serbest metin. `search` trace'in HERHANGİ bir
// span'ında eşleşir ve bu satır KÖK operasyonu gösterdiğinden listeye başka
// operasyonların trace'leri de düşüyordu. Operatör "bu operasyonun
// trace'leri" sanıp yanlış teşhis kuruyordu.
//
// Aynı hata v0.8.488'de operatör raporuyla Operations TABLOSUNDA
// düzeltilmişti; bu kart kalan yarısıydı — iki yüzey aynı hedefe gittiğini
// söylerken farklı sorular soruyordu. Kesin isim filtresi tek üreticiden.
//
// Modül seviyesinde: bileşenin içinde kalsaydı düzeltme test edilemezdi.
export function overviewOpHref(service: string, range: TimeRange, op: string): string {
  return operationTracesHref({ window: range, operation: op, service });
}

export function OpsCard({ service, range, operations, state }: {
  service: string; range: TimeRange; operations: OperationSummary[];
  /** v0.10.973 — tablo standardı T12 (tarif P6): satır yokken tablonun
   *  İÇİNDEKİ durum. Operasyonlar sayfanın bundle okumasından gelir ve bundle
   *  hatası da [] verir; boşu hatadan yalnız Service.tsx ayırabilir, durumu o
   *  hesaplar (Service → ServiceOverview → OpsCard). Verilmezse "empty". */
  state?: Omit<DataTableStateProps<OperationSummary>, 'dt'>;
}) {
  const navigate = useNavigate();
  // Drill an operation into /traces (service + name pre-filtered), the same
  // destination the full Operations tab uses. onOpen also lights up j/k/Enter
  // keyboard nav (UX#4); no searchRef here — the compact card has no filter
  // input of its own.
  const opHref = (op: string) => overviewOpHref(service, range, op);
  // 2026-12-19 (audit S4, D1 a) — hata sütunu kaynağını yazar (span payı, 4xx dahil).
  const lang = useLang();
  const opCols = useMemo(() => OP_COLS.map(c => c.id === 'err' ? { ...c, label: t('err.col.span', lang) } : c), [lang]);
  const dt = useDataTable<OperationSummary>({
    storageKey: 'svc-ov-ops',
    columns: opCols,
    rows: operations,
    initialSort: { id: 'calls', dir: 'desc' },
    onOpen: (op) => navigate(opHref(op.name)),
  });
  return (
    <div className="card">
      <div className="ov-card-h">
        <h3>Operations</h3>
        <span className="ov-right">
          {/* v0.9.211 — carry &tab=operations. Without it the link resolves
              to the default tab, i.e. straight back to the Overview the
              operator clicked "View all" from. */}
          <EntityLink className="ov-sub" to={{ kind: 'service', name: service, opts: { range, tab: 'operations' } }}>
            View all {operations.length} →
          </EntityLink>
        </span>
      </div>
      {/* v0.10.973 — tablo standardı T12: boş ya da bundle hatası tablonun İÇİNDE,
          başlık durur (eskiden hata anında yalnız başlıklı boş tablo). Durumu
          Service.tsx hesaplar (bundleErr → hata, yoksa "operasyon yok"); yükleniyor
          buraya ulaşmaz: sayfa gövdeyi ilk yüklemede bağlamaz, yenilemede satırlar
          kalır. Yeniden deneme sayfa düzeyindeki QueryError'da. */}
      <div style={{ overflowX: 'auto' }}>
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...(state ?? { kind: 'empty' })} /> : dt.sortedRows.slice(0, 8).map((r, i) => (
              <tr key={r.name} {...dt.rowProps(i)}
                  // v0.10.1356 (R4) — değiştirici duyarlı satır; ad gerçek <Link>.
                  {...rowClickHandlers(opHref(r.name), () => navigate(opHref(r.name)))}>
                <td><Link to={opHref(r.name)} onClick={stopRowClick} className="mono cell-link cell-link--block" title={r.name}>{r.name}</Link></td>
                <td className="num">{r.spanCount >= 1000 ? `${(r.spanCount / 1000).toFixed(1)}K` : r.spanCount}</td>
                <td className="num"><span className={errBadge(r.errorRate)}>{fmtPct(r.errorRate, 2)}</span></td>
                <td className="num">{fmtMs(r.p99DurationMs)}</td>
                <td><div style={{ width: 84, marginLeft: 'auto' }}><Sparkline values={settledSlots(r, r.sparkline ?? [])} width={84} height={22} /></div></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// ── Top DB statements (compact) ─────────────────────────────────────────
// v0.10.2721 (H10) — sıra ve çubuk toplam süre: sürenin çoğunu yiyen sorgu, iki
// kez koşan yavaş sorgunun altında kalmaz. Eski 'time' (ortalama) kimliği bilerek
// yok: tarayıcıda kayıtlı eski sıra yeni varsayılana döner.
const DB_LIMIT = 50;
const dbTotalMs = (r: DBQueryStat) => r.count * r.avgMs;
const DB_SORT_IDS = ['stmt', 'calls', 'avg', 'p99', 'total'];
const dbCols = (lang: Lang): DataTableColumn<DBQueryStat>[] => [
  { id: 'stmt', label: 'Statement', sortValue: r => r.statement, naturalDir: 'asc', width: 240 },
  { id: 'calls', label: 'Calls', sortValue: r => r.count, numeric: true, width: 80 },
  { id: 'avg', label: t('ov.db.avg', lang), sortValue: r => r.avgMs, numeric: true, width: 84 },
  { id: 'p99', label: 'P99', sortValue: r => r.p99Ms, numeric: true, width: 80 },
  { id: 'total', label: t('ov.db.total', lang), sortValue: dbTotalMs, numeric: true, width: 130 },
];

interface DbCardProps { service: string; range: TimeRange; from: number; to: number }

/** v0.10.2721 — sorgu okuması (ham span) kart ekrana gelince başlar. */
export function DbCard(p: DbCardProps) {
  return <LazyMount minHeight={300}><DbCardBody {...p} /></LazyMount>;
}

function DbCardBody({ service, range, from, to }: DbCardProps) {
  const lang = useLang();
  const { env, cluster } = useCardScope(); // v0.10.2721 (H8) — kart ikisine de daralır
  const dbQ = useQuery({
    queryKey: ['service-overview-db', service, from, to, env, cluster],
    queryFn: () => api.serviceDBQueries(service, { from, to, limit: DB_LIMIT, env: env || undefined, cluster: cluster || undefined }),
    enabled: !!service,
    staleTime: 30_000,
  });
  const rows = useMemo(() => dbQ.data ?? [], [dbQ.data]);
  const maxTime = useMemo(() => Math.max(1, ...rows.map(dbTotalMs)), [rows]);
  const sumTime = useMemo(() => rows.reduce((a, r) => a + dbTotalMs(r), 0), [rows]);
  // v0.9.960 (UX denetimi G1/K12) — kart TAMAMEN ÇIKIŞSIZDI: satır tıkı
  // yok, başlıkta "View all" yok. Operatör servisinin en pahalı DB
  // ifadesini görüyor ve derinleşmek için sidebar → /databases → ifadeyi
  // filo katalogda GÖZLE yeniden bulmak zorunda kalıyordu. Hemen
  // yanındaki Operations kartı ikisini de veriyor, yani kart "bozuk"
  // okunuyordu.
  //
  // Satır hedefi DBQueriesPanel'in tracesURL'i — YENİ bir üretici
  // yazılmadı: aynı satır tipinden aynı soruyu soran bir link zaten
  // vardı (LIKE deseniyle sınıfın TÜM literal varyantları + view=list +
  // rootOnly=false; db span'leri hiçbir zaman kök değildir). İkinci bir
  // üretici iki yüzeyin sessizce farklı sorular sorması demekti.
  const navigate = useNavigate();
  const dbHref = (r: DBQueryStat) => tracesURL(service, r, { fromNs: from, toNs: to, env, cluster });
  const cols = useMemo(() => dbCols(lang), [lang]);
  const dt = useDataTable<DBQueryStat>({
    storageKey: 'svc-ov-db',
    columns: cols,
    rows,
    initialSort: { id: 'total', dir: 'desc' },
    sortIds: DB_SORT_IDS,
    // onOpen j/k/Enter klavye gezinmesini de açar (OpsCard emsali).
    onOpen: (r) => navigate(dbHref(r)),
  });
  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş kartın gövde
  // kutusu yerine tablonun İÇİNDE, başlık durur (aynı sıra, aynı koşullar).
  // Eskiden hata, eldeki satırları da gizliyordu: showRows o önceliği korur.
  const showRows = !dbQ.isLoading && !dbQ.isError && rows.length > 0;
  const tableState: Omit<DataTableStateProps<DBQueryStat>, 'dt'> =
    dbQ.isLoading ? { kind: 'loading' }
    : dbQ.isError ? { kind: 'error' }
    : { kind: 'empty', message: t('ov.db.empty', lang) };
  return (
    <div className="card">
      <div className="ov-card-h">
        <h3>Top DB statements</h3>
        {/* Kartın kendi sayfa-içi devamı: Details sekmesindeki tam
            Database bölümü ('dtl-db' çapası). tab=details
            ŞART — çapa tek başına varsayılan sekmede çözülür ve operatör
            "View all"a bastığı Overview'a geri döner (v0.9.211'in dersi). */}
        {rows.length > 0 && (
          <span className="ov-right">
            <EntityLink className="ov-sub"
              to={{ kind: 'service', name: service, opts: { range, tab: 'details', hash: 'dtl-db', env, params: { cluster } } /* hedef de aynı kapsamda */ }}>
              {tf(rows.length >= DB_LIMIT ? 'ov.db.first' : 'ov.db.all', lang, { n: rows.length })}
            </EntityLink>
          </span>
        )}
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {!showRows ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.slice(0, 8).map((r, i) => (
              <tr key={i} {...dt.rowProps(i)}
                  // v0.10.1356 (R4) — değiştirici duyarlı satır; ifade gerçek <Link>.
                  {...rowClickHandlers(dbHref(r), () => navigate(dbHref(r)))}>
                <td>
                  <Link to={dbHref(r)} onClick={stopRowClick} className="mono cell-link cell-link--block" title={r.sampleStatement || r.statement}>{r.statement}</Link>
                  {/* v0.9.964 (UX denetimi Ö9 / G2) — engine sub-label is
                      the bridge into the database catalogue; the row
                      itself keeps going to /traces (v0.9.960), so the
                      click has to stop here. */}
                  <div>
                    {r.dbSystem ? (
                      <Link to={databasesFilterHref(r, { range: encodeRange(range) })}
                        onClick={e => e.stopPropagation()}
                        title={`Open the database catalogue filtered to ${r.dbSystem}`}
                        style={{ color: 'inherit', textDecoration: 'none', borderBottom: '1px dotted var(--text3)' }}>
                        {r.dbSystem}
                      </Link>
                    ) : '—'}
                  </div>
                </td>
                <td className="num">{compact(r.count, lang)}</td>
                <td className="num">{duration(r.avgMs, lang)}</td>
                <td className="num">{duration(r.p99Ms, lang)}</td>
                {/* v0.10.943 — sayı arayüz fontunda (S2); tabular-nums hücrenin `num`undan. */}
                <td className="num" title={sumTime > 0 ? tf('ov.db.shareTip', lang, { p: percent(dbTotalMs(r) / sumTime, lang, { from: 'ratio', digits: 0 }) }) : undefined}>
                  <div className="ov-barcell">
                    <span style={{ minWidth: 52 }}>{duration(dbTotalMs(r), lang)}</span>
                    <span className="ov-minibar"><i style={{ width: `${(dbTotalMs(r) / maxTime) * 100}%`, background: r.count > 0 && errorTone((100 * r.errorCount) / r.count) ? 'var(--warn)' : 'var(--teal)' }} /></span>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
