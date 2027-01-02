// @vitest-environment jsdom
// Backtrace p50/p95/p99 sütunları 5 dakikalık dilimlerin en yüksek değerini pencerenin
// yüzdeliği diye gösteriyordu. Artık: gerçek ortalama + kendi adıyla "en yüksek 5 dk".
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { Lang } from '@/lib/i18n';

const m = vi.hoisted(() => ({ callers: [] as Record<string, unknown>[] }));
const toService = (r: Record<string, unknown>) => ({ ...r, clusters: [], instances: 0, rows: 1, errorRows: 0 });
vi.mock('@/lib/queries', async (orig) => ({
  ...(await orig<typeof import('@/lib/queries')>()),
  useServiceBacktrace: () => ({ isPending: false, isError: false, data: {
    callers: m.callers, services: m.callers.map(toService), truncated: false,
    totals: { calls: 20, errors: 0, services: 2, instances: 0, rows: 2 },
  } }),
}));
vi.mock('@/components/coremetry/entity/EntityLink', () => ({ EntityLink: ({ children }: { children: React.ReactNode }) => <span>{children}</span> }));
import { BacktraceBody } from './ServiceBacktrace';

const row = (callerService: string, avgMs: number, p95: number, p99: number) => ({
  callerService, callerHost: '', callerInstance: '', callerCluster: '', clientAddress: '', userAgent: '',
  calls: 10, errors: 0, errorRate: 0, avgMs, max5mP95Ms: p95, max5mP99Ms: p99, lastSeenNs: 1e18,
});

let el: HTMLElement; let root: Root;
const mount = async (lang: Lang, url = '/') => {
  localStorage.setItem('coremetry.lang', lang);
  await act(async () => root.render(
    <MemoryRouter initialEntries={[url]}><BacktraceBody svc="svc-b" range={{ preset: '3h' }} embedded /></MemoryRouter>));
};
const heads = () => [...el.querySelectorAll('thead th')].map(h => h.textContent!.replace(/[↕▼▲]/g, '').replace(/\u00A0/g, ' ').trim());
const cells = (i: number) => [...el.querySelectorAll('tbody tr')].map(r => r.querySelectorAll('td')[i].textContent);

describe('Backtrace süre sütunları', () => {
  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    localStorage.clear();
    m.callers = [row('svc-a', 100, 900, 950), row('svc-c', 300, 500, 600)];
    el = document.body.appendChild(document.createElement('div')); root = createRoot(el);
  });
  afterEach(async () => { await act(async () => root.unmount()); el.remove(); localStorage.clear(); });

  it.each([
    ['tr', 'Ortalama', 'En yüksek 5 dk p95', 'En yüksek 5 dk p99', 'dilimlerin en yüksek p95'],
    ['en', 'Average', 'Highest 5m p95', 'Highest 5m p99', 'Highest p95 of any 5-minute slice'],
  ] as const)('%s: ortalama gerçek, p50 yok, p95/p99 ne olduğunu söyler', async (lang, avg, p95, p99, tip) => {
    await mount(lang);
    const h = heads();
    const i = h.indexOf(avg);
    expect(h.slice(i, i + 3)).toEqual([avg, p95, p99]);
    expect(h).not.toContain('p50'); expect(h).not.toContain('p95'); expect(h).not.toContain('p99');
    expect(cells(i)[0]).toMatch(/^100/);
    expect(cells(i + 1)[0]).toMatch(/^900/);
    expect(cells(i + 2)[0]).toMatch(/^950/);
    const label = el.querySelectorAll('thead th')[i + 1].querySelector<HTMLElement>('span[title]')!;
    expect(label.title).toContain(tip);
    expect(label.style.whiteSpace).toBe('normal'); // kesilmez, alt satıra iner
  });

  it('sayı birimden ayrılmaz; Shift+→ geniş başlığı daraltmaz, 8 px genişletir', async () => {
    await mount('tr');
    const i = heads().indexOf('En yüksek 5 dk p95');
    const th = el.querySelectorAll<HTMLElement>('thead th')[i];
    expect(th.textContent).toContain('5\u00A0dk');
    const w = () => parseFloat(el.querySelectorAll<HTMLElement>('colgroup col')[i].style.width);
    const before = w();
    await act(async () => { th.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', shiftKey: true, bubbles: true })); });
    expect(w()).toBe(before + 8); // daralmaz
  });

  it('eski p50 sıralaması (bağlantı ve kayıt) ortalamaya göre sıralar', async () => {
    await mount('tr', '/?s_backtrace=p50Ms.desc');
    expect(cells(0).map(c => c!.replace(/^[▸▾]/, ''))).toEqual(['svc-c', 'svc-a']);
    expect(el.querySelector('th[aria-sort="descending"]')!.textContent).toContain('Ortalama');
  });
});
