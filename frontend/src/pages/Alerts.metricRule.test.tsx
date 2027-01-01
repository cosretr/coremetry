// @vitest-environment jsdom
//
// /alerts — VictoriaMetrics metriği kuralı: form ↔ API, liste cümlesi, kopya;
// eski kural açılıp kaydedilince gövdesi değişmez.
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
      alertRuleWeek: () => new Promise(() => {}),
      servicesMetadata: () => Promise.resolve({}),
    },
  };
});
const users = vi.hoisted(() => ({ admin: { user: { username: 'op', role: 'admin' }, loading: false } }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => users.admin }));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('./alerts/NoisyRulesPanel', () => ({ NoisyRulesPanel: () => null }));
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
const metricInput = (el: HTMLElement) => el.querySelector('input[aria-label="Metric"]') as HTMLInputElement;
const thresholdInput = (el: HTMLElement) => el.querySelector('input[aria-label="Threshold"]') as HTMLInputElement;
const pick = (el: HTMLElement, label: string) => el.querySelector(`select[aria-label="${label}"]`) as HTMLSelectElement;

beforeEach(() => {
  Object.assign(m, { rules: [], status: { at: 0, rules: {} }, statusCalls: 0, updates: [], creates: [] });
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
    expect(pick(el, 'Kind').value).toBe('service');
    await click(button(el, 'Update rule'));
    expect(m.updates).toEqual([{ id: 'c1', body: { ...classic, openProblems: 0 } }]);
    expect(m.statusCalls).toBe(0);
  });

  it('metrik kuralı açılıp kaydedilince değişmez', async () => {
    m.rules = [vm];
    const el = await mount();
    await click(button(el, 'Edit'));
    expect(metricInput(el).value).toBe('queue_depth');
    await click(button(el, 'Other settings'));
    await click(button(el, 'Update rule'));
    expect(m.updates).toEqual([{ id: 'v1', body: { ...vm, openProblems: 0 } }]);
  });

  it('yeni kural: eksikler yazılır, sonra varsayılanlarla ve otomatik adla kaydolur', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    await type(pick(el, 'Kind'), 'metric');
    expect(el.textContent).not.toContain('Pick a metric.');
    await click(button(el, 'Create alarm'));
    expect(m.creates).toEqual([]);
    expect(el.textContent).toContain('Pick a metric.');
    expect(el.textContent).toContain('Enter a threshold.');
    await type(metricInput(el), 'queue_depth');
    await type(thresholdInput(el), '-2.5');
    await click(button(el, 'Create alarm'));
    expect(m.creates).toHaveLength(1);
    expect(m.creates[0]).toMatchObject({
      name: 'queue_depth > -2.5', metric: 'vm_metric', service: '', threshold: -2.5, windowSec: 300, forSec: 300, cooldownSec: 900, minSamples: 0,
      target: { kind: 'vm_metric', metricName: 'queue_depth', aggregation: 'avg', metricFilters: [], groupBy: [], noData: 'keep' },
    });
  });

  it('liste: okunur cümle, sorun durumu, kopya yeni kural olur', async () => {
    m.rules = [vm];
    m.status = { at: 1, rules: { v1: { code: 'too_many_series', message: 'limit 50', series: 0, breached: 0, open: 0 } } };
    const el = await mount();
    const row = el.querySelector('tbody tr')!;
    expect(row.textContent).toContain('queue_depth: highest value in 7 min above 100 · for 45 s · separately per host · env != dev');
    expect(row.textContent).toContain('Not evaluated: too many groups');
    await click(button(el, 'Copy'));
    await click(button(el, 'Create alarm'));
    expect(m.updates).toEqual([]);
    expect(m.creates).toHaveLength(1);
    expect(m.creates[0]).toMatchObject({ name: 'kuyruk (copy)', target: vm.target });
    expect(m.creates[0]).not.toHaveProperty('id');
  });
});
