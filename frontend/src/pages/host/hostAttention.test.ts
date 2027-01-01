import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect } from 'vitest';
import type { Problem } from '@/lib/types';
import { attentionNotes, DISK_ATTENTION_PCT, diskTone, indexProblems, isStale, problemsAt, STALE_AFTER_MS, usageTone, type AttentionInput } from './hostAttention';
import { noteTexts, problemText } from './hostAttentionText';

const NOW = 1_790_000_000_000;
const pool = (name: string, state: string) => ({ name, state });
const disk = (name: string, usedPct: number) => ({ name, usedPct });

describe('attentionNotes', () => {
  it.each<[string, Omit<AttentionInput, 'nowMs'>, string[]]>([
    ['hiçbir şey verilmedi', {}, []],
    ['denetlendi, sorun yok', { pools: [pool('a', 'running'), pool('b', 'idle')], disks: [disk('C:', 84.9)], node: { ready: 'true', pressure: [] }, lastSeenMs: NOW }, []],
    ['yalnız durmuş havuz', { pools: [pool('a', 'stopped'), pool('b', 'stopping'), pool('c', 'unknown')] }, ['pool_stopped:a']],
    ['sınır dahil, en dolu önce', { disks: [disk('C:', 85), disk('E:', 97)] }, ['disk_full:E:', 'disk_full:C:']],
    ['node hazır değil', { node: { ready: 'false' } }, ['node_not_ready:']],
    ['hazır bilgisi hiç yok', { node: {} }, []],
    ['baskı ve cordon', { node: { ready: 'true', pressure: ['DiskPressure'], unschedulable: true } }, ['node_pressure:DiskPressure', 'node_cordon:']],
    ['tam sınırda kesilmiştir (sunucunun `up` kararı gibi)', { lastSeenMs: NOW - STALE_AFTER_MS }, ['data_stopped:']],
    ['sınıra bir an kala taze', { lastSeenMs: NOW - STALE_AFTER_MS + 1 }, []],
    ['önem sırası', { pools: [pool('a', 'stopped')], disks: [disk('C:', 90)], node: { ready: 'false', unschedulable: true }, lastSeenMs: 1 },
      ['node_not_ready:', 'pool_stopped:a', 'data_stopped:', 'disk_full:C:', 'node_cordon:']],
  ])('%s', (_n, input, want) => {
    expect(attentionNotes({ ...input, nowMs: NOW }).map(n => `${n.kind}:${n.name ?? ''}`)).toEqual(want);
  });

  it('hazır olduğu bilinmeyen node uyarı, hazır olmayan hata', () => {
    expect(attentionNotes({ node: { ready: 'unknown' }, nowMs: NOW })[0].tone).toBe('warn');
    expect(attentionNotes({ node: { ready: 'false' }, nowMs: NOW })[0].tone).toBe('err');
  });
  it('gelecekteki damga (saat kayması) kesilmiş değil', () => expect(isStale(NOW + 60_000, NOW)).toBe(false));
});

describe('indexProblems + problemsAt', () => {
  const p = (id: string, o: Partial<Problem>) => ({ id, status: 'open', service: 'shop', ...o }) as Problem;
  it.each<[string, Problem, 'own' | 'inherited' | null]>([
    ['pod yazılı, bu pod', p('1', { pod: 'shop-0' }), 'own'],
    ['pod yazılı, öteki pod: servisi aynı olsa da değil', p('2', { pod: 'shop-1' }), null],
    ['servis problemi', p('3', {}), 'inherited'],
    ['başka servis', p('4', { service: 'pay' }), null],
    ['servis değil, veritabanı', p('5', { kind: 'db' }), null],
    ['kapanmış', p('6', { status: 'resolved' }), null],
  ])('%s', (_n, problem, want) => {
    const got = problemsAt(indexProblems([problem]), { pods: [{ name: 'shop-0', services: ['shop'] }], services: ['shop'] });
    expect([got.own.length, got.inherited.length]).toEqual([want === 'own' ? 1 : 0, want === 'inherited' ? 1 : 0]);
  });
});

