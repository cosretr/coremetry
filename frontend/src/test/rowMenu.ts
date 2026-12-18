// rowMenu — Problemler listesi satır ⋯ menüsünü (liste şablonu K27, Radix
// DropdownMenu) jsdom'da açan test yardımcısı. Radix tetiği sol tuş
// pointerdown'da açar; içerik body portalına çizilir.
import './radixJsdom';
import { act } from 'react';
import { settleUntil } from './actWait';

/** Satırın ⋯ tetiği (erişilebilir ad "Satır eylemleri: …" / "Row actions: …"). */
export const rowMenuTrigger = (row: Element): HTMLButtonElement | null =>
  row.querySelector<HTMLButtonElement>('[data-row-menu] button');

/** Tetiği açar, açık menünün öğelerini döndürür. */
export async function openRowMenu(row: Element): Promise<HTMLElement[]> {
  const trig = rowMenuTrigger(row);
  if (!trig) throw new Error('satırda ⋯ menüsü yok');
  act(() => { trig.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
  await settleUntil(() => document.querySelector('[role="menu"]') !== null, 'satır menüsü açıldı');
  return [...document.querySelectorAll<HTMLElement>('[role="menu"] [role="menuitem"]')];
}

/** Açık menüden adı `label` ile başlayan öğeyi seçer (Radix onSelect click'te). */
export async function pickRowMenuItem(items: HTMLElement[], label: string): Promise<void> {
  const it = items.find(i => i.textContent?.startsWith(label));
  if (!it) throw new Error(`menüde "${label}" yok: ${items.map(i => i.textContent).join(' | ')}`);
  await act(async () => { it.click(); });
  await act(async () => { await new Promise(r => setTimeout(r, 10)); });
}
