// heatmapQuery — /traces "Isı haritası" sekmesinin sorgu süzgeci (sade tema dilim 5, karar 9a). SAF.
// Uç /api/spans/heatmap ham span okur ve düz FilterExpr listesi alır; listenin taşıyıp ucun
// taşıyamadığı süzgeçler `unapplied` ile SÖYLENİR (sessizce düşen süzgeç yanlış dağılım gösterir).
import type { FilterExpr } from '@/lib/types';
import type { TracesBasic } from './filterDraft';

export type HeatmapUnapplied = 'search' | 'duration' | 'services' | 'root' | 'group';

export function tracesHeatmapQuery({ basic, chips, env, cluster, grouped }: {
  basic: TracesBasic; chips: readonly FilterExpr[]; env?: string; cluster?: string; grouped: boolean;
}): { filters: FilterExpr[]; unapplied: HeatmapUnapplied[] } {
  const f: FilterExpr[] = [];
  if (basic.service) f.push({ k: 'service.name', op: '=', v: [basic.service] });
  if (basic.op) f.push({ k: 'name', op: '=', v: [basic.op] });
  if (basic.hasError) f.push({ k: 'status_code', op: '=', v: ['error'] });
  if (env) f.push({ k: 'deployment.environment', op: '=', v: [env] });
  if (cluster) f.push({ k: 'k8s.cluster.name', op: '=', v: [cluster] });
  if (!grouped) f.push(...chips);
  // Giriş span'leri: istemci ve iç span'ler servisin kendi süresiymiş gibi okunmasın. Süzgeç türü
  // zaten seçiyorsa ona dokunulmaz.
  if (!f.some(x => x.k === 'kind')) f.push({ k: 'kind', op: 'IN', v: ['server', 'consumer'] });
  const unapplied: HeatmapUnapplied[] = [];
  if (basic.search) unapplied.push('search');
  if (basic.minMs || basic.maxMs) unapplied.push('duration');
  if (basic.requireServices.length > 0) unapplied.push('services');
  if (basic.rootOnly) unapplied.push('root');
  if (grouped) unapplied.push('group');
  return { filters: f, unapplied };
}

/** Sütun sayısı: dakikada bir, 40–120 (sunucu önbellek anahtarı sınırlı kalsın). */
export const heatmapColumns = (fromNs: number, toNs: number): number =>
  Math.min(120, Math.max(40, Math.round((toNs - fromNs) / 60e9)));

/** Hacim şeridinin taşıyamadığı süzgeçler (metric-batch: süre, birlikte geçen servisler; span
 *  sayarken kök). Liste uygular, şerit uygulamaz; sayfa bunu yazar. */
export function stripUnapplied(basic: TracesBasic, scope: 'entry' | 'spans'): HeatmapUnapplied[] {
  const out: HeatmapUnapplied[] = [];
  if (basic.minMs || basic.maxMs) out.push('duration');
  if (basic.requireServices.length > 0) out.push('services');
  if (basic.rootOnly && scope === 'spans') out.push('root');
  return out;
}

/** Kutunun alt sınırı → "en az süre" süzgeci; kutu en alt satıra değiyorsa (0) yok. */
export const heatmapMinMs = (lowDurMs: number): string | undefined =>
  lowDurMs > 0 ? String(Math.round(lowDurMs * 100) / 100) : undefined;
