// @vitest-environment jsdom
//
// CosreChatV2.test — v0.10.1647 (CoSRE v2 Faz 2b B1, plan §4.1) + v0.10.1650
// (B2, plan §10). v2 kabuğu gerçek Radix (coremetry Sheet) ve GERÇEK AI SDK ile:
//   • non-modal: perde yok; dışarı-tık Radix'le KAPATMAZ, yalnız BOŞ alan kapatır
//   • Esc lib/escLayer yığınından kapatır (escBridge)
//   • genişlik v1 anahtarından, inline style={{ olmadan CSS var'la
//   • B2: karşılama + composer v1'in PAYLAŞILAN bileşenleri — aynı seçiciler /
//     çipler / composer düğmeleri (v1 ile yan yana karşılaştırılır)
//   • B2: gönderim → POST /api/cosre/v2/chat, `context` v1'in /api/copilot/chat
//     gövdesindekiyle AYNI; cevap çizilir, ai-ask soruyu gönderir, prefill doldurur
//   • açılış yolları: FAB, ?chat=, ai-ask/prefill; `?ai=` gelince kapanır;
//     ?chat= adreste kalır; B7: ?ai= açıklama turu v2 Sheet'inde
import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation, useSearchParams } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { useShortcuts } from '@/lib/keyboard';
import { __resetEscLayers } from '@/lib/escLayer';
import { api } from '@/lib/api';
import { clearTraceAiContext, publishTraceAiContext, type TraceAiContext } from '@/lib/traceAiContext';
import { AuthProvider } from '@/components/AuthProvider';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { CopilotChat } from '@/components/CopilotChat';
import { __resetCopilotEnabledCache } from '@/components/ai/useCopilotEnabled';
import { cosreFixture, sseFetch } from '@/test/cosreSse';
import { axeViolations } from '@/test/axe';
import '@/test/radixJsdom';


import { CosreChatV2 } from './CosreChatV2';
import { setUserLang } from '@/lib/i18n';
// v0.10.2486 dilim 2 — metinler katalogda; bu test Türkçe arayüzü pinler.

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let setSp: ((s: string) => void) | null = null;
let readSp: (() => string) | null = null;
const store = new Map<string, string>();
let calls: Array<{ url: string; body: { messages: unknown; context?: Record<string, unknown> } }> = [];
let v2Body = cosreFixture('ui-stream-v1-reset');

beforeAll(() => {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  (Element.prototype as unknown as { scrollTo: () => void }).scrollTo = () => {};
});
beforeEach(() => {
  __resetEscLayers();
  __resetCopilotEnabledCache();
  store.clear();
  calls = [];
  v2Body = cosreFixture('ui-stream-v1-reset');
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => { store.set(k, v); },
    removeItem: (k: string) => { store.delete(k); },
  });
  // Ağ: yalnız iki sohbet ucu cevap verir (v1 boş akış, v2 fixture); gerisi çevrimdışı.
  vi.stubGlobal('fetch', vi.fn(async (u: RequestInfo | URL, init?: RequestInit) => {
    const url = String(u);
    if (url.endsWith('/api/copilot/chat') || url.endsWith('/api/cosre/v2/chat')) {
      calls.push({ url, body: JSON.parse(String(init?.body)) });
      if (url.endsWith('/api/copilot/chat')) return new Response(new ReadableStream({ start(c) { c.close(); } }), { status: 200 });
      return sseFetch(v2Body).fetch(u, init);
    }
    throw new Error('offline');
  }));
  vi.spyOn(api, 'me').mockResolvedValue({ id: 'u1', email: 'op@example.test', role: 'viewer', firstName: 'Ada' } as never);
  vi.spyOn(api, 'copilotConfig').mockResolvedValue({ enabled: true, model: 'm', cosreV2: true } as never);
  vi.spyOn(api, 'inboxCount').mockResolvedValue({ count: 0, exceptions: 0, httpErrors: 0 });
  vi.spyOn(api, 'problems').mockResolvedValue({ items: [], total: 0, truncated: false } as never);
  vi.spyOn(api, 'aiConversations').mockResolvedValue([] as never);
  vi.spyOn(api, 'copilotStarters').mockResolvedValue({ groups: [] } as never);
  setUserLang('tr'); // v0.10.2486 dilim 2 — Türkçe arayüz (localStorage saplamasından sonra)
});
afterEach(async () => {
  setUserLang(null);
  await act(async () => { root?.unmount(); });
  host?.remove();
  root = null; host = null; setSp = null; readSp = null;
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function Harness() {
  useShortcuts([]); // keyboard.ts'in tek document dinleyicisi (Esc yığını)
  const [sp, set] = useSearchParams();
  setSp = (s: string) => set(new URLSearchParams(s), { replace: true });
  readSp = () => sp.toString();
  const loc = useLocation();
  readPath = () => loc.pathname + loc.search;
  return null;
}
let readPath: (() => string) | null = null;

async function mount(node: ReactNode, url = '/') {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <MemoryRouter initialEntries={[url]}>
        <QueryClientProvider client={qc}>
          <AuthProvider><ConfirmProvider><Harness />{node}</ConfirmProvider></AuthProvider>
        </QueryClientProvider>
      </MemoryRouter>);
  });
  await tick();
}
const render = (props: { defaultOpen?: boolean } = {}, url = '/') => mount(<CosreChatV2 {...props} />, url);
const unmount = async () => {
  await act(async () => { root!.unmount(); });
  host?.remove();
  document.body.innerHTML = '';
};
const tick = () => act(async () => { await new Promise(r => setTimeout(r, 10)); });
const sheet = () => document.querySelector<HTMLElement>('[data-cosre-v2]');
const fab = () => document.querySelector<HTMLElement>('[data-tour="cosre-fab"]');
const textarea = () => document.body.querySelector<HTMLTextAreaElement>('textarea');

/** Karşılama + composer'ın operatöre görünen yüzü (v1 ↔ v2 karşılaştırması). */
function welcomeFace(scope: ParentNode) {
  return {
    caps: [...scope.querySelectorAll<HTMLElement>('button[data-cap]')].map(b => b.dataset.cap),
    chips: scope.querySelector('.cm-greet__chips')?.textContent,
    hello: scope.querySelector('.cm-greet__hello')?.textContent,
    composer: [...scope.querySelectorAll<HTMLElement>('.cm-composer button')].map(b => b.getAttribute('aria-label') ?? b.textContent?.trim()),
    placeholder: scope.querySelector('textarea')?.placeholder,
    ctxBar: scope.querySelector('.cm-composer')?.textContent?.includes('orders-api'),
  };
}

