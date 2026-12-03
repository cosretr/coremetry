// @vitest-environment jsdom
// v0.10.2529 (operatör: "trace başında drawer açılmasın, gitsin o trace doğrudan") —
// yeni servis · endpoint · pod görünümünde trace tıkı ara çekmeceyi (?panel=trace:<id>)
// açmaz, doğrudan /trace sayfasına gider (gerçek <a href>: orta tık / ⌘-tık yeni sekme).
// Eski ?panel=trace:<id> adresi o trace'in sayfasına yönlenir; diğer paneller aynen açılır.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { LogRow, TraceRow } from '@/lib/types';
import { traceHref } from '@/lib/traceHref';

const TID = '4bf92f3577b34da6a3ce929d0e0e4736';
const NOW = 1_795_846_000_000_000_000;
const TRACE = { traceId: TID, startTime: NOW, serviceName: 'svc-alpha', rootName: 'GET /v1/items', durationMs: 12, spanCount: 3, hasError: true } as unknown as TraceRow;
const LOG = { id: 7, timestamp: NOW, severity: 17, severityText: 'ERROR', body: 'boom', traceId: TID, resourceAttributes: {} } as unknown as LogRow;

vi.mock('@/lib/api', () => ({
  api: {
    traces: vi.fn(async () => ({ traces: [TRACE] })),
    logs: vi.fn(async () => ({ logs: [LOG] })),
  },
}));
vi.mock('./EndpointPage', () => ({ default: ({ nav }: { nav: { state: { panel: string } } }) => <main data-page="endpoint">{nav.state.panel}</main> }));
vi.mock('./PodPage', () => ({ default: ({ nav }: { nav: { state: { panel: string } } }) => <main data-page="pod">{nav.state.panel}</main> }));
vi.mock('./ServicePage', () => ({ default: ({ nav }: { nav: { state: { panel: string } } }) => <main data-page="service">{nav.state.panel}</main> }));

import { LogsTab, TracesTab, logPanel } from './tabs';
import { useTrioNav } from './nav';
import EntityTrioPage from './index';
import type { Kind } from './model';

const URLS: Record<Kind, string> = {
  service: '/service?name=svc-alpha&range=1h',
  endpoint: '/endpoint?service=svc-alpha&path=%2Fv1%2Fitems&method=GET&range=1h',
  pod: '/pod?cluster=c-test&namespace=ns-test&pod=pod-test-1&range=1h',
};

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const where = { path: '' };
function Where() { const l = useLocation(); where.path = l.pathname + l.search; return null; }

async function mount(url: string, node: ReactNode) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}>{node}<Where /></MemoryRouter></QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null; where.path = '';
});

function Traces({ kind, pod }: { kind: Kind; pod?: string }) {
  const nav = useTrioNav(kind);
  return nav ? <TracesTab nav={nav} scope={{ service: 'svc-alpha', pod }} from={NOW - 3.6e12} to={NOW} podPage={kind === 'pod'} /> : null;
}
function Logs({ kind, pod }: { kind: Kind; pod?: string }) {
  const nav = useTrioNav(kind);
  return nav ? <>
    <LogsTab nav={nav} scope={{ service: 'svc-alpha', pod }} from={NOW - 3.6e12} to={NOW} />
    {nav.state.panel.startsWith('log:') && <aside>{logPanel(nav, nav.state.panel.slice(4), 'log', pod).body}</aside>}
  </> : null;
}

const traceAnchors = (h: HTMLElement) => [...h.querySelectorAll('a')].filter(a => (a.getAttribute('href') ?? '').includes(TID));

describe('yeni görünüm: trace tıkı doğrudan /trace', () => {
  it.each(['endpoint', 'pod'] as const)('%s Traces sekmesi: satır hücreleri gerçek /trace bağlantısı, panel parametresi yok', async kind => {
    const h = await mount(`${URLS[kind]}&tab=traces`, <Traces kind={kind} />);
    const as = traceAnchors(h);
    expect(as.length).toBeGreaterThan(0);
    for (const a of as) expect(a.getAttribute('href')).toBe(traceHref(TID));
    expect(h.innerHTML).not.toContain('panel=trace');
    await act(async () => { as[0].click(); });
    expect(where.path).toBe(traceHref(TID));
  });

  it.each(['service', 'endpoint', 'pod'] as const)('%s Log sekmesi: trace sütunu ve log paneli /trace\'e gider; log paneli açılır', async kind => {
    const h = await mount(`${URLS[kind]}&tab=logs`, <Logs kind={kind} />);
    const cell = traceAnchors(h);
    expect(cell).toHaveLength(1);
    expect(cell[0].getAttribute('href')).toBe(traceHref(TID));
    // Log satırı paneli (trace dışı panel) eskisi gibi açılır.
    const row = [...h.querySelectorAll('tbody tr')].find(tr => tr.textContent?.includes('boom')) as HTMLElement;
    await act(async () => { row.click(); });
    expect(new URLSearchParams(where.path.split('?')[1]).get('panel')).toBe('log:7');
    const inPanel = [...h.querySelectorAll('aside a')].filter(a => (a.getAttribute('href') ?? '').includes(TID));
    expect(inPanel.map(a => a.getAttribute('href'))).toEqual([traceHref(TID)]);
  });

  it.each(['service', 'endpoint', 'pod'] as const)('%s: eski ?panel=trace:<id> adresi trace sayfasına yönlenir', async kind => {
    await mount(`${URLS[kind]}&tab=traces&panel=trace:${TID}`, <EntityTrioPage kind={kind} />);
    expect(where.path).toBe(traceHref(TID));
  });

  it('diğer paneller yönlenmez: sayfa panel durumuyla çizilir', async () => {
    const h = await mount(`${URLS.pod}&panel=log:7`, <EntityTrioPage kind="pod" />);
    expect(where.path.startsWith('/pod?')).toBe(true);
    expect(h.querySelector('[data-page="pod"]')?.textContent).toBe('log:7');
  });
});

// v0.10.2530 — pod kapsamında (pod sayfası / pod çipi) trace bağlantısı ?pod= taşır: trace sayfası
// o pod'un span'lerini vurgular (kaldırılan çekmecenin "bu pod" işareti). Kapsamsızda yok (yukarıda).
describe('pod kapsamı: trace bağlantısı ?pod= taşır', () => {
  it('Traces sekmesi', async () => {
    const h = await mount(`${URLS.pod}&tab=traces`, <Traces kind="pod" pod="pod-test-1" />);
    const as = traceAnchors(h);
    expect(as.length).toBeGreaterThan(0);
    for (const a of as) expect(a.getAttribute('href')).toBe(traceHref(TID, { pod: 'pod-test-1' }));
  });
  it('Log sekmesi ve log paneli', async () => {
    const h = await mount(`${URLS.pod}&tab=logs`, <Logs kind="pod" pod="pod-test-1" />);
    expect(traceAnchors(h).map(a => a.getAttribute('href'))).toEqual([traceHref(TID, { pod: 'pod-test-1' })]);
    const row = [...h.querySelectorAll('tbody tr')].find(tr => tr.textContent?.includes('boom')) as HTMLElement;
    await act(async () => { row.click(); });
    const inPanel = [...h.querySelectorAll('aside a')].filter(a => (a.getAttribute('href') ?? '').includes(TID));
    expect(inPanel.map(a => a.getAttribute('href'))).toEqual([traceHref(TID, { pod: 'pod-test-1' })]);
  });
});
