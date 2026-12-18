// @vitest-environment jsdom
//
// Messaging.listPage.test.tsx — liste şablonu FAZ 4 (Messaging) davranış pini.
// Şablona geçişten ÖNCE bugünkü sayfada yazıldı ve geçti; geçiş sonrası aynen
// yeşil kalmalı. Çiviler: istek parametreleri (messaging), URL yazımı
// (?compare / ?view / ?q / ?msys, replace — geçmiş büyümez), Kafka sekmeleri,
// kıyasın yalnız Topics görünümünde olması, her kontrolün varlığı.
// Sahte olan yalnız ağ katmanı, Topbar, SavedViewsBar ve Consumers tablosu.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  kafka: true,
  capped: false,
  calls: [] as unknown[][],
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/api', () => {
  const series = [{ groupKey: ['topic="topic-1"', 'service_name="svc-a"', 'client_id="c1"', 'host_name="pod-1"', 'partition="0"'], points: [{ time: 1, value: 12000 }, { time: 61, value: 12000 }] }];
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    httpMetricsPromql: () => Promise.resolve(m.kafka ? series : []),
    messaging: (...a: unknown[]) => {
      m.calls.push(a);
      return Promise.resolve({
        rows: [
          { system: 'kafka', cluster: 'cluster-1', destination: 'topic-1', spanCount: 100, errorCount: 2, errorRate: 2, avgDurationMs: 3, p99DurationMs: 9, callers: ['svc-a'] },
          { system: 'rabbitmq', cluster: 'vh', destination: 'q-1', spanCount: 50, errorCount: 0, errorRate: 0, avgDurationMs: 1, p99DurationMs: 2, callers: ['svc-b'] },
        ],
        rowsCapped: m.capped, rowLimit: 200,
      });
    },
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/components/SavedViewsBar', () => ({
  SavedViewsBar: ({ page }: { page: string }) => <div data-testid="saved-views" data-page={page} />,
}));
vi.mock('./messaging/KafkaConsumersTable', () => ({
  KafkaConsumersTable: () => <div data-testid="kafka-consumers" />,
}));
vi.mock('@/lib/queries/dependencies', () => ({
  useDepTrends: () => ({ isPending: false, data: { list: [], capped: false } }),
  useDepDetail: () => ({ isPending: false, data: null }),
}));
vi.mock('@/features/dependencies/DetailDrawer', () => ({ DetailDrawer: () => null }));

import MessagingPage from './Messaging';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLElement | null = null;
let root: Root | null = null;
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(url = '/messaging'): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><MessagingPage /></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await wait(); await wait(); await wait();
  return host!;
}

const qs = () => new URLSearchParams(window.location.search);
const SEARCH_PH = 'Search system / destination / caller…';
async function pick(sel: HTMLSelectElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!;
  await act(async () => { set.call(sel, v); sel.dispatchEvent(new Event('change', { bubbles: true })); });
  await wait();
}
async function type(input: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input, v); input.dispatchEvent(new Event('input', { bubbles: true })); });
  await wait();
}
// Kıyas: bugün onay kutusu, şablonda görünüm anahtarı (aria-pressed) — ikisi de aynı işi görür.
const compareHost = (el: HTMLElement) => Array.from(el.querySelectorAll('label, button'))
  .find(e => e.textContent?.trim() === 'Compare vs prior') as HTMLElement | undefined;
function compareCtl(el: HTMLElement): { on: () => boolean; click: () => Promise<void> } {
  const h = compareHost(el);
  expect(h, 'Compare vs prior kontrolü').toBeTruthy();
  const box = h!.querySelector<HTMLInputElement>('input[type="checkbox"]');
  return {
    on: () => (box ? box.checked : h!.getAttribute('aria-pressed') === 'true'),
    click: async () => { await act(async () => { (box ?? h!).click(); }); await wait(); },
  };
}
const tab = (el: HTMLElement, name: string) => Array.from(el.querySelectorAll<HTMLElement>('[role="tab"]'))
  .find(t => t.textContent?.startsWith(name));

