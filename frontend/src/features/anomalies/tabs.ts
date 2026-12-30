/**
 * Exceptions sayfası sekmeleri (v0.10.751; operatör: "Inbox ignore hariç
 * hepsi statüsüyle gözüksün, ignore edilenler sekmede").
 *
 * Inbox = ignored hariç HER durum (new, acknowledged, regressed, resolved)
 * — satır durum rozetiyle ayrışır; sunucu kovası `state=inbox`. Diğer
 * sekmeler daraltıcı süzgeç. `?tab=open` eski Inbox adresi (v0.6-v0.10.750):
 * ayrıştırıcı onu inbox'a çevirir ki kayıtlı görünüm / paylaşılan link
 * bir sekmeye düşmeye devam etsin.
 */
import { t, type Lang, uiT } from '@/lib/i18n';

export interface ExceptionTab {
  key: string;
  label: string;
  hint: string;
}

export const EXCEPTION_TABS: ExceptionTab[] = [
  { key: 'inbox',        get label() { return uiT('ui.m.inbox'); },        hint: 'Ignored hariç her durum: new + acknowledged + regressed + resolved' },
  { key: 'new',          get label() { return uiT('ui.m.open3'); },         get hint() { return uiT('ui.m.untouchedSinceFirstOccurrence'); } }, // v0.8.382: NEW is the first-seen badge
  { key: 'acknowledged', get label() { return uiT('ui.m.acknowledged'); }, get hint() { return uiT('ui.m.someoneIsOnIt'); } },
  { key: 'regressed',    get label() { return uiT('ui.m.regressed'); },    get hint() { return uiT('ui.m.resolvedButHappeningAgain'); } },
  { key: 'resolved',     get label() { return uiT('ui.m.resolved'); },     get hint() { return uiT('ui.m.closedOut'); } },
  { key: 'ignored',      get label() { return uiT('ui.m.ignored'); },      get hint() { return uiT('ui.m.permanentlySilenced'); } },
];

export const EXCEPTION_TAB_DEFAULT = 'inbox';

/** v0.10.2289 — sekme ipucu arayüz dilinde: Türkçe olan tek ipucu (inbox)
 *  katalogda (TR değeri `hint` alanıyla birebir aynı); diğerleri zaten
 *  İngilizce, iki dilde de bugünkü gibi. */
export function exceptionTabHint(tab: ExceptionTab, lang: Lang = 'tr'): string {
  return tab.key === 'inbox' ? t('excl.tab.inbox.hint', lang) : tab.hint;
}

/** URL `?tab=` → sekme anahtarı. Boş/bilinmeyen → inbox; eski `open` → inbox. */
export function resolveExceptionTab(raw: string | null | undefined): string {
  const v = (raw ?? '').trim();
  if (!v || v === 'open') return EXCEPTION_TAB_DEFAULT;
  return EXCEPTION_TABS.some(t => t.key === v) ? v : EXCEPTION_TAB_DEFAULT;
}
