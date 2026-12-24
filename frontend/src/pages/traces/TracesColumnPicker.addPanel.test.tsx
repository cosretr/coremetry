// @vitest-environment jsdom
//
// v0.10.2677 — operatör-raporlu: "columns seçeneğini seçen bazı kullanıcılar VDI'larında
// sorun yaşıyor, popup pencerede çıkmıyor; sağa sola kayıyor."
// Kök neden: "+ Add column" paneli (280–360 px, position:absolute) Sütunlar ▾ popover'ının
// (320 px, overflow:auto) İÇİNDE açılıyordu → alttan kırpılıyor + yatay kaydırma; yer kaplayan
// kaydırma çubuğuna basınca da dışarı-tık sayılıp kapanıyordu. jsdom yerleşim ölçmez: burada
// panelin akışta olduğu, çubuğa basışın kapatmadığı ve büyüyünce yeniden yerleştiği pinlenir.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { __resetEscLayers } from '@/lib/escLayer';

vi.mock('@/lib/api', () => ({ api: { attributeKeys: vi.fn(() => Promise.resolve([{ key: 'com.acme.order.id' }])) } }));

import { ColumnManager } from '@/components/ColumnManager';
import { TracesColumnPicker } from './TracesColumnPicker';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement;
let root: Root;
let resized: (() => void) | null = null;
const onAdd = vi.fn();
const btn = (text: string) => [...host.querySelectorAll('button')].find(b => b.textContent?.includes(text))!;
const input = () => host.querySelector<HTMLInputElement>('.ui-popover input');

beforeEach(async () => {
  vi.stubGlobal('ResizeObserver', class {
    constructor(cb: () => void) { resized = cb; }
    observe() {} unobserve() {} disconnect() { resized = null; }
  });
  onAdd.mockClear();
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => root.render(
    <MemoryRouter>
      <TracesColumnPicker order={['time', 'service']} labelOf={id => id} onChange={() => {}} onRemove={() => {}}>
        <ColumnManager inline cols={[]} onAdd={onAdd} />
      </TracesColumnPicker>
    </MemoryRouter>,
  ));
  act(() => host.querySelector<HTMLButtonElement>('button[aria-haspopup="dialog"]')!.click());
  await act(async () => { btn('Add column').click(); });
});
afterEach(() => {
  act(() => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
  __resetEscLayers();
});

describe('Sütunlar ▾ › + Add column', () => {
  it('panel popover içinde AKIŞTA: mutlak konumlu ata yok', () => {
    expect(input()).not.toBeNull();
    const pop = host.querySelector('.ui-popover')!;
    for (let n = input()!.parentElement; n && n !== pop; n = n.parentElement) {
      expect(n.style.position).toBe('');
      expect(n.style.minWidth).toBe('');
    }
  });

  it('popover kaydırma çubuğuna basmak (hedef = popover) paneli kapatmaz', () => {
    act(() => { host.querySelector('.ui-popover')!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true })); });
    expect(input()).not.toBeNull();
  });

  it('anahtar seçilince eklenir; panel art arda ekleme için açık kalır', () => {
    const row = [...host.querySelectorAll<HTMLElement>('.colmgr-inline-list .mono')].find(r => r.textContent === 'com.acme.order.id')!;
    act(() => row.click());
    expect(onAdd).toHaveBeenCalledWith('com.acme.order.id');
    expect(input()).not.toBeNull();
    expect(host.querySelector('.ui-popover')).not.toBeNull();
  });

  it('popover büyüyünce yeniden yerleşir (pencere altından taşmaz)', async () => {
    const pop = host.querySelector<HTMLElement>('.ui-popover')!;
    let height = 200;
    Object.defineProperty(pop, 'offsetHeight', { configurable: true, get: () => height });
    vi.spyOn(host.querySelector('button[aria-haspopup="dialog"]')!, 'getBoundingClientRect')
      .mockReturnValue(new DOMRect(600, 400, 80, 28));
    vi.spyOn(pop, 'getBoundingClientRect')
      .mockImplementation(() => new DOMRect(parseFloat(pop.style.left), parseFloat(pop.style.top), 320, height));
    const frame = () => new Promise(r => requestAnimationFrame(() => r(null)));
    await act(async () => { window.dispatchEvent(new Event('resize')); await frame(); });
    expect(parseFloat(pop.style.top)).toBe(432); // düğmenin altı: 400 + 28 + 4
    height = 500; // "+ Add column" açıldı: 432 + 500 pencereden (768) taşar
    await act(async () => { resized?.(); await frame(); });
    expect(parseFloat(pop.style.top) + 500).toBeLessThanOrEqual(window.innerHeight - 8);
  });

  it('varsayılanlar + 4 k8s sütunu + 1 ekliyken düğme basılabilir, bütün anahtarlar listelenir', async () => {
    const { api } = await import('@/lib/api');
    vi.mocked(api.attributeKeys).mockResolvedValueOnce(Array.from({ length: 120 }, (_, i) => ({ key: `zz.attr${i}` })) as never);
    const cols = ['http.method', 'http.route', 'deployment.environment', 'com.acme.x', 'cluster', 'k8s.namespace.name', 'k8s.pod.name', 'k8s.node.name'];
    act(() => root.render(<MemoryRouter key="k8s"><ColumnManager inline cols={cols} onAdd={onAdd} /></MemoryRouter>));
    expect(btn('Add column').disabled).toBe(false);
    await act(async () => { btn('Add column').click(); });
    const keys = [...host.querySelectorAll('.colmgr-inline-list .mono')].map(r => r.textContent);
    expect(keys.filter(k => k?.startsWith('zz.attr')).length).toBe(120);
    expect(keys).not.toContain('k8s.pod.name');
  });

  it('/traces ColumnManager\'ı `inline` kullanır', () => {
    const src = readFileSync(resolve(__dirname, '../Traces.tsx'), 'utf8');
    expect(src).toMatch(/<ColumnManager inline /);
  });
});
