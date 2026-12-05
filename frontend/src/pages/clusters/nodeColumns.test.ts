import { describe, it, expect } from 'vitest';
import type { ClusterNodeRow } from '@/lib/types';
import {
  NODE_COLS, NODE_DEFAULT_HIDDEN, NODE_COMPACT, nodeStatus, nodePodsText, nodeCpuText, nodeMemText,
  nodeRequestText, nodeAllocText, nodeDiskText, nodeTaintText, nodeAgeText,
  classifyTaints, parseTaint, taintCell,
} from './nodeColumns';
import { columnLayoutSig, readPersistedShown, readPersistedWidths } from '@/lib/dataTable';
import { orderColumnsByModel } from '@/lib/columnModel';

// Clusters S6 (plan §0 D3): Nodes tablosu kolon seti, durum sözcüğü,
// kapasitesiz node hücresi ve "dikkat isteyenler önce" sıralaması.
const GiB = 1024 ** 3;
const row = (o: Partial<ClusterNodeRow>): ClusterNodeRow => ({ cluster: 'c1', node: 'n', cpuCores: 2, memBytes: 8 * GiB, ...o });

describe('Nodes kolonları (D3)', () => {
  it('kolon kimlikleri ve varsayılan görünür set sabit', () => {
    expect(NODE_COLS.map(c => c.id)).toEqual(
      ['node', 'role', 'status', 'pods', 'cpu', 'mem', 'cluster', 'alloc', 'reqPct', 'limits', 'netIn', 'netOut', 'versions', 'taints', 'disk', 'age']);
    // v0.10.2567 — Taints varsayılan görünür.
    expect(NODE_COLS.map(c => c.id).filter(id => !NODE_DEFAULT_HIDDEN.includes(id)))
      .toEqual(['node', 'role', 'status', 'pods', 'cpu', 'mem', 'taints']);
  });

  it('durum tek sözcük: NotReady > baskı > Unknown > Ready; seri yoksa boş', () => {
    expect(nodeStatus({ ready: 'false', pressure: ['MemoryPressure'] }).word).toBe('NotReady');
    expect(nodeStatus({ ready: 'true', pressure: ['DiskPressure', 'MemoryPressure'] })).toMatchObject({
      word: 'Bellek baskısı', tone: 'warn', attention: true, title: 'Disk baskısı, Bellek baskısı' });
    expect(nodeStatus({ ready: 'true', pressure: ['PIDPressure'] }).word).toBe('PID baskısı');
    expect(nodeStatus({ ready: 'unknown' }).word).toBe('Unknown');
    expect(nodeStatus({ ready: 'true' })).toMatchObject({ word: 'Ready', attention: false, tone: undefined });
    expect(nodeStatus({}).word).toBe('');
  });

  it('kapasiteli hücre "kullanılan / kapasite · %", kapasitesiz yalnız kullanılan', () => {
    const full = row({ cpuCapacityCores: 8, memCapacityBytes: 32 * GiB, pods: 40, podCapacity: 250 });
    expect(nodeCpuText(full)).toBe('2 / 8 çekirdek · %25');
    expect(nodeMemText(full)).toBe('8.00 / 32.0 GiB · %25');
    expect(nodePodsText(full)).toBe('40 / 250');
    const bare = row({ pods: 40 });
    expect(nodeCpuText(bare)).toBe('2 çekirdek');
    expect(nodeMemText(bare)).toBe('8.00 GiB');
    expect(nodePodsText(bare)).toBe('40');
    expect(nodePodsText(row({}))).toBe('');
    expect(nodeAllocText(bare)).toBe('');
    expect(nodeRequestText(bare)).toBe('');
  });

  it('S13 probe hücreleri: disk / taint / yaş; seri yoksa boş', () => {
    const now = Date.UTC(2026, 10, 15) ;
    const r = row({ diskUsedPct: 83.4, taints: ['dedicated=infra:NoSchedule', 'x:NoExecute'], createdUnix: now / 1000 - 12 * 86400 });
    expect([nodeDiskText(r), nodeTaintText(r), nodeAgeText(r, now)]).toEqual(['%83', 'dedicated=infra:NoSchedule, x:NoExecute', '12 gün']);
    expect([nodeDiskText(row({})), nodeTaintText(row({})), nodeAgeText(row({}), now)]).toEqual(['', '', '']);
  });

  it('istek / ayrılabilir %100 üstünü kırpmaz (aşırı taahhüt)', () => {
    expect(nodeRequestText(row({ cpuRequestCores: 6, cpuAllocatableCores: 4, memRequestBytes: 4 * GiB, memAllocatableBytes: 16 * GiB })))
      .toBe('CPU %150 · Mem %25');
  });

  it('Status sıralama değeri: dikkat isteyen node bellek %si düşük olsa da önde', () => {
    const status = NODE_COLS.find(c => c.id === 'status')!;
    const hot = row({ ready: 'true', memCapacityBytes: 9 * GiB });
    const pressured = row({ ready: 'true', pressure: ['DiskPressure'], memCapacityBytes: 80 * GiB });
    expect(status.sortValue!(pressured) as number).toBeGreaterThan(status.sortValue!(hot) as number);
  });
});

