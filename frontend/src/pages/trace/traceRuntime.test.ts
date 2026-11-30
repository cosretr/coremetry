import { describe, it, expect } from 'vitest';
import type { RuntimeResolvedSignal } from '@/lib/types';
import {
  boundedEnable, effectiveView, jmxDsPick, markIndex, pickSignals, podSeriesFrom, podWorkload, profilePick,
  rtCellText, rtLevel, rtMoment,
} from './traceRuntime';

// v0.10.2516 — Trace › Metrics Runtime çekirdeği (SAF). Fikstür adları uydurma.
const sig = (signal: string, metric = `m_${signal}`): RuntimeResolvedSignal => ({ signal, metric, kind: 'gauge', agg: 'avg', scale: 1 });

describe('profilePick', () => {
  it('JVM: heap_used + heap_limit, gc_time, Hikari üçlüsü', () => {
    const p = profilePick(['heap_used', 'heap_limit', 'gc_time', 'db_pool_active', 'db_pool_max', 'db_pool_pending', 'threads'].map(s => sig(s)));
    expect([p.heap?.value.signal, p.heap?.ref?.signal, p.gc?.value.signal, p.db?.value.signal, p.db?.ref?.signal, p.db?.pending?.signal])
      .toEqual(['heap_used', 'heap_limit', 'gc_time', 'db_pool_active', 'db_pool_max', 'db_pool_pending']);
    expect(pickSignals(p)).toHaveLength(6);
  });
  it('.NET eski kuşak: heap yerine working set (limit yok); boş profil hiçbir şey', () => {
    const p = profilePick([sig('working_set'), sig('heap_limit')]);
    expect(p.heap?.value.signal).toBe('working_set');
    expect(p.heap?.ref).toBeUndefined();
    expect(profilePick(undefined)).toEqual({});
  });
});

describe('jmxDsPick (jboss_ds.go JBossDSRole aynası)', () => {
  it('in_use önce, yoksa active; available; jvm_ seçilmez; wildfly_ yazımı da (v0.10.2517)', () => {
    expect(jmxDsPick(['wildfly_datasources_pool_in_use_count', 'wildfly_datasources_pool_available_count_total']))
      .toEqual({ use: 'wildfly_datasources_pool_in_use_count', avail: 'wildfly_datasources_pool_available_count_total' });
    expect(jmxDsPick(['jboss_datasources_pool_active_count', 'jboss_datasources_pool_in_use_count', 'jboss_datasources_pool_available_count']))
      .toEqual({ use: 'jboss_datasources_pool_in_use_count', avail: 'jboss_datasources_pool_available_count' });
    expect(jmxDsPick(['jboss_datasources_pool_active_count']).use).toBe('jboss_datasources_pool_active_count');
    expect(jmxDsPick(['jvm_memory_bytes_used', 'undertow_datasources_pool_in_use_count'])).toEqual({ use: undefined, avail: undefined });
  });
});

describe('seri + trace anı', () => {
  const T = 1_700_000_000e9;
  it('nesil serileri pod başına toplanır; başka pod süzülür', () => {
    const s = podSeriesFrom([
      { groupKey: ['pod-a', 'eden'], points: [{ time: T, value: 1 }, { time: T + 15e9, value: 2 }] },
      { groupKey: ['pod-a', 'old'], points: [{ time: T, value: 10 }, { time: T + 15e9, value: 20 }] },
      { groupKey: ['pod-b', 'old'], points: [{ time: T, value: 99 }] },
    ], 'pod-a');
    expect(s).toEqual({ times: [T, T + 15e9], values: [11, 22] });
    expect(podSeriesFrom([], 'pod-a')).toBeNull();
  });
  it('trace anı: ±1 adım kesen kovaların en büyüğü (CPU / Bellek kuralı); dışarıda null', () => {
    const s = { times: [T - 60e9, T - 15e9, T, T + 15e9, T + 60e9], values: [100, 3, 5, 4, 100] };
    expect(rtMoment(s, T, T + 1e9)).toBe(5);
    expect(rtMoment(s, T + 600e9, T + 601e9)).toBeNull();
    expect(markIndex([T, T + 10e9], T + 5e9)).toBe(0.5);
  });
});

describe('hücre metni + seviye', () => {
  const ok = (value: number, ref: number | null, extra: number | null = null) => ({
    kind: 'ok' as const, value, ref, extra, series: [], level: 'none' as const, source: 'micrometer' as const, metrics: [],
  });
  it('heap: limit varsa oran, yoksa bayt; GC <%1; DB aktif/max + bekleyen', () => {
    expect(rtCellText('heap', ok(256 * 1024 ** 2, 1024 ** 3), 'tr').text).toBe('%25');
    expect(rtCellText('heap', ok(256 * 1024 ** 2, null), 'tr').text).toBe('256 MiB');
    expect(rtCellText('heap', ok(852.46 * 1024 ** 2, null), 'tr').text).toBe('852 MiB');
    expect(rtCellText('heap', ok(852.46 * 1024 ** 2, null), 'tr').tip).toContain('852,46 MiB');
    expect(rtCellText('gc', ok(0.004, null), 'tr').text).toBe('<%1');
    expect(rtCellText('gc', ok(0.04, null), 'en').text).toBe('4%');
    expect(rtCellText('db', ok(4, 10), 'tr').text).toBe('4/10');
    expect(rtCellText('db', ok(10, 10, 3), 'tr').text).toBe('10/10');
    expect(rtCellText('db', ok(10, 10, 3), 'tr').tip).toContain('3 bekleyen');
    expect(rtCellText('db', ok(4, 10), 'tr').tip).toContain('Micrometer · VM');
  });
  it('renk yalnız sapmada', () => {
    expect(rtLevel('heap', 0.5, 1, null)).toBe('none');
    expect(rtLevel('heap', 0.95, 1, null)).toBe('err');
    expect(rtLevel('gc', 0.3, null, null)).toBe('none');
    expect(rtLevel('gc', 0.3, null, null, { gcShareWarnPct: 10, gcShareCritPct: 25 } as never)).toBe('err');
    expect(rtLevel('db', 10, 10, null)).toBe('err');
    expect(rtLevel('db', 4, 10, 2)).toBe('warn');
    expect(rtLevel('db', 4, 10, 0)).toBe('none');
  });
});

describe('görünüm + uçuş sınırı + iş yükü', () => {
  it('Runtime yalnız çözülünce; mset=res her zaman Kaynak', () => {
    expect(effectiveView('runtime', true)).toBe('runtime');
    expect(effectiveView('runtime', false)).toBe('res');
    expect(effectiveView('res', true)).toBe('res');
  });
  it('boundedEnable: uçuşta en çok N; bitenler açık kalır; istenmeyen kapalı', () => {
    expect(boundedEnable([true, true, true, true], ['pending', 'idle', 'idle', 'settled'], 2)).toEqual([true, true, false, true]);
    expect(boundedEnable([false, true], ['idle', 'idle'], 4)).toEqual([false, true]);
  });
  it('iş yükü ReplicaSet adından (hash parçası yoksa yok)', () => {
    expect(podWorkload({ nameParts: { head: 'stock-api', rs: '6b7d9f8c5', tail: 'm3t9w' } })).toBe('stock-api');
    expect(podWorkload({ nameParts: { head: 'stock-api-0', rs: '', tail: '' } })).toBe('');
  });
});
