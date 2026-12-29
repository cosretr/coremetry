// @vitest-environment jsdom
//
// /alerts — "Başka bir metrik" kuralı: form ↔ API, istenince önizleme, liste
// cümlesi, kopya; eski kural açılıp kaydedilince gövdesi değişmez.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { AlertRule } from '@/lib/types';

const m = vi.hoisted(() => ({
  rules: [] as unknown[],
  status: { at: 0, rules: {} } as unknown,
  statusCalls: 0,
  updates: [] as { id: string; body: unknown }[],
  creates: [] as Record<string, unknown>[],
  previews: [] as Record<string, unknown>[],
  preview: (() => Promise.resolve({})) as () => Promise<unknown>,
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
      alertMetricStatus: () => { m.statusCalls++; return Promise.resolve(m.status); },
      metricNamesSearch: () => Promise.resolve({ names: [], total: 0 }),
      updateAlertRule: (id: string, body: unknown) => { m.updates.push({ id, body }); return Promise.resolve({}); },
      createAlertRule: (b: Record<string, unknown>) => { m.creates.push(b); return Promise.resolve({}); },
      alertMetricPreview: (b: Record<string, unknown>) => { m.previews.push(b); return m.preview(); },
    },
  };
});
const users = vi.hoisted(() => ({ admin: { user: { username: 'op', role: 'admin' }, loading: false } }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => users.admin }));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('./alerts/NoisyRulesPanel', () => ({ NoisyRulesPanel: () => null }));
vi.mock('./alerts/ConditionPreview', () => ({ ConditionPreview: () => <div data-classic-preview /> }));
vi.mock('./alerts/NotifyTeamsField', () => ({ NotifyTeamsField: () => null }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: () => <div data-chart /> }));

import AlertsPage from './Alerts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
window.scrollTo = (() => {}) as typeof window.scrollTo;

const classic: AlertRule = {
  id: 'c1', name: 'hata', service: 'checkout', metric: 'error_rate', comparator: '>', threshold: 5, windowSec: 420,
  severity: 'warning', enabled: true, builtIn: false, createdAt: 1, forSec: 45, minSamples: 3, cooldownSec: 7,
};
const vm: AlertRule = {
  id: 'v1', name: 'kuyruk', service: '', metric: 'vm_metric', comparator: '>', threshold: 100, windowSec: 420,
  severity: 'warning', enabled: true, builtIn: false, createdAt: 1, forSec: 45, minSamples: 0, cooldownSec: 7,
  target: { kind: 'vm_metric', metricName: 'queue_depth', aggregation: 'max', metricFilters: [{ key: 'env', op: '!=', value: 'dev' }], groupBy: ['host'] },
};
const result = {
  code: 'ok', warnings: ['counter_needs_rate'], query: 'q', from: 0, to: 1, stepSec: 60, opened: 3, openNow: 1, maxOpen: 2, seriesLimit: 50, dayLimit: 200,
  series: [{ group: [{ key: 'host', value: 'h1' }], service: '', opened: 3, openNow: true, openSec: 60, min: 1, max: 9, last: 2, points: [[60, 1], [120, 9]] }],
};

// openProblems: liste satırının kendi alanı; düzenleme gövdesinde eskiden de vardı, sunucu yok sayar.
let host: HTMLElement | null = null;
let root: Root | null = null;
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount() {
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/alerts']}><ConfirmProvider><AlertsPage /></ConfirmProvider></MemoryRouter>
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
const metricSelect = (el: HTMLElement) =>
  [...el.querySelectorAll('select')].find(s => [...s.options].some(o => o.value === 'vm_metric')) as HTMLSelectElement;
const metricInput = (el: HTMLElement) => el.querySelector('input[aria-label="Metric"]') as HTMLInputElement;
const thresholdInput = (el: HTMLElement) => el.querySelector('[data-metric-rule-form] input[type=number]') as HTMLInputElement;
const previewText = (el: HTMLElement) => el.querySelector('[data-metric-preview]')!.textContent ?? '';

beforeEach(() => {
  Object.assign(m, { rules: [], status: { at: 0, rules: {} }, statusCalls: 0, updates: [], creates: [], previews: [], preview: () => Promise.resolve(result) });
});
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null;
});

