// @vitest-environment jsdom
//
// AlertProblemDetail.layout — v0.10.1032.
//
// Operatör: "Anomali ve alert rule'lara girdiğimde drawer çıkıyor. Exception
// gibi detay gözükmüyor." + "Anlaşılır olsun. Çok detay verince daha
// anlaşılır olmuyor — alert ve anomaliler de."
//
// NE ÇİVİLİYOR:
//   • şeridin altındaki ilk şey tek cümlelik özet + "ne zaman" satırı, hemen
//     altında Triyaj (Assign… + öğretme — çekmece atlanınca kaybolmasınlar);
//   • kök neden / metrik / blast radius / correlated signals GÖRÜNÜR;
//   • zaman çizelgesi, Bildirim, Runbook, Description KAPALI gelir ve kapalıyken
//     MOUNT EDİLMEZ — bildirim geçmişi ve runbook koşuları sayfa açılışında
//     çekilmez, bölüm açılınca çekilir; hiçbir bölüm silinmedi;
//   • Assign… çekmeceyle aynı (prompt, boş = atamayı kaldır); viewer salt okunur.
//
// v0.10.2126 (Problems sadeleştirme S6; operatör kararı 2026-11-13) — DEĞİŞEN
// iddialar: tek cümlelik özet bloğu (.pd-summary) yerine "P1 · düz cümle"
// başlığı (.pd-title) + tek satır üst veri (.pd-meta: Servis · Ekip · Tür · Ne
// zamandır · İlgilenen); "ne zaman" metni bayt bayt Ne zamandır öğesinde.
// Üst şeritteki Acknowledge kalktı → "Ben ilgileniyorum" (onayla + kendine
// ata); Assign… → "Başkasına ata…" (aynı prompt davranışı). Atanan kişi
// triyaj satırında değil üst veride.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

// v0.10.2284 — metinler arayüz dilinde; bu test bugünkü Türkçe metni pinler.
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { Problem } from '@/lib/types';

const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return { ann: [] as unknown[][], annItems: [] as unknown[], annExtra: {} as Record<string, unknown>, annFail: false, role: 'editor', notifyMounts: 0, runbookMounts: 0, assigned: [] as unknown[][], acked: [] as unknown[][] };
});
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    serviceOperations: async () => [],
    problemVerdicts: async () => ({ verdicts: [] }),
    servicesMetadata: async () => ({}),
    annotations: (...a: unknown[]) => { m.ann.push(a); return m.annFail ? Promise.reject(new Error('x')) : Promise.resolve({ items: m.annItems, truncated: false, ...m.annExtra }); },
    setProblemAssignee: async (...a: unknown[]) => { m.assigned.push(a); return {}; },
    acknowledgeProblems: async (...a: unknown[]) => { m.acked.push(a); return {}; },
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', email: 'op@x', role: m.role }, loading: false }),
}));
vi.mock('./ProblemInsightStrip', () => ({ ProblemInsightStrip: () => null }));
vi.mock('@/components/RootCausePanel', () => ({ RootCausePanel: () => <div data-rcpanel /> }));
vi.mock('./ExternalEvidencePanel', () => ({ ExternalEvidencePanel: () => null }));
vi.mock('@/components/AffectedEntitiesList', () => ({ AffectedEntitiesList: () => null }));
vi.mock('./ProblemLogEvidence', () => ({ ProblemLogEvidence: () => <div data-logev /> }));
vi.mock('./ProblemNotifyPanel', () => ({
  ProblemNotifyPanel: () => { m.notifyMounts++; return <div data-notify />; },
}));
vi.mock('@/components/ProblemRunbookPanel', () => ({
  ProblemRunbookPanel: () => { m.runbookMounts++; return <div data-runbooks />; },
}));
vi.mock('@/components/ai/AIExplainButton', () => ({ AIExplainButton: () => null }));
vi.mock('@/components/ShareButton', () => ({ ShareButton: () => null }));
// v0.10.2513 — yan sinyal satırı tembel bir grafik parçası (kendi testleri: ProblemRedRow.test,
// ProblemDetail.redRow.test); yerleşim testi onu çizmez — jsdom'da uPlot / ResizeObserver yok.
vi.mock('./ProblemRedRow', () => ({ default: () => <div data-redrow /> }));
vi.mock('./AlertMetricChartSection', () => ({
  AlertMetricChartSection: ({ problem }: { problem: Problem }) => <div data-alert-chart={problem.metric} />,
}));

