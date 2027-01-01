import { lazy, Suspense, useMemo } from 'react';
import { Link } from 'react-router';
import { SectionUnavailable, StatTile } from '@/components/ui';
import { Spinner } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { SqlCode } from '@/components/coremetry/SqlCode';
import { TrendDelta } from '@/components/TrendDelta';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { fmtNum, fmtMs } from '@/lib/utils';
import type { TimeRange, DBStmtDetail, DBStmtCaller } from '@/lib/types';
import { stmtBaselineSeries, stmtTrendGrid, stmtTrendSeries, DEFAULT_GRAIN_SEC } from './stmtTrend';
import { dbTrendBucketLabel, dbTrendPanelTitle } from '@/pages/databases/trendBucket';
import { dbTrendBridgeBuckets } from '@/pages/databases/trendGrid';
import { repeatsExploreHref, stmtIdentityTracesHref } from '@/lib/pivotHref';
import { traceHref } from '@/lib/traceHref';
import { percent } from '@/lib/format/percent';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { t, tf, useLang, type Lang } from '@/lib/i18n';

// stmtDetailSections — the statement detail BODY (v0.9.1374).
//
// Extracted verbatim from StmtDetailDrawer, which is deleted in the same
// release. Same move, same reason as /database one page-conversion
// earlier (v0.9.840): a 620px drawer had to hold the statement text, a
// six-tile summary, three sparkline rows, a six-column caller table AND
// the exemplar pivots. Every one of those is a table or a chart, and a
// drawer is the one surface that cannot give any of them width.
//
// The sections themselves are unchanged — this is a MOVE, not a redesign.
// v0.10.1058 — tek istisna Trend: Sparkline şeritleri standart zaman
// grafiğine (CorePanelMulti) geçti, gerekçe StmtTrendSection başında.

function SectionTitle({ children }: { children: React.ReactNode }) {
  return (
    <div style={{
      fontSize: 12, fontWeight: 700, color: 'var(--text2)',
      margin: '16px 0 8px',
    }}>{children}</div>
  );
}

/** Wall-clock total in the largest unit that keeps it readable. */
function fmtTotal(totalMs: number): string {
  return fmtMs(totalMs);
}

/** İlk dört servis + " +N" (ipuçlarında). */
const serviceList = (svcs: string[]) => svcs.slice(0, 4).join(', ') + (svcs.length > 4 ? ` +${svcs.length - 4}` : '');

/** Normalized statement text + the real literal-bearing sample. */
export function StmtText({ statement, sample }: { statement: string; sample: string }) {
  const lang = useLang();
  return (
    <>
      {statement ? (
        // v0.10.1859 — renkli SQL + kopyala (coremetry/SqlCode); metin aynı.
        <div style={{ marginBottom: 10 }}><SqlCode sql={statement} /></div>
      ) : (
        <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 10 }}>
          {t('stmtD.noText', lang)}
        </div>
      )}
      {sample && (
        <details style={{ marginBottom: 14 }}>
          <summary style={{ fontSize: 10, color: 'var(--text3)', cursor: 'pointer',
            textTransform: 'uppercase', letterSpacing: 0.5 }}>
            {t('stmtD.sample', lang)}
          </summary>
          <div style={{ marginTop: 6 }}><SqlCode sql={sample} dense /></div>
        </details>
      )}
    </>
  );
}

