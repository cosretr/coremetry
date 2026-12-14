// @vitest-environment jsdom
// AiEvalPanel.contract.test.tsx — v0.10.940 (Settings › CoSRE › Değerlendirme).
// Ağ mock'lu sözleşme: başlık varsayılan profili + ayrılan yüzeyi söyler;
// çip seçimi Koş'un gövdesidir; koşu sürerken ilerleme çubuğu (role=
// progressbar), Koş kapalı + sebep, Durdur; sunucunun 409 metni aynen
// görünür; tablolar standartta (Kaldı yalnız >0'da cell-err, sayı hücresi
// mono DEĞİL, boş değer soluk "—", boşken başlık kalır); kalan vaka satırı
// gerçek ?case= linki ve çekmece bölümleri; /ai bağlantısı ?source=evalset.
// v0.10.940 — başlık profili kataloğun defaultProfileId'si (son koşunun
// bayat profili değil); katalog alt sekme dönüşünde ve başlatma hatasında
// tazelenir; kıyas ipucu duruma göre (süren / başarısız).
// v0.10.1316 — ajan kipi: özet sütunları ve çekmecenin "Araç izi".
// Faz 2 dilim 1 R11: `.evs-*` kancaları `data-evs-*` özniteliği, `.badge` → `[data-slot=badge]`
// (sınıflar silindi; iddiaların anlamı aynı).
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '@/test/radixJsdom';
import { MemoryRouter, useLocation, useNavigate, useSearchParams, type NavigateFunction } from 'react-router';
import type { EvalCaseResult, EvalRunSummary, EvalsetCatalog } from '@/lib/types';

const CATALOG: EvalsetCatalog = {
  ready: true, appVersion: 'v0.10.940', promptVersion: '7a1a932c0d3e9f21', total: 29, defaultProfileId: 'yerel',
  surfaces: [
    { surface: 'IntentClassify', cases: 20, profileId: 'kucuk', profileLabel: 'Küçük', provider: 'openai', model: 'qwen3.5-2b', baseUrl: 'http://ollama:11434/v1' },
    { surface: 'Problem', cases: 6, profileId: 'yerel', profileLabel: 'Yerel gemma', provider: 'openai', model: 'gemma4-31b', baseUrl: 'http://ollama:11434/v1' },
    { surface: 'SLOBurn', cases: 3, profileId: 'yerel', profileLabel: 'Yerel gemma', provider: 'openai', model: 'gemma4-31b', baseUrl: 'http://ollama:11434/v1' },
  ],
};

const run = (id: string, over: Partial<EvalRunSummary> = {}): EvalRunSummary => ({
  id, status: 'done', startedAt: '2026-09-26T18:40:00Z', updatedAt: '2026-09-26T18:50:00Z', finishedAt: '2026-09-26T18:50:00Z',
  startedBy: 'admin@example.com', appVersion: 'v0.10.940', promptVersion: '7a1a932c0d3e9f21', model: 'gemma4-31b', profileId: 'yerel',
  surfaces: [], total: 29, done: 29, pass: 26, fail: 3, skipped: 0, rubricMean: 0.91, error: '',
  bySurface: [
    { surface: 'IntentClassify', cases: 20, pass: 19, fail: 1, skipped: 0, unknownEntities: null, avgLatencyMs: 1400 },
    { surface: 'Problem', cases: 6, pass: 6, fail: 0, skipped: 0, unknownEntities: 0, avgLatencyMs: 5230 },
  ],
  ...over,
});

const kase = (id: string, over: Partial<EvalCaseResult> = {}): EvalCaseResult => ({
  id, surface: 'IntentClassify', why: 'küçük model niyeti kaçırmasın', ok: true, skipped: false, skipReason: '', latencyMs: 1400,
  fails: [], unknownEntities: 0, rubricTotal: 1, profileId: 'kucuk', model: 'qwen3.5-2b',
  input: 'checkout servisi nerede?', inputTruncated: false, answer: '{"intent":"none"}', answerTruncated: false,
  error: '', expect: { intent: 'find_entity', intentService: 'checkout' },
  ...over,
});

const IDLE_RUNS = [run('ev-new', { pass: 26 }), run('ev-old', { pass: 27, startedAt: '2026-09-25T10:00:00Z', finishedAt: '2026-09-25T10:10:00Z' })];
const DETAIL = {
  run: IDLE_RUNS[0],
  cases: [
    kase('intent-checkout-find', { ok: false, fails: ['intent: want find_entity got none'], answerTruncated: true }),
    kase('intent-ok'),
  ],
};

