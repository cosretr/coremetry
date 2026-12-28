// lib/metricsExplorer/pointPivot.ts — grafikte tıklanan andan trace ve
// loglara. SAF. Metriğin etiketleri Prometheus yazımında, trace süzgeci OTel
// adlarında: bilinen etiketler çevrilir, çevrilemeyen `skipped`a yazılır ki
// açılan liste grafikten geniş olduğunu söylesin.
import { logsHref } from '@/lib/logsUrl';
import { tracesPivotHref } from '@/lib/pivotHref';
import type { FilterExpr } from '@/lib/types';
import { encodeFilters } from '@/lib/urlState';
import { matcherText, rateWindowSec } from './compile';
import type { MxFn, MxQuery } from './model';

const ATTR: Record<string, string> = {
  http_route: 'http.route', http_request_method: 'http.method', http_response_status_code: 'http.status_code',
  rpc_method: 'rpc.method', rpc_service: 'rpc.service', db_system: 'db.system',
  messaging_destination_name: 'messaging.destination.name', messaging_system: 'messaging.system',
  k8s_pod_name: 'k8s.pod.name', k8s_namespace_name: 'k8s.namespace.name', host_name: 'host.name',
};
const CLUSTER = new Set(['k8s_cluster_name', 'cluster']);

/**
 * pointWindow — noktanın okuduğu süre. Hız ve yüzdelik geriye bakar: 21:32
 * noktası son 5 dakikanın hesabıdır, yalnız o dakikayı açmak yanlış trace'leri
 * gösterirdi.
 */
export function pointWindow(fromNs: number, toNs: number, stepSec: number, fn: MxFn | undefined): { fromNs: number; toNs: number } {
  const point = (fromNs + toNs) / 2;
  const back = fn === undefined || fn === 'raw' ? stepSec : fn === 'increase' ? stepSec : rateWindowSec(stepSec);
  return { fromNs: Math.round(point - back * 1e9), toNs: Math.round(point) };
}

export interface PointPivot {
  traces: string;
  logs: string;
  service: string;
  skipped: string[];
}

export function pointPivot(q: MxQuery | undefined, w: { fromNs: number; toNs: number }, cluster: string, scopeLabel: string): PointPivot {
  let service = '';
  let scoped = cluster;
  const chips: FilterExpr[] = [];
  const skipped: string[] = [];
  for (const f of q?.filters ?? []) {
    const exact = f.op === '=' || f.op === '!=';
    if (f.k === 'service_name' && f.op === '=') service = f.v;
    else if ((f.k === scopeLabel || CLUSTER.has(f.k)) && f.op === '=') scoped = f.v;
    else if (exact && f.v && ATTR[f.k]) chips.push({ k: ATTR[f.k], op: f.op as '=' | '!=', v: [f.v] });
    else skipped.push(matcherText(f));
  }
  return {
    service, skipped,
    traces: tracesPivotHref({ window: w, service, cluster: scoped, filters: encodeFilters(chips), view: 'list' }),
    logs: logsHref({ window: w, service, cluster: scoped }),
  };
}
