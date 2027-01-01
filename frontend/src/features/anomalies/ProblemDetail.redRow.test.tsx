// @vitest-environment jsdom
//
// v0.10.2512 — operatör (2026-11-30): "Problem sayfasında süre uzaması, hata
// artışı, failure rate konuları da olsun gösterimlerde". Pin:
//   • istek satırı (yanıt süresi · hata oranı · istek hızı) servis öznesinde kapalı
//     "Teknik ayrıntı"dadır, ana grafiğin çizdiği sinyal tekrar çizilmez, uç nokta
//     kapsamı geçer; kapalıyken istek atılmaz;
//   • veritabanı / servissiz lag Problem'inde satır yok ve istek atılmaz;
//   • ilgili trace bağlantısı kapalı bölüm açılmadan görünür.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { Problem, ProblemStandard } from '@/lib/types';

const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return { lang: 'en' as 'en' | 'tr', std: null as unknown, events: null as unknown, calls: [] as string[], rows: [] as unknown[], wins: [] as unknown[], red: 'ok' };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    serviceOperations: async () => [],
    problemVerdicts: async () => ({ verdicts: [] }),
    servicesMetadata: async () => ({}),
    problemStandard: async () => m.std,
    problemEvents: async () => m.events,
    problemConversations: async () => [],
    problemNotes: async () => [],
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? ((..._a: unknown[]) => { m.calls.push(k); return Promise.resolve(null); }) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', email: 'op@x', role: 'admin' }, loading: false }),
}));
vi.mock('./ProblemInsightStrip', () => ({ ProblemInsightStrip: () => null }));
vi.mock('@/components/RootCausePanel', () => ({ RootCausePanel: () => null }));
vi.mock('./ExternalEvidencePanel', () => ({ ExternalEvidencePanel: () => null }));
vi.mock('@/components/AffectedEntitiesList', () => ({ AffectedEntitiesList: () => null }));
vi.mock('./ProblemLogEvidence', () => ({ ProblemLogEvidence: () => null }));
vi.mock('./ProblemNotifyPanel', () => ({ ProblemNotifyPanel: () => null }));
vi.mock('@/components/ProblemRunbookPanel', () => ({ ProblemRunbookPanel: () => null }));
vi.mock('@/components/ai/AIExplainButton', () => ({ AIExplainButton: () => null }));
vi.mock('@/components/ShareButton', () => ({ ShareButton: () => null }));
vi.mock('@/components/coremetry/anomalies/MLEventCourse', async () => {
  const { useEffect } = await import('react');
  return { MLEventCourse: ({ onRange }: { onRange?: (r: { fromNs: number; toNs: number } | null) => void }) => {
    useEffect(() => { onRange?.({ fromNs: 1e18, toNs: 1e18 + 3600e9 }); }, [onRange]);
    return <div data-testid="ml-event-course" />;
  } };
});
vi.mock('./AlertMetricChartSection', async () => {
  const { useEffect } = await import('react');
  return { AlertMetricChartSection: ({ onRange }: { onRange?: (r: { fromNs: number; toNs: number } | null) => void }) => {
    useEffect(() => { onRange?.({ fromNs: 2e18, toNs: 2e18 + 7200e9 }); }, [onRange]);
    return <div data-testid="alert-chart" />;
  } };
});
vi.mock('./ProblemRedRow', () => ({
  default: (props: { scope: unknown; window: unknown }) => { m.rows.push(props.scope); m.wins.push(props.window); return <div data-testid="pd-red-row-mock" />; },
}));

// Ana grafiğin istek okuması: bu dosya satırın kapsamını ölçer.
vi.mock('@/features/entityTrio/data', async (orig) => {
  const line = [{ groupKey: [], points: [{ time: 1e18, value: 3 }] }];
  const red = () => { const l = m.red === 'ok' ? line : []; return { state: m.red, rps: l, errPct: l, p50: l, p95: l, bridge: 0 }; };
  return { ...(await orig<typeof import('@/features/entityTrio/data')>()), useServiceRed: red, useEndpointRed: red };
});
vi.mock('@/components/chart/corePanelEntry', () => ({ CorePanelMulti: () => <div data-panel /> }));

import { AlertProblemDetail } from './ProblemDetail';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const at = (h: number, mi: number) => { const d = new Date(); d.setHours(h, mi, 0, 0); return d.getTime() * 1e6; };
const T = at(10, 20);
const baseStd = {
  kind: 'anomaly_auto', since: { startedAt: T, durationSec: 5 * 60, ongoing: true },
  evidence: { sentence: 'x', source: 'vm', sampled: false }, confidence: { level: 'high', gates: [] }, nextStep: { text: 'x' },
  impact: { primary: { text: '' }, known: false, floor: {} },
};

const rtProblem = { id: 'p-rt', ruleId: 'anomaly-auto:svc:payments', ruleName: 'ML · servis anomalisi', severity: 'critical', service: 'payments',
  metric: 'p50_ms', value: 1250, threshold: 375, status: 'open', description: '', startedAt: T } as Problem;