// v0.10.2189 — İngilizce arayüz: baskı sözcüğü, birim, yüzde ve yaş İngilizce.
describe('Nodes hücreleri — EN', () => {
  it('durum / CPU / disk / yaş', () => {
    expect(nodeStatus(row({ ready: 'true', pressure: ['MemoryPressure'] }), 'en').word).toBe('Memory pressure');
    expect(nodeCpuText(row({ cpuCores: 2, cpuCapacityCores: 8 }), 'en')).toBe('2 / 8 cores · 25%');
    expect(nodeDiskText(row({ diskUsedPct: 83 }), 'en')).toBe('83%');
    expect(nodeAgeText(row({ createdUnix: 1 }), (1 + 12 * 86400) * 1000, 'en')).toBe('12 days');
    expect(nodeAgeText(row({ createdUnix: 1 }), 2 * 3600 * 1000, 'en')).toBe('1 hour');
  });
});

// v0.10.2567 — cordon + taint sınıflandırması (operatör onayı
// 2026-12-05): rutin control-plane rol taint'i (master / control-plane,
// NoSchedule) rozet değil, "taint'li" saymaz; ötekiler (otomatik
// unschedulable / not-ready dahil) sayar.
describe('nodeStatus — cordon matrisi', () => {
  const cases: [Partial<ClusterNodeRow>, string, string | undefined, boolean][] = [
    [{ ready: 'true', unschedulable: true }, 'Ready · unschedulable', 'warn', true],
    [{ ready: 'false', unschedulable: true }, 'NotReady · unschedulable', 'err', true],
    [{ ready: 'true', pressure: ['DiskPressure'], unschedulable: true }, 'Disk baskısı · unschedulable', 'warn', true],
    [{ ready: 'unknown', unschedulable: true }, 'Unknown · unschedulable', 'warn', true],
    [{ unschedulable: true }, 'Unschedulable', 'warn', true],
    [{ ready: 'true', unschedulable: false }, 'Ready', undefined, false],
    [{ ready: 'false' }, 'NotReady', 'err', true],
  ];
  it.each(cases)('%j → %s', (r, word, tone, attention) => {
    expect(nodeStatus(r)).toMatchObject({ word, tone, attention });
  });
  it('ipucu cordon\'u ve baskıları taşır', () => {
    expect(nodeStatus({ ready: 'true', pressure: ['MemoryPressure'], unschedulable: true }).title)
      .toBe("Bellek baskısı, Cordon: bu node'a yeni pod yerleştirilmez");
    expect(nodeStatus({ ready: 'true', unschedulable: true }).title).toBe("Cordon: bu node'a yeni pod yerleştirilmez");
    expect(nodeStatus({ ready: 'true' }).title).toBeUndefined();
  });
  it('EN', () => {
    expect(nodeStatus({ ready: 'true', unschedulable: true }, 'en').word).toBe('Ready · unschedulable');
    expect(nodeStatus({ unschedulable: true }, 'en').word).toBe('Unschedulable');
  });
  it('cordon\'lu node dikkat sırasına girer', () => {
    const status = NODE_COLS.find(c => c.id === 'status')!;
    const hot = row({ ready: 'true', memCapacityBytes: 9 * GiB });
    const cordoned = row({ ready: 'true', unschedulable: true, memCapacityBytes: 80 * GiB });
    expect(status.sortValue!(cordoned) as number).toBeGreaterThan(status.sortValue!(hot) as number);
    expect(status.tone!(cordoned)).toBe('warn');
  });
});

