// @vitest-environment jsdom
//
// Inbox.listPage.test.tsx — liste şablonu FAZ 4 (Inbox / Problemler sekmesi)
// davranış pini. Şablona geçişten ÖNCE bugünkü sayfada yazıldı ve geçti;
// geçiş sonrası aynen yeşil kalmalı. Çiviler: her kontrolün varlığı (sekmeler,
// açıklama, arama, Durum, Ekip, Öncelik, Tür, Diğer süzgeçler, kayıtlı görünüm,
// alt bağlantılar, Döküm, sayım cümlesi, kırpma rozeti, Take it), istek
// parametreleri, URL yazımı, toplu seçim çubuğu ve tam sayfa detay: tek
// `#content`, kuyruk gizli ama mount'lu, geri dönüşte süzgeç + seçim yerinde.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { InboxItem } from '@/lib/types';

const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return { items: [] as unknown[], calls: [] as Array<Record<string, unknown>>, truncated: false };
});
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    inbox: async (p: unknown) => (m.calls.push(p as Record<string, unknown>), {
      items: m.items, total: m.truncated ? 900 : m.items.length, limit: 300, truncated: m.truncated,
      minOccDefault: true, minOcc: 5, hiddenByMinOcc: 0,
      counts: { P1: 2, P2: 1, P3: 0, problem: 1, exception: 1, httperror: 0, anomaly: 1, incident: 0 },
    }),
    servicesMetadata: async () => ({}),
    problemVerdicts: async () => ({ verdicts: [] }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', email: 'op@x', role: 'editor' }, loading: false }),
}));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/components/SavedViewsBar', () => ({
  SavedViewsBar: ({ page }: { page: string }) => <div data-testid="saved-views" data-page={page} />,
}));
// Detay sayfası gerçekte kendi PageShell'ini (#content) çizer; sahte de öyle.
vi.mock('@/features/anomalies/ProblemsSection', () => ({
  AlertProblemHost: ({ id, onBack }: { id: string; onBack: () => void }) => (
    <div id="content" data-host="problem" data-id={id}><button onClick={onBack}>back</button></div>
  ),
}));

import Inbox from './Inbox';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
Element.prototype.scrollIntoView = function scrollIntoView() {};
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const T0 = 1_700_000_000e9;
const PROBLEM: InboxItem = {
  id: 'problem:p1', kind: 'problem', source: 'Alert rule', priority: 'P1', priorityReason: 'x',
  severity: 'critical', service: 'svc-pay', title: 'svc-pay error rate', description: 'd',
  startedAt: T0, lastSeen: T0 + 600e9, status: 'open', ownerTeam: 'team-a',
  problem: { id: 'p1', ruleId: 'builtin-error-rate-15pct', metric: 'error_rate', value: 0.3, threshold: 0.15 },
} as InboxItem;
const EXC: InboxItem = {
  id: 'exception:fp1', kind: 'exception', source: 'Exception', priority: 'P1', priorityReason: 'burst',
  severity: 'warning', service: 'svc-check', title: 'java.net.SocketTimeoutException', description: 'Read timed out',
  startedAt: T0 + 100e9, lastSeen: T0 + 700e9, status: 'new', ownerTeam: 'team-b',
  exception: { fingerprint: 'fp1', type: 'java.net.SocketTimeoutException', message: 'Read timed out', occurrences: 4321 },
};

function Loc() {
  const l = useLocation();
  return <div data-loc={l.pathname + l.search} />;
}

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(url = '/inbox'): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <ConfirmProvider>
            <Routes>
              <Route path="/inbox" element={<><Inbox /><Loc /></>} />
              <Route path="/problems" element={<Loc />} />
            </Routes>
          </ConfirmProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await settle(); await settle();
  return host;
}

const params = (el: HTMLElement) =>
  new URLSearchParams((el.querySelector('[data-loc]')?.getAttribute('data-loc') ?? '').split('?')[1] ?? '');
const queue = (el: HTMLElement) => el.querySelector('.page-body') as HTMLElement;
const row = (el: HTMLElement, needle: string) =>
  [...queue(el).querySelectorAll<HTMLTableRowElement>('tbody tr')].find(r => r.textContent?.includes(needle))!;
const searchBox = (el: HTMLElement) => el.querySelector<HTMLInputElement>('input[aria-label="Search service, title, source"]')!;
const radios = (el: HTMLElement) => [...el.querySelectorAll<HTMLElement>('[role="radio"]')];
const byText = (el: HTMLElement, sel: string, text: string) =>
  [...el.querySelectorAll<HTMLElement>(sel)].find(e => e.textContent?.trim() === text);
async function pick(sel: HTMLSelectElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!;
  await act(async () => { set.call(sel, v); sel.dispatchEvent(new Event('change', { bubbles: true })); });
  await settle();
}
async function type(input: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input, v); input.dispatchEvent(new Event('input', { bubbles: true })); });
  await settle();
}

