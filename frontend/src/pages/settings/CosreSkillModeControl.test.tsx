// @vitest-environment jsdom
// CosreSkillModeControl.test.tsx — v0.10.2501: döngü-önce turun skill kipi.
// Pinler: alan yokken varsayılan (server) seçili, yardım metni "henüz
// ölçülmedi" ile biter, başka değerin tıklaması PUT {skillMode}, admin
// olmayan salt okunur.
import { describe, it, expect, vi, afterEach, beforeAll } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  get: (() => Promise.resolve({ state: true, style: false, verification: 'enforce' })) as () => Promise<unknown>,
  put: vi.fn((skillMode: string) => Promise.resolve({ state: true, style: false, verification: 'enforce', skillMode })),
}));
vi.mock('@/lib/api', () => ({
  api: {
    cosreConversationSettings: () => m.get(),
    putCosreConversationSkillMode: (v: string) => m.put(v),
  },
}));

import { CosreSkillModeControl, SKILL_MODE_DEFAULT, SKILL_MODE_HINT } from './CosreSkillModeControl';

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
  await act(async () => { root!.render(<QueryClientProvider client={qc}><CosreSkillModeControl canEdit={canEdit} /></QueryClientProvider>); });
  await tick();
  return host;
}
const radios = (el: HTMLElement) => [...el.querySelectorAll<HTMLButtonElement>('[data-testid="cosre-skill-mode"] [role="radio"]')];

describe('CosreSkillModeControl', () => {
  it('alan yokken varsayılan (server) seçili; Kapalı tıklanınca skillMode=off yazar', async () => {
    expect(SKILL_MODE_DEFAULT).toBe('server');
    expect(SKILL_MODE_HINT.endsWith('Varsayılan açık; gerçek bir modelle henüz ölçülmedi.')).toBe(true);
    const el = await render(true);
    const [off, server, model] = radios(el);
    expect(radios(el)).toHaveLength(3);
    expect(server.getAttribute('aria-checked')).toBe('true');
    expect(model.getAttribute('aria-checked')).toBe('false');
    await act(async () => { off.click(); });
    await tick();
    expect(m.put).toHaveBeenCalledWith('off');
  });
  it('admin değilse seçenekler kapalı', async () => {
    const el = await render(false);
    expect(radios(el).every(b => b.disabled)).toBe(true);
  });
});
