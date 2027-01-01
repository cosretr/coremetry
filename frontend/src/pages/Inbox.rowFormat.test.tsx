// @vitest-environment jsdom
//
// Inbox.rowFormat — Problemler listesinin sade satırı (operatör 2027-01-01, onaylı örnek
// docs/frontend/mockups/problemler-sade.html): beş sütun, tek cümle + tek soluk satır.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

// v0.10.2283 — metinler arayüz dilinde; bu test bugünkü Türkçe metni pinler.
vi.mock('@/lib/i18n', async (orig) => (await import('@/test/trLang')).trLang(await orig()));
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { InboxItem } from '@/lib/types';

const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return { items: [] as unknown[] };
});
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    inbox: async () => ({
      items: m.items, total: m.items.length, limit: 300, truncated: false,
      minOccDefault: true, minOcc: 5, hiddenByMinOcc: 0,
      counts: { P1: 2, P2: 0, P3: 3, problem: 0, exception: 1, httperror: 0, anomaly: 0, incident: 1 },
    }),
    servicesMetadata: async () => ({}),
    savedViews: async () => [],
    problemVerdicts: async () => ({ verdicts: [] }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  // v0.10.1827 — katlanmış incident satırı sınanıyor: Incidents ana anahtarı AÇIK.
  useAuth: () => ({ user: { username: 'op', email: 'op@x', role: 'editor', features: { incidents: true } }, loading: false }),
}));
vi.mock('@/features/anomalies/ProblemsSection', () => ({
  AlertProblemHost: () => null,
}));

import Inbox from './Inbox';
import { showAllInboxColumns } from '@/test/inboxColumns';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const SENT = 'couchbase orders (cb-node-1) veritabanında hata oranı %100.0 (eşik %5), 3 çağıran servis etkilendi';
const INCIDENT: InboxItem = {
  id: 'incident:inc-1', kind: 'incident', source: 'Incident', priority: 'P1',
  priorityReason: 'bağlı problem: kaynak önceliği korundu (db-health:*) · Declared incident, warning',
  severity: 'warning', service: 'db:couchbase@orders', subjectKind: 'db',
  title: 'db:couchbase@orders — DB health · couchbase', description: SENT,
  startedAt: 1_700_000_000e9, lastSeen: 1_700_000_900e9, status: 'open', category: 'ERROR',
  incident: { id: 'inc-1', severity: 'warning', status: 'open', problemCount: 2 },
};
const EXC: InboxItem = {
  id: 'exception:fp1', kind: 'exception', source: 'Exception', priority: 'P1', priorityReason: 'burst',
  severity: 'warning', service: 'checkout', title: 'java.net.SocketTimeoutException', description: 'Read timed out',
  startedAt: 1_700_000_100e9, lastSeen: 1_700_000_700e9, status: 'new',
  exception: { fingerprint: 'fp1', type: 'java.net.SocketTimeoutException', message: 'Read timed out', occurrences: 42 },
};

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/inbox?kind=problem,exception,httperror,anomaly,incident']}><ConfirmProvider><Inbox /></ConfirmProvider></MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await settle();
  return host;
}

const table = (el: HTMLElement) => el.querySelector('.page-body table') as HTMLTableElement;
const rowOf = (el: HTMLElement, id: string) =>
  [...table(el).querySelectorAll<HTMLTableRowElement>('tbody tr')].find(r => r.querySelector(`input[aria-label]`) && r.textContent?.includes(id))!;

beforeEach(() => { m.items = [INCIDENT, EXC]; try { localStorage.clear(); } catch { /* jsdom */ } });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  host = null; root = null;
});

const HOUR = 3600e9;
const now = () => Date.now() * 1e6;
const MLERR = (over: Partial<InboxItem> = {}): InboxItem => ({
  id: 'problem:p1', kind: 'problem', source: 'Alert rule', priority: 'P2', priorityReason: 'x', severity: 'warning',
  service: 'orders-api', title: 'ML · servis anomalisi', description: 'd', startedAt: now() - 5 * HOUR, lastSeen: now(), status: 'open',
  aiSummary: 'AI özeti', clusters: ['cluster-a'], ownerTeam: 'team-a',
  problem: { id: 'p1', ruleId: 'anomaly-auto:orders-api:error_rate', metric: 'error_rate', value: 23, threshold: 0.3 },
  std: {
    family: 'error', kind: 'anomaly_auto', subject: 'orders-api', headline: 'orders-api: hata oranı arttı',
    headlineMsg: { k: 'h.errUp', a: { vPct: 23, nPct: 0.3 } },
    impact: { primary: { text: 'x', value: 23 }, known: true, failedPerMin: 140 },
    since: { startedAt: now() - 5 * HOUR, durationSec: 18000, ongoing: true },
    evidence: { sentence: '30 dk boyunca eşiğin üstünde', source: 'vm', sampled: false },
    confidence: { level: 'high', gates: [] }, nextStep: { text: 'x' }, context: ['yakın deploy: v2.3.1'],
  },
  ...over,
} as InboxItem);
const heads = (el: HTMLElement) => [...table(el).querySelectorAll('thead th')].map(th => th.textContent?.replace(/[▲▼↕]/g, '').trim() ?? '');
const what = (r: HTMLElement) => r.querySelector('[data-testid="ib-what"]')!;
const sub = (r: HTMLElement) => r.querySelector('[data-testid="ib-sub"]')?.textContent;

