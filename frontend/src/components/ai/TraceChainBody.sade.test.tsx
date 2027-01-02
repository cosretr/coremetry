// @vitest-environment jsdom
//
// TraceChainBody, CoSRE panelinin yeni görünümü (`sade`; operatör onayı 2027-01-02, docs/frontend/mockups/
// cosre-panel-once-sonra.html "Sonra"): ölçülen istek bilgisi ile modelin kararı tek kutuda iki ayrı bölüm.
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { TraceEvidenceView } from '@/lib/types';
import { setUserLang } from '@/lib/i18n';
import type { ChatTurn } from '@/lib/types';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChatBubble, ChatBubbleSlotsContext } from './ChatBubble';

import { TraceChainBody } from './TraceChainBody';

const TRACE = '0af7651916cd43dd8448eb211c80319c';
const FAIL = {
  style: 'zincir', spans: 8, totalSpans: 8, logRows: 1, logState: 'rows', oracleRows: 0,
  identity: { operation: 'Transfer', functionCodes: ['F1'], channelCodes: ['C1'], errorMsg: 'rc=-3', failed: true, http: 503, durMs: 1150, env: 'int' },
  flow: [{ spanId: 'a', from: 'web', to: 'core', op: 'POST /x', result: 'HTTP 503', failed: true, durMs: 1150, errOrigin: true }],
  origin: { service: 'core' }, logsReviewed: { total: 1, sent: 1 },
  logIndex: [{ id: 'L1', tsNs: 1, service: 'web', level: 'ERROR', key: 'tls fail' }],
} as unknown as TraceEvidenceView;
const OK = {
  ...FAIL, logRows: 0, logState: 'none', logIndex: [], logsReviewed: undefined,
  identity: { operation: 'Pay', failed: false, http: 200, durMs: 471, env: 'int' },
  flow: [{ spanId: 'b', from: 'pay', to: 'screening', op: 'Screen', result: 'hata', failed: true, durMs: 31, errOrigin: true }],
  chain: [{ spanId: 'b', service: 'pay', call: 'Screen', error: 'DECLINE: match', failed: true, durMs: 31 }],
  origin: { service: 'screening' },
} as unknown as TraceEvidenceView;
const TEXT = `Bağımlılık hatası
KARAR: web, core çağrısında durdu.
LOGLAR: TLS hatası var.
Sonraki adım:
- core bağlantısını kontrol edin.`;

let host: HTMLDivElement;
let root: Root;
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  setUserLang('tr');
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
});
afterEach(() => { act(() => root.unmount()); host.remove(); });

const draw = (text: string, view: TraceEvidenceView | null, busy = false, sade = true) => act(() => root.render(
  <MemoryRouter><TraceChainBody text={text} busy={busy} view={view} traceId={TRACE} sade={sade} /></MemoryRouter>));
const q = (s: string) => host.querySelector<HTMLElement>(s);

