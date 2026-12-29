// @vitest-environment jsdom
// S18: servis hapı, şelale satırı ve satır altı panel aynı rengi basar. Kök servis
// (z-api) bilerek yuvası dolu bir addır: ürün genelindeki rengi başka servise gider.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import { distinctColors, preferredSlot, seriesColor } from '@/lib/chartFmt';
import type { SpanRow } from '@/lib/types';

const h = vi.hoisted(() => ({ bundle: null as unknown }));
vi.mock('@/lib/queries', async orig => ({ ...(await orig<object>()), useTraceBundle: () => ({ data: h.bundle, isLoading: false, isError: false, isFetching: false }) }));
vi.mock('@/components/CopilotChat', () => ({ CopilotChat: () => null }));
vi.mock('@/components/ai/AIExplainButton', () => ({ AIExplainButton: () => null }));
vi.mock('./trace/TraceLogsPanel', () => ({ TraceLogsPanel: () => null }));

import { TraceKiosk } from './TraceKiosk';

const ROOT = 'z-api';
const RIVAL = Array.from({ length: 200 }, (_, i) => `a-${i}`).find(n => preferredSlot(n) === preferredSlot(ROOT))!;
const span = (spanId: string, serviceName: string, parentSpanId = '') => ({
  traceId: 't', spanId, parentSpanId, serviceName, name: `op-${spanId}`, kind: 'server', statusCode: 'ok',
  startTime: 1e18, endTime: 1e18 + 5e6, attributes: {}, resourceAttributes: {}, events: [],
}) as unknown as SpanRow;

it('kiosk: başlık hapı, şelale ve span paneli çakışan kökte aynı renk', async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  h.bundle = {
    spans: [span('r', ROOT), span('c', RIVAL, 'r')], logs: { logs: [], total: 0 }, oracle: { logs: [], total: 0 },
    truncated: { spans: false, logs: false, oracle: false }, logLimit: 500, source: 'clickhouse',
  };
  const probe = document.createElement('i');
  const css = (c: string) => { probe.style.color = c; return probe.style.color; };
  const want = distinctColors([ROOT, RIVAL]).get(ROOT)!;
  expect(want).not.toBe(seriesColor(ROOT));

  const host = document.body.appendChild(document.createElement('div'));
  const root = createRoot(host);
  await act(async () => root.render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={['/trace?id=t&kiosk=1&span=r']}><TraceKiosk /></MemoryRouter>
    </QueryClientProvider>));
  const pill = (sel: string) => host.querySelector<HTMLElement>(`${sel} > span[title="${ROOT}"]`)!.style.color;
  expect(pill('.trace-kiosk__head')).toBe(css(want));
  expect(pill('.kiosk-span__head')).toBe(css(want));
  expect(host.querySelector<HTMLElement>('.wf-row .wf-stripe')!.style.background).toBe(css(want));
  act(() => root.unmount());
  host.remove();
});

it('/trace: hap, servis şeridi, şelale ve gruplu şelale tek haritadan', () => {
  const src = readFileSync(resolve(__dirname, 'Trace.tsx'), 'utf8');
  expect(src.match(/useTraceSvcColors\(/g)).toHaveLength(1);
  expect(src).toContain('color={svcColorIn(svcColors, root.serviceName)}');
  for (const c of ['TraceServiceBreakdown', 'TraceWaterfall', 'TraceGroupedWaterfall']) {
    expect(src, c).toMatch(new RegExp(`<${c} [^>]*svcColors=\\{svcColors\\}`));
  }
});