describe('Problemler satırı — tek cümle, tek soluk satır', () => {
  it('beş varsayılan sütun; gizliler "Kolonlar"dan açılmışsa görünür', async () => {
    let el = await mount();
    expect(heads(el).filter(h => h && h !== '⋯')).toEqual(['Öncelik', 'Ne oldu', 'Etki', 'Ne zamandır', 'İlgilenen']);
    expect([...el.querySelectorAll('button')].some(b => b.textContent?.startsWith('Kolonlar'))).toBe(true);
    act(() => { root?.unmount(); }); host?.remove();
    showAllInboxColumns();
    el = await mount();
    for (const h of ['Servis', 'Güven', 'Kanıt', 'Ekip', 'Tür']) expect(heads(el)).toContain(h);
  });
  // Tablo türsüzken "+N sütun"dan açılmış kolonlar (eski kayıt) yeni düzende de açık kalır.
  it('eski kişisel kolon seçimi bozulmaz', async () => {
    localStorage.setItem('dt.inbox2.widths', JSON.stringify({ sig: 'eski', widths: { service: 150 }, shown: ['team'] }));
    const el = await mount();
    expect(heads(el)).toContain('Ekip');
    expect(heads(el)).not.toContain('Servis');
  });

  it('cümle + normal değer ve sürüm; kaynak, durum çipi, AI satırı, küme satırda yok', async () => {
    const at = now() - 5 * HOUR;
    m.items = [MLERR({ startedAt: at, recentDeploy: { version: '4.19.0', timeUnixNs: at - 360e9 } as InboxItem['recentDeploy'] })];
    const el = await mount();
    const r = rowOf(el, 'orders-api');
    expect(what(r).querySelector('a')?.textContent).toBe("orders-api isteklerinin %23'ü hata veriyor");
    expect(sub(r)).toBe('Normali %0,3. 4.19.0 sürümünden 6 dakika sonra başladı.');
    const cells = r.querySelectorAll('td'); // gizli kolonların hücreleri de DOM'da (CSS düşürür)
    expect(cells[4].textContent).toBe('dakikada 140 hatalı istek');
    expect(cells[9].textContent).toBe('5 saat');
    expect(cells[10].textContent).toBe('Kimse');
    for (const gone of ['ML ·', 'Açık', 'AI özeti', 'cluster-a', 'VM', 'yakın deploy', 'eşiğin üstünde']) expect(r.textContent, gone).not.toContain(gone);
    expect(what(r).querySelector('[title]')?.getAttribute('title')).toContain('cluster-a'); // küme ipucunda
  });

  it('sürüm yalnız sunucu neden saydıysa yazılır; üstlenilen ve ölçümü kesilen satır bunu söyler', async () => {
    const at = now() - 5 * HOUR;
    m.items = [
      MLERR({ startedAt: at, status: 'acknowledged', priorDeploy: { version: 'v9', timeUnixNs: at - 60e9 } as InboxItem['priorDeploy'] }),
      MLERR({ id: 'problem:p2', service: 'carts-api', std: { ...MLERR().std!, subject: 'carts-api', contextMsgs: [{ k: 'ctx.heldNoData' }], context: ['x'] } }),
    ];
    const el = await mount();
    expect(sub(rowOf(el, 'orders-api'))).toBe('Üstlenildi. Normali %0,3. Nedeni henüz belli değil.');
    expect(sub(rowOf(el, 'carts-api'))).toMatch(/^Ölçüsü şu an okunamıyor\. /);
  });

  it('exception: cümlede tip, soluk satırda mesaj, Etki oluşum sayısı', async () => {
    const el = await mount();
    const r = rowOf(el, 'checkout');
    expect(what(r).querySelector('a')?.textContent).toBe('checkout hata veriyor: java.net.SocketTimeoutException');
    expect(sub(r)).toBe('Read timed out');
    expect(r.querySelectorAll('td')[4].textContent).toBe('42 kez görüldü');
  });

  it('katlanmış incident olayın cümlesini taşır, gerekçe yok', async () => {
    const el = await mount();
    const r = rowOf(el, SENT);
    expect(r.textContent).not.toContain('Declared incident');
    expect(r.textContent).not.toContain('kaynak önceliği korundu');
  });

  it('başlık ekrandaki satırları sayar; döküm ipucunda', async () => {
    const el = await mount();
    const h = el.querySelector('[data-testid="inbox-count-sentence"]')!;
    expect(h.textContent).toBe('2 açık problem, hepsi acil');
    expect(h.getAttribute('title')).toBe('5 açık problem: 2 P1, 0 P2, 3 P3.');
  });

  it('Ekip (açılınca): çok ekipli satır "N ekip", tek ekip adı, sahipsiz soluk; düğme yok', async () => {
    showAllInboxColumns();
    m.items = [
      { ...EXC, ownerTeam: 'team-a', teams: ['team-a', 'team-b', 'team-c'] },
      { ...EXC, id: 'exception:fp2', title: 'java.lang.IllegalStateException', ownerTeam: 'team-a',
        exception: { fingerprint: 'fp2', type: 'java.lang.IllegalStateException', message: 'm', occurrences: 7 } },
      { ...EXC, id: 'exception:fp3', title: 'java.lang.NullPointerException',
        exception: { fingerprint: 'fp3', type: 'java.lang.NullPointerException', message: 'm', occurrences: 7 } },
    ] as InboxItem[];
    const el = await mount();
    const team = (needle: string) => rowOf(el, needle).querySelectorAll('td')[heads(el).indexOf('Ekip')];
    expect(team('SocketTimeoutException').textContent).toBe('3 ekip');
    expect(team('SocketTimeoutException').querySelector('[title]')?.getAttribute('title')).toBe('team-a, team-b, team-c');
    expect(team('IllegalStateException').textContent).toContain('team-a');
    expect(team('IllegalStateException').querySelectorAll('button, [role="button"]')).toHaveLength(0);
    expect(team('NullPointerException').textContent).toBe('sahipsiz');
  });
});
