// @vitest-environment jsdom
// AiProfilesPanel.thinkingSwitchKind.test.tsx — v0.10.2656: "Thinking switch"
// seçimi yalnız OpenAI-uyumlu profilde; alanı olmayan eski profil Automatic
// gösterir; seçilen değer gövdeye thinkingSwitchKind olarak gider.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import type { AIProfilesPayload } from '@/lib/types';

const api = vi.hoisted(() => ({
  putAIProfile: vi.fn(async (..._a: unknown[]) => ({ profiles: [], defaultProfile: 'old', surfaceMap: {} })),
}));
vi.mock('@/lib/api', () => ({ api }));

import { AiProfilesPanel } from './AiProfilesPanel';
import { ConfirmGate } from '@/components/coremetry/Confirm';

let host: HTMLDivElement | null = null; let root: Root | null = null;
const payload: AIProfilesPayload = {
  defaultProfile: 'old',
  surfaceMap: {},
  profiles: [
    { id: 'old', label: 'Old router', provider: 'openai', baseUrl: 'http://router.invalid/v1', model: 'qwen-x', hasKey: true, default: true, effectiveToolset: 'full' },
    { id: 'rsn', label: 'Reasoning router', provider: 'openai', baseUrl: 'http://router.invalid/v1', model: 'qwen-y', hasKey: true, thinkingSwitchKind: 'reasoning', effectiveToolset: 'full' },
    { id: 'ant', label: 'Anthropic', provider: 'anthropic', model: 'x', hasKey: true, effectiveToolset: 'full' },
  ],
};
function render(): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><ConfirmGate><AiProfilesPanel payload={payload} onChange={() => {}} /></ConfirmGate></MemoryRouter>); });
  return host;
}
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; document.body.innerHTML = ''; api.putAIProfile.mockClear(); });

const kindSelect = (): HTMLSelectElement | null => {
  const l = Array.from(document.querySelectorAll('label')).find(x => x.textContent?.trim() === 'Thinking switch');
  return l ? (document.getElementById(l.htmlFor) as HTMLSelectElement | null) : null;
};
const editBtn = (h: HTMLElement, label: string) => Array.from(h.querySelectorAll('tr')).find(r => r.textContent?.includes(label))!.querySelector('button')!;
const cancel = () => act(() => { (Array.from(document.querySelectorAll('button')).find(b => b.textContent === 'Vazgeç') as HTMLButtonElement).click(); });
const submit = async () => { await act(async () => { (document.getElementById('ai-profile-form') as HTMLFormElement).requestSubmit(); }); };

describe('AiProfilesPanel thinkingSwitchKind', () => {
  it('yalnız openai profilinde; eski profil Automatic gösterir', () => {
    const h = render();
    act(() => { editBtn(h, 'Anthropic').click(); });
    expect(kindSelect()).toBeNull();
    cancel();
    act(() => { editBtn(h, 'Old router').click(); });
    const sel = kindSelect();
    expect(sel).not.toBeNull();
    expect(sel!.value).toBe('');
    expect(sel!.selectedOptions[0].textContent).toContain('Automatic');
    cancel();
    act(() => { editBtn(h, 'Reasoning router').click(); });
    expect(kindSelect()!.value).toBe('reasoning');
  });
  it('seçilen değer gövdeye gider', async () => {
    const h = render();
    act(() => { editBtn(h, 'Old router').click(); });
    const sel = kindSelect()!;
    act(() => {
      sel.value = 'reasoning';
      sel.dispatchEvent(new Event('change', { bubbles: true }));
    });
    await submit();
    expect(api.putAIProfile).toHaveBeenCalledWith('old', expect.objectContaining({ thinkingSwitchKind: 'reasoning' }));
  });
  it('üst düzey enable_thinking seçeneği var ve gövdeye gider', async () => {
    const h = render();
    act(() => { editBtn(h, 'Old router').click(); });
    const sel = kindSelect()!;
    const opt = Array.from(sel.options).find(o => o.value === 'enable_thinking');
    expect(opt?.textContent).toBe('Top-level field (enable_thinking)');
    act(() => {
      sel.value = 'enable_thinking';
      sel.dispatchEvent(new Event('change', { bubbles: true }));
    });
    await submit();
    expect(api.putAIProfile).toHaveBeenCalledWith('old', expect.objectContaining({ thinkingSwitchKind: 'enable_thinking' }));
  });
  it('dokunulmayan eski profil otomatik olarak kaydedilir', async () => {
    const h = render();
    act(() => { editBtn(h, 'Old router').click(); });
    await submit();
    expect(api.putAIProfile).toHaveBeenCalledWith('old', expect.objectContaining({ thinkingSwitchKind: '' }));
  });
});
