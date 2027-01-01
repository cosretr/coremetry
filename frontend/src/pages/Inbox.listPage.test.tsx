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
import { openRowMenu, pickRowMenuItem, rowMenuTrigger } from '@/test/rowMenu';

const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return {
    items: [] as unknown[], calls: [] as Array<Record<string, unknown>>, truncated: false,
    role: 'editor' as 'admin' | 'editor' | 'viewer',
    // K27 — satır menüsünün çağırdığı uçlar (ad + argümanlar).
    api: [] as Array<[string, unknown[]]>,
    chronic: {} as { chronicOn?: boolean; chronicCount?: number; engineOn?: boolean; engineOldHidden?: number },
    engine: false, // kabuk bayrağı features.problemEngine
  };
});
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    inbox: async (p: unknown) => (m.calls.push(p as Record<string, unknown>), {
      items: m.items, total: m.truncated ? 900 : m.items.length, limit: 300, truncated: m.truncated,
      minOccDefault: true, minOcc: 5, hiddenByMinOcc: 0, ...m.chronic,
      counts: { P1: 2, P2: 1, P3: 0, problem: 1, exception: 1, httperror: 0, anomaly: 1, incident: 0 },
    }),
    servicesMetadata: async () => ({}),
    problemVerdicts: async () => ({ verdicts: [] }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? ((...a: unknown[]) => { m.api.push([k, a]); return Promise.resolve(null); }) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', email: 'op@x', role: m.role, features: { problemEngine: m.engine } }, loading: false }),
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
import { showAllInboxColumns } from '@/test/inboxColumns';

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
  m.items = [PROBLEM, EXC]; m.calls = []; m.truncated = false; m.role = 'editor'; m.api = []; m.engine = false;
  try { localStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  host = null; root = null;
});

describe('/inbox — yeni Problem motoru devredeyken', () => {
  afterEach(() => { m.chronic = {}; });

  it('gölgede varsayılan değişmez, eski satır cümlesi yok', async () => {
    const el = await mount();
    expect(m.calls[0].kind).toBe('problem,exception');
    expect(m.calls[0].old).toBeUndefined();
    expect(el.querySelector('[data-testid="inbox-old-rows"]')).toBeNull();
  });

  it('varsayılan yalnız Problem; gizlenen eski satırlar sayılır ve tek tıkla gelir', async () => {
    m.engine = true;
    m.chronic = { engineOn: true, engineOldHidden: 12 };
    const el = await mount();
    expect(m.calls[0].kind).toBe('problem');
    const note = () => el.querySelector<HTMLElement>('[data-testid="inbox-old-rows"]')!;
    expect(note().textContent).toBe('12 rows from the old engine are hidden. Show');
    await act(async () => { note().querySelector('button')!.click(); });
    await settle();
    expect(params(el).get('old')).toBe('1');
    expect(m.calls.at(-1)?.old).toBe('1');
    expect(note().textContent).toContain('Hide');
    await act(async () => { note().querySelector('button')!.click(); });
    await settle();
    expect(params(el).has('old')).toBe(false);
  });
});

