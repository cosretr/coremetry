// @vitest-environment jsdom
// CosreErrorRateCard.test — 2026-12-19: hata oranı grafik kartı (veri gömülü).
// Grafik STUB (jsdom'da canvas yok); ölçülen: başlık, cari değer, puan rozeti,
// bağlantı, CorePanelMulti'ye giden çizgiler / birim / x aralığı; CosreChart dağıtımı.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const m = vi.hoisted(() => ({ lang: 'tr' as 'tr' | 'en' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: { unit?: string; zeroBase?: boolean; xRange?: { from: number; to: number } | null; items: { name: string; role?: string; dashed?: boolean }[] }) => (
    <div data-cpm="1" data-unit={p.unit} data-zero={String(!!p.zeroBase)} data-x={p.xRange ? `${p.xRange.from}-${p.xRange.to}` : ''}
      data-items={p.items.map(i => `${i.name}:${i.role}:${i.dashed ? 'd' : 's'}`).join('|')} />
  ),
}));

import { CosreChart, type CosreChartSpec } from '@/components/CosreChart';

const FROM = 1_761_912_000_000_000_000;
const spec: CosreChartSpec = {
  source: 'error_rate', service: 'svc-a', agg: 'error_rate', fromNs: FROM, toNs: FROM + 3600e9, stepS: 300,
  points: [{ time: FROM, value: 1 }, { time: FROM + 300e9, value: 4 }],
  baseline: [{ time: FROM, value: 0.5 }, { time: FROM + 300e9, value: 0.6 }],
  current: 2.5, baselineValue: 0.5, deltaPt: 2, href: '/service?name=svc-a&range=custom:1-2',
};

let root: Root | null = null;
let host: HTMLElement | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; });

async function render(s: CosreChartSpec, until = '[data-cpm]'): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient();
  act(() => {
    root = createRoot(host!);
    root.render(<QueryClientProvider client={qc}><MemoryRouter><CosreChart spec={s} /></MemoryRouter></QueryClientProvider>);
  });
  // Tembel parçalar (CosreErrorRateCard + CorePanel stub) soğuk dönüşümde geç gelebilir.
  for (let i = 0; i < 100 && !host.querySelector(until); i++) {
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  }
  return host;
}

describe('CosreErrorRateCard', () => {
  it('TR: başlık, değer, rozet, bağlantı ve çizgiler', async () => {
    m.lang = 'tr';
    const h = await render(spec);
    const card = h.querySelector('[data-err-rate-chart="svc-a"]');
    expect(card).not.toBeNull();
    expect(card!.textContent).toContain('Hata oranı · svc-a');
    expect(h.querySelector('[data-err-rate-current]')!.textContent).toBe('%2,5');
    expect(h.querySelector('[data-err-rate-delta]')!.textContent).toBe('+2,0 puan');
    expect(h.querySelector('[data-err-rate-link]')!.getAttribute('href')).toBe(spec.href);
    const cpm = h.querySelector('[data-cpm]')!;
    expect(cpm.getAttribute('data-items')).toBe('Hatalı span payı (4xx dahil):error:s|Önceki pencere:muted:d');
    expect(cpm.getAttribute('data-unit')).toBe('%');
    expect(cpm.getAttribute('data-zero')).toBe('true');
    expect(cpm.getAttribute('data-x')).toBe(`${FROM / 1e9}-${FROM / 1e9 + 3600}`);
    expect(h.querySelector('[data-err-rate-scope]')).toBeNull();
  });
  it('kapsam çipi: ortam, tüm ortamlar, span çevresi (TR + EN)', async () => {
    m.lang = 'tr';
    let h = await render({ ...spec, env: 'uat' });
    expect(h.querySelector('[data-err-rate-scope]')!.textContent).toBe('ortam: uat');
    act(() => root?.unmount()); host?.remove();
    h = await render({ ...spec, allEnvs: true });
    expect(h.querySelector('[data-err-rate-scope]')!.textContent).toBe('tüm ortamlar');
    act(() => root?.unmount()); host?.remove();
    m.lang = 'en';
    h = await render({ ...spec, spanHalfS: 900 });
    expect(h.querySelector('[data-err-rate-scope]')!.textContent).toBe('±15 min around span');
  });
  it('EN metinleri', async () => {
    m.lang = 'en';
    const h = await render(spec);
    expect(h.textContent).toContain('Error rate · svc-a');
    expect(h.querySelector('[data-err-rate-delta]')!.textContent).toBe('+2.0 pts');
    expect(h.querySelector('[data-cpm]')!.getAttribute('data-items')).toContain('Error span share (4xx incl.)');
  });
  it('güvensiz bağlantı ve boş veri çizilmez', async () => {
    m.lang = 'tr';
    let h = await render({ ...spec, href: 'https://evil.example' });
    expect(h.querySelector('[data-cpm]')).not.toBeNull();
    expect(h.querySelector('[data-err-rate-link]')).toBeNull();
    act(() => root?.unmount()); host?.remove();
    h = await render({ ...spec, points: [] }, '[data-never]');
    expect(h.querySelector('[data-err-rate-chart]')).toBeNull();
  });
});
