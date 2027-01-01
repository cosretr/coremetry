// pages/metrics/QueryTab — v0.10.1863 (Metrics Explorer Faz 2 dilim 2.3;
// mockup görünüm 1). Sorgu sekmesi: Builder ⇄ MetricsQL, sorgu satırları
// (coremetry/metrics/QueryRow, FormulaRow), "+ Sorgu / + Formül", üretilen
// MetricsQL (ikinci düzey), sonuç kartı.
//
// Builder YAZDIKÇA çalışır (300 ms; Çalıştır düğmesi yok); kod kipi
// Çalıştır'la. Model URL'de (`?mx=`), sayfa yazar; burada yerel durum yok
// (taslak kod metni hariç).
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link2 } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { AddToDashboardDialog, FormulaRow, QueryRow, type QueryRowScope } from '@/components/coremetry/metrics';
import { api } from '@/lib/api';
import { toast } from '@/lib/toast';
import { useDebouncedValue } from '@/lib/perf/useDebouncedValue';
import type { MetricsCapabilities } from '@/lib/types';
import {
  blankMxFormula, blankMxQuery, kindOf, nextMxFormulaId, nextMxLetter, MX_MAX_QUERIES,
  type MxModel, type MxQuery, type MxSrc,
} from '@/lib/metricsExplorer/model';
import { planRun, parseRunError } from '@/lib/metricsExplorer/run';
import { unsubstitutePos } from '@/lib/metricsExplorer/compile';
import { parseBuilderForm } from '@/lib/metricsExplorer/parse';
import { bucketSibling, chartUnit, unitText, sourceLabel } from '@/lib/metricsExplorer/result';
import { panelsFromModel } from '@/lib/metricsExplorer/panels';
import { METRICS_HISTORY_KEY, useMetricsRun, type RunResult } from './useMetricsRun';
import { HistoryTable } from './HistoryTable';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { ResultPanel, type HeatmapState } from './ResultPanel';
import { CodePanel } from './CodePanel';
import { ChartTools, PointStrip } from './ChartTools';
import { CHART_URL } from './chartUrl';
import { compareOffsetNs } from '@/lib/chart/compareParam';
import { useServiceDeploys } from '@/lib/queries/services';
import { useUrlParams } from '@/lib/urlParams';
import { t, tf, useLang, uiT } from '@/lib/i18n';
import { pointPivot, pointWindow } from '@/lib/metricsExplorer/pointPivot';
import { SpikeOffer, WhyStrip, type Spike } from './WhyStrip';
import { findJumpIn } from '@/lib/metricsExplorer/jump';
import { NearPanel } from './NearPanel';
import { RecentMenu } from './RecentMenu';
import { explainQuery } from '@/lib/metricsExplorer/explain';
import { useContentWidth } from '@/lib/useContentWidth';
import { LazyMount } from '@/components/LazyMount';
import { histogramResultToHeatmap } from '@/components/dashboard/histogramHeatmap';
import { serverText } from '@/lib/serverText';

export interface QueryTabProps {
  model: MxModel;
  /** `push` = tek tıkla sorgu değişimi, yeni geçmiş adımı. */
  onModel(next: MxModel, opts?: { push?: boolean }): void;
  from: number;
  to: number;
  /** Bağlam çubuğunun cluster seçimi ('' = yok). */
  cluster: string;
  caps?: MetricsCapabilities;
  canEdit: boolean;
}

const HISTORY_SETTLE_MS = 5_000;
let panelSeq = 0;
const newPanelId = () => `mx${Date.now().toString(36)}${(panelSeq++).toString(36)}`;

