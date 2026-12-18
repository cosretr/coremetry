// servicePick — operatörün kuyruğu (2026-12-18): Traces'te servis A seçilip
// listeden bir operasyon seçildikten sonra servis B seçilince A'nın
// operasyonu süzgeçte kalıyordu; liste nedensiz boş dönüyordu.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { FilterExpr } from '@/lib/types';
import { EMPTY_BASIC, appliedFilters, fromApplied, netEqual, pickService } from './filterDraft';

const NAME_CLAUSE: FilterExpr = { k: 'name', op: '=', v: ['GET /orders'] }; // sorgu kutusuna yazılmış
const A = { ...EMPTY_BASIC, service: 'content-api', op: 'GET /articles' };

describe('pickService — servis yuvasından seçim', () => {
  it('A → B: listeden SEÇİLEN operasyon aynı durum değişikliğinde düşer', () => {
    const { state, droppedOp } = pickService(fromApplied(A, []), 'atm-core');
    expect(state.basic.service).toBe('atm-core');
    expect(state.basic.op).toBe('');
    expect(droppedOp).toBe('GET /articles');
  });

  it('A → B: yazılan serbest metin ve sorgu kutusundaki name = … çipi KALIR', () => {
    const s = fromApplied({ ...A, op: '', search: 'timeout' }, [NAME_CLAUSE]);
    const { state, droppedOp } = pickService(s, 'atm-core');
    expect(state.basic.search).toBe('timeout');
    expect(appliedFilters(state)).toEqual([NAME_CLAUSE]);
    expect(droppedOp).toBe('');
  });

  it('A → B: operasyon dışındaki alanlar (süre, yalnız hata, çipler) dokunulmaz', () => {
    const s = fromApplied({ ...A, minMs: '500', hasError: true }, [NAME_CLAUSE]);
    const { state } = pickService(s, 'atm-core');
    expect(state.basic).toEqual({ ...A, service: 'atm-core', op: '', minMs: '500', hasError: true });
    expect(state.chips).toBe(s.chips);
  });

  it('A → tüm servisler (boş): seçilen operasyon filo genelinde geçerli, KALIR', () => {
    const { state, droppedOp } = pickService(fromApplied(A, []), '');
    expect(state.basic.service).toBe('');
    expect(state.basic.op).toBe('GET /articles');
    expect(droppedOp).toBe('');
  });

  it('tüm servisler → B: filo listesinden seçilen operasyon KALIR (daraltma)', () => {
    const { state, droppedOp } = pickService(fromApplied({ ...A, service: '' }, []), 'atm-core');
    expect(state.basic).toEqual({ ...A, service: 'atm-core' });
    expect(droppedOp).toBe('');
  });

  it('A → A: değişiklik yok, net uygulama da yok', () => {
    const s = fromApplied(A, []);
    const { state, droppedOp } = pickService(s, 'content-api');
    expect(netEqual(state, A, [])).toBe(true);
    expect(droppedOp).toBe('');
  });

  it('tek adımda tek net değişiklik: servis + op birlikte uygulanmış duruma geçer', () => {
    const { state } = pickService(fromApplied(A, []), 'atm-core');
    // Uygulanan durum doğrudan bu — ara bir "servis B + op A" durumu yok.
    expect(netEqual(state, { ...A, service: 'atm-core', op: '' }, [])).toBe(true);
  });

  it('URL / derin link / kayıtlı görünüm: servis + op birlikte gelir, ikisi de kalır', () => {
    const s = fromApplied({ ...EMPTY_BASIC, service: 'atm-core', op: 'POST /pay' }, []);
    expect(s.basic.service).toBe('atm-core');
    expect(s.basic.op).toBe('POST /pay');
  });
});

describe('sözleşme: yalnız servis yuvası pickService kullanır', () => {
  const row = readFileSync(join(__dirname, 'TracesFilterRow.tsx'), 'utf8');
  const page = readFileSync(join(__dirname, '..', 'Traces.tsx'), 'utf8');
  it('servis yuvasının seçim ve Enter yolları pickService üzerinden', () => {
    const slot = row.slice(row.indexOf('recentKey={SERVICE_RECENT_KEY}'), row.indexOf('</FilterSlot>', row.indexOf('recentKey={SERVICE_RECENT_KEY}')));
    expect(slot).toMatch(/onPick=\{v => pickServiceSlot\(v\)\}/);
    expect(slot).toMatch(/onTyped=\{q => pickServiceSlot\(q\)\}/);
    expect(slot).not.toMatch(/patchBasic\(d, \{ service:/);
  });
  it('servis + op birlikte yazan yollar (grup satırı tıkı, URL) pickService kullanmaz', () => {
    expect(page).not.toMatch(/pickService/);
  });
});