async function typeAndSend(text: string) {
  const ta = textarea()!;
  const set = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!;
  await act(async () => {
    set.call(ta, text);
    ta.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await act(async () => { ta.closest('form')!.requestSubmit(); });
  await tick();
}

describe('CosreChatV2 kabuğu', () => {
  it('defaultOpen → Sheet açık, non-modal (perde yok), TR metinler, v1 composer etkin', async () => {
    await render({ defaultOpen: true });
    const el = sheet()!;
    expect(el).not.toBeNull();
    expect(el.getAttribute('role')).toBe('dialog');
    expect(el.getAttribute('aria-label')).toBe('CoSRE sohbeti');
    expect(document.querySelector('[data-slot="sheet-overlay"]')).toBeNull();
    expect(el.textContent).toContain('CoSRE');
    expect(el.textContent).toContain('Kapat');
    expect(el.textContent).not.toMatch(/\bClose\b/);
    expect(el.querySelector('a[href="/cosre"]')?.getAttribute('title')).toContain('tam sayfa');
    expect(el.querySelector('[aria-label="Tam sayfada aç"]')?.contains(el.querySelector('a[href="/cosre"]'))).toBe(true);
    const ta = el.querySelector('textarea')!;
    expect(ta.disabled).toBe(false);
    expect(ta.placeholder).toBe("CoSRE'ye sor… @ kapsam, / komut");
    expect(ta.title).toContain('Shift+Enter');
    expect(fab()).toBeNull();
    // v0.10.2462 — «Eş adlarım» başlık düğmesi kaldırıldı.
    expect(el.textContent).not.toContain('Eş adlarım');
  });

  it('kapalı başlar → FAB; FAB tıklaması açar', async () => {
    await render();
    expect(sheet()).toBeNull();
    await act(async () => { fab()!.click(); });
    await tick();
    expect(sheet()).not.toBeNull();
  });

  it('genişlik: v1 anahtarındaki değer CSS var ile, varsayılan 620', async () => {
    await render({ defaultOpen: true });
    expect(sheet()!.style.getPropertyValue('--cosre-sheet-w')).toBe('620px');
    expect(sheet()!.className).toContain('sm:w-(--cosre-sheet-w)');
    await unmount();
    store.set('coremetry-cosre-drawer-w', '800');
    await render({ defaultOpen: true });
    expect(sheet()!.style.getPropertyValue('--cosre-sheet-w')).toBe('800px');
  });

  it('boş alana tıklama kapatır; Sheet içine ve etkileşimli öğeye tıklama kapatmaz', async () => {
    await render({ defaultOpen: true });
    const btn = document.createElement('button');
    document.body.appendChild(btn);
    await act(async () => { sheet()!.querySelector<HTMLElement>('.cosre-welcome__hello')!.click(); });
    await act(async () => { btn.click(); });
    expect(sheet()).not.toBeNull();
    const empty = document.createElement('div');
    document.body.appendChild(empty);
    await act(async () => { empty.click(); });
    await tick();
    expect(sheet()).toBeNull();
  });

  it('Esc kapatır (escBridge → lib/escLayer)', async () => {
    await render({ defaultOpen: true });
    const ev = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
    await act(async () => { document.body.dispatchEvent(ev); });
    await tick();
    expect(sheet()).toBeNull();
  });

  it('ai-ask açar ve soruyu v2 ucuna gönderir; prefill doldurur (göndermez)', async () => {
    await render();
    await act(async () => { window.dispatchEvent(new CustomEvent('coremetry:ai-ask', { detail: { question: 'p1 var mı' } })); });
    await tick();
    expect(sheet()).not.toBeNull();
    await vi.waitFor(() => expect(calls.map(c => c.url)).toEqual(['/api/cosre/v2/chat']));
    expect(calls[0].body.messages).toEqual([{ role: 'user', text: 'p1 var mı' }]);
    await unmount();
    calls = [];
    await render();
    await act(async () => { window.dispatchEvent(new CustomEvent('coremetry:ai-prefill', { detail: { question: 'doldur' } })); });
    await tick();
    expect(textarea()?.value).toBe('doldur');
    expect(calls).toEqual([]);
  });

  // v0.10.1672 (B7) — Q1-a geçiş dalı silindi: v1 yanına mount edilmiyor, FAB'ı
  // gizleyen `:has()` kuralına gerek yok (geri gelirse v2 FAB'ı yanlışlıkla gizler).
  it('B7: Q1-a geçiş CSS gizlemesi ve kapıdaki v1 dalı yok', () => {
    const css = readFileSync(resolve(__dirname, '../../../styles/globals.css'), 'utf8');
    expect(css).not.toContain('body:has([data-tour="cosre-drawer"])');
    const gate = readFileSync(resolve(__dirname, '../../CopilotChatGate.tsx'), 'utf8');
    expect(gate).not.toMatch(/launcher=\{false\}|yieldToV1/);
  });

  it('?chat= açar, konuşmayı YÜKLER ve adreste kalır; ?ai= açıklama turunu aynı Sheet\'te gönderir', async () => {
    const load = vi.spyOn(api, 'aiConversation').mockResolvedValue({
      id: 'c1', title: 't', messages: [{ role: 'user', text: 'eski soru' }, { role: 'assistant', text: 'eski cevap', exchangeId: 'x0' }],
    } as never);
    await render({}, '/services?chat=c1');
    expect(sheet()).not.toBeNull();
    await vi.waitFor(() => expect(sheet()!.textContent).toContain('eski cevap'));
    expect(load).toHaveBeenCalledWith('c1');
    expect(readSp!()).toBe('chat=c1');
    await act(async () => { setSp!('chat=c1&id=0af7651916cd43dd8448eb211c80319c&ai=trace'); });
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    expect(sheet()).not.toBeNull();
    expect(calls[0].body.context).toMatchObject({ explainAsk: { kind: 'trace', id: '0af7651916cd43dd8448eb211c80319c' }, conversation: 'c1' });
    expect(calls[0].body.messages).toEqual([{ role: 'user', text: 'eski soru' }, { role: 'assistant', text: 'eski cevap' },
      { role: 'user', text: expect.stringContaining("Bu trace'i açıkla") }]);
    await vi.waitFor(() => expect(readSp!()).not.toContain('ai='));
  });

  it('açıklama metinsiz bitince ölçülen kutu, üst bağlam satırı ve "bu trace" kapsamı kalır', async () => {
    const id = '0af7651916cd43dd8448eb211c80319c';
    publishTraceAiContext({ traceId: id, fromNs: 1e18, toNs: 1e18 + 1e9, service: 'web', env: 'int' } as unknown as TraceAiContext);
    const payload = { style: 'zincir', spans: 1, totalSpans: 1, logRows: 0, logState: 'none', oracleRows: 0, fallback: 'Hata kaynağı: core.',
      identity: { failed: true, http: 503, env: 'int' } };
    v2Body = [{ type: 'start', messageId: 'm1' }, { type: 'start-step' }, { type: 'data-block-trace_evidence', id: 'b1', data: { seq: 1, final: true, payload } },
      { type: 'finish-step' }, { type: 'finish' }].map(o => `data: ${JSON.stringify(o)}\n\n`).join('') + 'data: [DONE]\n\n';
    await render({}, `/trace?id=${id}&ai=trace`);
    await vi.waitFor(() => expect(sheet()!.textContent).toContain('Otomatik özet, AI yazmadı'));
    await vi.waitFor(() => expect(sheet()!.querySelector('[data-cosre-regenerate]')).not.toBeNull()); // akış bitti
    expect(sheet()!.querySelector('[data-tc-facts]')!.textContent).toContain('HTTP 503');
    expect(sheet()!.querySelector('.cosre-ctx')!.textContent).toContain('web');
    expect(sheet()!.querySelector('[data-question-scope]')!.textContent).toMatch(/^Soru kapsamıbu trace/);
    clearTraceAiContext(id);
  });
});

// v0.10.1664 (B6, plan §1.4 / §5.5) — kalıcılık + Geçmiş + genişlik tutamağı.
describe('CosreChatV2 B6: kalıcılık, ?chat=, Geçmiş, tutamak', () => {
  const second = () => cosreFixture('ui-stream-v1-reset').replaceAll('01M62F9N000000000000000000', '01M62F9N000000000000000009');

  it('finish → tek kayıt (reset uygulanmış metin); sunucu id ?chat= e yazılır ve ikinci tur taşır', async () => {
    const save = vi.spyOn(api, 'saveAiConversation').mockResolvedValue({ id: 'c9' } as never);
    await render({ defaultOpen: true });
    await typeAndSend('ilk soru');
    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    expect(save.mock.calls[0][0]).toEqual({ id: undefined, messages: [
      { role: 'user', text: 'ilk soru' }, expect.objectContaining({ role: 'assistant', text: 'Düzeltilmiş tam metin.' }),
    ] });
    await vi.waitFor(() => expect(readSp!()).toBe('chat=c9'));
    v2Body = second();
    await typeAndSend('ikinci soru');
    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(save.mock.calls[1][0].id).toBe('c9');
    expect(save.mock.calls[1][0].messages.map((m: { text?: string }) => m.text)).toEqual(['ilk soru', 'Düzeltilmiş tam metin.', 'ikinci soru', 'Düzeltilmiş tam metin.']);
    // Temizle: kimlik düşer, adres temizlenir.
    const clear = [...sheet()!.querySelectorAll('button')].find(b => b.textContent === 'Temizle')!;
    await act(async () => { clear.click(); });
    await tick();
    expect(readSp!()).toBe('');
  });

  // v0.10.1675 — Operator-reported: v2 "Tam sayfada aç" kaydetmeden geziniyordu;
  // link son BİTEN cevabın kimliğini taşıyordu (arka plan kaydı başarısız / uçuşta
  // ise /cosre kimliksiz açılırdı). v1 gibi: önce kayıt, kimlik o yanıttan.
  const fullPage = () => sheet()!.querySelector<HTMLAnchorElement>('a[data-fullpage]')!;
  const plainClick = (a: HTMLElement) => act(async () => {
    a.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 }));
  });
  it('v0.10.1675: Tam sayfada aç önce kaydeder, sonra kayıt kimliğiyle gezinir', async () => {
    const save = vi.spyOn(api, 'saveAiConversation')
      .mockRejectedValueOnce(new Error('geçici')) // arka plan kaydı düşer → kimlik yok
      .mockResolvedValue({ id: 'c7' } as never);
    await render({ defaultOpen: true });
    await typeAndSend('ilk soru');
    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    await tick();
    expect(fullPage().getAttribute('href')).toBe('/cosre'); // eski davranış buraya gezerdi
    await plainClick(fullPage());
    await tick();
    expect(save).toHaveBeenCalledTimes(2);
    expect(save.mock.calls[1][0]).toEqual({ id: undefined, messages: [
      { role: 'user', text: 'ilk soru' }, expect.objectContaining({ role: 'assistant', text: 'Düzeltilmiş tam metin.' }),
    ] });
    await vi.waitFor(() => expect(readPath!()).toBe('/cosre?chat=c7'));
  });
  it('v0.10.1675: kayıt hatası → gezinme yok; boş konuşma → kayıtsız /cosre', async () => {
    const save = vi.spyOn(api, 'saveAiConversation').mockRejectedValue(new Error('kapalı'));
    await render({ defaultOpen: true });
    await typeAndSend('soru');
    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    await tick();
    await plainClick(fullPage());
    await tick();
    expect(save).toHaveBeenCalledTimes(2);
    expect(readPath!()).toBe('/');
    expect(sheet()).not.toBeNull();
    await unmount();
    save.mockClear();
    await render({ defaultOpen: true });
    await plainClick(fullPage());
    await tick();
    expect(save).not.toHaveBeenCalled();
    expect(readPath!()).toBe('/cosre');
  });

  it('hatalı tur kaydedilmez', async () => {
    const save = vi.spyOn(api, 'saveAiConversation').mockResolvedValue({ id: 'c9' } as never);
    v2Body = cosreFixture('ui-stream-v1-error');
    await render({ defaultOpen: true });
    await typeAndSend('soru');
    await vi.waitFor(() => expect([...sheet()!.querySelectorAll('button')].some(x => x.textContent?.includes('Yeniden dene'))).toBe(true));
    await tick();
    expect(save).not.toHaveBeenCalled();
  });

  it('Geçmiş: liste açılışta çekilir, satır konuşmayı yükler; boş liste boş durumu çizer', async () => {
    vi.spyOn(api, 'aiConversations').mockResolvedValue([{ id: 'c2', title: 'Eski konuşma', updatedAt: Date.now() * 1e6, messages: 2 }] as never);
    vi.spyOn(api, 'aiConversation').mockResolvedValue({ id: 'c2', title: 'Eski konuşma', messages: [{ role: 'user', text: 'q' }, { role: 'assistant', text: 'arşiv cevabı' }] } as never);
    await render({ defaultOpen: true });
    const btn = [...sheet()!.querySelectorAll('button')].find(b => b.textContent === 'Geçmiş')!;
    await act(async () => { btn.click(); });
    await tick();
    const row = [...sheet()!.querySelectorAll<HTMLButtonElement>('[data-chat-history] button')].find(b => b.textContent === 'Eski konuşma')!;
    await act(async () => { row.click(); });
    await vi.waitFor(() => expect(sheet()!.textContent).toContain('arşiv cevabı'));
    expect(sheet()!.querySelector('[data-chat-history]')).toBeNull();
    await vi.waitFor(() => expect(readSp!()).toBe('chat=c2'));
  });

  it('tutamak: sola sürükle genişletir ve v1 anahtarına yazar; çift tık varsayılana döner', async () => {
    store.set('coremetry-cosre-drawer-w', '700');
    vi.stubGlobal('innerWidth', 1600);
    await render({ defaultOpen: true });
    const h = sheet()!.querySelector<HTMLElement>('[data-cosre-resize]')!;
    await act(async () => {
      h.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, clientX: 900 }));
      window.dispatchEvent(new MouseEvent('pointermove', { clientX: 800 }));
      window.dispatchEvent(new MouseEvent('pointerup'));
    });
    expect(store.get('coremetry-cosre-drawer-w')).toBe('800');
    expect(sheet()!.style.getPropertyValue('--cosre-sheet-w')).toBe('800px');
    await act(async () => { h.dispatchEvent(new MouseEvent('dblclick', { bubbles: true })); });
    expect(store.get('coremetry-cosre-drawer-w')).toBe('');
    expect(sheet()!.style.getPropertyValue('--cosre-sheet-w')).toBe('620px');
  });
});

