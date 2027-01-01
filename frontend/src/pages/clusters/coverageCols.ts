import type { ColumnDef } from '@/components/coremetry/DataTable';
import { t, type Lang } from '@/lib/i18n';
import type { CoverageWorkload } from '@/lib/types';

// "Nasıl izlenir" düğmesi İz hücresindedir: ayrı sütun dar kapta Tür ve Servis'i
// gizliyordu. Eşikler değişmesin diye İz'in tabanına eklenen 8 px addan düşülür.
// Başlıklar (EN: Pods, Traces, Metrics, Logs) ve Deployment sığsın diye verilen 52 px Namespace, Servis ve
// addan alındı; tabanların toplamı değişirse dar ekranda fazladan sütun gizlenir.
export function workloadCols(lang: Lang, singleCluster: boolean): ColumnDef<CoverageWorkload>[] {
  const cols: ColumnDef<CoverageWorkload>[] = [
    { id: 'status', label: t('coverage.col.status', lang), width: 104, minWidth: 92, priority: 1 },
    { id: 'name', label: t('coverage.col.name', lang), flex: true, minWidth: 144, priority: 1, ownLink: true },
    { id: 'namespace', label: t('coverage.col.namespace', lang), width: 150, minWidth: 88, priority: 2 },
    { id: 'kind', label: t('coverage.col.kind', lang), width: 110, minWidth: 96, priority: 3 },
    { id: 'pods', label: t('coverage.col.pods', lang), width: 60, minWidth: 54, numeric: true, priority: 2 },
    { id: 'trace', label: t('coverage.col.trace', lang), width: 68, minWidth: 66, priority: 1, ownLink: true },
    { id: 'metric', label: t('coverage.col.metric', lang), width: 68, minWidth: 68, priority: 1 },
    { id: 'log', label: t('coverage.col.log', lang), width: 52, minWidth: 50, priority: 3 },
    { id: 'service', label: t('coverage.col.service', lang), width: 160, minWidth: 66, priority: 2 },
    { id: 'team', label: t('coverage.col.team', lang), width: 120, minWidth: 84, priority: 3 },
    { id: 'lastTrace', label: t('coverage.col.lastTrace', lang), width: 120, minWidth: 96, priority: 3, tone: () => 'muted' },
  ];
  // Filo görünümünde cluster sütunu: namespace'in önünde.
  if (!singleCluster) cols.splice(2, 0, { id: 'cluster', label: t('coverage.by.cluster', lang), width: 130, minWidth: 90, priority: 2 });
  return cols;
}