describe('taint sınıflandırması', () => {
  it('ayrıştırma: key=value:effect, key:effect, kısa ad', () => {
    expect(parseTaint('dedicated=infra:NoSchedule')).toMatchObject({ key: 'dedicated', value: 'infra', effect: 'NoSchedule', short: 'dedicated' });
    expect(parseTaint('node.kubernetes.io/unschedulable:NoSchedule')).toMatchObject({ key: 'node.kubernetes.io/unschedulable', value: '', effect: 'NoSchedule', short: 'unschedulable' });
    expect(parseTaint('bare')).toMatchObject({ key: 'bare', value: '', effect: '', short: 'bare' });
  });
  it('rutin control-plane rol taint\'i rozet değil ve saymaz', () => {
    const c = classifyTaints(['node-role.kubernetes.io/master:NoSchedule', 'node-role.kubernetes.io/control-plane:NoSchedule']);
    expect(c.tainted).toBe(false);
    expect(c.shown).toEqual([]);
    expect(c.routine.map(t => t.raw)).toHaveLength(2);
  });
  it('rol taint\'i başka effect\'le (NoExecute) SAYAR', () => {
    expect(classifyTaints(['node-role.kubernetes.io/master:NoExecute']).tainted).toBe(true);
  });
  it('otomatik unschedulable / not-ready ve özel taint\'ler sayar', () => {
    expect(classifyTaints(['node.kubernetes.io/unschedulable:NoSchedule']).tainted).toBe(true);
    expect(classifyTaints(['node.kubernetes.io/not-ready:NoExecute']).tainted).toBe(true);
    expect(classifyTaints(['gpu=true:PreferNoSchedule']).tainted).toBe(true);
    expect(classifyTaints(undefined)).toEqual({ shown: [], routine: [], tainted: false });
  });
  it('rozetler etkiye göre sıralı (NoExecute önce), ikiden fazlası +N, ipucu tam liste', () => {
    const cell = taintCell(['a=1:PreferNoSchedule', 'b:NoSchedule', 'node.kubernetes.io/not-ready:NoExecute', 'node-role.kubernetes.io/master:NoSchedule']);
    expect(cell.badges.map(b => [b.short, b.status])).toEqual([['not-ready', 'critical'], ['b', 'warn']]);
    expect(cell.more).toBe(1);
    expect(cell.title).toBe('a=1:PreferNoSchedule\nb:NoSchedule\nnode.kubernetes.io/not-ready:NoExecute\nnode-role.kubernetes.io/master:NoSchedule');
    expect(taintCell(['c=1:PreferNoSchedule']).badges[0].status).toBe('unknown');
    const routineOnly = taintCell(['node-role.kubernetes.io/control-plane:NoSchedule']);
    expect([routineOnly.badges, routineOnly.more, routineOnly.title]).toEqual([[], 0, 'node-role.kubernetes.io/control-plane:NoSchedule']);
  });
  it('Taints sıralama değeri rutin taint\'i de taşır', () => {
    const taints = NODE_COLS.find(c => c.id === 'taints')!;
    expect(taints.sortValue!(row({ taints: ['node-role.kubernetes.io/master:NoSchedule'] }))).toBe('node-role.kubernetes.io/master:NoSchedule');
  });
});

// Nodes tablosunun kalıcı durumu (storageKey "clusternodes") genişlikler +
// "+N sütun"dan geri açılanlar, kolon TANIMININ imzasına mühürlü
// (columnLayoutSig; id/width/flex/minWidth); görünürlük oturum içi model
// (NODE_COMPACT / "Tüm kolonlar") ve kalıcı değil. Taints'i göstermek imzayı
// değiştirmez. Status kolonu 130 → 210px genişledi ("NotReady · unschedulable" 130px'te kesiliyordu): imza BİLEREK değişti, kayıtlı genişlikler
// bir kez varsayılana döner (reconcile: sig uyuşmazsa widths düşer).
const SIG_2566 = 'p9gt54';
const SIG_NOW = 'h7svzb';

describe('Taints varsayılan görünür — kayıtlı düzenle birleşme', () => {
  it('kolon düzeni imzası sabit; eski imzalı kayıt genişlikleri bir kez düşer, yenisi okunur', () => {
    expect(columnLayoutSig(NODE_COLS)).toBe(SIG_NOW);
    const old = { sig: SIG_2566, widths: { node: 260, taints: 240 }, shown: ['disk'] };
    expect(readPersistedWidths(old, columnLayoutSig(NODE_COLS))).toEqual({});
    const stored = { sig: SIG_NOW, widths: { node: 260, taints: 240 }, shown: ['disk'] };
    expect(readPersistedWidths(stored, columnLayoutSig(NODE_COLS))).toEqual({ node: 260, taints: 240 });
    expect(readPersistedShown(stored, columnLayoutSig(NODE_COLS))).toEqual(['disk']);
  });
  it('kompakt model Taints\'i gösterir, "Tüm kolonlar" hepsini; Taints CPU/Mem\'in arkasında', () => {
    expect(orderColumnsByModel(NODE_COLS, NODE_COMPACT).map(c => c.id)).toEqual(['node', 'role', 'status', 'pods', 'cpu', 'mem', 'taints']);
    expect(orderColumnsByModel(NODE_COLS, null)).toHaveLength(NODE_COLS.length);
  });
});
