// @vitest-environment jsdom
// CosreToolExamplesControl.test.tsx — araç dizisi örnekleri dilim 1.
// Pinler: alan yokken varsayılan (off) seçili, yardım metni istemin
// değişmediğini söyler, Gölge tıklaması PUT {toolExamples: shadow}, admin
// olmayan salt okunur.
import { describe, it, expect, vi, afterEach, beforeAll } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  get: (() => Promise.resolve({ state: true, style: false, verification: 'enforce' })) as () => Promise<unknown>,
  put: vi.fn((toolExamples: string) => Promise.resolve({ state: true, style: false, verification: 'enforce', toolExamples })),
}));
vi.mock('@/lib/api', () => ({
  api: {
    cosreConversationSettings: () => m.get(),
    putCosreConversationToolExamples: (v: string) => m.put(v),
  },
}));

import { CosreToolExamplesControl, TOOL_EXAMPLES_DEFAULT, TOOL_EXAMPLES_HINT } from './CosreToolExamplesControl';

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
  await act(async () => { root!.render(<QueryClientProvider client={qc}><CosreToolExamplesControl canEdit={canEdit} /></QueryClientProvider>); });
  await tick();
  return host;
}
const radios = (el: HTMLElement) => [...el.querySelectorAll<HTMLButtonElement>('[data-testid="cosre-tool-examples"] [role="radio"]')];

describe('CosreToolExamplesControl', () => {
  it('alan yokken varsayılan (off) seçili; Gölge tıklanınca toolExamples=shadow yazar', async () => {
    expect(TOOL_EXAMPLES_DEFAULT).toBe('off');
    expect(TOOL_EXAMPLES_HINT).toContain('istem değişmez');
    const el = await render(true);
    const [off, shadow, on] = radios(el);
    expect(radios(el)).toHaveLength(3);
    expect(off.getAttribute('aria-checked')).toBe('true');
    expect(on.getAttribute('aria-checked')).toBe('false');
    await act(async () => { shadow.click(); });
    await tick();
    expect(m.put).toHaveBeenCalledWith('shadow');
  });
  it('admin değilse seçenekler kapalı', async () => {
    const el = await render(false);
    expect(radios(el).every(b => b.disabled)).toBe(true);
  });
});
