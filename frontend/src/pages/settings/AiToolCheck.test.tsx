// @vitest-environment jsdom
// AiToolCheck.test.tsx — v0.10.2504: Ayarlar › CoSRE, profil başına "Araç çağrısını sına".
// Ölçülen sözleşme: üç sınama satırı + tek karar rozeti + talimat; ilk deneme cevap alamadıysa
// diğer iki satır "koşmadı"; istek düşerse hata satırı; paneldeki düğme profil kimliğiyle TEK
// istek atar ve sonucu tablonun altında gösterir. Profil ve servis adları uydurmadır.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import { settleUntil } from '@/test/actWait';
import type { AIProfilesPayload, AIToolCheckProbe, AIToolCheckResult } from '@/lib/types';

const api = vi.hoisted(() => ({ toolCheckAIProfile: vi.fn(async (_id: string): Promise<unknown> => ({})) }));
vi.mock('@/lib/api', () => ({ api }));

import { AiToolCheck, TOOL_CHECK_BUTTON, type ToolCheckState } from './AiToolCheck';
import { AiProfilesPanel } from './AiProfilesPanel';
import { ConfirmGate } from '@/components/coremetry/Confirm';

const probe = (id: AIToolCheckProbe['id'], over: Partial<AIToolCheckProbe> = {}): AIToolCheckProbe => ({
  id, status: 200, ms: 840, finishReason: 'tool_calls', source: 'struct', calls: 1, argsValid: true,
  reasoningLen: 120, textLen: 0, promptTokens: 320, completionTokens: 60, ...over,
});
const WORKS: AIToolCheckResult = {
  profile: 'loc', verdict: 'works', instruction: 'Araç çağrısı çalışıyor.',
  probes: [probe('single'), probe('parallel', { calls: 2 }), probe('low_budget', { finishReason: 'length', argsValid: false })],
};
const REJECTED: AIToolCheckResult = {
  profile: 'loc', verdict: 'tools_rejected', instruction: 'Sunucu araçlı isteği reddediyor.',
  probes: [
    probe('single', { status: 400, finishReason: '', source: 'none', calls: 0, argsValid: false, error: 'http', detail: 'tool choice requires a server flag' }),
    probe('parallel', { status: 0, skipped: true }), probe('low_budget', { status: 0, skipped: true }),
  ],
};
const payload: AIProfilesPayload = {
  defaultProfile: 'loc', surfaceMap: {},
  profiles: [{ id: 'loc', label: 'Yerel model', provider: 'openai', baseUrl: 'http://model-a:8000/v1', model: 'model-a', hasKey: true, default: true, effectiveToolset: 'full' }],
};

let host: HTMLDivElement | null = null; let root: Root | null = null;
function mount(node: React.ReactNode): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(node); });
  return host;
}
const show = (result: ToolCheckState) => mount(<AiToolCheck label="Yerel model" result={result} />);
beforeEach(() => { api.toolCheckAIProfile.mockReset(); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; document.body.innerHTML = ''; });

const row = (h: HTMLElement, id: string) => h.querySelector<HTMLElement>(`tr[data-probe="${id}"]`)!;

describe('AiToolCheck — araç çağrısı sınaması', () => {
  it('üç satır + karar + talimat; kesik argüman ve çift çağrı görünür', () => {
    const h = show(WORKS);
    expect(h.querySelector('[data-tool-check="loc"]')!.getAttribute('data-verdict')).toBe('works');
    expect(h.querySelectorAll('tbody tr[data-probe]')).toHaveLength(3);
    expect(h.textContent).toContain('Çalışıyor');
    expect(h.querySelector('[data-tool-check-instruction]')!.textContent).toBe(WORKS.instruction);
    expect(row(h, 'single').textContent).toContain('yapılandırılmış (tool_calls)');
    expect(row(h, 'single').textContent).toContain('eksiksiz, geçerli JSON');
    expect(row(h, 'single').textContent).toContain('320 / 60');
    expect(row(h, 'parallel').textContent).toContain('× 2');
    expect(row(h, 'low_budget').textContent).toContain('length');
    expect(row(h, 'low_budget').textContent).toContain('geçersiz ya da kesik');
  });

  it('ilk deneme reddedildi: durum + hata sınıfı, diğer iki satır koşmadı', () => {
    const h = show(REJECTED);
    expect(h.textContent).toContain('Sunucu araçları reddediyor');
    expect(row(h, 'single').textContent).toContain('400 · sunucu hatası');
    expect(row(h, 'single').querySelector('td[title]')!.getAttribute('title')).toBe('tool choice requires a server flag');
    for (const id of ['parallel', 'low_budget']) {
      expect(row(h, id).querySelectorAll('td')).toHaveLength(2);
      expect(row(h, id).textContent).toContain('koşmadı');
    }
  });

  it('istek düşerse tablo yok, hata satırı var', () => {
    const h = show({ profile: 'loc', failed: 'HTTP 403' });
    expect(h.querySelector('table')).toBeNull();
    expect(h.textContent).toContain('Sınama tamamlanamadı: HTTP 403');
  });

  it('paneldeki düğme profil kimliğiyle tek istek atar, sonuç tablonun altında', async () => {
    api.toolCheckAIProfile.mockImplementation(async () => WORKS);
    const h = mount(<MemoryRouter><ConfirmGate><AiProfilesPanel payload={payload} onChange={() => {}} /></ConfirmGate></MemoryRouter>);
    expect(h.querySelector('[data-tool-check]')).toBeNull();
    const btn = Array.from(h.querySelectorAll('button')).find(b => b.textContent?.includes(TOOL_CHECK_BUTTON))!;
    act(() => { btn.click(); });
    await settleUntil(() => !!h.querySelector('[data-tool-check="loc"]'), 'sınama sonucu');
    expect(api.toolCheckAIProfile.mock.calls).toEqual([['loc']]);
    expect(h.querySelector('[data-tool-check="loc"]')!.getAttribute('aria-label')).toContain('Yerel model');
    expect(h.querySelectorAll('tr[data-probe]')).toHaveLength(3);
  });
});
