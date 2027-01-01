// @vitest-environment jsdom
//
// /alerts — dört sorulu form: koşul seçimi, cümle, 7 günlük önizlemenin halleri,
// "Diğer ayarlar", koşullu kuralın listesi ve durumu.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { AlertRule } from '@/lib/types';

const m = vi.hoisted(() => ({
  rules: [] as unknown[],
  status: {} as Record<string, unknown>,
  statusCalls: 0,
  updates: [] as { id: string; body: unknown }[],
  creates: [] as Record<string, unknown>[],
  weeks: [] as { body: Record<string, unknown>; signal?: AbortSignal }[],
  week: (() => Promise.resolve({})) as () => Promise<unknown>,
  role: 'editor',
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
      servicesMetadata: () => Promise.resolve({ checkout: { ownerTeam: 'ekip-a' } }),
      alertConditionStatus: () => { m.statusCalls++; return Promise.resolve({ at: 1, rules: m.status }); },
      alertRuleWeek: (body: string, signal?: AbortSignal) => { m.weeks.push({ body: JSON.parse(body) as Record<string, unknown>, signal }); return m.week(); },
      updateAlertRule: (id: string, body: unknown) => { m.updates.push({ id, body }); return Promise.resolve({}); },
      createAlertRule: (b: Record<string, unknown>) => { m.creates.push(b); return Promise.resolve({}); },
    },
  };
});
const user = { username: 'op', get role() { return m.role; } };
const auth = { user, loading: false };
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => auth }));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('./alerts/NoisyRulesPanel', () => ({ NoisyRulesPanel: () => null }));
vi.mock('@/components/MultiLineChart', () => ({
  MultiLineChart: (p: { thresholds?: unknown[]; compareSeries?: unknown[] }) => <div data-chart data-thresholds={p.thresholds?.length ?? 0} data-compare={p.compareSeries?.length ?? 0} />,
}));

import AlertsPage from './Alerts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
window.scrollTo = (() => {}) as typeof window.scrollTo;

const normal: AlertRule = {
  id: 'n1', name: 'hata normalin üstünde', service: 'checkout', metric: 'error_rate', comparator: '>', threshold: 2, windowSec: 300, severity: 'warning',
  enabled: true, builtIn: false, createdAt: 1, forSec: 300, minSamples: 100, cooldownSec: 0, notify: { teams: ['ekip-b'], mode: 'add' },
  target: { kind: 'condition', base: 'service', when: 'normal', factor: 3, service: 'checkout' },
};
const H = 3600e9;
const week = (p: object = {}) => ({
  code: 'ok', from: 0, to: 168 * H, stepSec: 300, approx: false, opened: 0, openNow: false, points: 10, measured: 10, unread: 0, few: 0, learning: 0, quiet: 0,
  groups: 1, events: [], series: [{ name: '', points: [{ t: 1, v: 1, limit: 2 }, { t: 2, v: 3, limit: 2 }] }], ...p,
});

let host: HTMLElement | null = null;
let root: Root | null = null;
const wait = (ms = 30) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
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
const type = async (el: HTMLElement, v: string) => {
  const proto = el instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
  await act(async () => {
    Object.getOwnPropertyDescriptor(proto, 'value')!.set!.call(el, v);
    el.dispatchEvent(new Event(el instanceof HTMLSelectElement ? 'change' : 'input', { bubbles: true }));
  });
};
const box = (el: HTMLElement, label: string) => el.querySelector(`[aria-label="${label}"]`) as HTMLInputElement;
const service = (el: HTMLElement) => el.querySelector('[data-rule-row="what"] input') as HTMLInputElement;
const sentence = (el: HTMLElement) => el.querySelector('[data-rule-sentence]')!.textContent;
const preview = (el: HTMLElement) => el.querySelector('[data-rule-week]')!.textContent ?? '';

beforeEach(() => {
  Object.assign(m, { rules: [], status: {}, statusCalls: 0, updates: [], creates: [], weeks: [], week: () => Promise.resolve(week()), role: 'editor' });
  localStorage.clear();
});
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null;
});

