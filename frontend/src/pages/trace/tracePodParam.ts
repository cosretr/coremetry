// tracePodParam — v0.10.2530: /trace `?pod=` (bağlantının açıldığı pod; yazan lib/traceHref `pod`).
// Varlık görünümünün pod sayfasından açılan trace'te şelale o pod'da koşan span'leri vurgular
// (v0.10.2529'da kaldırılan çekmecenin "bu pod" işareti). Parametre yoksa sayfa aynen.
import { urlSpec, zParam, zText, readUrlParams } from '@/lib/urlSchema';
import type { SpanRow } from '@/lib/types';

// k8s pod adı ≤ 253 karakter (DNS alt alan adı sınırı).
export const TRACE_POD_SPEC = urlSpec({ pod: zParam(zText(253), '') });

/** SAF: adres → vurgulanacak pod adı ('' = yok). */
export function readTracePod(sp: URLSearchParams): string {
  return readUrlParams(sp, TRACE_POD_SPEC).pod;
}

/** SAF: o pod'da koşan span kimlikleri (yüklü span'lerin resource özniteliklerinden; ek istek yok).
 *  Pod yoksa ya da eşleşen span yoksa undefined — şelale sınıf eklemez. */
export function podSpanIds(spans: readonly Pick<SpanRow, 'spanId' | 'resourceAttributes'>[] | null | undefined, pod: string): Set<string> | undefined {
  if (!pod || !spans?.length) return undefined;
  const ids = new Set<string>();
  for (const s of spans) if (s.resourceAttributes?.['k8s.pod.name'] === pod) ids.add(s.spanId);
  return ids.size ? ids : undefined;
}
