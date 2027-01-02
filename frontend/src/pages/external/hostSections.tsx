// hostSections — v0.10.2671 (External / giden çağrı audit'i Dilim 4).
// /external/host sayfasının (pages/ExternalHostDetail.tsx, operatörün
// 2026-12-20 sayfası) eklenen bölümleri: dürüstlük şeridi, kova genişliğine
// bağlı üç grafik (operatörün MetricTile kartları), sunucu sayfalı yol
// tablosu (arama + metot süzgeci + `?path=` odağı) ve odak başlığı.
// Kabuk ve veri ExternalHostDetail.tsx'te; işlev eşlemesi functionMap.ts.
import { ErrRate } from '@/components/coremetry/ErrRate';
import { MsCell } from '@/components/coremetry/MsCell';
import { useMemo, type ReactNode } from 'react';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { PageControls } from '@/components/coremetry/PageControls';
import { DataTable } from '@/components/coremetry/DataTable';
import type { ColumnDef, DataTableStateInput } from '@/components/coremetry/DataTable';
import { Input } from '@/components/shadcn/input';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Button } from '@/components/shadcn/button';
import { FIELD_SURFACE, FIELD_SM } from '@/components/coremetry/Field/fieldSurface';
import { Pager } from '@/components/Pager';
import { ellipsizePathMiddle } from '@/components/ExternalPaths';
import { MetricTile } from '@/pages/endpoints/MetricTile';
import { dbTrendPanelTitle } from '@/pages/databases/trendBucket';
import { dbTrendBridgeBuckets } from '@/pages/databases/trendGrid';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { errorTone } from '@/lib/format/tone';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import type { ExternalPathRow, ExternalTrendPoint, TimeRange } from '@/lib/types';
import { SeriesKey } from '@/components/coremetry/SeriesKey';
import type { SpanChartAgg } from '@/pages/explore/spanChartHref';
import { externalTrendSeries } from './externalSeries';
import { EXTERNAL_GROUP_PATH_SORT_IDS, EXTERNAL_PATH_SORT_IDS } from './externalParams';

/** Kaynak / uygulanamayan süzgeç beyanı (Databases dürüstlük şeridi, `.dep-strip`). */
export function HostStrip({ info = false, help, children }: { info?: boolean; help?: string; children: ReactNode }) {
  return (
    <div className={info ? 'dep-strip dep-strip--info' : 'dep-strip'}>
      <span>{children}</span>
      {help && <HelpTip text={help} />}
    </div>
  );
}

/**
 * Üç grafik: çağrı/s · hata % · gecikme (avg/p95/p99). Kova genişliği
 * sunucunun `bucketSec`'i (başlıkta "· 1 dk" / "· 5 dk"); sabit kova yok.
 * Y ekseni 0'dan (v0.10.2687): 18–24 req/s'lik olağan oynama dalga gibi görünmesin.
 * Tek serili grafikte lejant düğmesi yok; gecikmenin renk anahtarı (Avg / P95 / P99) başlık satırında hep görünür,
 * min / maks / ortalama tablosu düğmeyle açılır.
 * `storageKey` iki kullanım (host / yol odağı) için ayrı panel tercihi.
 */
export function HostTrendCharts({ points, bucketSec, range, fromSec, toSec, settledSec, pending, failed = false, storageKey, titleSuffix, peakP99 = false, onZoom, onZoomReset, exploreHref }: {
  points: ReadonlyArray<ExternalTrendPoint> | undefined;
  bucketSec: number | undefined;
  range: TimeRange;
  fromSec: number;
  toSec: number;
  /** Sunucunun settledToSec'i. */
  settledSec?: number;
  pending: boolean;
  /** Okuma düştü: "kova yok" yerine "okunamadı". */
  failed?: boolean;
  storageKey: string;
  titleSuffix?: string;
  /** Yedek kaynak: p99 serisi kova başına en yüksek 5 dk p99. */
  peakP99?: boolean;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  /** Kartın ölçülerini Explore'da açan adres (spanChartHref). */
  exploreHref?: (aggs: readonly SpanChartAgg[]) => string;
}) {
  const lang = useLang();
  const s = useMemo(() => externalTrendSeries(points, bucketSec, fromSec, toSec, settledSec, peakP99 ? t('p99.peak5m', lang) : 'P99'), [points, bucketSec, fromSec, toSec, settledSec, peakP99, lang]);
  // v0.10.2673 — Hata % ve gecikme kısa sessizliği köprüler: en az 5 dk
  // (10 sn kovada 30 kova; 1 dk / 5 dk'da 5) — /database ile aynı kural.
  const bridge = dbTrendBridgeBuckets(bucketSec);
  const title = (key: string) => {
    const base = t(key, lang);
    return dbTrendPanelTitle(titleSuffix ? `${base} · ${titleSuffix}` : base, bucketSec, lang);
  };
  const empty = t(failed ? 'readErr.data' : 'extd.chart.empty', lang);
  return (
    <div className="ov-grid ov-charts-3 ov-mb red-cards" data-testid={`${storageKey}-charts`}>
      <MetricTile label={title('extd.chart.calls')} storageKey={`${storageKey}-calls`}
        series={s.calls} unit="reqps" range={range} pending={pending && !points?.length} emptyLabel={empty} exploreHref={exploreHref?.(['rate'])}
        onZoom={onZoom} onZoomReset={onZoomReset} />
      <MetricTile label={title('extd.chart.errors')} storageKey={`${storageKey}-errors`}
        series={s.errors} unit="percent" role="error" range={range} pending={pending && !points?.length} emptyLabel={empty} bridgeNullRuns={bridge} exploreHref={exploreHref?.(['error_rate'])}
        onZoom={onZoom} onZoomReset={onZoomReset} />
      <MetricTile label={title('extd.chart.latency')} storageKey={`${storageKey}-latency`}
        series={s.latency} unit="ms" chartPicker={<SeriesKey items={s.latency.map(x => ({ name: x.groupKey[0] ?? '' }))} />} range={range} pending={pending && !points?.length} emptyLabel={empty} bridgeNullRuns={bridge} exploreHref={exploreHref?.(['avg', 'p95', 'p99'])}
        onZoom={onZoom} onZoomReset={onZoomReset} />
    </div>
  );
}