const rtStd = { ...baseStd, family: 'latency', subject: 'payments', headline: 'payments · POST /pay: yanıt süresi (medyan) normalde 375 ms, şimdi 1250 ms (3,3 kat).',
  headlineMsg: { k: 'h.mlEpRtMed', a: { svc: 'payments', op: 'POST /pay', n: '375 ms', v: '1,250 ms', x: '3.3' } } } as unknown as ProblemStandard;

const errProblem = { id: 'p-err', ruleId: 'anomaly-auto:svc:payments', ruleName: 'ML · servis anomalisi', severity: 'critical', service: 'payments',
  metric: 'error_rate', value: 0.042, threshold: 0.003, status: 'open', description: '', startedAt: T } as Problem;
const PM_TITLE = "payments servisinde hata oranı %0,3'ten %4,2'ye çıktı";
const errStd = { ...baseStd, family: 'error', subject: 'payments', headline: 'payments servisinde hata oranı normalde %0,3, şimdi %4,2 (14 kat).',
  headlineMsg: { k: 'h.mlErr', a: { svc: 'payments', n: '0.3%', v: '4.2%', x: '14' } },
  impact: { primary: { text: '' }, known: true, floor: {}, requests: { failedPerMin: 5, okPerMin: 115 } } } as unknown as ProblemStandard;

const dbProblem = { id: 'p-db', ruleId: 'db-health:core', ruleName: 'DB health · oracle', severity: 'critical', service: 'db:oracle@core-db-01', kind: 'db',
  metric: 'error_rate', value: 12, threshold: 5, status: 'open', description: '', startedAt: T } as Problem;
const lagNoSvc = { id: 'p-lag', ruleId: 'anomaly-auto:group:ab:x', ruleName: 'ML · anomali grubu', severity: 'critical', service: '',
  metric: 'ml_group_lag', value: 7419, threshold: 1, status: 'open', description: '', startedAt: T } as Problem;
const lagStd = { ...baseStd, family: 'lag', subject: '', headline: 'x', lag: { topic: 'orders-events', observed: 7419, baseline: 0 } } as unknown as ProblemStandard;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(p: Problem): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[`/inbox?problem=${p.id}`]}>
          <AlertProblemDetail problem={p} isAdmin onBack={() => {}} onChanged={() => {}} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await settle(); await settle();
  return host;
}
// Gerçek kancalar: ana grafiğin okuması da sahte (redMain), istek sayımı karışmasın.
async function mountTech(p: Problem): Promise<HTMLElement> {
  const el = await mount(p);
  expect(m.rows, 'kapalıyken satır bağlanmaz').toHaveLength(0);
  await act(async () => { el.querySelector<HTMLButtonElement>('[data-fold="tech"] button[aria-expanded]')!.click(); });
  await settle();
  return el;
}

beforeEach(() => { m.lang = 'en'; m.calls = []; m.rows = []; m.wins = []; m.red = 'ok'; m.events = { problemId: 'x', total: 0, detectors: 0, items: [] }; });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

const RED_CALLS = /serviceMetricRED|httpMetricsPromql|spanMetricBatch|endpoints|redFamily|serviceRedFamily/;

