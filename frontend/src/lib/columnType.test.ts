import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  CELL_PAD_X, FALLBACK_METRICS, TYPE_SPECS, cellPadX, charPx, dragFloorPx, headLabelPx, resolveColumnFlags,
  setTextMeasurer, typeFloorPx, widthClassOf, type TableMetrics,
} from './columnType';

// Sabit metrik: her karakter 6 px (ölçücü enjekte; jsdom/node'da canvas yok).
const fixed = (perChar: number) => (_font: string, text: string) => text.length * perChar;
const M = (padX: number, sizePx = 12): TableMetrics => ({ family: 'Inter', monoFamily: 'Mono', sizePx, padX, fontsV: 0 });

afterEach(() => setTextMeasurer(undefined));

describe('TYPE_SPECS — operatörün başlangıç sınırları', () => {
  it('entity 24 ortadan, operation 32 ortadan, message 40 sondan, traceId 12 + kopyala', () => {
    expect([TYPE_SPECS.entity.chars, TYPE_SPECS.entity.trunc]).toEqual([24, 'middle']);
    expect([TYPE_SPECS.operation.chars, TYPE_SPECS.operation.trunc, TYPE_SPECS.operation.font]).toEqual([32, 'middle', 'mono']);
    expect([TYPE_SPECS.message.chars, TYPE_SPECS.message.trunc]).toEqual([40, 'end']);
    expect([TYPE_SPECS.traceId.chars, TYPE_SPECS.traceId.adornPx]).toEqual([12, 24]);
  });
  it('sayı, süre, zaman, durum kırpılmaz; sayılar sağa', () => {
    for (const t of ['number', 'duration', 'time', 'status'] as const) expect(TYPE_SPECS[t].trunc).toBe('none');
    for (const t of ['number', 'duration', 'time'] as const) expect(TYPE_SPECS[t].align).toBe('right');
    expect(TYPE_SPECS.status.align).toBe('left');
  });
});

describe('resolveColumnFlags — açık bayrak > tür', () => {
  it('tür varsayılanları', () => {
    expect(resolveColumnFlags({ type: 'number' })).toEqual({ numeric: true, align: 'right', mono: false, truncate: undefined });
    expect(resolveColumnFlags({ type: 'operation' })).toEqual({ numeric: false, align: 'left', mono: true, truncate: 'middle' });
    expect(resolveColumnFlags({ type: 'message' }).truncate).toBe('end');
  });
  it('açık mono / align / truncate türü ezer', () => {
    expect(resolveColumnFlags({ type: 'operation', mono: false }).mono).toBe(false);
    expect(resolveColumnFlags({ type: 'number', align: 'left' }).align).toBe('left');
    expect(resolveColumnFlags({ type: 'entity', truncate: 'wrap' }).truncate).toBe('wrap');
  });
  it('türsüz kolonda bayraklar aynen', () => {
    expect(resolveColumnFlags({ numeric: true })).toEqual({ numeric: true, align: 'right', mono: false, truncate: undefined });
  });
});