// ── Yol tablosu (sunucu sayfalı; F14'ün halefi) ──────────────────────────

function pathCols(lang: Lang, targets: boolean): ColumnDef<ExternalPathRow>[] {
  return [
    { id: 'path', label: t('extPaths.path', lang), sortValue: r => r.path, naturalDir: 'asc', flex: true, minWidth: 192, mono: true, priority: 1 },
    { id: 'methods', label: t('outb.col.methods', lang), width: 110, minWidth: 70, priority: 3 },
    ...(targets ? [{ id: 'targets', label: t('outb.col.targets', lang), sortValue: (r: ExternalPathRow) => r.targets ?? 0, numeric: true, naturalDir: 'desc' as const, width: 80, minWidth: 64, priority: 2 }] : []),
    { id: 'calls', label: t('extd.col.calls', lang), sortValue: r => r.calls, numeric: true, naturalDir: 'desc', width: 90, minWidth: 68, priority: 2 },
    { id: 'errorRate', label: t('extd.col.errRate', lang), sortValue: r => r.errorRate, numeric: true, naturalDir: 'desc', width: 80, headPx: 96, minWidth: 60, priority: 2,
      tone: r => errorTone(r.errorRate) },
    { id: 'avgMs', label: t('extd.col.avg', lang), sortValue: r => r.avgMs ?? 0, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
    { id: 'p50Ms', label: 'P50', sortValue: r => r.p50Ms ?? 0, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
    { id: 'p95Ms', label: 'P95', sortValue: r => r.p95Ms ?? 0, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
    { id: 'p99Ms', label: t('extd.col.p99', lang), sortValue: r => r.p99Ms, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 2 },
  ];
}

export interface HostPathsControls {
  q: string; onQ: (v: string) => void;
  method: string; onMethod: (v: string) => void; methodOptions: string[];
  page: number; pageSize: number; hasMore: boolean; total: number; onPage: (p: number) => void;
  /** Sıralama değişti (başlık tıkı / geri-ileri): sayfa ofseti sıfırlanır. */
  onSort: () => void;
}

/** Ham span okumasının yol tavanı (sunucu). */
const RAW_PATHS_CAP = 100;

/** `group`: /external/group — aynı tablo + "Hedef" sütunu, kendi depolama / URL anahtarı. */
export function HostPathsTable({ rows, pending, failed, focusPath, rowHref, controls, notes, rawWindow, group = false }: {
  rows: ExternalPathRow[] | undefined;
  pending: boolean;
  failed: boolean;
  focusPath: string;
  rowHref: (r: ExternalPathRow) => string | undefined;
  controls: HostPathsControls;
  notes?: ReactNode;
  /** Yollar sayfanın aralığından değil ham span'lerin son bu kadarından okundu (ör. "6 sa"). */
  rawWindow?: string;
  group?: boolean;
}) {
  const lang = useLang();
  const cols = useMemo(() => pathCols(lang, group), [lang, group]);
  const filtered = !!controls.q || !!controls.method;
  const state: DataTableStateInput<ExternalPathRow> = pending ? { kind: 'loading', skeletonRows: 5 }
    : failed ? { kind: 'error', message: t('extPaths.errDense', lang) }
    : filtered ? { kind: 'no-match', message: t('outb.paths.noMatch', lang),
        onClearFilters: () => { controls.onQ(''); controls.onMethod(''); } }
    : { kind: 'empty', message: t('extPaths.empty', lang) };
  const methods = [...new Set([...(controls.method ? [controls.method] : []), ...controls.methodOptions])];
  return (
    <>
      <SectionHead id="ext-paths" title={rawWindow ? tf('outb.paths.lastTitle', lang, { w: rawWindow }) : t('extd.paths', lang)}
        badges={<HelpTip text={t(group ? 'outb.grp.paths.help' : 'outb.paths.help', lang)
          + (rawWindow ? ` ${tf('outb.paths.raw', lang, { w: rawWindow })}` : '')} />}
        meta={controls.total > 0
          ? tf(rawWindow && controls.total >= RAW_PATHS_CAP ? 'outb.paths.first' : 'outb.paths.total', lang, { n: count(controls.total, lang) })
          : undefined} />
      {/* 2026-12-27 — süzgeçler başlığın sağ ucundan kendi satırına (sol) alındı. */}
      <PageControls>
        <Input type="search" className={`${FIELD_SURFACE} ${FIELD_SM} ext-paths-q`} value={controls.q}
          onChange={e => controls.onQ(e.target.value)}
          placeholder={t('outb.paths.search', lang)} aria-label={t('outb.paths.search', lang)} />
        {methods.length > 0 && (
          <NativeSelect size="sm" className={FIELD_SURFACE} value={controls.method}
            onChange={e => controls.onMethod(e.target.value)} aria-label={t('outb.method.aria', lang)}>
            <NativeSelectOption value="">{t('outb.method.all', lang)}</NativeSelectOption>
            {methods.map(m => <NativeSelectOption key={m} value={m}>{m}</NativeSelectOption>)}
          </NativeSelect>
        )}
      </PageControls>
      {notes}
      <div className="table-wrap">
      <DataTable<ExternalPathRow>
        storageKey={group ? 'external-group-paths' : 'external-host-paths'}
        columns={cols}
        rows={rows ?? []}
        // Sunucu sayfalı: sıralama SUNUCUDA (chstore outboundPathSortCols);
        // sıra URL'de (urlOnly) — sayfa sorguyu oradan türetir.
        sort={{ initial: { id: 'calls', dir: 'desc' }, ids: group ? EXTERNAL_GROUP_PATH_SORT_IDS : EXTERNAL_PATH_SORT_IDS, urlOnly: true, onChange: () => controls.onSort(),
          server: { page: controls.page, pageSize: controls.pageSize, hasMore: controls.hasMore, onPage: controls.onPage } }}
        getRowKey={r => r.path || '∅'}
        getRowHref={rowHref}
        rowLinkReplace
        openRow={{ isOpen: r => !!focusPath && r.path === focusPath }}
        state={state}
        ariaLabel={t('extd.paths', lang)}
        renderCell={(r, col) => {
          switch (col.id) {
            case 'path':
              return r.path
                ? <span title={r.path}>{ellipsizePathMiddle(r.path, 72)}</span>
                : <span className="cell-faint">{t('outb.paths.urlless', lang)}</span>;
            case 'methods': return (r.methods ?? []).filter(Boolean).join(' · ') || null;
            case 'targets': return count(r.targets ?? 0, lang);
            case 'calls': return count(r.calls, lang);
            case 'errorRate': return <ErrRate pct={r.errorRate}>{percent(r.errorRate, lang, { from: 'pct', digits: 2 })}</ErrRate>;
            case 'avgMs': return r.avgMs ? <MsCell ms={r.avgMs} /> : null;
            case 'p50Ms': return r.p50Ms ? <MsCell ms={r.p50Ms} /> : null;
            case 'p95Ms': return r.p95Ms ? <MsCell ms={r.p95Ms} /> : null;
            case 'p99Ms': return <MsCell ms={r.p99Ms} />;
          }
          return null;
        }} />
      </div>
      {(controls.page > 0 || controls.hasMore) && (
        <Pager mode="offset" count="exact" total={controls.total} page={controls.page} pageSize={controls.pageSize}
          hasMore={controls.hasMore} onPage={controls.onPage} />
      )}
    </>
  );
}

/** Odak yolunun başlık satırı: yol + kaldır + yola daralan trace bağlantısı. */
export function FocusHead({ path, onClear, children }: { path: string; onClear: () => void; children?: ReactNode }) {
  const lang = useLang();
  return (
    <div className="ext-focus-head" data-testid="ext-focus">
      <span className="ext-focus-head__title mono" title={path}>
        {tf('outb.focus.title', lang, { p: ellipsizePathMiddle(path, 80) })}
      </span>
      <Button variant="secondary" size="sm" onClick={onClear}>{t('outb.focus.clear', lang)}</Button>
      {/* 2026-12-20 operatör: trace bağlantıları sağda, ortada değil. */}
      {children && <span className="ext-focus-head__links">{children}</span>}
    </div>
  );
}