describe('CosreChatV2 × v1 paylaşılan karşılama + composer (plan §10)', () => {
  const URL = '/service?name=orders-api';

  // v0.10.1700 — brifing kartı Faz 1 ucundan: karşılamada akış çizilir, satır
  // composer'ı DOLDURUR (göndermez), sohbet başlayınca istek yeniden atılmaz.
  // v0.10.2417 — operatör: karşılamada brifing listesi yok, istek de atılmaz;
  // durum sorulunca cevapta gelir.
  it('karşılama brifing çekmez ve çizmez', async () => {
    vi.spyOn(api, 'copilotStarters').mockResolvedValue({ groups: [], team: 'payments-core' } as never);
    const brief = vi.spyOn(api, 'cosreBriefing');
    await render({ defaultOpen: true }, URL);
    await tick();
    const el = sheet()!;
    expect(brief).not.toHaveBeenCalled();
    expect(el.querySelector('[data-briefing="findings"]')).toBeNull();
    expect(el.textContent).not.toContain('Brifing ·');
  });

  // v0.10.1697 — karşılama v2'nin kendisi (mockup B, operatör onayı 2026-10-31):
  // hata hapı ve satır içi seçiciler yok, niyet sekmeleri var. Composer v1 ile AYNI.
  it('v2 karşılaması mockup B; composer v1 ile aynı düğmeler, bağlam "Soru kapsamı"nda', async () => {
    await render({ defaultOpen: true }, URL);
    const el = sheet()!;
    const v2 = welcomeFace(el);
    expect(el.querySelector('.cosre-welcome__hello')?.textContent).toBe('Merhaba Ada.');
    expect(el.querySelector('.cm-greet__status')).toBeNull();
    expect(v2.caps).toEqual([]);
    expect([...el.querySelectorAll<HTMLElement>('[data-welcome-tab]')].map(b => b.dataset.welcomeTab)).toEqual(['investigate', 'find']);
    expect(el.querySelector('input[placeholder="Servis ara…"]')).toBeNull();
    expect(el.querySelector('[data-team-scope]')?.textContent).toContain('Takım seç');
    await unmount();
    await mount(<CopilotChat defaultOpen />, URL);
    const v1 = welcomeFace(document.querySelector('[data-tour="cosre-drawer"]')!);
    expect(v2.composer).toContain('Derin düşün');
    expect(v2.ctxBar).toBe(true);
    expect(v2.composer[0]).toBe('Takım seç'); // v2 kapsam satırı (yalnız karşılamada)
    // 2027-01-02 — v1'in bağlam çipleri v2'de tek düğme; içindekiler "Soru kapsamı" listesinde.
    expect(v2.composer[1]).toBe('Soru kapsamıorders-api · son 3 saat');
    expect(v2.composer.slice(2)).toEqual(v1.composer.slice(0, 3).map(x => x?.replace('↑', '')));
    expect(v1.composer.slice(3).join()).toContain('Servis: orders-api bağlamını bu konuşmadan çıkar');
  });

  it('gönderim: v2 gövdesinin context\'i v1\'inkiyle aynı; cevap çizilir (yalnız son metin), Temizle karşılamaya döner', async () => {
    await mount(<CopilotChat defaultOpen />, URL);
    await typeAndSend('@orders-api neden yavaş?');
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    const v1ctx = calls[0].body.context;
    await unmount();
    calls = [];
    await render({ defaultOpen: true }, URL);
    await typeAndSend('@orders-api neden yavaş?');
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].url).toBe('/api/cosre/v2/chat');
    expect(calls[0].body.messages).toEqual([{ role: 'user', text: '@orders-api neden yavaş?' }]);
    expect(v1ctx).toBeDefined();
    expect(calls[0].body.context).toEqual(v1ctx);
    await vi.waitFor(() => expect(sheet()!.querySelector('.cm-msg--ai .cm-msg-ai')?.textContent?.trim()).toBe('Düzeltilmiş tam metin.'));
    expect(sheet()!.querySelector('[data-cosre-welcome]')).toBeNull();
    expect(textarea()!.value).toBe('');
    const clear = [...sheet()!.querySelectorAll('button')].find(b => b.textContent === 'Temizle')!;
    await act(async () => { clear.click(); });
    expect(sheet()!.querySelector('[data-cosre-welcome]')).not.toBeNull();
  });

  // v0.10.1660 (B5) — takip çipi v1 askChip'ten gönderir; `open` yönergesi bir kez SPA ile;
  // hata turunda "↺ Yeniden dene" aynı soruyu yeniden koşar.
  it('B5: takip çipi gönderir, metadata.open bir kez gezinir, hata → Yeniden dene', async () => {
    v2Body = cosreFixture('ui-stream-v1').replace('"exchangeId":"golden-xid"}', '"exchangeId":"golden-xid","open":"/service?name=orders-api"}');
    await render({ defaultOpen: true }, '/');
    await typeAndSend('q');
    await vi.waitFor(() => expect(readPath!()).toBe('/service?name=orders-api'));
    const fu = await vi.waitFor(() => {
      const b = [...sheet()!.querySelectorAll('[data-cosre-followups] button')].find(x => x.textContent?.includes('orders-api loglarına bak'));
      if (!b) throw new Error('takip çipi yok');
      return b as HTMLButtonElement;
    });
    // sunucu her cevaba yeni ULID verir; iki fixture aynı messageId'yi taşır → ikincisini değiştir.
    v2Body = cosreFixture('ui-stream-v1-error').replace('01M62F9N000000000000000000', '01M62F9N000000000000000001');
    await act(async () => { fu.click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(JSON.stringify(calls[1].body.messages)).toContain('orders-api loglarına bak');
    const retry = await vi.waitFor(() => {
      const b = [...sheet()!.querySelectorAll('button')].find(x => x.textContent?.includes('Yeniden dene'));
      if (!b) throw new Error('Yeniden dene yok');
      return b as HTMLButtonElement;
    });
    expect(readPath!()).toBe('/service?name=orders-api'); // ikinci cevap open taşımadı
    await act(async () => { retry.click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(3));
    expect(calls[2].body.messages).toEqual(calls[1].body.messages);
  });

  // v0.10.1725 — "Takımını seç" kartı (operatör onayı, mockup): data-scope
  // no_team + teamPick → kart; seçim karşılama deposuna yazılır ve aynı soru
  // context.userTeam ile; "Kapsamsız devam et" context.unscoped ile yeniden sorulur.
  const TEAM_SCOPE = '{"count":2,"reason":"team","services":["billing-api","orders-api"],"team":"acme-team","unscoped":false}';
  const PICK_SCOPE = '{"count":0,"reason":"no_team","teamPick":true,"unscoped":true}';
  const pickCard = () => vi.waitFor(() => {
    const c = sheet()!.querySelector<HTMLElement>('[data-cosre-teampick]');
    if (!c) throw new Error('kart yok');
    return c;
  });
  const btnIn = (scope: ParentNode, sel: string) => scope.querySelector<HTMLButtonElement>(sel)!;

  it('Takımını seç: satır seç → depo + aynı soru userTeam ile', async () => {
    const names = vi.spyOn(api, 'copilotScopeNames').mockResolvedValue({ names: ['payments', 'orders'], services: [12, 7] });
    v2Body = cosreFixture('ui-stream-v1').replace(TEAM_SCOPE, PICK_SCOPE);
    await render({ defaultOpen: true }, '/');
    await typeAndSend('servislerim nasıl?');
    const card = await pickCard();
    const row = await vi.waitFor(() => {
      const r = card.querySelector<HTMLElement>('[data-item="payments"]');
      if (!r) throw new Error('satır yok');
      return r;
    });
    expect(row.textContent).toContain('12 servis');
    expect(names).toHaveBeenCalled();
    expect(btnIn(card, '[data-teampick-submit]').disabled).toBe(true);
    await act(async () => { row.click(); });
    expect(card.querySelector('[data-item="payments"]')!.hasAttribute('data-picked')).toBe(true);
    v2Body = cosreFixture('ui-stream-v1').replace('01M62F9N000000000000000000', '01M62F9N000000000000000001');
    await act(async () => { btnIn(card, '[data-teampick-submit]').click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(store.get('coremetry.cosre.team')).toBe('payments');
    expect(calls[1].body.context).toMatchObject({ userTeam: 'payments' });
    expect(calls[1].body.context?.unscoped).toBeUndefined();
    expect(calls[1].body.messages).toEqual(calls[0].body.messages);
  });

  it('Takımını seç: servis sekmesi → aynı soru o servisle', async () => {
    vi.spyOn(api, 'copilotScopeNames').mockResolvedValue({ names: ['payments'], services: [12] });
    const names = vi.spyOn(api, 'serviceNames').mockResolvedValue({ names: ['orders-api'], total: 1 } as Awaited<ReturnType<typeof api.serviceNames>>);
    v2Body = cosreFixture('ui-stream-v1').replace(TEAM_SCOPE, PICK_SCOPE);
    await render({ defaultOpen: true }, '/');
    await typeAndSend('servis sağlığı nasıl?');
    const card = await pickCard();
    await act(async () => { btnIn(card, '[data-teampick-kind="service"]').click(); });
    const row = await vi.waitFor(() => {
      const r = card.querySelector<HTMLElement>('[data-item="orders-api"]');
      if (!r) throw new Error('satır yok');
      return r;
    });
    expect(names).toHaveBeenCalled();
    await act(async () => { row.click(); });
    v2Body = cosreFixture('ui-stream-v1').replace('01M62F9N000000000000000000', '01M62F9N000000000000000001');
    await act(async () => { btnIn(card, '[data-teampick-submit]').click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1].body.context).toMatchObject({ service: 'orders-api' });
    expect(calls[1].body.context?.userTeam).toBeUndefined();
    expect(store.has('coremetry.cosre.team')).toBe(false);
  });

  it('Takımını seç: Kapsamsız devam et → aynı soru unscoped bayrağıyla, takım yazılmaz', async () => {
    vi.spyOn(api, 'copilotScopeNames').mockResolvedValue({ names: ['payments'], services: [12] });
    v2Body = cosreFixture('ui-stream-v1').replace(TEAM_SCOPE, PICK_SCOPE);
    await render({ defaultOpen: true }, '/');
    await typeAndSend('ekibimde hata var mı?');
    const card = await pickCard();
    v2Body = cosreFixture('ui-stream-v1').replace('01M62F9N000000000000000000', '01M62F9N000000000000000001');
    await act(async () => { btnIn(card, '[data-teampick-unscoped]').click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1].body.context).toMatchObject({ unscoped: true });
    expect(calls[1].body.context?.userTeam).toBeUndefined();
    expect(store.has('coremetry.cosre.team')).toBe(false);
    expect(calls[1].body.messages).toEqual(calls[0].body.messages);
  });

  // v0.10.2543 — hatayla biten turda kart çizilmez: takım seçmek model / bağlantı hatasını gidermez;
  // "Yeniden dene" ile yan yana iki ayrı çare gibi duruyordu (tarayıcı gezintisinde görüldü).
  it('teamPick işaretli tur hatayla bittiyse kart çizilmez; hata metni neyin düzeltileceğini söyler', async () => {
    v2Body = [
      'data: {"messageId":"m-err","type":"start"}', 'data: {"type":"start-step"}',
      `data: {"data":${PICK_SCOPE},"id":"scope","type":"data-scope"}`,
      'data: {"data":{"class":"unknown","raw":"provider 401: unauthorized"},"id":"error","type":"data-error"}',
      'data: {"errorText":"provider 401: unauthorized","type":"error"}',
      'data: {"type":"finish-step"}', 'data: {"finishReason":"error","type":"finish"}', 'data: [DONE]', '',
    ].join('\n\n');
    await render({ defaultOpen: true }, '/');
    await typeAndSend('servislerim nasıl?');
    await vi.waitFor(() => expect(sheet()!.textContent).toContain('API anahtarı geçersiz'));
    expect(sheet()!.querySelector('[data-cosre-teampick]')).toBeNull();
  });

  it('teamPick işareti yoksa (çapalı soru / kapsamlı) kart çizilmez', async () => {
    await render({ defaultOpen: true }, '/');
    v2Body = cosreFixture('ui-stream-v1');
    await typeAndSend('q');
    await vi.waitFor(() => expect(sheet()!.querySelector('.cm-msg-ai')).not.toBeNull());
    expect(sheet()!.querySelector('[data-cosre-teampick]')).toBeNull();
  });

  // v0.10.1737 — "Endpoint seç" kartı (operatör onayı, mockup): data-pick
  // kind=endpoint → kart; İncele seçilen route'u yeni turda servis + env +
  // pencereyle gönderir; Hepsini özetle aynı soruyu skipEndpointPick ile sorar.
  const PICK = JSON.stringify({ kind: 'endpoint', service: 'orders-api', env: 'prod', rangeS: 3600, total: 14, items: [
    { route: 'POST /v1/orders', rps: 42.1, p95Ms: 1900, errPct: 4.8 },
    { route: '/v1/orders/{id}', rps: 118, p95Ms: 210, errPct: 0.1 },
    { route: '/v1/orders/{id}/status', rps: 9.4, p95Ms: 340, errPct: 0.3 },
    { route: '/v1/orders', rps: 31.7, p95Ms: 480, errPct: 0 },
  ] });
  const withPick = () => cosreFixture('ui-stream-v1').replace(
    `"id":"scope","type":"data-scope"}`, `"id":"scope","type":"data-scope"}\n\ndata: {"data":${PICK},"id":"pick","type":"data-pick"}`);
  const epCard = () => vi.waitFor(() => {
    const c = sheet()!.querySelector<HTMLElement>('[data-cosre-endpointpick]');
    if (!c) throw new Error('kart yok');
    return c;
  });

  // v0.10.2102 (D2) — soru kartı: data-question → ≤3 düğme; tık seçeneğin
  // etiketini yeni turda clarifyOption ile gönderir; sonra kart pasif + seçili.
  const QUESTION = JSON.stringify({ kind: 'source', text: 'Coremetry mi wiki mi?', allowFree: true, options: [
    { id: 'telemetri', label: 'Telemetri' }, { id: 'wiki', label: 'Wiki' },
  ] });
  const withQuestion = () => cosreFixture('ui-stream-v1').replace(
    `"id":"scope","type":"data-scope"}`, `"id":"scope","type":"data-scope"}\n\ndata: {"data":${QUESTION},"id":"question","type":"data-question"}`);

  it('Soru kartı: tık → etiket yeni turda context.clarifyOption ile; eski kart pasif ve seçili', async () => {
    v2Body = withQuestion();
    await render({ defaultOpen: true }, '/');
    await typeAndSend('servis sahipliği kimde');
    const card = await vi.waitFor(() => {
      const c = sheet()!.querySelector<HTMLElement>('[data-cosre-question]');
      if (!c) throw new Error('kart yok');
      return c;
    });
    expect(card.querySelectorAll('[data-question-option]')).toHaveLength(2);
    v2Body = cosreFixture('ui-stream-v1').replace('01M62F9N000000000000000000', '01M62F9N000000000000000001');
    await act(async () => { btnIn(card, '[data-question-option="wiki"]').click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1].body.context).toMatchObject({ clarifyOption: 'wiki' });
    expect(JSON.stringify(calls[1].body.messages)).toContain('Wiki');
    await vi.waitFor(() => {
      const old = sheet()!.querySelector<HTMLElement>('[data-question-option="wiki"]');
      if (!old || !old.hasAttribute('disabled')) throw new Error('kart pasifleşmedi');
      expect(old.getAttribute('aria-pressed')).toBe('true');
    });
    expect(sheet()!.querySelector('[data-question-option="telemetri"]')!.getAttribute('aria-pressed')).toBe('false');
  });

  it('Endpoint seç: kart data-pick yükünden çizilir (4 satır, sütunlar, +N daha, yalnız sapan renkli)', async () => {
    const eps = vi.spyOn(api, 'endpoints');
    v2Body = withPick();
    await render({ defaultOpen: true }, '/');
    await typeAndSend("orders-api'de ne oluyor?");
    const card = await epCard();
    expect(card.querySelectorAll('[data-item]')).toHaveLength(4);
    expect(card.querySelector('[data-eppick-header]')!.textContent).toContain('req/s');
    const first = card.querySelector<HTMLElement>('[data-item="POST /v1/orders"]')!;
    expect(first.hasAttribute('data-picked')).toBe(true);
    expect(first.textContent).toContain('42,1');
    expect(first.textContent).toContain('1,9 sn');
    expect(first.textContent).toContain('%4,8');
    expect(first.querySelectorAll('[data-bad]')).toHaveLength(2);
    expect(card.querySelector('[data-item="/v1/orders"]')!.querySelectorAll('[data-bad]')).toHaveLength(0);
    expect(card.querySelector('[data-eppick-more]')!.textContent).toContain('+10 endpoint daha');
    expect(eps).not.toHaveBeenCalled(); // boş sorgu: katalog çekilmez
  });

  it('Endpoint seç: İncele → seçilen route yeni turda servis + env + pencereyle', async () => {
    v2Body = withPick();
    await render({ defaultOpen: true }, '/');
    await typeAndSend("orders-api'de ne oluyor?");
    const card = await epCard();
    await act(async () => { card.querySelector<HTMLElement>('[data-item="/v1/orders/{id}"]')!.click(); });
    v2Body = cosreFixture('ui-stream-v1').replace('01M62F9N000000000000000000', '01M62F9N000000000000000001');
    await act(async () => { btnIn(card, '[data-eppick-submit]').click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1].body.context).toMatchObject({ service: 'orders-api', env: 'prod', rangeS: 3600, skipEndpointPick: true });
    expect(JSON.stringify(calls[1].body.messages)).toContain('orders-api /v1/orders/{id}');
    expect((calls[1].body.messages as unknown[]).length).toBeGreaterThan((calls[0].body.messages as unknown[]).length);
  });

  it('Endpoint seç: Hepsini özetle → aynı soru skipEndpointPick ile', async () => {
    v2Body = withPick();
    await render({ defaultOpen: true }, '/');
    await typeAndSend("orders-api'de ne oluyor?");
    const card = await epCard();
    v2Body = cosreFixture('ui-stream-v1').replace('01M62F9N000000000000000000', '01M62F9N000000000000000001');
    await act(async () => { btnIn(card, '[data-eppick-summarize]').click(); });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1].body.context).toMatchObject({ skipEndpointPick: true });
    expect(calls[1].body.messages).toEqual(calls[0].body.messages);
  });

  it('Endpoint seç: yazınca arama sunucuda (/api/endpoints search + servis + env)', async () => {
    const eps = vi.spyOn(api, 'endpoints').mockResolvedValue({ rows: [
      { service: 'orders-api', path: '/v1/carts', calls: 7200, errors: 0, errorRate: 0, avgMs: 10, p99Ms: 50, p95Ms: 40 },
    ] } as never);
    v2Body = withPick();
    await render({ defaultOpen: true }, '/');
    await typeAndSend("orders-api'de ne oluyor?");
    const card = await epCard();
    const input = card.querySelector<HTMLInputElement>('input')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'carts');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await vi.waitFor(() => expect(card.querySelector('[data-item="/v1/carts"]')).not.toBeNull());
    expect(eps).toHaveBeenCalledWith(expect.objectContaining({ service: 'orders-api', env: 'prod', search: 'carts' }));
    expect(card.querySelector('[data-item="/v1/carts"]')!.textContent).toContain('2,0');
  });

  it('data-pick yoksa endpoint kartı çizilmez', async () => {
    await render({ defaultOpen: true }, '/');
    v2Body = cosreFixture('ui-stream-v1');
    await typeAndSend('q');
    await vi.waitFor(() => expect(sheet()!.querySelector('.cm-msg-ai')).not.toBeNull());
    expect(sheet()!.querySelector('[data-cosre-endpointpick]')).toBeNull();
  });

  it('akarken Durdur → yarım cevap + not', async () => {
    const gate = sseFetch(cosreFixture('ui-stream-v1-reset'), fr => fr.includes('"delta":"Düzeltilmiş tam metin."'));
    const release = gate.release;
    vi.stubGlobal('fetch', vi.fn(async (u: RequestInfo | URL, init?: RequestInit) => {
      if (String(u).endsWith('/api/cosre/v2/chat')) return gate.fetch(u, init);
      throw new Error('offline');
    }));
    await render({ defaultOpen: true });
    await typeAndSend('q');
    const stopBtn = await vi.waitFor(() => {
      const b = [...sheet()!.querySelectorAll('button')].find(x => x.textContent?.trim() === 'Durdur');
      if (!b) throw new Error('Durdur yok');
      return b;
    });
    await act(async () => { stopBtn.click(); });
    await tick();
    release();
    // v0.10.1656 (B3) — v1 ChatBubble'ın notu (cevap gövdesinin içinde).
    await vi.waitFor(() => expect(sheet()!.querySelector('.cm-msg-ai .cm-msg-note')?.textContent?.trim()).toBe('Durduruldu — bu cevap yarım kaldı.'));
    expect(sheet()!.querySelector('.cm-msg-ai')?.textContent).toContain('Düzeltilmiş tam metin.');
  });

  // v0.10.1655 — v1'den devralınan iki bulgu kapandı: textarea'dan aria-expanded
  // düştü (textbox rolü desteklemez, aria-allowed-attr) ve Service/OperationPicker
  // kutuları placeholder'dan aria-label alır (label-title-only). v1 ve v2 ikisi de
  // ihlalsiz; kendi parçaları designAxe `cosre/ChatV2` 3 hücrede.
  it('axe: v2 ve v1 çekmecesi ihlalsiz (devralınan bulgular kapandı)', async () => {
    await render({ defaultOpen: true }, URL);
    expect(await axeViolations(sheet()!)).toEqual([]);
    await unmount();
    await mount(<CopilotChat defaultOpen />, URL);
    expect(await axeViolations(document.querySelector('[data-tour="cosre-drawer"]')!)).toEqual([]);
  });
});

