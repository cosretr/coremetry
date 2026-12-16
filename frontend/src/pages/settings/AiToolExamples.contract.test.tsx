// @vitest-environment jsdom
// AiToolExamples.contract.test.tsx — araç dizisi örnekleri dilim 1: havuz
// listesi (şablonlanmış soru + araç sırası), tek eylem Gizle / Geri aç (doğru
// kimlik ve bayrakla POST), boşken ayarı anan mesaj.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '@/test/radixJsdom';
import { MemoryRouter } from 'react-router';
import type { ToolExample } from '@/lib/types';

const api = vi.hoisted(() => ({
  aiToolExamples: vi.fn(async (..._a: unknown[]) => ({ mode: 'off', poolMax: 500, examples: [] as unknown[] })),
  aiToolExampleHide: vi.fn(async (..._a: unknown[]) => ({}) as unknown),
}));
vi.mock('@/lib/api', () => ({ api }));

import { AiToolExamples, stepText } from './AiToolExamples';

const ex = (id: string, over: Partial<ToolExample> = {}): ToolExample => ({
  v: 1, id, team: 'team-a', questionTpl: '<servis> son 1 saatte neden yavaş', tokens: ['servis', 'yavas'],
  steps: [{ tool: 'resolve_entity', args: { name: '<servis>' } }, { tool: 'service_health', args: { service: '<servis>', range_s: '3600' } }],
  at: 1765880000000, builtAt: 1765890000000, ...over,
});

let host: HTMLDivElement | null = null; let root: Root | null = null;
function render(): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  act(() => { root!.render(<MemoryRouter><QueryClientProvider client={qc}><AiToolExamples /></QueryClientProvider></MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  for (const f of Object.values(api)) f.mockReset();
});
const tick = async () => { for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); }); };
const button = (el: ParentNode, text: string) =>
  Array.from(el.querySelectorAll('button')).filter(b => b.textContent?.trim() === text) as HTMLButtonElement[];

describe('AiToolExamples', () => {
  it('boş + kapalı: ayarı anan mesaj', async () => {
    api.aiToolExamples.mockResolvedValue({ mode: 'off', poolMax: 500, examples: [] });
    const el = render();
    await tick();
    expect(el.textContent).toContain('ayar kapalı');
  });

  it('satır: şablonlanmış soru, araç sırası, Gizle → POST hidden=true; gizli satır Geri aç', async () => {
    api.aiToolExamples.mockResolvedValue({ mode: 'shadow', poolMax: 500, examples: [ex('toolex-1'), ex('toolex-2', { hidden: true })] });
    api.aiToolExampleHide.mockResolvedValue({});
    const el = render();
    await tick();
    expect(el.textContent).toContain('<servis> son 1 saatte neden yavaş');
    expect(el.textContent).toContain('resolve_entity → service_health');
    expect(el.textContent).toContain('gölge · 2 / 500 · 1 gizli');
    expect(button(el, 'Geri aç')).toHaveLength(1);
    const hide = button(el, 'Gizle');
    expect(hide).toHaveLength(1);
    await act(async () => { hide[0].click(); });
    await tick();
    expect(api.aiToolExampleHide).toHaveBeenCalledWith('toolex-1', true);
  });

  it('stepText: argüman şekli', () => {
    expect(stepText({ tool: 'find_traces', args: { service: '<servis>', sort: 'slowest' } })).toBe('find_traces(service=<servis>, sort=slowest)');
    expect(stepText({ tool: 'list_my_services' })).toBe('list_my_services()');
  });
});