describe('/alerts — dört soru', () => {
  it('yeni kural: soru sırası, cümle yazdıkça değişir, otomatik adla kaydolur', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    expect([...el.querySelectorAll('[data-rule-row]')].map(r => r.getAttribute('data-rule-row'))).toEqual(['what', 'when', 'limit', 'who']);
    expect(el.querySelector('[data-rule-more]')).toBeNull(); // kapalı
    await type(service(el), 'checkout');
    await type(box(el, 'Threshold'), '7');
    expect(sentence(el)).toBe("If checkout error rate goes above 7% for 5 minutes, notify the service's team.");
    await type(box(el, 'Priority'), 'critical');
    await click(button(el, 'Create alarm'));
    expect(m.creates[0]).toMatchObject({ name: 'checkout: error rate > 7%', service: 'checkout', metric: 'error_rate', threshold: 7, forSec: 300, severity: 'critical', enabled: true });
    expect(m.creates[0].target).toBeUndefined();
    expect(m.creates[0].notify).toBeUndefined();
  });

  it('normaline göre: alt sınır ve en az istek görünür; servis olmadan kaydolmaz', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    await click(button(el, 'Goes above its normal'));
    expect(box(el, 'Lowest limit').value).toBe('2');
    expect(box(el, 'Minimum requests').value).toBe('100');
    await click(button(el, 'Create alarm'));
    expect(m.creates).toEqual([]);
    expect(el.textContent).toContain('Pick a service.');
    await type(service(el), 'checkout');
    await type(box(el, 'Times its normal'), '5');
    expect(sentence(el)).toContain('goes above 5 times its normal');
    await click(button(el, 'Create alarm'));
    expect(m.creates[0]).toMatchObject({ service: 'checkout', minSamples: 100, threshold: 2, target: { kind: 'condition', base: 'service', when: 'normal', factor: 5, service: 'checkout' } });
  });

  it('veri kesilirse: yalnız süre sorulur', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    await type(service(el), 'checkout');
    await click(button(el, 'Data stops'));
    expect(box(el, 'Threshold')).toBeNull();
    await type(box(el, 'How long'), '1800');
    expect(sentence(el)).toBe("If no data arrives from checkout for 30 minutes, notify the service's team.");
    await click(button(el, 'Create alarm'));
    expect(m.creates[0]).toMatchObject({ metric: 'request_rate', windowSec: 1800, target: { when: 'no_data', service: 'checkout' } });
  });

  it('seçilemeyen koşulun nedeni yazar', async () => {
    const el = await mount();
    await click(button(el, '+ New'));
    await type(box(el, 'Kind'), 'log');
    expect(button(el, 'Goes above its normal').disabled).toBe(true);
    expect(el.textContent).toContain('The normal of this measure cannot be calculated.');
  });

  it('düzenleme: değerler gelir, dolu ayarlar kapalıyken adıyla yazar, değişmeden kaydedilir', async () => {
    m.rules = [normal];
    const el = await mount();
    await click(button(el, 'Edit'));
    expect(button(el, 'Other settings').parentElement!.textContent).toContain('Set: name');
    expect(box(el, 'Who gets it').tagName).toBe('DIV');
    expect((el.querySelector('select[aria-label="Who gets it"]') as HTMLSelectElement).value).toBe('add');
    await click(button(el, 'Other settings'));
    await click(button(el, 'Update rule'));
    expect(m.updates).toEqual([{ id: 'n1', body: { ...normal, openProblems: 0 } }]);
  });
});

