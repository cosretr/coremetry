// @vitest-environment jsdom
//
// resilience.test — v0.10.2533 (chat-improvement dilim 7). Sohbet arayüzünün
// eksik durumları, GERÇEK AI SDK (createCosreChat + sahte fetch) üstünden:
//   • akış ortasında kopma → kopma cümlesi + Yeniden dene (otomatik gönderim yok)
//   • çevrimdışı → çevrimdışı cümlesi + Yeniden dene; çevrimdışı notu
//   • tanınmayan hata → genel cümle, ham metin yalnız ayrıntı ipucunda
//   • hatasız ama metinsiz tur → boş balon yerine not + Yeniden üret
//   • tavan durması (tur / çağrı / bağlam bütçesi) → "Devam et" çipi
//   • kayıt hatası → engellemeyen uyarı + Yeniden kaydet
// Her biri axe denetiminden geçer.
import { describe, it, expect, vi, afterEach, beforeAll, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { expectNoAxeViolations } from '@/test/axe';
import { sseFetch } from '@/test/cosreSse';
import { createCosreChat, type CosreChatCore } from '@/lib/cosre/useCosreChat';
import { setUserLang } from '@/lib/i18n';
import { MessageList, type MessageListProps } from './MessageList';
import { ChatNotices } from './ChatNotices';

beforeEach(() => {
  const mem = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => { mem.set(k, String(v)); }, removeItem: (k: string) => { mem.delete(k); } });
  setUserLang('tr');
});
afterEach(() => { setUserLang(null); vi.unstubAllGlobals(); vi.restoreAllMocks(); });

