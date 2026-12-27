// @vitest-environment jsdom
//
// Sorgu satırında Servis seçilince Operasyon alanı (operatör 2026-12-27:
// "bir service seçtiğimde operasyonlarını da seçmek isterim").
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { QueryRow } from './QueryRow';
import { blankQuery, type BuilderQuery } from './model';

const m = vi.hoisted(() => ({ ops: [] as unknown[][] }));
vi.mock('@/lib/api', () => ({
  api: new Proxy({}, {
    get: (_t, k: string) => (...a: unknown[]) => {
      if (k === 'operationNames') { m.ops.push(a); return Promise.resolve({ names: ['GET /cart', 'POST /cart'], total: 2 }); }
      if (k === 'serviceNames') return Promise.resolve({ names: ['cart-api', 'order-api'], total: 2 });
      return Promise.resolve([]);
    },
  }),
  isCanceled: () => false,
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };

let root: Root | null = null;
let host: HTMLDivElement | null = null;
let now: BuilderQuery;
let writes = 0;
beforeEach(() => {
  m.ops = []; writes = 0; localStorage.clear();
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
});
afterEach(() => { act(() => root?.unmount()); host?.remove(); document.body.innerHTML = ''; });

function Harness({ initial }: { initial: BuilderQuery }) {
  const [q, setQ] = useState(initial);
  now = q;
  return <QueryRow q={q} canRemove canDuplicate onChange={n => { writes++; setQ(n); }} onDuplicate={() => {}} onRemove={() => {}} />;
}
const mount = (over: Partial<BuilderQuery>) =>
  act(() => root!.render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter><Harness initial={{ ...blankQuery('A'), ...over }} /></MemoryRouter>
    </QueryClientProvider>));
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 260)); });
const box = (name: string) => host!.querySelector<HTMLInputElement>(`input[aria-label="${name}"]`);
const OP = 'all operations';
const SVC = 'tüm servisler';
function type(el: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  act(() => { el.focus(); set.call(el, v); el.dispatchEvent(new Event('input', { bubbles: true })); });
}
const NAME = (v: string) => ({ k: 'name', op: '=', v: [v] });

describe('Explore sorgu satırı — Operasyon', () => {
  it('servis yokken alan yok; servisle gelir ve o servisin adlarını arar', async () => {
    mount({});
    expect(box(OP)).toBeNull();
    type(box(SVC)!, 'cart-api');
    await settle();
    expect(box(OP)).not.toBeNull();
    expect(m.ops.at(-1)!.slice(0, 2)).toEqual(['cart-api', '']);
  });

  it('yazarken süzgeç yazılmaz, listeden seçince yazılır; seçmeden çıkınca kutu geri döner', async () => {
    mount({ scope: 'cart-api', filters: [{ k: 'kind', op: '=', v: ['server'] }] });
    await settle();
    type(box(OP)!, 'GET');
    await settle();
    expect(writes).toBe(0);
    act(() => box(OP)!.blur());
    expect(box(OP)!.value).toBe('');
    type(box(OP)!, 'GET /cart');
    await settle();
    expect(now.filters).toEqual([NAME('GET /cart'), { k: 'kind', op: '=', v: ['server'] }]);
    act(() => box(OP)!.blur());
    expect(box(OP)!.value).toBe('GET /cart');
  });

  it('servis değişince operasyon düşer, temizlenince kalır', () => {
    mount({ scope: 'cart-api', filters: [NAME('GET /cart')] as BuilderQuery['filters'] });
    type(box(SVC)!, '');
    expect(now.scope).toBe('');
    expect(now.filters).toEqual([NAME('GET /cart')]);
    type(box(SVC)!, 'order-api');
    expect(now.scope).toBe('order-api');
    expect(now.filters).toEqual([]);
  });

  it('servissiz linkteki operasyon alanda görünür ve servis seçilince kalır', () => {
    mount({ filters: [NAME('GET /cart')] as BuilderQuery['filters'] });
    expect(box(OP)!.value).toBe('GET /cart');
    type(box(SVC)!, 'cart-api');
    expect(now.filters).toEqual([NAME('GET /cart')]);
  });
});