import { AlertProblemDetail } from './ProblemDetail';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const prob = (over: Partial<Problem> = {}): Problem => ({
  id: 'p1', ruleId: 'builtin:error_rate', ruleName: 'High error rate', severity: 'critical',
  service: 'checkout', metric: 'error_rate', value: 12.4, threshold: 5, status: 'open',
  description: 'Error rate above 5% for 5m', startedAt: Date.now() * 1e6 - 15 * 60e9,
  assignee: 'payments-team', ...over,
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let qc: QueryClient;
const onBack = vi.fn();
const onChanged = vi.fn();
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(p: Problem = prob()): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/inbox?problem=p1']}>
          <AlertProblemDetail problem={p} isAdmin={m.role !== 'viewer'} onBack={onBack} onChanged={onChanged} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await settle();
  return host;
}

// v0.10.2127 (S7) — kök neden, blast radius, ilişkili sinyaller, zaman
// çizelgesi, bildirim, runbook, açıklama, log kanıtı KAPALI "Teknik kanıt"ta;
// bu bölümleri okuyan iddialar önce onu açar (iddiaların kendisi aynı).
async function mountTech(p: Problem = prob()): Promise<HTMLElement> {
  const el = await mount(p);
  const t = sects(el).find(x => (x.querySelector(':scope > .h')?.textContent ?? '').replace(/^[▸▾]\s*/, '').startsWith('Teknik kanıt'))!;
  act(() => { t.querySelector<HTMLButtonElement>(':scope > .h button[aria-expanded]')!.click(); });
  await settle();
  return el;
}
const sects = (el: HTMLElement) => [...el.querySelectorAll<HTMLElement>('.pb-sect')];
const sect = (el: HTMLElement, title: string) =>
  sects(el).find(s => (s.querySelector(':scope > .h')?.textContent ?? '').replace(/^[▸▾]\s*/, '').startsWith(title));
const toggleOf = (s: HTMLElement) => s.querySelector<HTMLButtonElement>(':scope > .h button[aria-expanded]');
const button = (el: HTMLElement, text: string) =>
  [...el.querySelectorAll<HTMLButtonElement>('button')].find(b => b.textContent?.includes(text));

beforeEach(() => {
  m.ann = []; m.annItems = []; m.annExtra = {}; m.annFail = false;
  m.role = 'editor'; m.notifyMounts = 0; m.runbookMounts = 0; m.assigned = []; m.acked = [];
  onBack.mockReset(); onChanged.mockReset();
});
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  host = null; root = null;
  vi.restoreAllMocks();
});

