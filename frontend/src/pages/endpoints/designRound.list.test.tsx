// @vitest-environment jsdom
//
// designRound.list.test.tsx — 2026-12-19 tasarım turu (Endpoints listesi), 1440 px / Compare açık.
//   E1  Calls / Avg / P99 (Compare Δ rozetiyle) ve P50 değeri kırpılmaz: kolon tabanları (minWidth)
//       değeri + rozeti taşır; varsayılan kolonlar 1440 px içerik bütçesinde HİÇBİR kolonu gizlemeden sığar.
//   E5  Method başlığı ("Method" + süzgeç hunisi) tam okunur: kolon tabanı başlığı taşır.
//   E4  "Path source priority" cümlesi tablo altında değil, Path başlığındaki HelpTip'te; cluster / env
//       seçiliyken url.path adımı da yazılı; metin TR + EN katalogda; balon tıkı sıralamayı değiştirmez.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { t } from '@/lib/i18n';
import { defaultPriority, fitColumnWidths, fitFloor, pickFlexColumn } from '@/lib/dataTable';
import type { DataTableColumn } from '@/lib/dataTable';
import type { EndpointRow } from '@/lib/types';
import EndpointsPage, { ENDPOINT_COLS, DEFAULT_COL_IDS } from '../Endpoints';

const m = vi.hoisted(() => ({ rows: [] as unknown[] }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    endpoints: () => Promise.resolve({ rows: m.rows, pool: 1000, poolCapped: false }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    clusters: () => Promise.resolve({ clusters: ['cluster-1'] }),
    getPreference: (k: unknown) => Promise.resolve({ key: k, model: null }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/SavedViewsBar', () => ({ SavedViewsBar: () => null }));
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const ROW: EndpointRow = { service: 'orders-api', path: '/orders', calls: 4000, errors: 3, errorRate: 0.1, avgMs: 48_200, p99Ms: 73_800, p50Ms: 20, p95Ms: 200, reqPerMin: 66.7 };

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(url = '/endpoints'): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><BrowserRouter><ConfirmProvider><EndpointsPage /></ConfirmProvider></BrowserRouter></QueryClientProvider>);
  });
  await settle(); await settle(); await settle();
  return host;
}
beforeEach(() => { m.rows = [ROW]; });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  try { localStorage.clear(); } catch { /* jsdom */ }
});

const col = (id: string) => ENDPOINT_COLS.find(c => c.id === id)!;

// DataTable'ın türsüz sığdırma girdisi (DataTable.tsx `fit` useMemo'sunun aynısı, sürüklenmiş genişlik yok).
function fitAt(budget: number) {
  const visible = ENDPOINT_COLS.filter(c => !c.headerHidden && DEFAULT_COL_IDS.includes(c.id)) as DataTableColumn<EndpointRow>[];
  const flexId = pickFlexColumn(visible, 120);
  return fitColumnWidths(visible.map((c, i) => ({
    id: c.id,
    px: c.flex ? null : c.width ?? 120,
    min: fitFloor({ ...c, flex: c.flex || c.id === flexId }, 120),
    flex: c.id === flexId && !c.flex,
    priority: defaultPriority(c, i === 0, c.id === flexId),
  })), 0, budget, 76)!;
}

