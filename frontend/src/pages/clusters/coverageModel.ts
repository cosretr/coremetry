// coverageModel — kapsama haritası dilim 1 (docs/specs/coverage-map-spec.md):
// Kapsama sekmesinin SAF yardımcıları (vitest'li). Kırılım satırına tık →
// listenin süzgeci (?cvGroup= anahtarı → cluster / namespace / takım);
// sinyal → hücre glifi; özet → kapsanan oran.
import type { CoverageGroup, CoverageGroupBy, CoverageSignal, CoverageSource, CoverageWorkload } from '@/lib/types';

/** Sunucunun takımsız grup anahtarı (entity.TeamlessKey). */
export const TEAMLESS_KEY = '-';

export interface CoverageListFilter {
  cluster?: string;
  namespace?: string;
  team?: string;
}

/**
 * ?cvGroup= anahtarını listenin süzgecine çevirir. Anahtar biçimi sunucuyla
 * aynı: cluster → cid; namespace → "cid/ns"; team → takım ya da "-".
 * `scopeCluster` (detay sayfasının cluster'ı) her zaman korunur.
 */
export function groupFilter(by: CoverageGroupBy, key: string, scopeCluster = ''): CoverageListFilter {
  const out: CoverageListFilter = scopeCluster ? { cluster: scopeCluster } : {};
  if (!key) return out;
  if (by === 'team') return { ...out, team: key };
  if (by === 'namespace') {
    const i = key.indexOf('/');
    if (i <= 0) return out;
    return { cluster: scopeCluster || key.slice(0, i), namespace: key.slice(i + 1) };
  }
  return { cluster: scopeCluster || key };
}

/** Grup satırının etiketi: cluster id → Remote Cluster adı. */
export function groupLabel(g: CoverageGroup, by: CoverageGroupBy, names: ReadonlyMap<string, string>, teamless: string, singleCluster: boolean): string {
  if (by === 'team') return g.key === TEAMLESS_KEY ? teamless : g.key;
  const name = names.get(g.clusterId ?? '') ?? g.clusterId ?? g.key;
  if (by === 'namespace') return singleCluster ? (g.namespace ?? '') : `${name} / ${g.namespace ?? ''}`;
  return name;
}

/** Kapsanan oran (0..1): Tam / (Toplam − Bilinmiyor). Payda 0 → null. */
export function coveredRatio(g: Pick<CoverageGroup, 'total' | 'full' | 'unknown'>): number | null {
  const known = g.total - g.unknown;
  return known > 0 ? g.full / known : null;
}

/** Sinyal hücresi: ✓ / — / ? ; bayat iz ayrı sözcük (çağıran çevirir). */
export function signalGlyph(s: CoverageSignal): '✓' | '—' | '?' | 'stale' {
  switch (s) {
    case 'yes': return '✓';
    case 'no': return '—';
    case 'stale': return 'stale';
    default: return '?';
  }
}

/** Cluster id → ad (kaynak satırlarından). */
export function clusterNames(sources: readonly CoverageSource[]): Map<string, string> {
  return new Map(sources.map(s => [s.clusterId, s.cluster]));
}

/** "Nasıl izlenir" yalnız iz göndermediği BİLİNEN uygulama satırında: Bilinmiyor
 *  ve bayat iz hariç; sistem namespace'lerine izleme önerilmez. */
export function canInstrument(w: Pick<CoverageWorkload, 'signals' | 'system'>): boolean {
  return w.signals.trace === 'no' && !w.system;
}
