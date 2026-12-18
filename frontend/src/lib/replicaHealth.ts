/**
 * replicaHealth — System › Overview "ClickHouse replicas" bölümünün saf yarısı
 * (operatör isteği 2026-12-18). Kararlar sunucuda (chstore.replicaHostVerdict,
 * eşikler orada adlı sabit); burada yalnız özet cümlesi ve sorunların düz
 * sözcüklerle anlatımı.
 *
 * Tipler Go `chstore.ReplicaHealth` / `ReplicaHealthHost` aynası. lib/types.ts
 * yerine burada: bu yüzeyin tek tüketicisi bu dosya + panel.
 */

export type ReplicaHealthState = 'ok' | 'attention' | 'unknown' | 'single_node';
export type ReplicaHostState = 'ok' | 'warn' | 'bad';
export type ReplicaIssue = 'unreachable' | 'readonly' | 'session_expired' | 'delay' | 'inactive_peers' | 'no_replica_status';

export interface ReplicaHealthHost {
  host: string;
  shard: number;    // 0 = küme tanımında eşlenemedi
  replica: number;  // 0 = bilinmiyor
  reachable: boolean;
  tables: number;
  readonly: number;
  sessionExpired: number;
  maxDelayS: number;
  queue: number;
  inactivePeers: number;
  /** Answered the identity query but missing from system.replicas while peers reported tables. */
  missingReplicas?: boolean;
  state: ReplicaHostState;
  issues: ReplicaIssue[];
}

export interface ReplicaHealth {
  state: ReplicaHealthState;
  reason?: string;
  total: number;
  healthy: number;
  attention: number;
  shards: number;
  hosts: ReplicaHealthHost[];
  checkedAt: number;
  /** Admin dışı rol: host listesi ve ham gerekçe sunucuda çıkarıldı. */
  limited?: boolean;
}

/** Sunucudaki ReplicaDelayBadS — yalnız renk için (karar sunucuda). */
export const REPLICA_DELAY_BAD_S = 300;

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

export function fmtLag(sec: number): string {
  if (sec < 60) return `${sec} s`;
  if (sec < 3600) return `${Math.floor(sec / 60)} min`;
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  return m ? `${h} h ${m} min` : `${h} h`;
}

export function replicaSummary(rh: ReplicaHealth): string {
  const shards = rh.shards ? ` · ${plural(rh.shards, 'shard', 'shards')}` : '';
  switch (rh.state) {
    case 'single_node': return 'Single ClickHouse node — no replicas to check';
    case 'unknown': return `Replica state could not be read${rh.reason ? `: ${rh.reason}` : ''}`;
    case 'attention':
      return `${rh.attention} of ${rh.total} ${rh.total === 1 ? 'replica' : 'replicas'} ${rh.attention === 1 ? 'needs' : 'need'} attention${shards}`;
    default:
      return `${rh.healthy} of ${rh.total} ${rh.total === 1 ? 'replica' : 'replicas'} healthy${shards}`;
  }
}

export interface IssueText { text: string; tone: 'cell-err' | 'cell-warn' }

/** Bir host'un sorunları, düz sözcüklerle; renk yalnız sapan değerde. */
export function issueTexts(h: ReplicaHealthHost): IssueText[] {
  return h.issues.map((k): IssueText => {
    switch (k) {
      case 'unreachable': return { text: 'not reachable', tone: 'cell-err' };
      case 'readonly': return { text: `${plural(h.readonly, 'table', 'tables')} read-only`, tone: 'cell-err' };
      case 'session_expired': return { text: 'Keeper session expired', tone: 'cell-err' };
      case 'delay': return {
        text: `replication ${fmtLag(h.maxDelayS)} behind`,
        tone: h.maxDelayS >= REPLICA_DELAY_BAD_S ? 'cell-err' : 'cell-warn',
      };
      case 'inactive_peers': return {
        text: `${plural(h.inactivePeers, 'table sees', 'tables see')} an inactive peer replica`,
        tone: 'cell-warn',
      };
      case 'no_replica_status': return { text: 'reported no replicated tables', tone: 'cell-err' };
      default: return { text: String(k), tone: 'cell-warn' };
    }
  });
}

export function shardReplicaLabel(h: ReplicaHealthHost): string {
  if (!h.shard) return 'not in cluster definition';
  return h.replica ? `shard ${h.shard} / replica ${h.replica}` : `shard ${h.shard}`;
}
