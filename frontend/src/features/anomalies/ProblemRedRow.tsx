// ProblemRedRow — v0.10.2512 (operatör 2026-11-30: "Problem sayfasında süre
// uzaması, hata artışı, failure rate konuları da olsun gösterimlerde";
// "Endpoint sayfasındaki grafikler de — varsa VictoriaMetrics route'una göre,
// yoksa span'lerden"). Ana ölçüm grafiğinin altında servisin (ya da Problem'in
// adlandırdığı uç noktanın) üç istek sinyali: yanıt süresi, hata oranı, istek
// hızı — ana grafik zaten hangisiyse o tekrar çizilmez (iki ya da üç eşit
// küçük grafik, tek satır).
//
// Veri ve kaynak seçimi servis / uç nokta sayfasınınkiyle AYNI: useServiceRed /
// useEndpointRed (features/entityTrio/data, pickRedSrc kuralı — aile biliniyor ve
// metrik seri döndürüyorsa VictoriaMetrics route [+ yöntem] süzgeciyle, değilse
// span; RPC / mesajlaşma girişi her zaman span). Kaynak ve nedeni sayfalardaki
// metinle (trio.src.*) yazılır; span'den gelen hata oranı kesin okunmasın.
// Bu modül Problem detayından tembel yüklenir; satır yalnız kapsam varken
// (problemRedScope) mount edilir — başka türde istek atılmaz.
import { lazy, Suspense, useMemo } from 'react';
import { Spinner } from '@/components/Spinner';
import { t, tf, useLang } from '@/lib/i18n';
import { useServiceRed, useEndpointRed } from '@/features/entityTrio/data';
import { fmtStdClock } from '@/lib/problemStandardView';
import type { ProblemStandard } from '@/lib/types';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { ReadFailed } from '@/components/coremetry/problems/ProblemTopCard';
import { Sect } from './detailSections';
import { useRetryFailed } from './useRetryFailed';
import { failedCaption, redSeriesState, redSourceNote, type RedScope, type RedSignal } from './problemRedScope';

const CorePanelMultiLazy = lazy(() => import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export default function ProblemRedRow({ scope, window: win, problemFromNs, problemToNs, std }: {
  scope: RedScope;
  /** Ana grafikle aynı pencere (ns). */
  window: { fromNs: number; toNs: number };
  problemFromNs: number;
  problemToNs: number;
  std?: ProblemStandard | null;
}) {
  const lang = useLang();
  const w = useMemo(() => ({
    from: win.fromNs, to: win.toNs, env: '', windowSec: Math.max(60, Math.round((win.toNs - win.fromNs) / 1e9)),
    range: { preset: 'custom' as const, fromMs: Math.floor(win.fromNs / 1e6), toMs: Math.ceil(win.toNs / 1e6) },
  }), [win.fromNs, win.toNs]);
  const key = useMemo(() => (scope.ep ? { service: scope.service, method: scope.ep.method, path: scope.ep.path, ...(scope.ep.entry ? { entry: scope.ep.entry } : {}) } : null),
    [scope.service, scope.ep]);
  const svc = useServiceRed(scope.service, '', w, !key);
  const ep = useEndpointRed(key, '', w);
  const red = key ? ep : svc;
  const state = redSeriesState(red);
  const retry = useRetryFailed();
  const regions = useMemo<ChartTimeRegion[]>(() => [{ fromSec: Math.floor(problemFromNs / 1e9), toSec: Math.ceil(problemToNs / 1e9), color: 'var(--text3)', subtle: true }],
    [problemFromNs, problemToNs]);
  const xRange = useMemo(() => ({ from: w.from / 1e9, to: w.to / 1e9 }), [w.from, w.to]);
  const signals = (['latency', 'errors', 'rate'] as RedSignal[]).filter(s => s !== scope.main);
  const loading = state === 'pending';
  const empty = state === 'nometric' ? t('pd.red.none', lang) : undefined;
  const scopeText = key ? tf('pd.red.scopeEp', lang, { s: [scope.ep!.method, scope.ep!.path].filter(Boolean).join(' ') }) : tf('pd.red.scopeSvc', lang, { s: scope.service });
  // v0.10.2515 — yanıt süresi Problem cümlesinin istatistiğiyle (medyan → p50); kaynak o
  // istatistiği vermiyorsa (RED serisinde yalnız p50 / p95) p95 ve başlık bunu söyler.
  const latSpec = scope.stat === 'p50'
    ? { title: tf('pd.red.rt', lang, { stat: 'p50' }), unit: 'ms', items: [{ name: 'p50', role: 'data' as const, series: red.p50 }] }
    : { title: scope.stat ? tf('pd.red.rtStat', lang, { stat: 'p95', why: tf('pd.red.rtNoStat', lang, { stat: scope.stat }) }) : tf('pd.red.rt', lang, { stat: 'p95' }),
      unit: 'ms', items: [{ name: 'p95', role: 'data' as const, series: red.p95 }] };
  const chart = (s: RedSignal) => {
    const spec = s === 'latency'
      ? latSpec
      : s === 'errors'
        ? { title: t('pd.red.err', lang), unit: 'percent', items: [{ name: t('pd.red.err', lang), role: 'error' as const, series: red.errPct }] }
        : { title: t('pd.red.rate', lang), unit: 'reqps', items: [{ name: t('pd.red.rate', lang), role: 'data' as const, series: red.rps }] };
    const cap = s === 'errors' && !loading ? failedCaption(red, problemFromNs, problemToNs, lang) : '';
    return (
      <div key={s} data-testid={`pd-red-${s}`}>
        <Sect title={spec.title} sub={scopeText}>
          <Suspense fallback={<Spinner />}>
            <CorePanelMultiLazy title="" ariaLabel={spec.title} storageKey={`problem-red-${s}`} height={140} unit={spec.unit}
              zeroBase hideLegend loading={loading} emptyReason={empty}
              xRange={xRange} regions={regions} items={spec.items} bridgeNullRuns={s === 'latency' ? red.bridge : undefined} />
          </Suspense>
          {cap && <div className="pd-pivot-note" data-testid="pd-red-errcap">{cap}</div>}
        </Sect>
      </div>
    );
  };
  const route = key && !scope.ep!.entry ? [scope.ep!.method, scope.ep!.path].filter(Boolean).join(' ') : '';
  const note = [redSourceNote(red, std, lang, route), tf('pd.red.shadeS', lang, { t: fmtStdClock(problemFromNs) })].filter(Boolean).join(' ');
  if (state === 'error') return <div data-testid="pd-red-row"><ReadFailed text={t('pd.red.gap', lang)} onRetry={retry} /></div>;
  return (
    <div data-testid="pd-red-row" data-scope={key ? 'endpoint' : 'service'}>
      <div className={signals.length === 3 ? 'grid-3 gap-4' : 'grid-2 gap-4'}>
        {signals.map(chart)}
      </div>
      {!loading && <div className="pd-pivot-note" data-testid="pd-red-src">{note}</div>}
    </div>
  );
}