describe('E1 / E5 — kolon tanımı (1440 px, Compare açık)', () => {
  it('Δ rozetli sayı kolonlarının ve Method\'un tabanı değeri / başlığı taşır', () => {
    // Tarayıcıda bakıldı (1440 px): Δ rozeti değerin ALTINDA (.cell-delta), yanında değil; taban yalnız değeri
    // taşır. "4.0K · 66.7" ≈ 66 px + 24 px dolgu; "1.23 min" ≈ 52 + 24. Geniş taban (112 / 108) Service, Method
    // ve Status'u sıkıştırıyordu.
    expect(col('calls').minWidth).toBeGreaterThanOrEqual(92);
    expect(col('avgMs').minWidth).toBeGreaterThanOrEqual(84);
    expect(col('p99Ms').minWidth).toBeGreaterThanOrEqual(84);
    expect(col('p50Ms').minWidth).toBeGreaterThanOrEqual(76);
    // "Method" (11 px, ~40) + boşluk + huni 24 px + dolgu 24 + .tcf-th payı 14 ≈ 104.
    expect(col('method').minWidth).toBeGreaterThanOrEqual(104);
    expect(col('method').width).toBeGreaterThanOrEqual(col('method').minWidth!);
  });

  it('1440 px içerik bütçesinde (1440 − 220 kenar çubuğu − 40 dolgu − 2 çerçeve − 22 açma kolonu) hiçbir kolon gizlenmez, sayılar tabanında kalır', () => {
    const fit = fitAt(1156);
    expect(fit.hidden).toEqual([]);
    const w = (id: string) => fit.widths[id] ?? col(id).width!;
    expect(w('calls')).toBeGreaterThanOrEqual(92);
    expect(w('avgMs')).toBeGreaterThanOrEqual(84);
    expect(w('p99Ms')).toBeGreaterThanOrEqual(84);
    expect(w('service')).toBeGreaterThanOrEqual(112);
    expect(w('status')).toBeGreaterThanOrEqual(190);
    expect(w('p50Ms')).toBeGreaterThanOrEqual(76);
    expect(w('method')).toBeGreaterThanOrEqual(104);
  });
});

describe('E1 — kıyas farkı değerin altında (kendi satırı)', () => {
  it('Calls / Avg / P99 hücresinde Δ rozeti .cell-delta içinde; değer metni hücrenin doğrudan çocuğu', async () => {
    m.rows = [{ ...ROW, priorCalls: 3000, priorErrors: 2, priorAvgMs: 40_000, priorP99Ms: 70_000 }];
    const el = await mount('/endpoints?src=span');
    const deltas = Array.from(el.querySelectorAll('tbody td .cell-delta')).filter(d => (d.textContent ?? '').includes('%'));
    expect(deltas.length).toBeGreaterThanOrEqual(3); // calls, avg, p99 (errors kolonu varsayılan kapalı)
    for (const d of deltas) {
      const td = d.closest('td')!;
      expect(td.className).toContain('num');
      // değer rozetle aynı satır kutusunda değil: rozet blok satırın içinde
      expect(d.parentElement).toBe(td);
    }
  });
});

describe('E4 — yol kaynağı cümlesi Path başlığının HelpTip\'inde', () => {
  it('tablo altında cümle yok; Path başlığında balon (MV okuması: url.path adımı yok)', async () => {
    const el = await mount();
    expect(el.textContent).not.toContain('Path source priority');
    const tip = el.querySelector<HTMLButtonElement>(`thead button[aria-label="${t('ep.pathSrcTip.mv', 'en')}"]`);
    expect(tip).not.toBeNull();
    expect(tip!.closest('th')?.textContent).toContain('Path');
    expect(t('ep.pathSrcTip.mv', 'en')).toContain('http.route (templated) → http.target');
    expect(t('ep.pathSrcTip.mv', 'en')).toContain('tdigest');
  });

  it('cluster seçiliyken ham okuma: url.path adımı balonda', async () => {
    const el = await mount('/endpoints?cluster=cluster-1');
    expect(el.querySelector(`thead button[aria-label="${t('ep.pathSrcTip.raw', 'en')}"]`)).not.toBeNull();
    expect(t('ep.pathSrcTip.raw', 'en')).toContain('→ url.path →');
  });

  it('balon tıkı başlığı sıralamaz', async () => {
    const el = await mount();
    const before = window.location.search;
    const tip = el.querySelector<HTMLButtonElement>(`thead button[aria-label="${t('ep.pathSrcTip.mv', 'en')}"]`)!;
    await act(async () => { tip.click(); });
    await settle();
    expect(window.location.search).toBe(before);
  });

  it('metin TR + EN katalogda', () => {
    expect(t('ep.pathSrcTip.raw', 'tr')).toContain('Yol kaynağı önceliği');
    expect(t('ep.pathSrcTip.raw', 'tr')).not.toBe(t('ep.pathSrcTip.raw', 'en'));
    expect(t('ep.pathSrcTip.mv', 'tr')).not.toBe(t('ep.pathSrcTip.mv', 'en'));
  });
});
