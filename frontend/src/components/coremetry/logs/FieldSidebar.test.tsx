// @vitest-environment jsdom
//
// coremetry/logs/FieldSidebar — v0.10.1853 (Log Search Faz 2 dilim 2.2).
//   • İş alanları bölümü en üstte; tanım yoksa / çözülmezse GİZLİ;
//   • ES-maliyet kilidi: bağlanınca fieldstats YOK, alan açılınca TEK istek;
//   • pencere ≥ 200.000 → `est` gider ve "~ örneklenmiş" etiketi çizilir
//     (v0.10.1852); altında `est` hiç gönderilmez;
//   • degraded / partial / boş durumları ayrı metin.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { LogFieldSearchResponse, LogFieldStats, LogRow } from '@/lib/types';

const m = vi.hoisted(() => ({ calls: [] as Record<string, unknown>[], next: null as LogFieldStats | null,
  searches: [] as string[], found: null as LogFieldSearchResponse | null, searchFails: false }));
vi.mock('@/lib/api', () => ({
  api: {
    logsFieldSearch: (q: string) => {
      m.searches.push(q);
      return m.searchFails ? Promise.reject(new Error('x')) : Promise.resolve(m.found ?? { fields: [], matched: 0 });
    },
    logsFieldStats: (p: Record<string, unknown>) => {
      m.calls.push(p);
      return Promise.resolve(m.next ?? { field: String(p.field), total: 10, values: [{ value: 'MOBILE', count: 6 }, { value: 'WEB', count: 4 }] });
    },
  },
}));

import { FieldSidebar, fieldsPanelOpen } from './FieldSidebar';
import { setUserLang } from '@/lib/i18n';
import { settleUntil } from '@/test/actWait';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
window.matchMedia = ((q: string) => ({
  matches: q.includes('min-width: 1280px'), media: q, onchange: null,
  addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;

let root: Root | null = null; let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 20)); });
beforeEach(() => {
  m.calls = []; m.next = null; m.searches = []; m.found = null; m.searchFails = false;
  const store = new Map<string, string>();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => { store.set(k, v); },
    removeItem: (k: string) => { store.delete(k); }, clear: () => store.clear(), key: () => null, length: 0,
  });
});
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; vi.unstubAllGlobals(); });

function mount(props: Partial<Parameters<typeof FieldSidebar>[0]> = {}) {
  host = document.createElement('div'); document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => root!.render(
    <QueryClientProvider client={qc}>
      <FieldSidebar fields={['message', 'CHANNEL_CODE', 'kubernetes.pod_name', 'thread_name']} fieldsTotal={4}
        columns={['message']} scope={{ service: 'orders-api' }}
        onToggleColumn={() => {}} onPillAdd={() => {}} onPillExclude={() => {}} {...props} />
    </QueryClientProvider>));
  return host;
}
const click = (el: Element | null) => act(() => { (el as HTMLElement).click(); });

// Türkçe metinler bu dosyada Türkçe arayüzle doğrulanır.
beforeEach(() => { setUserLang('tr'); });

describe('FieldSidebar', () => {
  it('fieldsPanelOpen: saklı tercih kazanır, yoksa genişlik', () => {
    expect(fieldsPanelOpen('1', false)).toBe(true);
    expect(fieldsPanelOpen('0', true)).toBe(false);
    expect(fieldsPanelOpen(null, true)).toBe(true);
    expect(fieldsPanelOpen(null, false)).toBe(false);
  });

  it('iş alanı yokken bölüm gizli; varken en üstte', () => {
    const h = mount();
    expect(h.querySelector('[data-testid="fs-business"]')).toBeNull();
    act(() => root!.unmount()); host!.remove();
    const h2 = mount({ businessFields: [{ label: 'Kanal', field: 'CHANNEL_CODE', verified: true }] });
    const sec = h2.querySelector('[data-testid="fs-business"]')!;
    expect(sec.textContent).toContain('İş alanları');
    expect(sec.textContent).toContain('Kanal');
    // İş alanı "Mevcut alanlar"da ikinci kez çizilmez.
    expect(h2.querySelectorAll('[data-testid="fs-field-CHANNEL_CODE"]').length).toBe(1);
    // Sıra: iş alanları bölümü ilk başlık.
    expect(h2.querySelector('h5')!.textContent).toBe('İş alanları');
  });

  it('bağlanınca istek yok; alan açılınca TEK istek, est yok (küçük pencere)', async () => {
    const h = mount({ windowTotal: 5_000 });
    expect(m.calls).toHaveLength(0);
    click(h.querySelector('[data-testid="fs-field-thread_name"]'));
    await settle();
    expect(m.calls).toHaveLength(1);
    expect(m.calls[0]).not.toHaveProperty('est');
    expect(h.querySelector('[data-testid="fs-sampled"]')).toBeNull();
    expect(h.textContent).toContain('MOBILE');
  });

  it('büyük pencere → est + "~ örneklenmiş" etiketi', async () => {
    m.next = { field: 'CHANNEL_CODE', total: 2000, sampled: true, probability: 0.05, values: [{ value: 'MOBILE', count: 1200 }, { value: 'WEB', count: 800 }] };
    const h = mount({ windowTotal: 4_000_000 });
    click(h.querySelector('[data-testid="fs-field-CHANNEL_CODE"]'));
    await settle();
    expect(m.calls[0]).toMatchObject({ field: 'CHANNEL_CODE', est: 4_000_000, service: 'orders-api' });
    expect(h.querySelector('[data-testid="fs-sampled"]')!.textContent).toBe('~ örneklenmiş (%5) · 2 değer');
    expect(h.textContent).not.toContain("dokümanların ~%");
  });

  it('degraded / partial / boş ayrı metin', async () => {
    m.next = { field: 'thread_name', total: 0, values: [], degraded: true, reason: 'log backend slow/unreachable' };
    const h = mount();
    click(h.querySelector('[data-testid="fs-field-thread_name"]'));
    await settle();
    expect(h.textContent).toContain('üst değerler hesaplanamadı');
    expect(h.textContent).not.toContain('Bu pencerede değer yok');
  });

  it('v0.10.1857 — paused (kapsam kapısı): alan açılınca istek YOK, not görünür', async () => {
    const h = mount({ paused: true });
    click(h.querySelector('[data-testid="fs-field-thread_name"]'));
    await settle();
    expect(m.calls).toHaveLength(0);
    expect(h.querySelector('[data-testid="fs-paused"]')).not.toBeNull();
  });
});