describe('typeFloorPx — ceil(max(kar × px + adorn, başlık + ok)) + 2 × pad', () => {
  it('dört yoğunlukta entity tabanı (6 px/kar)', () => {
    setTextMeasurer(fixed(6));
    const c = { label: 'Svc', type: 'entity' as const };
    // 24 × 6 = 144; başlık 3 × 6 + 14 = 32
    expect(typeFloorPx(c, M(CELL_PAD_X.comfortable), true)).toBe(144 + 24);
    expect(typeFloorPx(c, M(CELL_PAD_X.compact), true)).toBe(144 + 14);
    expect(typeFloorPx(c, M(CELL_PAD_X.dense), true)).toBe(144 + 10);
    expect(typeFloorPx(c, M(CELL_PAD_X.narrow), true)).toBe(144 + 16);
  });
  it('başlık etiketi baskın olabilir (apdex)', () => {
    setTextMeasurer(fixed(6));
    // 4 × 6 = 24 < "Apdex" 30 + ok 14 = 44
    expect(typeFloorPx({ label: 'Apdex', type: 'number', minChars: 4 }, M(12), true)).toBe(44 + 24);
    expect(typeFloorPx({ label: 'Apdex', type: 'number', minChars: 4 }, M(12), false)).toBe(30 + 24);
  });
  it('adornPx ve traceId kopyala payı eklenir', () => {
    setTextMeasurer(fixed(6));
    expect(typeFloorPx({ label: 'E', type: 'number', adornPx: 88 }, M(12), false)).toBe(48 + 88 + 24);
    expect(typeFloorPx({ label: 'T', type: 'traceId' }, M(12), false)).toBe(72 + 24 + 24);
  });
  it('açık minWidth kazanır', () => {
    setTextMeasurer(fixed(6));
    expect(typeFloorPx({ label: 'X', type: 'entity', minWidth: 90 }, M(12), true)).toBe(90);
    expect(dragFloorPx({ label: 'X', type: 'number', minWidth: 90 }, M(12), true, 48)).toBe(90);
  });
  it('sürükleme tabanı: türlü kolonda tür tabanı (entity 24 karakter), türsüzde fallback', () => {
    setTextMeasurer(fixed(6));
    expect(dragFloorPx({ label: 'N', type: 'number' }, M(12), false, 48)).toBe(48 + 24);
    // entity = 24 karakter × 6 + 24 dolgu; 48'e inmez (orta kırpma '…' korunur)
    expect(dragFloorPx({ label: 'N', type: 'entity' }, M(12), false, 48)).toBe(24 * 6 + 24);
    expect(dragFloorPx({ label: 'N' }, M(12), false, 48)).toBe(48);
  });
  it('≤640 dolgusu yalnız comfortable\'da', () => {
    expect(cellPadX('comfortable', true)).toBe(8);
    expect(cellPadX('comfortable', false)).toBe(12);
    expect(cellPadX('dense', true)).toBe(5);
  });
});

describe('ölçüm önbelleği', () => {
  it('aynı anahtarda measureText bir kez; fontsV değişince yeniden', () => {
    const m = vi.fn(fixed(7));
    setTextMeasurer(m);
    charPx('Inter', 12, 400, 'digits', 0);
    charPx('Inter', 12, 400, 'digits', 0);
    expect(m).toHaveBeenCalledTimes(1);
    charPx('Inter', 12, 400, 'digits', 1);
    expect(m).toHaveBeenCalledTimes(2);
    headLabelPx('Inter', 'P99', 0);
    headLabelPx('Inter', 'P99', 0);
    expect(m).toHaveBeenCalledTimes(3);
  });
  it('ölçücü yoksa yedek sabitler (6.1 / 7.1 / 7.2 × boy/12, 600 ad ×1.05)', () => {
    setTextMeasurer(null);
    expect(charPx('Inter', 12, 400, 'name')).toBeCloseTo(6.1);
    expect(charPx('Inter', 12, 600, 'name')).toBeCloseTo(6.405);
    expect(charPx('Inter', 11, 400, 'digits')).toBeCloseTo(7.1 * 11 / 12);
    expect(charPx('Mono', 12, 400, 'mono')).toBeCloseTo(7.2);
    expect(FALLBACK_METRICS.sizePx).toBe(12);
  });
});

describe('widthClassOf', () => {
  it('sınırlar', () => {
    expect([widthClassOf(639), widthClassOf(640)]).toEqual(['xs', 's']);
    expect([widthClassOf(1359), widthClassOf(1360)]).toEqual(['s', 'm']);
    expect([widthClassOf(1679), widthClassOf(1680)]).toEqual(['m', 'l']);
    expect([widthClassOf(2239), widthClassOf(2240)]).toEqual(['l', 'xl']);
  });
  it('FAZ 1 ölçüm genişlikleri ayrı sınıflarda', () => {
    expect([1280, 1440, 1920, 2560].map(widthClassOf)).toEqual(['s', 'm', 'l', 'xl']);
  });
});
