// TraceChainBody.test.tsx — v0.10.2511 (operatör onaylı düzen): İSTEK KİMLİĞİ
// (kod) → mavi KARAR (model, TÜR hapı) → NE OLDU (kod) → LOGLAR NE DİYOR
// (model özeti + kimlikle seçilen satır, veriden basılır) → Sonraki adım →
// KAPALI "Kanıt ve teknik ayrıntı" → dipnot.
import { describe, it, expect } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { TraceChainBody } from './TraceChainBody';
import { formatTraceClock } from '@/lib/traceAiContext';
import { parseTraceChain, resolveTraceLogRefs, traceIdentityRows, traceShowSlowest } from '@/lib/traceChain';
import type { TraceEvidenceView } from '@/lib/types';

const T = '4bf92f3577b34da6a3ce929d0e0e4736';
const TS = Date.UTC(2026, 10, 30, 9, 11, 19, 204) * 1e6;
const C1 = formatTraceClock(TS)!.time;

const VIEW: TraceEvidenceView = {
  style: 'zincir', spans: 3, totalSpans: 3, logRows: 4, logState: 'rows', oracleRows: 1, rootMs: 60,
  fallback: 'Hata kaynağı: orders-bff · POST payments-api → /charge — HTTP 400.',
  identity: { operation: 'Sipariş Oluşturma', otherOps: 2, functionCodes: ['FN1024'], channelCodes: ['MOB'], errorCode: 'PAY-401', errorMsg: 'amount must be positive', failed: true, http: 400, durMs: 60, env: 'prod', endpoint: 'POST /orders', service: 'orders-bff', version: '1.4.2' },
  flow: [
    { spanId: 'a1', to: 'orders-bff', op: 'POST /orders', result: 'HTTP 400', failed: true, durMs: 60 },
    { spanId: 'a3', from: 'orders-bff', to: 'payments-api', op: 'POST /charge', result: 'HTTP 400', failed: true, durMs: 30, errOrigin: true },
  ],
  slowest: { spanId: 'a9', from: 'orders-bff', op: 'SELECT orders', result: 'OK', failed: false, durMs: 4, sharePct: 7 },
  chain: [
    { spanId: 'a3', service: 'orders-bff', kind: 'CLIENT', call: 'POST payments-api → /charge', status: 400, error: 'ValidationException: amount must be positive', failed: true, durMs: 30 },
    { spanId: 'a1', service: 'orders-bff', kind: 'SERVER', call: 'POST /orders', status: 400, failed: true, durMs: 60 },
  ],
  origin: { service: 'payments-api', pod: 'payments-api-7d9f' },
  logIndex: [
    { id: 'L1', tsNs: TS, service: 'payments-api', level: 'WARN', key: 'amount must be positive' },
    { id: 'L2', tsNs: TS + 8e6, service: 'orders-bff', level: 'ERROR', key: 'charge rejected by payments-api: HTTP 400' },
    { id: 'L3', tsNs: TS - 30e6, service: 'orders-bff', level: 'INFO', key: 'order request received' },
  ],
  logsReviewed: { total: 4, sent: 4 },
  oracle: [{ tsNs: TS, operation: 'ORDER_CREATE', errorCode: 'E-100', message: 'validation' }],
  fields: [{ k: 'requestId', v: 'r-1001' }],
  frame: { exType: 'ValidationException', frame: 'com.example.orders.Charge.run(Charge.java:42)' },
};

const TEXT = `Business hata
KARAR: Sipariş Oluşturma işlemi (fonksiyon kodu FN1024, kanal MOB) 60 ms içinde HTTP 400 ile bitti.

Bu bir arıza değil, business hata.
LOGLAR: 4 satır tek akışı gösteriyor; 2'si olağan kayıt.
Belirleyici satır: L1, L99
Sonraki adım:
- MOB kanalında tutar alanına bakın.
- orders-bff'de sıfır tutarı reddedin.
- üçüncü madde atılır.`;

const html = (text: string, view: TraceEvidenceView | null, busy = false) => renderToStaticMarkup(
  <MemoryRouter><TraceChainBody text={text} busy={busy} view={view} traceId={T} /></MemoryRouter>,
);

