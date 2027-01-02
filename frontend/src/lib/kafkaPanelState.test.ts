// @vitest-environment jsdom
import { describe, it, expect } from 'vitest';
import { isQuietZero, kafkaPanelState, kafkaSectionSummary, type KafkaPanelRead } from './kafkaPanelState';
import { kafkaMsgUnit, kafkaPanels } from './kafkaMetrics';
import { kafkaTopicCharts, type KafkaFamily } from './kafkaTopics';
import { spanSeriesToFrames } from './chart/dataFrame';

const P = Object.fromEntries(kafkaPanels({ service: 's' }).map(p => [p.id, p]));
const read = (vals: Record<string, number[]>, o: { pending?: string; error?: string } = {}): KafkaPanelRead => ({
  data: Object.fromEntries(Object.entries(vals).map(([k, v]) => [k, [{ groupKey: [], points: v.map((value, i) => ({ time: i, value })) }]])),
  pending: id => id === o.pending, error: id => (id === o.error ? new Error('x') : null),
});

describe('kafkaPanelState', () => {
  it('lag sınırı karonun sınırı (1.000 / 10.000)', () => {
    expect(kafkaPanelState(P.lag, read({ 'lag#0': [999] })).tone).toBeUndefined();
    expect(kafkaPanelState(P.lag, read({ 'lag#0': [5, 1000, 5] })).tone).toBe('warn');
    expect(kafkaPanelState(P.partition_lag, read({ 'partition_lag#0': [10_000] })).tone).toBe('err');
  });
  it('hep 0 satırı: yalnız tam okunmuş, noktalı ve baştan sona 0', () => {
    const z = { 'fetch_throttle#0': [0, 0], 'fetch_throttle#1': [0] };
    const q = (r: KafkaPanelRead) => isQuietZero(P.fetch_throttle, kafkaPanelState(P.fetch_throttle, r));
    expect(q(read(z))).toBe(true);
    expect(q(read(z, { error: 'fetch_throttle#1' }))).toBe(false);
    expect(q(read(z, { pending: 'fetch_throttle#1' }))).toBe(false);
    expect(q(read({}))).toBe(false);
    expect(q(read({ ...z, 'fetch_throttle#1': [0, 2] }))).toBe(false);
    // Bağlantı 0 = sorun: satıra inmez.
    expect(isQuietZero(P.connections, kafkaPanelState(P.connections, read({ 'connections#0': [0], 'connections#1': [0] })))).toBe(false);
  });
  it('bölüm özeti: sınırı olmayan bölüm "aşan yok" demez; okunamayan sayılır', () => {
    const row = (id: string, r: KafkaPanelRead) => ({ panel: P[id], state: kafkaPanelState(P[id], r) });
    expect(kafkaSectionSummary([row('fetch_rate', read({ 'fetch_rate#0': [1] }))])).toMatchObject({ count: 1, hasLimit: false, over: [] });
    expect(kafkaSectionSummary([row('lag', read({}, { error: 'lag#0' }))])).toMatchObject({ unread: 1, hasLimit: true });
  });
  it('sınırlı panellerden hiç nokta gelmediyse "aşan yok" denmez; bir 0 yeter', () => {
    const row = (id: string, r: KafkaPanelRead) => ({ panel: P[id], state: kafkaPanelState(P[id], r) });
    expect(kafkaSectionSummary([row('lag', read({})), row('fetch_rate', read({ 'fetch_rate#0': [1] }))])).toMatchObject({ hasLimit: true, limitRead: false, over: [] });
    expect(kafkaSectionSummary([row('lag', read({ 'lag#0': [0] }))])).toMatchObject({ limitRead: true, over: [] });
  });
});

describe('mesaj hızı birimi', () => {
  it('akış ve topic hızı mesaj/sn; fetch ve broker isteği istek/sn kalır', () => {
    expect(P.flow.unit).toBe('count:mesaj/sn');
    expect(kafkaPanels({ service: 's' }, 'en').find(p => p.id === 'flow')!.unit).toBe('count:msg/s');
    expect([P.fetch_rate.unit, P.request_rate.unit]).toEqual(['reqps', 'reqps']);
    const f = { produce: 'a', consume: 'b', errors: 'c', prodLatency: 'd', consLatency: 'e', lag: 'f' } as KafkaFamily;
    expect(kafkaTopicCharts(f, { service: 's' }, '60s').slice(0, 2).map(c => c.unit)).toEqual([kafkaMsgUnit(), kafkaMsgUnit()]);
  });
  it('eksen yazısı req/s değil', () => {
    const d = spanSeriesToFrames([{ groupKey: ['a'], points: [{ time: 0, value: 1 }] }], { unit: kafkaMsgUnit() })[0].fields[1].display!(80, 0);
    expect(`${d.text}${d.suffix}`).toBe('80 mesaj/sn');
  });
});
