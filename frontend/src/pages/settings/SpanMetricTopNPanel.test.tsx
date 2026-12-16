// @vitest-environment jsdom
// SpanMetricTopNPanel.test.tsx — sorgu güvenilirliği FAZ 1 (F5). Yardım metni
// eşiğin GERÇEKTEN uygulandığı ölçütleri söyler: chstore.rankMinCalls oran,
// ortalama, yüzdelik, min ve max'te eşik uygular (yalnız sayım ailesi eşiksiz);
// eşik grup sayısından bağımsızdır ve 0 eşiği kapatır.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '@/test/radixJsdom';

const api = vi.hoisted(() => ({
  getSpanMetricTopN: vi.fn(async (..._a: unknown[]): Promise<unknown> => ({ exact: true, minCalls: 20, defaultMinCalls: 20, maxMinCalls: 100000 })),
  putSpanMetricTopN: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
}));
vi.mock('@/lib/api', () => ({ api }));

import { SpanMetricTopNPanel } from './SpanMetricTopNPanel';

let host: HTMLDivElement | null = null; let root: Root | null = null;
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  vi.clearAllMocks();
});

describe('SpanMetricTopNPanel', () => {
  it('eşik metni ortalama, yüzdelik, min ve max sıralamasını da sayar; 0 kapatır', async () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    act(() => { root!.render(<QueryClientProvider client={qc}><SpanMetricTopNPanel /></QueryClientProvider>); });
    for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 15)); });
    const hint = host.querySelector('.cell-hint')?.textContent ?? '';
    for (const w of ['error-rate', 'average', 'percentile', 'min and max']) {
      expect(hint.toLowerCase()).toContain(w);
    }
    expect(hint).toMatch(/however many groups/i);
    expect(hint).toMatch(/0 turns the minimum off/i);
  });
});
