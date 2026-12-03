// entityTrio/headLinks — v0.10.2529 (operatör: "Logs page, Traces page gelsin; diğer tab'lara gerek
// yok"): başlığın Logs / Traces SAYFASI düğmelerinin adresleri. Mevcut üreticiler (logsHref,
// tracesPivotHref) üzerinden; pencere sayfa aralığı, seviye süzgeci yok.
import { logsHref } from '@/lib/logsUrl';
import { tracesPivotHref } from '@/lib/pivotHref';
import { encodeFiltersParam } from '@/lib/logFilters';
import { POD_FIELDS } from '@/lib/logPod';
import type { TimeRange } from '@/lib/types';

export interface HeadLinkScope { window: TimeRange; service?: string; cluster?: string; env?: string; pod?: string }

/** /logs — servis (+ cluster / ortam) kapsamı; pod verilirse pod alanına TAM eşleşme pili. Pod alanı
 *  ES aday listesinin ilki (lib/logPod POD_FIELDS = Go esPodFields; klasik pod sayfasıyla aynı pil). */
export function entityLogsHref(o: HeadLinkScope): string {
  return logsHref({
    window: o.window, ...(o.service ? { service: o.service } : {}), ...(o.cluster ? { cluster: o.cluster } : {}), ...(o.env ? { env: o.env } : {}),
    ...(o.pod ? { filters: encodeFiltersParam([{ key: POD_FIELDS[0], value: o.pod, negated: false, disabled: false }]) } : {}),
  });
}

/** /traces — pod'a (k8s.pod.name, Traces sekmesiyle aynı süzgeç) tam eşleşme, sayfa aralığı. */
export function podTracesHref(o: Omit<HeadLinkScope, 'env'> & { pod: string }): string {
  return tracesPivotHref({
    window: o.window, ...(o.service ? { service: o.service } : {}), ...(o.cluster ? { cluster: o.cluster } : {}),
    filters: JSON.stringify([{ k: 'k8s.pod.name', op: '=', v: [o.pod] }]),
  });
}
