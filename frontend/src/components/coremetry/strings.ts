// coremetry/strings — v0.10.1619 (shadcn Faz 1 R10, operatör 2026-10-30).
// shadcn/sonner'ın SABİT İngilizce metinlerinin (Close, No results,
// Search…, Notifications …) TEK varsayılanı. Üretilen components/shadcn
// dosyaları olduğu gibi kalır: metin coremetry sarmalayıcısından prop/çocuk
// olarak geçer. Sayfa başına çeviri yok — bir sayfa farklı metin isterse
// sarmalayıcının prop'unu verir.
// 2026-12-29 — metin arayüz dilinde: her okuma katalogdan (ui.g.cm.*) o anki
// dile göre çözülür (TR metin eskisiyle aynı). Değer render sırasında okunur;
// modül düzeyinde bir sabite KOPYALANMAZ.
// strings.pin.test.ts: sarmalayıcıların bu varsayılanları kullandığını ve
// üretilen dosyalardaki İngilizce metnin sarmalayıcıda kapatıldığını çiviler.
import { langStrings } from '@/lib/langStrings';

export const CM_STRINGS = langStrings({
  close: 'ui.g.cm.close',
  cancel: 'ui.g.cm.cancel',
  noResults: 'ui.g.cm.noResults',
  suggestions: 'ui.g.cm.suggestions',
  search: 'ui.g.cm.search',
  filter: 'ui.g.cm.filter',
  filters: 'ui.g.cm.filters',
  removeFilter: 'ui.g.cm.removeFilter',
  window: 'ui.g.cm.window',
  rowActions: 'ui.g.cm.rowActions',
  commandPaletteTitle: 'ui.g.cm.commandPaletteTitle',
  commandPaletteDescription: 'ui.g.cm.commandPaletteDescription',
  selectPlaceholder: 'ui.g.cm.selectPlaceholder',
  notifications: 'ui.g.cm.notifications',
  closeToast: 'ui.g.cm.closeToast',
  detailSheet: 'ui.g.cm.detailSheet',
  openPage: 'ui.g.cm.openPage',
  sheetWidth: 'ui.g.cm.sheetWidth',
  sheetResizeHint: 'ui.g.cm.sheetResizeHint',
});

export type CmStringKey = keyof typeof CM_STRINGS;
