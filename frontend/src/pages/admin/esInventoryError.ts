import { uiT } from '@/lib/i18n';

// Index listesi okunamadı hatası → düz cümle. 403 yalnız listenin yetkisidir
// (log araması çalışır), 401 anahtarın kendisidir; diğer hatalar ham metniyle
// gösterilir. Metinler: internal/logstore/elasticsearch.go catIndicesError.
export function esInventoryErrorText(err: string): string {
  if (err.includes('`monitor` privilege')) return uiT('ui.m.esInventoryNoMonitor');
  if (err.includes('rejected the credential')) return uiT('ui.m.esInventoryKeyRejected');
  return uiT('ui.m.couldNotReadTheIndexInventory', { a: err });
}
