// pages/metrics/ResultPanel — v0.10.1863 (Metrics Explorer Faz 2 dilim 2.3;
// mockup görünüm 1 `.card.ch`).
//
// Sonuç kartı: görsel (Çizgi · Alan · Yığın · Isı haritası · Tablo · Tek
// değer) + adım (Oto · 15 sn · 1 dk · 5 dk · 1 sa) + dürüstlük satırı;
// kırpma bildirimi ("12 seriden 8'i gösteriliyor" + Tümünü göster / Sınırı
// değiştir); grafik CorePanel (uPlot, tembel); formüller AYRI panelde (grafik
// katmanında ikinci eksen yok, birim farklı). Yükleniyor: grafik alanında
// durum, önceki veri soluk kalır; hata: tek cümle + "yeniden dene", 400
// (sorgu) ile 502 (kaynak) ayrı başlık.
import { lazy, Suspense, useMemo, useState, type ReactNode } from 'react';
import { RotateCw } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from '@/components/coremetry/overlay';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { MetricResultNotice } from '@/components/coremetry/metrics';
import { Empty, Spinner } from '@/components/Spinner';
import { LatencyHeatmap } from '@/components/LatencyHeatmap';
import { fmtSmart } from '@/lib/chartFmt';
import { trPossessive } from '@/lib/metricMeta';
import { MX_LIMITS, MX_STEPS, type MxLimit, type MxModel, type MxViz } from '@/lib/metricsExplorer/model';
import { runErrorTitle } from '@/lib/metricsExplorer/run';
import { chartUnit, rawGaugesOnly, unitText, rankText, resultRows, statusLine, truncationOf, type MxSeriesRow } from '@/lib/metricsExplorer/result';
import type { LatencyHeatmap as Heatmap } from '@/lib/types';
import { ghostItemsFrom } from '@/lib/chart/compareParam';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { compareRows, type MxCompare } from '@/lib/metricsExplorer/compare';
import { fmtPctLang, t, tf, useLang, type Lang, uiT } from '@/lib/i18n';
import type { RunResult } from './useMetricsRun';

