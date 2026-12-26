// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { settleUntil } from '@/test/actWait';
import type { CHHealthcheckResponse } from '@/lib/types';

const m = vi.hoisted(() => ({ calls: [] as boolean[], fail: false, data: null as unknown }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    chHealthcheck: async (refresh: boolean) => { m.calls.push(refresh); if (m.fail) throw new Error('bağlantı yok'); return m.data; } } };
});
import { ClickhouseHealthcheck } from './ClickhouseHealthcheck';

const DATA: CHHealthcheckResponse = {
  summary: '2 konu ilgi istiyor, en acili: Disk. 1 kontrol ölçülemedi.', state: 'bad', mode: 'cluster', generatedAt: 1,
  checks: [
    { id: 'disk', title: 'Disk', state: 'bad', sentence: 'En dolu disk ch-01 üzerinde: %96.', todo: 'Saklama süresini kısaltın.', details: ['ch-01: 9 TiB'], sql: ['SELECT 1'], link: '/settings/retention', linkLabel: 'Saklama süresi' },
    { id: 'replica-diff', title: 'Kopyalar arası fark', state: 'warn', sentence: 'x', link: '#replica-consistency', linkLabel: 'Kart' },
    { id: 'slow', title: 'Yavaş sorgular', state: 'unmeasured', sentence: 'Ölçülemedi: query_log kapalı.' },
    { id: 'merges', title: 'Birleştirmeler', state: 'ok', sentence: '3 birleştirme sürüyor.' },
    { id: 'mvs', title: 'Özet tablolar', state: 'ok', sentence: 'Hepsi yerinde.' },
  ],
};

let host: HTMLElement; let root: Root; let qc: QueryClient;
async function mount() {
  host = document.createElement('div'); document.body.appendChild(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => { root = createRoot(host); root.render(<QueryClientProvider client={qc}><MemoryRouter><ClickhouseHealthcheck /></MemoryRouter></QueryClientProvider>); });
  await settleUntil(() => qc.isFetching() === 0 && !host.textContent!.includes('kontrol ediliyor'), 'kontrol yerleşti');
}
beforeEach(() => { m.calls = []; m.fail = false; m.data = DATA; });
afterEach(() => { act(() => root.unmount()); host.remove(); });

describe('ClickhouseHealthcheck', () => {
  it('önce özet, sonra en acil; sağlıklılar tek kapalı satırda', async () => {
    await mount();
    const text = host.textContent!;
    expect(text.indexOf(DATA.summary)).toBeLessThan(text.indexOf('En dolu disk'));
    expect([...host.querySelectorAll('section > ul > li')].map(li => li.getAttribute('data-check'))).toEqual(['disk', 'replica-diff', 'slow']);
    const healthy = host.querySelector('details[data-healthy]') as HTMLDetailsElement;
    expect(healthy.open).toBe(false);
    expect(healthy.querySelector('summary')!.textContent).toBe('2 kontrol sağlıklı: Birleştirmeler, Özet tablolar');
  });
  it('ayrıntı kapalı gelir; renk yalnız sapan durumda; bağlantılar doğru', async () => {
    await mount();
    expect([...host.querySelectorAll('details')].every(d => !(d as HTMLDetailsElement).open)).toBe(true);
    expect(host.querySelector('[data-check=disk] .text-\\(--err\\)')).not.toBeNull();
    expect(host.querySelector('[data-check=slow]')!.innerHTML).not.toMatch(/--err|--warn/);
    expect(host.querySelector('a[href="/settings/retention"]')).not.toBeNull();
    expect(host.querySelector('a[href="#replica-consistency"]')).not.toBeNull();
    expect(host.textContent).toContain('Ne yapmalı?');
  });
  it('uygulama yolu olmayan bağlantı çizilmez', async () => {
    m.data = { ...DATA, checks: [{ ...DATA.checks[0], link: '//baska.example/x' }] };
    await mount();
    expect(host.querySelector('a')).toBeNull();
    expect(host.textContent).toContain('En dolu disk');
  });
  it('sayfayla bir kez okur, düğme sunucuyu zorlar', async () => {
    await mount();
    expect(m.calls).toEqual([false]);
    const btn = [...host.querySelectorAll('button')].find(b => b.textContent!.includes('Yeniden kontrol et'))!;
    act(() => btn.click());
    await settleUntil(() => qc.isFetching() === 0 && m.calls.length === 2, 'ikinci ölçüm');
    expect(m.calls).toEqual([false, true]);
  });
  it('istek düşerse yeşil göstermez', async () => {
    m.fail = true;
    await mount();
    expect(host.textContent).toContain('Sağlık kontrolü koşamadı');
    expect(host.textContent).toContain('bağlantı yok');
  });
});