// v0.10.2459 (operatör 2026-11-22) — panel varsayılan OVERLAY: açılış sayfa
// genişliğine/dolgusuna dokunmaz (#main daraltan kök işaret yok). Docked
// yalnız "Sabitle" ile; tercih izleyici başına localStorage'da.
describe('CoSRE panel overlay varsayılanı (v0.10.2459)', () => {
  const docked = () => document.documentElement.hasAttribute('data-cosre-docked');
  const dockVar = () => document.documentElement.style.getPropertyValue('--cosre-dock-w');
  const dockBtn = () => document.querySelector<HTMLElement>('[data-testid="cosre-dock-toggle"]');

  it('v2: açılış içeriği daraltmaz; Sabitle docked yapar ve hatırlanır', async () => {
    const main = document.createElement('main');
    main.id = 'main';
    document.body.appendChild(main);
    await render({ defaultOpen: true });
    expect(sheet()).not.toBeNull();
    expect(docked()).toBe(false);
    expect(dockVar()).toBe('');
    expect(main.style.marginRight).toBe('');
    expect(main.style.paddingRight).toBe('');
    await act(async () => { dockBtn()!.click(); });
    expect(docked()).toBe(true);
    expect(store.get('coremetry-cosre-docked')).toBe('1');
    await act(async () => { dockBtn()!.click(); });
    expect(docked()).toBe(false);
    expect(store.get('coremetry-cosre-docked')).toBe('0');
  });

  it('v2: kayıtlı tercih "1" ise açılışta docked; kapanınca temizlenir', async () => {
    store.set('coremetry-cosre-docked', '1');
    await render({ defaultOpen: true });
    expect(docked()).toBe(true);
    await unmount();
    expect(docked()).toBe(false);
  });

  it('v1 çekmece: açılış içeriği daraltmaz; Sabitle opt-in', async () => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({ enabled: true, model: 'm', cosreV2: false } as never);
    await mount(<CopilotChat defaultOpen />);
    expect(docked()).toBe(false);
    await act(async () => { dockBtn()!.click(); });
    expect(docked()).toBe(true);
  });
});

