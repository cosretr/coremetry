// @vitest-environment jsdom
// DependenciesTable.dbColumns — 2026-12-18 (Databases tur 1, D5 + D8).
//
// NE ÇİVİLİYOR:
//   · kind="db" varsayılan kolonları ve sırası (Services hizası): Problems ayrı
//     kolon, gecikme Avg · P50 · P99; P95 "Columns ▾" menüsünde kapalı başlar,
//     seçilebilir ve seçim kalıcı; operatörün kendi gizlediği kolon da kalır.
//   · Problems hücresi: ÖNEM tonu + sayı, bağlantı eski satır içi işaretinkiyle
//     aynı adres (rowHref); sıra en ağır önem, eşitlikte sayı; problemsiz alta.
//   · /messaging (kind="queue"): 2026-12-19 (M5) P95 varsayılan kapalı, "Columns ▾"
//     menüsü var; diğer kolonlar ve sıra aynı. 2026-12-19 (tur 4, M5) — Problems kolonu
//     menüde KAPALI başlar; açılınca önem tonu, kendi adresi (problemHref) ve ipucu.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { TimeRange } from '@/lib/types';
import { DependenciesTable, dbProblemSortValue, type DepRow } from './DependenciesTable';

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/queries/dependencies', () => ({
  useDepTrends: () => ({ isPending: false, data: { list: [], capped: false } }),
  useDepDetail: () => ({ isPending: false, data: null }),
}));
vi.mock('@/features/dependencies/DetailDrawer', () => ({ DetailDrawer: () => null }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

// jsdom'un localStorage'ı bu ortamda eksik olabiliyor: Map destekli ikiz.
const store = new Map<string, string>();
vi.stubGlobal('localStorage', {
  getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => { store.set(k, v); },
  removeItem: (k: string) => { store.delete(k); }, clear: () => store.clear(), key: () => null, length: 0,
});

const RANGE: TimeRange = { preset: '1h' };
const BASE: DepRow = {
  system: 'oracle', instance: 'core-db', dbName: 'CORE', spanCount: 120, errorCount: 3, errorRate: 2.5,
  avgDurationMs: 12, p50DurationMs: 8, p95DurationMs: 40, p99DurationMs: 1234, callers: ['svc-a'],
};
const hrefOf = (r: DepRow) => `/database?system=${r.system}&instance=${r.instance}`;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function mount(node: React.ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter>{node}</MemoryRouter>); });
  return host;
}
function unmount() {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null;
}
const label = (c: { id: string; label: string }) => <span data-h={c.id}>{c.label}</span>;
const mountDb = (rows: DepRow[]) => mount(
  <DependenciesTable rows={rows} kind="db" range={RANGE} rowHref={hrefOf} reorderable renderHeadLabel={label} />);
