import { useEffect } from 'react';

// routePrefetch — intent-prefetch of code-split route chunks (v0.8.6 Phase 0).
//
// When the pointer RESTS on an internal link for 150 ms (or it keeps focus that
// long), warm that route's lazy chunk during idle time so the click resolves
// instantly. CODE only: no API call, so no ES / ClickHouse query. The
// import specifiers below are the SAME ones App.tsx's lazy() uses, so Rollup
// emits one chunk per route and the prefetch warms exactly the chunk the route
// will load. Wired app-wide via a single delegated hover listener
// (usePrefetchOnHover) so NO nav/link markup changes — the canonical sidebar is
// left untouched.

// Pages reached by a link in the menu or a table row. Admin pages stay out.
const importers: Record<string, () => Promise<unknown>> = {
  '/services':   () => import('@/pages/Services'),
  '/service':    () => import('@/pages/Service'),
  '/traces':     () => import('@/pages/Traces'),
  '/trace':      () => import('@/pages/Trace'),
  '/metrics':    () => import('@/pages/Metrics'),
  '/logs':       () => import('@/pages/Logs'),
  // v0.8.224 — /topology retired (redirects to /service-map); warm the chunk the
  // route ACTUALLY loads. Both point at ServiceMap so the sidebar "Topology"
  // link (now → /service-map) prefetches the right chunk and the orphaned
  // Topology page drops out of the bundle.
  '/topology':   () => import('@/pages/ServiceMap'),
  '/service-map':() => import('@/pages/ServiceMap'),
  '/endpoints':  () => import('@/pages/Endpoints'),
  '/databases':  () => import('@/pages/Databases'),
  '/messaging':  () => import('@/pages/Messaging'),
  // v0.10.575 — çekmecedeki "Detay sayfası →" linkinin hover'ı bu chunk'ı ısıtır.
  '/messaging/topic': () => import('@/pages/MessagingTopic'),
  '/dashboards': () => import('@/pages/Dashboards'),
  '/explore':    () => import('@/pages/Explore'),
  '/inbox':      () => import('@/pages/Inbox'),
  // v0.8.513 (perf raporu #16) — triage/alerting rotaları eksikti:
  // Problems/Anomalies/Alerts/SLOs/Runbooks'a İLK tıklama chunk RTT'si
  // ödüyordu. Specifier'lar App.tsx'in lazy()'leriyle birebir.
  '/profiling':  () => import('@/pages/Profiling'),
  '/problems':   () => import('@/features/anomalies'),
  '/anomalies':  () => import('@/pages/Inbox'), // liste /inbox'a yönlenir
  '/now':        () => import('@/pages/Now'),
  '/rollouts':   () => import('@/pages/Rollouts'),
  '/clusters':   () => import('@/pages/Clusters'),
  '/hosts':      () => import('@/pages/Hosts'),
  '/external':   () => import('@/pages/External'),
  '/external/host': () => import('@/pages/ExternalHostDetail'),
  '/events':     () => import('@/pages/Events'),
  '/watchers':   () => import('@/pages/Watchers'),
  '/pod':        () => import('@/pages/Pod'),
  '/entity':     () => import('@/pages/EntityDetail'),
  '/endpoint':   () => import('@/pages/EndpointDetail'),
  '/database':   () => import('@/pages/DatabaseDetail'),
  '/dashboard':  () => import('@/pages/Dashboard'),
  '/alerts':     () => import('@/pages/Alerts'),
  '/slos':       () => import('@/pages/Slos'),
  '/runbooks':   () => import('@/pages/Runbooks'),
};

const warmed = new Set<string>();

// v0.10.2350 — grafik parçası (corePanelEntry → @grafana/data + uPlot). Sıcak
// rotaların grafikleri bunu React.lazy ile ayrıca ister; sayfa parçası gelip
// ilk grafik çizilene dek SERİ bir ikinci indirme bekleniyordu. Bilinen bir
// rotanın hover'ı onu da (bir kez) ısıtır; specifier lazy() ile birebir.
const CHART_KEY = '#chart';
const chartImporter = () => import('@/components/chart/corePanelEntry');

function warm(key: string, imp: () => Promise<unknown>): void {
  if (warmed.has(key)) return;
  warmed.add(key);
  const run = () => { imp().catch(() => warmed.delete(key)); };
  const ric = (window as unknown as { requestIdleCallback?: (cb: () => void, o?: { timeout: number }) => void }).requestIdleCallback;
  if (ric) ric(run, { timeout: 1000 });
  else window.setTimeout(run, 0);
}

// prefetchRoute warms one route's chunk (and the shared chart chunk), once,
// during idle. Safe to spam — the `warmed` guard makes repeats a no-op, and a
// failed prefetch is forgotten so a later real navigation still retries.
export function prefetchRoute(path: string): void {
  const key = path.split('?')[0].split('#')[0];
  const imp = importers[key];
  if (!imp) return;
  warm(key, imp);
  warm(CHART_KEY, chartImporter);
}

/** Bağlantı üstünde bu kadar durunca kod iner; üstünden geçmek indirmez. */
export const PREFETCH_DWELL_MS = 150;

// usePrefetchOnHover installs ONE delegated mouseover/focus listener. Moving to
// another element (or off the link) restarts / cancels the wait. Mount once
// (App.tsx).
export function usePrefetchOnHover(): void {
  useEffect(() => {
    let timer = 0;
    let current: Element | null = null;
    const onOver = (e: Event) => {
      const a = (e.target as Element | null)?.closest?.('a[href]') ?? null;
      if (a === current) return; // aynı bağlantının içindeki hareket sayacı bozmaz
      current = a;
      window.clearTimeout(timer);
      const href = a?.getAttribute('href');
      if (href?.startsWith('/')) timer = window.setTimeout(() => prefetchRoute(href), PREFETCH_DWELL_MS);
    };
    document.addEventListener('mouseover', onOver, { passive: true });
    document.addEventListener('focusin', onOver, { passive: true });
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('mouseover', onOver);
      document.removeEventListener('focusin', onOver);
    };
  }, []);
}
