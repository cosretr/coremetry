// @vitest-environment jsdom
// Backtrace: çağıran servis başına tek satır, kırılım açılınca. Eski düz listenin
// taşıdığı her değer (host, instance, cluster, IP, user-agent, süre, son görülme) kırılımda durur.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';

const m = vi.hoisted(() => ({ q: {} as Record<string, unknown> }));
vi.mock('@/lib/queries', async (orig) => ({
  ...(await orig<typeof import('@/lib/queries')>()),
  useServiceBacktrace: () => m.q,
}));
vi.mock('@/components/coremetry/entity/EntityLink', () => ({
  EntityLink: ({ to, children }: { to: { name: string }; children: React.ReactNode }) => <button type="button" data-testid="svc-link" data-name={to.name}>{children}</button>,
}));
import { BacktraceBody } from './ServiceBacktrace';

const base = { clientAddress: '10.0.0.1', userAgent: 'okhttp/4.12', errors: 0, errorRate: 0, avgMs: 10, max5mP95Ms: 20, max5mP99Ms: 30, lastSeenNs: 1e18 };
const DATA = {
  callers: [
    { ...base, callerService: 'web', callerHost: 'web-1', callerInstance: 'inst-1', callerCluster: 'c1', calls: 70, errors: 7, errorRate: 10 },
    { ...base, callerService: 'web', callerHost: 'web-2', callerInstance: 'web-2', callerCluster: 'c2', calls: 30 },
    { ...base, callerService: 'batch', callerHost: 'batch-1', callerInstance: '', callerCluster: 'c1', calls: 20 },
  ],
  services: [
    { ...base, callerService: 'web', clusters: ['c1', 'c2'], instances: 2, calls: 100, errors: 7, errorRate: 7, rows: 2, errorRows: 1 },
    { ...base, callerService: 'batch', clusters: ['c1'], instances: 1, calls: 20, rows: 1, errorRows: 0 },
  ],
  totals: { calls: 120, errors: 7, services: 2, instances: 3, rows: 3 }, truncated: false,
};

let el: HTMLElement; let root: Root;
const mount = async (embedded = true) => {
  await act(async () => root.render(<MemoryRouter><BacktraceBody svc="svc-b" range={{ preset: '3h' }} embedded={embedded} /></MemoryRouter>));
};
const services = () => [...el.querySelectorAll<HTMLElement>('[data-testid="bt-service"]')];
const details = () => [...el.querySelectorAll<HTMLElement>('[data-testid="bt-detail"]')];
const button = (text: string) => [...el.querySelectorAll('button')].find(b => b.textContent === text)!;
const click = async (x: Element) => { await act(async () => { x.dispatchEvent(new MouseEvent('click', { bubbles: true })); }); };
const search = async (v: string) => {
  const i = el.querySelector('input')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(i, v);
    i.dispatchEvent(new Event('input', { bubbles: true }));
  });
};