describe('/alerts — son 7 gün', () => {
  async function edit() {
    m.rules = [normal];
    const el = await mount();
    await click(button(el, 'Edit'));
    return el;
  }
  it('yazarken sorulmaz; durunca bir kez sorulur, eski istek iptal edilir', async () => {
    m.week = () => new Promise(() => {});
    const el = await edit();
    expect(preview(el)).toContain('Calculating the last 7 days');
    await wait(750);
    const first = m.weeks.length;
    expect(first).toBe(1); // açılışta bir kez
    for (const v of ['3', '4', '5']) await type(box(el, 'Lowest limit'), v);
    expect(m.weeks).toHaveLength(first);
    await wait(750);
    expect(m.weeks).toHaveLength(first + 1);
    expect(m.weeks.at(-1)!.body).toMatchObject({ id: 'n1', threshold: 5, target: { when: 'normal' } });
    expect(m.weeks[0].signal?.aborted).toBe(true);
    await click(button(el, 'Other settings'));
    await type([...el.querySelectorAll<HTMLInputElement>('[data-rule-more] input')][0], 'yeni ad');
    await wait(750);
    expect(m.weeks).toHaveLength(first + 1); // ad sonucu değiştirmez
  });

  it('sonuç: sayı, değişen sınır, olaylar ve trace bağlantısı', async () => {
    m.week = () => Promise.resolve(week({ opened: 1, events: [{ from: 100 * H, to: 100 * H + 600e9, open: false, peak: 6.2 }] }));
    const el = await edit();
    await wait(750);
    expect(preview(el)).toContain('This rule would have fired once in the last 7 days');
    expect(el.querySelector('[data-chart]')!.getAttribute('data-compare')).toBe('1');
    const row = el.querySelector('[data-rule-week] tbody tr')!;
    expect(row.textContent).toContain('10 min');
    expect(row.textContent).toContain('6.2%');
    expect(row.querySelector('a')!.getAttribute('href')).toMatch(/^\/traces\?.*service=checkout/);
  });

  it.each([
    ['öğreniliyor', { code: 'learning', series: [], measured: 0 }, 'Learning its normal'],
    ['okunamadı', { code: 'unread', series: [], measured: 0, message: 'timeout' }, 'The history could not be read'],
    ['kısmen okunamadı', { unread: 4, measured: 6 }, 'while there were measurements'],
    ['kısa pencere', { to: 6 * H }, 'Only data in the last 6 hours could be measured.'],
  ])('%s', async (_n, p, text) => {
    m.week = () => Promise.resolve(week(p));
    const el = await edit();
    await wait(750);
    expect(preview(el)).toContain(text);
    if (!('to' in p)) expect(preview(el)).not.toContain('would not have fired in the last 7 days.');
  });

  it('istek düşerse "okunamadı" yazar, yeniden denenir', async () => {
    m.week = () => Promise.reject(new Error('HTTP 502: {"error":"upstream timeout"}'));
    const el = await edit();
    await wait(750);
    expect(preview(el)).toContain('how often it would fire is unknown');
    expect(el.querySelector('[data-rule-week] [role=alert]')!.textContent).toBe('upstream timeout');
    m.week = () => Promise.resolve(week());
    await click(button(el, 'Try again'));
    expect(preview(el)).toContain('This rule would not have fired in the last 7 days');
  });
});

describe('/alerts — koşullu kural listede', () => {
  it('cümle, servis, öncelik ve durum; viewer salt okunur', async () => {
    m.rules = [normal, { ...normal, id: 'n2', severity: 'critical' }];
    m.status = { n1: { code: 'unread', message: 'timeout' }, n2: { code: 'learning', days: 1 } };
    m.role = 'viewer';
    const el = await mount();
    await wait();
    const [a, b] = [...el.querySelectorAll('tbody tr')].map(r => r.textContent!);
    expect(a).toContain('checkout');
    expect(a).toContain('If checkout error rate goes above 3 times its normal for 5 minutes');
    expect(a).toContain('P3');
    expect(a).toContain('Could not be read');
    expect(b).toContain('P2');
    expect(b).toContain('Learning its normal (1/3 days)');
    for (const t of ['+ New', 'Edit', 'Copy', 'Delete']) expect(button(el, t)).toBeUndefined();
  });
  it('koşullu kural yoksa durum ucu çağrılmaz', async () => {
    m.rules = [{ ...normal, target: undefined }];
    await mount();
    expect(m.statusCalls).toBe(0);
  });
});
