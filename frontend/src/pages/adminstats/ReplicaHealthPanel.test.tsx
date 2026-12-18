// @vitest-environment jsdom
// ReplicaHealthPanel — System › Overview "ClickHouse replicas" görünümü
// (operatör isteği 2026-12-18): sağlıklı / sorunlu / okunamadı / tek düğüm /
// viewer (daraltılmış yanıt).
import { describe, it, expect, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { ReplicaHealthView } from './ReplicaHealthPanel';
import type { ReplicaHealth, ReplicaHealthHost } from '@/lib/replicaHealth';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function render(data: ReplicaHealth | null): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  act(() => {
    root = createRoot(host!);
    root.render(<MemoryRouter><ReplicaHealthView data={data} /></MemoryRouter>);
  });
  return host!;
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

const h = (o: Partial<ReplicaHealthHost>): ReplicaHealthHost => ({
  host: 'shard-1-replica-1', shard: 1, replica: 1, reachable: true, tables: 10, readonly: 0,
  sessionExpired: 0, maxDelayS: 0, queue: 0, inactivePeers: 0, state: 'ok', issues: [], ...o,
});
const healthyHosts = [1, 2, 3].flatMap(s => [1, 2].map(r => h({ host: `shard-${s}-replica-${r}`, shard: s, replica: r })));
const base: ReplicaHealth = { state: 'ok', total: 6, healthy: 6, attention: 0, shards: 3, hosts: healthyHosts, checkedAt: 0 };

describe('ReplicaHealthView', () => {
  it('healthy: one quiet line, no table, no colour, admin link', () => {
    const el = render(base);
    expect(el.textContent).toContain('6 of 6 replicas healthy · 3 shards');
    expect(el.querySelector('table')).toBeNull();
    expect(el.querySelector('.cell-err, .cell-warn')).toBeNull();
    expect(el.querySelector('a[href="/system/clickhouse"]')).not.toBeNull();
  });

  it('problem: summary carries the count, only affected hosts are listed', () => {
    const hosts = healthyHosts.map(x => x.host === 'shard-2-replica-2'
      ? h({ ...x, reachable: false, tables: 0, state: 'bad', issues: ['unreachable'] })
      : x.host === 'shard-3-replica-1'
        ? h({ ...x, readonly: 12, maxDelayS: 840, state: 'bad', issues: ['readonly', 'delay'] })
        : x);
    const el = render({ ...base, state: 'attention', healthy: 4, attention: 2, hosts });
    expect(el.textContent).toContain('2 of 6 replicas need attention');
    const rows = el.querySelectorAll('tbody tr');
    expect(rows.length).toBe(2);
    expect(rows[0].textContent).toContain('shard-2-replica-2');
    expect(rows[0].textContent).toContain('shard 2 / replica 2');
    expect(rows[0].querySelector('.cell-err')?.textContent).toBe('not reachable');
    expect(rows[1].textContent).toContain('12 tables read-only');
    expect(rows[1].textContent).toContain('replication 14 min behind');
    expect(el.textContent).not.toContain('shard-1-replica-1');
  });

  it('unknown: says it could not be read and why, never healthy', () => {
    const el = render({ ...base, state: 'unknown', reason: 'system.replicas could not be read: timeout', total: 0, healthy: 0, shards: 0, hosts: [] });
    expect(el.textContent).toContain('Replica state could not be read: system.replicas could not be read: timeout');
    expect(el.textContent).not.toContain('healthy');
  });

  it('request failure is unknown, not blank', () => {
    expect(render(null).textContent).toContain('Replica state could not be read');
  });

  it('single node: one quiet line, no link', () => {
    const el = render({ ...base, state: 'single_node', total: 0, healthy: 0, shards: 0, hosts: [] });
    expect(el.textContent).toContain('Single ClickHouse node');
    expect(el.querySelector('table')).toBeNull();
    expect(el.querySelector('a')).toBeNull();
  });

  it('viewer (limited answer): sees the state, no host names, no admin link', () => {
    const el = render({ ...base, state: 'attention', healthy: 5, attention: 1, hosts: [], limited: true });
    expect(el.textContent).toContain('1 of 6 replicas needs attention');
    expect(el.querySelector('table')).toBeNull();
    expect(el.querySelector('a')).toBeNull();
  });
});