describe('istek satırı — kapsam', () => {
  it('gecikme Problem\'i: ana grafik ML kaydı; satır gecikmeyi atlar, uç nokta kapsamı ve ana grafiğin aralığı geçer', async () => {
    m.std = rtStd;
    m.events = { problemId: 'p-rt', total: 1, detectors: 1, items: [{ detector: 'op_latency', eventId: 'ev-1', startedAt: T, lastSeen: T, observed: 1250, baseline: 375, direction: 'up', live: true }] };
    await mountTech(rtProblem);
    expect(m.rows.at(-1)).toEqual({ service: 'payments', ep: { method: 'POST', path: '/pay' }, main: 'latency', stat: 'p50' });
    expect([...new Set(m.wins.map(w => JSON.stringify(w)))]).toEqual([JSON.stringify({ fromNs: 1e18, toNs: 1e18 + 3600e9 })]);
  });
  it.each([
    ['ML', errProblem, errStd],
    ['eski dedektör', { ...errProblem, id: 'p-old', ruleId: 'anomaly:payments:error_rate' }, null],
    ['yeni motor', { ...errProblem, id: 'p-pm', ruleId: 'pm:error', ruleName: PM_TITLE }, null],
  ] as const)('hata oranı Problem\'i: ana grafik başarılı ve hatalı istek, satır hata oranını atlar: %s', async (_n, p, s) => {
    m.std = s;
    const el = await mountTech(p as Problem);
    expect(el.querySelector('[data-testid="pd-main-chart"][data-plan="red"] h2')?.textContent).toBe('Successful and failed requests');
    expect(m.rows.at(-1)).toEqual({ service: 'payments', ep: null, main: 'errors' });
  });
  it('ana grafiğin ölçüsü yoksa üç sinyal de satırda çizilir', async () => {
    m.std = null; m.red = 'nometric';
    const el = await mountTech({ ...errProblem, id: 'p-pm2', ruleId: 'pm:error', ruleName: PM_TITLE } as Problem);
    expect(el.querySelector('[data-testid="pd-main-chart"]')).toBeNull();
    expect(m.rows.at(-1)).toMatchObject({ service: 'payments', main: null });
  });
  it('ana grafik okunamadıysa boş grafik değil, neden ve "Tekrar dene"', async () => {
    m.std = null; m.red = 'error';
    const el = await mount({ ...errProblem, id: 'p-pm3', ruleId: 'pm:error', ruleName: PM_TITLE } as Problem);
    const c = el.querySelector('[data-testid="pd-main-chart"]')!;
    expect(c.querySelector('[role="alert"]')?.textContent).toBe('The measurement could not be read.Try again');
    expect(c.querySelector('[data-panel]')).toBeNull();
  });
  it('HTTP route kuralı: satır rotanın grafiklerini çizer', async () => {
    m.std = null;
    await mountTech({ ...errProblem, id: 'p-route', ruleId: 'a1b2c3', metric: 'http_route_p99_ms', value: 900, threshold: 300,
      description: 'Yavaş rota — payments /v1/pay: route p99 900 ms, threshold > 300 ms over 300s window (90 calls, 1 errors) · /endpoint?service=payments&path=/v1/pay' } as Problem);
    expect(m.rows.at(-1)).toMatchObject({ ep: { method: '', path: '/v1/pay' }, main: 'latency' });
  });
  it('izleyici Problem\'i: izleyici adı servis değil, satır yok', async () => {
    m.std = null;
    await mountTech({ ...errProblem, id: 'p-mon', ruleId: 'monitor:m1', service: 'Ana sayfa', metric: 'uptime', value: 0, threshold: 1 } as Problem);
    expect(m.rows).toHaveLength(0);
  });
  it.each([
    ['veritabanı', dbProblem, null],
    ['servissiz lag', lagNoSvc, lagStd],
  ] as const)('%s: satır yok, istek yok', async (_n, p, s) => {
    m.std = s;
    const el = await mountTech(p);
    expect(el.querySelector('[data-testid="pd-red-row-mock"]')).toBeNull();
    expect(m.rows).toHaveLength(0);
    expect(m.calls.filter(c => RED_CALLS.test(c))).toEqual([]);
  });
});

describe('alarm kuralı Problem\'i: yan satır kural grafiğinin aralığında (v0.10.2515)', () => {
  it('satır kural grafiğinin aralığıyla AYNI', async () => {
    m.std = null;
    const p = { id: 'p-rule', ruleId: 'builtin-warn-http-p99-3s', ruleName: 'Slow', severity: 'critical', service: 'checkout',
      metric: 'http_p99_ms', value: 3872, threshold: 3000, status: 'open', description: '', startedAt: T } as Problem;
    const el = await mountTech(p);
    expect(el.querySelector('[data-testid="alert-chart"]')).not.toBeNull();
    // Her çizimde AYNI pencere (sorgu anahtarı değişmez → tek istek).
    expect([...new Set(m.wins.map(w => JSON.stringify(w)))]).toEqual([JSON.stringify({ fromNs: 2e18, toNs: 2e18 + 7200e9 })]);
    expect(m.rows.at(-1)).toEqual({ service: 'checkout', ep: null, main: 'latency' });
  });
});

describe("ilgili bütün trace'ler bağlantısı", () => {
  it('grafiğin altında, kapalı bölüm açmadan görünen gerçek bağlantı; kapalı bölümdekiler durur', async () => {
    m.lang = 'tr'; m.std = rtStd;
    m.events = { problemId: 'p-rt', total: 1, detectors: 1, items: [{ detector: 'op_latency', eventId: 'ev-1', startedAt: T, lastSeen: T, observed: 1250, baseline: 375, direction: 'up', live: true }] };
    const el = await mount(rtProblem);
    const a = el.querySelector<HTMLAnchorElement>('[data-testid="pd-traces"] a')!;
    expect(a.textContent).toContain("Yavaş trace'lerin tümünü gör");
    expect(a.getAttribute('href')).toMatch(/^\/traces\?/);
    expect(a.closest('details, .pb-sect')).toBeNull();
    const after = (x: string, y: Element) => el.querySelector(x)!.compareDocumentPosition(y) & Node.DOCUMENT_POSITION_FOLLOWING;
    expect(after('[data-testid="ml-event-course"]', a)).toBeTruthy();
    const tech = el.querySelector<HTMLButtonElement>('[data-fold="tech"] button[aria-expanded]')!;
    await act(async () => { tech.click(); });
    await settle();
    expect([...el.querySelectorAll('a')].filter(x => x.textContent?.startsWith("⋮ Hatalı trace'ler"))).toHaveLength(1);
  });
  it('veritabanı kapasitesi: bağlantı yok', async () => {
    m.std = null;
    const el = await mount({ ...dbProblem, ruleId: 'db-capacity:oracle-sessions', metric: 'db.capacity' } as Problem);
    expect(el.querySelector('[data-testid="pd-traces"]')).toBeNull();
  });
});
