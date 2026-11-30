// @vitest-environment jsdom
//
// v0.10.2510 — operatör (prod, iki ML Problem'i): "Bu problemler grafiksiz ve
// çok karışık". Pin:
//   • anomaly-auto:group:* ve anomaly-auto:svc:* Problem'inde ölçüm grafiği
//     bölümü mount edilir ve sayfa gövdesinin ilk bloğudur ("Ne oluyor"un üstü);
//   • "Ne oluyor" tek düz cümle + başlangıç / süre (EN ve TR);
//   • dedektör sözlüğü (ML kural adı, p50_ms, değer / eşik, kanıt, öncelik
//     gerekçesi) kutuda DEĞİL, altındaki KAPALI "Ayrıntılar"da;
//   • normal ≈ 0 iken hiçbir yerde oran yok ("7419.0x");
//   • "Kimi etkiliyor" ilk kutunun sayılarını tekrarlamaz;
//   • EN arayüzde kısa geçmişte Türkçe ML kural adı yok.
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
  return { lang: 'en' as 'en' | 'tr', std: null as unknown, events: null as unknown };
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
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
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
vi.mock('./ProblemRedRow', () => ({ default: () => <div data-testid="pd-red-row-mock" /> }));
vi.mock('@/components/coremetry/anomalies/MLEventCourse', () => ({
  MLEventCourse: ({ id }: { id: string }) => <div data-testid="ml-event-course" data-id={id} />,
}));

import { AlertProblemDetail } from './ProblemDetail';
import { problemTitle } from './problemTitle';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const at = (h: number, mi: number) => { const d = new Date(); d.setHours(h, mi, 0, 0); return d.getTime() * 1e6; };
const LAG_AT = at(10, 6);
const RT_AT = at(10, 12);

const lagProblem = {
  id: 'p-lag', ruleId: 'anomaly-auto:group:ab12:orders', ruleName: 'ML · anomali grubu', severity: 'critical', priority: 'P1',
  service: 'orders', metric: 'ml_group_lag', value: 7419, threshold: 1, status: 'open',
  description: '', startedAt: LAG_AT, priorityReason: 'critical + 7419.0x threshold', clusters: ['cl-a', 'cl-b'],
} as Problem;
const lagStd = {
  family: 'lag', kind: 'anomaly_auto', subject: 'orders',
  headline: 'orders · Kafka consumer lag: normalde ~0 mesaj, şimdi 7.419 (topic orders-events).',
  headlineMsg: { k: 'h.mlLagT', a: { svc: 'orders', n: '0', v: '7,419', t: 'orders-events' } },
  impact: { primary: { text: 'topic orders-events: 7.419 mesaj geride (normalde ~0)', msg: { k: 'imp.lagT', a: { t: 'orders-events', v: '7,419', n: '0' } } }, known: true, floor: {} },
  since: { startedAt: LAG_AT, durationSec: 15 * 60, ongoing: true },
  evidence: { sentence: "Lag etki kuralının eşiğini aştı; ölçü VictoriaMetrics'ten (örneklenmemiş).", source: 'vm', sampled: false },
  confidence: { level: 'high', gates: [] }, nextStep: { text: 'x' },
  lag: { topic: 'orders-events', observed: 7419, baseline: 0 },
} as unknown as ProblemStandard;
const lagEvents = { problemId: 'p-lag', total: 1, detectors: 1, items: [
  { detector: 'metric_kafka', eventId: 'ev-lag-1', startedAt: LAG_AT, lastSeen: LAG_AT + 60e9, observed: 7419, baseline: 0, direction: 'up', live: true, measure: 'consumer_lag', topic: 'orders-events' },
] };

const rtProblem = {
  id: 'p-rt', ruleId: 'anomaly-auto:svc:payments', ruleName: 'ML · servis anomalisi', severity: 'critical', priority: 'P1',
  service: 'payments', metric: 'p50_ms', value: 1250, threshold: 375, status: 'open',
  description: '', startedAt: RT_AT, priorityReason: 'critical + 3.3x threshold', clusters: ['cl-a'],
} as Problem;
const rtStd = {
  family: 'latency', kind: 'anomaly_auto', subject: 'payments',
  headline: 'payments · POST /pay: yanıt süresi (medyan) normalde 375 ms, şimdi 1250 ms (3,3 kat).',
  headlineMsg: { k: 'h.mlEpRtMed', a: { svc: 'payments', op: 'POST /pay', n: '375 ms', v: '1,250 ms', x: '3.3' } },
  impact: { primary: { text: 'değer 1,25 sn (eşik 375 ms)' }, known: true, floor: {} },
  since: { startedAt: RT_AT, durationSec: 10 * 60, ongoing: true },
  evidence: { sentence: "Dedektör sürdürme koşulunu geçti; ölçü VictoriaMetrics'ten (örneklenmemiş).", source: 'vm', sampled: false },
  confidence: { level: 'high', gates: [] }, nextStep: { text: 'x' },
} as unknown as ProblemStandard;
const rtEvents = { problemId: 'p-rt', total: 2, detectors: 2, items: [
  { detector: 'op_latency', eventId: 'ev-rt-old', startedAt: RT_AT - 30 * 60e9, lastSeen: RT_AT - 20 * 60e9, observed: 900, baseline: 375, direction: 'up', live: false },
  { detector: 'op_latency', eventId: 'ev-rt-1', startedAt: RT_AT, lastSeen: RT_AT + 60e9, observed: 1250, baseline: 375, direction: 'up', live: true },
] };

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
  await settle();
  await settle();
  return host;
}

