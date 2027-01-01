// @vitest-environment jsdom
//
// v0.10.2512 — yan istek satırı: kaynak servis / uç nokta sayfasıyla AYNI kancalardan
// (useServiceRed / useEndpointRed → pickRedSrc). Kancalar burada taklit: kaynak
// kararı (metrik / metrik boş → span / RPC → span) redSource.test.ts'te
// tablo testli; burada satırın kancayı doğru kapsamla çağırdığı ve kaynağı
// sayfalardaki metinle yazdığı pinlenir.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { RedSeries } from '@/features/entityTrio/data';

const m = vi.hoisted(() => ({ ep: null as unknown, epArgs: [] as unknown[], svcArgs: [] as unknown[], red: null as unknown }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/features/entityTrio/data', () => ({
  useServiceRed: (...a: unknown[]) => { m.svcArgs.push(a); return m.red; },
  useEndpointRed: (...a: unknown[]) => { m.epArgs.push(a); return m.red; },
}));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: { ariaLabel: string; unit: string }) => <div data-panel={p.ariaLabel} data-unit={p.unit} />,
}));

import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import ProblemRedRow from './ProblemRedRow';
import { epFromOperation, failedCaption, redSourceNote, trPossessive } from './problemRedScope';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const series = [{ groupKey: ['x'], points: [{ time: 1, value: 1 }] }];
const P0 = 1e18 + 1800e9;
// İstek hızı 2/s; hata %10 Problem öncesinde, %4,2 Problem penceresinde (altyazı yalnız pencereden).
const rps = [{ groupKey: ['x'], points: [{ time: 1e18, value: 2 }, { time: P0 + 60e9, value: 2 }, { time: P0 + 120e9, value: 2 }] }];
const errPct = [{ groupKey: ['x'], points: [{ time: 1e18, value: 10 }, { time: P0 + 60e9, value: 4.2 }, { time: P0 + 120e9, value: 4.2 }] }];
const red = (o: Partial<RedSeries>): RedSeries => ({
  state: 'ok', source: 'vm', rps, errPct, p95: series, p50: series,
  win: { rps: 2, errPct: 4.2, p95Ms: null, avgMs: null }, src: { value: 'metric', why: 'metric', forced: false }, ...o,
} as RedSeries);

let host: HTMLDivElement | null = null;
let root: Root | null = null;
async function mount(scope: Parameters<typeof ProblemRedRow>[0]['scope']): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root!.render(<QueryClientProvider client={new QueryClient()}><ProblemRedRow scope={scope} window={{ fromNs: 1e18, toNs: 1e18 + 3600e9 }} problemFromNs={1e18 + 1800e9} problemToNs={1e18 + 3600e9} /></QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  return host;
}
const note = (el: HTMLElement) => el.querySelector('[data-testid="pd-red-src"]')?.textContent ?? '';

beforeEach(() => { m.epArgs = []; m.svcArgs = []; });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

describe('ProblemRedRow', () => {
  it('uç nokta kapsamı + metrik kaynağı: gecikme ana sinyalse çizilmez', async () => {
    m.red = red({});
    const el = await mount({ service: 'payments', ep: { method: 'POST', path: '/pay' }, main: 'latency' });
    expect((m.epArgs.at(-1) as unknown[])[0]).toEqual({ service: 'payments', method: 'POST', path: '/pay' });
    expect((m.svcArgs.at(-1) as unknown[])[3]).toBe(false); // servis kancası kapalı (istek yok)
    expect(el.querySelector('[data-testid="pd-red-latency"]')).toBeNull();
    expect(el.querySelector('[data-testid="pd-red-errors"]')).not.toBeNull();
    expect(el.querySelector('[data-testid="pd-red-rate"]')).not.toBeNull();
    expect(el.querySelector('[data-testid="pd-red-row"] .grid-2')).not.toBeNull();
    expect(note(el)).toBe('Small charts are from metrics (route: POST /pay). Shaded: the Problem since ' + note(el).split('since ')[1]);
    expect(note(el)).not.toMatch(/→|VM ·|sampled/);
    expect(el.querySelector('[data-testid="pd-red-errcap"]')?.textContent).toBe('In the Problem window 5 of 120 requests per minute failed.');
  });
  it('aynı uç nokta, metrik boş → span ve örnekleme notu', async () => {
    m.red = red({ source: 'span', src: { value: 'span', why: 'metric-empty', forced: false } });
    const el = await mount({ service: 'payments', ep: { method: 'POST', path: '/pay' }, main: 'latency' });
    expect(note(el)).toContain('Small charts are from sampled spans (no metric series for this scope).');
  });
  it('RPC girişi → span (uç nokta sayfası metni)', async () => {
    m.red = red({ source: 'span', src: { value: 'span', why: 'rpc', forced: false } });
    const el = await mount({ service: 'payments', ep: epFromOperation('PaymentService/Charge'), main: null });
    expect((m.epArgs.at(-1) as unknown[])[0]).toEqual({ service: 'payments', method: '', path: 'PaymentService/Charge', entry: 'rpc' });
    expect(note(el)).toContain('Small charts are from sampled spans (RPC entry, no route metric).');
    expect(el.querySelector('[data-testid="pd-red-row"] .grid-3')).not.toBeNull();
  });
  it('servis kapsamı: uç nokta kancası kapalı (anahtar null)', async () => {
    m.red = red({});
    await mount({ service: 'payments', ep: null, main: 'errors' });
    expect((m.epArgs.at(-1) as unknown[])[0]).toBeNull();
    expect((m.svcArgs.at(-1) as unknown[])[0]).toBe('payments');
    expect((m.svcArgs.at(-1) as unknown[])[3]).toBe(true);
  });
  it('yükleniyor / veri yok / okunamadı kartın içinde (panel durumu)', async () => {
    const none = { rps: [], errPct: [], p95: [], p50: [] };
    m.red = red({ state: 'nometric', ...none });
    let el = await mount({ service: 'payments', ep: null, main: null });
    expect(el.querySelectorAll('[data-panel]')).toHaveLength(3);
    act(() => { root?.unmount(); }); host?.remove();
    m.red = red({ state: 'error', ...none });
    el = await mount({ service: 'payments', ep: null, main: null });
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('Try again');
    act(() => { root?.unmount(); }); host?.remove();
    m.red = red({ state: 'error' }); // seri geldi, yalnız pencere özeti okunamadı
    el = await mount({ service: 'payments', ep: null, main: null });
    expect(el.querySelectorAll('[data-panel]')).toHaveLength(3);
  });
});