describe('/inbox — kontroller (liste şablonu FAZ 4 öncesi envanter)', () => {
  it('sekmeler, açıklama, ön süzgeçler, Diğer süzgeçler, kayıtlı görünüm, bağlantılar, sayım cümlesi', async () => {
    const el = await mount();
    expect([...el.querySelectorAll('[role="tab"]')].map(t => t.textContent)).toEqual(['Problems', 'Signals']);
    expect(el.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('Problems');
    // K29 — açıklama paragrafı yok; metin sekmelerin yanındaki ⓘ'nin erişilebilir adında.
    expect(el.textContent).not.toContain('Everything needing a human');
    expect(el.querySelector('[data-testid="inbox-desc-tip"]')?.getAttribute('aria-label')).toContain('Everything needing a human');
    expect(searchBox(el)).toBeTruthy();
    expect(radios(el).map(r => r.textContent)).toEqual(['Open', 'Chronic', 'Closed', 'Ignored', 'All']);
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
    // K26 — sayfa altı Closed / Ignored bağlantıları kalktı (Durum süzgecinde; aşağıdaki "K26" testi).
    expect(byText(el, 'a', 'Closed')).toBeUndefined();
    expect(byText(el, 'a', 'Ignored')).toBeUndefined();
    // K26 — Alarm kuralları + Döküm sağ ikincil yuvada.
    expect(hrefOf('Manage alert rules')).toBe('/alerts');
    expect(el.querySelector('[data-lp-slot="actions"] a[href="/alerts"]')).toBeTruthy();
    expect(byText(el, 'button', 'Breakdown')).toBeTruthy();
    expect(el.querySelector('[data-lp-slot="actions"]')!.textContent).toContain('Breakdown');
    expect(el.querySelector('[data-testid="inbox-count-sentence"]')).toBeTruthy();
    // K27 — Take it satırın ⋯ menüsünde.
    expect((await openRowMenu(row(el, 'of svc-pay requests are failing'))).map(i => i.textContent)).toContain('Take it');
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
    await act(async () => { radios(el)[4].click(); });
    await settle();
    expect(params(el).get('status')).toBe('all');
    await pick(el.querySelector<HTMLSelectElement>('select[aria-label="Team"]')!, '');
    expect(params(el).has('team')).toBe(false);
    expect(params(el).get('q')).toBe('timeout');
  });
});

describe('/inbox — toplu seçim', () => {
  // Liste şablonu K24 (a), 2026-12-18 — çubuk tablo üstü şeridinin YERİNE geçer.
  it('satır seçilince toplu çubuk sayım şeridinin yerine geçer; Clear selection şeridi geri getirir', async () => {
    const el = await mount();
    const zone = () => el.querySelectorAll('[data-lp-zone="tableTop"]');
    expect(zone()).toHaveLength(1);
    expect(zone()[0].querySelector('[data-testid="inbox-count-sentence"]')).toBeTruthy();
    const box = row(el, 'SocketTimeoutException').querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    act(() => { box.click(); });
    await settle();
    expect(el.textContent).toContain('1 selected');
    expect(zone()).toHaveLength(1);
    const bar = zone()[0].querySelector('[data-testid="inbox-bulk-bar"]')!;
    expect(bar).toBeTruthy();
    expect(el.querySelector('[data-testid="inbox-count-sentence"]')).toBeNull();
    // çubuk filtre satırından sonra, tablodan önce (ayrı bir ara satır değil)
    expect(bar.compareDocumentPosition(el.querySelector('.page-body table')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // Onayla (N) o an tek dolu düğme; Kalıcı sil sessiz yıkıcı (editor görmez — admin testi aşağıda).
    // ui/Button: birincil sınıfsız ("dolu"), diğer kipler sec / ghost / ghost-danger / accent; danger dolu kırmızı.
    const QUIET = ['sec', 'ghost', 'ghost-danger', 'accent'];
    const filled = [...bar.querySelectorAll('button')].filter(b => !QUIET.some(c => b.classList.contains(c)));
    expect(filled.map(b => b.textContent)).toEqual(['Acknowledge (1)']);
    const clear = byText(el, 'button', 'Clear selection')!;
    act(() => { clear.click(); });
    await settle();
    expect(el.textContent).not.toContain('1 selected');
    expect(el.querySelector('[data-testid="inbox-bulk-bar"]')).toBeNull();
    expect(zone()[0].querySelector('[data-testid="inbox-count-sentence"]')).toBeTruthy();
  });

  it('toplu eylem notu şeritte kalır; liste süzgeci değişince silinir', async () => {
    const el = await mount();
    const note = () => el.querySelector('[data-lp-zone="tableTop"] [role="status"]');
    act(() => { row(el, 'of svc-pay requests are failing').querySelector<HTMLInputElement>('input[type="checkbox"]')!.click(); });
    await settle();
    await act(async () => { byText(el, 'button', 'Acknowledge (1)')!.click(); });
    await settle();
    expect(el.querySelector('[data-testid="inbox-bulk-bar"]')).toBeNull();
    expect(note()?.textContent).toBe('1 acknowledged');
    await act(async () => { radios(el).find(x => x.textContent === 'Closed')!.click(); });
    await settle();
    expect(note()).toBeNull();
  });

  it('admin: Kalıcı sil ghost-danger; dar ekran ⋯ menüsü Gerçek problem / Not a problem / Kalıcı sil taşır', async () => {
    m.role = 'admin';
    const el = await mount();
    act(() => { row(el, 'SocketTimeoutException').querySelector<HTMLInputElement>('input[type="checkbox"]')!.click(); });
    await settle();
    const del = el.querySelector<HTMLButtonElement>('[data-testid="bulk-delete"]')!;
    expect(del.classList.contains('ghost-danger')).toBe(true);
    // geniş ekrandaki üç düğme dar ekranda gizlenen kapta, ⋯ yalnız dar ekranda görünen kapta
    expect(del.closest('[data-bulk-wide]')?.className).toContain('max-sm:hidden');
    const more = el.querySelector<HTMLButtonElement>('[data-bulk-narrow] button[aria-label="More bulk actions"]')!;
    expect(more.closest('[data-bulk-narrow]')?.className).toContain('sm:hidden');
    act(() => { more.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
    await settle();
    expect([...document.querySelectorAll('[role="menu"] [role="menuitem"]')].map(i => i.textContent))
      .toEqual(['Real problem (1)', 'Not a problem (1)', 'Delete permanently (1)']);
  });
});

// Liste şablonu K26 (a), 2026-12-18 — sayfa altı Closed · Ignored ve team çipi kalktı; aynı
// durumlar Durum süzgecinden ve Ekip açılırından yazılır (URL paramı aynı).
describe('/inbox — K26 kopya kontroller', () => {
  it('sayfa altı bağlantıları ve team çipi yok; Durum süzgeci closed / ignored / all yazar', async () => {
    const el = await mount('/inbox?team=team-x&q=timeout');
    expect(el.querySelector('nav.ib-foot')).toBeNull();
    expect(el.textContent).not.toContain('team: team-x');
    expect(el.querySelector('button[aria-label="Remove the team-x team filter"]')).toBeNull();
    expect(el.querySelector<HTMLSelectElement>('select[aria-label="Team"]')!.value).toBe('team-x');
    const radio = (l: string) => radios(el).find(r => r.textContent === l)!;
    for (const [label, want] of [['Closed', 'closed'], ['Ignored', 'ignored'], ['All', 'all']] as const) {
      await act(async () => { radio(label).click(); });
      await settle();
      expect(params(el).get('status')).toBe(want);
      expect(params(el).get('q')).toBe('timeout');
      expect(m.calls.at(-1)).toMatchObject({ status: want, team: 'team-x' });
    }
    await act(async () => { radio('Open').click(); });
    await settle();
    expect(params(el).has('status')).toBe(false);
  });

  it('başka sayfadan gelen ?status= derin linki aynen çalışır', async () => {
    for (const st of ['closed', 'ignored', 'all']) {
      m.calls = [];
      const el = await mount(`/inbox?service=svc-a&status=${st}`);
      expect(m.calls.at(-1)).toMatchObject({ status: st });
      expect(el.querySelector('[role="radio"][aria-checked="true"]')?.textContent?.toLowerCase()).toBe(st);
      act(() => { root?.unmount(); }); host?.remove();
    }
  });
});

// Kronik (operatör 2026-12-28) — P1 olmaktan çıkan gruplar açık listede yok, tek tıkla açılır.
describe('/inbox — Kronik görünümü', () => {
  afterEach(() => { m.chronic = {}; });
  const chronic = (el: HTMLElement) => radios(el).find(r => r.textContent?.startsWith('Chronic'))!;
  it('sayısı pivotta; tıklanınca kendi listesi, rozet "Chronic", öncelik süzgeci yok', async () => {
    m.chronic = { chronicOn: true, chronicCount: 1634 };
    const el = await mount('/inbox?prio=P1');
    expect(chronic(el).textContent).toBe('Chronic (1,634)');
    m.items = [{ ...EXC, priority: 'P3', priorityReason: 'kronik · 4,321 toplam · ilk görülme 90g önce',
      priorityReasonMsg: { k: 'prio.ex.chronic', a: { total: '4,321', ageSec: 90 * 86400 } } }];
    await act(async () => { chronic(el).click(); });
    await settle();
    expect(m.calls.at(-1)).toMatchObject({ status: 'chronic', prio: 'P1,P2,P3' });
    expect(params(el).get('prio')).toBe('P1'); // açık görünümün süzgeci yerinde
    const badge = row(el, 'SocketTimeoutException').querySelector('.badge')!;
    expect(badge.textContent).toBe('Chronic');
    expect(badge.getAttribute('title')).toContain('chronic · 4,321 total');
    // Aylardır süren grubun yanında "new" durmaz; başka durum yazılır.
    expect([...row(el, 'SocketTimeoutException').querySelectorAll('.badge')].map(b => b.textContent)).not.toContain('new');
    expect(el.querySelector('[data-testid="inbox-count-sentence"]')?.textContent).toContain('1,634 chronic groups');
    expect(el.textContent).not.toContain('Priority:');
  });
  it('eski kural açıkken sayı yazılmaz, boş görünüm nedenini söyler', async () => {
    m.items = []; m.chronic = { chronicOn: false, chronicCount: 0 };
    const el = await mount('/inbox?status=chronic');
    expect(chronic(el).textContent).toBe('Chronic');
    expect(el.textContent).toContain('The old P1 rule is on');
  });
});

// Liste şablonu K27 (a), 2026-12-18 — satır eylemleri tek ⋯ menüsünde; İlgilenen ve Ekip yalnız gösterir.
describe('/inbox — K27 satır menüsü', () => {
  it('editor: altı eylem (+ yeniden ata) menüde; her biri bugünkü işleyiciyi çağırır', async () => {
    showAllInboxColumns();
    m.items = [{ ...PROBLEM, eventCount: 2 }, EXC];
    const el = await mount('/inbox?prio=P1,P2,P3');
    const r = () => row(el, 'of svc-pay requests are failing');
    // İlgilenen ve Ekip hücrelerinde düğme yok
    const cells = () => r().querySelectorAll('td');
    const head = [...el.querySelectorAll('.page-body thead th')].map(th => th.textContent?.trim() ?? '');
    const at = (l: string) => head.findIndex(h => h.includes(l));
    expect(cells()[at('Assignee')].querySelectorAll('button')).toHaveLength(0);
    expect(cells()[at('Team')].querySelectorAll('button, [role="button"]')).toHaveLength(0);
    expect(cells()[at('Evidence')].querySelectorAll('button')).toHaveLength(0);
    const svcHref = cells()[at('Service')].querySelector('a')!.getAttribute('href');

    let items = await openRowMenu(r());
    expect(items.map(i => i.textContent)).toEqual([
      'Take it', 'Reassign…', 'Real problem', 'Not a problem', 'Show signals (2)', 'Go to service', 'Filter to this team: team-a',
    ]);
    // Servise git: Servis hücresinin bağlantısıyla aynı hedef, gerçek bağlantı
    expect(items.find(i => i.textContent === 'Go to service')!.getAttribute('href')).toBe(svcHref);

    await pickRowMenuItem(items, 'Take it');
    expect(m.api.find(([k]) => k === 'setProblemAssignee')?.[1]).toEqual(['p1', 'op@x']);

    items = await openRowMenu(r());
    const prompt = vi.spyOn(window, 'prompt').mockReturnValue('  team-z ');
    await pickRowMenuItem(items, 'Reassign…');
    expect(prompt).toHaveBeenCalledWith('Assignee (email or team name; empty = unassign):', '');
    expect(m.api.filter(([k]) => k === 'setProblemAssignee').at(-1)?.[1]).toEqual(['p1', 'team-z']);
    prompt.mockRestore();

    await pickRowMenuItem(await openRowMenu(r()), 'Real problem');
    expect(m.api.find(([k]) => k === 'putProblemVerdict')?.[1][0]).toMatchObject({ verdict: 'real' });

    await pickRowMenuItem(await openRowMenu(r()), 'Not a problem');
    expect(document.querySelector('[role="dialog"]')?.textContent).toContain('Why is it not a problem?');
    // Esc diyaloğun İÇİNDEN basılır (odak ilk gerekçede): menü kabının keydown durdurucusu
    // Esc'i yutarsa document'taki Esc katmanı koşmaz ve diyalog açık kalır.
    const dlg = () => document.querySelector('[role="dialog"]');
    const inDlg = dlg()!.contains(document.activeElement) ? document.activeElement! : dlg()!.querySelector('input')!;
    await act(async () => { inDlg.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })); });
    await settle();
    expect(dlg()).toBeNull();
    // Gerekçe seç + onayla → satırın kararı 'noise' ve gerekçesiyle yazılır.
    await pickRowMenuItem(await openRowMenu(r()), 'Not a problem');
    await act(async () => { dlg()!.querySelector<HTMLInputElement>('input[type="radio"][value="expected"]')!.click(); });
    await act(async () => { byText(dlg() as HTMLElement, 'button', 'Mark as not a problem')!.click(); });
    await settle();
    expect(dlg()).toBeNull();
    expect(m.api.filter(([k]) => k === 'putProblemVerdict').at(-1)?.[1][0]).toMatchObject({ verdict: 'noise', reason: 'expected' });
    expect(params(el).has('problem')).toBe(false);

    await pickRowMenuItem(await openRowMenu(r()), 'Show signals');
    expect(el.querySelector('[data-testid="problem-signals"]')?.hasAttribute('hidden')).toBe(false);
    expect((await openRowMenu(r())).map(i => i.textContent)).toContain('Hide signals');
    await pickRowMenuItem([...document.querySelectorAll<HTMLElement>('[role="menu"] [role="menuitem"]')], 'Hide signals');
    expect(el.querySelector('[data-testid="problem-signals"]')?.hasAttribute('hidden')).toBe(true);

    await pickRowMenuItem(await openRowMenu(r()), 'Filter to this team');
    expect(params(el).get('team')).toBe('team-a');
    expect((await openRowMenu(r())).map(i => i.textContent)).toContain('Remove the team filter');
    await pickRowMenuItem([...document.querySelectorAll<HTMLElement>('[role="menu"] [role="menuitem"]')], 'Remove the team filter');
    expect(params(el).has('team')).toBe(false);

    // satır tıkı hiçbir menü eyleminde tetiklenmedi
    expect(params(el).has('problem')).toBe(false);
  });

  it('klavye: tetik Tab durağı, Enter menüyü açar, satırı açmaz', async () => {
    const el = await mount();
    const trig = rowMenuTrigger(row(el, 'of svc-pay requests are failing'))!;
    expect(trig.tagName).toBe('BUTTON');
    expect(trig.getAttribute('aria-label')).toBe('Row actions: svc-pay error rate');
    expect(trig.tabIndex).toBe(0);
    trig.focus();
    await act(async () => { trig.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })); });
    await settle();
    expect(document.querySelector('[role="menu"]')).not.toBeNull();
    expect(params(el).has('problem')).toBe(false);
  });

  it('viewer: yazma eylemi yok, okuma eylemleri var; atanan ve karar durumu salt okunur', async () => {
    m.role = 'viewer';
    showAllInboxColumns();
    m.items = [{ ...PROBLEM, assignee: 'team-a', eventCount: 2 }, EXC];
    const el = await mount('/inbox?prio=P1,P2,P3');
    const r = row(el, 'of svc-pay requests are failing');
    const head = [...el.querySelectorAll('.page-body thead th')].map(th => th.textContent?.trim() ?? '');
    expect(r.querySelectorAll('td')[head.findIndex(h => h.includes('Assignee'))].textContent).toContain('team-a');
    const labels = (await openRowMenu(r)).map(i => i.textContent);
    for (const w of ['Take it', 'Reassign…', 'Real problem', 'Not a problem']) expect(labels).not.toContain(w);
    expect(labels).toEqual(['Show signals (2)', 'Go to service', 'Filter to this team: team-a']);
  });
});

