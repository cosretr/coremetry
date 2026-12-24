// spanRow — v0.10.2695. Endpoint'in span satırı nasıl okunur: tek tanım, üç
// okuyucu (klasik sayfa, yeni görünümün şeridi ve Metrik sekmesi). Bileşensiz
// ki veri kancaları (entityTrio/data.ts) çizim kodunu çekmesin.
import type { api } from '@/lib/api';
import type { EndpointRow } from '@/lib/types';
import { endpointScopeMethod, type EndpointRef } from './endpointParam';

/** SAF — endpoint'in TEK satırı: tam yol + method kapsamı (EP-12, EP-3), alt dize araması değil. */
export function spanRowParams({ refObj, entry, from, to, env, cluster, compare }: {
  refObj: EndpointRef; entry?: 'rpc'; from: number; to: number; env?: string; cluster?: string; compare?: boolean;
}): Parameters<typeof api.endpoints>[0] {
  const method = endpointScopeMethod(refObj, entry);
  return {
    from, to, service: refObj.service, path: refObj.path,
    cluster: cluster || undefined, env: env || undefined,
    ...(method ? { method } : {}),
    limit: 5, // anahtar tek; pay yalnız savunma
    compare: compare ? 'prior' : undefined,
    groupBy: refObj.sig ? 'signature' : undefined,
    sort: 'calls', dir: 'desc', entry,
  };
}

/** SAF — satır okuması düştüyse gösterilecek metin. RPC girişinin ortam / cluster süzgeciyle okuması
 *  YOK (sunucu açıkça reddeder); çaresi süzgeci kaldırmaktır, tekrar denemek değil. */
export type SpanFailKey = 'ep.span.failed' | 'ep.span.rpcScope';
export const spanFailKey = (isError: boolean, o: { entry?: 'rpc'; env?: string; cluster?: string }): SpanFailKey | undefined =>
  (!isError ? undefined : o.entry === 'rpc' && (o.env || o.cluster) ? 'ep.span.rpcScope' : 'ep.span.failed');

/** SAF — okunan satırlardan endpoint'in kendisi. */
export const spanRowOf = (rows: readonly EndpointRow[] | null | undefined, ref: Pick<EndpointRef, 'service' | 'path'>): EndpointRow | undefined =>
  (rows ?? []).find(r => r.service === ref.service && r.path === ref.path);
