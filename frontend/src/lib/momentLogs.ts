// momentLogs — v0.10.2530: "Bu anın logları" bağlantısı (Logs SAYFASI, bir pod'un ya da servisin bir
// anın çevresindeki logları). v0.10.2529'da kaldırılan varlık görünümü trace çekmecesinin tek işleviydi;
// artık trace sayfasının span detayında. Üretici tek: logsHref (pencere zorunlu); pod kapsamı başlığın
// pod "Logs" düğmesiyle (entityTrio/headLinks) AYNI pil — pod alanı ES aday listesinin ilki.
import { logsHref } from './logsUrl';
import { encodeFiltersParam } from './logFilters';
import { POD_FIELDS } from './logPod';

/** ±5 dk — varlık görünümünün sabit an penceresi (entityTrio/data.ts momentWindow); çekmecenin
 *  "Logs at this moment" bağlantısı Log sekmesini bu pencereyle açardı. */
export const MOMENT_LOG_HALF_NS = 300e9;

/** Pod adına tam eşleşme pili (/logs `filters=`). */
export function podLogsFilterParam(pod: string): string {
  return encodeFiltersParam([{ key: POD_FIELDS[0], value: pod, negated: false, disabled: false }]);
}

/** /logs — an ±5 dk; pod varsa pod pili, yoksa servis süzgeci. An ya da kapsam yoksa ''. */
export function momentLogsHref(o: { atNs: number; pod?: string; service?: string }): string {
  if (!(o.atNs > 0) || !(o.pod || o.service)) return '';
  return logsHref({
    window: { fromNs: o.atNs - MOMENT_LOG_HALF_NS, toNs: o.atNs + MOMENT_LOG_HALF_NS },
    ...(o.pod ? { filters: podLogsFilterParam(o.pod) } : { service: o.service }),
  });
}
