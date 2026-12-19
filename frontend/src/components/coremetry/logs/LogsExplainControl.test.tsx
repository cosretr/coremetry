// @vitest-environment jsdom
//
// LogsExplainControl.test.tsx — 2026-12-19 (S16). Tek "✨ Logları açıkla":
// varsayılan kapsam, uygun olmayan kapsamın soluk + seçilemez çizilmesi,
// servis kapsamının üstü çizili süzgeç çipleri + notu, ve tıkın CoSRE sohbet
// turunu (coremetry:ai-ask + explainAsk) yayması. Copilot kapalı → çizilmez.
import '@/test/pageJsdom';
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import type { LogsExplainContext, LogsExplainSurface } from '@/lib/logsExplainScope';
import type { LogsExplainScope } from '@/lib/types';
import type { AIAskDetail } from '@/components/ai/aiEvents';
import { LogsExplainControl } from './LogsExplainControl';

const m = vi.hoisted(() => ({ enabled: true as boolean | null }));
vi.mock('@/components/ai/useCopilotEnabled', () => ({ useCopilotEnabled: () => m.enabled }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const BASE: LogsExplainContext = { service: 'svc-a', env: 'prod', search: 'timeout', severity: 17, fromNs: 1e18, toNs: 1e18 + 3600e9 };
let root: Root | null = null; let host: HTMLDivElement | null = null;
const asks: AIAskDetail[] = [];
const onAsk = (e: Event) => asks.push((e as CustomEvent<AIAskDetail>).detail);

async function mount(ctx: LogsExplainContext, surface: LogsExplainSurface, scopes?: LogsExplainScope[]) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  await act(async () => { root!.render(<LogsExplainControl ctx={ctx} surface={surface} scopes={scopes} />); });
}
const trigger = () => document.querySelector<HTMLButtonElement>('[data-testid="logs-explain"]');
const radio = (s: string) => document.querySelector<HTMLInputElement>(`[data-testid="logs-explain-scope-${s}"] input`);
async function open() {
  await act(async () => { trigger()!.dispatchEvent(new MouseEvent('click', { bubbles: true })); });
}

beforeEach(() => { m.enabled = true; asks.length = 0; window.addEventListener('coremetry:ai-ask', onAsk); });
afterEach(() => {
  window.removeEventListener('coremetry:ai-ask', onAsk);
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; document.body.innerHTML = '';
});

describe('LogsExplainControl', () => {
  it('copilot kapalıyken çizilmez', async () => {
    m.enabled = false;
    await mount(BASE, 'logs');
    expect(trigger()).toBeNull();
  });

  it('Logs: satır yok → "Bu sorgunun sonucu" varsayılan; satır ve desen soluk + seçilemez', async () => {
    await mount(BASE, 'logs');
    await open();
    expect(radio('query')!.checked).toBe(true);
    expect(radio('rows')!.disabled).toBe(true);
    expect(radio('pattern')!.disabled).toBe(true);
    expect(radio('service')!.disabled).toBe(false);
    expect(document.querySelector('[data-testid="logs-explain-scope-rows"]')!.getAttribute('aria-disabled')).toBe('true');
    expect(document.querySelector('[data-testid="logs-explain-note"]')).toBeNull();
  });

  it('seçili satır → "Seçili satırlar" varsayılan; gönderim sohbet turu', async () => {
    const row = { tsNs: '1', service: 'svc-a', severity: 'ERROR', body: 'boom', traceId: '' };
    await mount({ ...BASE, rows: [row] }, 'logs');
    await open();
    expect(radio('rows')!.checked).toBe(true);
    await act(async () => { document.querySelector<HTMLButtonElement>('[data-testid="logs-explain-send"]')!.click(); });
    expect(asks).toHaveLength(1);
    expect(asks[0].explainAsk).toMatchObject({ kind: 'logs', id: 'rows' });
    expect(asks[0].explainAsk?.logs?.rows).toHaveLength(1);
    expect(asks[0].question).toContain('1');
  });

  it('servis sekmesi: süzgeç varken varsayılan sorgu; "Servis logları" seçilince gitmeyen süzgeç üstü çizili + not', async () => {
    await mount(BASE, 'service-tab', ['query', 'service']);
    await open();
    expect(radio('query')!.checked).toBe(true);
    expect(radio('rows')).toBeNull();
    await act(async () => { radio('service')!.click(); });
    const off = [...document.querySelectorAll('[data-testid="logs-explain-off"]')].map(e => e.textContent);
    expect(off.length).toBe(2);
    expect(document.querySelector('[data-testid="logs-explain-off"]')!.className).toContain('line-through');
    expect(document.querySelector('[data-testid="logs-explain-note"]')).not.toBeNull();
    await act(async () => { document.querySelector<HTMLButtonElement>('[data-testid="logs-explain-send"]')!.click(); });
    expect(asks[0].explainAsk?.logs).toEqual({ scope: 'service', service: 'svc-a', env: 'prod', fromNs: 1e18, toNs: 1e18 + 3600e9 });
  });

  it('servis sekmesi: süzgeç yoksa "Servis logları" varsayılan, not yok', async () => {
    await mount({ ...BASE, search: '', severity: 0 }, 'service-tab', ['query', 'service']);
    await open();
    expect(radio('service')!.checked).toBe(true);
    expect(document.querySelector('[data-testid="logs-explain-note"]')).toBeNull();
  });

  it('Desenler: seçim yokken "Bu kapsamdaki desenler" varsayılan ve seçilebilir (A11)', async () => {
    await mount(BASE, 'patterns');
    await open();
    expect(radio('pattern')!.checked).toBe(true);
    expect(radio('pattern')!.disabled).toBe(false);
    expect(document.querySelector('[data-testid="logs-explain-scope-pattern"]')!.textContent).toContain('Patterns in this scope') // test ortamı EN;
    await act(async () => { document.querySelector<HTMLButtonElement>('[data-testid="logs-explain-send"]')!.click(); });
    expect(asks[0].explainAsk?.logs?.patternLabel).toBeUndefined();
    expect(asks[0].explainAsk?.logs?.pattern).toBeUndefined();
  });

  it('Desenler: seçili desen → "Bu desen" varsayılan', async () => {
    await mount({ ...BASE, patternPick: { label: 'db pool wait', query: 'body:"db pool"' } }, 'patterns');
    await open();
    expect(radio('pattern')!.checked).toBe(true);
  });
});
