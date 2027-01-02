// TraceChainBody.test.tsx — v0.10.2511 (operatör onaylı düzen): İSTEK KİMLİĞİ
// (kod) → mavi KARAR (model, TÜR hapı) → NE OLDU (kod) → LOGLAR NE DİYOR
// (model özeti + kimlikle seçilen satır, veriden basılır) → Sonraki adım →
// KAPALI "Kanıt ve teknik ayrıntı" → dipnot.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { TraceChainBody } from './TraceChainBody';
import { t } from '@/lib/i18n';
import { formatTraceClock } from '@/lib/traceAiContext';
import { dropRepeatedLogService, inlineCodeParts, parseTraceChain, replaceTraceLogIds, resolveTraceLogRefs, traceIdentityRows, traceShowSlowest } from '@/lib/traceChain';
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
    // v0.10.2520 — kart etiketleri içeriğin dilinde (Türkçe); arayüz İngilizce olsa da.
    expect(h).toMatch(/data-tc-verdict=""><span class="cx-verdict-k">Karar<\/span><span class="chip" data-tc-label=""><b>Business hata<\/b>/);
    for (const label of ['İstek kimliği', 'Ne oldu', 'Loglar ne diyor', 'Sonraki adım', 'Kanıt ve teknik ayrıntı']) expect(h).toContain(label);
    for (const en of ['Next step', 'What happened', 'What the logs say', 'Request identity', 'Verdict']) expect(h).not.toContain(en);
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
    expect(h).toContain('İstek kimliği');
  });

  it('NE OLDU: çağıran → çağrılan, kaynak işaretli, en yavaş adım yalnız koşulda', () => {
    const h = html(TEXT, VIEW);
    // Onaylı mockup (cosre-cagri-zinciri-once-sonra, "Sonra"): durak çizgisi; ortak servis bir kez yazılır.
    const flow = h.slice(h.indexOf('data-tc-flow='), h.indexOf('data-tc-logs='));
    expect(flow).toMatch(/<ol [^>]*data-tc-flowbox=""/);
    expect([...flow.matchAll(/<b class="tcc-name">([^<]+)</g)].map(m => m[1])).toEqual(['istemci', 'orders-bff', 'payments-api']);
    expect(flow).toMatch(/payments-api<\/b>.*data-tc-origin="">hatanın kaynağı<\/span>/);
    expect(flow).toMatch(/data-tc-op="">POST \/charge<\/span>/);
    expect(flow).toMatch(/data-tc-result="">HTTP 400 · 30 ms<\/span>/);
    expect(h).not.toContain('data-tc-slowest'); // Business hata + pay %7
    expect(html(TEXT.replace('Business hata', 'Yavaşlık'), VIEW)).toContain('data-tc-slowest');
  });

  it('belirleyici log satırı VERİDEN basılır; bilinmeyen kimlik atılır; model metni yeniden yazılmaz', () => {
    const h = html(TEXT, VIEW);
    const dec = h.slice(h.indexOf('data-tc-decisive'), h.indexOf('data-tc-logsnote'));
    expect(dec).toContain(C1);
    expect(dec).toContain('payments-api');
    expect(dec).toContain('amount must be positive');
    expect(dec).not.toContain('L99');
    expect((dec.match(/data-tc-decrow/g) ?? []).length).toBe(1);
    expect(h).toContain('4 log satırının hepsi incelendi');
  });

  it('kapalı ayrıntı teknik blokları taşır (zincir, tüm loglar, stack, iş verisi, Oracle, pod, giriş, sayım)', () => {
    const h = html(TEXT, VIEW);
    const det = h.slice(h.indexOf('data-tc-details'));
    for (const s of ['data-tn-chain', 'data-tc-alllogs', 'order request received', 'Charge.java:42', 'r-1001', 'E-100', 'payments-api-7d9f', 'POST /orders · orders-bff 1.4.2', '3 / 3 span']) {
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
    expect(traceShowSlowest(VIEW, 'Zaman aşımı')!.row).toBe(-1);
    expect(traceShowSlowest({ ...VIEW, slowest: { ...VIEW.slowest!, spanId: 'a3' } }, 'Zaman aşımı')!.row).toBe(1);
  });

  // v1.0.12 (operatör-bildirimli, prod): "20:53 a-svc satırında a-svc, …" — aynı ad iki kez yazılıyordu.
  it('log saatinin yanındaki servis adı yinelenmez; saat-servis eşlemesi kaybolmaz', () => {
    const one = [{ service: 'orders-bff-prod' }] as never;
    const two = [{ service: 'orders-bff-prod' }, { service: 'payments-api' }] as never;
    for (const [idx, inn, want] of [
      [one, '10:00:00.003 orders-bff-prod satırında `orders-bff-prod`, hata yazıyor.', '10:00:00.003 satırında `orders-bff-prod`, hata yazıyor.'],
      [one, '10:00:00.003 orders-bff-prod satırında orders-bff-prod düştü. 10:00:00.004 orders-bff-prod ve 10:00:00.002 orders-bff-prod satırları aynı.', '10:00:00.003 satırında orders-bff-prod düştü. 10:00:00.004 ve 10:00:00.002 satırları aynı.'],
      [one, '10:00:00.003 orders-bff-prod ve 10:00:00.004 orders-bff-prod satırları.', '10:00:00.003 orders-bff-prod ve 10:00:00.004 satırları.'],
      [one, "10:00:00.003 orders-bff-prod'deki kayıt.", "10:00:00.003 orders-bff-prod'deki kayıt."],
      [two, '10:00:00.003 orders-bff-prod ve 10:00:00.004 payments-api satırları.', '10:00:00.003 orders-bff-prod ve 10:00:00.004 payments-api satırları.'],
      [two, '10:00:00.003 orders-bff-prod satırında orders-bff-prod; 10:00:00.004 payments-api satırı.', '10:00:00.003 satırında orders-bff-prod; 10:00:00.004 payments-api satırı.'],
      [undefined, 'Ad yok.', 'Ad yok.'],
    ] as const) expect(dropRepeatedLogService(inn, idx)).toBe(want);
  });

  // v0.10.2523 (operatör-bildirimli, prod) — metne sızan satır kimliği, ham ters tırnak, bölünen etiket,
  // en yavaş adımın zincir satırında etiketlenmesi.
  it('satır kimliği metinde saat + servis olur ya da düşer; Belirleyici satır kimlikleri dokunulmaz', () => {
    const clock = (ns: number) => formatTraceClock(ns)!.time;
    expect(replaceTraceLogIds('L2 ve [L1] satırları; L9 ise olağan.', VIEW.logIndex, clock))
      .toBe(`${formatTraceClock(TS + 8e6)!.time} orders-bff ve ${C1} payments-api satırları; ise olağan.`);
    expect(replaceTraceLogIds('Kimlik yok (L77).', VIEW.logIndex, clock)).toBe('Kimlik yok.');
    expect(replaceTraceLogIds('l2 küçük harf', VIEW.logIndex, clock)).toBe('l2 küçük harf');
    const h = html('Business hata\nKARAR: Ret L1 satırında.\nLOGLAR: L2 ve L1 reddi gösteriyor.\nBelirleyici satır: L1, L2\nSonraki adım:\n- L2 kaydına bakın.', VIEW);
    const prose = h.slice(h.indexOf('data-tc-verdict'), h.indexOf('data-tc-decisive')) + h.slice(h.indexOf('data-tc-next'), h.indexOf('data-tc-details'));
    expect(prose).not.toMatch(/\bL\d\b/);
    expect(prose).toContain(`${C1} payments-api`);
    expect(h.match(/data-tc-decrow/g)).toHaveLength(2); // kimlikle seçilen satırlar yine çözülür
  });

  it('ters tırnak: eşli olan kod biçimi, eşsiz olan atılır; ham ters tırnak kalmaz', () => {
    expect(inlineCodeParts('a `X` b ` c')).toEqual([{ code: false, v: 'a ' }, { code: true, v: 'X' }, { code: false, v: ' b c' }]);
    const h = html('Bağımlılık hatası\nKARAR: `BSARuntimeException` fırlatıldı, uç `/kartlar`.\nLOGLAR: tek ` tırnak.\nSonraki adım:\n- `retry` ayarına bakın.', VIEW);
    expect(h).not.toContain('`');
    expect(h).toContain('<code class="cm-hl">BSARuntimeException</code>');
    expect(h).toContain('<code class="cm-hl">/kartlar</code>');
    expect(h).toContain('<code class="cm-hl">retry</code>');
  });

  it('etiketler bölünmez; en yavaş adım zincirdeki satırını etiketler, ek satır yok', () => {
    const v = { ...VIEW, slowest: { ...VIEW.slowest!, spanId: 'a3', sharePct: 80 } };
    const h = html(TEXT, v);
    expect(h).not.toContain('data-tc-slowest');
    const row2 = h.slice(h.indexOf('data-tc-flowrow="2"'));
    expect(row2).toMatch(/data-tc-origin="">[^<]+<\/span><span class="tcc-tag[^"]*" data-tc-slowtag="">en yavaş adım · kök süresinin %80&#x27;i<\/span>/);
    expect(readFileSync('src/styles/traceCallChain.css', 'utf8')).toMatch(/\.tcc-tags \{[^}]*flex-wrap: wrap/);
    // zincirde değilse ek satır (ve yine bölünmez etiket)
    const h2 = html(TEXT, { ...VIEW, slowest: { ...VIEW.slowest!, sharePct: 80 } });
    expect(h2).toMatch(/data-tc-slowest=""[\s\S]*data-tc-slowtag=""/);
  });
  it.each([[62, "%62'si"], [30, "%30'u"], [40, "%40'ı"], [100, "%100'ü"], [67, "%67'si"], [86, "%86'sı"]])('pay eki okunuşa uyar: %i → %s', (n, want) => {
    expect(html(TEXT.replace("Business hata", "Yavaşlık"), { ...VIEW, slowest: { ...VIEW.slowest!, sharePct: n } })).toContain(`kök süresinin ${want.replace("'", '&#x27;')}<`);
    expect(t('ai.tc.flow.slowest', 'en')).toBe('slowest step · {n}% of root duration');
  });

  it('önceki adımın içi, ayrı kol, kesik bağlantı, kendi adımı ve atlanan adım metinle de okunur', () => {
    const row = (spanId: string, from: string, to: string, o = {}) => ({ spanId, from, to, op: `OP ${spanId}`, result: 'HTTP 200', failed: false, durMs: 5, ...o });
    const h = html(TEXT, { ...VIEW, slowest: undefined, flow: [row('1', '', 'a-web'), row('2', 'a-web', 'b-api'), row('3', 'b-api', ''), row('4', 'x-svc', 'y-svc', { skip: 2 }), row('5', 'x-svc', 'c-api', { failed: true, errOrigin: true })] });
    const flow = h.slice(h.indexOf('data-tc-flow='), h.indexOf('data-tc-logs='));
    expect(flow).toContain('… 2 adım daha');
    expect(flow).toContain('aynı servisin içinde');
    expect(flow).toMatch(/data-tc-arm="inside"[\s\S]*4\. adımın içinde · <b>x-svc<\/b>[\s\S]*data-tc-flowrow="5"[\s\S]*c-api[\s\S]*data-tc-origin/);
    expect(flow).not.toContain('Ayrı kol');
    const extra = (rows: ReturnType<typeof row>[]) => html(TEXT, { ...VIEW, flow: rows, slowest: { ...row('9', 'a-web', 'db', { durMs: 900 }), sharePct: 80 } });
    expect(extra([row('1', '', 'a-web'), row('2', 'a-web', 'b-api')])).toMatch(/data-tc-arm="branch"[\s\S]*Ayrı kol · <b>a-web<\/b>[\s\S]*data-tc-slowest=""/);
    const capped = extra([row('1', '', 'a-web'), row('2', 'c-api', 'd-api', { skip: 2 })]);
    expect(capped).toMatch(/data-tc-arm="apart"[\s\S]*Ayrıca · <b>a-web<\/b>[\s\S]*data-tc-slowest=""/);
    expect(capped).not.toContain('Ayrı kol');
    expect(flow.match(/data-tc-flowrow=/g)).toHaveLength(5);
    expect(flow.match(/data-tc-result=/g)).toHaveLength(5);
    expect(html(TEXT, { ...VIEW, flow: [row('1', '', 'a-web'), row('2', 'x-svc', 'y-svc')] })).toContain('önceki adımla bağlantısı görünmüyor');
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
    expect(h).toContain("Loglar okunamadı (zaman aşımı); karar yalnız span&#x27;lere dayanıyor.");
    expect(h.match(/Loglar okunamadı/g)).toHaveLength(1);
    expect(h).not.toContain('4 satır tek akışı gösteriyor');
    expect(html(TEXT, { ...failed, logReason: 'error' })).toContain('Loglar okunamadı (okuma hatası);');
    expect(html(TEXT, { ...failed, logReason: 'nostore' })).not.toContain('(zaman aşımı)');
    // Log okunduysa modelin cümlesi durur.
    expect(html(TEXT, VIEW)).toContain('4 satır tek akışı gösteriyor');
  });

  // v0.10.2519 (operatör-bildirimli, prod): BFF 422, tek alt çağrı HTTP 200 ama yanıtı hata kodu taşıyor.
  it('alt çağrı 200, üst istek 422: kanal satırı, kaynak kök, alt çağrı notu, tam yol, log mesajı', () => {
    const h = html('Bağımlılık hatası\nKARAR: a.\nLOGLAR: b.\nBelirleyici satır: L1\nSonraki adım:\n- c.', CHILD_OK);
    expect(h).toMatch(/data-tc-id="channel"><span class="mono ">0417/);
    expect(h).toMatch(/data-tc-id="function"><span class="mono ">FN7310/);
    expect(h.slice(h.indexOf('data-tc-flowrow="1"'), h.indexOf('data-tc-flowrow="2"'))).toContain('data-tc-origin="">hatanın kaynağı');
    expect(h).toContain('yanıt başarılı (HTTP 200) ama üstteki istek hata döndü');
    expect(h.match(/data-tc-okunder/g)).toHaveLength(1);
    expect(h).toContain('POST /CORE/rest/transfer/updateTransferExecute');
    expect(h.match(/core-host\.example\.net/g)).toHaveLength(1); // çağrılan bir kez
    expect(h).toContain(`POST ${LONG_PATH}`); // kesilmez
    expect(h).toMatch(/data-tc-decrow="">.*ERROR<\/span><div style="[^"]*white-space:pre-wrap[^"]*" data-tc-logtext="">Error Code: <code[^>]*>TRX-2207<\/code> – Error Message: posting engine rejected the transfer update<\/div>/);
    expect(h).not.toContain('@timestamp');
  });
});