beforeEach(() => {
  m.items = [PROBLEM, EXC]; m.calls = []; m.truncated = false;
  try { localStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  host = null; root = null;
});

describe('/inbox — kontroller (liste şablonu FAZ 4 öncesi envanter)', () => {
  it('sekmeler, açıklama, ön süzgeçler, Diğer süzgeçler, kayıtlı görünüm, bağlantılar, sayım cümlesi', async () => {
    const el = await mount();
    expect([...el.querySelectorAll('[role="tab"]')].map(t => t.textContent)).toEqual(['Problems', 'Signals']);
    expect(el.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('Problems');
    expect(el.textContent).toContain('Everything needing a human');
    expect(searchBox(el)).toBeTruthy();
    expect(radios(el).map(r => r.textContent)).toEqual(['Open', 'Closed', 'Ignored', 'All']);
    expect(el.querySelector('select[aria-label="Team"]')).toBeTruthy();
    expect(el.textContent).toContain('Priority');
    expect(el.textContent).toContain('Kind');
    expect(el.querySelector('[data-testid="more-filters"] [aria-expanded]')?.textContent).toContain('More filters');
    // Bugün kayıtlı görünüm kapalı "More filters" içinde (açınca görünür); şablonda sağ kümede.
    if (!el.querySelector('[data-testid="saved-views"]')) {
      await act(async () => { (el.querySelector('[data-testid="more-filters"] [aria-expanded]') as HTMLElement).click(); });
      await settle();
    }
    const saved = el.querySelectorAll('[data-testid="saved-views"]');
    expect(saved).toHaveLength(1);
    expect(saved[0].getAttribute('data-page')).toBe('inbox');
    const hrefOf = (t: string) => byText(el, 'a', t)?.getAttribute('href') ?? '';
    expect(new URL(hrefOf('Closed'), 'http://x').searchParams.get('status')).toBe('closed');
    expect(new URL(hrefOf('Ignored'), 'http://x').searchParams.get('status')).toBe('ignored');
    expect(hrefOf('Manage alert rules')).toBe('/alerts');
    expect(byText(el, 'button', 'Breakdown')).toBeTruthy();
    expect(el.querySelector('[data-testid="inbox-count-sentence"]')).toBeTruthy();
    expect(row(el, 'svc-pay error rate').textContent).toContain('Take it');
  });
  it('kırpma rozeti yalnız sunucu kırptığında', async () => {
    const el = await mount();
    expect(el.textContent).not.toContain('Showing the first');
    act(() => { root?.unmount(); }); host?.remove();
    m.truncated = true;
    const el2 = await mount();
    expect(el2.textContent).toContain('Showing the first 2 of 900 items');
  });
});

describe('/inbox — istekler', () => {
  it('varsayılan: status open; URL süzgeçleri isteğe gider', async () => {
    await mount();
    expect(m.calls.at(-1)).toMatchObject({ status: 'open' });
    act(() => { root?.unmount(); }); host?.remove();
    m.calls = [];
    await mount('/inbox?q=timeout&status=all&team=team-x&prio=P1,P2,P3');
    expect(m.calls.at(-1)).toMatchObject({ status: 'all', q: 'timeout', team: 'team-x' });
  });
});

describe('/inbox — URL yazımı', () => {
  it('arama ?q, Durum ?status, Ekip ?team yazar / siler', async () => {
    const el = await mount('/inbox?team=team-x');
    expect(el.querySelector<HTMLSelectElement>('select[aria-label="Team"]')!.value).toBe('team-x');
    await type(searchBox(el), 'timeout');
    expect(params(el).get('q')).toBe('timeout');
    await act(async () => { radios(el)[3].click(); });
    await settle();
    expect(params(el).get('status')).toBe('all');
    await pick(el.querySelector<HTMLSelectElement>('select[aria-label="Team"]')!, '');
    expect(params(el).has('team')).toBe(false);
    expect(params(el).get('q')).toBe('timeout');
  });
});

describe('/inbox — toplu seçim', () => {
  it('satır seçilince toplu çubuk; Clear selection kapatır', async () => {
    const el = await mount();
    const box = row(el, 'SocketTimeoutException').querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    act(() => { box.click(); });
    await settle();
    expect(el.textContent).toContain('1 selected');
    const clear = byText(el, 'button', 'Clear selection')!;
    act(() => { clear.click(); });
    await settle();
    expect(el.textContent).not.toContain('1 selected');
  });
});

describe('/inbox — tam sayfa detay (?problem=)', () => {
  it('tek #content; kuyruk gizli ama mount; geri dönüşte süzgeç ve seçim yerinde', async () => {
    const el = await mount('/inbox?q=svc&prio=P1,P2,P3');
    const box = row(el, 'SocketTimeoutException').querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    act(() => { box.click(); });
    await settle();
    expect(el.textContent).toContain('1 selected');
    act(() => { row(el, 'svc-pay error rate').click(); });
    await settle();
    expect(params(el).get('problem')).toBe('p1');
    expect(document.querySelectorAll('#content')).toHaveLength(1);
    expect(el.querySelector('[data-host="problem"]')).toBeTruthy();
    expect(queue(el).style.display).toBe('none');
    expect(queue(el).querySelector('table')).toBeTruthy();
    expect(queue(el).contains(searchBox(el))).toBe(true);
    act(() => { (el.querySelector('[data-host="problem"] button') as HTMLButtonElement).click(); });
    await settle();
    expect(params(el).has('problem')).toBe(false);
    expect(queue(el).style.display).toBe('');
    expect(searchBox(el).value).toBe('svc');
    expect(params(el).get('prio')).toBe('P1,P2,P3');
    expect(el.textContent).toContain('1 selected');
    expect(row(el, 'SocketTimeoutException').querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(true);
  });
});
