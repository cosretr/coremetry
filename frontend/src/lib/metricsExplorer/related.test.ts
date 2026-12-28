import { describe, expect, it } from 'vitest';
import type { MetricsBrowseRow } from '@/lib/types';
import { familyOf, nearest, roseTogether } from './related';

const row = (name: string): MetricsBrowseRow => ({ name, label: name.replace(/_bucket$/, ''), kind: 'counter', estimated: false });

describe('related', () => {
  it('aile adın ilk parçası', () => {
    expect(['http_server_requests_total', 'jvm.memory.used', 'job:up:sum', 'up', '_x'].map(familyOf)).toEqual(['http', 'jvm', 'job', 'up', '_x']);
  });
  it('en benzer ad önce, metriğin kendisi yok', () => {
    const rows = ['http_client_requests_total', 'http_server_active_requests', 'http_server_request_duration_seconds_bucket', 'http_server_request_body_size_bucket'].map(row);
    expect(nearest(rows, 'http_server_request_duration_seconds_bucket', 2).map(r => r.name))
      .toEqual(['http_server_request_body_size_bucket', 'http_server_active_requests']);
  });
  it('aynı anda artanlar çoktan aza; sıçrama yoksa boş', () => {
    const v = (to: number) => [...Array<number>(10).fill(10), ...Array<number>(5).fill(to)];
    const tiles = [{ id: 'az', values: v(20) }, { id: 'yok', values: v(10) }, { id: 'çok', values: v(50) }, { id: 'veri yok' }];
    expect(roseTogether(tiles, { start: 10, end: 14, before: 1, after: 2 }).map(x => [x.id, x.times])).toEqual([['çok', 5], ['az', 2]]);
    expect(roseTogether(tiles, null)).toEqual([]);
  });
});
