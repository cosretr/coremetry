// @vitest-environment jsdom
// AiTab.keyReveal.test.tsx — v0.10.2496: Settings › CoSRE'de kayıtlı anahtarın gösterimi iki
// yerde bağlı (sağlayıcı formu = küresel anahtar, profil diyaloğu = o profil) ve secret
// sözleşmesini BOZMAZ: gösterilen anahtar Kaydet'le geri yazılmaz (boş = koru aynen), sekme
// ya da diyalog kapanınca silinir, React Query önbelleğine girmez. Anahtarlar uydurma.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { AIKeyRevealTarget, AISettingsInput } from '@/lib/types';
import { ConfirmGate } from '@/components/coremetry/Confirm';
import { settleUntil } from '@/test/actWait';

const GLOBAL = 'ZQ7x-FAKE-global-key';
const PROFILE = 'Nd8s-FAKE-profile-key';
const api = vi.hoisted(() => {
  const profiles = [
    { id: 'main', label: 'Ana model', provider: 'anthropic', model: 'm', hasKey: true, default: true, effectiveToolset: 'full' },
    { id: 'bare', label: 'Anahtarsız', provider: 'openai', baseUrl: 'http://llm.example.test/v1', model: 'm', hasKey: false, effectiveToolset: 'full' },
  ];
  const settings = { provider: 'anthropic', model: '', baseUrl: '', hasKey: true, enabled: true, profiles, defaultProfile: 'main', surfaceMap: {} };
  return {
    getAISettings: vi.fn(async () => settings),
    putAISettings: vi.fn(async (s: AISettingsInput) => ({ ...settings, provider: s.provider, hasKey: true })),
    revealAIKey: vi.fn(async (t: AIKeyRevealTarget) => ({ apiKey: t.scope === 'global' ? 'ZQ7x-FAKE-global-key' : 'Nd8s-FAKE-profile-key' })),
    aiBudget: vi.fn(async () => ({ budget: {} })),
    aiChatRetention: vi.fn(async () => ({ days: 90 })),
    aiTurnLimits: vi.fn(async () => ({ perHour: 60, perDay: 300 })),
    aiThinking: vi.fn(async () => ({ surfaces: [], stats: [], profiles: [] })),
    aiGeneralQuestions: vi.fn(async () => ({ allow: true })),
    cosreV2Flag: vi.fn(async () => ({ enabled: false })),
    cosreBriefingSettings: vi.fn(async () => ({ enabled: false, window_s: 10800, refresh_interval_s: 300, ttl_s: 600, envs: [''], llm_phrasing: true, thresholds: {} })),
    aiToolsets: vi.fn(async (..._a: unknown[]) => ({ toolsets: [], disabled: [], rev: 0 })),
  };
});
vi.mock('@/lib/api', () => ({ api }));
vi.mock('@/components/AuthProvider', async orig => ({ ...(await orig<typeof import('@/components/AuthProvider')>()), useAuthRole: () => 'admin' }));

import { AITab } from './AiTab';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

let host: HTMLDivElement | null = null; let root: Root | null = null; let qc: QueryClient;
function render(): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => {
    root!.render(
      <MemoryRouter initialEntries={['/settings/ai']}>
        <QueryClientProvider client={qc}><ConfirmGate><AITab /></ConfirmGate></QueryClientProvider>
      </MemoryRouter>,
    );
  });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  api.putAISettings.mockClear(); api.revealAIKey.mockClear();
});
const SHOW = 'button[aria-label="Kayıtlı anahtarı göster"]';
const providerForm = (el: HTMLElement) =>
  Array.from(el.querySelectorAll('form')).find(f => /API key/i.test(f.textContent ?? '') && Array.from(f.querySelectorAll('button')).some(b => b.textContent?.trim() === 'Kaydet'));
// Anahtar alanı = göz düğmesini (aria-pressed; etiketi göster / gizle arasında değişir) taşıyan alan kabının girdisi.
const keyInput = (scope: ParentNode) => scope.querySelector('button[aria-pressed]')!.closest('[data-cm-field]')!.querySelector<HTMLInputElement>('input')!;
const dialog = () => document.body.querySelector<HTMLElement>('[role="dialog"]');
const tab = (el: HTMLElement, re: RegExp) => Array.from(el.querySelectorAll<HTMLElement>('[role="tab"]')).find(t => re.test(t.textContent ?? ''))!;
const selectTab = (t: HTMLElement) => { act(() => { t.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })); t.click(); }); };
const rowButton = (el: HTMLElement, row: string, label: string) =>
  Array.from(Array.from(el.querySelectorAll('tbody tr')).find(r => r.textContent?.includes(row))!.querySelectorAll('button')).find(b => b.textContent?.trim() === label)!;