// 2026-12-31 — Discover düzeni 3, 10, 11, 12. maddeler.
const row = (id: number, attributes: Record<string, string>, body = ''): LogRow => ({
  id, timestamp: id, severity: 9, severityText: 'INFO', body, serviceName: 'orders-api',
  traceId: '', spanId: '', attributes, resourceAttributes: {},
});
async function type(h: HTMLElement, value: string) {
  const input = h.querySelector('input')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}
const wait = (ms: number) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

describe('FieldSidebar — tek tıkla sütun', () => {
  it('+ / − sütunu değiştirir, alanı açmaz, istek atmaz; Mesaj kaldırılamaz', async () => {
    const toggled: string[] = [];
    const h = mount({ columns: ['message', 'thread_name'], onToggleColumn: id => toggled.push(id), canToggleColumn: id => id !== 'message' });
    const add = h.querySelector('[data-testid="fs-col-CHANNEL_CODE"]')!;
    const remove = h.querySelector('[data-testid="fs-col-thread_name"]')!;
    expect(add.getAttribute('aria-label')).toBe('CHANNEL_CODE: sütun olarak ekle');
    expect(remove.getAttribute('aria-label')).toBe('thread_name: sütunu kaldır');
    click(add); click(remove);
    await settle();
    expect(toggled).toEqual(['CHANNEL_CODE', 'thread_name']);
    expect(m.calls).toHaveLength(0);
    expect(h.querySelector('[data-testid^="fs-values-"]')).toBeNull();
    expect(h.querySelector('[data-testid="fs-col-message"]')).toBeNull();
  });
});

describe('FieldSidebar — alan değerleri', () => {
  it('sayılamayan metin alanında istek YOK; yüklü satırlardan örnek', async () => {
    const h = mount({
      noValues: ['thread_name'], types: { thread_name: 'text' },
      rows: [row(1, { thread_name: 'main' }), row(2, { thread_name: 'main' }), row(3, { thread_name: 'worker-1' })],
    });
    click(h.querySelector('[data-testid="fs-field-thread_name"]'));
    await settle();
    expect(m.calls).toHaveLength(0);
    const note = h.querySelector('[data-testid="fs-no-values"]')!;
    expect(note.textContent).toBe('Metin alanı, üst değer hesaplanmaz.Yüklü satırlardan örnekler:mainworker-1');
    expect(h.textContent).not.toContain('Üst değerler alınamadı');
  });
  it('sunucu "hesaplanamadı" derse "değer yok" yazılmaz', async () => {
    m.next = { field: 'thread_name', total: 0, values: [], noValues: 'unknown' };
    const h = mount();
    click(h.querySelector('[data-testid="fs-field-thread_name"]'));
    await settle();
    expect(m.calls).toHaveLength(1);
    expect(h.querySelector('[data-testid="fs-no-values"]')!.textContent).toContain('metin alanı ya da bu pencerede değeri yok');
    expect(h.textContent).not.toContain('Bu pencerede değer yok');
  });
});

