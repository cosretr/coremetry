import { describe, it, expect } from 'vitest';
import type { ClusterNodeRow, HostAttention, HostKind, HostListGap, HostProblem, HostRow } from '@/lib/types';
import { buildHostRows, type HostCluster } from './hostRows';
import { indexProblems } from './hostAttention';
import { hostSentence, rowAttention, type AttentionSources, type RowAttention } from './hostListAttention';

const TO = 1_000_000e9;
const host = (name: string, p: Partial<HostRow> = {}): HostRow => ({ host: name, services: ['shop-web'], cpuPct: 5, hasCpu: true, memBytes: 100, memPct: 0, up: true, lastSeen: TO - 20e9, ...p });
const node = (name: string, p: Partial<ClusterNodeRow> = {}): ClusterNodeRow => ({ cluster: 'kume-a', node: name, cpuCores: 2, memBytes: 8e9, cpuPct: 40, ready: 'true', diskUsedPct: 40, ...p });
const cluster = (...nodes: ClusterNodeRow[]): HostCluster => ({ id: 'c1', name: 'kume-a', nodes });
const problem = (p: Partial<HostProblem> = {}): HostProblem => ({ id: 'p1', service: 'shop-orders', rule: 'Hata oranı', severity: 'critical', ...p });
const linux = (h: string): HostKind => ({ host: h, osType: 'linux' });
const READ: AttentionSources = { attentionRead: true, problems: 'read' };

function run(o: { hosts?: HostRow[]; attention?: HostAttention[]; kinds?: HostKind[]; clusters?: HostCluster[]; problems?: HostProblem[]; src?: Partial<AttentionSources>; kindsRead?: boolean }) {
  const rows = buildHostRows({
    hosts: o.hosts ?? [], attention: o.attention ?? [], kinds: o.kinds ?? [], clusters: o.clusters ?? [],
    clustersRead: true, kindsRead: o.kindsRead ?? true, lang: 'tr',
  });
  const ix = indexProblems(o.problems ?? []);
  const att = new Map(rows.map(r => [r.key, rowAttention(r, ix, { ...READ, ...o.src }, TO, 'tr')]));
  return { rows, att, first: att.get(rows[0]?.key ?? '')! };
}
const texts = (a: RowAttention) => a.notes.map(n => n.text);
const miss = (a: RowAttention) => a.unchecked.map(u => u.key);

