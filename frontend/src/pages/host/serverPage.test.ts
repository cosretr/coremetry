import { describe, it, expect } from 'vitest';
import type { HostDisk, HostStack, IISPool, SpanMetricSeries } from '@/lib/types';
import { t } from '@/lib/i18n';
import { currentSum, missingParts, serverSentence, type ServerSentenceInput } from './serverPage';

const TO = 1_790_000_000_000;
const pool = (name: string, state: IISPool['state'], o: Partial<IISPool> = {}): IISPool => ({ name, state, sinceSec: null, sinceAtLeast: false, queue: 0, oldestMs: 0, rejected: 0, ...o });
const disk = (name: string, usedPct: number, o: Partial<HostDisk> = {}): HostDisk => ({ name, usedPct, freeBytes: 58 * 2 ** 30, totalBytes: 200 * 2 ** 30, ...o });
const stack = (pools: IISPool[] | null, disks: HostDisk[] = [], o: Partial<HostStack> = {}): HostStack => ({
  host: 'web-01', kind: pools ? 'iis' : '', disks, diskIO: [], network: [],
  ...(pools ? { iis: { sites: [], pools, requests: [], connections: [], rejectedPerMin: [], network: [] } } : {}), ...o,
});
const base: ServerSentenceInput = { stack: stack(null), detailFailed: false, hostLevel: true, hasProcess: true, lastMetricMs: TO - 60_000, toMs: TO, now: { cpuPct: 24, memPct: 37 } };
const say = (o: Partial<ServerSentenceInput>) => { const s = serverSentence({ ...base, ...o }, 'tr'); return [s.lead, ...s.rest].join(' '); };

describe('serverSentence', () => {
  it('mockup cümlesi: durmuş havuz, öteki havuzlar, rahat olanlar', () => {
    const s = serverSentence({ ...base, stack: stack([pool('shop-web', 'stopped', { sinceSec: 960, rejected: 612 }), pool('pay', 'running'), pool('jobs', 'idle')], [disk('C:', 71)]) }, 'tr');
    expect(s.lead).toBe('shop-web uygulama havuzu 16 dk süredir durmuş; seçili aralıkta 612 istek reddedildi.');
    expect(s.rest).toEqual(['Öteki 2 havuz çalışıyor.', 'Sunucunun işlemcisi, belleği ve diskleri rahat.']);
    expect(s.tone).toBe('err');
  });

  it.each<[string, Partial<ServerSentenceInput>, string]>([
    ['sorun yok', { stack: stack(null, [disk('/', 40)]) }, 'Dikkat isteyen bir şey yok. Sunucunun işlemcisi, belleği ve diskleri rahat.'],
    ['disk ölçümü yoksa diskten söz edilmez', {}, 'Dikkat isteyen bir şey yok. Sunucunun işlemcisi ve belleği rahat.'],
    ['ajanlı sunucuda disk gelmiyor: "sorun yok" denmez', { stack: stack(null, [], { kind: 'windows' }) },
      'Okunabilen ölçümlerde dikkat isteyen bir şey yok. Sunucunun işlemcisi ve belleği rahat. Gelmiyor, denetlenmedi: diskler.'],
    ['IIS var, havuz gelmiyor', { stack: stack([], [disk('C:', 20)]), now: undefined },
      `Okunabilen ölçümlerde dikkat isteyen bir şey yok. Sunucunun diskleri rahat. Gelmiyor, denetlenmedi: ${t('hostsrv.part.iis', 'tr')}.`],
    ['ara değere rahat denmez', { now: { cpuPct: 70, memPct: 20 } }, 'Dikkat isteyen bir şey yok. Sunucunun belleği rahat.'],
    ['yüksek CPU', { now: { cpuPct: 91, memPct: 20 } }, 'CPU yüksek: %91. Sunucunun belleği rahat.'],
    ['dolan disk', { stack: stack(null, [disk('E:', 88)]), now: undefined }, 'E: diski %88 dolu, 58,0 GiB boş.'],
    ['durumu bilinmeyen havuz varken ötekilere çalışıyor denmez', { stack: stack([pool('a', 'stopped'), pool('b', 'unknown')]), now: undefined }, 'a uygulama havuzu durmuş.'],
    ['okunamayan disk adıyla yazılır', { stack: stack(null, [], { failed: ['disks'] }) },
      'Okunabilen ölçümlerde dikkat isteyen bir şey yok. Sunucunun işlemcisi ve belleği rahat. Okunamadı, denetlenmedi: diskler.'],
    ['yalnız süreç ölçümü: sunucu hakkında hüküm yok', { hostLevel: false, now: undefined }, 'Yalnız uygulamanın kendi süreç ölçümleri geliyor; sunucunun durumu denetlenemedi.'],
    ['hiç ölçüm yok', { hostLevel: false, hasProcess: false, now: undefined, lastMetricMs: undefined }, "Buradan ölçüm gelmiyor; yalnız trace'lerden biliniyor."],
    ['hiçbiri okunamadı', { stack: undefined, detailFailed: true, hostLevel: false, hasProcess: false, now: undefined, lastMetricMs: undefined },
      'Durumu denetlenemedi. Okunamadı, denetlenmedi: CPU ve bellek ve IIS, Windows ve disk ölçümleri.'],
  ])('%s', (_n, o, want) => { expect(say(o)).toBe(want); });

  it('veri kesildiyse eski değerler için rahat denmez', () => {
    const s = serverSentence({ ...base, lastMetricMs: TO - 12 * 60_000, stack: stack(null, [disk('C:', 20)]) }, 'tr');
    expect(s.lead).toMatch(/^Veri gelmiyor: son ölçüm /);
    expect(s.rest).toEqual([]);
  });
  it('sunucu ölçümü kesildi, süreçler sürüyor: ikisi ayrı söylenir', () => {
    expect(say({ lastMetricMs: TO - 12 * 60_000, processLive: true, stack: stack(null, [disk('C:', 20)]) })).toMatch(/^Sunucunun CPU ve bellek ölçümü kesildi: .* Servisler ölçüm göndermeyi sürdürüyor\.$/);
  });
  it('süresi yalnız alt sınır olarak bilinen havuz', () => {
    expect(say({ stack: stack([pool('a', 'stopped', { sinceSec: 3600, sinceAtLeast: true })]), now: undefined })).toBe('a uygulama havuzu en az 1 sa süredir durmuş.');
  });
  it('birden çok durmuş havuz', () => {
    expect(say({ stack: stack([pool('a', 'stopped'), pool('b', 'stopped')]), now: undefined })).toMatch(/^2 uygulama havuzu durmuş: a, b\./);
  });
});

