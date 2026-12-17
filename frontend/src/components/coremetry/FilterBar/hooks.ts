// coremetry/FilterBar/hooks — filtre çubuğu FAZ 3 kancaları.
//   · useApplyShortcut: çubuğu saran öğenin onKeyDown'ına verilir. React
//     olayları portal içinden de kabarcıklandığı için açık parçalarda
//     (Popover / menü) da çalışır; parça önce kendi taslağını bitirir
//     (FilterValuePicker), sonra olay buraya gelir.
//   · useFilterUndo: Geri al bildiriminin tek yuvası (son kaldırılan kazanır).
import { useCallback, useRef, useState, type KeyboardEvent } from 'react';
import { isApplyShortcut } from './fbParts';
import type { UndoEntry } from './FilterUndo';

/** ⌘Enter / Ctrl+Enter → onApply. Olay başka biri tarafından "harcanmış" olsa da çalışır. */
export function useApplyShortcut(onApply: () => void): (e: KeyboardEvent) => void {
  return (e: KeyboardEvent) => {
    if (!isApplyShortcut(e)) return;
    e.preventDefault();
    onApply();
  };
}

export function useFilterUndo() {
  const [entry, setEntry] = useState<UndoEntry | null>(null);
  const seq = useRef(0);
  const show = useCallback((e: Omit<UndoEntry, 'id'>) => setEntry({ ...e, id: ++seq.current }), []);
  const dismiss = useCallback(() => setEntry(null), []);
  return { entry, show, dismiss };
}
