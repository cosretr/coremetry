// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import type { ProblemEngineReport } from '@/lib/types';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const m = vi.hoisted(() => ({ mode: vi.fn(), report: vi.fn(), save: vi.fn(), confirm: vi.fn(), file: vi.fn() }));
vi.mock('@/components/coremetry/Confirm', () => ({ useConfirm: () => m.confirm }));
vi.mock('@/lib/api', async orig => {
  const real = await orig<typeof import('@/lib/api')>();
  return { ...real, api: { ...real.api, problemEngine: m.mode, problemEngineReport: m.report, saveProblemEngine: m.save, exportProblemEngine: m.file } };
});
import { ProblemEngineTab, coverageSentence, engineSummary, liveSentence } from './ProblemEngineTab';
import { switchBlockers, transitionSentences } from './ProblemEngineTransition';

const REPORT: ProblemEngineReport = {
  at: 1.79e18, mode: 'shadow', oldOpen: 7, newOpen: 2, newAnalysis: 0, both: 6, oldOnly: 1, newOnly: 1, oldUnmeasured: 0, wouldSend: 1,
  rows: [
    { id: 'a', status: 'open', priority: 'P1', title: 'Ortak veritabanı anadb hata veriyor', startedAt: 1.79e18, confidence: 'strong', affectedN: 5, oldN: 6, verdict: 'both' },
    { id: 'b', status: 'open', priority: 'P2', title: 'kart servisinde yavaşlama', startedAt: 1.79e18, affectedN: 1, oldN: 0, verdict: 'new_only' },
  ],
  oldRows: [{ id: 'x', ruleId: 'builtin-x', service: 'fatura', startedAt: 1.79e18, verdict: 'old_only' }],
  rowsDropped: 0, oldRowsDropped: 0,
  read: { durationMs: 20, mlTruncated: false, resolvedTruncated: false, topologyTruncated: false, failedTicks: 0 },
};

let root: Root | undefined;
let host: HTMLElement | undefined;
afterEach(() => { act(() => root?.unmount()); host?.remove(); vi.clearAllMocks(); });

async function mount() {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><MemoryRouter><ProblemEngineTab /></MemoryRouter></QueryClientProvider>);
  });
  await vi.waitFor(() => { expect(m.report).toHaveBeenCalled(); });
  await act(async () => { await Promise.resolve(); });
  return host;
}

