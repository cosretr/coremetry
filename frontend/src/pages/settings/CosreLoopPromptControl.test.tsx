// @vitest-environment jsdom
// CosreLoopPromptControl.test.tsx — v0.10.2497 (loop-first audit dilim 4):
// döngü-önce istem varyantı. Pinler: alan yokken varsayılan değer seçili,
// diğer değerin tıklaması PUT {loopPrompt}, admin olmayan salt okunur.
import { describe, it, expect, vi, afterEach, beforeAll } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  get: (() => Promise.resolve({ state: true, style: false, verification: 'enforce' })) as () => Promise<unknown>,
  put: vi.fn((loopPrompt: string) => Promise.resolve({ state: true, style: false, verification: 'enforce', loopPrompt })),
}));
vi.mock('@/lib/api', () => ({
  api: {
    cosreConversationSettings: () => m.get(),
    putCosreConversationLoopPrompt: (v: string) => m.put(v),
  },
}));

import { CosreLoopPromptControl, LOOP_PROMPT_DEFAULT, LOOP_PROMPT_HINT } from './CosreLoopPromptControl';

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
  await act(async () => { root!.render(<QueryClientProvider client={qc}><CosreLoopPromptControl canEdit={canEdit} /></QueryClientProvider>); });
  await tick();
  return host;
}
const radio = (el: HTMLElement, label: string) =>
  [...el.querySelectorAll<HTMLButtonElement>('[data-testid="cosre-loop-prompt"] [role="radio"]')].find(b => b.textContent === label)!;
const OTHER = LOOP_PROMPT_DEFAULT === 'v1' ? 'v2' : 'v1';

describe('CosreLoopPromptControl', () => {
  it('alan yokken varsayılan seçili; diğer değer loopPrompt yazar', async () => {
    expect(LOOP_PROMPT_DEFAULT).toBe('v2');
    expect(LOOP_PROMPT_HINT.endsWith('Varsayılan açık; gerçek bir modelle henüz ölçülmedi.')).toBe(true);
    const el = await render(true);
    expect(radio(el, LOOP_PROMPT_DEFAULT).getAttribute('aria-checked')).toBe('true');
    await act(async () => { radio(el, OTHER).click(); });
    await tick();
    expect(m.put).toHaveBeenCalledWith(OTHER);
  });
  it('admin değilse seçenekler kapalı', async () => {
    const el = await render(false);
    expect(radio(el, OTHER).disabled).toBe(true);
  });
});