describe('AlertProblemDetail — özet önce, ikincil bölümler kapalı (v0.10.1032)', () => {
  it('başlık + üst veri şeridin hemen altında; TEK satırlık triyaj onun altında, iki kolonun ÜSTÜNDE', async () => {
    const el = await mount();
    const title = el.querySelector('.pd-title')!;
    expect(title.querySelector('.pd-title__text')?.textContent)
      .toBe('High error rate — checkout: error_rate değeri 12.40, eşik 5.00.');
    const meta = el.querySelector('.pd-meta')!;
    expect(meta.querySelector('.pd-meta__when')?.textContent).toMatch(/başladı · 15 dk · sürüyor$/);
    const bar = el.querySelector('.rb-bar')!;
    expect(bar.nextElementSibling).toBe(title);
    expect(title.nextElementSibling).toBe(meta);
    const triage = el.querySelector<HTMLElement>('.pd-triage')!;
    expect(meta.nextElementSibling).toBe(triage);
    expect(el.querySelector('.pd-cols')!.contains(triage)).toBe(false);
    // Kutulu bir "Triyaj" bölümü ve uzun paragraf YOK (inceleme: "çok büyük").
    expect(sect(el, 'Triyaj')).toBeUndefined();
    expect(triage.textContent).not.toContain('Karar bu satırın imzasına yazılır');
    expect(triage.textContent).toContain('Aynısı yeniden gelirse aynı sınıfa düşer; geri alınabilir.');
    // "Started … · ongoing" şeritten kalktı (aynı bilgi iki kez basılmaz).
    expect(bar.textContent).not.toContain('Started');
  });

  it('çözülmüş problemde ne zaman satırı BİTİŞİ söyler', async () => {
    const started = Date.UTC(2026, 9, 2, 6, 0) * 1e6;
    const el = await mount(prob({ status: 'resolved', startedAt: started, resolvedAt: started + 90 * 60e9 }));
    expect(el.querySelector('.pd-meta__when')?.textContent).toMatch(/başladı · 1,5 sa · \d{2}:\d{2} bitti$/);
  });

  it('kural adı ekranın üstünde İKİ KEZ basılmaz (özet zaten onunla başlıyor)', async () => {
    const el = await mountTech();
    expect(sect(el, 'Kök neden analizi')!.textContent).not.toContain('High error rate');
    const anomaly = await (async () => { act(() => { root!.unmount(); }); host?.remove(); return mountTech(prob({ ruleId: 'anomaly:error_rate' })); })();
    expect(sect(anomaly, 'Kök neden analizi')!.textContent).toContain('SİNYAL');
    expect(anomaly.querySelector('.pd-title__text')?.textContent).toContain('olağan değer 5.00');
  });

  it('görüntü kimliği (P-xxxxx) şeritte, tıkla-kopyala', async () => {
    const el = await mount(prob({ displayId: 'P-4F2A1' }));
    const chip = [...el.querySelectorAll<HTMLElement>('.rb-bar .badge')].find(b => b.textContent === 'P-4F2A1');
    expect(chip).toBeTruthy();
    expect(chip!.getAttribute('title')).toContain('kopyalamak için tıkla');
  });

  it('Teknik kanıt açılınca kök neden, blast radius, correlated signals görünür; Metric kapalı ama yerinde', async () => {
    const el = await mountTech();
    for (const t of ['Kök neden analizi', 'Etki alanı', 'İlişkili sinyaller']) {
      const s = sect(el, t);
      expect(s, t).toBeTruthy();
      expect(toggleOf(s!), `${t} kapanır olmamalı`).toBeNull();
      expect(s!.querySelector(':scope > .b'), `${t} gövdesi görünür`).not.toBeNull();
    }
    expect(el.querySelector('[data-rcpanel]')).not.toBeNull();
    const metric = sect(el, 'Metrik')!;
    expect(toggleOf(metric)?.getAttribute('aria-expanded')).toBe('false');
    act(() => { toggleOf(metric)!.click(); });
    expect(sect(el, 'Metrik')!.textContent).toContain('12.40');
  });

  it('zaman çizelgesi / Bildirim / Runbook / Description kapalı gelir ve kapalıyken mount edilmez', async () => {
    const el = await mountTech();
    for (const t of ['Problem zaman çizelgesi', 'Bildirim', 'Runbook', 'Açıklama']) {
      const s = sect(el, t);
      expect(s, `${t} silinmemeli`).toBeTruthy();
      expect(toggleOf(s!)?.getAttribute('aria-expanded'), t).toBe('false');
      expect(s!.querySelector(':scope > .b'), `${t} kapalıyken gövde yok`).toBeNull();
    }
    expect(m.notifyMounts, 'bildirim geçmişi sayfa açılışında çekilmemeli').toBe(0);
    expect(m.runbookMounts, 'runbook koşuları sayfa açılışında çekilmemeli').toBe(0);

    act(() => { toggleOf(sect(el, 'Bildirim')!)!.click(); });
    expect(m.notifyMounts).toBeGreaterThan(0);
    expect(el.querySelector('[data-notify]')).not.toBeNull();
    act(() => { toggleOf(sect(el, 'Runbook')!)!.click(); });
    expect(el.querySelector('[data-runbooks]')).not.toBeNull();
    act(() => { toggleOf(sect(el, 'Açıklama')!)!.click(); });
    expect(sect(el, 'Açıklama')!.textContent).toContain('Error rate above 5% for 5m');
  });

  it('Log kanıtı bölümü kendi kapalı açıcısıyla yerinde (ikinci kapak yok)', async () => {
    const el = await mountTech();
    const s = sect(el, 'Log kanıtı')!;
    expect(toggleOf(s)).toBeNull();
    expect(s.querySelector('[data-logev]')).not.toBeNull();
  });
});