describe('Backtrace servis satırları', () => {
  beforeEach(async () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    localStorage.clear(); localStorage.setItem('coremetry.lang', 'tr');
    m.q = { isPending: false, isError: false, data: DATA };
    el = document.body.appendChild(document.createElement('div')); root = createRoot(el);
    await mount();
  });
  afterEach(async () => { await act(async () => root.unmount()); el.remove(); localStorage.clear(); });

  it('kapalı açılır: servis başına tek satır, tek Trace bağlantısı, hatalı satır sayısı', () => {
    expect(services()).toHaveLength(2); expect(details()).toHaveLength(0);
    expect(el.querySelectorAll('.col-actions a')).toHaveLength(2);
    expect(el.querySelector<HTMLAnchorElement>('.col-actions a')!.getAttribute('href')).toContain('web');
    expect(services()[0].textContent).toContain('içindeki 2 satırdan 1 tanesinde hata var');
    expect(services()[0].textContent).toContain('2 cluster');
    expect(services()[0].querySelectorAll('td')[1].title).toBe('c1, c2');
    expect(el.textContent).toMatch(/120\s*gelen çağrı.*7\s*hata \(%5,83\).*2\s*çağıran servis.*3\s*çağıran instance/);
  });

  it('satıra tıklayınca açılır; kırılım bütün değerleri taşır ve genişliği tabloya denktir', async () => {
    await click(services()[0].querySelectorAll('td')[3]);
    expect(details()).toHaveLength(2);
    expect(details()[0].textContent).toContain('web-1 · inst-1 · 10.0.0.1 · c1');
    expect(details()[0].textContent).toContain('okhttp/4.12');
    expect(details()[1].textContent).toContain('web-2 · 10.0.0.1 · c2'); // aynı host / instance bir kez
    const span = [...details()[0].querySelectorAll('td')].reduce((a, c) => a + c.colSpan, 0);
    expect(span).toBe(el.querySelectorAll('thead th').length);
    await click(services()[0].querySelector('button')!);
    expect(details()).toHaveLength(0);
  });

  it('servis bağlantısına tıklamak satırı açmaz', async () => {
    await click(services()[0].querySelector('[data-testid="svc-link"]')!);
    expect(details()).toHaveLength(0);
  });

  it('tümünü aç / kapat', async () => {
    await click(button('Tümünü aç')); expect(details()).toHaveLength(3);
    await click(button('Tümünü kapat')); expect(details()).toHaveLength(0);
  });

  it('arama içerideki satırı bulursa servis kendisi açılır, üst sayılar daralır; Temizle geri alır', async () => {
    await search('web-2');
    expect(services()).toHaveLength(1); expect(details()).toHaveLength(1);
    expect(services()[0].textContent).toContain('içindeki 2 satırdan 1 tanesi eşleşti');
    expect(el.textContent).toMatch(/30\s*gelen çağrı/);
    await search('yok-boyle'); expect(services()).toHaveLength(0);
    await click(button('Temizle')); expect(services()).toHaveLength(2);
  });

  it('liste kesildiyse söyler, servis toplamı değişmez', async () => {
    m.q = { isPending: false, isError: false, data: { ...DATA, truncated: true, totals: { ...DATA.totals, rows: 9 }, services: [{ ...DATA.services[0], rows: 8, calls: 500 }, DATA.services[1]] } };
    await mount();
    expect(el.querySelector('[data-testid="bt-cut"]')!.textContent).toContain('9 satırdan en çok çağrı yapan 3 tanesi');
    expect(services()[0].querySelectorAll('td')[3].textContent).toBe('500');
    await click(services()[0].querySelector('button')!);
    expect(el.textContent).toContain('Bu servisin 8 satırından 6 tanesi listeye girmedi');
    await search('web-2');
    expect(services()[0].querySelectorAll('td')[3].textContent).toBe('≥30');
  });

  it('hesap açıklaması kapalı, bağlantıyla açılır', async () => {
    expect(el.textContent).not.toContain('her 5 dakika için ayrı');
    await click([...el.querySelectorAll('button')].find(b => b.textContent!.includes('Bu sayılar nasıl'))!);
    expect(el.textContent).toContain('her 5 dakika için ayrı');
  });

  it('yükleniyor / hata / boş tablonun içinde; ayrı sayfada genel bakış bağlantısı', async () => {
    m.q = { isPending: true, isError: false }; await mount(false);
    expect(el.textContent).toContain('Servis'); expect(services()).toHaveLength(0);
    expect(el.textContent).not.toContain('gelen çağrı');
    m.q = { isPending: false, isError: true, refetch: () => {} }; await mount();
    expect(el.querySelector('tbody')!.textContent).not.toBe('');
  });

  it('tazeleme düşünce bayat satır ve sayı gösterilmez, hata söylenir', async () => {
    m.q = { isPending: false, isError: true, data: DATA };
    await mount();
    expect(services()).toHaveLength(0);
    expect(el.textContent).toContain('Veri okunamadı');
    expect(el.textContent).not.toMatch(/120\s*gelen çağrı/);
  });

  it('toplamsız yanıt (eski sunucu) sayfayı düşürmez, okunamadı sayılır', async () => {
    m.q = { isPending: false, isError: false, data: { callers: DATA.callers } };
    await mount();
    expect(services()).toHaveLength(0);
    expect(el.textContent).toContain('Veri okunamadı');
  });
});
