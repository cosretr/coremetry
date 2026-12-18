import { describe, expect, it } from 'vitest';
import {
  columnLayoutSig, readClassWidths, readPersistedHidden, readPersistedShown, readPersistedWidths, writeClassLayout,
  readPersistedUnhidden, effectiveUserHidden,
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
      sig: SIG, widths: { name: 400 }, shown: ['apdex'], hidden: ['lastSeen'], hv: 1, byClass: { l: { name: 900 }, m: { name: 500 } },
    });
  });
  it('sıfırlama: genişlik, sınıflar, shown ve hidden temizlenir', () => {
    const p = { sig: SIG, widths: { name: 400 }, byClass: { l: { name: 900 } }, hidden: ['x'] };
    expect(writeClassLayout(p, SIG, 'm', {}, [], [], true)).toEqual({ sig: SIG, widths: {} });
  });
  // 2026-12-18 — gizli / açılan kolon seçimi imzadan BAĞIMSIZ (Services'e
  // sütun eklemek imzayı değiştirir; operatörün kayıtlı seçimi düşmemeli).
  // Genişlikler ve "sığmadı → göster" (shown) mühürlü kalır.
  it('imza uyuşmazlığı genişlik ve shown\'ı düşürür, gizli seçimi korur; yazım baştan kurulur', () => {
    const p = { sig: 'old', widths: { name: 400 }, byClass: { m: { name: 500 } }, hidden: ['x'], hv: 1, unhidden: ['z'], shown: ['y'] };
    expect(readClassWidths(p, SIG, 'm')).toEqual({});
    expect(readPersistedHidden(p, SIG)).toEqual(['x']);
    expect(readPersistedUnhidden(p)).toEqual(['z']);
    expect(readPersistedShown(p, SIG)).toEqual([]);
    expect(writeClassLayout(p, SIG, 'm', { name: 1 }, [], [])).toEqual({ sig: SIG, widths: {}, byClass: { m: { name: 1 } } });
  });
  // İnceleme bulgusu (2026-12-18): işaretsiz ESKİ kayıttaki gizli liste,
  // imzası bayatsa geri gelmez (her türlü tabloda; operatör o kolonu
  // imza değiştiğinden beri görüyordu). İmza tutuyorsa eskisi gibi uygulanır.
  it('işaretsiz eski kayıt: gizli liste yalnız imza tutarsa', () => {
    expect(readPersistedHidden({ sig: 'old', widths: {}, hidden: ['x'] }, SIG)).toEqual([]);
    expect(readPersistedHidden({ sig: SIG, widths: {}, hidden: ['x'] }, SIG)).toEqual(['x']);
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
  // Pin güncellemesi (2026-12-18): P50 (HEAD 2cfe5b465) ve Problem / Son
  // deploy / Takım sütunları id ekledi — imza bilerek değişti (genişlikler bir
  // kez düşer; gizli seçim artık imzadan bağımsız). Tür alanları yine imzaya
  // girmez: aşağıdaki küme bugünkü beyanın id + genişlikleri.
  BEFORE.splice(1, 0, { id: 'problems', label: '', width: 100 });
  BEFORE.splice(5, 0, { id: 'p50', label: '', width: 120 });
  BEFORE.splice(BEFORE.findIndex(c => c.id === 'lastSeen'), 0,
    { id: 'lastDeploy', label: '', width: 180 }, { id: 'team', label: '', width: 140 });
  it('Δ açık ve kapalı', () => {
    expect(columnLayoutSig(serviceColumns(true))).toBe(columnLayoutSig(BEFORE));
    expect(columnLayoutSig(serviceColumns(false)))
      .toBe(columnLayoutSig(BEFORE.map(c => (c.id === 'p99Delta' ? { ...c, headerHidden: true } : c))));
  });
});

describe('defaultHidden (2026-12-18)', () => {
  it('varsayılan gizli kolon açılmadıkça gizli; açılan kalıcı', () => {
    expect(effectiveUserHidden([], ['team', 'lastSeen'], []).sort()).toEqual(['lastSeen', 'team']);
    expect(effectiveUserHidden(['apdex'], ['team', 'lastSeen'], ['lastSeen']).sort()).toEqual(['apdex', 'team']);
  });
  it('unhidden yazılır, sıfırlamada temizlenir', () => {
    expect(writeClassLayout(null, SIG, 'm', {}, [], [], false, ['lastSeen'])).toEqual({ sig: SIG, widths: {}, unhidden: ['lastSeen'], byClass: { m: {} } });
    expect(writeClassLayout({ sig: SIG, unhidden: ['lastSeen'] }, SIG, 'm', {}, [], [], true, [])).toEqual({ sig: SIG, widths: {} });
  });
});