const LONG_PATH = '/mobile/v2/transfer/updateTransfer/execute';
const CHILD_OK: TraceEvidenceView = {
  style: 'zincir', spans: 2, totalSpans: 2, logRows: 1, logState: 'rows', oracleRows: 1, rootMs: 1920, fallback: 'x',
  identity: { operation: 'TRANSFER_UPDATE_EXECUTE', functionCodes: ['FN7310'], channelCodes: ['0417'], functionSource: 'log', channelSource: 'oracle',
    errorCode: 'TRX-2207', errorMsg: 'posting engine rejected the transfer update', failed: false, http: 422, durMs: 1920, env: 'prod',
    endpoint: `POST ${LONG_PATH}`, service: 'transfer-bff', version: '3.8.1' },
  flow: [
    { spanId: 'r1', to: 'transfer-bff', op: `POST ${LONG_PATH}`, result: 'HTTP 422', failed: true, durMs: 1920, errOrigin: true },
    { spanId: 'r2', from: 'transfer-bff', to: 'core-host.example.net', op: 'POST /CORE/rest/transfer/updateTransferExecute', result: 'HTTP 200', failed: false, durMs: 1820, okUnderFail: true },
  ],
  logIndex: [{ id: 'L1', tsNs: TS, service: 'transfer-bff', level: 'ERROR', key: 'Error Code: TRX-2207 – Error Message: posting engine rejected the transfer update' }],
  logsReviewed: { total: 1, sent: 1 },
};