// StmtSummarySection — window totals; deltas ride the payload's prior*
// fields when compare is on (kind conventions match Endpoints: calls
// neutral, latency/errors lowerBetter).
export function StmtSummarySection({ detail, compare }: {
  detail: DBStmtDetail; compare: boolean;
}) {
  const lang = useLang();
  const s = detail.summary;
  if (!s) return <SectionUnavailable what={t('stmtD.sect.summary', lang)} />;
  const errTone = s.calls > 0 && s.errors / s.calls >= 0.05 ? 'err'
    : s.errors > 0 ? 'warn' : undefined;
  return (
    <div style={{
      display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(100px, 1fr))',
      gap: 10,
    }}>
      <StatTile label={t('stmtD.calls', lang)}>
        {fmtNum(s.calls)}
        {compare && <TrendDelta cur={s.calls} prior={s.priorCalls} kind="neutral" />}
      </StatTile>
      <StatTile label={t('stmtD.errors', lang)} tone={errTone}>
        {fmtNum(s.errors)}
        {compare && <TrendDelta cur={s.errors} prior={s.priorErrors} kind="lowerBetter" />}
      </StatTile>
      <StatTile label={t('stmtD.errRate', lang)} tone={errTone}>
        {percent(s.calls > 0 ? s.errors / s.calls : null, lang, { from: 'ratio' })}
      </StatTile>
      <StatTile label={t('stmtD.avg', lang)}>
        {fmtMs(s.avgMs)}
        {compare && <TrendDelta cur={s.avgMs} prior={s.priorAvgMs} kind="lowerBetter" />}
      </StatTile>
      {/* v0.10.1958 (operatör: Dynatrace gibi medyan) — tipik çağrı; ortalama uçlarla şişer. */}
      {s.p50Ms != null && (
        <StatTile label="P50">{/* i18n-exempt: yüzdelik simgesi */}
          <span title={t('stmtD.median', lang)}>{fmtMs(s.p50Ms)}</span>
          {compare && <TrendDelta cur={s.p50Ms} prior={s.priorP50Ms} kind="lowerBetter" />}
        </StatTile>
      )}
      <StatTile label="P95">{/* i18n-exempt: yüzdelik simgesi */}
        {fmtMs(s.p95Ms)}
        {compare && <TrendDelta cur={s.p95Ms} prior={s.priorP95Ms} kind="lowerBetter" />}
      </StatTile>
      {/* 2027-01-02 — liste P99'a göre renklenir; açılan sayfada da yazar. Önceki dönem P99'u okunmuyor: fark yok. */}
      <StatTile label="P99">{fmtMs(s.p99Ms)}</StatTile>{/* i18n-exempt: yüzdelik simgesi */}
      <StatTile label={t('stmtD.max', lang)}>
        {fmtMs(s.maxMs)}
      </StatTile>
      <StatTile label={t('stmtD.total', lang)}>
        {fmtTotal(s.totalMs)}
      </StatTile>
    </div>
  );
}

