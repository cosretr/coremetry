// @vitest-environment jsdom
// AiProfilesPanel.presencePenalty.test.tsx — QA 2026-12-19 ayar deneyi:
// "Presence penalty" alanı saklanan değeri gösterir, girilen değer gövdeye
// sayı olarak gider, boş alan null (temizle → model kartı) gönderir; sunucunun
// uygulanmama notu ipucunda görünür.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import type { AIProfilesPayload } from '@/lib/types';

const api = vi.hoisted(() => ({
  putAIProfile: vi.fn(async (..._a: unknown[]) => ({ profiles: [], defaultProfile: 'gw', surfaceMap: {} })),
}));
vi.mock('@/lib/api', () => ({ api }));

import { AiProfilesPanel } from './AiProfilesPanel';
import { ConfirmGate } from '@/components/coremetry/Confirm';

let host: HTMLDivElement | null = null; let root: Root | null = null;
const payload: AIProfilesPayload = {
  defaultProfile: 'gw',
  surfaceMap: {},
  profiles: [
    { id: 'gw', label: 'Gateway', provider: 'openai', baseUrl: 'http://router.invalid/v1', model: 'qwen-x', hasKey: true, default: true, effectiveToolset: 'full' },
    { id: 'wide', label: 'Wide', provider: 'openai', baseUrl: 'http://router.invalid/v1', model: 'qwen-y', hasKey: true, presencePenalty: 0.5, presencePenaltyNote: 'uygulanmaz: profil düşünmesi açık', effectiveToolset: 'full' },
  ],
};
function render(): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><ConfirmGate><AiProfilesPanel payload={payload} onChange={() => {}} /></ConfirmGate></MemoryRouter>); });
  return host;
}
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; document.body.innerHTML = ''; api.putAIProfile.mockClear(); });

const field = (): HTMLInputElement => {
  const l = Array.from(document.querySelectorAll('label')).find(x => x.textContent?.trim() === 'Presence penalty')!;
  return document.getElementById(l.htmlFor) as HTMLInputElement;
};
const editBtn = (h: HTMLElement, label: string) => Array.from(h.querySelectorAll('tr')).find(r => r.textContent?.includes(label))!.querySelector('button')!;
const submit = async () => { await act(async () => { (document.getElementById('ai-profile-form') as HTMLFormElement).requestSubmit(); }); };
const type = (el: HTMLInputElement, v: string) => act(() => {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  setter.call(el, v);
  el.dispatchEvent(new Event('input', { bubbles: true }));
});

describe('AiProfilesPanel presencePenalty', () => {
  it('boş alan null gönderir (model kartı)', async () => {
    const h = render();
    act(() => { editBtn(h, 'Gateway').click(); });
    expect(field().value).toBe('');
    await submit();
    expect(api.putAIProfile).toHaveBeenCalledWith('gw', expect.objectContaining({ presencePenalty: null }));
  });
  it('girilen değer gövdeye sayı olarak gider', async () => {
    const h = render();
    act(() => { editBtn(h, 'Wide').click(); });
    expect(field().value).toBe('0.5');
    expect(document.body.textContent).toContain('uygulanmaz: profil düşünmesi açık');
    type(field(), '0.25');
    await submit();
    expect(api.putAIProfile).toHaveBeenCalledWith('wide', expect.objectContaining({ presencePenalty: 0.25 }));
  });
});