const heads = (el: HTMLElement) => Array.from(el.querySelectorAll('thead [data-h]')).map(x => x.getAttribute('data-h'));
const colsBtn = (el: HTMLElement) => Array.from(el.querySelectorAll('button')).find(b => /^Columns/.test(b.textContent ?? ''));
async function openMenu(el: HTMLElement) {
  const trigger = colsBtn(el)!;
  await act(async () => { trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
}
const menuRows = () => [...document.querySelectorAll('[role="menuitemcheckbox"]')] as HTMLElement[];
async function toggle(el: HTMLElement, text: string) {
  await openMenu(el);
  const row = menuRows().find(r => r.textContent?.startsWith(text))!;
  expect(row, text).toBeTruthy();
  await act(async () => { row.click(); });
}

beforeEach(() => { store.clear(); });
afterEach(() => { unmount(); });

describe('kind="db" kolonları (D8)', () => {
  it('varsayılan sıra: Problems Instance\'tan sonra; Avg · P50 · P99; P95 kapalı', () => {
    const el = mountDb([BASE]);
    expect(heads(el)).toEqual([
      'system', 'database', 'name', 'problems', 'spanCount', 'errorRate', 'avg', 'p50', 'p99', 'trend', 'callers',
    ]);
    expect(el.querySelector('thead [data-h="problems"]')!.textContent).toBe('Problems');
    expect(colsBtn(el)).toBeTruthy();
  });

  it('P95 "Columns" menüsünde işaretsiz; açılınca görünür ve yeniden mount\'ta kalır', async () => {
    let el = mountDb([BASE]);
    await openMenu(el);
    const p95 = menuRows().find(r => r.textContent === 'P95')!;
    expect(p95.getAttribute('aria-checked')).toBe('false');
    expect(menuRows().find(r => r.textContent === 'P99')!.getAttribute('aria-checked')).toBe('true');
    await act(async () => { p95.click(); });
    expect(heads(el)).toContain('p95');
    expect(heads(el).indexOf('p95')).toBe(heads(el).indexOf('p50') + 1);
    unmount();
    el = mountDb([BASE]);
    expect(heads(el)).toContain('p95');
  });

  it('operatörün gizlediği kolon yeniden mount\'ta gizli kalır; P95 varsayılanı da durur', async () => {
    let el = mountDb([BASE]);
    await toggle(el, 'Top callers');
    expect(heads(el)).not.toContain('callers');
    unmount();
    el = mountDb([BASE]);
    expect(heads(el)).not.toContain('callers');
    expect(heads(el)).not.toContain('p95');
    expect(heads(el)).toContain('problems');
  });

  it('iki kind="db" tablosu (liste + receiver) kolon seçimini birbirinin üstüne yazmaz', async () => {
    const two = () => mount(<>
      <div data-panel="main"><DependenciesTable rows={[BASE]} kind="db" range={RANGE} rowHref={hrefOf} reorderable renderHeadLabel={label} /></div>
      <div data-panel="recv"><DependenciesTable rows={[BASE]} kind="db" range={RANGE} rowHref={hrefOf} storageKey="deps-db-receivers" renderHeadLabel={label} /></div>
    </>);
    const panel = (el: HTMLElement, id: string) => el.querySelector(`[data-panel="${id}"]`) as HTMLElement;
    let el = two();
    await openMenu(panel(el, 'main'));
    await act(async () => { menuRows().find(r => r.textContent === 'P95')!.click(); });
    await act(async () => { document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
    expect(menuRows()).toHaveLength(0);
    await toggle(panel(el, 'recv'), 'Top callers');
    unmount();
    el = two();
    expect(heads(panel(el, 'main'))).toContain('p95');
    expect(heads(panel(el, 'main'))).toContain('callers');
    expect(heads(panel(el, 'recv'))).not.toContain('callers');
    expect(heads(panel(el, 'recv'))).not.toContain('p95');
  });

  it('Problems hücresi: önem tonu + sayı, eski işaretle aynı bağlantı; Instance hücresinde işaret yok', () => {
    const el = mountDb([{ ...BASE, openProblems: 2, topSeverity: 'critical' }]);
    const row = el.querySelector('tbody tr')!;
    const cells = Array.from(row.querySelectorAll(':scope > td'));
    // 0 = aç hücresi; sıra başlıkla aynı (System, Database, Instance, Problems …).
    const probCell = cells[1 + heads(el).indexOf('problems')];
    const mark = probCell.querySelector('a.dep-prob-mark')!;
    expect(mark.getAttribute('href')).toBe(hrefOf(BASE));
    expect(mark.querySelector('.badge')!.className).toBe('badge b-err');
    expect(mark.textContent).toBe('2 problems');
    const nameCell = cells[1 + heads(el).indexOf('name')];
    expect(nameCell.querySelector('.dep-prob-mark')).toBeNull();
    expect(row.querySelectorAll('.dep-prob-mark')).toHaveLength(1);
  });

  it('problemsiz satırın Problems hücresi soluk tire', () => {
    const el = mountDb([BASE]);
    const cells = Array.from(el.querySelectorAll('tbody tr > td'));
    expect(cells[1 + heads(el).indexOf('problems')].textContent).toBe('—');
  });

  it('Problems sırası: en ağır önem, eşitlikte çok problem; problemsiz en altta', async () => {
    const rows: DepRow[] = [
      { ...BASE, instance: 'none-db' },
      { ...BASE, instance: 'warn-5', openProblems: 5, topSeverity: 'warning' },
      { ...BASE, instance: 'crit-1', openProblems: 1, topSeverity: 'critical' },
      { ...BASE, instance: 'crit-3', openProblems: 3, topSeverity: 'critical' },
      { ...BASE, instance: 'info-9', openProblems: 9, topSeverity: 'info' },
    ];
    const el = mountDb(rows);
    const th = el.querySelector('thead [data-h="problems"]')!.closest('th')!;
    await act(async () => { th.click(); });
    const order = () => Array.from(el.querySelectorAll('tbody tr')).map(tr =>
      rows.find(r => tr.textContent?.includes(r.instance!))!.instance);
    expect(order()).toEqual(['crit-3', 'crit-1', 'warn-5', 'info-9', 'none-db']);
    expect(dbProblemSortValue(rows[0])).toBeNull();
    expect(dbProblemSortValue(rows[3])! > dbProblemSortValue(rows[1])!).toBe(true);
  });

  it('biçim (D5): gecikme ve hata oranı lib/format üzerinden', () => {
    const el = mountDb([BASE]);
    const cells = Array.from(el.querySelectorAll('tbody tr > td'));
    // Gövde hücreleri gizli kolonu da taşır (CSS ile düşer): sıra tanım sırası.
    const ALL = ['system', 'database', 'name', 'problems', 'spanCount', 'errorRate', 'avg', 'p50', 'p95', 'p99', 'trend', 'callers'];
    expect(cells).toHaveLength(1 + ALL.length);
    const at = (id: string) => cells[1 + ALL.indexOf(id)].textContent ?? '';
    expect(at('avg')).toBe('12 ms');
    expect(at('p50')).toBe('8 ms');
    expect(at('p99')).toBe('1.23 s');
    expect(at('errorRate')).toBe('2.5%');
  });
});

// 2026-12-19 (Messaging tur 3, M5) — /messaging de ev standardında: Avg · P50 · P99 görünür, P95 "Columns ▾"
// menüsünde kapalı başlar ve seçilebilir. Tablo türlü (ad kolonu 'entity'); kalan kolonlar ve sıra aynı,
// Problems kolonu yok (ayrı karar).
describe('/messaging (kind="queue") — M5', () => {
  const Q: DepRow = { ...BASE, system: 'kafka', instance: undefined, dbName: undefined, destination: 'orders-topic',
    producePerMin: 3, consumePerMin: 2, openProblems: 2, topSeverity: 'critical' };
  const mountQ = () => mount(<DependenciesTable rows={[Q]} kind="queue" range={RANGE} reorderable renderHeadLabel={label} />);
  it('varsayılan gecikme kolonları Avg · P50 · P99; P95 ve Problems kapalı; diğer kolonlar ve sıra aynı', () => {
    const el = mountQ();
    expect(heads(el)).toEqual([
      'system', 'name', 'spanCount', 'produce', 'consume', 'p99delta', 'producep95', 'consumep95',
      'errorRate', 'avg', 'p50', 'p99', 'trend', 'callers',
    ]);
    expect(colsBtn(el)).toBeTruthy();
    expect(heads(el)).not.toContain('problems');
    // Operatör eylemi yokken kayıt yazılmaz (türlü tablo yalnız eylemle yazar): kayıtlı düzen ezilmez.
    expect([...store.keys()].some(k => k.includes('deps-queue') && /byClass|hv|unhidden/.test(store.get(k) ?? ''))).toBe(false);
  });
  it('P95 "Columns" menüsünden seçilebilir; P50\'nin ardına gelir ve yeniden mount\'ta kalır', async () => {
    const el = mountQ();
    await openMenu(el);
    const p95 = menuRows().find(r => r.textContent === 'P95')!;
    expect(p95.getAttribute('aria-checked')).toBe('false');
    await act(async () => { p95.click(); });
    expect(heads(el)).toContain('p95');
    expect(heads(el).indexOf('p95')).toBe(heads(el).indexOf('p50') + 1);
    unmount();
    expect(heads(mountQ())).toContain('p95');
  });
  it('biçim: P95 kapalıyken de hücre gövdede (CSS ile düşer); sayı yazımı lib/format', () => {
    const el = mount(<DependenciesTable rows={[Q]} kind="queue" range={RANGE} renderHeadLabel={label} />);
    const cells = Array.from(el.querySelectorAll('tbody tr > td'));
    expect(cells).toHaveLength(1 + heads(el).length + 2); // + gizli Problems ve P95 hücreleri
    const text = cells.map(c => c.textContent ?? '');
    expect(text).toContain('40 ms');
    expect(text).toContain('1.23 s');
    expect(text).toContain('2.5%');
  });
  // 2026-12-19 (Messaging tur 4, M5) — Problems kolonu.
  it('Problems "Columns" menüsünde işaretsiz; açılınca önem tonu, problemHref bağlantısı ve kuyruk ipucu; problemsiz tire', async () => {
    const rows: DepRow[] = [
      { ...Q, problemHref: '/problems?problem=p-1', problemTip: ' cluster-note.' },
      { ...Q, destination: 'billing-topic', openProblems: undefined, topSeverity: undefined },
    ];
    const el = mount(<DependenciesTable rows={rows} kind="queue" range={RANGE} reorderable renderHeadLabel={label} />);
    await openMenu(el);
    const prob = menuRows().find(r => r.textContent === 'Problems')!;
    expect(prob, 'Problems menüde').toBeTruthy();
    expect(prob.getAttribute('aria-checked')).toBe('false');
    await act(async () => { prob.click(); });
    expect(heads(el)).toContain('problems');
    const trs = Array.from(el.querySelectorAll('tbody tr')).filter(tr => tr.querySelectorAll(':scope > td').length > 3);
    const all = ['system', 'name', 'problems'];
    const probCell = (tr: Element) => tr.querySelectorAll(':scope > td')[1 + all.indexOf('problems')];
    const withProb = trs.find(tr => tr.textContent?.includes('orders-topic'))!;
    const mark = probCell(withProb).querySelector('a.dep-prob-mark')!;
    expect(mark.getAttribute('href')).toBe('/problems?problem=p-1');
    expect(mark.querySelector('.badge')!.className).toBe('badge b-err');
    expect(mark.getAttribute('title')).toContain('cluster-note.');
    const none = trs.find(tr => tr.textContent?.includes('billing-topic'))!;
    expect(probCell(none).textContent).toBe('—');
  });
});