// v0.10.2536 (chat audit §5) — bağlam şeridinde aralık / ortam seçicisi:
// v2 kabuğunda uçtan uca istek bağlamı + tam sayfa kipinde şerit.
describe('bağlam şeridi seçicisi (v0.10.2536)', () => {
  const SVC = '/service?name=orders-api&env=env-a&range=3h';
  // 2027-01-02 — aynı öğeler yazma kutusundaki "Soru kapsamı" listesinde.
  const bar = () => document.querySelector<HTMLElement>('[data-question-scope-list]');
  const openBar = async () => { if (!bar()) await act(async () => { document.querySelector<HTMLButtonElement>('[data-question-scope]')!.click(); }); };
  const pickChip = (k: string) => bar()!.querySelector<HTMLButtonElement>(`button[data-ctx-pick="${k}"]`);

  it('aralık seçilir → v2 isteği rangeS + sayfa ikizi; ✕ sonrası ekleme çipi; Temizle seçimi düşürür', async () => {
    await render({ defaultOpen: true }, SVC);
    expect(document.querySelector('[data-question-scope]')!.textContent).toContain('son 3 saat');
    await openBar();
    expect(bar()!.textContent).toContain('Son 3 saat');
    await act(async () => { pickChip('range')!.click(); });
    const item = document.querySelector<HTMLButtonElement>('[role="radiogroup"] [data-range="1h"]')!;
    await act(async () => { item.click(); });
    expect(bar()!.textContent).toContain('Son 1 saat');
    await typeAndSend('neden yavaş?');
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    const ctx = calls[0].body.context!;
    expect(calls[0].url).toBe('/api/cosre/v2/chat');
    expect(ctx.rangeS).toBe(3600);
    expect(ctx.toMs).toBeUndefined();
    expect((ctx.page as { timeRange?: unknown }).timeRange).toEqual({ preset: '1h' });
    expect(ctx.env).toBe('env-a');

    // v0.10.2550 — konuşma başlayınca ekran aralığı "Ekran:" etiketli (tek pencere göstergesi).
    await openBar();
    const x = bar()!.querySelector<HTMLButtonElement>('button[aria-label="Ekran: Son 1 saat bağlamını bu konuşmadan çıkar"]')!;
    await act(async () => { x.click(); });
    expect(bar()!.querySelector('[data-ctx-add][data-ctx-pick="range"]')).not.toBeNull();
    await typeAndSend('ya şimdi?');
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1].body.context!.rangeS).toBeUndefined();

    const clear = [...sheet()!.querySelectorAll('button')].find(b => b.textContent === 'Temizle')!;
    await act(async () => { clear.click(); });
    await openBar();
    expect(bar()!.textContent).toContain('Son 3 saat');
  });

  // v0.10.2550 — tek pencere göstergesi: konuşmanın açık penceresi şeritte ("Konuşma: …"),
  // ayrı "Konuşma bağlamı" satırı yok; ✕ → sonraki istek statePatch clear window taşır.
  it('konuşma penceresi şeritte; ✕ ile düşer, sonraki istek pencereyi durumdan siler', async () => {
    const STATE = 'data: {"data":{"service":"orders-api","env":"env-a","window":{"rangeS":3600,"label":"son 1 saat","explicit":true},"updatedAt":1},"id":"state","type":"data-state"}\n\n';
    v2Body = cosreFixture('ui-stream-v1').replace('data: {"finishReason":"stop","type":"finish"}', STATE + 'data: {"finishReason":"stop","type":"finish"}');
    await render({ defaultOpen: true }, SVC);
    await typeAndSend('neden yavaş?');
    await openBar();
    await vi.waitFor(() => expect(bar()!.textContent).toContain('Konuşma: son 1 saat'));
    expect(bar()!.textContent).toContain('Konuşma kapsamı: orders-api · env-a');
    expect(bar()!.textContent).toContain('Ekran: Son 3 saat');
    expect(document.querySelector('[data-cosre-state]')).toBeNull();
    const x = bar()!.querySelector<HTMLButtonElement>('button[aria-label="Konuşma: son 1 saat bağlamını bu konuşmadan çıkar"]')!;
    await act(async () => { x.click(); });
    expect(bar()!.textContent).not.toContain('Konuşma: son 1 saat');
    await typeAndSend('peki şimdi?');
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[0].body.context!.statePatch).toBeUndefined();
    expect(calls[1].body.context!.statePatch).toEqual({ clear: ['window'] });
    expect(calls[1].body.context!.rangeS).toBe(10800);
  });

  it('tam sayfa kipi: şerit seçici çiplerle çizilir; aralık çıkarılınca "+ Zaman aralığı"', async () => {
    await mount(<CosreChatV2 variant="page" />, '/cosre?range=6h&env=env-b');
    await openBar();
    expect(bar()).not.toBeNull();
    expect(bar()!.textContent).toContain('Son 6 saat');
    expect(bar()!.textContent).toContain('Env: env-b');
    expect(pickChip('range')).not.toBeNull();
    const x = bar()!.querySelector<HTMLButtonElement>('button[aria-label="Son 6 saat bağlamını bu konuşmadan çıkar"]')!;
    await act(async () => { x.click(); });
    expect(bar()!.querySelector('[data-ctx-add][data-ctx-pick="range"]')?.textContent).toContain('Zaman aralığı');
  });
});