// v0.10.1054 — anomaliden terfi eden Problem. Operatör: "Anomaliden terfi eden
// problem de 'yinelenen' kuralına uysun; bugün deploy'a hâlâ eski kurala göre
// bağlanıyor." Kural tutunca sunucu recentDeploy göndermez (deploy kutusu yok)
// ve bölüm alanlarını gönderir: "ne zaman" satırında anomaliyle aynı tek ek,
// YENİ BÖLÜM YOK. Kural satırında alan gelse bile hiçbir şey değişmez.
describe('AlertProblemDetail — terfi Problem\'i yinelenen (v0.10.1054)', () => {
  it('gece işi 3. gece: deploy kutusu yok, ne zaman satırında "yinelenen · bu 3. kez · ilk kez …"', async () => {
    const started = Date.UTC(2026, 9, 2, 2, 0) * 1e6;
    const el = await mountTech(prob({
      ruleId: 'anomaly-auto:0123456789abcdef', ruleName: 'Anomaly · nightly-job', metric: 'anomaly_ratio',
      startedAt: started, status: 'resolved', resolvedAt: started + 20 * 60e9,
      episodeCount: 3, firstStartedAt: started - 2 * 86_400e9,
    }));
    const when = el.querySelector('.pd-meta__when')?.textContent ?? '';
    expect(when).toMatch(/başladı · 20 dk · \d{2}:\d{2} bitti · yinelenen · bu 3\. kez · ilk kez \d{2}\.\d{2}\.\d{4} \d{2}:\d{2}$/);
    expect(sect(el, 'Kök neden analizi')!.textContent).not.toContain('Deploy correlation');
    // Yeni bölüm yok: başlıklar bugünkülerle aynı küme.
    expect(sects(el).some(s => /yinelen/i.test(s.querySelector(':scope > .h')?.textContent ?? ''))).toBe(false);
  });
  // İnceleme senaryosu (gece işi 7 gece, deploy, 8. bölüm).
  const PRIOR = { version: 'v2.0.0', timeUnixNs: 1, ageSeconds: 600 };
  const ep8 = (over: Partial<Problem> = {}) => prob({
    ruleId: 'anomaly-auto:0123456789abcdef', ruleName: 'Anomaly · nightly-job', metric: 'anomaly_ratio',
    episodeCount: 8, firstStartedAt: Date.now() * 1e6 - 7 * 86_400e9, ...over,
  });
  const timelineLis = async (el: HTMLElement) => {
    const s = sect(el, 'Problem zaman çizelgesi')!;
    act(() => { toggleOf(s)!.click(); });
    await settle();
    return [...sect(el, 'Problem zaman çizelgesi')!.querySelectorAll('li')].filter(li => li.textContent?.startsWith('Deploy'));
  };
  it('(b) warning, ölçüm yok: deploy kutusu yok; ne zaman ekinde ve zaman çizelgesinde NÖTR deploy', async () => {
    const el = await mountTech(ep8({ severity: 'warning', priorDeploy: PRIOR }));
    expect(el.querySelector('.pd-meta__when')?.textContent)
      .toMatch(/sürüyor · yinelenen · bu 8\. kez · ilk kez \S+ \S+ · deploy v2\.0\.0 10 dk önce \(öncesinde de görülüyordu\)$/);
    expect(sect(el, 'Kök neden analizi')!.textContent).not.toContain('Deploy correlation');
    const lis = await timelineLis(el);
    expect(lis).toHaveLength(1);
    expect(lis[0].className).toBe(''); // warn DEĞİL — nötr nokta
    expect(lis[0].hasAttribute('data-prior-deploy')).toBe(true);
    expect(lis[0].textContent).toContain('v2.0.0');
  });
  it('(a) critical, ölçülen gerileme: sunucu deploy\'u yeniden olası neden yapar → deploy kutusu + warn satırı, nötr satır yok', async () => {
    const el = await mountTech(ep8({ recentDeploy: { version: 'v2.0.0', timeUnixNs: 1, ageSeconds: 600 } }));
    expect(sect(el, 'Kök neden analizi')!.textContent).toContain('Deploy correlation');
    expect(el.querySelector('.pd-meta__when')?.textContent).not.toContain('deploy v2.0.0');
    const lis = await timelineLis(el);
    expect(lis).toHaveLength(1);
    expect(lis[0].className).toBe('warn');
    expect(lis[0].hasAttribute('data-prior-deploy')).toBe(false);
  });

  it('vaka A (2. bölüm, deploy KORUNUR): deploy kutusu VE ek birlikte', async () => {
    const el = await mountTech(prob({
      ruleId: 'anomaly-auto:0123456789abcdef', episodeCount: 2, firstStartedAt: Date.now() * 1e6 - 75 * 60e9,
      recentDeploy: { version: 'v2.0.0', timeUnixNs: Date.now() * 1e6 - 25 * 60e9, ageSeconds: 600 },
    }));
    expect(el.querySelector('.pd-meta__when')?.textContent).toMatch(/sürüyor · yinelenen · bu 2\. kez · ilk kez /);
    expect(sect(el, 'Kök neden analizi')!.textContent).toContain('Deploy correlation');
  });
  it('alarm kuralı: alan gelse bile ne zaman satırı bugünkü gibi, deploy kutusu yerinde', async () => {
    const el = await mountTech(prob({
      episodeCount: 3, firstStartedAt: 1,
      recentDeploy: { version: 'v2.0.0', timeUnixNs: Date.now() * 1e6 - 25 * 60e9, ageSeconds: 600 },
    }));
    const when = el.querySelector('.pd-meta__when')?.textContent ?? '';
    expect(when).toMatch(/başladı · 15 dk · sürüyor$/);
    expect(when).not.toContain('yinelenen');
    expect(sect(el, 'Kök neden analizi')!.textContent).toContain('Deploy correlation');
  });
});

