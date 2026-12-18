// opPick.test.ts — v0.10.752 operasyon seçimi TAM eşleşme + Name hücresi.
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { opCellText, opCellTitle, opChipFor } from './opPick';

describe('opPick — saf', () => {
  it('opChipFor: boş → yok; dolu → operation = <ad> (span düzeyi tam eşleşme)', () => {
    expect(opChipFor('')).toEqual([]);
    expect(opChipFor('  ')).toEqual([]);
    expect(opChipFor('SELECT shop.orders')).toEqual([{ k: 'operation', op: '=', v: ['SELECT shop.orders'] }]);
  });
  it('operator-reported 2026-12-18: the picked name is sent verbatim (no trim) — span names may carry edge whitespace', () => {
    // The picker lists raw span names; the server matches `name = ?` exactly
    // (no trim). A trimmed value missed every span whose name ends or starts
    // with whitespace, while a hand-built `name = …` chip (raw value) matched.
    expect(opChipFor('POST /app/login/mobile/login ')).toEqual([{ k: 'operation', op: '=', v: ['POST /app/login/mobile/login '] }]);
    expect(opChipFor(' SELECT users\n')).toEqual([{ k: 'operation', op: '=', v: [' SELECT users\n'] }]);
  });
  it('Name hücresi: seçilen operasyon yazılır, kök farklıysa ipucunda', () => {
    expect(opCellText('', 'root-op')).toBe('root-op');
    expect(opCellText('', '')).toBe('—');
    expect(opCellText('SELECT x', 'grpc.Call')).toBe('SELECT x');
    expect(opCellTitle('SELECT x', 'grpc.Call')).toBe('Kök: grpc.Call');
    expect(opCellTitle('SELECT x', 'SELECT x')).toBe('SELECT x');
    expect(opCellTitle('', 'root-op')).toBe('root-op');
  });
  it('v0.10.1807 — servis süzgeci varken etiket servisin giriş span\'i, kök değil', () => {
    expect(opCellTitle('SELECT x', 'POST /api/orders', true)).toBe("Servis giriş span'i: POST /api/orders");
    expect(opCellTitle('SELECT x', 'SELECT x', true)).toBe('SELECT x');
    expect(opCellText('', 'POST /api/orders')).toBe('POST /api/orders');
  });
});

describe('opPick — kablolama', () => {
  const traces = readFileSync(resolve(__dirname, '../Traces.tsx'), 'utf8');
  const picker = readFileSync(resolve(__dirname, '../../components/OperationPicker.tsx'), 'utf8');
  it('seçici seçimi onPick ile bildirir; sayfa op durumunu URL ve isteklere taşır', () => {
    expect(picker).toContain('onPick?: (v: string) => void');
    expect(picker).toContain('onPick(next)');
    expect(traces).toContain("op:       searchParams.get('op')");
    expect(traces).toContain("['op',       filter.op]");
    // Filtre çubuğu FAZ 3 — seçim Operasyon yuvasında (TracesFilterRow): op'a yazar, aramayı boşaltır.
    const row = readFileSync(resolve(__dirname, 'TracesFilterRow.tsx'), 'utf8');
    expect(row).toContain("onPick={v => { onDraft(d => patchBasic(d, { op: v, search: '' })); setOpen(null); }}");
    // Liste + toplu + sayım: ÜÇ istek de etkin çipleri (op dahil) gönderir; şerit de.
    // v0.10.1082 — liste ve Errors şeridi ortak süzgeç yardımcısından
    // (scopeParams.ts traceScopeParams, filtersEff: advFiltersEff); toplu + sayım doğrudan.
    expect((traces.match(/JSON\.stringify\(advFiltersEff\)/g) ?? []).length).toBe(2);
    expect((traces.match(/filtersEff: advFiltersEff/g) ?? []).length).toBe(2);
    expect(traces).toContain('[...advFiltersEff]');
    expect(traces).toContain('opCellText(op, opDisplayName(t.rootName, t.rootRoute))'); // v0.10.756 gösterim adı
    expect(traces).toContain(', filter.op, serviceScoped, lang, bizName(id, t.extras?.[id]));'); // v0.10.2314 — + arayüz dili
    expect(traces).toContain('const serviceScoped = !!filter.service && filter.requireServices.length === 0;'); // çağrı yeri seçili operasyonu + servis kapsamını geçirir (1807)
  });
  it('Service kolonu varsayılanı genişledi (operatör: "alan dar")', () => {
    const m = traces.match(/service: (\d+), operation: 210/);
    expect(m).not.toBeNull();
    expect(Number(m![1])).toBeGreaterThanOrEqual(190);
  });
});