// StmtTrendSection — v0.10.1058: standart zaman grafiği.
//
// Operatör (prod): "Statement detail grafikleri de çok kötü, Coremetry
// geneline uymuyor. Ayrıca zaman yok vs., hiç olmamış." Eski hâl üç
// Sparkline şeridiydi — zaman ekseni yok, değer ekseni yok, ipucu
// "bucket 17/37: 3.8k". Ürünün geri kalanı (Databases detay, servis
// Overview, Endpoint detay) RED serilerini CorePanel'le çiziyor; bu
// bölüm artık Databases detayın DatabaseTrendCards düzenini birebir
// kullanıyor: `ov-charts-3` ızgarası (dar ekranda alta kayar), LazyMount
// + lazy CorePanelMulti, 150 px, tek senkron grubu (crosshair üç
// grafikte birlikte). Sürükle-yakınlaştır sayfanın ?range='ine yazar
// (usePageZoomRange; çift tık bir adım geri — Endpoint detay kalıbı).
//
// "vs prior": uç önceki pencerenin KOVA serisini döndürmüyor (yalnız
// özet + çağıran toplamları, chstore.PriorWindow). Grafik bu yüzden
// yalnız bu pencereyi çizer, fark özet karolarında kalır — ve başlık
// bunu söyler. Hayalet seri (CorePanelMulti ghostItems) sunucuda ikinci
// bir trend okuması ister; bu sürümde yok.
const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export function StmtTrendSection({ detail, compare = false, onZoom, onZoomReset }: {
  detail: DBStmtDetail;
  compare?: boolean;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const view = useMemo(() => {
    const g = stmtTrendGrid(detail.trend ?? [], detail.fromNs, detail.toNs,
      detail.trendBucketSec ?? 0, detail.trendGrainSec ?? DEFAULT_GRAIN_SEC);
    return g ? { ...stmtTrendSeries(g, detail.toNs, detail.settledToSec), baseline: stmtBaselineSeries(g.tsNs, detail.fromNs, detail.baseline) } : null;
  }, [detail]);
  if (!detail.trend) return (
    <div>
      <SectionTitle>{t('stmtD.sect.trend', lang)}</SectionTitle>
      <SectionUnavailable what={t('stmtD.sect.trend', lang)} />
    </div>
  );
  // v0.10.1525 — kova etiketi dürüst ve /database detayıyla aynı dilde
  // ("Calls / s · 1 dk"; trendBucket.ts). ≤ 3 sa canlı pencerede 10 sn, ≤ 6 sa
  // 1 dk, aksi 5 dk ve üstü (chstore dbStmtTrendGrainFor).
  const bucket = dbTrendBucketLabel(detail.trendBucketSec, lang);
  const empty = view?.hasCalls ? undefined : t('stmtD.chart.empty', lang);
  const charts = [
    { key: 'calls', title: dbTrendPanelTitle(t('stmtD.chart.calls', lang), detail.trendBucketSec, lang), unit: 'reqps', role: 'data' as const,
      series: view?.callsPerSec ?? [] },
    { key: 'errors', title: dbTrendPanelTitle(t('stmtD.chart.errors', lang), detail.trendBucketSec, lang), unit: 'short',
      role: 'error' as const, series: view?.errors ?? [] },
    // v0.10.1958 — süre paneli medyan + p95 (iki çizgi); eski sunucuda medyan serisi boş kalır.
    { key: 'p95', title: dbTrendPanelTitle(t('stmtD.chart.latency', lang), detail.trendBucketSec, lang), unit: 'ms', role: 'data' as const,
      series: view?.p95Ms ?? [], extra: view?.p50Ms },
  ];
  return (
    <div>
      <SectionTitle>
        {t('stmtD.sect.trend', lang)}
        {bucket && (
          <span style={{ fontWeight: 400, fontSize: 10, color: 'var(--text3)', marginLeft: 6 }}>
            {tf('stmtD.bucket', lang, { b: bucket })}
            {compare && t('stmtD.priorNote', lang)}
          </span>
        )}
      </SectionTitle>
      <div className="ov-grid ov-charts-3 ov-mb">
        {charts.map(c => (
          <LazyMount key={c.key} minHeight={170}>
            <Suspense fallback={<div style={{ height: 170, display: 'grid', placeItems: 'center' }}><Spinner /></div>}>
              <CorePanelMultiLazy
                title={c.title}
                storageKey={`stmt-detail-${c.key}`}
                height={150}
                unit={c.unit}
                // Süre: kısa sessizlik köprülenir (/database ile aynı kural).
                bridgeNullRuns={c.key === 'p95' ? dbTrendBridgeBuckets(detail.trendBucketSec) : undefined}
                xRange={view?.xRange ?? null}
                // '-ms' = motor ad alanı (v0.9.789); tek grup, crosshair üçünde.
                syncKey={msSyncKey('statement-detail')}
                onZoom={onZoom} onZoomReset={onZoomReset}
                emptyReason={empty}
                items={c.extra
                  ? [
                    { name: 'P95', role: c.role, series: c.series },
                    { name: 'P50', role: c.role, series: c.extra },
                    // v0.10.1960 — normal aralık: son 7 günün aynı saatleri (kesikli, soluk).
                    ...(view?.baseline ? [
                      { name: t('stmtD.normalP95', lang), role: 'muted' as const, series: view.baseline.p95, dashed: true },
                      { name: t('stmtD.normalP50', lang), role: 'muted' as const, series: view.baseline.p50, dashed: true },
                    ] : []),
                  ]
                  : [{ name: c.title, role: c.role, series: c.series }]} />
            </Suspense>
          </LazyMount>
        ))}
      </div>
    </div>
  );
}

// v0.10.943 — tablo standardı dilim 3: hücre görünümü kolon bayraklarında
// (numeric / tone); sayılar arayüz fontunda (S2).
// `label` katalog anahtarı; callerCols(lang) çevirir (P95 aynen kalır).
const CALLER_COLS: ColumnDef<DBStmtCaller>[] = [
  { id: 'service', label: 'page.service', sortValue: r => r.service, naturalDir: 'asc', width: 170 },
  { id: 'calls',   label: 'stmtD.calls', sortValue: r => r.calls,   numeric: true, width: 76 },
  { id: 'errors',  label: 'stmtD.errors', sortValue: r => r.errors,  numeric: true, width: 66,
    tone: r => (r.errors > 0 ? 'err' : 'faint') },
  { id: 'avgMs',   label: 'stmtD.avg',  sortValue: r => r.avgMs,   numeric: true, width: 70 },
  { id: 'p95Ms',   label: 'P95',        sortValue: r => r.p95Ms,   numeric: true, width: 70 },
  { id: 'totalMs', label: 'stmtD.total', sortValue: r => r.totalMs, numeric: true, width: 90 },
];
const callerCols = (lang: Lang) => CALLER_COLS.map(c => ({ ...c, label: t(c.label, lang) }));

// StmtCallersSection — which services issue this statement class
// (service_name is a real dimension in db_statement_summary_5m, so this
// is a pure MV read). Top 20 by total wall-clock time.
export function StmtCallersSection({ detail, compare, range }: {
  detail: DBStmtDetail; compare: boolean;
  // v0.9.967 — the page's window. Its whole point is "vs prior"; sending
  // the operator to a service page on a DIFFERENT window undoes that.
  range: TimeRange;
}) {
  const lang = useLang();
  const rows = detail.callers ?? [];
  const cols = useMemo(() => callerCols(lang), [lang]);
  const dt = useDataTable<DBStmtCaller>({
    storageKey: 'dbstmt-callers',
    columns: cols,
    rows,
    initialSort: { id: 'totalMs', dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: bölüm notu tablonun İÇİNDE, başlık
  // durur. `callers: null` = bölüm okuması düştü (sunucu bölüm başına hata
  // toleransı; boş sonuç [] döner) → hata satırı; [] → boş.
  const tableState: Omit<DataTableStateProps<DBStmtCaller>, 'dt'> = !detail.callers
    ? { kind: 'error' }
    : { kind: 'empty', message: t('stmtD.callersEmpty', lang) };
  return (
    <div>
      <SectionTitle>{t('outb.col.callers', lang)}</SectionTitle>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} renderLabel={c => (c.id === 'calls' ? <span title={t('stmtD.callersCallsTip', lang)}>{c.label}</span> : c.label)} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map(c => (
              <tr key={c.service}>
                <DataTableCell dt={dt} col="service" row={c}>
                  <EntityLink to={{ kind: 'service', name: c.service, opts: { range } }}
                    className="mono" style={{ fontSize: 11 }}>
                    {c.service}
                  </EntityLink>
                </DataTableCell>
                <DataTableCell dt={dt} col="calls" row={c}>
                  {fmtNum(c.calls)}
                  {compare && <TrendDelta cur={c.calls} prior={c.priorCalls} kind="neutral" />}
                </DataTableCell>
                <DataTableCell dt={dt} col="errors" row={c} value={fmtNum(c.errors)} />
                <DataTableCell dt={dt} col="avgMs" row={c}>
                  {fmtMs(c.avgMs)}
                  {compare && <TrendDelta cur={c.avgMs} prior={c.priorAvgMs} kind="lowerBetter" />}
                </DataTableCell>
                <DataTableCell dt={dt} col="p95Ms" row={c} value={fmtMs(c.p95Ms)} />
                <DataTableCell dt={dt} col="totalMs" row={c} value={fmtTotal(c.totalMs)} className="cell-strong" />
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// StmtExemplarsSection — the TRUE trace pivots: slowest + worst-error span
// of THIS statement class (spans.db_stmt_hash = hash), not a LIKE-prefix
// approximation.
//
// v0.9.1277 — üçüncü pivot: "N+1 trace'leri →". İlk ikisi TEK bir
// trace'e götürür ("bu ifadenin en yavaş örneği"); bu ise DESENE
// götürür ("bu ifadeyi tek istek içinde defalarca çağıran trace'ler").
// Yavaş bir sorgunun asıl hikâyesi çoğu zaman ikincisi: 4ms'lik bir
// SELECT, istek başına 200 kez çağrıldığında 800ms'dir.
//
// Kapsam KASITLI olarak servis + db.system: normalize ifade metni
// span'lerdeki ham `db.statement` ile eşleşmez, gerekçe
// repeatsExploreHref'in başında.
export function StmtExemplarsSection({ detail, range }: {
  detail: DBStmtDetail; range: TimeRange;
}) {
  const lang = useLang();
  const ex = detail.exemplars;
  // Bu ifadeyi GERÇEKTEN çağıran servisler — MV'nin kendi boyutu, tahmin
  // değil. Yoksa link servis filtresi olmadan gider (dürüst: daha geniş
  // bir soru sorar, YANLIŞ bir soru değil).
  const callerServices = (detail.callers ?? []).map(c => c.service).filter(Boolean);
  const repeatsHref = repeatsExploreHref({
    window: range,
    services: callerServices,
    dbSystem: detail.summary?.dbSystem || undefined,
  });
  return (
    <div>
      <SectionTitle>{t('stmtD.sect.exemplars', lang)}</SectionTitle>
      {!ex && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {t(detail.failed?.includes('exemplars') ? 'unread.value' : 'stmtD.exNone', lang)}
        </div>
      )}
      <div style={{ display: 'flex', gap: 16, fontSize: 12, flexWrap: 'wrap',
        marginTop: ex ? 0 : 8 }}>
        {ex?.slowTraceId && (
          <Link to={traceHref(ex.slowTraceId, { pageRange: range })}
            style={{ color: 'var(--accent2)' }}
            title={tf('stmtD.slowTip', lang, { id: ex.slowTraceId })}>
            {t('stmtD.slow', lang)}
          </Link>
        )}
        {ex?.errorTraceId && (
          <Link to={traceHref(ex.errorTraceId, { pageRange: range })}
            style={{ color: 'var(--err)' }}
            title={tf('stmtD.errTip', lang, { id: ex.errorTraceId })}>
            {t('stmtD.err', lang)}
          </Link>
        )}
        <Link to={repeatsHref}
          style={{ color: 'var(--accent2)' }}
          title={callerServices.length
            ? tf('stmtD.repeatsTip', lang, { svcs: serviceList(callerServices) })
            : t('stmtD.repeatsTipAll', lang)}>
          {t('stmtD.repeats', lang)}
        </Link>
      </div>
    </div>
  );
}

// StmtTracesPivotRow — v0.10.1093. Operator-reported (prod): "Bu sayfada
// traces alanı yok, ilgili statement'ın trace'lerine gidemiyorum." Exemplar
// pivotları TEK trace'e gider; bu satır sınıfın TÜM trace'lerine (ve yalnız
// hatalılarına) gider. Süzgeç kimliktir (db_stmt_hash, exemplar okumasıyla
// aynı yüklem), normalize SQL metni değil — gerekçe stmtIdentityTracesHref
// başında. Servis daraltması yok; çağıranlar yalnız link başlığında.
// `detail` beklemez: kimlik URL'de, pencere sayfada — yüklenirken de çalışır.
// v0.10.1530 — Operator-reported (prod ekran görüntüsü): "Trace'ler ve hatalı
// trace'ler yazıları gözükmüyor. Sağ üst köşede Alarm oluştur'da buton olarak
// gözükse daha iyi olur." 12 px metin-link başlığın altında kayboluyordu; iki
// pivot artık başlık satırında, "Alarm oluştur"un solunda `a.sec` düğmesi
// (gezinme yapan düğme = <Link className="sec">, DrillButton deseni). Hatalı
// pivot yalnız yazı renginde ayrışır (renk yalnız sapan değerde).
export function StmtTracesPivotRow({ hash, system, range, callers, errors }: {
  hash: string;
  system?: string;
  range: TimeRange;
  callers?: DBStmtCaller[] | null;
  /** Penceredeki hata sayısı. 0 iken kırmızı düşer; bilinmiyorsa (yükleniyor, okunamadı) kalır. */
  errors?: number;
}) {
  const lang = useLang();
  const allHref = stmtIdentityTracesHref({ window: range, hash, system });
  const errHref = stmtIdentityTracesHref({ window: range, hash, system, hasError: true });
  const svcs = (callers ?? []).map(c => c.service).filter(Boolean);
  const callerNote = svcs.length
    ? tf('stmtD.callerNote', lang, { svcs: serviceList(svcs) })
    : '';
  const scope = `db_stmt_hash = ${hash}${system ? `, db.system = ${system}` : ''}, ${t('stmtD.sameWindow', lang)}`;
  return (
    <div data-testid="stmt-traces-row" className="stmt-pivots">
      <Link to={errHref} className={errors === 0 ? 'sec' : 'sec stmt-pivots__err'}
        title={tf('stmtD.errTracesTip', lang, { scope }) + callerNote}>
        {t('stmtD.errTraces', lang)}
      </Link>
      <Link to={allHref} className="sec"
        title={tf('stmtD.allTip', lang, { scope }) + callerNote}>
        {t('stmtD.allTraces', lang)}
      </Link>
    </div>
  );
}