// CorePanel @grafana/data'ya bağlı: statik bağlamak vendor'ı şişirir (corePanelEntry notu).
const CorePanelMulti = lazy(() => import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

const VIZ_OPTS: { value: MxViz; label: string }[] = [
  { value: 'line', get label() { return uiT('ui.m.line'); } }, { value: 'area', get label() { return uiT('ui.m.area'); } }, { value: 'stacked', get label() { return uiT('ui.m.stack'); } },
  { value: 'heatmap', get label() { return uiT('ui.m.heatmap'); } }, { value: 'table', get label() { return uiT('ui.m.table'); } }, { value: 'stat', get label() { return uiT('ui.m.singleValue'); } },
];
const STEP_LABEL: Record<number, string> = { get 0() { return uiT('ui.m.stepAuto'); }, 15: '15s', 60: '1m', 300: '5m', 3600: '1h' };

export interface HeatmapState {
  data?: Heatmap | null;
  loading: boolean;
  error?: string | null;
  note?: string | null;
  /** Isı haritası çizilemez: nedeni + (varsa) kova kardeşine geç eylemi. */
  blocked?: { reason: string; sibling?: string };
}

export interface ResultPanelProps {
  model: MxModel;
  results: RunResult[];
  stepSec: number;
  onModel(p: Partial<MxModel>): void;
  heatmap: HeatmapState;
  onSwitchToBucket?(name: string): void;
  /** Satır yokken (sorgu kurulmadı) gösterilecek yönlendirme. */
  emptyHint: string;
  /** Metin dışı kaynak adı (Thanos). */
  sourceOverride?: string;
  unitFor(id: string): string | undefined;
  /** Kod kipinde "Sorgu izi" (VM trace=1): desteklenmiyorsa nedeni; undefined = düğme yok. */
  traceReason?: string;
  /** 2026-12-21 — alan seçimi sayfa aralığını daraltır; çift tık bir adım geri. */
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  /** Başlık satırına, adımın yanına (kıyas ve ayarlar). */
  tools?: ReactNode;
  /** Grafiğin üstünde: tıklanan anın bağlantıları. */
  strip?: ReactNode;
  logScale?: boolean;
  threshold?: number | null;
  /** Yayın işaretleri ve seçilen an. Kimliği sabit olmalı (grafik yeniden kurulur). */
  regions?: ChartTimeRegion[];
  onPoint?: (fromNs: number, toNs: number) => void;
  /** Aynı sorguların önceki dönemi. */
  prior?: { mode: MxCompare; offsetNs: number; results: RunResult[] };
}

/** Bundan çok çizgide eski dönem çizilmez, yalnız cümlede. */
const GHOST_MAX = 3;

export function ResultPanel({ model, results, stepSec, onModel, heatmap, onSwitchToBucket, emptyHint, sourceOverride, unitFor, traceReason, onZoom, onZoomReset, tools, strip, logScale, threshold, regions, onPoint, prior }: ResultPanelProps) {
  const lang = useLang();
  const [limitOpen, setLimitOpen] = useState(false);
  const main = results.filter(r => r.item.kind !== 'formula');
  const formulas = results.filter(r => r.item.kind === 'formula');
  // Yalnız formül görünüyorsa (ör. hata oranı) boş bir "Sonuç" paneli çizilmez.
  const formulaOnly = main.length === 0 && formulas.length > 0;
  const rows = useMemo(() => resultRows(main.map(r => ({
    id: r.item.id, legend: r.item.legend, by: r.item.by, series: r.series, rawKeys: !!r.sourceLabel,
  }))), [main]);
  const metas = results.map(r => r.meta);
  const tr = truncationOf(metas);
  const loading = results.some(r => r.loading);
  const fetching = results.some(r => r.fetching);
  const errors = results.filter(r => r.error);
  const status = results.length
    ? statusLine({ metas, seriesCount: formulaOnly ? formulas.reduce((n, f) => n + (f.series?.length ?? 0), 0) : rows.length, stepSec, auto: model.step === 0, requestedStepSec: model.step, sourceOverride: sourceOverride ?? results[0]?.sourceLabel }, lang)
    : '';
  const mainUnit = main.length === 1 ? chartUnit(unitFor(main[0].item.id)) : undefined;
  const thresholds = useMemo(() => (threshold == null ? undefined : [{ value: threshold, label: fmtSmart(threshold, unitText(mainUnit)) }]), [threshold, mainUnit]);
  const priorRows = useMemo(() => (prior ? resultRows(prior.results.filter(r => r.item.kind !== 'formula').map(r => ({
    id: r.item.id, legend: r.item.legend, by: r.item.by, series: r.series, rawKeys: !!r.sourceLabel,
  }))) : []), [prior]);
  const ghosts = prior && rows.length <= GHOST_MAX && (model.viz === 'line' || model.viz === 'area')
    ? ghostItemsFrom(priorRows.map(r => ({ series: [r.series], name: r.legend })), prior.offsetNs) : undefined;
  const nextLimit = (MX_LIMITS.find(l => tr?.total != null && l >= tr.total) ?? MX_LIMITS[MX_LIMITS.length - 1]) as MxLimit;

  return (
    <section aria-label={uiT('ui.m.result')} className="rounded-lg border bg-card">
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <SegmentedControl<MxViz> size="sm" aria-label={t('mx.x.viz', lang)} value={model.viz} onChange={viz => onModel({ viz })} options={VIZ_OPTS} />
        <span className="text-xs text-muted-foreground">{uiT('ui.m.step2')}</span>
        <SegmentedControl<string> size="sm" aria-label={uiT('ui.m.step2')} value={String(model.step)} onChange={v => onModel({ step: Number(v) })}
          options={MX_STEPS.map(s => ({ value: String(s), label: STEP_LABEL[s] }))} />
        {tools}
        <span className="flex-1" />
        {fetching && <Spinner />}
        {status && <span role="status" className="font-mono text-xs text-muted-foreground tabular-nums">{status}</span>}
        {traceReason !== undefined && (
          <Button type="button" variant="ghost" size="xs" disabled title={traceReason}>{t('mx.x.queryTrace', lang)}</Button>
        )}
      </div>

      {tr && (
        <div role="status" className="flex flex-wrap items-center gap-2 border-b border-status-warn-border bg-status-warn-bg px-3 py-1.5 text-xs">
          <b>{tr.total != null ? tf('mx.x.truncOf', lang, { total: tr.total, shown: tr.shown, shownPoss: trPossessive(tr.shown) }) : tf('mx.x.truncFirst', lang, { shown: tr.shown })}</b>
          {tr.limit && <span>{rankText(tr.rank, tr.limit, lang)}.</span>}
          <span className="flex-1" />
          {tr.total != null && tr.total <= 50 && model.limit < nextLimit && (
            <Button type="button" variant="link" size="xs" className="h-auto px-0" onClick={() => onModel({ limit: nextLimit })}>
              {tf('mx.x.showAll', lang, { n: tr.total })}
            </Button>
          )}
          <DropdownMenu open={limitOpen} onOpenChange={setLimitOpen}>
            <DropdownMenuTrigger asChild>
              <Button type="button" variant="link" size="xs" className="h-auto px-0">{t('mx.x.changeLimit', lang)}</Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuRadioGroup value={String(model.limit)} onValueChange={v => onModel({ limit: Number(v) as MxLimit })}>
                {MX_LIMITS.map(l => <DropdownMenuRadioItem key={l} value={String(l)}>{tf('mx.x.nSeries', lang, { n: l })}</DropdownMenuRadioItem>)}
              </DropdownMenuRadioGroup>
              <DropdownMenuRadioGroup value={model.rank} onValueChange={v => onModel({ rank: v as MxModel['rank'] })}>
                <DropdownMenuRadioItem value="avg">{t('mx.x.rankAvg', lang)}</DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="max">{t('mx.x.rankMax', lang)}</DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="last">{t('mx.x.rankLast', lang)}</DropdownMenuRadioItem>
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      )}

      <div className="flex flex-col gap-2 p-3">
        {results.map(r => (r.meta && (r.meta.partial || r.meta.note))
          ? <MetricResultNotice key={`n-${r.item.id}`} meta={{ ...r.meta, truncated: false }} prefix={results.length > 1 ? r.item.id : undefined} className="mb-0" />
          : null)}
        {errors.map(r => (
          <div key={`e-${r.item.id}`} role="alert" className="flex flex-wrap items-center gap-2 rounded-md border border-status-critical-border bg-status-critical-bg px-3 py-2 text-sm">
            <b className="text-status-critical">{results.length > 1 ? `${r.item.id}: ` : ''}{runErrorTitle(r.error!, sourceOverride ?? 'VictoriaMetrics', lang)}</b>
            <span className="min-w-0 flex-1 break-words">{r.error!.message}</span>
            <Button type="button" variant="outline" size="xs" onClick={r.refetch}><RotateCw aria-hidden="true" />{t('mx.x.retry', lang)}</Button>
          </div>
        ))}

        {prior && rows.length > 0 && <CompareLine prior={prior} rows={rows} priorRows={priorRows} unit={unitText(mainUnit)} />}
        {strip}
        {results.length === 0 ? (
          <Empty compact icon={null} title={t('mx.x.noQuery', lang)}>{emptyHint}</Empty>
        ) : model.viz === 'heatmap' ? (
          <HeatmapBody state={heatmap} onSwitch={onSwitchToBucket} />
        ) : formulaOnly ? null : model.viz === 'table' ? (
          <SeriesTable rows={rows} unit={unitText(mainUnit)} loading={loading} />
        ) : model.viz === 'stat' ? (
          <StatGrid rows={rows} unit={unitText(mainUnit)} loading={loading} />
        ) : (
          <Suspense fallback={<Spinner />}>
            <div className={fetching && !loading ? 'opacity-60 transition-opacity' : undefined}>
              <CorePanelMulti title={uiT('ui.m.result')} height={240} storageKey="metrics-explorer:main" legendDefaultOpen
                legendTotal={rawGaugesOnly(model, main.map(r => r.item.id)) ? false : undefined}
                onZoom={onZoom} onZoomReset={onZoomReset}
                viz={model.viz === 'stacked' ? 'stacked' : model.viz === 'area' ? 'area' : 'line'}
                loading={loading && rows.length === 0}
                emptyReason={!loading && errors.length === 0 && rows.length === 0 ? t('mx.x.noSeries', lang) : undefined}
                emptyHint={t('mx.x.widenRelax', lang)}
                unit={mainUnit} logScale={logScale} thresholds={thresholds} regions={regions} ghostItems={ghosts}
                onBucketClick={rows.length > 0 ? onPoint : undefined} bucketClickHint="" note={rows.length > 0 && onPoint ? t('mxChart.pointHint', lang) : null}
                items={rows.map(r => ({ series: [r.series], name: r.legend }))} />
            </div>
          </Suspense>
        )}

        {model.viz !== 'heatmap' && formulas.map(f => {
          const frows = resultRows([{ id: f.item.id, legend: f.item.legend, by: f.item.by, series: f.series }]);
          const u = chartUnit(unitFor(f.item.id));
          return (
            <div key={f.item.id} className="flex flex-col gap-1">
              <p className="text-xs"><span className="font-mono font-semibold">ƒ {f.item.id}</span> <span className="text-muted-foreground">{f.item.refs?.join(', ')} {t('mx.x.over', lang)}</span></p>
              {model.viz === 'table' ? <SeriesTable rows={frows} unit={unitText(u)} loading={f.loading} />
                : model.viz === 'stat' ? <StatGrid rows={frows} unit={unitText(u)} loading={f.loading} />
                  : (
                    <Suspense fallback={<Spinner />}>
                      <CorePanelMulti title={tf('mx.x.formula', lang, { id: f.item.id })} height={formulaOnly ? 240 : 160} storageKey={`metrics-explorer:formula:${f.item.id}`} onZoom={onZoom} onZoomReset={onZoomReset}
                        loading={f.loading && frows.length === 0} unit={u}
                        emptyReason={!f.loading && !f.error && frows.length === 0 ? t('mx.x.formulaNoSeries', lang) : undefined}
                        emptyHint={t('mx.x.formulaHint', lang)}
                        items={frows.map(r => ({ series: [r.series], name: r.legend, dashed: true }))} />
                    </Suspense>
                  )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

function CompareLine({ prior, rows, priorRows, unit }: {
  prior: NonNullable<ResultPanelProps['prior']>; rows: MxSeriesRow[]; priorRows: MxSeriesRow[]; unit?: string;
}) {
  const lang = useLang();
  const when = t(`mxChart.when.${prior.mode}`, lang);
  const failed = prior.results.find(r => r.error)?.error;
  const c = compareRows(rows, priorRows);
  const text = () => {
    if (failed) return tf('mxChart.cmp.error', lang, { when, message: failed.message });
    if (prior.results.some(r => r.loading)) return t('mxTile.loading', lang);
    if (!c) return tf('mxChart.cmp.none', lang, { when });
    const v = { when, now: fmtSmart(c.now, unit), then: fmtSmart(c.then, unit), name: c.legend, pct: c.pct === null ? '' : fmtPctLang(Math.abs(c.pct), lang) };
    const dir = c.pct === null ? 'fromZero' : Math.abs(c.pct) < 1 ? 'same' : c.pct > 0 ? 'up' : 'down';
    return `${rows.length > 1 ? `${tf('mxChart.cmp.most', lang, v)} ` : ''}${tf(`mxChart.cmp.${dir}`, lang, v)}`;
  };
  return <p role="status" className="text-sm" data-testid="mx-compare">{text()}</p>;
}

function HeatmapBody({ state, onSwitch }: { state: HeatmapState; onSwitch?(name: string): void }) {
  const lang = useLang();
  if (state.blocked) {
    return (
      <Empty compact icon={null} title={t('mx.x.heatNeeds', lang)}
        action={state.blocked.sibling && onSwitch
          ? <Button type="button" variant="outline" size="sm" onClick={() => onSwitch(state.blocked!.sibling!)}>{tf('mx.x.goMetric', lang, { m: state.blocked.sibling })}</Button>
          : undefined}>
        {state.blocked.reason}
      </Empty>
    );
  }
  if (state.loading && !state.data) return <Spinner label={t('mx.x.heatLoading', lang)} />;
  if (state.error) return <Empty compact icon={null} title={t('mx.x.heatFail', lang)}>{state.error}</Empty>;
  if (!state.data) return <Empty compact icon={null} title={t('mx.x.noBuckets', lang)}>{state.note || t('mx.x.widenRelaxDot', lang)}</Empty>;
  return (
    <div className="flex flex-col gap-1">
      <LatencyHeatmap data={state.data} />
      {state.note && <p className="text-xs text-muted-foreground">{state.note}</p>}
    </div>
  );
}

const TABLE_COLS = (lang: Lang): ColumnDef<MxSeriesRow>[] => [
  { id: 'legend', label: t('mx.x.cSeries', lang), width: 360, minWidth: 160, flex: true, priority: 1, sortValue: r => r.legend },
  { id: 'last', label: t('mx.x.cLast', lang), width: 110, minWidth: 80, numeric: true, priority: 1, sortValue: r => r.last ?? -Infinity },
  { id: 'min', label: 'Min', width: 110, minWidth: 80, numeric: true, priority: 2, sortValue: r => r.min ?? -Infinity },
  { id: 'max', label: t('mx.x.cMax', lang), width: 110, minWidth: 80, numeric: true, priority: 2, sortValue: r => r.max ?? -Infinity },
  { id: 'avg', label: t('mx.x.cOrt', lang), width: 110, minWidth: 80, numeric: true, priority: 2, sortValue: r => r.avg ?? -Infinity },
];

function SeriesTable({ rows, unit, loading }: { rows: MxSeriesRow[]; unit?: string; loading: boolean }) {
  const lang = useLang();
  const columns = useMemo(() => TABLE_COLS(lang), [lang]);
  return (
    <DataTable<MxSeriesRow> storageKey="metrics-explorer-series" columns={columns} rows={rows} ariaLabel={t('mx.x.seriesAria', lang)}
      getRowKey={r => r.key}
      sort={{ initial: { id: 'avg', dir: 'desc' } }}
      state={loading ? { kind: 'loading' } : { kind: 'empty', message: t('mx.x.noSeries', lang) }}
      renderCell={(r, c) => (c.id === 'legend'
        ? <span className="font-mono" title={r.legend}>{r.legend}</span>
        : fmtSmart(r[c.id as 'last' | 'min' | 'max' | 'avg'], unit))} />
  );
}

function StatGrid({ rows, unit, loading }: { rows: MxSeriesRow[]; unit?: string; loading: boolean }) {
  const lang = useLang();
  if (loading && rows.length === 0) return <Spinner label={t('mx.x.loading', lang)} />;
  if (rows.length === 0) return <Empty compact icon={null} title={t('mx.x.noSeries', lang)}>{t('mx.x.widenRelaxDot', lang)}</Empty>;
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(12rem,1fr))] gap-2">
      {rows.map(r => (
        <div key={r.key} className="flex flex-col gap-1 rounded-md border p-3">
          <span className="truncate font-mono text-xs text-muted-foreground" title={r.legend}>{r.legend}</span>
          <span className="text-2xl font-semibold tabular-nums">{fmtSmart(r.last, unit)}</span>
          <span className="text-xs text-muted-foreground tabular-nums">{t('mx.x.lastAvg', lang)} {fmtSmart(r.avg, unit)}</span>
        </div>
      ))}
    </div>
  );
}