export function QueryTab({ model, onModel, from, to, cluster, caps, canEdit }: QueryTabProps) {
  const lang = useLang();
  const [dashOpen, setDashOpen] = useState(false);
  const [chart, setChart] = useUrlParams(CHART_URL);
  const { handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  const rangeSec = Math.max(1, (to - from) / 1e9);
  const set = (p: Partial<MxModel>) => onModel({ ...model, ...p });
  const setQuery = (id: string, q: MxQuery) => set({ queries: model.queries.map(x => (x.id === id ? q : x)) });
  // Tek tıkla başka sorguya geçiş: tarayıcı Geri önceki sorguya döner.
  const go = (p: Partial<MxModel>) => onModel({ ...model, ...p }, { push: true });
  const goQuery = (id: string, q: MxQuery) => go({ queries: model.queries.map(x => (x.id === id ? q : x)) });

  // Kapsam (S6): bağlam çubuğunun cluster'ı, çip ✕ ile bu görünümde kapanır.
  const scopeSupported = caps ? caps.clusterScope.promql : true;
  const scopeOn = !!cluster && !model.scopeOff && scopeSupported;
  const scopeLabel = caps?.clusterScope.label || 'cluster';
  const scope: QueryRowScope | null = scopeOn ? { label: scopeLabel, value: cluster } : null;

  // Builder yazdıkça çalışır: 300 ms debounce (audit §4).
  const debounced = useDebouncedValue(model, model.mode === 'builder' ? 300 : 0);
  const width = useContentWidth();
  const plan = useMemo(() => planRun(debounced, rangeSec, width), [debounced, rangeSec, width]);
  const thanosAllowed = canEdit;
  const rawResults = useMetricsRun({ plan, from, to, cluster: scopeOn || plan.src === 'thanos' ? cluster : '', thanosAllowed });

  // Kıyas: aynı plan, kaydırılmış pencere; kapalıyken sorgu yok.
  const offsetNs = compareOffsetNs(chart.compare, from, to);
  const priorPlan = useMemo(() => (offsetNs ? plan : { ...plan, items: [] }), [plan, offsetNs]);
  const priorResults = useMetricsRun({ plan: priorPlan, from: from - offsetNs, to: to - offsetNs, cluster: scopeOn || plan.src === 'thanos' ? cluster : '', thanosAllowed });

  // Kod kipi: hatalı koşuda SON BAŞARILI sonuç ekranda kalır (mockup görünüm 2).
  const lastGood = useRef<RunResult | null>(null);
  const code0 = model.mode === 'code' ? rawResults[0] : undefined;
  if (code0?.series && !code0.error) lastGood.current = code0;
  const results = code0?.error && lastGood.current
    ? [{ ...code0, series: lastGood.current.series, meta: lastGood.current.meta }]
    : rawResults;

  // Geçmiş (S9): yalnız operatörün ÇALIŞTIRDIĞI koşu kaydedilir (yenileme
  // saati değil); cevabı gelince bir kez POST, sonra liste tazelenir.
  const qc = useQueryClient();
  const pending = useRef<{ text: string; after: number } | null>(null);
  useEffect(() => {
    const r = code0;
    const p = pending.current;
    if (!r || !p || r.item.text !== p.text || r.loading || r.fetching || r.updatedAt < p.after) return;
    pending.current = null;
    api.metricsHistoryAdd({
      q: r.item.text, ...(scopeOn ? { cluster } : {}),
      status: r.error ? 'error' : 'ok', series: r.series?.length ?? 0, durationMs: r.meta?.tookMs ?? 0,
      ...(r.error?.line ? { line: r.error.line, col: r.error.col } : {}),
    }).then(() => qc.invalidateQueries({ queryKey: METRICS_HISTORY_KEY }), () => { /* geçmiş yazılamadı: sorgu sonucu etkilenmez */ });
  }, [code0, scopeOn, cluster, qc]);
  // Builder yazdıkça koştuğu için ara haller kaydedilmez: sorgu cevap verip
  // 5 sn değişmeden durunca bir kez.
  const kept = useRef('');
  const settled = model.mode === 'builder' ? rawResults.find(r => r.item.kind === 'metric') : undefined;
  const settledText = settled?.series && !settled.error && !settled.fetching ? settled.item.text : '';
  useEffect(() => {
    if (!settledText || kept.current === settledText) return;
    const timer = setTimeout(() => {
      kept.current = settledText;
      api.metricsHistoryAdd({
        q: settledText, ...(scopeOn ? { cluster } : {}),
        status: 'ok', series: settled?.series?.length ?? 0, durationMs: settled?.meta?.tookMs ?? 0,
      }).then(() => qc.invalidateQueries({ queryKey: METRICS_HISTORY_KEY }), () => { /* geçmiş yazılamadı: sorgu sonucu etkilenmez */ });
    }, HISTORY_SETTLE_MS);
    return () => clearTimeout(timer);
  }, [settledText]); // eslint-disable-line react-hooks/exhaustive-deps -- yalnız sorgu metni değişince; yenileme saati kayıt üretmez
  const runCode = (code: string) => {
    pending.current = { text: code.trim(), after: Date.now() };
    // Aynı metin: önbellekteki cevap yerine YENİDEN koş (Çalıştır = taze sonuç).
    if (model.mode === 'code' && code.trim() === model.code.trim() && rawResults[0]) rawResults[0].refetch();
    else go({ mode: 'code', code });
  };
  const toBuilder = (text: string) => {
    const r = parseBuilderForm(text);
    if (!r.ok) { toast.error(r.reason); return; }
    go({ mode: 'builder', queries: [{ ...r.query, id: 'A' }] });
    if (r.notes.length) toast.info(r.notes.join(' · '));
  };
  // Son sorgular: builder biçimindeyse builder'da, değilse kod kipinde açılır.
  const openRecent = (text: string) => (parseBuilderForm(text).ok ? toBuilder(text) : runCode(text));
  const codeErrPos = code0?.error?.pos !== undefined && model.mode === 'code'
    ? unsubstitutePos(model.code.trim(), plan.stepSec, code0.error.pos) : undefined;

  // Isı haritası ve kırılım: builder'ın ilk görünür metrik satırı; histogram değilse nedenli boş durum.
  const firstQ = model.mode === 'builder' ? model.queries.find(q => q.kind === 'metric' && !q.hidden && q.metric) : undefined;
  const heatKind = firstQ ? (firstQ.metricKind ?? kindOf(firstQ.metric).kind) : undefined;
  const heatOn = model.viz === 'heatmap' && !!firstQ && heatKind === 'histogram';
  const heatStep = Math.max(1, Math.round(rangeSec / 80));
  const heat = useQuery({
    queryKey: ['mx-heat', firstQ?.metric ?? '', JSON.stringify(firstQ?.filters ?? []), from, to, heatStep, scopeOn ? cluster : ''] as const,
    queryFn: ({ signal }) => api.metricHistogram({
      name: firstQ!.metric,
      filters: firstQ!.filters.length ? JSON.stringify(firstQ!.filters.map(f => ({ k: f.k, op: f.op, v: [f.v] }))) : undefined,
      from, to, step: heatStep, ...(scopeOn ? { cluster } : {}),
    }, signal),
    enabled: heatOn && from > 0,
    staleTime: 30_000,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const heatmap: HeatmapState = model.mode === 'code'
    ? { loading: false, blocked: { reason: t('mx.x.heatBuilder', lang) } }
    : !firstQ
      ? { loading: false, blocked: { reason: t('mx.x.pickFirst', lang) } }
      : heatKind !== 'histogram'
        ? {
          loading: false,
          blocked: {
            reason: tf('mx.x.heatWrong', lang, { what: t(heatKind === 'counter' ? 'mx.x.aCounter' : heatKind === 'gauge' ? 'mx.x.aGauge' : 'mx.x.notHist', lang) }),
            ...(bucketSibling(firstQ.metric) ? { sibling: bucketSibling(firstQ.metric)! } : {}),
          },
        }
        : {
          loading: heat.isLoading,
          data: heat.data ? histogramResultToHeatmap(heat.data, firstQ.unit) : heat.isSuccess ? null : undefined,
          error: heat.error ? parseRunError(heat.error).message : null,
          note: serverText(heat.data?.note, heat.data?.meta?.noteMsg, lang) ?? null,
        };

  const switchToBucket = (name: string) => {
    if (!firstQ) return;
    goQuery(firstQ.id, { ...firstQ, metric: name, metricKind: 'histogram', kindEstimated: true, fn: 'p95', agg: 'sum' });
  };

  // Tıklanan an: süzgeçler ilk görünür metrik sorgusundan; kod kipinde metin
  // builder'a çevrilebiliyorsa ondan. Sorgu ya da aralık değişince kapanır.
  const pivotQ = useMemo(() => {
    if (model.mode === 'builder') return firstQ;
    const r = parseBuilderForm(model.code);
    return r.ok ? r.query : undefined;
  }, [model.mode, model.code, firstQ]);
  const explained = (model.mode === 'builder' ? model.queries.filter(q => !q.hidden) : pivotQ ? [pivotQ] : [])
    .map(q => ({ id: q.id, steps: explainQuery(q, plan.stepSec, lang) })).filter(x => x.steps.length > 0);
  const [point, setPoint] = useState<{ fromNs: number; toNs: number; sig: string } | null>(null);
  const pointSig = `${plan.items.map(i => i.query).join('\n')}|${plan.stepSec}|${cluster}`;
  const picked = point?.sig === pointSig ? point : null;
  // Ani artış: bölünmemiş, tek çizgili ilk sorguda; verisi zaten ekranda.
  const spikeRun = pivotQ && pivotQ.by.length === 0 && pivotQ.agg !== 'none'
    ? rawResults.find(r => r.item.id === (model.mode === 'builder' ? pivotQ.id : 'code')) : undefined;
  const spikeSeries = spikeRun?.series?.length === 1 ? spikeRun.series[0] : undefined;
  const spike = useMemo<Spike | null>(() => {
    const pts = spikeSeries?.points ?? [];
    const j = findJumpIn(pts.map(p => (Number.isFinite(p.value) ? p.value : null)));
    return j && { startSec: pts[j.start].time / 1e9, endSec: pts[j.end].time / 1e9, before: j.before, after: j.after };
  }, [spikeSeries]);
  const spikeUnit = unitText(chartUnit(spikeRun?.item.unit));
  const [asked, setAsked] = useState<{ spike: Spike; sig: string } | null>(null);
  const why = asked?.sig === pointSig ? asked.spike : null;
  const service = pivotQ?.filters.find(f => f.k === 'service_name' && f.op === '=')?.v ?? '';
  const deploys = useServiceDeploys(chart.mdep ? service : '', from, to);
  const deploysUnread = chart.mdep ? unreadParts([[t('svc.unread.deploys', lang), deploys]], lang) : null;
  const regions = useMemo(() => {
    // Sıfır genişlikli bölge çizilmez (overlays clampRegion): işaret ekranın ~2 px'i kadar.
    const width = rangeSec / 400;
    const out = (chart.mdep ? deploys.data ?? [] : []).map(d => ({ fromSec: d.timeUnixNs / 1e9, toSec: d.timeUnixNs / 1e9 + width, color: 'var(--text2)', subtle: true, label: d.version }));
    return [...out, ...(why ? [{ fromSec: why.startSec, toSec: why.endSec, color: 'var(--warn)', subtle: true }] : []), ...(picked ? [{ fromSec: picked.fromNs / 1e9, toSec: picked.toNs / 1e9, color: 'var(--accent)', subtle: true }] : [])];
  }, [chart.mdep, deploys.data, picked, why, rangeSec]);

  const metricRows = model.queries.filter(q => q.kind === 'metric');
  const canAdd = metricRows.length < MX_MAX_QUERIES && nextMxLetter(model.queries) !== null;
  const generated = model.mode === 'builder' ? plan.items.filter(i => i.kind !== 'code') : [];
  const codeErr = code0?.error ?? null;
  const scopeChipCode = cluster && !model.scopeOff ? (
    scopeSupported ? (
      <span className="inline-flex h-6 items-center gap-1 rounded-md border border-dashed bg-muted px-1.5 font-mono text-xs" title={t('mx.x.scopeSeparate', lang)}>
        <span className="font-sans text-[10px] uppercase text-muted-foreground">{t('mx.x.scopeWord', lang)}</span>{scopeLabel} = {cluster}
        <Button type="button" variant="ghost" size="icon-xs" className="size-4" aria-label={t('mx.x.scopeRemove', lang)} onClick={() => set({ scopeOff: true })}>✕</Button>
      </span>
    ) : <span className="text-xs text-muted-foreground">{tf('mx.x.scopeNA', lang, { r: serverText(caps?.clusterScope.reason, caps?.clusterScope.reasonMsg, lang) || t('mx.x.srcNoSupport', lang) })}</span>
  ) : null;

  const share = () => {
    void navigator.clipboard?.writeText(window.location.href).then(
      () => toast.success(t('mx.x.linkCopied', lang)),
      () => toast.error(t('mx.x.linkFail', lang)));
  };

  return (
    <div className="flex flex-col gap-3">
      <section aria-label={t('mx.x.cQuery', lang)} className="rounded-lg border bg-card px-3 py-2">
        <div className="flex flex-wrap items-center gap-2 pb-2">
          <SegmentedControl<'builder' | 'code'> size="sm" aria-label={t('mx.x.queryMode', lang)} value={model.mode}
            onChange={mode => {
              // Builder → kod her zaman: görünür sorguların derlenmiş metni taşınır.
              if (mode === 'code' && !model.code.trim() && generated.length) set({ mode, code: generated[0].text });
              else set({ mode });
            }}
            options={[{ value: 'builder', label: uiT('ui.m.builder') }, { value: 'code', label: 'MetricsQL' }]} />
          <span className="flex-1" />
          <RecentMenu onOpen={openRecent} />
          <Button type="button" variant="outline" size="sm" onClick={() => setDashOpen(true)} disabled={!canEdit}
            title={canEdit ? undefined : t('mx.x.dashRole', lang)}>{uiT('ui.m.addToDashboard')}</Button>
          <Button type="button" variant="outline" size="sm" onClick={share}><Link2 aria-hidden="true" />{uiT('ui.m.share')}</Button>
        </div>

        {model.mode === 'builder' ? (
          <>
            {model.queries.map(q => (q.kind === 'metric' ? (
              <QueryRow key={q.id} query={q} onChange={n => setQuery(q.id, n)} scope={scope}
                onScopeOff={() => set({ scopeOff: true })} cluster={scopeOn ? cluster : undefined}
                onDuplicate={canAdd ? () => {
                  const id = nextMxLetter(model.queries);
                  if (id) set({ queries: [...model.queries, { ...q, id }] });
                } : undefined}
                onRemove={model.queries.length > 1 ? () => set({ queries: model.queries.filter(x => x.id !== q.id) }) : undefined} />
            ) : (
              <FormulaRow key={q.id} query={q} queries={model.queries} onChange={n => setQuery(q.id, n)}
                onRemove={() => set({ queries: model.queries.filter(x => x.id !== q.id) })} />
            )))}
            <div className="flex flex-wrap items-center gap-2 pt-2">
              <Button type="button" variant="ghost" size="xs" disabled={!canAdd}
                onClick={() => { const id = nextMxLetter(model.queries); if (id) set({ queries: [...model.queries, blankMxQuery(id)] }); }}>{uiT('ui.m.query2')}</Button>
              <Button type="button" variant="ghost" size="xs"
                onClick={() => set({ queries: [...model.queries, blankMxFormula(nextMxFormulaId(model.queries))] })}>{uiT('ui.m.formula')}</Button>
              {model.scopeOff && cluster && (
                <Button type="button" variant="link" size="xs" className="h-auto px-0" onClick={() => set({ scopeOff: false })}>
                  {tf('mx.x.scopeBack', lang, { c: cluster })}
                </Button>
              )}
              <span className="flex-1" />
              <span className="text-xs text-muted-foreground">{uiT('ui.m.runsAsYouType')}</span>
            </div>
            {generated.length > 0 && (
              <details className="mt-2 border-t pt-2 text-xs">
                <summary className="cursor-pointer text-muted-foreground">{uiT('ui.m.generatedMetricsql')}</summary>
                {generated.map(g => (
                  <div key={g.id} className="mt-1 flex flex-col gap-1">
                    <pre className="m-0 overflow-x-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap break-all"><b>{g.id}</b>  {g.text}</pre>
                  </div>
                ))}
                <Button type="button" variant="link" size="xs" className="h-auto px-0"
                  onClick={() => go({ mode: 'code', code: generated[0].text })}>{t('mx.x.openMql', lang)}</Button>
              </details>
            )}
          </>
        ) : (
          <CodePanel code={model.code} src={model.src} caps={caps} canThanos={canEdit} thanosCluster={cluster}
            onRun={runCode} onSrc={(src: MxSrc) => set({ src })} error={codeErr} errorPos={codeErrPos} scopeChip={scopeChipCode}
            cluster={scopeOn ? cluster : undefined}
            onToBuilder={(q, notes) => {
              go({ mode: 'builder', queries: [{ ...q, id: 'A' }] });
              if (notes.length) toast.info(notes.join(' · '));
            }} />
        )}
        {explained.length > 0 && (
          <details className="mt-2 border-t pt-2 text-xs">
            <summary className="cursor-pointer text-muted-foreground">{t('mxExplain.title', lang)}</summary>
            {explained.map(({ id, steps }) => (
              <ol key={id} className="m-0 mt-1 list-decimal pl-5 text-sm" aria-label={id}>{steps.map(s => <li key={s}>{s}</li>)}</ol>
            ))}
          </details>
        )}
      </section>

      <ResultPanel model={model} results={results} stepSec={plan.stepSec}
        onModel={p => set(p)} heatmap={heatmap} onSwitchToBucket={switchToBucket}
        traceReason={model.mode === 'code' ? (serverText(caps?.features.queryTrace?.reason, caps?.features.queryTrace?.reasonMsg, lang) ?? t('mx.x.noTrace', lang)) : undefined}
        sourceOverride={plan.src === 'thanos' ? `Thanos · ${cluster}` : caps ? sourceLabel(caps.source) : undefined}
        emptyHint={model.mode === 'code' ? t('mx.x.hintCode', lang) : t('mx.x.hintBuild', lang)}
        logScale={chart.mlog} threshold={chart.mthr} regions={regions}
        prior={offsetNs ? { mode: chart.compare, offsetNs, results: priorResults } : undefined}
        tools={<ChartTools value={chart} onChange={setChart} unit={plan.items.length === 1 ? plan.items[0].unit : undefined}
          deploysOff={service ? '' : t('mxChart.deploysOff', lang)} />}
        onPoint={(a, b) => setPoint({ ...pointWindow(a, b, plan.stepSec, pivotQ?.fn), sig: pointSig })}
        strip={<>
          {deploysUnread && <QueryErrorInline {...deploysUnread} />}
          {why && pivotQ
            ? <WhyStrip query={pivotQ} spike={why} stepSec={plan.stepSec} cluster={scopeOn ? cluster : ''} scopeLabel={scopeLabel} unit={spikeUnit}
              onQuery={n => (model.mode === 'builder' ? goQuery(n.id, n) : go({ mode: 'builder', queries: [{ ...n, id: 'A' }] }))} onClose={() => setAsked(null)} />
            : spike && <SpikeOffer spike={spike} unit={spikeUnit} onAsk={() => setAsked({ spike, sig: pointSig })} />}
          {picked && <PointStrip window={picked} pivot={pointPivot(pivotQ, picked, scopeOn ? cluster : '', scopeLabel)} onClose={() => setPoint(null)} />}
        </>}
        unitFor={id => plan.items.find(i => i.id === id)?.unit} onZoom={handleZoom} onZoomReset={handleZoomReset} />

      {firstQ && (
        <LazyMount minHeight={200} rootMargin="0px">
          <NearPanel query={firstQ} onQuery={n => goQuery(firstQ.id, n)} from={from} to={to}
            cluster={scopeOn ? cluster : undefined} scopeLabel={scopeLabel} />
        </LazyMount>
      )}

      {model.mode === 'code' && (
        <HistoryTable onRun={runCode} onEdit={q => go({ mode: 'code', code: q })} onBuilder={toBuilder} />
      )}

      <AddToDashboardDialog open={dashOpen} onOpenChange={setDashOpen}
        buildPanels={() => panelsFromModel(model, rangeSec, newPanelId)} />
    </div>
  );
}