const api = vi.hoisted(() => ({
  aiEvalsetCatalog: vi.fn(async (..._a: unknown[]) => ({}) as unknown),
  aiEvalsetRuns: vi.fn(async (..._a: unknown[]) => ({ runs: [] as unknown[] })),
  aiEvalsetRun: vi.fn(async (..._a: unknown[]) => ({}) as unknown),
  aiEvalsetStartRun: vi.fn(async (..._a: unknown[]) => ({}) as unknown),
  aiEvalsetCancelRun: vi.fn(async (..._a: unknown[]) => ({ ok: true })),
  aiEvalsetCompare: vi.fn(async (..._a: unknown[]) => ({}) as unknown),
  aiEvalsetFluencyReport: vi.fn(async (..._a: unknown[]) => undefined),
  aiEvalsetLoopFirstScorecard: vi.fn(async (..._a: unknown[]) => undefined),
  copilotScopeNames: vi.fn(async (..._a: unknown[]) => ({ names: [] as string[], services: [] as number[] })),
}));
vi.mock('@/lib/api', () => ({ api }));

import { AiEvalPanel } from './AiEvalPanel';

let host: HTMLDivElement | null = null; let root: Root | null = null;
let where = '';
let nav: NavigateFunction | null = null;
function Where() { const l = useLocation(); where = l.pathname + l.search; nav = useNavigate(); return null; }
// Alt sekme kabuğu: `?tab=eval` dışında panel bağlı değil (AiTab gibi).
function Tabbed() { const [sp] = useSearchParams(); return sp.get('tab') === 'eval' ? <AiEvalPanel /> : null; }
function render(node: ReactNode, entry = '/settings/ai?tab=eval'): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => {
    root!.render(<MemoryRouter initialEntries={[entry]}><QueryClientProvider client={qc}>{node}<Where /></QueryClientProvider></MemoryRouter>);
  });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  for (const f of Object.values(api)) f.mockReset();
  try { localStorage.clear(); } catch { /* jsdom */ }
});
// Katalog + liste paralel, detay listeye bağlı (seçili koşu kimliği listeden):
// tek tur yetmez — birkaç tur bekle.
const tick = async () => {
  for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); });
};
const button = (el: ParentNode, text: string) =>
  Array.from(el.querySelectorAll('button')).find(b => b.textContent?.trim() === text) as HTMLButtonElement | undefined;
const tables = (el: HTMLElement) => Array.from(el.querySelectorAll('table'));
const cellsOf = (tr: Element) => Array.from(tr.querySelectorAll('td'));

function idle() {
  api.aiEvalsetCatalog.mockResolvedValue(CATALOG);
  api.aiEvalsetRuns.mockResolvedValue({ runs: IDLE_RUNS });
  api.aiEvalsetRun.mockResolvedValue(DETAIL);
}