describe('currentSum — bitmiş seri sayılmaz', () => {
  const ser = (name: string, ...pts: [number, number][]): SpanMetricSeries => ({ groupKey: [name], points: pts.map(([minAgo, value]) => ({ time: (TO - minAgo * 60_000) * 1e6, value })) });
  it.each<[string, SpanMetricSeries[], number | null]>([
    ['iki canlı site', [ser('a', [2, 5], [1, 40]), ser('b', [1, 11])], 51],
    ['durmuş site eski değeriyle toplanmaz', [ser('a', [1, 40]), ser('b', [31, 9], [30, 9])], 40],
    ['geniş aralıkta seyrek adım taze sayılır', [ser('a', [30, 1], [15, 7])], 7],
    ['hepsi eski', [ser('a', [30, 9])], null],
    ['boş', [ser('a')], null],
  ])('%s', (_n, s, want) => { expect(currentSum(s, TO * 1e6)).toBe(want); });
});

describe('missingParts', () => {
  it('okunamayan bölüm "toplanmıyor" sayılmaz', () => {
    const names = missingParts(stack([], [], { failed: ['disks', 'windows'] }), { hostLevel: true }, 'tr');
    expect(names).not.toContain('diskler');
    expect(names).not.toContain('Windows sayaçları');
    expect(names).toContain('disk trafiği');
    expect(names).toContain('açık kalma süresi');
  });
  it('gelen bölüm yazılmaz; Linux sunucuda Windows aranmaz', () => {
    const s = [{ groupKey: ['read'], points: [{ time: 1, value: 1 }] }];
    expect(missingParts(stack(null, [disk('/', 10)], { diskIO: s, network: s }), { hostLevel: true }, 'tr')).toEqual(['açık kalma süresi', 'süreç listesi', 'gelen/giden bağlantı listesi']);
  });
});