describe('AlertProblemDetail — Triyaj (tek satır)', () => {
  const row = (el: HTMLElement) => el.querySelector<HTMLElement>('.pd-triage')!;
  const metaOf = (el: HTMLElement, k: string) => el.querySelector<HTMLElement>(`.pd-meta [data-meta="${k}"] dd`);
  it('atanan üst veride görünür; "Başkasına ata…" prompt\'u ile atar (boş = kaldır), kuyruğu tazeler', async () => {
    const el = await mount();
    expect(metaOf(el, 'İlgilenen')?.textContent).toBe('payments-team');
    const prompt = vi.spyOn(window, 'prompt').mockReturnValue('  ops@corp.example  ');
    await act(async () => { button(row(el), 'Başkasına ata…')!.click(); });
    await settle();
    expect(prompt).toHaveBeenCalled();
    expect(m.assigned).toEqual([['p1', 'ops@corp.example']]);
    expect(onChanged).toHaveBeenCalled();
    prompt.mockReturnValue('');
    await act(async () => { button(row(el), 'Başkasına ata…')!.click(); });
    await settle();
    expect(m.assigned[1]).toEqual(['p1', '']);
  });
  it('iptal (null) hiçbir şey yazmaz', async () => {
    const el = await mount();
    vi.spyOn(window, 'prompt').mockReturnValue(null);
    await act(async () => { button(row(el), 'Başkasına ata…')!.click(); });
    expect(m.assigned).toEqual([]);
  });
  it('öğretme düğmeleri aynı satırda', async () => {
    const el = await mount();
    expect(row(el).textContent).toContain('Gerçek problem mi?');
    expect(button(row(el), 'Gerçek problem')).toBeTruthy();
    expect(button(row(el), 'Problem değil')).toBeTruthy();
  });
  it('"Ben ilgileniyorum" = onayla + kendine ata; kuyruğu tazeler; ayrı Acknowledge yok', async () => {
    const el = await mount();
    expect(button(el, 'Acknowledge')).toBeUndefined();
    const inv = vi.spyOn(qc, 'invalidateQueries');
    await act(async () => { button(row(el), 'Ben ilgileniyorum')!.click(); });
    await settle();
    expect(m.acked).toEqual([[['p1']]]);
    expect(m.assigned).toEqual([['p1', 'op@x']]);
    expect(onChanged).toHaveBeenCalled();
    expect(inv.mock.calls.some(c => JSON.stringify(c[0]?.queryKey) === JSON.stringify(['inbox']))).toBe(true);
  });
  it('onaylanmış ve zaten bende: düğme yok, "Sende"; çözülmüşte düğme yok', async () => {
    const mine = await mount(prob({ status: 'acknowledged', assignee: 'op@x' }));
    expect(button(row(mine), 'Ben ilgileniyorum')).toBeUndefined();
    expect(row(mine).textContent).toContain('Sende');
    act(() => { root!.unmount(); }); host?.remove();
    const done = await mount(prob({ status: 'resolved', resolvedAt: Date.now() * 1e6 }));
    expect(button(row(done), 'Ben ilgileniyorum')).toBeUndefined();
  });
  it('açık ve zaten bende: yalnız onaylar, atamayı yeniden yazmaz', async () => {
    const el = await mount(prob({ assignee: 'op@x' }));
    await act(async () => { button(row(el), 'Ben ilgileniyorum')!.click(); });
    await settle();
    expect(m.acked).toEqual([[['p1']]]);
    expect(m.assigned).toEqual([]);
  });
  it('viewer: atananı ve kararı görür, düğme görmez', async () => {
    m.role = 'viewer';
    const el = await mount();
    expect(metaOf(el, 'İlgilenen')?.textContent).toBe('payments-team');
    expect(row(el).textContent).toContain('işaretlenmedi');
    expect(button(row(el), 'Başkasına ata…')).toBeUndefined();
    expect(button(row(el), 'Ben ilgileniyorum')).toBeUndefined();
    expect(button(row(el), 'Problem değil')).toBeUndefined();
    expect(button(el, 'Acknowledge')).toBeUndefined();
  });
});

describe('AlertProblemDetail — başlık ve üst veri (v0.10.2126, S6)', () => {
  const metaOf = (el: HTMLElement, k: string) => el.querySelector<HTMLElement>(`.pd-meta [data-meta="${k}"] dd`);
  it('öncelik başlıkta, şeritte değil', async () => {
    const el = await mount(prob({ priority: 'P1' }));
    expect(el.querySelector('.pd-title .badge')?.textContent).toBe('P1');
    expect([...el.querySelectorAll('.rb-bar .badge')].some(b => b.textContent === 'P1')).toBe(false);
  });
  it('Servis · Ekip · SRE · Tür · Ne zamandır · İlgilenen; ekip Problems süzgecine gider', async () => {
    const el = await mount(prob({ ownerTeam: 'payments', sreTeam: 'sre-core' }));
    const keysShown = [...el.querySelectorAll('.pd-meta dt')].map(d => d.textContent);
    expect(keysShown).toEqual(['Servis', 'Ekip', 'SRE', 'Tür', 'Ne zamandır', 'İlgilenen']);
    expect(metaOf(el, 'Servis')?.textContent).toBe('checkout');
    expect(metaOf(el, 'Ekip')?.querySelector('a')?.getAttribute('href')).toBe('/inbox?team=payments');
    expect(metaOf(el, 'Tür')?.textContent).toBe('Alarm');
  });
  it('ekip yoksa öğe yok; anomali türü; atanmamışsa "kimse"', async () => {
    const el = await mount(prob({ ruleId: 'anomaly:checkout:p99_ms', assignee: undefined }));
    expect(metaOf(el, 'Ekip')).toBeNull();
    expect(metaOf(el, 'Tür')?.textContent).toBe('Anomali');
    expect(metaOf(el, 'İlgilenen')?.textContent).toBe('kimse');
  });
});