describe('AiEvalPanel', () => {
  // v0.10.2323 (H1) — akıcılık seti: iki profil sırayla; rapor düğmesi konuşma koşusunda.
  it('akıcılık seti: iki profil seçimi Koş gövdesine profiles olarak; konuşma koşusunda rapor indirilir', async () => {
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, conversation: { surface: 'ChatConversation', cases: 20, turns: 49,
      profiles: [{ id: 'yerel', label: 'Yerel gemma', model: 'gemma4-31b' }, { id: 'kucuk', label: 'Küçük', model: 'qwen3.5-2b' }] } });
    api.aiEvalsetRuns.mockResolvedValue({ runs: IDLE_RUNS });
    api.aiEvalsetRun.mockResolvedValue({ ...DETAIL, cases: [kase('conv-x@yerel', { mode: 'conversation', ok: false, fails: ['tur 1: x'] })] });
    api.aiEvalsetStartRun.mockResolvedValue({ run: run('ev-3', { status: 'running', done: 0, finishedAt: '' }) });
    const el = render(<AiEvalPanel />);
    await tick();
    const box = el.querySelector('[data-evs-fluency]')!;
    expect(box.textContent).toContain('20 çok turlu konuşma, profil başına 49 sohbet turu');
    const selects = box.querySelectorAll('select');
    act(() => {
      selects[1].value = 'kucuk';
      selects[1].dispatchEvent(new Event('change', { bubbles: true }));
    });
    expect(box.textContent).toContain('98 sohbet turu');
    act(() => { button(box, 'İki profille koş')!.click(); });
    await tick();
    expect(api.aiEvalsetStartRun).toHaveBeenCalledWith(['ChatConversation'], '', ['yerel', 'kucuk']);
    // v0.10.2331 — üslup yalnız bu koşu için zorlanır (canlı ayar = gövdede yok).
    act(() => {
      selects[2].value = 'on';
      selects[2].dispatchEvent(new Event('change', { bubbles: true }));
    });
    act(() => { button(box, 'İki profille koş')!.click(); });
    await tick();
    expect(api.aiEvalsetStartRun).toHaveBeenLastCalledWith(['ChatConversation'], '', ['yerel', 'kucuk'], true);
    const dl = button(el, 'Akıcılık raporunu indir (.md)')!;
    act(() => { dl.click(); });
    expect(api.aiEvalsetFluencyReport).toHaveBeenCalledWith(IDLE_RUNS[0].id);
    // v0.10.2496 — setsiz konuşma koşusunda karne düğmesi yok.
    expect(button(el, 'Karneyi indir (.md)')).toBeUndefined();
  });

  // v0.10.2496 — döngü-önce ölçüm seti: aynı satır bileşeni, gövdede conversationSet; karne yalnız useCase'li koşuda.
  it('döngü-önce seti: Koş gövdesine conversationSet; useCase taşıyan koşuda karne indirilir', async () => {
    const profiles = [{ id: 'profil-hizli', label: 'Hızlı', model: 'm1' }, { id: 'profil-buyuk', label: 'Büyük', model: 'm2' }];
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, defaultProfileId: 'profil-hizli',
      conversation: { surface: 'ChatConversation', cases: 20, turns: 49, profiles },
      loopFirst: { surface: 'ChatConversation', set: 'loopfirst', cases: 30, turns: 85, profiles } });
    api.aiEvalsetRuns.mockResolvedValue({ runs: IDLE_RUNS });
    api.aiEvalsetRun.mockResolvedValue({ ...DETAIL, cases: [kase('lf-x@profil-hizli', { mode: 'conversation', useCase: 'kok_neden' })] });
    api.aiEvalsetStartRun.mockResolvedValue({ run: run('ev-3', { status: 'running', done: 0, finishedAt: '' }) });
    api.aiEvalsetLoopFirstScorecard.mockResolvedValue(undefined);
    const el = render(<AiEvalPanel />);
    await tick();
    const box = el.querySelector('[data-evs-loopfirst]')!;
    expect(box.textContent).toContain('Döngü-önce ölçüm seti (konuşma)');
    expect(box.textContent).toContain('30 çok turlu konuşma, profil başına 85 sohbet turu');
    const selects = box.querySelectorAll('select');
    act(() => {
      selects[1].value = 'profil-buyuk';
      selects[1].dispatchEvent(new Event('change', { bubbles: true }));
    });
    act(() => { button(box, 'İki profille koş')!.click(); });
    await tick();
    expect(api.aiEvalsetStartRun).toHaveBeenCalledWith(['ChatConversation'], '', ['profil-hizli', 'profil-buyuk'], undefined, undefined, 'loopfirst');
    act(() => { button(el, 'Karneyi indir (.md)')!.click(); });
    expect(api.aiEvalsetLoopFirstScorecard).toHaveBeenCalledWith(IDLE_RUNS[0].id);
  });

  // Çekimserlik seti: aynı satır bileşeni, gövdede conversationSet 'abstain'; yoksa satır yok.
  it('çekimserlik seti: Koş gövdesine conversationSet abstain; katalogda yoksa satır çizilmez', async () => {
    const profiles = [{ id: 'profil-hizli', label: 'Hızlı', model: 'm1' }];
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, defaultProfileId: 'profil-hizli',
      loopFirst: { surface: 'ChatConversation', set: 'loopfirst', cases: 30, turns: 85, profiles },
      abstain: { surface: 'ChatConversation', set: 'abstain', cases: 10, turns: 10, profiles } });
    api.aiEvalsetRuns.mockResolvedValue({ runs: IDLE_RUNS });
    api.aiEvalsetRun.mockResolvedValue(DETAIL);
    api.aiEvalsetStartRun.mockResolvedValue({ run: run('ev-4', { status: 'running', done: 0, finishedAt: '' }) });
    const el = render(<AiEvalPanel />);
    await tick();
    const box = el.querySelector('[data-evs-abstain]')!;
    expect(box.textContent).toContain('Çekimserlik seti (konuşma)');
    expect(box.textContent).toContain('10 tek turlu konuşma');
    expect(box.textContent).toContain('10 sohbet turu · sırayla koşar');
    act(() => { button(box, 'Tek profille koş')!.click(); });
    await tick();
    expect(api.aiEvalsetStartRun).toHaveBeenCalledWith(['ChatConversation'], '', ['profil-hizli'], undefined, undefined, 'abstain');
    // Döngü-önce satırı ayrı kalır.
    expect(el.querySelector('[data-evs-loopfirst]')).not.toBeNull();

    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, defaultProfileId: 'profil-hizli' });
    const el2 = render(<AiEvalPanel />);
    await tick();
    expect(el2.querySelector('[data-evs-abstain]')).toBeNull();
  });

  it('başlık: varsayılan profil kataloğun defaultProfileId\'sinden; ayrılan yüzey tek satırda; /ai linki kaynaklı', async () => {
    idle();
    const el = render(<AiEvalPanel />);
    await tick();
    const kv = el.querySelector('dl.keyval')!;
    expect(kv.textContent).toContain('Yerel gemma (openai)');
    expect(kv.textContent).toContain('gemma4-31b');
    expect(kv.textContent).toContain('7a1a932c0d3e9f21');
    expect(el.textContent).toContain('Farklı profile yönlenen: IntentClassify → Küçük (qwen3.5-2b)');
    const link = Array.from(el.querySelectorAll('a')).find(a => a.textContent?.includes("/ai'da, Kaynak: Değerlendirme"))!;
    expect(link.getAttribute('href')).toBe('/ai?source=evalset');
  });

  it('başlık: son koşunun bayat profili değil, kataloğun ŞİMDİKİ varsayılanı', async () => {
    // v0.10.940 — son koşular "yerel" ile yapıldı, operatör sonra kardeş
    // sekmede varsayılanı "kucuk"a çevirdi. Başlık bir sonraki koşunun
    // profilini söyler: Küçük; artık ayrılan yüzeyler Problem + SLOBurn.
    idle();
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, defaultProfileId: 'kucuk' });
    const el = render(<AiEvalPanel />);
    await tick();
    expect(IDLE_RUNS[0].profileId).toBe('yerel');
    const kv = el.querySelector('dl.keyval')!;
    expect(kv.textContent).toContain('Küçük (openai)');
    expect(kv.textContent).toContain('qwen3.5-2b');
    expect(kv.textContent).not.toContain('Yerel gemma');
    expect(el.textContent).toContain('Farklı profile yönlenen: Problem → Yerel gemma (gemma4-31b) · SLOBurn → Yerel gemma (gemma4-31b)');
  });

  it('katalog alt sekme dönüşünde (yeniden bağlanınca) staleTime içinde de tazelenir', async () => {
    // v0.10.940 — refetchOnMount 'always': kardeş sekmede kaydedilen ayar
    // (ready / varsayılan profil) 60 s beklemeden başlığa düşsün. Liste
    // (staleTime 8 s) aynı dönüşte yeniden okunmaz — fark bilerek.
    idle();
    render(<Tabbed />);
    await tick();
    expect(api.aiEvalsetCatalog).toHaveBeenCalledTimes(1);
    expect(api.aiEvalsetRuns).toHaveBeenCalledTimes(1);
    act(() => { void nav!('/settings/ai?tab=providers', { replace: true }); });
    await tick();
    act(() => { void nav!('/settings/ai?tab=eval', { replace: true }); });
    await tick();
    expect(api.aiEvalsetCatalog).toHaveBeenCalledTimes(2);
    expect(api.aiEvalsetRuns).toHaveBeenCalledTimes(1);
  });

  it('çipler aria-pressed; seçim Koş gövdesi; başarıda koşu parametreleri silinir', async () => {
    idle();
    api.aiEvalsetStartRun.mockResolvedValue({ run: run('ev-3', { status: 'running', done: 0, finishedAt: '', surfaces: ['Problem'], total: 6 }) });
    const el = render(<AiEvalPanel />, '/settings/ai?tab=eval&run=ev-old&case=x');
    await tick();
    const all = button(el, 'Tümü 29')!;
    const problem = button(el, 'Problem 6')!;
    expect(all.getAttribute('aria-pressed')).toBe('true');
    expect(problem.getAttribute('aria-pressed')).toBe('false');
    act(() => { problem.click(); });
    expect(button(el, 'Tümü 29')!.getAttribute('aria-pressed')).toBe('false');
    expect(button(el, 'Problem 6')!.getAttribute('aria-pressed')).toBe('true');
    expect(el.textContent).toContain('6 vaka · sırayla koşar');
    act(() => { button(el, 'Koş')!.click(); });
    await tick();
    expect(api.aiEvalsetStartRun).toHaveBeenCalledWith(['Problem'], ''); // v0.10.1311 — '' = otomatik araç seti
    expect(where).toBe('/settings/ai?tab=eval');
  });

  // v0.10.1311 — araç seti: döngü yüzeyi olan katalogda seçici (Otomatik
  // çözümü yazar); seçim Koş gövdesine gider; koşu geçmişi ve çekmece
  // araç setini gösterir; döngüsüz katalogda seçici yok.
  it('araç seti seçici → Koş gövdesi; geçmiş kolonu ve çekmece araç setini gösterir', async () => {
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, toolset: 'simple' });
    api.aiEvalsetRuns.mockResolvedValue({ runs: [run('ev-new', { toolset: 'simple', toolsetPinned: true }), run('ev-old', { toolset: 'full', startedAt: '2026-09-25T10:00:00Z' })] });
    api.aiEvalsetRun.mockResolvedValue({ run: run('ev-new', { toolset: 'simple', toolsetPinned: true }),
      cases: [kase('biz', { ok: false, fails: ['missing: x'], surface: 'ChatCodeResolve', toolset: 'simple' })] });
    api.aiEvalsetStartRun.mockResolvedValue({ run: run('ev-3', { status: 'running', done: 0, finishedAt: '' }) });
    const el = render(<AiEvalPanel />, '/settings/ai?tab=eval&case=biz');
    await tick();
    // Çekmece önce: Koş başarısı ?case='i siler.
    const drawer = document.body.querySelector('[aria-label="Vaka ayrıntısı"]')!;
    expect(drawer.textContent).toContain('Araç seti');
    expect(drawer.textContent).toContain('basit');
    const group = el.querySelector('[role="radiogroup"][aria-label="Araç seti"]')!;
    expect(group.textContent).toContain('Otomatik (basit)');
    act(() => { button(group, 'Tam')!.click(); });
    act(() => { button(el, 'Koş')!.click(); });
    await tick();
    expect(api.aiEvalsetStartRun).toHaveBeenCalledWith([], 'full');
    const history = tables(el)[2];
    expect(Array.from(history.querySelectorAll('thead th')).some(th => th.textContent?.includes('Araç seti'))).toBe(true);
    const body = history.querySelector('tbody')!.textContent!;
    expect(body).toContain('basit (açık)');
    expect(body).toContain('tam');
  });

  // v0.10.2513 — koşu seçimleri: takım (sunucu aramalı seçici, boş = otomatik),
  // düşünme (canlı / açık / kapalı) ve v0.10.2510 klasik yol Koş gövdesine; seçimsiz
  // koşunun çağrısı eskisi gibi. Özet satırı takımı ve düşünmeyi yazar.
  it('koşu seçimleri: düşünme + klasik yol Koş gövdesine; takım seçicisi önden katalog çekmez', async () => {
    api.aiEvalsetCatalog.mockResolvedValue(CATALOG);
    api.aiEvalsetRuns.mockResolvedValue({ runs: [run('ev-new', { team: 'team-alpha', teamAuto: true, thinking: 'off' })] });
    api.aiEvalsetRun.mockResolvedValue({ run: run('ev-new', { team: 'team-alpha', teamAuto: true, thinking: 'off' }), cases: [] });
    api.aiEvalsetStartRun.mockResolvedValue({ run: run('ev-3', { status: 'running', done: 0, finishedAt: '' }) });
    const el = render(<AiEvalPanel />, '/settings/ai?tab=eval');
    await tick();
    const opts = el.querySelector('[data-evs-run-options]')!;
    expect(opts.textContent).toContain('Servislerim takımı');
    expect(api.copilotScopeNames).not.toHaveBeenCalled(); // eager seçenek listesi yok
    expect(el.textContent).toContain('takım team-alpha (otomatik)');
    expect(el.textContent).toContain('düşünme kapalı');
    act(() => { button(opts.querySelector('[role="radiogroup"][aria-label="Düşünme"]')!, 'Kapalı')!.click(); });
    act(() => { (opts.querySelector('[role="checkbox"]') as HTMLElement).click(); });
    act(() => { button(el, 'Koş')!.click(); });
    await tick();
    expect(api.aiEvalsetStartRun).toHaveBeenCalledWith([], '', [], undefined, undefined, undefined, { team: '', thinking: 'off', classicPath: true, evidence: '' });
  });

  it('döngü yüzeyi olmayan katalogda araç seti seçicisi yok', async () => {
    idle();
    const el = render(<AiEvalPanel />);
    await tick();
    expect(el.querySelector('[role="radiogroup"][aria-label="Araç seti"]')).toBeNull();
  });

  it('başlatma 409 → sunucunun metni aynen', async () => {
    idle();
    api.aiEvalsetStartRun.mockRejectedValue(new Error('HTTP 409: {"error":"bir değerlendirme koşusu zaten sürüyor","run":{}}'));
    const el = render(<AiEvalPanel />);
    await tick();
    act(() => { button(el, 'Koş')!.click(); });
    await tick();
    expect(el.querySelector('[role="alert"]')!.textContent).toBe('bir değerlendirme koşusu zaten sürüyor');
    // v0.10.940 — başlatma hatası kataloğu da tazeler (503 = ready değişti).
    expect(api.aiEvalsetCatalog).toHaveBeenCalledTimes(2);
  });

  it('koşu sürerken: ilerleme çubuğu, Koş kapalı + sebep, Durdur; iptal 409 metni', async () => {
    const live = run('ev-live', { status: 'running', done: 12, pass: 11, fail: 1, finishedAt: '', startedAt: new Date(Date.now() - 250_000).toISOString() });
    api.aiEvalsetCatalog.mockResolvedValue(CATALOG);
    api.aiEvalsetRuns.mockResolvedValue({ runs: [live, ...IDLE_RUNS] });
    api.aiEvalsetRun.mockResolvedValue({ run: live, cases: [] });
    api.aiEvalsetCancelRun.mockRejectedValue(new Error('HTTP 409: {"error":"koşu bu sunucuda sürmüyor ya da bitti"}'));
    const el = render(<AiEvalPanel />);
    await tick();
    const bar = el.querySelector('[role="progressbar"]')!;
    expect(bar.getAttribute('aria-valuenow')).toBe('12');
    expect(bar.getAttribute('aria-valuemin')).toBe('0');
    expect(bar.getAttribute('aria-valuemax')).toBe('29');
    expect(el.textContent).toMatch(/Koşuyor · 12 \/ 29 vaka · 4 dk \d+ sn · sayfadan ayrılabilirsin, koşu sunucuda sürer/);
    expect(button(el, 'Koş')!.disabled).toBe(true);
    expect(el.textContent).toContain('Bir koşu sürüyor');
    // Başka sunucuda süren koşu: ara sonuç yok — "kalan vaka yok" DENMEZ.
    expect(el.textContent).toContain('Ara sonuçlar koşuyu yürüten sunucuda');
    // Karşılaştırma: süren koşu bitince kıyaslanır (seçici kapalı).
    expect(el.textContent).toContain('Seçili koşu bitince karşılaştırılabilir.');
    act(() => { button(el, 'Durdur')!.click(); });
    await tick();
    expect(api.aiEvalsetCancelRun).toHaveBeenCalledWith('ev-live');
    expect(el.querySelector('[role="alert"]')!.textContent).toBe('koşu bu sunucuda sürmüyor ya da bitti');
  });

  it('AI hazır değilse Koş kapalı ve sebebi yazılı; ilerleme yok', async () => {
    idle();
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, ready: false });
    const el = render(<AiEvalPanel />);
    await tick();
    expect(button(el, 'Koş')!.disabled).toBe(true);
    expect(el.textContent).toContain('CoSRE yapılandırılmamış ya da kapalı');
    expect(el.querySelector('[role="progressbar"]')).toBeNull();
    expect(button(el, 'Durdur')).toBeUndefined();
  });

  it('yüzey özeti: Kaldı yalnız >0\'da cell-err, null → soluk —, sayı mono değil, tr-TR ondalık', async () => {
    idle();
    const el = render(<AiEvalPanel />);
    await tick();
    const [summary] = tables(el);
    const rows = Array.from(summary.querySelectorAll('tbody tr'));
    expect(rows.length).toBe(2);
    const intent = cellsOf(rows.find(r => r.textContent?.startsWith('IntentClassify'))!);
    const problem = cellsOf(rows.find(r => r.textContent?.startsWith('Problem'))!);
    expect(intent[2].className).toContain('cell-err');
    expect(problem[2].className).not.toContain('cell-err');
    expect(intent[3].querySelector('.cell-empty')!.textContent).toBe('—');
    expect(problem[3].textContent).toBe('0');
    expect(intent[4].textContent).toBe('1,4');
    for (const td of intent.slice(1)) {
      expect(td.className).toContain('num');
      expect(td.className).not.toMatch(/\bmono\b/);
    }
  });

  // v0.10.1316 — ajan kipi: yüzey özetinde iki yeni sütun (null → soluk —),
  // ajan vakası çekmecesinde "ajan" rozeti + "Araç izi" sıralı listesi.
  it('ajan kipi: özet sütunları (null —), çekmecede rozet + Araç izi listesi', async () => {
    const agentRun = run('ev-new', { bySurface: [
      { surface: 'IntentClassify', cases: 20, pass: 19, fail: 1, skipped: 0, unknownEntities: null, avgLatencyMs: 1400, agentCases: 0, avgToolCalls: null, avgTokens: null },
      { surface: 'ChatLoop', cases: 2, pass: 1, fail: 1, skipped: 0, unknownEntities: 0, avgLatencyMs: 42000, agentCases: 2, avgToolCalls: 2.5, avgTokens: 6100 },
    ] });
    api.aiEvalsetCatalog.mockResolvedValue(CATALOG);
    api.aiEvalsetRuns.mockResolvedValue({ runs: [agentRun] });
    api.aiEvalsetRun.mockResolvedValue({ run: agentRun, cases: [kase('agent-checkout', {
      surface: 'ChatLoop', ok: false, fails: ['missing tool: compare_periods'], mode: 'agent',
      expect: { anyOfTools: ['compare_periods', 'get_service_health'], maxToolCalls: 6 },
      agent: { tier: 'loop', rounds: 3, calls: 4, executed: 3, skipped: 1, modelCalls: 3, inputTokens: 5200, outputTokens: 900, cachedTokens: 0, capped: false,
        steps: [
          { i: 1, tool: 'get_service_health', args: '{"service":"checkout"}', ok: true, skipped: false, ms: 120, bytes: 2048, preview: '{"p95_ms":1830}' },
          { i: 2, tool: 'compare_periods', args: '{}', ok: false, skipped: true, ms: 0, bytes: 0, preview: 'skipped' },
        ] },
    })] });
    const el = render(<AiEvalPanel />, '/settings/ai?tab=eval&case=agent-checkout');
    await tick();
    const [summary] = tables(el);
    const heads = Array.from(summary.querySelectorAll('thead th')).map(th => th.textContent ?? '');
    expect(heads.some(h => h.includes('Araç çağrısı'))).toBe(true);
    expect(heads.some(h => h.includes('Token'))).toBe(true);
    const rows = Array.from(summary.querySelectorAll('tbody tr'));
    const intent = cellsOf(rows.find(r => r.textContent?.startsWith('IntentClassify'))!);
    const loop = cellsOf(rows.find(r => r.textContent?.startsWith('ChatLoop'))!);
    expect(intent[5].querySelector('.cell-empty')!.textContent).toBe('—');
    expect(intent[6].querySelector('.cell-empty')!.textContent).toBe('—');
    expect(loop[5].textContent).toBe('2,5');
    expect(loop[6].textContent).toBe('6,1k');
    const drawer = document.body.querySelector('[aria-label="Vaka ayrıntısı"]')!;
    expect(drawer.textContent).toContain('ajan');
    expect(drawer.textContent).toContain('Araç izi');
    expect(drawer.textContent).toContain('döngü · 3 tur · 4 çağrı (1 atlandı) · 6,1k token');
    expect(drawer.textContent).toContain('Araçlardan en az biri: compare_periods / get_service_health');
    const items = Array.from(drawer.querySelectorAll('ol[data-evs-trail] > li'));
    expect(items.length).toBe(2);
    expect(items[0].textContent).toContain('get_service_health');
    expect(items[1].textContent).toContain('atlandı');
    // Liste, tablo değil (≤12 sabit sıralı adım).
    expect(drawer.querySelector('ol[data-evs-trail] table')).toBeNull();
  });

  it('tek çağrılı vakada Araç izi bölümü ve ajan rozeti yok', async () => {
    idle();
    render(<AiEvalPanel />, '/settings/ai?tab=eval&case=intent-checkout-find');
    await tick();
    const drawer = document.body.querySelector('[aria-label="Vaka ayrıntısı"]')!;
    expect(drawer.textContent).not.toContain('Araç izi');
    expect(drawer.querySelector('[data-slot="badge"]')!.textContent).not.toBe('ajan'); // R11: shadcn Badge / StatusBadge
  });

  it('kalan vaka satırı gerçek ?case= linki; çekmece bölümleri + kırpma notu', async () => {
    idle();
    const el = render(<AiEvalPanel />);
    await tick();
    const failing = tables(el)[1];
    const rows = Array.from(failing.querySelectorAll('tbody tr'));
    expect(rows.length).toBe(1);
    expect(rows[0].textContent).toContain('intent: want find_entity got none');
    const a = rows[0].querySelector('a.row-link') as HTMLAnchorElement;
    expect(a.getAttribute('href')).toBe('/settings/ai?tab=eval&run=ev-new&case=intent-checkout-find');
    act(() => { a.click(); });
    await tick();
    expect(where).toBe('/settings/ai?tab=eval&run=ev-new&case=intent-checkout-find');
    const drawer = document.body.textContent ?? '';
    for (const s of ['Özet', 'Neden', 'Beklenti', 'Girdi', 'Model cevabı', 'Niyet: find_entity · servis: checkout', 'kırpıldı — ilk 16 KiB']) {
      expect(drawer, s).toContain(s);
    }
    expect(document.body.querySelector('ul[data-evs-fails]')!.textContent).toBe('intent: want find_entity got none');
  });

  it('koşu geçmişi: Fark eksi → cell-err; durum nokta + metin; satır ?run= linki', async () => {
    idle();
    const el = render(<AiEvalPanel />);
    await tick();
    const history = tables(el)[2];
    const rows = Array.from(history.querySelectorAll('tbody tr'));
    expect(rows.length).toBe(2);
    const newest = cellsOf(rows[0]);
    expect(newest[3].querySelector('.status-dot')).not.toBeNull();
    expect(newest[3].textContent).toBe('Bitti');
    expect(newest[3].className).not.toContain('cell-err');
    expect(newest[4].textContent).toBe('26 / 29');
    expect(newest[5].textContent).toBe('−1');
    expect(newest[5].className).toContain('cell-err');
    expect(cellsOf(rows[1])[5].querySelector('.cell-empty')!.textContent).toBe('—');
    expect(rows[0].className).toContain('row-selected'); // varsayılan seçili koşu
    const a = rows[1].querySelector('a.row-link') as HTMLAnchorElement;
    expect(a.getAttribute('href')).toBe('/settings/ai?tab=eval&run=ev-old');
  });

  it('başarısız koşu seçiliyken karşılaştırma ipucu "bitince" DEMEZ', async () => {
    // v0.10.940 — failed / abandoned hiç bitmeyecek: "bitince
    // karşılaştırılabilir" operatörü gelmeyecek bir anı bekletirdi.
    const failed = run('ev-fail', { status: 'failed', error: 'sağlayıcı 500', done: 3, pass: 2, fail: 1 });
    api.aiEvalsetCatalog.mockResolvedValue(CATALOG);
    api.aiEvalsetRuns.mockResolvedValue({ runs: [failed, ...IDLE_RUNS] });
    api.aiEvalsetRun.mockResolvedValue({ run: failed, cases: [] });
    const el = render(<AiEvalPanel />, '/settings/ai?tab=eval&run=ev-fail');
    await tick();
    const pick = el.querySelector('[data-evs-cmp-pick] select') as HTMLSelectElement;
    expect(pick.disabled).toBe(true);
    expect(el.querySelector('[data-evs-cmp-pick]')!.textContent).toContain('Başarısız ya da yarım kalan koşu karşılaştırılamaz — bitmiş bir koşu seç.');
    expect(el.textContent).not.toContain('Seçili koşu bitince karşılaştırılabilir.');
  });

  it('koşu yokken: başlık kalır, Türkçe boş mesaj', async () => {
    api.aiEvalsetCatalog.mockResolvedValue(CATALOG);
    api.aiEvalsetRuns.mockResolvedValue({ runs: [] });
    const el = render(<AiEvalPanel />);
    await tick();
    const history = tables(el)[2];
    expect(history.querySelectorAll('thead th').length).toBeGreaterThanOrEqual(6);
    expect(history.querySelector('[data-dt-state="empty"]')!.textContent).toContain('Henüz koşu yok — Koş ile başlat');
    expect(api.aiEvalsetRun).not.toHaveBeenCalled();
  });
});