describe('rowAttention', () => {
  it.each<[string, Parameters<typeof run>[0], string[], string | undefined, number]>([
    ['durmuş havuz', { hosts: [host('web-01')], attention: [{ host: 'web-01', kind: 'iis', items: [{ kind: 'pool_stopped', name: 'shop-web' }], diskRead: true }] }, ['shop-web havuzu durmuş'], 'own', 4],
    ['hatayla durmuş servis', { hosts: [host('web-01')], attention: [{ host: 'web-01', kind: 'windows', items: [{ kind: 'service_failed', name: 'Orders Service' }], diskRead: true }] }, ['Orders Service hatayla durmuş'], 'own', 3],
    ['iki servis tek not', { hosts: [host('web-01')], attention: [{ host: 'web-01', kind: 'windows', items: [{ kind: 'service_failed', name: 'A' }, { kind: 'service_failed', name: 'B' }], diskRead: true }] }, ['2 Windows servisi hatayla durmuş'], 'own', 3],
    ['node hazır değil', { clusters: [cluster(node('worker-1', { ready: 'false' }))] }, ['hazır değil'], 'own', 4],
    ['kök disk eşiği', { clusters: [cluster(node('worker-1', { diskUsedPct: 88 }))] }, ['kök disk %88 dolu'], 'own', 3],
    ['dolmak üzere olan disk kırmızı', { hosts: [host('web-01')], attention: [{ host: 'web-01', kind: 'windows', items: [{ kind: 'disk_full', name: 'C:', pct: 96 }], diskRead: true }] }, ['C: diski %96 dolu'], 'own', 4],
    ['eşiğin altı', { clusters: [cluster(node('worker-1', { diskUsedPct: 84.9 }))] }, [], undefined, 0],
    ['cordon ve baskı', { clusters: [cluster(node('worker-1', { unschedulable: true, pressure: ['DiskPressure'] }))] }, ['disk baskısı', 'yeni pod almıyor'], 'own', 3],
    ['yalnız cordon: bilerek kapatıldı, öne çıkmaz', { clusters: [cluster(node('worker-1', { unschedulable: true }))] }, ['yeni pod almıyor'], 'own', 1],
    ['kendi uyarısı servisinin kritik probleminden önce yazılır', { hosts: [host('web-01', { services: ['shop-orders'] })], attention: [{ host: 'web-01', kind: 'windows', items: [{ kind: 'disk_full', name: 'D:', pct: 88 }], diskRead: true }], problems: [problem()] }, ['D: diski %88 dolu', 'açık problem: Hata oranı'], 'own', 3],
    ['veri kesildi', { hosts: [host('linux-03', { up: false, lastSeen: TO - 2520e9 })], kinds: [linux('linux-03')] }, ["42 dk'dır veri gelmiyor"], 'silent', 1],
    ['servisinde problem', { hosts: [host('a', { services: ['shop-orders'] })], kinds: [linux('a')], problems: [problem()] }, ['açık problem: Hata oranı'], 'service', 2],
    ['başka servisin problemi', { hosts: [host('a')], kinds: [linux('a')], problems: [problem()] }, [], undefined, 0],
    ['uyarı düzeyinde problem', { hosts: [host('a', { services: ['shop-orders'] })], kinds: [linux('a')], problems: [problem({ severity: 'warning' })] }, ['açık problem: Hata oranı'], 'service', 1],
  ])('%s', (_n, o, want, cat, rank) => {
    const { first } = run(o);
    expect(texts(first)).toEqual(want);
    expect(first).toMatchObject({ rank });
    expect(first.cat).toBe(cat);
  });

  it('Windows hizmetleri okunamadıysa söyler, temiz saymaz', () => {
    const at = (servicesUnread?: boolean) => miss(run({ hosts: [host('web-01')], attention: [{ host: 'web-01', kind: 'windows', items: [], diskRead: true, servicesUnread }] }).first);
    expect(at(true)).toContain('services');
    expect(at()).not.toContain('services');
  });

  it('biten batch pod’u dikkat istemez; servis problemi ve sunucu yine görünür', () => {
    const off = { up: false, lastSeen: TO - 7200e9, batch: true, services: ['shop-orders'] };
    const { first, rows } = run({ hosts: [host('job-x', off)] });
    expect(first).toMatchObject({ notes: [], unchecked: [], rank: 0 });
    expect(first.checked).toContain('Batch işi');
    expect(rows[0].cls).toBe('unk');
    expect(texts(run({ hosts: [host('job-x', off)], problems: [problem()] }).first)).toEqual(['açık problem: Hata oranı']);
    expect(run({ hosts: [host('vm-1', off)], kinds: [linux('vm-1')] }).first.cat).toBe('silent');
    expect(run({ hosts: [host('job-x', { ...off, batch: false })] }).first.cat).toBe('silent');
  });

  it('pod adı yazılı problem yalnız o pod’un kendi sorunudur', () => {
    const kinds: HostKind[] = ['shop-orders-1', 'shop-orders-2'].map(h => ({ host: h, podMatches: 1 }));
    const { rows, att } = run({ hosts: [host('shop-orders-1', { services: ['shop-orders'] }), host('shop-orders-2', { services: ['shop-orders'] })], kinds, problems: [problem({ pod: 'shop-orders-1', rule: 'Pod yeniden başlıyor' })] });
    expect(att.get(rows[0].key)).toMatchObject({ cat: 'own', rank: 4 });
    expect(att.get(rows[1].key)!.notes).toEqual([]);
  });

  it('63 karakterde kesilmiş host adı podun tam adıyla eşleşir', () => {
    const full = `shop-${'x'.repeat(62)}-1`;
    const { first } = run({ hosts: [host(full.slice(0, 63), { services: ['shop-orders'] })], kinds: [{ host: full.slice(0, 63), podMatches: 1, pod: { clusterId: 'c1', cluster: 'kume-a', namespace: 'shop', name: full } }], problems: [problem({ pod: full })] });
    expect(first.cat).toBe('own');
  });

  it('aynı adlı başka pod: servisi farklı problem sayılmaz; yalnız ada dayanan eşleşme ipucunda yazar', () => {
    const kinds: HostKind[] = [{ host: 'kafka-0', podMatches: 2 }];
    const other = [problem({ pod: 'kafka-0', service: 'baska-servis' })];
    expect(run({ hosts: [host('kafka-0', { services: ['shop-orders'] })], kinds, problems: other }).first.notes).toEqual([]);
    const { first } = run({ hosts: [host('kafka-0', { services: [] })], kinds, problems: other });
    expect(first.notes[0].title).toContain('Eşleşme yalnız pod adıyla yapıldı');
  });

  it('birden çok problem tek not; tek servisse o servisin listesine gider', () => {
    const { first } = run({ hosts: [host('a', { services: ['shop-orders'] })], kinds: [linux('a')], problems: [problem({ severity: 'warning', rule: 'Yavaşlama' }), problem({ id: 'p2' })] });
    expect(first.notes).toHaveLength(1);
    expect(first.notes[0]).toMatchObject({ text: '2 açık problem', tone: 'err', href: '/inbox?service=shop-orders&kind=problem&env=', title: 'shop-orders: Hata oranı\nshop-orders: Yavaşlama' });
  });

  it('kırmızı not öne yazılır', () => {
    const { first } = run({ hosts: [host('a', { services: ['shop-orders'], up: false, lastSeen: TO - 600e9 })], kinds: [linux('a')], problems: [problem()] });
    expect(texts(first)).toEqual(['açık problem: Hata oranı', "10 dk'dır veri gelmiyor"]);
    expect(first.cat).toBe('silent');
  });

  it.each<[string, Parameters<typeof run>[0], string[]]>([
    ['her şey okundu', { hosts: [host('a')], kinds: [linux('a')] }, []],
    ['türü belli değil', { hosts: [host('a')] }, ['kind']],
    ['IIS sayaçları düştü: yalnız sunucuyu etkiler', { hosts: [host('a')], kinds: [linux('a')], src: { attentionRead: false } }, ['attention']],
    ['IIS sayaçları düştü: pod etkilenmez', { hosts: [host('a')], kinds: [{ host: 'a', podMatches: 1 }], src: { attentionRead: false } }, []],
    ['Windows diski okunmadı', { hosts: [host('a')], attention: [{ host: 'a', kind: 'windows', items: [], diskRead: false }] }, ['disk']],
    ['problemler düştü', { hosts: [host('a')], kinds: [linux('a')], src: { problems: 'failed' } }, ['problems.failed']],
    ['servisi olmayan sunucuda problem denetimi yok', { hosts: [host('a', { services: [] })], kinds: [linux('a')], src: { problems: 'failed' } }, []],
    ['node diski ve durumu bildirilmiyor', { clusters: [cluster(node('w', { ready: undefined, diskUsedPct: undefined }))] }, ['ready', 'rootDisk']],
  ])('denetlenemeyen "temiz" görünmez: %s', (_n, o, want) => {
    expect(miss(run(o).first)).toEqual(want);
  });
});

