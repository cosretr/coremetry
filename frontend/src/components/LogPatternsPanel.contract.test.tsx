// @vitest-environment jsdom
// LogPatternsPanel.contract.test.tsx — v0.10.298: satırlar, dürüst altbilgi
// (örnek/tavan/toplam), "Ara" → türetilmiş sorgu; kapalıyken fetch YOK.
import { describe, it, expect, afterEach, vi, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';

const { logsPatterns, logsTemplates } = vi.hoisted(() => ({
  logsPatterns: vi.fn(async (..._a: unknown[]) => ({
  groups: [
    { hash: 'a', template: 'connection refused to <x> after <x>ms', count: 120, sample: 'connection refused to 10.0.0.1 after 15ms', severity: 17, severityText: 'ERROR', firstSeen: 1, lastSeen: Date.now() * 1e6, services: ['api', 'worker'], serviceCount: 3, query: '"connection refused to" AND "after"' },
    { hash: 'b', template: 'boot ok', count: 3, sample: 'boot ok', severity: 9, severityText: 'INFO', firstSeen: 1, lastSeen: Date.now() * 1e6, services: ['api'], serviceCount: 1, query: '"boot ok"' },
  ],
  sampled: 2000, total: 48000, cap: 2000, truncated: true, distinct: 2,
})),
  // v0.10.310 — Şablonlar sekmesi (Drain kalıcı).
  logsTemplates: vi.fn(async (..._a: unknown[]) => ([
    { id: 't1', template: 'svc: JWT signature expired: token for session <*> rejected', firstSeen: 1, lastSeen: Date.now() * 1e6, totalCount: 42, services: ['svc'], sample: 'svc: JWT signature expired: token for session s1 rejected', query: '"svc: JWT signature expired: token for session" AND "rejected"' },
  ])),
}));

vi.mock('@/lib/api', () => ({ api: { logsPatterns, logsTemplates } }));

import { LogPatternsPanel, agoLabel, templatesSinceRung } from './LogPatternsPanel';
import { settleUntil } from '@/test/actWait';
import { setUserLang } from '@/lib/i18n';

let host: HTMLDivElement | null = null; let root: Root | null = null;
// v0.10.954 — testler yenilemeyi (refetch) elle tetikleyebilsin diye dışarıda.
let qc: QueryClient;
function render(node: ReactNode): HTMLElement {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  // useDataTable router hook'u kullanır (URL kalıcılığı) → MemoryRouter.
  act(() => { root!.render(<MemoryRouter><QueryClientProvider client={qc}>{node}</QueryClientProvider></MemoryRouter>); });
  return host;
}
// v0.10.1707 — sabit 30 ms uyku yerine: sorgular bitene dek bekle, sonra bir
// tur daha boşalt (React Query bildirimi setTimeout(0) ile React'a ulaşır).
// Tam paket yükünde 30 ms yetmiyordu; tavan 4 s, koşulun adıyla düşer.
async function settled() {
  await settleUntil(() => qc.isFetching() === 0, 'sorgular bitti');
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  logsPatterns.mockClear(); logsTemplates.mockClear();
  try { localStorage.clear(); } catch { /* jsdom */ }
});

// Türkçe metinler bu dosyada Türkçe arayüzle doğrulanır.
beforeEach(() => { setUserLang('tr'); });

