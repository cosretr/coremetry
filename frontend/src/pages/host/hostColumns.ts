// hostColumns — /hosts kolonları (Host'lar planı dilim 4, operatör onayı
// 2026-12-25). Sekiz kolon açık; bölge, toplam ve kullanılan bellek, namespace
// ve node ağı "Kolonlar" menüsünde. Eski kolon kimlikleri durur: paylaşılan
// `?s_hosts=` linkleri aynı sıralamayı açar.
import type { ColumnDef } from '@/components/coremetry/DataTable';
import type { ColumnModel } from '@/lib/columnModel';
import { t, type Lang } from '@/lib/i18n';
import type { RowAttention } from './hostListAttention';
import { cpuSort } from './hostList';
import { hostStatus, isSilent, serverSort, type HostListRow } from './hostRows';

type Row = HostListRow;
export type AttMap = ReadonlyMap<string, RowAttention>;

export const netBps = (r: Row): number | null => {
  const n = r.node;
  return n && (n.netInBps != null || n.netOutBps != null) ? (n.netInBps ?? 0) + (n.netOutBps ?? 0) : null;
};
/** Pod satırında system.* toplamı node'undur: yazılmaz. */
export const memTotalOf = (r: Row): number | null => (r.cls === 'pod' ? null : r.node?.memCapacityBytes ?? r.memTotalBytes ?? null);

export const DEFAULT_SORT = { id: 'attention', dir: 'desc' } as const;

export const AGENT_COL = 'agentVersion';
/** "1.0.9" < "1.0.26": sayılar eşit uzunlukta karşılaştırılır. Sürümü olmayan satır hep sonda. */
export const versionSort = (v: string): string | null => (v ? v.replace(/\d+/g, d => d.padStart(8, '0')) : null);

export const hostCols = (lang: Lang, att: AttMap): ColumnDef<Row>[] => [
  { id: 'host', label: 'Host', type: 'entity', sortValue: r => r.host, naturalDir: 'asc', width: 250, minWidth: 180, flex: true, priority: 1 },
  { id: 'kind', label: t('hoststack.col.kind', lang), sortValue: r => r.kinds.join(' · '), naturalDir: 'asc', width: 120, minWidth: 90, priority: 2 },
  { id: 'attention', label: t('hoststack.col.attention', lang), sortValue: r => att.get(r.key)?.rank ?? 0, width: 230, minWidth: 150, priority: 1 },
  { id: 'server', label: t('hosts.col.where', lang), sortValue: serverSort, naturalDir: 'asc', width: 200, minWidth: 130, priority: 2 },
  { id: 'services', label: t('hosts.col.services', lang), sortValue: r => r.services.join(','), naturalDir: 'asc', width: 160, minWidth: 110, priority: 3 },
  { id: 'cpuPct', label: 'CPU', sortValue: cpuSort, numeric: true, width: 150, minWidth: 130, priority: 1 },
  { id: 'memPct', label: t('hosts.col.mem', lang), sortValue: r => r.usage.memPct, numeric: true, width: 170, minWidth: 150, priority: 1 },
  // Pay 0: ajan sütunu sığmayıp gizlenince düğmenin yeri için "Servisler" de düşmesin (1366 px ekran).
  { id: 'up', label: t('hosts.col.status', lang), sortValue: r => hostStatus(r, 0, lang).rank, naturalDir: 'asc', width: 130, minWidth: 110, priority: 1, hiddenAffordPx: 0 },
  { id: 'namespace', label: 'Namespace', sortValue: r => r.pod?.namespace ?? null, naturalDir: 'asc', width: 130, minWidth: 90, priority: 4, defaultHidden: true },
  { id: 'memBytes', label: t('hosts.now.memUsed', lang), sortValue: r => (isSilent(r) && !r.node ? null : r.usage.memUsed), numeric: true, width: 130, minWidth: 100, priority: 4, defaultHidden: true },
  { id: 'zone', label: t('hosts.col.zone', lang), sortValue: r => r.zone || null, naturalDir: 'asc', width: 100, minWidth: 70, priority: 4, defaultHidden: true, tone: () => 'muted' },
  { id: 'net', label: t('hosts.col.net', lang), sortValue: netBps, numeric: true, width: 110, minWidth: 90, priority: 4, defaultHidden: true },
  // Host'un fiziksel belleği (system.memory.usage) ya da node kapasitesi.
  { id: 'memTotal', label: t('hosts.now.memTotal', lang), sortValue: memTotalOf, numeric: true, width: 120, minWidth: 90, priority: 4, defaultHidden: true },
  // Yalnız ajanı olan sunucu varken çizilir (hostColumnModel). Son sırada ve öncelik 4: dar ekranda ilk gizlenen.
  { id: AGENT_COL, label: t('hosts.col.agent', lang), sortValue: r => versionSort(r.agentVersion), width: 110, minWidth: 90, priority: 4 },
  // Eski "Last seen" sıralaması paylaşılan linklerde yaşar; yaş "Durum"da yazar.
  { id: 'lastSeen', label: t('hosts.col.lastSeen', lang), sortValue: r => r.lastSeen || null, headerHidden: true },
];
export const SORT_IDS = hostCols('en', new Map()).map(c => c.id);
/** Ajanı olan sunucu yoksa sütun düşer. Tanım her durumda aynı kalır: sütun okuma bitince belirince
 *  operatörün kayıtlı genişlikleri silinmesin (columnLayoutSig bildirilen kolonlardan). */
export const hostColumnModel = (hasAgent: boolean): ColumnModel => ({ v: 1, order: SORT_IDS, hidden: hasAgent ? [] : [AGENT_COL], sig: 'hosts' });