describe('hostSentence', () => {
  const say = (o: Parameters<typeof run>[0], extra: Partial<Parameters<typeof hostSentence>[0]> = {}) => {
    const { rows, att } = run(o);
    return hostSentence({ rows, att, truncated: false, gaps: [], unread: [], past: false, lang: 'tr', ...extra });
  };
  const full = {
    hosts: [
      host('web-01'), host('linux-03', { up: false, lastSeen: TO - 2520e9 }),
      host('o-1', { services: ['shop-orders'] }), host('o-2', { services: ['shop-orders'] }), host('ok-1'),
    ],
    attention: [{ host: 'web-01', kind: 'iis' as const, items: [{ kind: 'pool_stopped' as const, name: 'shop-web' }], diskRead: true }],
    kinds: ['linux-03', 'o-1', 'o-2', 'ok-1'].map(linux),
    clusters: [cluster(node('worker-1', { diskUsedPct: 88 }))],
    problems: [problem()],
  };

  it('üç kümeyi ayrı sayar; en acil iki host', () => {
    const s = say(full);
    expect(s.lead).toBe("6 host'tan 5'i dikkat istiyor");
    expect(s.detail).toBe("2'sinin kendi sorunu var, 1'i veri göndermiyor, 2'sinin servisinde açık problem var");
    expect(s.worst.map(w => [w.row.host, w.text, w.tone])).toEqual([['web-01', 'shop-web havuzu durmuş', 'err'], ['worker-1', 'kök disk %88 dolu', 'warn']]);
    expect(s.scope).toEqual(["Pod'larda ve Linux sunucularda yalnız açık problemlere ve veri akışına bakıldı."]);
  });

  it('sorun yoksa da neye bakıldığını söyler', () => {
    const s = say({ hosts: [host('a'), host('b')], kinds: [linux('a')] });
    expect(s).toMatchObject({ lead: '1 host denetlendi, dikkat isteyen yok', detail: '', worst: [] });
    expect(s.scope[0]).toBe('1 host denetlenemedi: türü belli değil (1).');
  });

  it('okunamayan kaynak, okuma tavanı ve eksik okuma yazılır', () => {
    const s = say({ hosts: [host('a')], kinds: [linux('a')] }, { truncated: true, gaps: ['series_cap', 'older_unread'], unread: ['kume-b'] });
    const all = s.scope.join(' ');
    for (const w of ['Okunamadı: kume-b.', 'gerçek sayı daha yüksek', 'eski kısmı okunamadı']) expect(all).toContain(w);
  });

  // v0.10.2720 — düşen okuma sayfayı boşaltmaz; hangi bölümün eksik olduğu yazılır.
  it.each<[HostListGap, string]>([
    ['cpu_unread', 'CPU ölçümünün bir kısmı okunamadı'], ['memory_unread', 'Bellek ölçümünün bir kısmı okunamadı'],
    ['limit_unread', 'Bellek sınırı okunamadı'], ['system_unread', 'Sunucuların kendi CPU ve bellek ölçümü'],
    ['seen_unread', 'Son verinin geldiği zaman'], ['partial', 'Metrik deposu eksik yanıt verdi'],
  ])('eksik bölüm: %s', (gap, text) => {
    const o = { hosts: [host('a')], kinds: [linux('a')] };
    expect(say(o, { gaps: [gap] }).scope.join(' ')).toContain(text);
    expect(say(o).scope.join(' ')).not.toContain(text);
  });

  it('eldeki son liste gösteriliyorsa yaşı yazılır', () => {
    const o = { hosts: [host('a')], kinds: [linux('a')] };
    expect(say(o, { staleSec: 245 }).scope[0]).toBe('Liste 4 dakika önceki ölçümle gösteriliyor; yeni okuma tamamlanamadı.');
    expect(say(o, { staleSec: 5, lang: 'en' }).scope[0]).toContain('from 1 minute ago');
  });

  it('geçmiş aralık arıza sayılmaz, kendi cümlesi var', () => {
    const s = say({ hosts: [host('a')], kinds: [linux('a')], src: { problems: 'past' } }, { past: true });
    expect(s.lead).toBe('1 host denetlendi, dikkat isteyen yok');
    expect(s.scope).toEqual([expect.stringContaining('Geçmiş aralık')]);
  });
});