describe('LogPatternsPanel', () => {
  it('açıkken satırları ve dürüst altbilgiyi çizer; Ara türetilmiş sorguyu verir', async () => {
    const onSearch = vi.fn();
    const el = render(<LogPatternsPanel params={{ service: 'api', from: 1, to: 2 }} open onSearch={onSearch} />);
    await settled();
    expect(logsPatterns).toHaveBeenCalledTimes(1);
    expect(el.querySelectorAll('tr.lp-row').length).toBe(2);
    // Sayı biçimi test ortamının yereline bağlı (2.000 / 2,000) — yalnız şekil.
    expect(el.textContent).toMatch(/2[.,]000 örnek satır \(tavan 2[.,]000\)/);
    expect(el.textContent).toMatch(/pencere toplamı 48[.,]000/);
    expect(el.querySelector('tr.lp-row td')!.textContent).toContain('connection refused to <x>');
    act(() => { (el.querySelector('tr.lp-row .lp-search') as HTMLButtonElement).click(); });
    expect(onSearch).toHaveBeenCalledWith('"connection refused to" AND "after"');
    // v0.10.502 (B6) — ⊕ / ⊖ mevcut metni ezmeden ekler / hariç tutar (kip ile).
    const and = el.querySelector('button[aria-label^="Mevcut aramaya ekle"]') as HTMLButtonElement;
    const not = el.querySelector('button[aria-label^="Hariç tut"]') as HTMLButtonElement;
    expect(and).toBeTruthy(); expect(not).toBeTruthy();
    and.click();
    expect(onSearch).toHaveBeenLastCalledWith('"connection refused to" AND "after"', 'and');
    not.click();
    expect(onSearch).toHaveBeenLastCalledWith('"connection refused to" AND "after"', 'not');
  });
  it('kapalıyken hiç fetch etmez ve DOM boş', async () => {
    const el = render(<LogPatternsPanel params={{ from: 1, to: 2 }} open={false} onSearch={() => {}} />);
    await settled();
    expect(logsPatterns).not.toHaveBeenCalled();
    expect(el.querySelector('.lp-panel')).toBeNull();
  });
  it('Şablonlar sekmesi: yalnız açılınca, since rung ile çeker; Ara türetilmiş sorguyu verir', async () => {
    const onSearch = vi.fn();
    const now = Date.now();
    const el = render(<LogPatternsPanel params={{ service: 'svc', from: (now - 5 * 3600 * 1000) * 1e6, to: now * 1e6 }} open onSearch={onSearch} />);
    await settled();
    expect(logsTemplates).not.toHaveBeenCalled();
    const tabBtn = Array.from(el.querySelectorAll('.tab-strip button')).find(b => b.textContent === 'Şablonlar') as HTMLButtonElement;
    act(() => { tabBtn.click(); });
    await settled();
    expect(logsTemplates).toHaveBeenCalledTimes(1);
    expect(logsTemplates.mock.calls[0][0]).toMatchObject({ since: '6h', limit: 200, sort: 'last_seen', service: 'svc' });
    expect(el.querySelectorAll('tr.lp-row').length).toBe(1);
    expect(el.textContent).toContain('1 kalıcı şablon');
    expect(el.textContent).toContain('son 6 sa içinde');
    expect(el.querySelector('tr.lp-row td')!.textContent).toContain('JWT signature expired');
    act(() => { (el.querySelector('tr.lp-row .lp-search') as HTMLButtonElement).click(); });
    expect(onSearch).toHaveBeenCalledWith('"svc: JWT signature expired: token for session" AND "rejected"');
    // Desenler sekmesine dönüş: fetch tekrar etmez (cache), satırlar desenler.
    const backBtn = Array.from(el.querySelectorAll('.tab-strip button')).find(b => b.textContent === 'Desenler') as HTMLButtonElement;
    act(() => { backBtn.click(); });
    await settled();
    expect(el.querySelectorAll('tr.lp-row').length).toBe(2);
  });
  // v0.10.954 — yenileme hatası BAYAT satırların altında saklanmaz: eski
  // Empty dolu tabloda da görünüyordu; T12 göçü hata satırını yalnız boş
  // tabloya koymuştu. Hata artık eldeki satırların YERİNE geçer.
  it('desenler: başarılı yüklemeden sonra yenileme hatası satırların yerine geçer', async () => {
    const el = render(<LogPatternsPanel params={{ service: 'api', from: 1, to: 2 }} open onSearch={() => {}} />);
    await settled();
    expect(el.querySelectorAll('tr.lp-row').length).toBe(2);
    logsPatterns.mockRejectedValueOnce(new Error('HTTP 503: {"error":"boom"}'));
    await act(async () => { await qc.refetchQueries({ queryKey: ['logs', 'patterns'] }); }); await settled();
    const err = el.querySelector('tr[data-dt-state="error"]');
    expect(err?.textContent).toContain('Desenler alınamadı');
    expect(err?.textContent).not.toMatch(/alınamadı[:\s]*HTTP/);
    expect(el.querySelectorAll('tr.lp-row').length).toBe(0);
    // Bayat örnek/toplam sayıları güncel gibi sunulmaz.
    expect(el.textContent).not.toMatch(/pencere toplamı/);
  });
  it('şablonlar: başarılı yüklemeden sonra yenileme hatası satırların yerine geçer', async () => {
    const now = Date.now();
    const el = render(<LogPatternsPanel params={{ service: 'svc', from: (now - 5 * 3600 * 1000) * 1e6, to: now * 1e6 }} tab="templates" open onSearch={() => {}} />);
    await settled();
    expect(el.querySelectorAll('tr.lp-row').length).toBe(1);
    expect(el.textContent).toContain('1 kalıcı şablon');
    logsTemplates.mockRejectedValueOnce(new Error('HTTP 503: {"error":"boom"}'));
    await act(async () => { await qc.refetchQueries({ queryKey: ['logs', 'templates'] }); }); await settled();
    const err = el.querySelector('tr[data-dt-state="error"]');
    expect(err?.textContent).toContain('Şablonlar alınamadı');
    expect(err?.textContent).not.toMatch(/alınamadı[:\s]*HTTP/);
    expect(el.querySelectorAll('tr.lp-row').length).toBe(0);
    // v0.10.969 — desenlerle aynı kural: bayat şablon sayısı güncel gibi
    // sunulmaz; sayımın ne olduğunu anlatan not kalır.
    expect(el.textContent).not.toMatch(/kalıcı şablon/);
    expect(el.textContent).toContain('pencere sayımı değil');
  });
  // v0.10.969 — ilk yükleme hatasında da başlık "0 kalıcı şablon" demez
  // (boş liste değil, okunamayan liste).
  it('şablonlar: ilk yükleme hatasında başlık sayı göstermez', async () => {
    logsTemplates.mockRejectedValueOnce(new Error('HTTP 503: {"error":"boom"}'));
    const now = Date.now();
    const el = render(<LogPatternsPanel params={{ service: 'svc', from: (now - 5 * 3600 * 1000) * 1e6, to: now * 1e6 }} tab="templates" open onSearch={() => {}} />);
    await settled();
    expect(el.querySelector('tr[data-dt-state="error"]')?.textContent).toContain('Şablonlar alınamadı');
    expect(el.textContent).not.toMatch(/kalıcı şablon/);
  });
  it('mesajsız hata öznesini kaybetmez', async () => {
    logsPatterns.mockRejectedValueOnce(new Error(''));
    const el = render(<LogPatternsPanel params={{ service: 'api', from: 1, to: 2 }} open onSearch={() => {}} />);
    await settled();
    expect(el.querySelector('tr[data-dt-state="error"]')?.textContent).toContain('Desenler alınamadı');
  });
  it('templatesSinceRung basamakları', () => {
    const now = 1_000_000_000_000;
    const h = 3_600_000;
    expect(templatesSinceRung(undefined, now)).toBe('24h');
    expect(templatesSinceRung((now - 0.5 * h) * 1e6, now)).toBe('1h');
    expect(templatesSinceRung((now - 5 * h) * 1e6, now)).toBe('6h');
    expect(templatesSinceRung((now - 20 * h) * 1e6, now)).toBe('24h');
    expect(templatesSinceRung((now - 72 * h) * 1e6, now)).toBe('168h');
    expect(templatesSinceRung((now - 60 * 24 * h) * 1e6, now)).toBe('720h');
  });
  it('agoLabel basamakları', () => {
    const now = 1_000_000_000_000;
    expect(agoLabel((now - 5_000) * 1e6, now)).toBe('5 sn önce');
    expect(agoLabel((now - 120_000) * 1e6, now)).toBe('2 dk önce');
    expect(agoLabel((now - 7_200_000) * 1e6, now)).toBe('2 sa önce');
    expect(agoLabel((now - 172_800_000) * 1e6, now)).toBe('2 g önce');
  });

  it('v0.10.1342 — Trend açık/kapalı durumu ikincil + active (tint + aria-pressed), dolu birincil değil', async () => {
    const el = render(<LogPatternsPanel params={{ service: 'api', from: 1, to: 2 }} open onSearch={() => {}} />);
    await settled();
    const trend = () => [...el.querySelectorAll('button')].find(b => b.textContent?.trim() === 'Önceki pencere') as HTMLButtonElement;
    expect(trend()).toBeTruthy();
    expect(trend().getAttribute('aria-pressed')).toBe('false');
    expect(trend().className).toContain('sec');
    expect(trend().className).not.toContain('is-active');
    await act(async () => { trend().click(); }); await settled();
    expect(trend().getAttribute('aria-pressed')).toBe('true');
    // Açıkken de ikincil kalır (`sec`), yalnız `.is-active` tint'i eklenir.
    expect(trend().className).toContain('sec');
    expect(trend().className).toContain('is-active');
  });
  // v0.10.1499 (/logs Discover dilim 2) — gömülü kip: sayfanın görünüm
  // anahtarı sekmeyi sürer (kendi TabStrip'i yok), araç çubuğu + aside yuvası
  // çizilir, sekme prop'tan gelir ve yalnız o sekmenin sorgusu koşar.
  it('embedded: TabStrip yok, toolbar + aside çizilir, tab prop’tan; şablon sekmesi yalnız şablon çeker', async () => {
    const now = Date.now();
    const el = render(<LogPatternsPanel embedded tab="templates" open onSearch={() => {}}
      params={{ service: 'svc', from: (now - 5 * 3600 * 1000) * 1e6, to: now * 1e6 }}
      toolbar={<span data-testid="tb">✨</span>} aside={<div data-testid="aside">AI</div>} />);
    await settled();
    expect(el.querySelector('.tab-strip')).toBeNull();
    expect(el.querySelector('.lp-panel.lp-embedded')).not.toBeNull();
    expect(el.querySelector('.lp-toolbar [data-testid="tb"]')).not.toBeNull();
    expect(el.querySelector('[data-testid="aside"]')).not.toBeNull();
    expect(logsTemplates).toHaveBeenCalledTimes(1);
    expect(logsPatterns).not.toHaveBeenCalled();
    expect(el.textContent).toContain('1 kalıcı şablon');
  });
});