// v0.10.1055 (operatör: "Okdir") — anomaliden terfi etmiş Problem'de ANOMALY
// rozeti yoktu ("anomaly-auto:" `startsWith('anomaly:')`i ıskalıyordu). Rozet
// gelir; Description bölümü KALIR (terfi açıklaması — tür / desen / tepe oranı /
// sayı — sayfadaki tek insan-okur metin), özet "eşik" der (threshold gerçek
// kapı). "anomaly:" dedektör ailesinde Description bugünkü gibi gizli.
describe('AlertProblemDetail — terfi / küme Problem\'inde ANOMALY rozeti (v0.10.1055)', () => {
  it.each([
    ['terfi', 'anomaly-auto:0123456789abcdef', 'Auto-promoted from anomaly: trace_op / nightly-job (peak ratio 5.0×, count 42)'],
    ['küme', 'anomaly-cluster:checkout', 'Correlated incident rooted at checkout — 3 services degraded together'],
  ])('%s: rozet var, Description yerinde ve açılınca metni taşır', async (_n, ruleId, desc) => {
    const el = await mountTech(prob({ ruleId, ruleName: 'Anomaly · nightly-job', metric: 'anomaly_ratio', value: 5, threshold: 3, description: desc }));
    expect(sect(el, 'Kök neden analizi')!.textContent).toContain('SİNYAL') // v0.10.2486 — rozet tek adla;
    expect(el.querySelector('.pd-title__text')?.textContent).toContain('eşik 3.00');
    const d = sect(el, 'Açıklama');
    expect(d, 'Description silinmemeli').toBeTruthy();
    act(() => { toggleOf(d!)!.click(); });
    expect(sect(el, 'Açıklama')!.textContent).toContain(desc);
  });
  it('"anomaly:" dedektörü: rozet var, Description bugünkü gibi gizli', async () => {
    const el = await mountTech(prob({ ruleId: 'anomaly:checkout:p99_ms', description: 'p99 on checkout — current 900 vs baseline 300' }));
    expect(sect(el, 'Kök neden analizi')!.textContent).toContain('SİNYAL');
    expect(sect(el, 'Açıklama')).toBeUndefined();
  });
  it('alarm kuralı: rozet yok', async () => {
    const el = await mountTech();
    expect(sect(el, 'Kök neden analizi')!.textContent).not.toContain('SİNYAL');
  });
});

