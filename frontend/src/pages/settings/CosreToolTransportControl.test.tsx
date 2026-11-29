// @vitest-environment jsdom
// CosreToolTransportControl.test.tsx — v0.10.2495 (loop-first audit dilim 1):
// araç taşıma kipi. Pinler: alan yokken v2 (v0.10.2497 varsayılanı), v1 tıklaması
// PUT {toolTransport:'v1'}, yardım satırı "Varsayılan açık; gerçek bir modelle
// henüz ölçülmedi." ile biter, admin olmayan salt okunur.
import { describe, it, expect, vi, afterEach, beforeAll } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  get: (() => Promise.resolve({ state: true, style: false, verification: 'enforce' })) as () => Promise<unknown>,
  put: vi.fn((toolTransport: string) => Promise.resolve({ state: true, style: false, verification: 'enforce', toolTransport })),
}));
vi.mock('@/lib/api', () => ({
  api: {
    cosreConversationSettings: () => m.get(),
    putCosreConversationToolTransport: (v: string) => m.put(v),
  },
}));

import { CosreToolTransportControl, TOOL_TRANSPORT_HINT } from './CosreToolTransportControl';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
beforeAll(() => {
  (globalThis as unknown as Record<string, unknown>).ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} };
});
let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; m.put.mockClear(); });
const tick = () => act(async () => { await new Promise(r => setTimeout(r, 0)); });

async function render(canEdit: boolean): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><CosreToolTransportControl canEdit={canEdit} /></QueryClientProvider>); });
  await tick();
  return host;
}
const radio = (el: HTMLElement, label: string) =>
  [...el.querySelectorAll<HTMLButtonElement>('[data-testid="cosre-tool-transport"] [role="radio"]')].find(b => b.textContent === label)!;

describe('CosreToolTransportControl', () => {
  it('alan yokken v2; v1 toolTransport yazar; yardım varsayılan cümlesiyle biter', async () => {
    expect(TOOL_TRANSPORT_HINT.endsWith('Varsayılan açık; gerçek bir modelle henüz ölçülmedi.')).toBe(true);
    const el = await render(true);
    expect(radio(el, 'v2').getAttribute('aria-checked')).toBe('true');
    await act(async () => { radio(el, 'v1').click(); });
    await tick();
    expect(m.put).toHaveBeenCalledWith('v1');
  });
  it('admin değilse seçenekler kapalı', async () => {
    const el = await render(false);
    expect(radio(el, 'v1').disabled).toBe(true);
  });
});
