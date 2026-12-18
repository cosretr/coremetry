// columnsMenu — "Kolonlar ▾" (liste şablonu FAZ 3, mockup K4) saf modeli.
// Kaynak DataTable'ın kendi durumu (yapısal tip; lib ui içe aktarmaz):
// göster/gizle aynı storageKey'deki `hidden`a, "sığmadı → göster" mevcut
// `shown`a, sıfırla dt.resetLayout'a yazar. Başlıktaki ⋯ menüsü aynen kalır.

export interface ColumnsMenuSource {
  visibleColumns: readonly { id: string; label: string; kind?: string; hideable?: boolean }[];
  userHidden: ReadonlySet<string>;
  /** 2026-12-18 — varsayılan gizli kolonlar (yoksa boş): sıfırlanabilirlik bunlara göre. */
  defaultHidden?: ReadonlySet<string>;
  fitHidden: ReadonlySet<string>;
  forcedShown: ReadonlySet<string>;
  colWidths: Record<string, number>;
  setColumnHidden: (id: string, hidden: boolean) => void;
  setColumnShown: (id: string, shown: boolean) => void;
  resetLayout: () => void;
}

export interface ColumnsMenuRow {
  id: string;
  label: string;
  checked: boolean;
  /** Kimlik kolonu: hep görünür, işaret kaldırılamaz. */
  locked: boolean;
}

export interface ColumnsMenuModel {
  rows: ColumnsMenuRow[];
  /** Bu genişlikte sığmadığı için gizlenenler ("Göster: X"). */
  didntFit: { id: string; label: string }[];
  /** Tetikteki +N: yalnız sığmayan (kullanıcının gizlediği işaretsiz satırda görünür). */
  hiddenCount: number;
  resettable: boolean;
}

export function columnsMenuModel(src: ColumnsMenuSource): ColumnsMenuModel {
  const cols = src.visibleColumns;
  const first = cols[0]?.id;
  const rows = cols
    .filter(c => c.kind !== 'actions')
    .map(c => ({
      id: c.id,
      label: c.label || c.id,
      checked: !src.userHidden.has(c.id),
      locked: c.id === first || c.hideable === false,
    }));
  const didntFit = cols.filter(c => src.fitHidden.has(c.id)).map(c => ({ id: c.id, label: c.label || c.id }));
  return {
    rows,
    didntFit,
    hiddenCount: didntFit.length,
    resettable: Object.keys(src.colWidths).length > 0 || src.forcedShown.size > 0 || hiddenChanged(src.userHidden, src.defaultHidden),
  };
}

/** SAF: kullanıcı-gizli küme varsayılan gizli kümeden farklı mı (sıfırlama anlamlı mı). */
export function hiddenChanged(userHidden: ReadonlySet<string>, defaultHidden?: ReadonlySet<string>): boolean {
  const def = defaultHidden ?? new Set<string>();
  if (userHidden.size !== def.size) return true;
  for (const id of userHidden) if (!def.has(id)) return true;
  return false;
}
