// entityTrio/failedSections — v0.10.2721 (H4, H5): servis sayfasının okunamayan
// bölümleri. SAF. Sekmelerin üstündeki tek satır bu adları yazar; bölümün kendisi
// "veri yok" değil "okunamadı" der.

import type { OverviewTile } from '@/pages/service/Overview';

export type FailedSection = OverviewTile | 'problems' | 'service' | 'operations' | 'endpoints' | 'pods' | 'anomalies' | 'changes' | 'runtime' | 'servers' | 'owner';

/** Paketin bu sayfada çizilen bölümleri: Problem'leri sayfa ayrıca okur, sürümler beklenmez. */
const BUNDLE_SECTIONS = ['service', 'operations', 'endpoints'] as const;

interface BundleRead { isError: boolean; data?: { failed?: string[] | null } | null }

/** Bütün okuma düştüyse üç bölüm de, sunucu 200 ile bölüm adı bildirdiyse yalnız onlar. */
export function failedBundleSections(b: BundleRead): FailedSection[] {
  if (b.isError) return [...BUNDLE_SECTIONS];
  return BUNDLE_SECTIONS.filter(k => b.data?.failed?.includes(k));
}

export function failedSections(i: { problems: boolean; tiles?: readonly OverviewTile[]; bundle: BundleRead; pods: boolean; anomalies: boolean;
  changes?: boolean; runtime?: boolean; servers?: boolean; owner?: boolean }): FailedSection[] {
  return [
    ...(i.problems ? ['problems' as const] : []),
    ...(i.tiles ?? []),
    ...failedBundleSections(i.bundle),
    ...(i.pods ? ['pods' as const] : []),
    ...(i.anomalies ? ['anomalies' as const] : []),
    ...(['changes', 'runtime', 'servers', 'owner'] as const).filter(k => i[k]),
  ];
}
