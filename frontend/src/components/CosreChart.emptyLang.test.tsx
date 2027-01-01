// @vitest-environment jsdom
// Anomali sayfasının boş grafiği arayüz dilinde; sohbetin kendi grafiği Türkçe kalır.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';

vi.mock('@/lib/api', () => ({ api: { spanMetricBatch: async () => ({ series: {} }) } }));
import { CosreChart, type CosreChartPresentation } from './CosreChart';

async function text(presentation?: CosreChartPresentation) {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const host = document.createElement('div');
  const root = createRoot(host);
  await act(async () => {
    root.render(<QueryClientProvider client={new QueryClient()}><CosreChart spec={{ service: 'checkout', agg: 'p99' }} presentation={presentation} /></QueryClientProvider>);
  });
  await vi.waitFor(async () => { await act(async () => { await Promise.resolve(); }); expect(host.textContent).toContain('—'); });
  const out = { text: host.textContent, width: (host.firstElementChild as HTMLElement).style.maxWidth };
  act(() => root.unmount());
  return out;
}

it('sayfa kendi dilini ve tam genişliği verir', async () => {
  expect(await text({ title: 'GET /cart · p99 latency', emptyNote: 'No series.', noData: 'no data', wide: true }))
    .toEqual({ text: 'GET /cart · p99 latency — no dataNo series.', width: '' });
});

it('sohbette eski metin ve genişlik', async () => {
  const chat = await text();
  expect(chat.text).toContain('— veri yok');
  expect(chat.width).toBe('560px');
});
