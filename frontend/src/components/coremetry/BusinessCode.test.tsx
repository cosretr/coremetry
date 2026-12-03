// @vitest-environment jsdom
// BusinessCode.test.tsx — v0.10.2514 (iş kodları sözlüğü). Sözleşme: kod
// HEMEN çizilir, ad gelince sona eklenir ("MOB · Mobil"); sözlükte yoksa ya
// da istek düşerse yalnız kod; aynı tikteki kodlar TEK istekte çözülür.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const api = vi.hoisted(() => ({ resolveBusinessCodes: vi.fn(async (..._a: unknown[]): Promise<unknown> => ({ items: [] })) }));
vi.mock('@/lib/api', () => ({ api }));

import { BusinessCode, useBusinessCodeLabels } from './BusinessCode';
import { codesWithNames } from '@/lib/traceChain';

let host: HTMLDivElement | null = null; let root: Root | null = null;
function render(node: React.ReactNode): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>); });
  return host;
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; vi.clearAllMocks(); });
const tick = async () => { for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); }); };

describe('BusinessCode', () => {
  it('kod önce, ad sonra; iki kod tek istekte; sözlükte olmayan yalnız kod', async () => {
    let done: (v: unknown) => void = () => {};
    api.resolveBusinessCodes.mockReturnValueOnce(new Promise(r => { done = r; }));
    const el = render(<><BusinessCode kind="channel" code="MOB" /><BusinessCode kind="function" code="FN1024" /></>);
    const [ch, fn] = Array.from(el.querySelectorAll('[data-business-code]'));
    expect(ch.textContent).toBe('MOB');
    expect(fn.textContent).toBe('FN1024');
    await tick();
    expect(api.resolveBusinessCodes).toHaveBeenCalledTimes(1);
    expect(api.resolveBusinessCodes.mock.calls[0][0]).toEqual([{ kind: 'channel', code: 'MOB' }, { kind: 'function', code: 'FN1024' }]);
    expect(ch.textContent).toBe('MOB'); // cevap gelmeden ad yok
    await act(async () => {
      done({ items: [{ kind: 'channel', code: 'MOB', found: true, name: 'Mobil', stored: 'MOB' }, { kind: 'function', code: 'FN1024', found: false }] });
    });
    await tick();
    expect(ch.textContent).toBe('MOB · Mobil');
    expect(fn.textContent).toBe('FN1024');
  });

  it('istek düşerse kod kalır', async () => {
    api.resolveBusinessCodes.mockRejectedValueOnce(new Error('HTTP 500'));
    const el = render(<BusinessCode kind="channel" code="WEB" />);
    await tick();
    expect(el.textContent).toBe('WEB');
  });

  it('zincir kartı kodları adlarla yazar (traceChain.codesWithNames)', () => {
    expect(codesWithNames(['MOB', 'WEB'], ['Mobil', ''])).toBe('MOB · Mobil, WEB');
    expect(codesWithNames(['FN1024'])).toBe('FN1024');
  });

  it('v0.10.2525 — kod listesi: aynı toplu istek, kodlarla aynı sırada adlar ("" = ad yok)', async () => {
    api.resolveBusinessCodes.mockResolvedValueOnce({ items: [{ kind: 'function', code: 'FNX1', found: true, name: 'Sipariş', stored: 'FNX1' }] });
    function Line() {
      const codes = ['FNX1', 'FNX2'];
      return <span>{codesWithNames(codes, useBusinessCodeLabels('function', codes))}</span>;
    }
    const el = render(<Line />);
    expect(el.textContent).toBe('FNX1, FNX2');
    await tick();
    expect(api.resolveBusinessCodes).toHaveBeenCalledTimes(1);
    expect(el.textContent).toBe('FNX1 · Sipariş, FNX2');
  });
});
