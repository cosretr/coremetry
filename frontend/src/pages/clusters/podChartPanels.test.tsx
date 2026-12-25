// @vitest-environment jsdom
// v0.10.2696 (D3) — pod grafikleri monte edilerek: ek okuma beklerken ya da düştüğünde CPU ve bellek
// yine çizilir; kısıtlama kartı boş cevabın nedenini yazar. Çizim stub'lı (jsdom'da canvas yok).
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const m = vi.hoisted(() => ({ resources: (): Promise<unknown> => Promise.resolve({}), throttle: (): Promise<unknown> => Promise.resolve({}), calls: [] as string[], win: undefined as number | undefined }));
vi.hoisted(() => { window.matchMedia = ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} })) as unknown as typeof window.matchMedia; });
vi.mock('@/lib/api', () => ({ api: {
  clusterPodDetail: async () => ({ trend: [{ bucket: 60, cpuCores: 0.3, memBytes: 100 }, { bucket: 120, cpuCores: 0.4, memBytes: 100 }], rateWindowSec: m.win }),
  clusterPodResources: () => { m.calls.push('resources'); return m.resources(); },
  clusterPodThrottle: () => { m.calls.push('throttle'); return m.throttle(); },
} }));
vi.mock('@/components/MultiLineChart', () => ({
  MultiLineChart: (p: { unit?: string; series: { groupKey: string[] }[]; thresholds?: { value: number }[] }) =>
    <i data-chart={p.unit} data-series={p.series.map(s => s.groupKey[0]).join(',')} data-lines={(p.thresholds ?? []).map(x => x.value).join(',')} />,
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' }));

import { ThanosTrendPanel } from './TrendPanel';
import { PodThrottlePanel } from './PodThrottlePanel';

let host: HTMLElement; let root: Root;
beforeEach(() => { m.calls = []; m.win = undefined; host = document.createElement('div'); document.body.appendChild(host); });
afterEach(() => { act(() => root.unmount()); host.remove(); });
async function mount(el: React.ReactNode, retry: false | undefined = undefined) {
  const qc = new QueryClient({ defaultOptions: { queries: { retryDelay: 0, retry } } });
  await act(async () => { root = createRoot(host); root.render(<QueryClientProvider client={qc}>{el}</QueryClientProvider>); });
  for (let i = 0; i < 5; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); });
}
const args = { cluster: 'c-0001', namespace: 'shop', pod: 'api-1', fromNs: 0, toNs: 3600e9 };
const chart = (u: string) => host.querySelector(`[data-chart="${u}"]`);
const pts = [{ bucket: 60, value: 0.1 }, { bucket: 120, value: 0.2 }];

it('container kırılımı ve satırsız pod\'da limit çizgileri', async () => {
  m.resources = async () => ({ cpu: [{ name: 'app', points: pts }, { name: 'proxy', points: pts }], running: ['app', 'proxy'],
    containers: [{ container: 'app', cpuLimitCores: 2, cpuRequestCores: 1, memLimitBytes: 512 }] });
  await mount(<ThanosTrendPanel {...args} />);
  expect(chart('cores')?.getAttribute('data-series')).toBe('Toplam,app,proxy');
  expect(chart('cores')?.getAttribute('data-lines')).toBe('2,1');
  expect(chart('bytes')?.getAttribute('data-lines')).toBe('512');
  expect(host.textContent).toContain('limit 2 konteynerin 1 tanesinde tanımlı');
  expect(m.calls).toEqual(['resources']);
});

it('uzun aralıkta CPU başlığı ortalama penceresini yazar; ek okuma düşse de', async () => {
  m.resources = () => Promise.reject(new Error('x'));
  m.win = 7200;
  await mount(<ThanosTrendPanel {...args} />);
  expect(host.textContent).toMatch(/her nokta 2\s?sa.* ortalaması/);
  act(() => root.unmount());
  m.win = 300;
  await mount(<ThanosTrendPanel {...args} />);
  expect(host.textContent).not.toContain('ortalaması');
});

it('ek okuma hiç dönmese de CPU ve bellek çizilir', async () => {
  m.resources = () => new Promise(() => {});
  await mount(<ThanosTrendPanel {...args} row={{ cpuLimitCores: 4 } as never} />);
  expect(chart('cores')?.getAttribute('data-series')).toBe('CPU (cores)');
  expect(chart('cores')?.getAttribute('data-lines')).toBe('4');
  expect(chart('bytes')).not.toBeNull();
});

it('namespace kipi pod okumalarını istemez', async () => {
  await mount(<ThanosTrendPanel cluster="c-0001" namespace="shop" fromNs={0} toNs={1} />);
  expect(m.calls).toEqual([]);
});

it('kısıtlama: seri varsa eşik çizgisiyle çizilir', async () => {
  m.resources = async () => ({ cpu: [], containers: [] });
  m.throttle = async () => ({ series: [{ name: 'app', points: pts }], query: 'q' });
  await mount(<PodThrottlePanel {...args} />);
  expect(chart('percent')?.getAttribute('data-series')).toBe('app');
  expect(chart('percent')?.getAttribute('data-lines')).toBe('50');
});

it.each([
  ['limit yok', { containers: [{ container: 'app', cpuRequestCores: 1 }], cpu: [] }, 'CPU limiti tanımlı değil'],
  ['sayaç yok', { containers: [{ container: 'app', cpuLimitCores: 1 }], cpu: [{ name: 'app', points: pts }] }, 'container_cpu_cfs_*'],
])('kısıtlama boş: %s', async (_n, r, want) => {
  m.resources = async () => r;
  m.throttle = async () => ({ series: [], query: 'q' });
  await mount(<PodThrottlePanel {...args} />);
  expect(chart('percent')).toBeNull();
  expect(host.textContent).toContain(want);
});

it('namespace bilinmiyorsa kart dönüp durmaz, istek atmaz', async () => {
  await mount(<PodThrottlePanel {...args} namespace="" />);
  expect(m.calls).toEqual([]);
  expect(host.textContent).toContain('namespace');
});

it('kısıtlama okunamadı', async () => {
  m.throttle = () => Promise.reject(new Error('x'));
  await mount(<PodThrottlePanel {...args} />);
  expect(host.textContent).toContain('CPU kısıtlaması okunamadı');
});
