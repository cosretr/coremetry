// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import type { ProblemEngineReport } from '@/lib/types';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const m = vi.hoisted(() => ({ mode: vi.fn(), report: vi.fn(), save: vi.fn() }));
vi.mock('@/lib/api', async orig => {
  const real = await orig<typeof import('@/lib/api')>();
  return { ...real, api: { ...real.api, problemEngine: m.mode, problemEngineReport: m.report, saveProblemEngine: m.save } };
});
import { ProblemEngineTab, engineSummary } from './ProblemEngineTab';

const REPORT: ProblemEngineReport = {
  at: 1.79e18, mode: 'shadow', oldOpen: 7, newOpen: 2, newAnalysis: 0, both: 6, oldOnly: 1, newOnly: 1, oldUnmeasured: 0, wouldSend: 1,
  rows: [
    { id: 'a', status: 'open', priority: 'P1', title: 'Ortak veritabanı anadb hata veriyor', startedAt: 1.79e18, confidence: 'strong', affectedN: 5, oldN: 6, verdict: 'both' },
    { id: 'b', status: 'open', priority: 'P2', title: 'kart servisinde yavaşlama', startedAt: 1.79e18, affectedN: 1, oldN: 0, verdict: 'new_only' },
  ],
  oldRows: [{ id: 'x', ruleId: 'builtin-x', service: 'fatura', startedAt: 1.79e18, verdict: 'old_only' }],
  rowsDropped: 0, oldRowsDropped: 0,
  read: { durationMs: 20, mlTruncated: false, resolvedTruncated: false, topologyTruncated: false, failedTicks: 0 },
};

let root: Root | undefined;
let host: HTMLElement | undefined;
afterEach(() => { act(() => root?.unmount()); host?.remove(); vi.clearAllMocks(); });

async function mount() {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><MemoryRouter><ProblemEngineTab /></MemoryRouter></QueryClientProvider>);
  });
  await vi.waitFor(() => { expect(m.report).toHaveBeenCalled(); });
  await act(async () => { await Promise.resolve(); });
  return host;
}

describe('ProblemEngineTab', () => {
  it('özet: kaç kayıt kaç Problemde toplandı', () => {
    expect(engineSummary(REPORT)).toBe('Problemler listesinde 7 açık kayıt var. Yeni motor bunların 6 tanesini 1 Problemde topluyor. Listede olmayan 1 Problem daha görüyor.');
    expect(engineSummary({ ...REPORT, oldOpen: 0, newOpen: 0 })).toBe('Açık sorun yok.');
  });

  it('iki listeyi gösterir; kutu kapatınca kip off yazılır', async () => {
    m.mode.mockResolvedValue({ mode: 'shadow' });
    m.report.mockResolvedValue(REPORT);
    m.save.mockResolvedValue({ mode: 'off' });
    const el = await mount();
    await vi.waitFor(() => { expect(el.textContent).toContain('Ortak veritabanı anadb hata veriyor'); });
    expect(el.textContent).toContain('Yeni motor sorun saymadı');
    const box = el.querySelector('[role="checkbox"]') as HTMLElement;
    await vi.waitFor(() => { expect(box.getAttribute('aria-checked')).toBe('true'); });
    await act(async () => { box.click(); });
    await vi.waitFor(() => { expect(m.save.mock.calls[0]?.[0]).toBe('off'); });
    await vi.waitFor(() => { expect(box.getAttribute('aria-checked')).toBe('false'); });
  });

  it('rapor yokken boş hâl', async () => {
    m.mode.mockResolvedValue({ mode: 'off' });
    m.report.mockResolvedValue(null);
    const el = await mount();
    await vi.waitFor(() => { expect(el.textContent).toContain('Karşılaştırma kapalı.'); });
  });
});
