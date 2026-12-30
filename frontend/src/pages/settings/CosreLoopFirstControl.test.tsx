// @vitest-environment jsdom
// CosreLoopFirstControl.test.tsx — v0.10.2497 (loop-first audit dilim 3):
// döngü-önce tur kipinin kitlesi. Pinler: alan yokken Herkes (v0.10.2497
// varsayılanı), tıklama PUT {loopFirst}, yardım satırı "Varsayılan açık; gerçek
// bir modelle henüz ölçülmedi." ile biter,
// team kitlesinde takım listesi düzenlenir (Kaydet PUT {loopFirstTeams}; boş
// liste "kimse"), admin olmayan salt okunur.
import { describe, it, expect, vi, afterEach, beforeAll } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  get: (() => Promise.resolve({ state: true, style: false, verification: 'enforce' })) as () => Promise<unknown>,
  put: vi.fn((loopFirst: string) => Promise.resolve({ state: true, style: false, verification: 'enforce', loopFirst })),
  putTeams: vi.fn((loopFirstTeams: string[]) => Promise.resolve({ state: true, loopFirst: 'team', loopFirstTeams })),
}));
vi.mock('@/lib/api', () => ({
  api: {
    cosreConversationSettings: () => m.get(),
    putCosreConversationLoopFirst: (v: string) => m.put(v),
    putCosreConversationLoopFirstTeams: (v: string[]) => m.putTeams(v),
  },
}));

import { CosreLoopFirstControl, LOOP_FIRST_HINT, LOOP_FIRST_TEAMS_HINT, parseLoopFirstTeams } from './CosreLoopFirstControl';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
beforeAll(() => {
  (globalThis as unknown as Record<string, unknown>).ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} };
});
let host: HTMLDivElement | null = null;
let root: Root | null = null;
const base = m.get;
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; m.put.mockClear(); m.putTeams.mockClear(); m.get = base; });
const tick = () => act(async () => { await new Promise(r => setTimeout(r, 0)); });

async function render(canEdit: boolean): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><CosreLoopFirstControl canEdit={canEdit} /></QueryClientProvider>); });
  await tick();
  return host;
}
const radio = (el: HTMLElement, label: string) =>
  [...el.querySelectorAll<HTMLButtonElement>('[data-testid="cosre-loop-first"] [role="radio"]')].find(b => b.textContent === label)!;

describe('CosreLoopFirstControl', () => {
  it('alan yokken Herkes; Kapalı loopFirst=off yazar; yardım varsayılan cümlesiyle biter', async () => {
    expect(LOOP_FIRST_HINT.endsWith('Varsayılan açık; gerçek bir modelle henüz ölçülmedi.')).toBe(true);
    const el = await render(true);
    expect(radio(el, 'Herkes').getAttribute('aria-checked')).toBe('true');
    expect(el.querySelector('[data-testid="cosre-loop-first-teams"]')).toBeNull();
    await act(async () => { radio(el, 'Kapalı').click(); });
    await tick();
    expect(m.put).toHaveBeenCalledWith('off');
  });
  it('takım listesi ayrıştırması: satır ya da virgül, kırpılmış, tekil', () => {
    expect(parseLoopFirstTeams(' platform \npayments, Platform\n\n')).toEqual(['platform', 'payments']);
    expect(parseLoopFirstTeams('')).toEqual([]);
  });
  it('team kitlesinde takım listesi düzenlenir; Kaydet loopFirstTeams yazar', async () => {
    expect(LOOP_FIRST_TEAMS_HINT).toContain('kimse kapsamda değil');
    m.get = () => Promise.resolve({ state: true, loopFirst: 'team', loopFirstTeams: ['platform'] });
    const el = await render(true);
    const box = el.querySelector<HTMLTextAreaElement>('[data-testid="cosre-loop-first-teams"] textarea')!;
    expect(box.value).toBe('platform');
    const save = [...el.querySelectorAll<HTMLButtonElement>('[data-testid="cosre-loop-first-teams"] button')].find(b => b.textContent === 'Kaydet')!;
    expect(save.disabled).toBe(true); // düzenlenmedi
    const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!;
    await act(async () => { setter.call(box, 'platform\npayments'); box.dispatchEvent(new Event('input', { bubbles: true })); });
    expect(el.querySelector('[data-testid="cosre-loop-first-teams-count"]')!.textContent).toBe('2 takım');
    await act(async () => { save.click(); });
    await tick();
    expect(m.putTeams).toHaveBeenCalledWith(['platform', 'payments']);
  });
  it('admin değilse seçenekler ve takım listesi kapalı', async () => {
    m.get = () => Promise.resolve({ state: true, loopFirst: 'team', loopFirstTeams: ['platform'] });
    const el = await render(false);
    expect(radio(el, 'Kapalı').disabled).toBe(true);
    expect(el.querySelector<HTMLTextAreaElement>('[data-testid="cosre-loop-first-teams"] textarea')!.disabled).toBe(true);
    expect(el.querySelector('[data-testid="cosre-loop-first-teams"] button')).toBeNull();
  });
});