describe('ProblemEngineTab', () => {
  it('özet: kaç kayıt kaç Problemde toplandı', () => {
    expect(engineSummary(REPORT)).toBe('Problemler listesinde 7 açık kayıt var. Yeni motor bunların 6 tanesini 1 Problemde topluyor. Listede olmayan 1 Problem daha görüyor.');
    expect(engineSummary({ ...REPORT, oldOpen: 0, newOpen: 0 })).toBe('Açık sorun yok.');
  });

  it('iki listeyi gösterir; kutu kapatınca kip off yazılır', async () => {
    m.mode.mockResolvedValue({ mode: 'shadow' });
    m.report.mockResolvedValue(REPORT);
    m.save.mockResolvedValue({ mode: 'off' });
    const el = await mount();
    await vi.waitFor(() => { expect(el.textContent).toContain('Ortak veritabanı anadb hata veriyor'); });
    expect(el.textContent).toContain('Yeni motor sorun saymadı');
    const box = el.querySelector('[role="checkbox"]') as HTMLElement;
    await vi.waitFor(() => { expect(box.getAttribute('aria-checked')).toBe('true'); });
    await act(async () => { box.click(); });
    await vi.waitFor(() => { expect(m.save.mock.calls[0]?.[0]).toEqual({ mode: 'off' }); });
    await vi.waitFor(() => { expect(box.getAttribute('aria-checked')).toBe('false'); });
  });

  it('dışa aktarma: dönem seçilir, hata ekranda söylenir', async () => {
    m.mode.mockResolvedValue({ mode: 'on' });
    m.report.mockResolvedValue(REPORT);
    m.file.mockRejectedValue(new Error('HTTP 409: bir dışa aktarma sürüyor'));
    const el = await mount();
    const btn = [...el.querySelectorAll('button')].find(b => b.textContent === 'Export')!;
    await act(async () => { btn.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    const items = [...document.querySelectorAll('[role="menuitem"]')];
    expect(items.map(i => i.textContent)).toEqual(['Last day', 'Last 7 days', 'Last 14 days', 'Last 30 days']);
    await act(async () => { (items[2] as HTMLElement).click(); });
    await vi.waitFor(() => { expect(m.file.mock.calls[0]?.[0]).toBe(14); });
    await vi.waitFor(() => { expect(el.querySelector('[role="alert"]')?.textContent).toContain('bir dışa aktarma sürüyor'); });
  });

  const COVERAGE: NonNullable<ProblemEngineReport['coverage']> = {
    services: 40, measured: 37, learning: 5, queries: 7, pending: 1, routes: 120, routesMeasured: 96, routesLearning: 12, routesDropped: 24,
    routesNarrow: 3, routesUnasked: 0, routeScanAgeSec: 200, unmeasured: ['endpoint (grpc_legacy): rota etiketi yok'],
  };
  const boxes = (el: HTMLElement) => [...el.querySelectorAll<HTMLElement>('[role="checkbox"]')];

  it('kapsama cümlesi: ölçülemeyen yalnız varsa söylenir', () => {
    expect(coverageSentence(COVERAGE)).toBe('40 servisin 37 tanesi ölçülüyor, 5 tanesi öğreniyor. 3 servis şu an ölçülemiyor.');
    expect(coverageSentence({ ...COVERAGE, measured: 40 })).toBe('40 servisin 40 tanesi ölçülüyor, 5 tanesi öğreniyor.');
    expect(coverageSentence({ ...COVERAGE, services: 0, measured: 0, learning: 0 })).toBe('Henüz ölçülen servis yok.');
  });

  const DAY = 86_400e9;
  const TRANSITION: NonNullable<ProblemEngineReport['transition']> = {
    ownSince: 1.79e18 - 2 * DAY, lastAt: 1.79e18,
    missed: [
      { id: 'm1', ruleId: 'anomaly-auto:svc:sepet', service: 'sepet', reason: 'critical + 4.0x threshold', why: 'dakikada 3 istek var, karar için en az 10 gerekir', startedAt: 1.79e18, p1At: 1.79e18, closed: true },
      { id: 'm2', ruleId: 'monitor:site', service: 'site', startedAt: 1.79e18, p1At: 1.79e18, pending: true },
    ],
    days: [{ day: '2026-01-01', old: 14, oldP1: 3, new: 5, minutes: 1440, newBy: { 'service:error_rate': 1, 'workload:workload_down': 4 } }, { day: '2026-01-02', old: 6, oldP1: 0, new: 2, minutes: 900 }],
    clusters: { services: 3, extra: 3, series: 240 },
  };

  it('geçiş cümleleri: süre, kaçırılan P1, günlük sayı', () => {
    expect(transitionSentences(TRANSITION)).toEqual([
      'Yeni motor sorunları 2 gündür kesintisiz kendisi buluyor. Karar için en az 3 gün gerekir.',
      'Bugünkü motorun P1 saydığı 1 kaydı yeni motor hiç açmadı. Aşağıdan tek tek bak.',
      'Son günlerde bugünkü motor 20, yeni motor 7 Problem açtı.',
    ]);
    const ready = { ...TRANSITION, ownSince: 1.79e18 - 8 * DAY, missed: [] };
    expect(transitionSentences(ready).slice(0, 2)).toEqual([
      'Yeni motor sorunları 8 gündür kesintisiz kendisi buluyor.',
      'Bugünkü motorun P1 saydığı 3 kaydın hepsini yeni motor da açtı.',
    ]);
    expect(transitionSentences({ ...ready, days: [] })[1]).toBe('Bu sürede bugünkü motor hiç P1 açmadı.');
  });

  it('geçiş bölümü: kaçırılan P1 listelenir, süresi dolmayan listelenmez', async () => {
    m.mode.mockResolvedValue({ mode: 'shadow' });
    m.report.mockResolvedValue({ ...REPORT, detect: 'own', coverage: COVERAGE, transition: TRANSITION });
    const el = await mount();
    await vi.waitFor(() => { expect(el.textContent).toMatch(/Geçiş kararı|Switch decision/); });
    expect(el.textContent).toContain('anomaly-auto:svc:sepet');
    expect(el.textContent).toContain('dakikada 3 istek var');
    expect(el.textContent).toContain('iş yükü: hazır pod yok 4, servis: hata oranı 1');
    expect(el.textContent).not.toContain('monitor:site');
    // v1.0.52: servis adı, yönlendiricide olmayan /problem adresine gidiyordu.
    const hrefs = [...el.querySelectorAll('a')].map(a => a.getAttribute('href'));
    expect(hrefs).toContain('/service?name=sepet');
    expect(hrefs).toContain('/inbox?problem=m1');
    expect(el.textContent).toContain("3 servis birden çok cluster'da çalışıyor");
  });

  it('kendisi bulsun anahtarı detect yazar', async () => {
    m.mode.mockResolvedValue({ mode: 'shadow', detect: 'legacy' });
    m.report.mockResolvedValue({ ...REPORT, detect: 'legacy' });
    m.save.mockResolvedValue({ mode: 'shadow', detect: 'own' });
    const el = await mount();
    await vi.waitFor(() => { expect(boxes(el)[1]?.hasAttribute('disabled')).toBe(false); });
    expect(el.textContent).toContain('Sorunları kendisi bulsun');
    expect(el.textContent).toContain("VictoriaMetrics'e dakikada en çok 8 sorgu ekler.");
    expect(el.textContent).not.toContain('tanesi ölçülüyor');
    await act(async () => { boxes(el)[1]!.click(); });
    await vi.waitFor(() => { expect(m.save.mock.calls[0]?.[0]).toEqual({ mode: 'shadow', detect: 'own' }); });
    await vi.waitFor(() => { expect(boxes(el)[1]!.getAttribute('aria-checked')).toBe('true'); });
  });

  it('seçim kaydedilmemişse motor kendisi bulur', async () => {
    m.mode.mockResolvedValue({ mode: 'shadow' });
    m.report.mockResolvedValue(REPORT);
    const el = await mount();
    await vi.waitFor(() => { expect(boxes(el)[1]?.getAttribute('aria-checked')).toBe('true'); });
  });

  it('motor kapanınca seçim korunur ve devre dışı kalır', async () => {
    m.mode.mockResolvedValue({ mode: 'shadow', detect: 'own' });
    m.report.mockResolvedValue({ ...REPORT, detect: 'own', coverage: COVERAGE });
    m.save.mockResolvedValue({ mode: 'off', detect: 'own' });
    const el = await mount();
    await vi.waitFor(() => { expect(el.textContent).toContain(coverageSentence(COVERAGE)); });
    // Ayrıntı kapalı gelir, istenince açılır.
    expect(el.textContent).not.toContain('rota etiketi yok');
    const more = [...el.querySelectorAll('button')].find(b => b.textContent?.includes('Ölçüm ayrıntısı'))!;
    await act(async () => { more.click(); });
    expect(el.textContent).toContain('rota etiketi yok');
    await act(async () => { boxes(el)[0]!.click(); });
    // detect gönderilmez: sunucu kayıtlı değeri korur ve geri döner.
    await vi.waitFor(() => { expect(m.save.mock.calls[0]?.[0]).toEqual({ mode: 'off' }); });
    await vi.waitFor(() => { expect(boxes(el)[1]!.hasAttribute('disabled')).toBe(true); });
    expect(boxes(el)[1]!.getAttribute('aria-checked')).toBe('true');
    expect(el.textContent).not.toContain('tanesi ölçülüyor');
  });

  it('devreye alma: eksik şart uyarısı; onaysız yazılmaz', async () => {
    expect(switchBlockers(undefined)).toHaveLength(1);
    expect(switchBlockers(TRANSITION)).toEqual([
      'Yeni motor kesintisiz 2 gün koştu, en az 3 gün gerekir.',
      'Bugünkü motorun P1 saydığı 1 kaydı yeni motor hiç açmadı. Bunlara tek tek bakılmalı.',
    ]);
    expect(switchBlockers({ ...TRANSITION, ownSince: 1.79e18 - 8 * DAY, missed: [] })).toEqual([]);

    m.mode.mockResolvedValue({ mode: 'shadow' });
    m.report.mockResolvedValue({ ...REPORT, detect: 'own', transition: TRANSITION });
    m.save.mockResolvedValue({ mode: 'on' });
    m.confirm.mockResolvedValueOnce(false).mockResolvedValue(true);
    const el = await mount();
    await vi.waitFor(() => { expect(boxes(el)[2]?.hasAttribute('disabled')).toBe(false); });
    await act(async () => { boxes(el)[2]!.click(); });
    expect(m.confirm.mock.calls[0]?.[0]).toMatchObject({ title: 'Yeni motor devreye alınsın mı?', danger: true });
    expect(m.save).not.toHaveBeenCalled();
    await act(async () => { boxes(el)[2]!.click(); });
    await vi.waitFor(() => { expect(m.save.mock.calls[0]?.[0]).toEqual({ mode: 'on' }); });
    await vi.waitFor(() => { expect(boxes(el)[2]!.getAttribute('aria-checked')).toBe('true'); });
    // Devredeyken öteki anahtarlar kilitli; geri dönüş gölgeye ve onayla.
    expect(boxes(el)[0]!.hasAttribute('disabled')).toBe(true);
    expect(boxes(el)[1]!.hasAttribute('disabled')).toBe(true);
    m.save.mockResolvedValue({ mode: 'shadow' });
    await act(async () => { boxes(el)[2]!.click(); });
    expect(m.confirm.mock.calls[2]?.[0]).toMatchObject({ confirmLabel: 'Geri dön' });
    await vi.waitFor(() => { expect(m.save.mock.calls[1]?.[0]).toEqual({ mode: 'shadow' }); });
  });

  it('bildirim anahtarı: kapalı başlar, sayıyla sorar, onaysız açılmaz', async () => {
    m.mode.mockResolvedValue({ mode: 'on' });
    const days = TRANSITION.days.map(d => ({ ...d, would: 4, wouldP1: 1 }));
    m.report.mockResolvedValue({ ...REPORT, mode: 'on', detect: 'own', transition: { ...TRANSITION, days } });
    m.save.mockResolvedValue({ mode: 'on', notify: true });
    m.confirm.mockResolvedValueOnce(false).mockResolvedValue(true);
    const el = await mount();
    await vi.waitFor(() => { expect(boxes(el)[3]?.getAttribute('aria-checked')).toBe('false'); });
    await vi.waitFor(() => { expect(el.textContent).toMatch(/son 2 günde 8 mesaj|8 messages would have been sent in the last 2 days/); });
    await act(async () => { boxes(el)[3]!.click(); });
    expect(m.confirm).toHaveBeenCalledTimes(1);
    expect(m.save).not.toHaveBeenCalled();
    await act(async () => { boxes(el)[3]!.click(); });
    await vi.waitFor(() => { expect(m.save.mock.calls[0]?.[0]).toEqual({ mode: 'on', notify: true }); });
    await vi.waitFor(() => { expect(boxes(el)[3]!.getAttribute('aria-checked')).toBe('true'); });
  });

  it('devredeyken yalnız sorun varsa söylenir', () => {
    const live = { since: 1.79e18, rows: 4, rowFailures: 0, waiting: 0, dropped: 0 };
    expect(liveSentence(live)).toMatch(/^Yeni motor .+ tarihinden beri devrede, 4 açık Problemi var\.$/);
    expect(liveSentence({ ...live, rowFailures: 2, waiting: 1, dropped: 3 })).toMatch(/2 Problem yazılamadı.+1 bildirim sırada.+3 açık kaydını/);
  });

  it('rapor yokken boş hâl', async () => {
    m.mode.mockResolvedValue({ mode: 'off' });
    m.report.mockResolvedValue(null);
    const el = await mount();
    await vi.waitFor(() => { expect(el.textContent).toContain('Karşılaştırma kapalı.'); });
  });
});