// Liste şablonu K29 (a), 2026-12-18 — açıklama paragrafı sekmelerin yanında ⓘ.
describe('/inbox — K29 açıklama ipucu', () => {
  it('ipucu düğmesi sekmelerin yanında, klavyeyle odaklanır, adı açıklama metninin tamamı', async () => {
    const el = await mount();
    const tip = el.querySelector<HTMLButtonElement>('[data-testid="inbox-desc-tip"]')!;
    expect(tip.tagName).toBe('BUTTON');
    expect(tip.closest('.ib-tabs')?.querySelector('[role="tablist"]')).toBeTruthy();
    expect(tip.getAttribute('aria-label')).toBe('Everything needing a human: Problems and open error groups. Events that are not a problem yet are on the Signals tab. Default view: all priorities, Rules + Errors, P1 first. Click a row for its detail.');
    tip.focus();
    expect(document.activeElement).toBe(tip);
    expect(el.querySelector('.page-body p')).toBeNull();
  });
});

describe('/inbox — tam sayfa detay (?problem=)', () => {
  it('tek #content; kuyruk gizli ama mount; geri dönüşte süzgeç ve seçim yerinde', async () => {
    const el = await mount('/inbox?q=svc&prio=P1,P2,P3');
    const box = row(el, 'SocketTimeoutException').querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    act(() => { box.click(); });
    await settle();
    expect(el.textContent).toContain('1 selected');
    act(() => { row(el, 'of svc-pay requests are failing').click(); });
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
