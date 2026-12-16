import { describe, expect, it, vi } from 'vitest';
import { columnsMenuModel, type ColumnsMenuSource } from './columnsMenu';

const src = (over: Partial<ColumnsMenuSource> = {}): ColumnsMenuSource => ({
  visibleColumns: [
    { id: 'name', label: 'Service' }, { id: 'spans', label: 'Spans' },
    { id: 'apdex', label: 'Apdex' }, { id: 'act', label: 'Actions', kind: 'actions' },
  ],
  userHidden: new Set(), fitHidden: new Set(), forcedShown: new Set(), colWidths: {},
  setColumnHidden: vi.fn(), setColumnShown: vi.fn(), resetLayout: vi.fn(),
  ...over,
});

describe('columnsMenuModel', () => {
  it('eylem kolonu yok; ilk kolon (kimlik) ve hideable:false kilitli', () => {
    const m = columnsMenuModel(src({ visibleColumns: [{ id: 'name', label: 'Service' }, { id: 'x', label: 'X', hideable: false }, { id: 'y', label: 'Y' }] }));
    expect(m.rows.map(r => [r.id, r.locked])).toEqual([['name', true], ['x', true], ['y', false]]);
    expect(columnsMenuModel(src()).rows.map(r => r.id)).toEqual(['name', 'spans', 'apdex']);
  });
  it('kullanıcının gizlediği işaretsiz; +N yalnız sığmayan', () => {
    const m = columnsMenuModel(src({ userHidden: new Set(['spans']), fitHidden: new Set(['apdex']) }));
    expect(m.rows.find(r => r.id === 'spans')!.checked).toBe(false);
    expect(m.didntFit).toEqual([{ id: 'apdex', label: 'Apdex' }]);
    expect(m.hiddenCount).toBe(1);
  });
  it('sıfırla yalnız kayıtlı bir şey varken etkin', () => {
    expect(columnsMenuModel(src()).resettable).toBe(false);
    expect(columnsMenuModel(src({ userHidden: new Set(['spans']) })).resettable).toBe(true);
    expect(columnsMenuModel(src({ colWidths: { name: 300 } })).resettable).toBe(true);
    expect(columnsMenuModel(src({ forcedShown: new Set(['apdex']) })).resettable).toBe(true);
  });
});