describe('TraceChainBody sade', () => {
  it('ölçülen değerler AI bölümünün dışında; tür ve metin AI bölümünde', () => {
    draw(TEXT, FAIL);
    const facts = q('[data-tc-facts]')!, ai = q('[data-tc-verdict]')!;
    expect(facts.contains(q('[data-ai-generated]'))).toBe(false);
    expect(ai.contains(facts)).toBe(false);
    expect(q('[data-tc-fact="request"]')!.textContent).toBe('Transfer · fonksiyon F1 · kanal C1');
    expect(q('[data-tc-fact="result"]')!.textContent).toBe('HTTP 503 · 1.15 s · int');
    expect(q('[data-tc-fact="error"]')!.textContent).toBe('core · rc=-3');
    expect(ai.querySelector('[data-tc-label]')!.textContent).toBe('Bağımlılık hatası');
    expect(ai.querySelector('[data-ai-generated]')!.textContent).toBe('AI üretimi');
    expect(ai.textContent).toContain('core çağrısında durdu');
    // cevap bu kutudan okunmaya başlar (answerStartOf)
    const box = host.querySelectorAll('.cx-verdict');
    expect(box).toHaveLength(1);
    expect(box[0].contains(facts) && box[0].contains(ai)).toBe(true);
    expect(q('[data-tc-footer]')!.textContent).toContain('sunucu verisi');
  });

  it('cevap yarım kalırsa log bölümü boş durmaz: okunan satırlar, hatalar önce', () => {
    const many = { ...FAIL, logRows: 3, logsReviewed: { total: 3, sent: 3 }, logIndex: [
      { id: 'L1', tsNs: 1, service: 'web', level: 'INFO', key: 'istek alındı' },
      { id: 'L2', tsNs: 2, service: 'web', level: 'INFO', key: 'çağrı başladı' },
      { id: 'L3', tsNs: 3, service: 'core', level: 'ERROR', key: 'tls fail' }] } as unknown as TraceEvidenceView;
    const cut = 'Başarılı\nKARAR: web, istek akışı sırasında';
    draw(cut, many, true);
    expect(q('[data-tc-logsunwritten]')).toBeNull(); // yazılırken değil
    draw(cut, many);
    expect(q('[data-tc-logsunwritten]')!.textContent).toContain('Log yorumu yazılmadı');
    const rows = [...host.querySelectorAll('[data-tc-decrow]')].map(r => r.textContent);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toContain('tls fail');
    expect(rows[1]).toContain('istek alındı');
    expect(q('[data-tc-logs]')!.textContent).not.toContain('hepsi incelendi');
    draw(TEXT, many); // yorum yazıldıysa eski hâl
    expect(q('[data-tc-logsunwritten]')).toBeNull();
    expect(q('[data-tc-logs]')!.textContent).toContain('hepsi incelendi');
  });

  it('başarılı istekte "Yan hata"; "hatanın kaynağı" hiçbir yerde yok', () => {
    draw(TEXT.replace('Bağımlılık hatası', 'Başarılı'), OK);
    expect(q('[data-tc-fact="sideError"]')!.textContent).toBe('screening · DECLINE: match');
    expect(q('[data-tc-facts]')!.textContent).toContain('Yan hata');
    expect(q('[data-tc-origin]')!.textContent).toBe('yan hata');
    expect(host.textContent).not.toContain('hatanın kaynağı');
  });

  it('Hata satırı "Ne oldu" çizgisiyle aynı servisi yazar; çıplak 503 yinelenmez', () => {
    draw(TEXT, { ...FAIL, origin: { service: 'web' }, identity: { ...FAIL.identity!, errorMsg: '503' } } as TraceEvidenceView);
    expect(q('[data-tc-fact="error"]')!.textContent).toBe('core');
  });

  it('metin gelmeden: istek bilgisi, başlık ve bekleme yazısı var, kutu boş değil', () => {
    draw('', FAIL, true);
    expect(q('[data-tc-fact="result"]')).not.toBeNull();
    expect(q('[data-tc-verdict]')!.textContent).toContain('Karar');
    expect(q('[data-tc-verdict]')!.textContent).toContain('AI yazıyor');
    expect(q('[data-tc-label]')).toBeNull();
    expect(q('[data-ai-generated]')).toBeNull();
    expect(q('[data-tc-flow]')).not.toBeNull();
  });

  it('model düşünce otomatik özet AI diye işaretlenmez', () => {
    draw('LOGLAR: TLS hatası var.', { ...FAIL, fallback: 'Hata kaynağı: core.' } as TraceEvidenceView);
    const ai = q('[data-tc-verdict]')!;
    expect(ai.textContent).toContain('Hata kaynağı: core.');
    expect(ai.querySelector('[data-tc-fallback]')!.textContent).toBe('Otomatik özet, AI yazmadı');
    expect(q('[data-ai-generated]')).toBeNull();
    expect(q('[data-tc-footer]')!.textContent).toMatch(/^Log özeti AI üretimi/);
  });

  it('kimlik verisi yokken boş satır bölümü çizilmez, karar çizilir', () => {
    draw(TEXT, { ...FAIL, identity: undefined } as TraceEvidenceView);
    expect(q('[data-tc-facts]')).toBeNull();
    expect(q('[data-tc-verdict]')!.textContent).toContain('core çağrısında durdu');
  });

  it('kanıt başlığı sayıları yazar; adımlar numaralı; loglar bağlantısı durur', () => {
    draw(TEXT, FAIL);
    expect(q('[data-tc-details] summary')!.textContent).toContain('8 span · 1 log satırı');
    expect(q('[data-tc-next] ol')!.children).toHaveLength(1);
    expect(q('[data-tc-logs] a')!.getAttribute('href')).toContain('tab=logs');
    draw(TEXT, OK);
    expect(q('[data-tc-details] summary')!.textContent).toContain('log yok');
  });

  it('"Yan hata" kararı sunucunun ölçtüğü sonuçtan; cevabın tür etiketi değiştirmez', () => {
    draw(TEXT.replace('Bağımlılık hatası', 'Başarılı'), FAIL); // sunucu: failed, HTTP 503
    expect(q('[data-tc-fact="error"]')).not.toBeNull();
    expect(q('[data-tc-fact="sideError"]')).toBeNull();
    expect(q('[data-tc-origin]')!.textContent).toBe('hatanın kaynağı');
    const grpcOk = { ...OK, identity: { operation: 'Pay', failed: false, errorMsg: 'DECLINE', durMs: 471 } } as unknown as TraceEvidenceView;
    for (const [text, busy] of [['', true], [TEXT, false], [TEXT.replace('Bağımlılık hatası', 'Belirsiz'), false]] as const) {
      draw(text, grpcOk, busy);
      expect(q('[data-tc-fact="sideError"]')).not.toBeNull();
      expect(q('[data-tc-origin]')!.textContent).toBe('yan hata');
    }
    draw(TEXT, { ...OK, identity: { failed: false, http: 404 } } as unknown as TraceEvidenceView);
    expect(q('[data-tc-fact="error"]')).not.toBeNull();
  });

  it('HTTP kodu kırmızı değilse başarısız isteğin hata kodu kırmızı; başarılıda hiçbiri', () => {
    const bad = () => [...host.querySelectorAll('[data-tc-facts] .is-bad')].map(e => e.textContent);
    draw(TEXT, FAIL);
    expect(bad()).toEqual(['HTTP 503']);
    draw(TEXT, { ...FAIL, identity: { failed: true, errorCode: 'ORA-1', errorMsg: 'dolu', durMs: 5 } } as unknown as TraceEvidenceView);
    expect(bad()).toEqual(['ORA-1']);
    draw(TEXT, { ...FAIL, identity: { failed: true, errorMsg: 'dolu', durMs: 5 } } as unknown as TraceEvidenceView);
    expect(bad()).toEqual(['dolu']);
    draw(TEXT, OK);
    expect(bad()).toEqual([]);
  });

  it('bekleme yerinin yüksekliği metin akarken ve bitince de ayrılı; baştan bitmiş cevapta yok', () => {
    draw('', FAIL, true);
    expect(q('[data-tc-verdict] .cosre-tr__wait')!.textContent).toContain('AI yazıyor');
    draw('Bağımlılık hatası\nKARAR: web', FAIL, true);
    expect(q('.cosre-tr__wait [data-tc-para]')).not.toBeNull();
    draw(TEXT, FAIL);
    expect(q('.cosre-tr__wait [data-tc-para]')).not.toBeNull();
    act(() => root.render(null));
    draw(TEXT, FAIL);
    expect(q('.cosre-tr__wait')).toBeNull();
  });

  it('metin de yedek özet de yoksa Karar bunu söyler, AI etiketi yok', () => {
    draw('', { ...FAIL, fallback: '' } as TraceEvidenceView);
    expect(q('[data-tc-verdict]')!.textContent).toContain('AI karar yazmadı');
    expect(q('[data-ai-generated]')).toBeNull();
    expect(q('[data-tc-footer]')!.textContent).not.toContain('Log özeti AI üretimi');
  });

  it('sade verilmezse eski görünüm aynen durur', () => {
    draw(TEXT, FAIL, false, false);
    expect(q('[data-tc-identity]')).not.toBeNull();
    expect(q('[data-tc-facts]')).toBeNull();
    expect(q('[data-tc-next] ul')).not.toBeNull();
  });
});

