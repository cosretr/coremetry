import { describe, it, expect, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { traceOracleOperations, oracleOperationTitle, functionCodeLabel, functionCodeTitle, pickTraceOperation, exactTraceOperation, exactOperationTitle, dictionaryOperationHint, functionCodeOpSuffix, businessCodeKindOfKey, pageBusinessCodes, type TraceOperationPick, type OracleOpRow } from './oracleFunctionOps';
import type { OracleFunctionCodesResponse, SpanRow } from './types';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

// v0.10.1003 — trace sayfasında Oracle operasyon adı: span'lerdeki FUNCTION_CODE
// → sözlük (GET /api/oracle/function-codes) → ad. Ad uydurulmaz; anahtar yazımı
// span'de görüldüğü gibi taşınır (Traces süzgeci harf duyarlı).

describe('traceOracleOperations', () => {
  const dict: OracleFunctionCodesResponse = {
    enabled: true,
    codes: {
      CLM0001: { ops: ['CUSTOMER_ADDRESS_REST'], total: 1 },
      SHARED: { ops: ['OP_A', 'OP_B', 'OP_C'], total: 5 },
      EMPTY: { ops: [], total: 0 },
    },
  };
  const codes = [
    { key: 'function_code', code: 'CLM0001' }, { key: 'FUNCTION_CODE', code: 'SHARED' },
    { key: 'FUNCTION_CODE', code: 'UNKNOWN' }, { key: 'FUNCTION_CODE', code: 'EMPTY' },
  ];
  it('sözlükte olan kod ada çevrilir; olmayan / boş kod sonuç üretmez', () => {
    const ops = traceOracleOperations(codes, dict);
    expect(ops).toEqual([
      { key: 'function_code', code: 'CLM0001', operation: 'CUSTOMER_ADDRESS_REST', others: [], total: 1 },
      { key: 'FUNCTION_CODE', code: 'SHARED', operation: 'OP_A', others: ['OP_B', 'OP_C'], total: 5 },
    ]);
  });
  it('kaynak yoksa / sözlük gelmediyse hiçbir şey', () => {
    expect(traceOracleOperations(codes, { ...dict, enabled: false })).toEqual([]);
    expect(traceOracleOperations(codes, undefined)).toEqual([]);
  });
  it('ipucu: kaynağı söyler; kod birden çok operasyondaysa hepsini ve kalan sayıyı', () => {
    const [one, shared] = traceOracleOperations(codes, dict);
    expect(oracleOperationTitle(one)).toBe("Kaynak: fonksiyon kodu sözlüğü — kesin DEĞİL. Bu trace'in kendi Oracle satırı ya da operasyon attribute'u yok; ad span'lerdeki function_code = CLM0001 üzerinden son 7 günün Oracle hata tablosundan, en çok satırlı aday olarak seçildi. Tıkla: bu fonksiyon kodunun diğer trace'leri.");
    expect(oracleOperationTitle(shared)).toContain('Bu kod 5 operasyonda görülüyor: OP_A, OP_B, OP_C (+2 daha).');
  });
});

describe('functionCodeLabel / functionCodeTitle (endpoint kırılımı)', () => {
  const dict: OracleFunctionCodesResponse = {
    enabled: true,
    codes: { CLM0001: { ops: ['CUSTOMER_MGMT'], total: 1 }, SHARED: { ops: ['OP_A', 'OP_B', 'OP_C'], total: 5 } },
  };
  it('kodun yanına operasyon adı; çok operasyonda sayı; sözlükte yoksa değer aynen', () => {
    expect(functionCodeLabel('CLM0001', dict)).toBe('CLM0001 · CUSTOMER_MGMT');
    expect(functionCodeLabel('SHARED', dict)).toBe('SHARED · OP_A (+4)');
    expect(functionCodeTitle('SHARED', dict)).toBe('SHARED — Oracle operasyonu: OP_A, OP_B, OP_C (+2 daha)');
    expect(functionCodeLabel('UNKNOWN', dict)).toBe('UNKNOWN');
    expect(functionCodeLabel('prod', undefined)).toBe('prod');
    expect(functionCodeTitle('CLM0001', { ...dict, enabled: false })).toBe('CLM0001');
  });
  it('endpoint kırılımı: boyut listede, sözlük yalnız o boyutta çekilir', () => {
    const src = readFileSync(resolve(__dirname, '../pages/endpoints/detailSections.tsx'), 'utf8');
    expect(src).toContain("  'function_code',\n  'host.name',");
    expect(src).toContain("useOracleFunctionCodes(by === 'function_code')");
  });
});

describe('Trace sayfası kablosu', () => {
  it('çip özet şeridinde; sözlük yalnız trace kod taşıyorsa ve 5 dk tazelikle çekilir', () => {
    const page = readFileSync(resolve(__dirname, '../pages/Trace.tsx'), 'utf8');
    expect(page).toContain('<OracleOperationChip spans={spans} headerCodes={headerCodes} pageRange={range} oracleRows={chipOracleRows} />');
    // v0.10.2525 — kodlar sunucudan; önyüzde kod biçimi kuralı (bizCode) yok.
    expect(page).toContain('setHeaderCodes(d.headerCodes);');
    const lib = readFileSync(resolve(__dirname, 'oracleFunctionOps.ts'), 'utf8');
    expect(lib).not.toMatch(/export function (bizCode|traceEntryCodes|traceFunctionCodes)\b/);
    const chip = readFileSync(resolve(__dirname, '../components/traces/OracleOperationChip.tsx'), 'utf8');
    // v0.10.1329 — sözlük yalnız kesin kaynak (Oracle satırı / span attribute'u) yoksa.
    expect(chip).toContain('useOracleFunctionCodes(codes.length > 0 && exact === null)');
    const hook = readFileSync(resolve(__dirname, 'queries/oracleFunctionCodes.ts'), 'utf8');
    expect(hook).toContain("queryKey: ['oracle-function-codes']");
    expect(hook).toContain('staleTime: 5 * 60_000');
    expect(chip).toContain('functionCodeTracesHref({ window: pageRange, attrKey: o.key, codes: [o.code] })');
  });
  it('v0.10.1329 — Oracle satırları kod taşıyan trace için Logs sekmesi kapalıyken de çekilir', () => {
    const page = readFileSync(resolve(__dirname, '../pages/Trace.tsx'), 'utf8');
    expect(page).toContain("const oracleWanted = tab === 'logs' || traceHasFunctionCodes;");
    expect(page).toContain('useOracleTraceLogs(oracleWanted ? id : undefined, { from: logWin?.from, to: logWin?.to, enabled: oracleWanted })');
    expect(page).toContain('const chipOracleRows = oracleQuery.isLoading ? undefined : oracleRows;');
  });
});

// v0.10.1329 (operatör-bildirimli) — trace 6008dded… kökü POST
// /ACMWEB/application/expressOrderPreValidate, kendi Oracle satırı
// …APPLICATIONTRX_EXPRESS_ORDER_PRE_VALIDATE_REST; çip sözlüğün en çok satırlı
// adayını (…APPLICATIONINQ_CREDIT_PRODUCT_INFORMATION_REST, "+15") gösteriyordu.
// Öncelik: bu trace'in Oracle satırları → span attribute'u → etiketli sözlük.
describe('pickTraceOperation', () => {
  const TRX = 'LEND_PERSONAL_WEB_APPLICATIONTRX_EXPRESS_ORDER_PRE_VALIDATE_REST';
  const INQ = 'LEND_PERSONAL_WEB_APPLICATIONINQ_CREDIT_PRODUCT_INFORMATION_REST';
  const INQ2 = 'LEND_PERSONAL_WEB_APPLICATIONINQ_CUSTOMER_LIMIT_REST';
  const sp = (o: Partial<SpanRow> & { spanId: string }): SpanRow => ({
    traceId: 't', parentSpanId: '', name: 'n', kind: 'internal', serviceName: 'svc', hostName: '',
    startTime: 0, endTime: 0, durationMs: 0, statusCode: 'unset', statusMessage: '',
    attributes: {}, resourceAttributes: {}, events: null, scopeName: '', ...o,
  });
  const row = (op: string, spanId: string, timestamp: number): OracleOpRow => ({ attributes: op ? { 'operation.code': op } : {}, spanId, timestamp });
  const spans = [
    sp({ spanId: 'r', kind: 'server', serviceName: 'acmweb', startTime: 1, attributes: { FUNCTION_CODE: 'LNX01' } }),
    sp({ spanId: 'c1', parentSpanId: 'r', kind: 'server', serviceName: 'loan-inq', startTime: 2 }),
    sp({ spanId: 'c2', parentSpanId: 'r', kind: 'server', serviceName: 'loan-inq', startTime: 3 }),
  ];
  const dict: OracleFunctionCodesResponse = {
    enabled: true, codes: { LNX01: { ops: [INQ, TRX, INQ2], total: 16 } },
  };
  // v0.10.2525 — fonksiyon kodları sunucudan (headerCodes.functionCodes); fikstür
  // span'leri LNX01'i FUNCTION_CODE ile taşır.
  const LNX = [{ key: 'FUNCTION_CODE', code: 'LNX01' }];
  const codesOf = (ss: SpanRow[]) => (ss.some(x => x.attributes.FUNCTION_CODE === 'LNX01') ? LNX : []);
  const cases: { name: string; rows: OracleOpRow[] | null; spans: SpanRow[]; want: TraceOperationPick | null }[] = [
    { name: 'tek Oracle satırı → o operasyon, +0 (sözlük adayı ne derse desin)',
      rows: [row(TRX, '', 10)], spans,
      want: { source: 'oracle', main: TRX, others: [], rows: 1 } },
    { name: 'TRX kök + INQ çocuk satırları → TRX ana, diğerleri INQ (satır sayısı INQ lehine olsa da)',
      rows: [row(INQ, 'c1', 5), row(INQ, 'c2', 6), row(INQ2, 'c2', 7), row(TRX, 'r', 9)], spans,
      want: { source: 'oracle', main: TRX, others: [INQ, INQ2], rows: 4 } },
    { name: 'span bağı yoksa en çok satırlı, eşitlikte en erken',
      rows: [row(INQ2, '', 8), row(TRX, '', 3), row(INQ, '', 5), row(INQ, '', 6), row(TRX, '', 4)], spans,
      want: { source: 'oracle', main: TRX, others: [INQ, INQ2], rows: 5 } },
    { name: 'operation.code taşımayan satır sayılmaz',
      rows: [row('', 'r', 1), row(INQ, 'c1', 2)], spans,
      want: { source: 'oracle', main: INQ, others: [], rows: 1 } },
    { name: "satır yok + kök span attribute'u → span kaynağı",
      rows: [], spans: [sp({ ...spans[0], attributes: { ...spans[0].attributes, OPERATION_CODE: TRX } }), spans[1],
        sp({ ...spans[2], attributes: { 'operation.code': INQ } })],
      want: { source: 'span', main: TRX, others: [INQ], key: 'OPERATION_CODE', where: 'root' } },
    { name: "kökte yoksa giriş span'i, sonra herhangi bir span",
      rows: null, spans: [spans[0], sp({ spanId: 'i', parentSpanId: 'r', kind: 'internal', startTime: 2, attributes: { operation_code: INQ2 } }),
        sp({ spanId: 's', parentSpanId: 'r', kind: 'server', startTime: 3, attributes: { 'operation.code': INQ } })],
      want: { source: 'span', main: INQ, others: [INQ2], key: 'operation.code', where: 'entry' } },
    { name: 'kesin kaynak yok → sözlük, ETİKETLİ aday (tahmin)',
      rows: [], spans,
      want: { source: 'dictionary', candidates: [{ key: 'FUNCTION_CODE', code: 'LNX01', operation: INQ, others: [TRX, INQ2], total: 16 }] } },
    { name: 'hiçbir şey yok → null', rows: [], spans: [sp({ spanId: 'x' })], want: null },
    { name: 'boş girdi → null', rows: null, spans: [], want: null },
  ];
  for (const c of cases) {
    it(c.name, () => {
      expect(pickTraceOperation(c.rows, c.spans, codesOf(c.spans), dict)).toEqual(c.want);
    });
  }
  it('sözlük kapalıyken kesin kaynak yine çalışır; yedek hiçbir şey üretmez', () => {
    expect(pickTraceOperation([row(TRX, '', 1)], spans, LNX, undefined)?.source).toBe('oracle');
    expect(pickTraceOperation([], spans, LNX, { enabled: false, codes: {} })).toBeNull();
  });
  it('v0.10.1514 — sözlük adayının ipucu hücresi kısa: "tahmin · N aday"', () => {
    const p = pickTraceOperation([], spans, LNX, dict);
    expect(p?.source).toBe('dictionary');
    if (p?.source !== 'dictionary') return;
    expect(dictionaryOperationHint(p.candidates[0], 'tr')).toBe('tahmin · 16 aday');
    expect(dictionaryOperationHint(p.candidates[0], 'en')).toBe('estimate · 16 candidates');
    expect(dictionaryOperationHint({ ...p.candidates[0], total: 1 }, 'en')).toBe('estimate · 1 candidate');
    const chip = readFileSync(resolve(__dirname, '../components/traces/OracleOperationChip.tsx'), 'utf8');
    expect(chip).toContain('hint={dictionaryOperationHint(o, lang)} hintTone="warn" hintTitle={title}');
    expect(chip).not.toContain('dictionaryOperationLabel');
  });
  it('ipucu metni kaynağı söyler', () => {
    const o = exactTraceOperation([row(TRX, 'r', 9), row(INQ, 'c1', 5)], spans)!;
    expect(exactOperationTitle(o)).toBe(`Kaynak: bu trace'in kendi Oracle hata satırları (operation.code, 2 satır) — kesin. Bu trace'teki diğer operasyonlar: ${INQ}.`);
    expect(exactOperationTitle({ source: 'span', main: TRX, others: [], key: 'operation.code', where: 'root' }))
      .toBe("Kaynak: kök span attribute'u operation.code — kesin.");
  });
});

describe('functionCodeOpSuffix', () => {
  it('Oracle adı kodun ardına; yoksa boş', () => {
    const dict = { enabled: true, codes: { FNX1: { ops: ['OP_A', 'OP_B'], total: 3 } } } as unknown as OracleFunctionCodesResponse;
    expect(functionCodeOpSuffix('FNX1', dict)).toBe(' · OP_A (+2)');
    expect(functionCodeOpSuffix('NONE', dict)).toBe('');
    expect(functionCodeOpSuffix('FNX1', undefined)).toBe('');
  });
});

// v0.10.2525 — Traces listesi iş kodu kolonları: anahtar ürünün listelerinden
// (FUNCTION_CODE_KEYS / CHANNEL_CODE_KEYS), sayfadaki tekil kodlar tek listede.
describe('businessCodeKindOfKey / pageBusinessCodes', () => {
  it('yalnız iş kodu yazımları tanınır', () => {
    expect(businessCodeKindOfKey('function_code')).toBe('function');
    expect(businessCodeKindOfKey('FUNCTION_CODE')).toBe('function');
    expect(businessCodeKindOfKey('channel_code')).toBe('channel');
    expect(businessCodeKindOfKey('channel.code')).toBe('channel');
    expect(businessCodeKindOfKey('function_id')).toBeNull();
    expect(businessCodeKindOfKey('http.route')).toBeNull();
  });
  it('sayfadaki tekil kodlar tür başına, ilk görülme sırasıyla; diğer kolonlar ve boşlar yok', () => {
    const rows: { extras?: Record<string, string> }[] = [
      { extras: { function_code: 'FNX1', channel_code: 'MOB', 'http.route': '/a' } },
      { extras: { function_code: ' FNX1 ', channel_code: 'WEB' } },
      { extras: { function_code: 'FNX2', channel_code: '' } },
      { extras: undefined },
      { extras: { FUNCTION_CODE: 'FNX3' } },
    ];
    expect(pageBusinessCodes(rows, ['function_code', 'channel_code', 'http.route', 'FUNCTION_CODE']))
      .toEqual({ function: ['FNX1', 'FNX2', 'FNX3'], channel: ['MOB', 'WEB'] });
    expect(pageBusinessCodes(rows, ['http.route'])).toEqual({ function: [], channel: [] });
  });
  it('Traces hücresi: ad sunum; sayfa başına tek toplu çözüm', () => {
    const page = readFileSync(resolve(__dirname, '../pages/Traces.tsx'), 'utf8');
    expect(page).toContain('pageBusinessCodes(displayRows, extraCols)');
    expect(page).toContain("useBusinessCodeLabels('function', pageBiz.function)");
    expect(page).toContain("useBusinessCodeLabels('channel', pageBiz.channel)");
    expect(page).toContain('renderTraceCell(id, t, visibleMax, k8sOn, filter.op, serviceScoped, lang, bizName(id, t.extras?.[id]))');
  });
});