// v0.10.2110 (kalite döngüsü D5) — günlük koşu bölümü: düz cümle, eşik altı
// rozeti ve trend; günlük koşu yokken boş değil, açıklayan cümle.
describe('AiEvalPanel günlük koşu', () => {
  const section = (el: HTMLElement) => el.querySelector('[data-evs-daily]')!;

  it('günlük koşu yok → nasıl çalıştığını söyleyen cümle, rozet ve trend yok', async () => {
    idle();
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, rubricThreshold: 0.8 });
    const el = render(<AiEvalPanel />);
    await tick();
    const s = section(el);
    expect(s.textContent).toContain('Henüz günlük koşu yok');
    expect(s.querySelector('[data-slot=badge]')).toBeNull();
    expect(s.querySelector('svg')).toBeNull();
  });

  it('son günlük koşu eşik altında → cümle + "Eşik altı" rozeti + trend', async () => {
    idle();
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, rubricThreshold: 0.8 });
    api.aiEvalsetRuns.mockResolvedValue({ runs: [
      run('ev-d2', { daily: true, startedBy: 'system:daily', startedAt: '2026-11-14T02:15:00Z', pass: 20, fail: 9, rubricMean: 0.74 }),
      run('ev-manual', { startedAt: '2026-11-13T12:00:00Z', rubricMean: 0.5 }),
      run('ev-d1', { daily: true, startedBy: 'system:daily', startedAt: '2026-11-13T02:15:00Z', rubricMean: 0.86 }),
    ] });
    const el = render(<AiEvalPanel />);
    await tick();
    const s = section(el);
    expect(s.textContent).toContain('20 / 29 vaka geçti, rubrik ortalaması 0,74, eşik 0,80 altında.');
    expect(s.querySelector('[data-slot=badge]')?.textContent).toBe('Eşik altı');
    expect(s.querySelector('svg')).not.toBeNull();
    expect(el.textContent).toContain('son 2 bitmiş günlük koşu');
  });

  // v0.10.2533 (chat-improvement dilim 2) — döngü-önce ve doğru araç: kısa
  // başlık, değer, çizgi; koşu geçmişinde iki sütun.
  it('döngü-önce ve doğru araç: değer + çizgi, geçmişte sütun', async () => {
    idle();
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, rubricThreshold: 0.8 });
    const ps = { loopFirstPass: 5, loopFirstN: 6, toolOk: 8, toolN: 10, argsOk: 3, argsN: 5 };
    api.aiEvalsetRuns.mockResolvedValue({ runs: [
      run('ev-d2', { daily: true, startedBy: 'system:daily', startedAt: '2026-12-03T02:15:00Z', pathScore: ps }),
      run('ev-d1', { daily: true, startedBy: 'system:daily', startedAt: '2026-12-02T02:15:00Z', pathScore: { ...ps, loopFirstPass: 3 } }),
    ] });
    const el = render(<AiEvalPanel />);
    await tick();
    const lf = el.querySelector('[data-evs-daily-metric="loopFirst"]')!;
    expect(lf.textContent).toContain('Döngü-önce');
    expect(lf.textContent).toContain('%83');
    expect(lf.querySelector('svg')).not.toBeNull();
    expect(el.querySelector('[data-evs-daily-metric="tool"]')!.textContent).toContain('%80');
    expect(el.textContent).toContain('%80 · arg %60');
    const heads = Array.from(el.querySelectorAll('thead th')).map(th => th.textContent);
    expect(heads).toEqual(expect.arrayContaining([expect.stringContaining('Döngü-önce'), expect.stringContaining('Doğru araç')]));
  });

  it('ölçülmemiş koşularda döngü-önce satırı yok', async () => {
    idle();
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, rubricThreshold: 0.8 });
    api.aiEvalsetRuns.mockResolvedValue({ runs: [run('ev-d1', { daily: true, startedBy: 'system:daily', rubricMean: 0.86 })] });
    const el = render(<AiEvalPanel />);
    await tick();
    expect(el.querySelector('[data-evs-daily-path]')).toBeNull();
  });

  it('son günlük koşu eşiğin üstünde → rozet yok', async () => {
    idle();
    api.aiEvalsetCatalog.mockResolvedValue({ ...CATALOG, rubricThreshold: 0.8 });
    api.aiEvalsetRuns.mockResolvedValue({ runs: [run('ev-d1', { daily: true, startedBy: 'system:daily', rubricMean: 0.86 })] });
    const el = render(<AiEvalPanel />);
    await tick();
    const s = section(el);
    expect(s.textContent).toContain('rubrik ortalaması 0,86 (eşik 0,80).');
    expect(s.querySelector('[data-slot=badge]')).toBeNull();
  });
});