describe('/alerts — herhangi bir metrik kuralı', () => {
  it('eski kural: aynı form, aynı gövde; durum ucu çağrılmaz', async () => {
    m.rules = [classic];
    const el = await mount();
    expect(button(el, 'Copy')).toBeUndefined();
    await click(button(el, 'Edit'));
    expect(el.querySelector('[data-classic-preview]')).not.toBeNull();
    expect(el.querySelector('[data-metric-rule-form]')).toBeNull();
    await click(button(el, 'Update rule'));
    expect(m.updates).toEqual([{ id: 'c1', body: { ...classic, openProblems: 0 } }]);
    expect(m.statusCalls).toBe(0);
  });

  it('metrik kuralı açılıp kaydedilince değişmez', async () => {
    m.rules = [vm];
    const el = await mount();
    await click(button(el, 'Edit'));
    expect(metricInput(el).value).toBe('queue_depth');
    await click(button(el, 'Details'));
    await click(button(el, 'Update rule'));
    expect(m.updates).toEqual([{ id: 'v1', body: { ...vm, openProblems: 0 } }]);
  });

  it('yeni kural: eksikler yazılır, sonra varsayılanlarla ve otomatik adla kaydolur', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    await type(metricSelect(el), 'vm_metric');
    expect(el.querySelector('[data-classic-preview]')).toBeNull();
    expect(el.textContent).not.toContain('Pick a metric.');
    await click(button(el, 'Save rule'));
    expect(m.creates).toEqual([]);
    expect(el.textContent).toContain('Pick a metric.');
    expect(el.textContent).toContain('Enter a threshold.');
    await type(metricInput(el), 'queue_depth');
    await type(thresholdInput(el), '-2.5');
    await click(button(el, 'Save rule'));
    expect(m.creates).toHaveLength(1);
    expect(m.creates[0]).toMatchObject({
      name: 'queue_depth > -2.5', metric: 'vm_metric', service: '', threshold: -2.5, windowSec: 300, forSec: 300, cooldownSec: 900, minSamples: 0,
      target: { kind: 'vm_metric', metricName: 'queue_depth', aggregation: 'avg', metricFilters: [], groupBy: [], noData: 'keep' },
    });
  });

  it('önizleme yalnız düğmeyle; kural değişince sonuç kalkar', async () => {
    m.rules = [vm];
    const el = await mount();
    await click(button(el, 'Edit'));
    await type(thresholdInput(el), '50');
    expect(m.previews).toHaveLength(0);
    await click(button(el, 'Try on the last 24 hours'));
    expect(m.previews).toHaveLength(1);
    expect(m.previews[0]).toMatchObject({ metric: 'vm_metric', threshold: 50 });
    expect(previewText(el)).toContain('It would have opened 3× in the last 24 hours');
    expect(previewText(el)).toContain('h1');
    expect(el.querySelector('[data-chart]')).not.toBeNull();
    await click(button(el, 'Use per-second rate'));
    expect(m.previews).toHaveLength(1);
    expect(previewText(el)).toContain('The rule changed, try again.');
    await click(button(el, 'Try on the last 24 hours'));
    expect(m.previews[1]).toMatchObject({ target: { aggregation: 'rate' } });
  });

  it('önizleme: yükleniyor, veri yok, hata; iptal edilen istek asılı kalmaz', async () => {
    m.rules = [vm];
    m.preview = () => new Promise(() => {});
    const el = await mount();
    await click(button(el, 'Edit'));
    await click(button(el, 'Try on the last 24 hours'));
    expect(previewText(el)).toContain('Calculating…');
    await type(thresholdInput(el), '7');
    await type(thresholdInput(el), '100');
    expect(previewText(el)).not.toContain('Calculating…');
    m.preview = () => Promise.resolve({ ...result, code: 'no_data', opened: 0, warnings: [], series: [] });
    await click(button(el, 'Try on the last 24 hours'));
    expect(previewText(el)).toContain('No data in the last 24 hours');
    m.preview = () => Promise.reject(new Error('HTTP 502: {"error":"upstream timeout"}'));
    await click(button(el, 'Try on the last 24 hours'));
    expect(el.querySelector('[data-metric-preview] [role=alert]')?.textContent).toBe('upstream timeout');
  });

  it('liste: okunur cümle, sorun durumu, kopya yeni kural olur', async () => {
    m.rules = [vm];
    m.status = { at: 1, rules: { v1: { code: 'too_many_series', message: 'limit 50', series: 0, breached: 0, open: 0 } } };
    const el = await mount();
    const row = el.querySelector('tbody tr')!;
    expect(row.textContent).toContain('queue_depth: highest value in 7 min above 100 · for 45 s · separately per host · env != dev');
    expect(row.textContent).toContain('Not evaluated: too many groups');
    await click(button(el, 'Copy'));
    await click(button(el, 'Save rule'));
    expect(m.updates).toEqual([]);
    expect(m.creates).toHaveLength(1);
    expect(m.creates[0]).toMatchObject({ name: 'kuyruk (copy)', target: vm.target });
    expect(m.creates[0]).not.toHaveProperty('id');
  });
});