beforeEach(() => {
  m.kafka = true; m.capped = false; m.calls = [];
  try { localStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null;
  window.history.replaceState(null, '', '/');
});

describe('/messaging — kontroller (liste şablonu FAZ 4 öncesi envanter)', () => {
  it('açıklama + RPC bağlantısı, kayıtlı görünüm, Kafka şeridi + sekmeler, kıyas, tablo şeridi var', async () => {
    const el = await mount();
    const rpc = Array.from(el.querySelectorAll('a')).find(a => a.getAttribute('href') === '/endpoints?entry=rpc');
    expect(rpc?.textContent).toContain('Endpoints · RPC');
    // 2026-12-19 (Messaging tur 2, M8) — açıklama paragrafı HelpTip'e indi: metin ipucunda, sayfada paragraf yok.
    expect(el.querySelector('[data-testid="msg-help"]')?.getAttribute('aria-label')).toContain('Every queue / topic the platform');
    expect(el.textContent).not.toContain('Every queue / topic the platform');
    expect(rpc?.getAttribute('title')).toBe('To inspect consumers from the entry-point view');
    const saved = el.querySelectorAll('[data-testid="saved-views"]');
    expect(saved).toHaveLength(1);
    expect(saved[0].getAttribute('data-page')).toBe('messaging');
    expect(el.querySelector('.msg-kafka-strip')).toBeTruthy();
    expect(tab(el, 'Topics')?.getAttribute('aria-selected')).toBe('true');
    expect(tab(el, 'Consumers')).toBeTruthy();
    expect(compareCtl(el).on()).toBe(false);
    // DependenciesTable şeridi (K6: arama yerinde, ?q / ?msys).
    expect(el.querySelector(`input[placeholder="${SEARCH_PH}"]`)).toBeTruthy();
    expect(el.textContent).toContain('2 of 2');
    expect(el.textContent).not.toContain('200');
  });
  it('Kafka metriği yoksa şerit ve sekmeler yok, kıyas var', async () => {
    m.kafka = false;
    const el = await mount();
    expect(el.querySelector('.msg-kafka-strip')).toBeNull();
    expect(tab(el, 'Topics')).toBeUndefined();
    expect(compareHost(el)).toBeTruthy();
  });
  it('tavan şeridi yalnız rowsCapped iken', async () => {
    m.capped = true;
    const el = await mount();
    expect(el.querySelector('.badge.b-warn')?.textContent).toContain('200');
  });
});

describe('/messaging — istekler', () => {
  it('varsayılan kıyas yok; ?compare=prior isteğe gider', async () => {
    await mount();
    expect(m.calls.at(-1)![2]).toBeUndefined();
    m.calls = [];
    if (root) act(() => root!.unmount());
    host?.remove(); root = null;
    await mount('/messaging?compare=prior');
    expect(m.calls.at(-1)![2]).toBe('prior');
  });
});

describe('/messaging — URL yazımı (replace)', () => {
  it('kıyas ?compare=prior yazar / siler', async () => {
    const el = await mount();
    const len = window.history.length;
    await compareCtl(el).click();
    expect(qs().get('compare')).toBe('prior');
    expect(compareCtl(el).on()).toBe(true);
    expect(m.calls.at(-1)![2]).toBe('prior');
    await compareCtl(el).click();
    expect(qs().has('compare')).toBe(false);
    expect(window.history.length).toBe(len);
  });
  it('Consumers sekmesi ?view=consumers yazar; kıyas yalnız Topics görünümünde', async () => {
    const el = await mount('/messaging?compare=prior');
    await act(async () => {
      const t = tab(el, 'Consumers')!;
      t.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }));
      t.click();
    });
    await wait();
    expect(qs().get('view')).toBe('consumers');
    expect(qs().get('compare')).toBe('prior');
    expect(el.querySelector('[data-testid="kafka-consumers"]')).toBeTruthy();
    expect(el.querySelector(`input[placeholder="${SEARCH_PH}"]`)).toBeNull();
    expect(compareHost(el)).toBeUndefined();
  });
  it('şerit araması ?q, sistem seçimi ?msys yazar', async () => {
    const el = await mount();
    await type(el.querySelector<HTMLInputElement>(`input[placeholder="${SEARCH_PH}"]`)!, 'topic');
    expect(qs().get('q')).toBe('topic');
    const strip = Array.from(el.querySelectorAll('select')).find(s => s.options[0]?.textContent === 'All (2)')!;
    await pick(strip, 'kafka');
    expect(qs().get('msys')).toBe('kafka');
  });
});
