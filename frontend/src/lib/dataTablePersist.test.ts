import { describe, expect, it } from 'vitest';
import {
  columnLayoutSig, readClassWidths, readPersistedHidden, readPersistedShown, readPersistedWidths, writeClassLayout,
  type DataTableColumn,
} from './dataTable';
import { serviceColumns } from './servicesTable';

// Liste şablonu FAZ 3 — elle ayarlanan genişlik ekran sınıfına göre; eski kayıt bozulmaz.
const SIG = 'abc';

describe('sınıf bazlı genişlik kaydı', () => {
  it('eski düz {sig, widths} her sınıfta okunur', () => {
    const old = { sig: SIG, widths: { name: 400 } };
    for (const cls of ['xs', 's', 'm', 'l', 'xl'] as const) expect(readClassWidths(old, SIG, cls)).toEqual({ name: 400 });
    expect(readPersistedWidths(old, SIG)).toEqual({ name: 400 });
  });
  it('byClass önceliği; sınıfı olmayan eski widths\'e düşer', () => {
    const p = { sig: SIG, widths: { name: 400 }, byClass: { m: { name: 500 } } };
    expect(readClassWidths(p, SIG, 'm')).toEqual({ name: 500 });
    expect(readClassWidths(p, SIG, 'l')).toEqual({ name: 400 });
  });
  it('sınıfa yazma eski widths\'i, shown/hidden\'ı ve diğer sınıfları korur', () => {
    const p = { sig: SIG, widths: { name: 400 }, byClass: { l: { name: 900 } } };
    expect(writeClassLayout(p, SIG, 'm', { name: 500 }, ['apdex'], ['lastSeen'])).toEqual({
      sig: SIG, widths: { name: 400 }, shown: ['apdex'], hidden: ['lastSeen'], byClass: { l: { name: 900 }, m: { name: 500 } },
    });
  });
  it('sıfırlama: genişlik, sınıflar, shown ve hidden temizlenir', () => {
    const p = { sig: SIG, widths: { name: 400 }, byClass: { l: { name: 900 } }, hidden: ['x'] };
    expect(writeClassLayout(p, SIG, 'm', {}, [], [], true)).toEqual({ sig: SIG, widths: {} });
  });
  it('imza uyuşmazlığı hepsini düşürür; yazım baştan kurulur', () => {
    const p = { sig: 'old', widths: { name: 400 }, byClass: { m: { name: 500 } }, hidden: ['x'], shown: ['y'] };
    expect(readClassWidths(p, SIG, 'm')).toEqual({});
    expect(readPersistedHidden(p, SIG)).toEqual([]);
    expect(readPersistedShown(p, SIG)).toEqual([]);
    expect(writeClassLayout(p, SIG, 'm', { name: 1 }, [], [])).toEqual({ sig: SIG, widths: {}, byClass: { m: { name: 1 } } });
  });
  it('çıplak pre-v0.9.695 Record hâlâ düşer', () => {
    expect(readClassWidths({ name: 400 }, SIG, 'm')).toEqual({});
    expect(readPersistedWidths({ name: 400 }, SIG)).toEqual({});
  });
});

describe('Services imzası tür eklenmeden önce ve sonra AYNI', () => {
  // FAZ 2'deki beyan (yalnız imzaya giren alanlar: id, width, flex, minWidth, headerHidden).
  const BEFORE: DataTableColumn<unknown>[] = [
    { id: 'name', label: '', width: 280 }, { id: 'spanCount', label: '', width: 130 },
    { id: 'errorRate', label: '', width: 130 }, { id: 'avg', label: '', width: 120 },
    { id: 'p99', label: '', width: 120 }, { id: 'p99Delta', label: '', width: 110 },
    { id: 'apdex', label: '', width: 100 }, { id: 'lastSeen', label: '', width: 130 },
  ];
  it('Δ açık ve kapalı', () => {
    expect(columnLayoutSig(serviceColumns(true))).toBe(columnLayoutSig(BEFORE));
    expect(columnLayoutSig(serviceColumns(false)))
      .toBe(columnLayoutSig(BEFORE.map(c => (c.id === 'p99Delta' ? { ...c, headerHidden: true } : c))));
  });
});
