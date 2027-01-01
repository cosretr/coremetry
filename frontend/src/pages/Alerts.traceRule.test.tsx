// @vitest-environment jsdom
//
// /alerts — "neye alarm kurulsun" seçimi, trace araması / endpoint / SQL formu,
// "Alarm kur"dan dolu form, rol.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { AlertRule } from '@/lib/types';

const m = vi.hoisted(() => ({
  rules: [] as unknown[],
  status: { at: 0, rules: {}, weightReady: false } as Record<string, unknown>,
  statusCalls: 0,
  updates: [] as { id: string; body: unknown }[],
  creates: [] as Record<string, unknown>[],
  previews: [] as Record<string, unknown>[],
  endpoints: [] as Record<string, unknown>[],
  auth: { user: { username: 'op', role: 'editor' }, loading: false },
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      alertRules: () => Promise.resolve(m.rules),
      problemRuleCounts: () => Promise.resolve({ counts: {} }),
      savedViews: () => Promise.resolve([]),
      serviceNames: () => Promise.resolve({ names: ['checkout'], total: 1 }),
      operationNames: () => Promise.resolve({ names: ['POST /pay'], total: 1 }),
      environments: () => Promise.resolve({ environments: [] }),
      clusters: () => Promise.resolve({ clusters: [] }),
      attributeKeys: () => Promise.resolve([]),
      endpoints: (p: Record<string, unknown>) => { m.endpoints.push(p); return Promise.resolve({ rows: [{ path: '/pay' }, { path: '/pay' }] }); },
      alertTraceStatus: () => { m.statusCalls++; return Promise.resolve(m.status); },
      alertTracePreview: (b: Record<string, unknown>) => {
        m.previews.push(b);
        return Promise.resolve({ code: 'ok', from: 0, to: 1, opened: 2, openNow: true, openSec: 600, matched: 40, points: [{ t: 1, v: 1 }, { t: 2, v: 9 }] });
      },
      updateAlertRule: (id: string, body: unknown) => { m.updates.push({ id, body }); return Promise.resolve({}); },
      createAlertRule: (b: Record<string, unknown>) => { m.creates.push(b); return Promise.resolve({}); },
    },
  };
});
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => m.auth }));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('./alerts/NoisyRulesPanel', () => ({ NoisyRulesPanel: () => null }));
vi.mock('./alerts/ConditionPreview', () => ({ ConditionPreview: () => <div data-classic-preview /> }));
vi.mock('./alerts/NotifyTeamsField', () => ({ NotifyTeamsField: () => null }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: () => <div data-chart /> }));

import { TraceAlertButton } from '@/components/coremetry/alerts/TraceAlertButton';
import type { TraceSearch } from '@/components/coremetry/alerts/traceRule';
import AlertsPage from './Alerts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
window.scrollTo = (() => {}) as typeof window.scrollTo;

const trace: AlertRule = {
  id: 't1', name: 'ödeme', service: '', metric: 'trace_error_count', comparator: '>=', threshold: 7, windowSec: 600,
  severity: 'critical', enabled: true, builtIn: false, createdAt: 1, forSec: 60, minSamples: 0, cooldownSec: 300,
  target: { kind: 'trace_query', service: 'checkout', operation: 'POST /pay', traceFilters: [{ k: 'tenant', op: '=', v: ['a'] }] },
};

let host: HTMLElement | null = null;
let root: Root | null = null;
let state: unknown;
function Spy() { state = useLocation().state; return null; }
const wait = (ms = 30) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
async function mount(search?: TraceSearch) {
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[search ? '/traces' : '/alerts']}>
          <ConfirmProvider>
            <Spy />
            <Routes>
              <Route path="/traces" element={<TraceAlertButton search={search ?? {}} />} />
              <Route path="/alerts" element={<AlertsPage />} />
            </Routes>
          </ConfirmProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await wait();
  return host!;
}
const button = (el: HTMLElement, text: string) =>
  [...el.querySelectorAll('button')].find(b => b.textContent?.trim().startsWith(text)) as HTMLButtonElement;
const click = async (b: HTMLElement) => { await act(async () => { b.click(); }); await wait(); };
const type = async (el: HTMLInputElement | HTMLSelectElement, v: string) => {
  const proto = el instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
  await act(async () => {
    Object.getOwnPropertyDescriptor(proto, 'value')!.set!.call(el, v);
    el.dispatchEvent(new Event(el instanceof HTMLSelectElement ? 'change' : 'input', { bubbles: true }));
  });
};
const placeholder = (el: HTMLElement, p: string) => el.querySelector(`input[placeholder="${p}"]`) as HTMLInputElement;
const measure = (el: HTMLElement) => [...el.querySelectorAll('select')].find(s => [...s.options].some(o => o.value === 'trace_count')) as HTMLSelectElement;

beforeEach(() => {
  Object.assign(m, { rules: [], status: { at: 0, rules: {}, weightReady: false }, statusCalls: 0, updates: [], creates: [], previews: [], endpoints: [], auth: { user: { username: 'op', role: 'editor' }, loading: false } });
  localStorage.clear();
});
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null;
});

