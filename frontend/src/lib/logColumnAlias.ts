// logColumnAlias — 2026-12-31 (operatör: "İki defa pod name var").
//
// Pod ve cluster hazır sütunları değeri bir alan zincirinden okur (POD_FIELDS /
// CLUSTER_FIELDS). Zincirdeki ham alan (`kubernetes.pod_name`) ayrıca sütun
// yapılınca aynı değer iki kez görünüyordu. Ham alan hazır sütunun kimliğine
// çevrilir; kayıtlı tercih ve eski ?cols= bağlantısı da okunurken düzelir. SAF.
import { POD_FIELDS } from './logPod';
import { CLUSTER_FIELDS } from './logCluster';

const ALIAS: ReadonlyMap<string, string> = new Map([
  ...POD_FIELDS.map(f => [f, 'pod'] as const),
  ...CLUSTER_FIELDS.map(f => [f, 'cluster'] as const),
]);

/** Alanın sütun kimliği: hazır sütunun okuduğu alansa o sütun, değilse kendisi. */
export const logColumnIdOf = (field: string): string => ALIAS.get(field) ?? field;

/** Sıra korunur; aynı sütuna çıkan alanlardan ilki kalır. */
export const canonicalLogColumns = (cols: readonly string[]): string[] =>
  [...new Set(cols.map(logColumnIdOf))];

/** Alanı sütun yap / kaldır (alan listesi ve açık satır düğmesi). */
export function toggleLogColumn(cols: readonly string[], field: string): string[] {
  const list = canonicalLogColumns(cols), id = logColumnIdOf(field);
  return list.includes(id) ? list.filter(c => c !== id) : [...list, id];
}