describe('FieldSidebar — liste durumu', () => {
  const noList = { fields: [] as string[], fieldsTotal: 0, columns: [] as string[] };
  it('okunamayan liste sebebini yazar, Yeniden dene çalışır; "eşleme keşfi yok" denmez', () => {
    const onRetry = vi.fn();
    const h = mount({ ...noList, status: { loading: false, error: { kind: 'unauthorized', message: 'status 403' }, onRetry } });
    const err = h.querySelector('[data-testid="fs-list-error"]')!;
    expect(err.textContent).toContain('Alan listesi okunamadı: yetki yok.');
    expect(err.textContent).toContain('status 403');
    expect(h.textContent).not.toContain('eşleme keşfi yok');
    click(err.querySelector('button'));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });
  it('yüklenirken "eşleme keşfi yok" denmez', () => {
    const h = mount({ ...noList, status: { loading: true, error: null, onRetry: () => {} } });
    expect(h.textContent).toContain('Alanlar yükleniyor…');
    expect(h.textContent).not.toContain('eşleme keşfi yok');
  });
});

describe('FieldSidebar — bütün alanlarda arama', () => {
  it('liste kesilmemişse yazınca istek yok', async () => {
    const h = mount();
    await type(h, 'zone'); await wait(400);
    expect(m.searches).toEqual([]);
    expect(h.textContent).toContain('Eşleşen alan yok.');
  });
  it('liste kesilmişse açılışta istek yok, yazınca TEK istek; sonuç listelenir', async () => {
    m.found = { fields: ['zone_name'], matched: 240, types: { zone_name: 'text' }, noValues: ['zone_name'] };
    const h = mount({ fieldsTotal: 900 });
    await wait(350);
    expect(m.searches).toEqual([]);
    await type(h, 'z'); await wait(350); // tek harf: istek yok
    expect(m.searches).toEqual([]);
    await type(h, 'zo'); await type(h, 'zon'); await type(h, 'Zone');
    await settleUntil(() => !!h.querySelector('[data-testid="fs-field-zone_name"]'), 'arama sonucu geldi');
    expect(m.searches).toEqual(['zone']);
    expect(h.textContent).toContain('240 alan eşleşti, ilk 1 tanesi listede');
    click(h.querySelector('[data-testid="fs-field-zone_name"]'));
    await settle();
    expect(m.calls).toHaveLength(0); // metin alanı
  });
  it('arama hatası yazılır ve yeniden denenir', async () => {
    m.searchFails = true;
    const h = mount({ fieldsTotal: 900 });
    await type(h, 'zone');
    await settleUntil(() => !!h.querySelector('[data-testid="fs-search-error"]'), 'arama hatası çizildi');
    const err = h.querySelector('[data-testid="fs-search-error"]')!;
    expect(err.textContent).toContain('Bütün alanlarda aranamadı.');
    m.searchFails = false; m.found = { fields: ['zone_name'], matched: 1 };
    click(err.querySelector('button'));
    await settleUntil(() => !!h.querySelector('[data-testid="fs-field-zone_name"]'), 'yeniden deneme sonucu geldi');
    expect(m.searches).toEqual(['zone', 'zone']);
  });
});

describe('FieldSidebar — işe yarayan alanlar üstte', () => {
  it('sayaç boşken hazır liste; doluyken kişinin alanları; görülenler Diğer alanlardan önce', () => {
    const h = mount({ rows: [row(1, { CHANNEL_CODE: 'web' })] });
    expect(h.querySelector('[data-testid="fs-popular"]')!.textContent).toContain('kubernetes.pod_name');
    expect([...h.querySelectorAll('h5')].map(x => x.textContent)).toEqual(
      ['Seçili alanlar (1)', 'Popüler alanlar (1)', 'Yüklü satırlarda görülenler (1)', 'Diğer alanlar (1)']);
    expect(h.querySelectorAll('[data-testid="fs-field-CHANNEL_CODE"]')).toHaveLength(1);
    act(() => root!.unmount()); host!.remove();
    localStorage.setItem('logs.fieldUse', JSON.stringify({ thread_name: 3, 'gone.field': 9 }));
    const pop = mount().querySelector('[data-testid="fs-popular"]')!;
    expect(pop.querySelectorAll('[data-testid^="fs-field-"]')).toHaveLength(1);
    expect(pop.querySelector('[data-testid="fs-field-thread_name"]')).not.toBeNull();
  });
  it('kesilmiş listede olmayan ama kullanılan alan popülerde; kısa ad değil', () => {
    localStorage.setItem('logs.fieldUse', JSON.stringify({ 'transaction.code': 5, service: 9 }));
    const pop = mount({ fieldsTotal: 2000 }).querySelector('[data-testid="fs-popular"]')!;
    expect([...pop.querySelectorAll('[data-testid^="fs-field-"]')].map(e => e.getAttribute('data-testid'))).toEqual(['fs-field-transaction.code']);
  });
});