describe('ChatBubble sade (CoSRE paneli)', () => {
  const view = { ...FAIL, fallback: 'yedek' };
  const bubble = (t: Partial<ChatTurn>, sade = true) => act(() => root.render(
    <QueryClientProvider client={new QueryClient()}><MemoryRouter>
      <ChatBubbleSlotsContext.Provider value={sade ? { sade: true } : {}}>
        <ChatBubble turn={{ role: 'assistant', text: '', explain: { kind: 'trace', id: TRACE, title: 't' }, blocks: [{ type: 'trace_evidence', payload: view }], ...t } as unknown as ChatTurn} />
      </ChatBubbleSlotsContext.Provider>
    </MemoryRouter></QueryClientProvider>));

  it('ilk kelime gelmeden ölçülen değerler çizilir, kutu boş değil; yuvasız (v1) eski bekleme', () => {
    bubble({ pending: true });
    expect(q('[data-tc-facts]')!.textContent).toContain('HTTP 503');
    expect(q('[data-tc-verdict]')!.textContent).toContain('AI yazıyor');
    bubble({ pending: true }, false);
    expect(q('[data-tc-facts]')).toBeNull();
    expect(q('.cm-wait-center')).not.toBeNull();
  });

  it('metin hiç gelmeden durunca ya da hata alınca kutu silinmez; otomatik özet, not ve eylemler durur', () => {
    const one = { label: "Trace'i aç", href: `/trace?id=${TRACE}` };
    bubble({ pending: true });
    bubble({ stopped: true, links: [one] });
    expect(q('[data-tc-facts]')!.textContent).toContain('HTTP 503');
    expect(q('[data-tc-flow]')).not.toBeNull();
    expect(q('[data-tc-verdict]')!.textContent).toContain('yedek');
    expect(q('[data-tc-fallback]')!.textContent).toBe('Otomatik özet, AI yazmadı');
    expect(host.textContent).toContain('Durduruldu');
    expect(host.textContent).not.toContain('⏹');
    expect(q('.cm-msg-open')!.getAttribute('href')).toBe(one.href);
    expect(q('[aria-label="Cevabı kopyala"]')).toBeNull();
    bubble({ error: 'model zaman aşımı' });
    expect(q('[data-tc-facts]')!.textContent).toContain('HTTP 503');
    expect(q('[data-tc-verdict]')!.textContent).toContain('yedek');
    expect(host.textContent).toContain('model zaman aşımı');
  });

  it('kanıt gelmeden durdurulan açıklama boş kalmaz', () => {
    bubble({ stopped: true, blocks: [] });
    expect(host.textContent).toContain('Durduruldu');
  });

  it('bitince tek bağlantı eylem satırında aynı adresle; birden çok bağlantı eski satırında', () => {
    const one = { label: "Trace'i aç", href: `/trace?id=${TRACE}` };
    bubble({ text: TEXT, links: [one] });
    expect(q('[role="toolbar"] a.cm-msg-open')!.getAttribute('href')).toBe(one.href);
    expect(q('.cm-msg-ai__who')).toBeNull();
    expect(host.querySelectorAll('[data-ai-generated]')).toHaveLength(1);
    bubble({ text: TEXT, links: [one, { label: 'Loglar', href: '/logs?service=web' }] });
    expect(q('.cm-msg-open')).toBeNull();
    expect(host.querySelectorAll('.ai-links a')).toHaveLength(2);
  });
});