const box = (el: HTMLElement) => el.querySelector('[data-testid="box-what"]')?.textContent ?? '';
const details = (el: HTMLElement) => el.querySelector<HTMLDetailsElement>('[data-testid="box-what-details"]');
const d0 = (el: HTMLElement) => el.querySelector('[data-testid="box-what-details"]')?.textContent ?? '';
const who = (el: HTMLElement) => el.querySelector('[data-testid="box-who"]')?.textContent ?? '';
// Belge sırasında önce mi (Node.DOCUMENT_POSITION_FOLLOWING = 4).
const before = (a: Element | null, b: Element | null) => !!a && !!b && !!(a.compareDocumentPosition(b) & 4);

beforeEach(() => { m.lang = 'en'; });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  host = null; root = null;
});

const CASES = [
  {
    name: 'lag grubu (anomaly-auto:group:*)', p: lagProblem, std: lagStd, events: lagEvents, lead: 'ev-lag-1',
    en: 'Consumer on topic orders-events is 7,419 messages behind; normally about 0. Started 10:06, ongoing 15 min.',
    tr: "orders-events topic'indeki consumer 7.419 mesaj geride; normalde yaklaşık 0. Başlangıç 10:06, 15 dk sürüyor.",
    whoEn: 'orders (consumer of topic orders-events) · cluster: cl-a, cl-b.',
    detailWords: ['Lag etki kuralının', 'Priority reason: critical.', 'ML · anomaly group — orders: consumer lag (messages) 7,419, threshold 1.'],
  },
  {
    name: 'servis yanıt süresi (anomaly-auto:svc:*)', p: rtProblem, std: rtStd, events: rtEvents, lead: 'ev-rt-1',
    en: 'POST /pay: median response time is 1.25 s; normally 375 ms (3.3× slower). Started 10:12, ongoing 10 min.',
    tr: 'POST /pay: medyan yanıt süresi 1,25 s; normalde 375 ms (3,3× daha yavaş). Başlangıç 10:12, 10 dk sürüyor.',
    whoEn: 'payments is affected · cluster: cl-a.',
    detailWords: ['ML · service anomaly — payments: median response time 1.25 s, threshold 375 ms.', 'sürdürme koşulunu', 'Priority reason: critical, 3.3× the threshold.'],
  },
] as const;

describe.each(CASES)('ML Problem detayı — $name', (c) => {
  beforeEach(() => { m.std = c.std; m.events = c.events; });

  it('ölçüm grafiği mount edilir, öncü olayı çizer ve gövdenin ilk bloğudur', async () => {
    const el = await mount(c.p);
    const chart = el.querySelector('[data-testid="pd-measure-chart"]');
    expect(chart).not.toBeNull();
    expect(chart!.querySelector('[data-testid="ml-event-course"]')?.getAttribute('data-id')).toBe(c.lead);
    expect(before(chart, el.querySelector('[data-testid="box-what"]'))).toBe(true);
  });

  it('"Ne oluyor" EN: tek düz cümle + başlangıç / süre; dedektör sözlüğü kapalı Ayrıntılar\'da', async () => {
    const el = await mount(c.p);
    expect(box(el)).toBe(c.en);
    expect(box(el)).not.toMatch(/ML ·|p50_ms|threshold|VictoriaMetrics|Priority|sustain|\d+\.\dx/);
    expect(d0(el)).not.toMatch(/p50_ms|ml_group_lag|\d\.\d\d,|\d\.00\b/);
    const d = details(el)!;
    expect(d).not.toBeNull();
    expect(d.open).toBe(false);
    for (const w of c.detailWords) expect(d.textContent).toContain(w);
    expect(who(el)).toBe(c.whoEn);
  });

  it('"Ne oluyor" TR: düz cümle', async () => {
    m.lang = 'tr';
    const el = await mount(c.p);
    expect(box(el)).toBe(c.tr);
    expect(details(el)?.open).toBe(false);
  });

  it('EN: kısa geçmişte Türkçe ML kural adı ve [TR] işareti yok', async () => {
    const el = await mount(c.p);
    expect(el.textContent).not.toMatch(/anomali grubu|servis anomalisi/);
  });

  it('başlık kırpılmaz (… yok); liste satırının çifti aynen problemTitle', async () => {
    const el = await mount(c.p);
    expect(el.querySelector('[data-testid="pd-title"]')?.textContent).not.toContain('…');
    // Liste satırı (Inbox) problemTitle'ı değişmeden kullanır.
    expect(problemTitle({ ...c.p, std: c.std }, 'tr').text).toBe(c.std.headline.replace(/^payments: |^orders: /, ''));
  });
});

describe('normal ≈ 0 iken oran yok', () => {
  it('lag Problem\'inde sayfanın hiçbir metninde "7419" oranı yok', async () => {
    m.std = lagStd; m.events = lagEvents;
    const el = await mount(lagProblem);
    expect(el.textContent).not.toMatch(/7419(\.0)?x|7,419(\.0)?×|7\.419,0×/);
  });
});