describe('Settings › CoSRE — kayıtlı anahtar gösterimi', () => {
  it('sağlayıcı formu: küresel anahtar gösterilir; Kaydet onu geri yazmaz; sekme kapanınca silinir', async () => {
    const el = render();
    await settleUntil(() => !!providerForm(el)?.querySelector(SHOW), 'sağlayıcı formu + göz düğmesi');
    const form = providerForm(el)!;
    act(() => { form.querySelector<HTMLButtonElement>(SHOW)!.click(); });
    await settleUntil(() => keyInput(providerForm(el)!).value === GLOBAL, 'küresel anahtar gösterildi');
    expect(api.revealAIKey).toHaveBeenCalledWith({ scope: 'global' });
    expect(JSON.stringify(qc.getQueryCache().getAll().map(q => q.state.data))).not.toContain(GLOBAL);

    await act(async () => { form.requestSubmit(); });
    await settleUntil(() => api.putAISettings.mock.calls.length === 1, 'PUT');
    expect((api.putAISettings.mock.calls[0][0] as AISettingsInput).apiKey).toBe(''); // boş = saklı korunur

    selectTab(tab(el, /Source toolsets|Kaynak araç setleri/));
    await settleUntil(() => !providerForm(el), 'sağlayıcı sekmesi söküldü');
    expect(document.body.innerHTML).not.toContain(GLOBAL);
    selectTab(tab(el, /Sağlayıcı ve profiller/));
    await settleUntil(() => !!providerForm(el)?.querySelector(SHOW), 'sağlayıcı sekmesi geri');
    expect(keyInput(providerForm(el)!).type).toBe('password');
    expect(keyInput(providerForm(el)!).value).toBe('');
    expect(api.revealAIKey).toHaveBeenCalledTimes(1);
  });

  it('profil diyaloğu: o profilin anahtarı; diyalog kapanınca silinir; anahtarsız profilde düğme yok', async () => {
    const el = render();
    await settleUntil(() => el.querySelectorAll('tbody tr').length >= 2, 'profil tablosu');
    act(() => { rowButton(el, 'Ana model', 'Düzenle').click(); });
    await settleUntil(() => !!dialog()?.querySelector(SHOW), 'diyalogda göz düğmesi');
    act(() => { dialog()!.querySelector<HTMLButtonElement>(SHOW)!.click(); });
    await settleUntil(() => !!dialog()?.querySelector<HTMLInputElement>('input[readonly]'), 'profil anahtarı gösterildi');
    expect(dialog()!.querySelector<HTMLInputElement>('input[readonly]')!.value).toBe(PROFILE);
    expect(api.revealAIKey).toHaveBeenCalledWith({ scope: 'profile', profile: 'main' });

    act(() => { Array.from(dialog()!.querySelectorAll('button')).find(b => b.textContent?.trim() === 'Vazgeç')!.click(); });
    await settleUntil(() => !dialog(), 'diyalog kapandı');
    expect(document.body.innerHTML).not.toContain(PROFILE);
    act(() => { rowButton(el, 'Ana model', 'Düzenle').click(); });
    await settleUntil(() => !!dialog()?.querySelector(SHOW), 'diyalog yeniden açıldı');
    expect(keyInput(dialog()!).type).toBe('password');
    expect(keyInput(dialog()!).value).toBe('');
    expect(api.revealAIKey).toHaveBeenCalledTimes(1);

    act(() => { Array.from(dialog()!.querySelectorAll('button')).find(b => b.textContent?.trim() === 'Vazgeç')!.click(); });
    await settleUntil(() => !dialog(), 'diyalog kapandı');
    act(() => { rowButton(el, 'Anahtarsız', 'Düzenle').click(); });
    await settleUntil(() => !!dialog()?.querySelector('input[type="password"]'), 'anahtarsız profil diyaloğu');
    expect(dialog()!.querySelector(SHOW)).toBeNull();
  });
});