let host: HTMLDivElement | null = null;
let root: Root | null = null;
beforeAll(() => { (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true; });
afterEach(async () => {
  await act(async () => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
});

async function render(node: React.ReactNode) {
  if (!host) {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
  }
  await act(async () => { root!.render(<MemoryRouter>{node}</MemoryRouter>); });
  return host!;
}

function drawList(core: CosreChatCore, extra: Partial<MessageListProps> = {}) {
  return render(<MessageList messages={core.chat.messages} visibleParts={core.visibleParts}
    status={core.chat.status as MessageListProps['status']} error={core.chat.error} {...extra} />);
}

const frames = (...fs: object[]) => fs.map(f => `data: ${JSON.stringify(f)}`).join('\n\n') + '\n\ndata: [DONE]\n\n';

/** Akış birkaç çerçeveden sonra ağ hatasıyla kopar (tarayıcının TypeError'ı). */
function droppingFetch(body: string, afterFrames: number) {
  let calls = 0;
  const fetch = (async () => {
    calls++;
    return new Response(new ReadableStream<Uint8Array>({
      async start(c) {
        const enc = new TextEncoder();
        body.split('\n\n').filter(Boolean).slice(0, afterFrames).forEach(f => c.enqueue(enc.encode(`${f}\n\n`)));
        // Kuyruktaki çerçeveler okunsun diye kopma bir sonraki makro görevde.
        await new Promise(r => setTimeout(r, 20));
        c.error(new TypeError('network error'));
      },
    }), { headers: { 'content-type': 'text/event-stream', 'x-vercel-ai-ui-message-stream': 'v1' } });
  }) as typeof globalThis.fetch;
  return { fetch, calls: () => calls };
}

const visibleText = (el: Element) => {
  const c = el.cloneNode(true) as Element;
  c.querySelectorAll('[aria-label]').forEach(n => n.removeAttribute('aria-label'));
  return c.textContent ?? '';
};

const START = { type: 'start', messageId: 'm-a1' };
const TEXT = (d: string) => [{ type: 'text-start', id: 't1' }, { type: 'text-delta', id: 't1', delta: d }, { type: 'text-end', id: 't1' }];
const STOP = (reason: string) => ({ type: 'data-stop', id: 'stop', data: { calls: 6, elapsed_ms: 20000, reason, rounds: 3 } });
const FINISH = { type: 'finish' };

describe('sohbet dayanıklılığı (dilim 7)', () => {
  it('akış ortasında kopma: yarım metin kalır, kopma cümlesi + Yeniden dene; kendiliğinden yeniden gönderilmez', async () => {
    const f = droppingFetch(frames(START, { type: 'start-step' }, ...TEXT('Yarım kalan taslak'), FINISH), 4);
    const core = createCosreChat({ fetch: f.fetch });
    await core.chat.sendMessage({ text: 'q' });
    expect(core.chat.status).toBe('error');
    const onRetry = vi.fn();
    const el = await drawList(core, { onRetry });
    expect(el.textContent).toContain('Yarım kalan taslak');
    const fail = el.querySelector('[data-cosre-failure]')!;
    expect(fail.getAttribute('data-cosre-failure')).toBe('disconnect');
    expect(fail.textContent).toContain('Sunucuyla bağlantı koptu');
    expect(visibleText(el)).not.toContain('network error'); // ham metin yalnız ipucunda
    expect(el.querySelector('[data-testid="cosre-failure-detail"]')?.getAttribute('aria-label')).toContain('network error');
    expect(f.calls()).toBe(1);
    const retry = [...el.querySelectorAll('button')].find(b => b.textContent?.includes('Yeniden dene'))!;
    await act(async () => { retry.click(); });
    expect(onRetry).toHaveBeenCalledTimes(1);
    await expectNoAxeViolations(el);
  });

  it('sunucu "closed" sınıfı da kopma sayılır', async () => {
    const body = frames(START, ...TEXT('Önceki taslak'),
      { type: 'data-error', id: 'error', data: { class: 'closed', raw: 'stream closed before completion' } },
      { type: 'error', errorText: 'stream closed before completion' }, { type: 'finish', finishReason: 'error' });
    const core = createCosreChat({ fetch: sseFetch(body).fetch });
    await core.chat.sendMessage({ text: 'q' });
    const el = await drawList(core, { onRetry: () => {} });
    expect(el.querySelector('[data-cosre-failure]')?.getAttribute('data-cosre-failure')).toBe('disconnect');
  });

  it('çevrimdışı: istek hiç gitmeden düşer → çevrimdışı cümlesi + Yeniden dene; uyarı notu', async () => {
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    const fetch = (async () => { throw new TypeError('Failed to fetch'); }) as typeof globalThis.fetch;
    const core = createCosreChat({ fetch });
    await core.chat.sendMessage({ text: 'q' });
    const onRetry = vi.fn();
    const el = await render(<>
      <MessageList messages={core.chat.messages} visibleParts={core.visibleParts} status="error" error={core.chat.error} onRetry={onRetry} />
      <ChatNotices online={false} saveFailed={false} onRetrySave={() => {}} />
    </>);
    const fail = el.querySelector('[data-cosre-failure]')!;
    expect(fail.getAttribute('data-cosre-failure')).toBe('offline');
    expect(fail.textContent).toContain('çevrimdışı');
    expect(visibleText(el)).not.toContain('Failed to fetch');
    expect(el.querySelector('[data-cosre-offline]')?.textContent).toContain('Çevrimdışısınız');
    const retry = [...el.querySelectorAll('button')].find(b => b.textContent?.includes('Yeniden dene'))!;
    await act(async () => { retry.click(); });
    expect(onRetry).toHaveBeenCalledTimes(1);
    await expectNoAxeViolations(el);
  });

  it('tanınmayan hata: genel cümle, ham metin basılmaz', async () => {
    const body = frames(START, { type: 'error', errorText: 'internal: unexpected token at offset 12' }, { type: 'finish', finishReason: 'error' });
    const core = createCosreChat({ fetch: sseFetch(body).fetch });
    await core.chat.sendMessage({ text: 'q' });
    const el = await drawList(core, { onRetry: () => {} });
    expect(el.textContent).toContain('CoSRE bu cevabı tamamlayamadı');
    expect(visibleText(el)).not.toContain('unexpected token');
    await expectNoAxeViolations(el);
  });

  it('hatasız ama metinsiz tur: boş balon yerine not + Yeniden üret', async () => {
    const core = createCosreChat({ fetch: sseFetch(frames(START, { type: 'start-step' }, { type: 'finish-step' }, FINISH)).fetch });
    await core.chat.sendMessage({ text: 'q' });
    expect(core.chat.status).toBe('ready');
    const onRegenerate = vi.fn();
    const el = await drawList(core, { onRegenerate });
    const note = el.querySelector('[data-cosre-empty]')!;
    expect(note.textContent).toContain('CoSRE bu soruya metin üretmedi');
    await act(async () => { note.querySelector<HTMLButtonElement>('[data-cosre-regenerate]')!.click(); });
    expect(onRegenerate).toHaveBeenCalledWith('m-a1');
    expect(el.querySelector('[role="alert"]')).toBeNull();
    await expectNoAxeViolations(el);
  });

  it('metinli turda boş tur notu yok; sunucunun dürüst cümlesi metin olarak çizilir', async () => {
    const core = createCosreChat({ fetch: sseFetch(frames(START, ...TEXT('Model bu soruya cevap üretemedi.'), FINISH)).fetch });
    await core.chat.sendMessage({ text: 'q' });
    const el = await drawList(core);
    expect(el.querySelector('[data-cosre-empty]')).toBeNull();
    expect(el.textContent).toContain('Model bu soruya cevap üretemedi.');
  });

  it.each(['round_cap', 'call_cap', 'token_budget'])('tavan durması (%s): "Devam et" takip sorusunu gönderir', async reason => {
    const core = createCosreChat({ fetch: sseFetch(frames(START, ...TEXT('Bulunanlar şunlar.'), STOP(reason), FINISH)).fetch });
    await core.chat.sendMessage({ text: 'q' });
    const onAsk = vi.fn();
    const el = await drawList(core, { onAsk });
    const chip = el.querySelector('[data-cosre-continue] button')!;
    expect(chip.textContent).toContain('Devam et');
    await act(async () => { (chip as HTMLButtonElement).click(); });
    expect(onAsk).toHaveBeenCalledWith('Kaldığın yerden devam et');
    await expectNoAxeViolations(el);
  });

  it.each(['stop', 'deadline', 'cancelled'])('tavan dışı durma (%s): "Devam et" yok', async reason => {
    const core = createCosreChat({ fetch: sseFetch(frames(START, ...TEXT('Cevap.'), STOP(reason), FINISH)).fetch });
    await core.chat.sendMessage({ text: 'q' });
    const el = await drawList(core, { onAsk: () => {} });
    expect(el.querySelector('[data-cosre-continue]')).toBeNull();
  });

  it('"Devam et" yalnız son, bitmiş cevapta (akarken yok)', async () => {
    const core = createCosreChat({ fetch: sseFetch(frames(START, ...TEXT('Bulunanlar.'), STOP('call_cap'), FINISH)).fetch });
    await core.chat.sendMessage({ text: 'q' });
    const el = await drawList(core, { onAsk: () => {}, status: 'streaming' });
    expect(el.querySelector('[data-cosre-continue]')).toBeNull();
  });

  it('kayıt hatası: engellemeyen uyarı + Yeniden kaydet', async () => {
    const onRetrySave = vi.fn();
    const el = await render(<ChatNotices online saveFailed onRetrySave={onRetrySave} />);
    const box = el.querySelector('[data-cosre-save-failed]')!;
    expect(box.textContent).toContain('Konuşma kaydedilemedi');
    await act(async () => { box.querySelector('button')!.click(); });
    expect(onRetrySave).toHaveBeenCalledTimes(1);
    await expectNoAxeViolations(el);
    const quiet = await render(<ChatNotices online saveFailed={false} onRetrySave={() => {}} />);
    expect(quiet.querySelector('[data-cosre-notices]')).toBeNull();
  });
});