describe('/alerts — trace araması kuralı', () => {
  it('editor: servis ister, varsayılanlarla ve otomatik adla kaydolur; önizleme düğmeyle', async () => {
    const el = await mount();
    expect(m.statusCalls).toBe(0);
    await click(button(el, '+ New'));
    await click(button(el, 'Trace search'));
    expect(m.statusCalls).toBe(1);
    await click(button(el, 'Save rule'));
    expect(m.creates).toEqual([]);
    expect(el.textContent).toContain('Pick a service.');
    await type(placeholder(el, 'Service…'), 'checkout');
    await click(button(el, 'Try on the last hour'));
    expect(m.previews).toHaveLength(1);
    expect(el.querySelector('[data-trace-preview]')!.textContent).toContain('Would have opened 2 times in the last hour · open for 10 min in total · open now');
    expect(el.querySelector('[data-chart]')).not.toBeNull();
    await click(button(el, 'Save rule'));
    expect(m.creates).toHaveLength(1);
    expect(m.creates[0]).toMatchObject({
      name: 'checkout: failed requests > 5', service: '', metric: 'trace_error_count', comparator: '>', threshold: 5,
      windowSec: 300, forSec: 120, cooldownSec: 900, minSamples: 0, severity: 'warning', enabled: true,
      target: { kind: 'trace_query', service: 'checkout', operation: '', traceFilters: [] },
    });
  });

  it('örnekleme ağırlığı yokken başarılıları da sayan ölçü kapalı ve nedeni yazılı', async () => {
    const el = await mount({ service: 'checkout', minMs: '3000' });
    await click(button(el, 'Create alert'));
    const off = [...measure(el).options].filter(o => o.disabled).map(o => o.value);
    expect(off).toEqual(['trace_error_rate', 'trace_p95_ms', 'trace_p99_ms']);
    expect(el.textContent).toContain('Successful traces may be sampled');
    await click(button(el, 'Save rule'));
    expect(m.creates).toEqual([]);
    await type(measure(el), 'trace_error_count');
    await click(button(el, 'Save rule'));
    expect(m.creates[0]).toMatchObject({ metric: 'trace_error_count', target: { minDurationMs: 3000 } });
  });

  it('"Alarm kur": form dolu açılır, taşınamayan süzgeç yazılır, durum bir kez kullanılır', async () => {
    const el = await mount({ service: 'checkout', onlyErrors: true, operation: 'POST /pay', search: 'pay', advanced: 'AND / OR group' });
    await click(button(el, 'Create alert'));
    expect(state).toBeNull();
    expect(placeholder(el, 'Service…').value).toBe('checkout');
    expect(placeholder(el, 'All operations').value).toBe('POST /pay');
    expect(el.querySelector('[data-seed-skipped]')!.textContent).toBe('Filters the rule cannot carry (it counts without them): search text: pay · AND / OR group');
    await click(button(el, 'Cancel'));
    expect(el.querySelector('[data-trace-rule-form]')).toBeNull();
  });

  it('açılıp kaydedilen kural değişmez; liste cümlesi, servis ve durum', async () => {
    m.rules = [trace];
    m.status = { at: 1, rules: { t1: { code: 'too_many', message: 'x', samples: 0 } }, weightReady: false };
    const el = await mount();
    const row = el.querySelector('tbody tr')!;
    expect(row.textContent).toContain('checkout');
    expect(row.textContent).toContain('failed requests at or above 7 in 10 min · for 1 min · POST /pay · tenant = a');
    expect(row.textContent).toContain('Cannot be evaluated: too many records to read.');
    await click(button(el, 'Edit'));
    await click(button(el, 'Details'));
    await click(button(el, 'Update rule'));
    expect(m.updates).toEqual([{ id: 't1', body: { ...trace, openProblems: 0 } }]);
  });

  it('viewer: kuralı görür, yazamaz; "Alarm kur" yok', async () => {
    m.auth = { user: { username: 'v', role: 'viewer' }, loading: false };
    m.rules = [trace];
    const el = await mount();
    expect(el.querySelector('tbody tr')!.textContent).toContain('failed requests at or above 7');
    for (const b of ['+ New', 'Edit', 'Copy', 'Delete']) expect(button(el, b)).toBeUndefined();
    act(() => root!.unmount());
    host!.remove();
    expect(button(await mount({ service: 'a' }), 'Create alert')).toBeUndefined();
  });
});

describe('/alerts — endpoint ve SQL', () => {
  it('endpoint sunucuda aranır; servis ve endpoint seçilmeden kaydolmaz', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    await click(button(el, 'Endpoint'));
    await click(button(el, 'Save rule'));
    expect(m.creates).toEqual([]);
    expect(el.textContent).toContain('Pick an endpoint.');
    await type(placeholder(el, 'Service…'), 'checkout');
    await type(placeholder(el, 'Search endpoints…'), '/pa');
    await wait(260);
    expect(m.endpoints.at(-1)).toMatchObject({ service: 'checkout', search: '/pa', limit: 50 });
    await type(placeholder(el, 'Search endpoints…'), '/pay');
    await click(button(el, 'Save rule'));
    expect(m.creates[0]).toMatchObject({
      name: 'Route p95: checkout /pay', service: '', metric: 'http_route_p95_ms', threshold: 1000, windowSec: 600, minSamples: 20, forSec: 300, cooldownSec: 900,
      target: { kind: 'http_route', service: 'checkout', route: '/pay' },
    });
  });

  it('SQL: ifade seçilmeden kaydolmaz', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    await click(button(el, 'SQL'));
    await click(button(el, 'Save rule'));
    expect(m.creates).toEqual([]);
    expect(el.textContent).toContain('Pick a SQL statement.');
  });
});