describe('TraceChainBody', () => {
  it('onaylı sıra: kimlik → mavi KARAR → ne oldu → loglar → sonraki adım → kapalı ayrıntı → dipnot', () => {
    const h = html(TEXT, VIEW);
    const order = ['data-tc-identity', 'data-tc-verdict', 'data-tc-flow', 'data-tc-logs', 'data-tc-next', 'data-tc-details', 'data-tc-footer'].map(a => h.indexOf(a));
    expect(order.every(i => i >= 0)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
    expect(h).toMatch(/<div class="cx-verdict" data-tc-verdict="">/); // mavi kutu (bölümlü kartın sınıfı)
    expect(h).toMatch(/data-tc-verdict=""><span class="cx-verdict-k">Verdict<\/span><span class="chip" data-tc-label=""><b>Business error<\/b>/);
    expect(h).toMatch(/<details class="cm-md-details" data-tc-details="">/); // open yok
  });

  it('İSTEK KİMLİĞİ veriden: operasyon (+N), fonksiyon, kanal, hata kodu + mesaj, sonuç', () => {
    const h = html('', VIEW);
    expect(h).toContain('Sipariş Oluşturma');
    expect(h).toContain('(+2)');
    expect(h).toMatch(/data-tc-id="function"><span class="mono ">FN1024/);
    expect(h).toMatch(/data-tc-id="channel"><span class="mono ">MOB/);
    expect(h).toContain('PAY-401</span> · amount must be positive');
    // Yalnız durum kodu vurgulu; süre ve ortam nötr (tüm satır kırmızı okunmasın).
    expect(h).toMatch(/data-tc-id="result"><span class="[^"]*">HTTP 400<\/span> · 60 ms · prod<\/span>/);
    expect(h).toContain('Request identity');
  });

  it('NE OLDU: çağıran → çağrılan, kaynak işaretli, en yavaş adım yalnız koşulda', () => {
    const h = html(TEXT, VIEW);
    expect(h).toContain('<b>client</b> → <b>orders-bff</b>');
    expect(h).toMatch(/data-tc-origin="">error source<\/span> <b>orders-bff<\/b> → <b>payments-api<\/b>/);
    expect(h).not.toContain('data-tc-slowest'); // Business hata + pay %7
    expect(html(TEXT.replace('Business hata', 'Yavaşlık'), VIEW)).toContain('data-tc-slowest');
  });

  it('belirleyici log satırı VERİDEN basılır; bilinmeyen kimlik atılır; model metni yeniden yazılmaz', () => {
    const h = html(TEXT, VIEW);
    const dec = h.slice(h.indexOf('data-tc-decisive'), h.indexOf('</ul>', h.indexOf('data-tc-decisive')));
    expect(dec).toContain(C1);
    expect(dec).toContain('payments-api');
    expect(dec).toContain('amount must be positive');
    expect(dec).not.toContain('L99');
    expect((dec.match(/<li>/g) ?? []).length).toBe(1);
    expect(h).toContain('All 4 log lines reviewed');
  });

  it('kapalı ayrıntı teknik blokları taşır (zincir, tüm loglar, stack, iş verisi, Oracle, pod, giriş, sayım)', () => {
    const h = html(TEXT, VIEW);
    const det = h.slice(h.indexOf('data-tc-details'));
    for (const s of ['data-tn-chain', 'data-tc-alllogs', 'order request received', 'Charge.java:42', 'r-1001', 'E-100', 'payments-api-7d9f', 'POST /orders · orders-bff 1.4.2', '3 / 3 spans']) {
      expect(det).toContain(s);
    }
    expect(h.indexOf('data-tn-chain')).toBeGreaterThan(h.indexOf('data-tc-details'));
  });

  it('kısmi / yok: yalnız değeri olan satırlar; kimlik yoksa blok çizilmez', () => {
    const partial = html(TEXT, { ...VIEW, identity: { failed: false, channelCodes: ['IVR'] } });
    expect(partial).toContain('data-tc-id="channel"');
    expect(partial).not.toContain('data-tc-id="function"');
    expect(partial).not.toContain('data-tc-id="operation"');
    expect(html(TEXT, { ...VIEW, identity: undefined })).not.toContain('data-tc-identity');
    expect(html(TEXT, null)).toContain('data-tc-verdict');
  });

});

describe('traceChain', () => {
  it('ayrıştırıcı: iki paragraf, kimlikler, iki madde', () => {
    const c = parseTraceChain(TEXT);
    expect(c.label).toBe('Business hata');
    expect(c.paras).toHaveLength(2);
    expect(c.logRefs).toEqual(['L1', 'L99']);
    expect(c.next).toEqual(['MOB kanalında tutar alanına bakın.', "orders-bff'de sıfır tutarı reddedin."]);
    expect(parseTraceChain('Belirsiz\nsadece metin').paras).toEqual(['sadece metin']);
  });
  it('kimlik çözümü bilinmeyeni atar, çökmez', () => {
    expect(resolveTraceLogRefs(VIEW, ['L2', 'L9', 'L2']).map(l => l.id)).toEqual(['L2']);
    expect(resolveTraceLogRefs(null, ['L1'])).toEqual([]);
  });
  it('kimlik satırları ve en yavaş adım kuralı', () => {
    expect(traceIdentityRows(VIEW, ms => `${ms} ms`).map(r => r.key)).toEqual(['operation', 'function', 'channel', 'error', 'result']);
    expect(traceShowSlowest(VIEW, 'Business hata')).toBeNull();
    expect(traceShowSlowest({ ...VIEW, slowest: { ...VIEW.slowest!, sharePct: 60 } }, 'Business hata')).not.toBeNull();
    expect(traceShowSlowest(VIEW, 'Zaman aşımı')).not.toBeNull();
  });
  // v0.10.2515 — operatör: bölüm gövdeleri karar yazısının boyutunda; okuma düşerse nedeni yazılır.
  it('bölüm gövdeleri karar yazısının boyut ve rengini kullanır', () => {
    const h = html(TEXT, VIEW);
    for (const a of ['data-tc-flow', 'data-tc-logs', 'data-tc-next']) {
      expect(h).toMatch(new RegExp(`${a}="" style="font-size:inherit;color:inherit"`));
    }
  });

  it('log okuması düştüyse neden yazılır (zaman aşımı / okuma hatası)', () => {
    const failed = { ...VIEW, logState: 'failed' as const, logRows: 0, logIndex: [], logsReviewed: undefined };
    const h = html(TEXT, { ...failed, logReason: 'timeout' });
    // TEK satır, arayüz dilinde; modelin log cümlesi ve ikinci bir not çizilmez.
    expect(h).toContain('Logs could not be read (timeout); the verdict rests on spans only.');
    expect(h.match(/Logs could not be read/g)).toHaveLength(1);
    expect(h).not.toContain('4 satır tek akışı gösteriyor');
    expect(html(TEXT, { ...failed, logReason: 'error' })).toContain('Logs could not be read (read error); the verdict rests on spans only.');
    expect(html(TEXT, { ...failed, logReason: 'nostore' })).not.toContain('(timeout)');
    // Log okunduysa modelin cümlesi durur.
    expect(html(TEXT, VIEW)).toContain('4 satır tek akışı gösteriyor');
  });
});
