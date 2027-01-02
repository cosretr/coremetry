// @vitest-environment jsdom
// İki şelale varsayılan olarak uzun trace'in ölçeğinde; "Own scale" kendi ölçeğine döner.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { renderToString } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import type { SpanRow } from '@/lib/types';

const MS = 1e6;
const span = (traceId: string, ms: number): SpanRow => ({
  traceId, spanId: `${traceId}-0`, parentSpanId: '', name: 'GET /cart', kind: 'server', serviceName: 'checkout', hostName: 'h',
  startTime: 1e9, endTime: 1e9 + ms * MS, durationMs: ms, statusCode: 'ok', statusMessage: '', attributes: {}, resourceAttributes: {}, events: null, scopeName: '',
});
const m = vi.hoisted(() => ({ scale: {} as Record<string, number | undefined> }));
vi.mock('@/lib/api', () => ({ api: { trace: async (id: string) => ({ traceId: id, spans: [span(id, id === 'aaa' ? 500 : 2000)] }) } }));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/components/TraceWaterfall', () => ({
  TraceWaterfall: ({ spans, scaleNs }: { spans: SpanRow[]; scaleNs?: number }) => { m.scale[spans[0].traceId] = scaleNs; return null; },
}));
import TraceComparePage from './TraceCompare';

it('ortak ölçek varsayılan, düğmeyle kendi ölçeği', async () => {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const host = document.createElement('div'); document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(<QueryClientProvider client={new QueryClient()}><MemoryRouter initialEntries={['/trace/compare?a=aaa&b=bbb']}><TraceComparePage /></MemoryRouter></QueryClientProvider>);
  });
  await vi.waitFor(async () => { await act(async () => { await Promise.resolve(); }); expect(m.scale).toEqual({ aaa: 2000 * MS, bbb: 2000 * MS }); });
  const own = [...host.querySelectorAll<HTMLElement>('[role="radio"]')].find(b => b.textContent === 'Own scale')!;
  act(() => own.click());
  expect(m.scale).toEqual({ aaa: 0, bbb: 0 });
  act(() => root.unmount()); host.remove();
});

it('şelale: kısa trace ortak ölçekte kendi payı kadar çizilir', async () => {
  const { TraceWaterfall } = await vi.importActual<typeof import('@/components/TraceWaterfall')>('@/components/TraceWaterfall');
  const html = (scaleNs?: number) => renderToString(<TraceWaterfall spans={[span('aaa', 500)]} selectedId={null} onSelect={() => {}} scaleNs={scaleNs} />);
  expect(html(2000 * MS)).toContain('25.0000%');
  expect(html()).toContain('100.0000%');
  expect(html()).not.toContain('25.0000%');
});
