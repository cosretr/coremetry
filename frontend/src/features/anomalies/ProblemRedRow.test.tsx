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

import ProblemRedRow from './ProblemRedRow';
import { epFromOperation, failedCaption, redSourceNote } from './problemRedScope';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const series = [{ groupKey: ['x'], points: [{ time: 1, value: 1 }] }];
const red = (o: Partial<RedSeries>): RedSeries => ({
  state: 'ok', source: 'vm', rps: series, errPct: series, p95: series, p50: series,
  win: { rps: 2, errPct: 4.2, p95Ms: null, avgMs: null }, src: { value: 'metric', why: 'metric', forced: false }, ...o,
} as RedSeries);

let host: HTMLDivElement | null = null;
let root: Root | null = null;
async function mount(scope: Parameters<typeof ProblemRedRow>[0]['scope']): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root!.render(<ProblemRedRow scope={scope} window={{ fromNs: 1e18, toNs: 1e18 + 3600e9 }} problemFromNs={1e18 + 1800e9} problemToNs={1e18 + 3600e9} />);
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
    expect(note(el)).toContain('VictoriaMetrics');
    expect(note(el)).not.toContain('sampled');
    expect(el.querySelector('[data-testid="pd-red-errcap"]')?.textContent).toBe('5.04 of 120 requests per minute failed (window average)');
  });
  it('aynı uç nokta, metrik boş → span ve örnekleme notu', async () => {
    m.red = red({ source: 'span', src: { value: 'span', why: 'metric-empty', forced: false } });
    const el = await mount({ service: 'payments', ep: { method: 'POST', path: '/pay' }, main: 'latency' });
    expect(note(el)).toContain('metric returned no series for this scope → spans');
    expect(note(el)).toContain('span · sampled');
  });
  it('RPC girişi → span (uç nokta sayfası metni)', async () => {
    m.red = red({ source: 'span', src: { value: 'span', why: 'rpc', forced: false } });
    const el = await mount({ service: 'payments', ep: epFromOperation('PaymentService/Charge'), main: null });
    expect((m.epArgs.at(-1) as unknown[])[0]).toEqual({ service: 'payments', method: '', path: 'PaymentService/Charge', entry: 'rpc' });
    expect(note(el)).toContain('RPC / messaging entry');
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
    m.red = red({ state: 'nometric' });
    const el = await mount({ service: 'payments', ep: null, main: null });
    expect(el.querySelectorAll('[data-panel]')).toHaveLength(3);
  });
});

describe('redSourceNote / failedCaption', () => {
  it('ana grafik VM, satır span → fark yazılır', () => {
    const std = { evidence: { source: 'vm', sampled: false } } as never;
    expect(redSourceNote({ source: 'span', src: { value: 'span', why: 'metric-empty', forced: false } }, std, 'en'))
      .toBe('metric returned no series for this scope → spans · span · sampled · main chart: VM · not sampled; these charts: span · sampled');
  });
  it('hız ya da oran yoksa altyazı yok', () => {
    expect(failedCaption({ rps: null, errPct: 3, p95Ms: null, avgMs: null }, 'en')).toBe('');
  });
});