// v0.10.1064 (operatör: "grafik olmadığı için de anlamak çok zor artışları") —
// tetiklenen metriğin grafiği sol kolonun İLK bölümü, yalnız span-metrik alarm
// kuralında. Grafik bölümü sahte (kendi testi AlertMetricChartSection.render).
describe('AlertProblemDetail — tetiklenen metriğin grafiği (v0.10.1064)', () => {
  // v0.10.2127 (S7) — grafik sağ sütunun ilkiydi. v0.10.2510 — grafik sayfa
  // gövdesinin İLK bloğu: iki kolonun (dört kutu) ÜSTÜNDE, "Ne oluyor"dan önce.
  it('alarm kuralı: gövdenin ilk bloğu, "Ne oluyor"un üstünde', async () => {
    const el = await mount(prob({ ruleId: 'builtin-warn-http-p99-3s', metric: 'http_p99_ms', value: 3872.62, threshold: 3000 }));
    const chart = el.querySelector<HTMLElement>('[data-alert-chart]')!;
    expect(chart.dataset.alertChart).toBe('http_p99_ms');
    expect(chart.compareDocumentPosition(el.querySelector('.pd-cols')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(el.querySelectorAll('[data-alert-chart]')).toHaveLength(1);
  });
  it.each([
    ['anomali', { ruleId: 'anomaly:checkout:p99_ms', metric: 'p99_ms' }],
    ['terfi anomalisi', { ruleId: 'anomaly-auto:0123456789abcdef', metric: 'anomaly_ratio' }],
    ['SLO', { ruleId: 'slo:checkout:critical', metric: 'error_rate' }],
    ['log sorgusu kuralı', { ruleId: 'builtin-x', metric: 'log_query' }],
    ['db öznesi', { ruleId: 'builtin-x', kind: 'db', service: 'db:oracle@core-db-01' }],
  ] as const)('%s: grafik yok, sayfa aynı', async (_n, over) => {
    const el = await mountTech(prob(over as Partial<Problem>));
    expect(el.querySelector('[data-alert-chart]')).toBeNull();
    expect(sect(el, 'Kök neden analizi')).toBeTruthy();
  });
});

// v0.10.2127 (Problems sadeleştirme S7; operatör kararı 2026-11-13) — sade
// detay: dört kısa kutu + sağda grafik/kısa geçmiş; teknik kanıt KAPALI ve
// kapalıyken mount edilmez (kök neden demeti sayfa açılışında çekilmez).
describe('AlertProblemDetail — dört kutu + Teknik kanıt kapalı (v0.10.2127, S7)', () => {
  const titles = (el: HTMLElement) => sects(el).map(s => (s.querySelector(':scope > .h')?.textContent ?? '').replace(/^[▸▾]\s*/, ''));
  it('varsayılan: Ne oluyor · Kimi etkiliyor · Ne yapılabilir; Olası neden YOK (hipotez yok); Teknik kanıt kapalı', async () => {
    const el = await mount();
    // v0.10.2512 — gövdenin başındaki yan istek satırı (yanıt süresi · istek hızı) kutulardan önce gelir.
    const t = titles(el).filter(x => !/^(Yanıt süresi|Hata oranı|İstek hızı)/.test(x));
    expect(t.slice(0, 3)).toEqual(['Ne oluyor', 'Kimi etkiliyor', 'Ne yapılabilir']);
    expect(t.some(x => x.startsWith('Olası neden'))).toBe(false);
    // v0.10.2515 — kutuda okunur ölçü adı + lib/format; ham biçim ("error_rate değeri 12.40, eşik 5.00") yalnız Ayrıntılar'da.
    expect(el.querySelector('[data-testid="box-what"]')?.textContent).toContain('High error rate — checkout: hata oranı %12,4, eşik %5.');
    expect(el.querySelector('[data-testid="box-what"]')?.textContent).not.toContain('error_rate');
    expect(el.querySelector('[data-testid="box-what-details"]')?.textContent).toContain('error_rate değeri 12.40, eşik 5.00.');
    expect(el.querySelector('[data-testid="box-who"]')?.textContent).toBe('checkout etkileniyor.');
    const tech = sect(el, 'Teknik kanıt')!;
    expect(toggleOf(tech)?.getAttribute('aria-expanded')).toBe('false');
    expect(el.querySelector('[data-rcpanel]'), 'kök neden paneli kapalıyken mount edilmez').toBeNull();
    for (const hidden of ['Root cause analysis', 'Blast radius', 'Correlated signals', 'Bildirim', 'Kural']) {
      expect(sect(el, hidden), hidden).toBeUndefined();
    }
    const acts = sect(el, 'Ne yapılabilir')!.textContent ?? '';
    expect(acts).toContain("Hatalı trace'ler");
    expect(acts).toContain('Loglar (yalnız hatalar)');
    expect(acts).toContain('Servis sayfası');
  });
  it('güveni yeterli hipotez: Olası neden kutusu güvenle; düşük güvende yok', async () => {
    const el = await mount(prob({ rootCause: { topSuspect: 'payments', topScore: 1, confidence: 0.72 } }));
    const c = sect(el, 'Olası neden')!;
    expect(c.textContent).toContain('%72 güven');
    expect(el.querySelector('[data-testid="box-cause"]')?.textContent).toBe('En olası kaynak: payments.');
    act(() => { root!.unmount(); }); host?.remove();
    const low = await mount(prob({ rootCause: { topSuspect: 'payments', topScore: 1, confidence: 0.3 } }));
    expect(sect(low, 'Olası neden')).toBeUndefined();
  });
  it('Kısa geçmiş sağda ve açık; Teknik kanıt açılınca kural tanımı gelir', async () => {
    const el = await mount();
    expect(sect(el, 'Kısa geçmiş')!.textContent).toContain('Tespit edildi');
    const tech = sect(el, 'Teknik kanıt')!;
    act(() => { toggleOf(tech)!.click(); });
    await settle();
    // v0.10.2487 (dilim 3) — kural kimliği yalnız kapalı "Ayrıntılar" alanında, mono.
    const det = sect(el, 'Ayrıntılar')!;
    expect(det.textContent).not.toContain('builtin:error_rate');
    act(() => { toggleOf(det)!.click(); });
    await settle();
    expect(sect(el, 'Ayrıntılar')!.querySelector('dd.mono')!.textContent).toBe('builtin:error_rate');
    expect(el.querySelector('[data-rcpanel]')).not.toBeNull();
  });
});

// 2026-12-31 — "Kısa geçmiş" değişiklikleri kendisi okur; şüpheli bağlantıdır.
describe('Kısa geçmiş ve şüpheli (2026-12-31)', () => {
  const ann = (min: number, version: string, p: Problem) => ({ ts: p.startedAt + min * 60e9, kind: 'deploy' as const, title: `deploy ${version}`, version, service: 'checkout' });
  it('Teknik kanıt kapalıyken deploy satırları gelir; 5 satır sınırı "Tespit edildi"yi düşürmez', async () => {
    const p = prob();
    m.annItems = [-25, -20, -15, -10, -5, 2].map((x, i) => ann(x, `v${i}`, p));
    const el = await mount(p);
    const lis = [...sect(el, 'Kısa geçmiş')!.querySelectorAll('li')].map(li => li.textContent ?? '');
    expect(lis).toHaveLength(5);
    expect(lis.map(x => x.slice(0, 5))).toEqual(['Deplo', 'Deplo', 'Deplo', 'Tespi', 'Deplo']);
    expect(m.ann).toHaveLength(1);
    expect(m.ann[0][0]).toBe('checkout');
    expect(m.ann[0][1]).toBe(p.startedAt - 30 * 60e9);
    expect(el.querySelector('[data-rcpanel]')).toBeNull();
  });
  it('okunamazsa söyler; "Tespit edildi" durur', async () => {
    m.annFail = true;
    const el = await mount();
    await act(async () => { await new Promise(r => setTimeout(r, 1200)); });
    const t = sect(el, 'Kısa geçmiş')!.textContent!;
    expect(t).toContain('Tespit edildi');
    expect(t).toContain('Değişiklikler okunamadı.');
  });
  it('kaynak okunamadıysa (HTTP 200) söyler; yeniden dene önbelleği atlar ve satır gelir', async () => {
    const p = prob();
    m.annExtra = { changesFailed: true };
    const el = await mount(p);
    const box = () => sect(el, 'Kısa geçmiş')!;
    expect(box().textContent).toContain('Değişiklikler okunamadı.');
    expect(m.ann[0][3]).toBe(false);
    m.annExtra = {}; m.annItems = [ann(-5, 'v9', p)];
    act(() => { box().querySelector('button')!.click(); });
    await settle();
    expect(m.ann[1][3]).toBe(true);
    expect(box().textContent).toContain('v9');
    expect(box().textContent).not.toContain('Değişiklikler okunamadı.');
  });
  it('sunucu deploy\'ları okurken yükleniyor der (yeniden sorma: problemHistory.hook.test)', async () => {
    m.annExtra = { changesPending: true };
    const t = sect(await mount(), 'Kısa geçmiş')!.textContent!;
    expect(t).toContain('Değişiklikler yükleniyor…');
    expect(t).not.toContain('Değişiklikler okunamadı.');
  });
  it('veritabanı öznesi: istek yok', async () => {
    await mount(prob({ service: 'db:oracle@db-1', kind: 'db' }));
    expect(m.ann).toHaveLength(0);
  });
  it('şüpheli başka servis: ad bağlantı, "Ne yapılabilir"in ilk satırı onun sayfası', async () => {
    const el = await mount(prob({ rootCause: { topSuspect: 'odeme-servisi', topScore: 1, confidence: 0.8 } }));
    const a = el.querySelector('[data-testid="box-cause"] a')!;
    expect(a.textContent).toBe('odeme-servisi');
    expect(a.getAttribute('href')).toMatch(/^\/service\?name=odeme-servisi&.*range=/);
    const first = sect(el, 'Ne yapılabilir')!.querySelector('a')!;
    expect(first.textContent).toContain('odeme-servisi sayfası');
    expect(first.getAttribute('href')).toBe(a.getAttribute('href'));
  });
  it('şüpheli servisin kendisi: bağlantı var, ek satır yok; sayfasız şüpheli düz metin', async () => {
    const el = await mount(prob({ rootCause: { topSuspect: 'checkout', topScore: 1, confidence: 0.8 } }));
    expect(el.querySelector('[data-testid="box-cause"] a')).not.toBeNull();
    expect(sect(el, 'Ne yapılabilir')!.textContent).not.toContain('checkout sayfası');
    act(() => { root?.unmount(); }); host?.remove();
    const db = await mount(prob({ rootCause: { topSuspect: 'db:oracle@db-1', topScore: 1, confidence: 0.8 } }));
    expect(db.querySelector('[data-testid="box-cause"]')!.textContent).toContain('oracle · db-1');
    expect(db.querySelector('[data-testid="box-cause"] a')).toBeNull();
  });
});
