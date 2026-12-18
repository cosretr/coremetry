import { describe, it, expect } from 'vitest';
import { fmtLag, replicaSummary, issueTexts, shardReplicaLabel, type ReplicaHealth, type ReplicaHealthHost } from './replicaHealth';

const host = (o: Partial<ReplicaHealthHost>): ReplicaHealthHost => ({
  host: 'ch-0', shard: 1, replica: 2, reachable: true, tables: 10, readonly: 0, sessionExpired: 0,
  maxDelayS: 0, queue: 0, inactivePeers: 0, state: 'ok', issues: [], ...o,
});
const rh = (o: Partial<ReplicaHealth>): ReplicaHealth => ({
  state: 'ok', total: 6, healthy: 6, attention: 0, shards: 3, hosts: [], checkedAt: 0, ...o,
});

describe('replicaHealth', () => {
  it('fmtLag', () => {
    expect(fmtLag(59)).toBe('59 s');
    expect(fmtLag(840)).toBe('14 min');
    expect(fmtLag(3600)).toBe('1 h');
    expect(fmtLag(3720)).toBe('1 h 2 min');
  });
  it('summary per state', () => {
    expect(replicaSummary(rh({}))).toBe('6 of 6 replicas healthy · 3 shards');
    expect(replicaSummary(rh({ state: 'attention', healthy: 5, attention: 1 }))).toBe('1 of 6 replicas needs attention · 3 shards');
    expect(replicaSummary(rh({ state: 'attention', healthy: 4, attention: 2 }))).toBe('2 of 6 replicas need attention · 3 shards');
    expect(replicaSummary(rh({ state: 'unknown', reason: 'timeout', total: 0, shards: 0 }))).toBe('Replica state could not be read: timeout');
    expect(replicaSummary(rh({ state: 'single_node', total: 0, shards: 0 }))).toMatch(/Single ClickHouse node/);
  });
  it('issue texts and tones', () => {
    expect(issueTexts(host({ issues: ['unreachable'] }))).toEqual([{ text: 'not reachable', tone: 'cell-err' }]);
    expect(issueTexts(host({ issues: ['readonly'], readonly: 12 }))[0].text).toBe('12 tables read-only');
    expect(issueTexts(host({ issues: ['session_expired'] }))[0].text).toBe('Keeper session expired');
    expect(issueTexts(host({ issues: ['delay'], maxDelayS: 840 }))[0]).toEqual({ text: 'replication 14 min behind', tone: 'cell-err' });
    expect(issueTexts(host({ issues: ['delay'], maxDelayS: 299 }))[0].tone).toBe('cell-warn');
    expect(issueTexts(host({ issues: ['no_replica_status'] }))).toEqual([{ text: 'reported no replicated tables', tone: 'cell-err' }]);
    expect(issueTexts(host({ issues: ['inactive_peers'], inactivePeers: 1 }))[0]).toEqual({ text: '1 table sees an inactive peer replica', tone: 'cell-warn' });
  });
  it('shard label', () => {
    expect(shardReplicaLabel(host({}))).toBe('shard 1 / replica 2');
    expect(shardReplicaLabel(host({ shard: 0 }))).toBe('not in cluster definition');
  });
});