describe('problemsAt: aynı adlı pod', () => {
  const p = { id: '1', service: 'shop', pod: 'kafka-0' };
  it.each<[string, { services?: string[]; shared?: boolean }, number, number]>([
    ['servisi bu pod’da', { services: ['shop'] }, 1, 0],
    ['servisi bu pod’da değil: başka pod’un', { services: ['pay'] }, 0, 0],
    ['servisler bilinmiyor: yalnız ad', {}, 1, 1],
    ['aynı adda başka pod var: yalnız ad', { services: ['shop'], shared: true }, 1, 1],
  ])('%s', (_n, o, own, nameOnly) => {
    const got = problemsAt(indexProblems([p]), { pods: [{ name: 'kafka-0', ...o }], services: o.services ?? [] });
    expect([got.own.length, got.nameOnly.length]).toEqual([own, nameOnly]);
  });
});

it('usageTone', () => { expect([60, 61, 85, 86].map(usageTone)).toEqual([undefined, 'warn', 'warn', 'err']); });

// Liste taraması eşikleri sunucuda uygular; sayfa aynı sayıları burada. Ayrışırsa
// host listede sakin, sayfasında uyarılı görünür.
it('sunucudaki eşikler aynı', () => {
  const go = (f: string) => readFileSync(resolve(__dirname, '../../../../internal/api', f), 'utf8');
  expect(Number(/hostDiskWarnPct\s*=\s*([\d.]+)/.exec(go('host_stack.go'))?.[1])).toBe(DISK_ATTENTION_PCT);
  expect(Number(/hostsRecentWindow\s*=\s*(\d+) \* time\.Minute/.exec(go('hosts_metric_window.go'))?.[1])).toBe(STALE_AFTER_MS / 60_000);
});

describe('hostAttentionText', () => {
  it('durmuş havuzlar tek not, diskler ayrı, kök disk adıyla', () => {
    const notes = attentionNotes({ pools: [pool('a', 'stopped'), pool('b', 'stopped')], disks: [disk('E:', 97), disk('/', 88)], node: { unschedulable: true }, nowMs: NOW });
    expect(noteTexts(notes, 'tr')).toEqual([
      { tone: 'err', text: '2 havuz durmuş' }, { tone: 'err', text: 'E: diski %97 dolu' }, { tone: 'warn', text: 'kök disk %88 dolu' }, { tone: 'warn', text: 'yeni pod almıyor' },
    ]);
  });
  it('problem notu: kritik olan önce; boş liste not değil', () => {
    expect(problemText([], 'tr')).toBeNull();
    const row = (id: string, severity: string, service = 'shop') => ({ id, service, rule: `kural ${id}`, severity });
    expect(problemText([row('1', 'warning')], 'tr')).toMatchObject({ tone: 'warn', text: 'açık problem: kural 1', href: '/problems?problem=1' });
    expect(problemText([row('1', 'warning'), row('2', 'critical', 'pay')], 'tr')).toMatchObject({ tone: 'err', text: '2 açık problem', href: '/problems?problem=2' });
  });
});

it('disk rengi tek kural: %85 sarı, %95 kırmızı; not da aynı tonu taşır', () => {
  expect([84.9, 85, 94.9, 95, 100].map(diskTone)).toEqual([undefined, 'warn', 'warn', 'err', 'err']);
  expect(attentionNotes({ disks: [{ name: 'C:', usedPct: 96 }, { name: 'D:', usedPct: 88 }], nowMs: 0 }).map(n => n.tone)).toEqual(['err', 'warn']);
  for (const f of ['HostServerView', 'HostStackSections', 'NodeServerView']) {
    expect(readFileSync(resolve(__dirname, `../../components/coremetry/host/${f}.tsx`), 'utf8'), f).toContain('diskTone(');
  }
});