describe('yanıt süresi Problem cümlesinin istatistiğiyle (v0.10.2515)', () => {
  it('medyan → p50 serisi', async () => {
    m.red = red({ p50: [{ groupKey: ['p50'], points: [{ time: 1, value: 1 }] }] });
    const el = await mount({ service: 'payments', ep: null, main: null, stat: 'p50' });
    expect(el.querySelector('[data-testid="pd-red-latency"] [data-panel]')?.getAttribute('data-panel')).toBe('Response time (p50)');
  });
  it('p99 kaynakta yok → p95 ve başlık söyler', async () => {
    m.red = red({});
    const el = await mount({ service: 'payments', ep: null, main: null, stat: 'p99' });
    expect(el.querySelector('[data-testid="pd-red-latency"] [data-panel]')?.getAttribute('data-panel')).toBe('Response time (p95, p99 not available here)');
  });
  it('istatistik yok → p95', async () => {
    m.red = red({});
    const el = await mount({ service: 'payments', ep: null, main: null });
    expect(el.querySelector('[data-testid="pd-red-latency"] [data-panel]')?.getAttribute('data-panel')).toBe('Response time (p95)');
  });
});

describe('redSourceNote / failedCaption (v0.10.2515)', () => {
  const vmStd = { evidence: { source: 'vm', sampled: false } } as never;
  const spanStd = { evidence: { source: 'span', sampled: true } } as never;
  const vm = { source: 'vm' as const, src: { value: 'metric' as const, why: 'metric' as const, forced: false } };
  const sp = { source: 'span' as const, src: { value: 'span' as const, why: 'family-spans' as const, forced: false } };
  it.each([
    ['ikisi metrik + route', vm, vmStd, 'POST /pay', 'tr', 'Tüm grafikler metrikten (route: POST /pay).'],
    ['küçükler span, ana metrik', sp, vmStd, '', 'tr', "Küçük grafikler örneklenmiş span'lerden (bu serviste istek metriği yok); ana grafik metrikten."],
    ['küçükler metrik, ana span', vm, spanStd, '', 'en', 'Small charts are from metrics; the main chart is from sampled spans.'],
    ['ikisi span', sp, spanStd, '', 'en', 'All charts are from sampled spans (this service has no request metric).'],
  ] as const)('%s', (_n, r, std, route, lang, want) => {
    expect(redSourceNote(r, std, lang, route)).toBe(want);
    expect(redSourceNote(r, std, lang, route)).not.toMatch(/→|VM ·/);
  });
  it('altyazı yalnız Problem penceresinden (TR)', () => {
    expect(failedCaption({ rps, errPct }, P0, 1e18 + 3600e9, 'tr')).toBe("Problem penceresinde dakikada 120 isteğin 5'i başarısız.");
  });
  it('dakikada 1\'den az başarısız: kesir yazılmaz', () => {
    const low = [{ groupKey: ['x'], points: [{ time: P0 + 60e9, value: 0.1 }] }];
    expect(failedCaption({ rps, errPct: low }, P0, 1e18 + 3600e9, 'tr')).toBe("Problem penceresinde dakikada 120 istekten 1'den azı başarısız.");
    expect(failedCaption({ rps, errPct: low }, P0, 1e18 + 3600e9, 'en')).toBe('In the Problem window fewer than 1 of 120 requests per minute failed.');
  });
  it.each([[1, "1'i"], [2, "2'si"], [3, "3'ü"], [6, "6'sı"], [9, "9'u"], [10, "10'u"], [40, "40'ı"], [70, "70'i"], [100, "100'ü"], [2000, "2.000'i"]] as const)('TR ek %s', (n, want) => {
    expect(`${n.toLocaleString('tr-TR')}${trPossessive(n)}`).toBe(want);
  });
  it('pencerede nokta yoksa altyazı yok', () => {
    expect(failedCaption({ rps, errPct }, 1e19, 1e19 + 1, 'en')).toBe('');
  });
});
