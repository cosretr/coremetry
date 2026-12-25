// podStory.test.ts — pod sayfasının cümlesi, karoları, JVM satırı (mockup
// hostlar-sayfasi.html metinleri; plan §3-§4). Sentetik değerler.
import { describe, it, expect } from 'vitest';
import type { ClusterPodMemoryTrend, ClusterPodRow, ClusterPodSiblingsMemory, HostAppService } from '@/lib/types';
import {
  appCpuCell, appLead, appMemCell, appTiles, jvmLine, memText, podHeadParts, podHostname, podLead, podSource,
  containerUsage, lastThrottlePct, nearContainer, podTiles, podUpText, siblingsText, podVerdict, problemLineText, requestTile, type PodStoryInput, type PodTilesInput,
} from './podStory';

const GiB = 2 ** 30;
const MiB = 2 ** 20;
const NOW = Date.parse('2026-12-25T12:00:00Z');
const row = (over: Partial<ClusterPodRow> = {}): ClusterPodRow => ({
  cluster: 'kume-a', namespace: 'shop', pod: 'checkout-1', cpuCores: 0.31, memBytes: 1.7 * GiB,
  phase: 'Running', restarts: 0, memPct: 68, cpuPct: 31, containers: 2, readyContainers: 2, ...over,
});
const growing: ClusterPodMemoryTrend = {
  kind: 'growing', windowSec: 21600, fromBytes: 1.1 * GiB, toBytes: 1.7 * GiB, limitBytes: 2.5 * GiB, etaHours: 8.1, etaLimitBytes: 2.5 * GiB,
};
const cycling: ClusterPodMemoryTrend = {
  kind: 'cycling', windowSec: 21600, lowBytes: GiB, highBytes: 2.6 * GiB, periodSec: 900, limitBytes: 4 * GiB,
};
const sib: ClusterPodSiblingsMemory = { workload: 'checkout', pods: 2, count: 2, avg: [{ bucket: 1, value: 1.1 * GiB }] };
const story = (over: Partial<PodStoryInput> = {}): PodStoryInput => ({ row: row(), ownProblems: 0, ...over });
const text = (i: PodStoryInput, lang: 'tr' | 'en' = 'tr') => { const l = podLead(i, lang); return l.bold + l.tail; };

describe('podLead — cümle', () => {
  it('bellek artıyor: mockup cümlesi', () => {
    const i = story({ trend: growing, siblings: sib, workloadKind: 'Deployment' });
    expect(podLead(i, 'tr').bold).toBe('Bellek en az 6 saattir durmadan artıyor');
    expect(text(i)).toBe("Bellek en az 6 saattir durmadan artıyor: 1,1 GiB'tan 1,7 GiB'a çıktı. Bu hızla yaklaşık 8 saat sonra podun 2,5 GiB sınırına dayanır; o zaman Kubernetes uygulamayı zorla kapatıp yeniden başlatır. Aynı deployment'ın öteki 2 pod'u 1,1 GiB civarında. CPU rahat, son 6 saatte yeniden başlama yok.");
    expect(podVerdict(i)).toBe('Dikkat');
  });
  it('inip çıkıyor: mockup cümlesi', () => {
    const i = story({ trend: cycling });
    expect(podLead(i, 'tr').bold).toBe('Sorun görünmüyor');
    expect(text(i)).toBe("Sorun görünmüyor. Bellek son 6 saatte yaklaşık 15 dakikada bir 1,0 ile 2,6 GiB arasında inip çıkıyor; her seferinde aynı düzeye indiği için birikme yok. En yüksek anı podun sınırının %65'i.");
    expect(podVerdict(i)).toBe('Sağlıklı');
  });
  const cases: [string, PodStoryInput, string | RegExp, string | null][] = [
    ['kalan süre 3 günden uzun', story({ trend: { ...growing, etaHours: 90 } }), /Bu hızla 3 günden uzun sürede podun 2,5 GiB sınırına/, 'Dikkat'],
    ['kalan süre 1 saatten kısa', story({ trend: { ...growing, etaHours: 0.3 } }), /Bu hızla 1 saatten kısa sürede podun/, 'Dikkat'],
    ['sınır konteynerin', story({ trend: { ...growing, etaContainer: 'app', etaLimitBytes: 2 * GiB } }), /Bu hızla app konteyneri yaklaşık 8 saat sonra 2,0 GiB sınırına/, 'Dikkat'],
    ['sınır bilinmiyor', story({ trend: { ...growing, etaHours: null, limitBytes: 0, etaLimitBytes: 0 } }), /Podun bellek sınırı bilinmiyor/, 'Dikkat'],
    ['düzensiz inip çıkma', story({ trend: { ...cycling, periodSec: 0 } }), /düzensiz aralıklarla 1,0 ile 2,6 GiB/, 'Sağlıklı'],
    ['farklı birim iki kez yazılır', story({ trend: { ...cycling, lowBytes: 700 * MiB } }), /bir 700 MiB ile 2,6 GiB arasında/, 'Sağlıklı'],
    ['en yüksek an sınıra yakınsa "sorun yok" denmez', story({ trend: { ...cycling, highBytes: 3.8 * GiB } }), /^Bellek en yüksek anında sınıra yaklaşıyor\. .*%95'i\.$/, 'Dikkat'],
    ['bakıldı, artmıyor', story({ trend: { kind: 'steady', windowSec: 21600 } }), 'Sorun görünmüyor. Bellek son 6 saatte artmıyor.', 'Sağlıklı'],
    ['net arttı ama düzenli değil: "artmıyor" denmez', story({ trend: { kind: 'changed', windowSec: 21600, fromBytes: GiB, toBytes: 1.6 * GiB, lowBytes: GiB, highBytes: 1.7 * GiB } }),
      "Sorun görünmüyor. Bellek son 6 saatte 1,0 GiB'tan 1,6 GiB'a çıktı; düzenli bir artış değil.", 'Sağlıklı'],
    ['net indi', story({ trend: { kind: 'changed', windowSec: 21600, fromBytes: 1.6 * GiB, toBytes: GiB, lowBytes: GiB, highBytes: 1.7 * GiB } }), /1,6 GiB'tan 1,0 GiB'a indi\.$/, 'Sağlıklı'],
    ['oynadı, yönü yok', story({ trend: { kind: 'changed', windowSec: 21600, fromBytes: 1.2 * GiB, toBytes: 1.3 * GiB, lowBytes: GiB, highBytes: 1.7 * GiB } }), /1,0 ile 1,7 GiB arasında değişti/, 'Sağlıklı'],
    ['konteyner kendi sınırında', story({ nearCtr: { name: 'app', what: 'mem', pct: 95 } }), "app konteyneri kendi bellek sınırının %95'inde.", 'Dikkat'],
    ['sınırlar okunamadı', story({ limitsUnread: true }), /Sınırlar okunamadı; .* denetlenmedi\.$/, 'Sağlıklı'],
    ['yeniden başlamış', story({ trend: { kind: 'unknown', reason: 'restart', windowSec: 21600 } }), /yeniden başladığı için bellek eğilimi söylenemiyor/, 'Sağlıklı'],
    ['dipler yükseliyor', story({ trend: { kind: 'unknown', reason: 'rising-floor', windowSec: 21600 } }), /indiği düzey yükseliyor/, 'Sağlıklı'],
    ['eğilim okunamadı', story({ trendFailed: true }), 'Sorun görünmüyor. Bellek eğilimi okunamadı.', 'Sağlıklı'],
    ['eski gerekçe: bekliyor', story({ containers: [{ name: 'a', ready: false, readyKnown: true, restarts: 7, waitingReason: 'CrashLoopBackOff' }] }), /^Bekliyor \(başlatılamıyor\)\./, 'Sorunlu'],
    ['eski gerekçe: OOM', story({ row: row({ restarts: 3, lastTermReason: 'OOMKilled' }), trend: growing }), /^Çalışıyor, toplam 3 yeniden başlama, bellek limitini aştı\. Bellek en az 6 saattir/, 'Sorunlu'],
    ['eski gerekçe: yer yok', story({ row: row({ phase: 'Pending', unschedulable: true }) }), /^Pod hiçbir node'a yerleştirilemiyor\./, 'Sorunlu'],
    ['geçmişte yeniden başlamış', story({ row: row({ restarts: 1 }) }), 'Çalışıyor, toplam 1 yeniden başlama.', 'Dikkat'],
    ['bellek %90 üstü: öteki podlarla', story({ row: row({ memPct: 96 }), siblings: sib, workloadKind: 'StatefulSet' }), "Çalışıyor, bellek limitinin %96'sında. Aynı statefulset'in öteki 2 pod'u 1,1 GiB civarında.", 'Dikkat'],
    ['CPU %90 üstü', story({ row: row({ cpuPct: 95 }) }), "Çalışıyor, CPU limitinin %95'inde.", 'Dikkat'],
    ['kendi açık problemi varken "sorun yok" denmez', story({ ownProblems: 1 }), 'Bu pod için açık problem var.', 'Dikkat'],
    ['faz bilinmiyor', story({ row: row({ phase: undefined }) }), /^Pod'un Kubernetes durumu bilinmiyor\./, null],
  ];
  it.each(cases)('%s', (_n, i, want, word) => {
    if (typeof want === 'string') expect(text(i)).toBe(want); else expect(text(i)).toMatch(want);
    expect(podVerdict(i)).toBe(word);
  });
  it('öteki pod okunmadıysa kıyas yazılmaz', () => {
    expect(text(story({ trend: growing, siblings: { ...sib, count: 0, avg: [] } }))).not.toContain('öteki');
  });
  it('İngilizce', () => {
    expect(text(story({ trend: growing, siblings: { ...sib, count: 1 }, workloadKind: 'Deployment' }), 'en')).toBe("Memory has been rising without a break for at least 6 hours: from 1.1 GiB to 1.7 GiB. At this pace it reaches the pod's 2.5 GiB limit in about 8 hours; Kubernetes then kills the application and restarts it. The other pod of the same deployment is around 1.1 GiB. CPU is fine, no restart in the last 6 hours.");
  });
});

describe('podSource', () => {
  it.each([
    [{ hasRow: true, points: false, pending: true, failed: false, hasCluster: true }, 'cluster'],
    [{ hasRow: false, points: true, pending: false, failed: true, hasCluster: true }, 'cluster'],
    [{ hasRow: false, points: false, pending: true, failed: true, hasCluster: true }, 'pending'],
    [{ hasRow: false, points: false, pending: false, failed: true, hasCluster: true }, 'failed'],
    [{ hasRow: false, points: false, pending: false, failed: false, hasCluster: true }, 'absent'],
    [{ hasRow: false, points: false, pending: false, failed: false, hasCluster: false }, 'noCluster'],
  ] as const)('%o → %s', (o, want) => { expect(podSource(o)).toBe(want); });
});

const app = (over: Partial<HostAppService> = {}): HostAppService => ({
  service: 'checkout', runtime: 'jvm', cpuPct: 30, cpuCount: 1, memBytes: 1.4 * GiB, heapBytes: 1.2 * GiB, nonHeapBytes: 0.2 * GiB,
  heapLimitBytes: 2 * GiB, lastSeen: (NOW - 20_000) * 1e6, ...over,
});
const st = { pending: false, failed: false, nowMs: NOW, podMem: 1.7 * GiB };

describe('uygulamanın kendi ölçümü', () => {
  it('yedek cümle: mockup metni', () => {
    const l = appLead({ services: [app()], failed: false, source: 'absent', nodeKnown: false, nowMs: NOW }, 'tr');
    expect(l.bold).toBe('Uygulamanın gönderdiği sayılarda sorun görünmüyor');
    expect(l.bold + l.tail).toBe("Uygulamanın gönderdiği sayılarda sorun görünmüyor, ama resim eksik: küme metriklerinde bu pod bulunamadı. Aşağıdaki sayılar uygulamanın kendisinden geliyor; podun sınırı, yeniden başlaması ve hangi node'da olduğu bilinmiyor.");
  });
  it.each([
    ['okuma hatası "bulunamadı" demez', { services: [app()], failed: false, source: 'failed' as const }, /küme metrikleri okunamadı/],
    ['cluster bilinmiyor', { services: [app()], failed: false, source: 'noCluster' as const }, /hangi cluster'da olduğu bilinmiyor/],
    ['uygulama da göndermiyor', { services: [], failed: false, source: 'absent' as const }, /^Bu pod'un CPU ve bellek verisi yok: .* Uygulama da son 1 saatte/],
    ['ikisi de okunamadı', { services: undefined, failed: true, source: 'failed' as const }, /^Bu pod'un CPU ve belleği okunamadı: .* de okunamadı\.$/],
    ['eski değer', { services: [app({ lastSeen: (NOW - 16 * 60_000) * 1e6 })], failed: false, source: 'absent' as const }, /^Uygulamadan son veri 16 dk önce geldi\. Resim eksik:/],
    ['aynı adda iki pod: sayı kimin belli değil', { services: [], failed: false, source: 'absent' as const, sameName: 2 }, /^Bu adda 2 pod var; .*ayırt edilemiyor\./],
    ['bellek okunamadı: "göndermedi" denmez', { services: [app({ memBytes: null })], failed: false, source: 'absent' as const, lost: ['memory' as const] }, /Uygulamanın bellek ölçümü okunamadı\./],
    ['heap dolu', { services: [app({ heapBytes: 1.9 * GiB })], failed: false, source: 'absent' as const }, /^Uygulamanın heap sınırının %95'i dolu\./],
    ['CPU dolu', { services: [app({ cpuPct: 97 })], failed: false, source: 'absent' as const }, /^Uygulama, gördüğü CPU'nun %97'si kadarını kullanıyor\./],
  ])('%s', (_n, o, want) => {
    const l = appLead({ ...o, nodeKnown: true, nowMs: NOW }, 'tr');
    expect(l.bold + l.tail).toMatch(want);
  });
  it('hücreler: payda yazılı, JVM podun içinde', () => {
    expect(appCpuCell(app(), st, 'tr').text).toBe('%30 / 1 çekirdek');
    expect(appCpuCell(app({ cpuCount: null }), st, 'tr')).toMatchObject({ text: '%30', tip: 'Uygulama kaç çekirdek gördüğünü göndermiyor.' });
    expect(appMemCell(app(), st, 'tr').text).toBe("JVM 1,4 GiB · podun 1,7 GiB'ının içinde");
    expect(appMemCell(app({ runtime: 'process', heapBytes: null, nonHeapBytes: null }), { ...st, podMem: null }, 'tr').text).toBe('Süreç 1,4 GiB');
  });
  it('hücreler: eski, gönderilmeyen ve okunamayan ayrı görünür', () => {
    expect(appCpuCell(app({ lastSeen: (NOW - 16 * 60_000) * 1e6 }), st, 'tr').text).toBe('— son veri 16 dk önce');
    expect(appCpuCell(app({ cpuPct: null }), st, 'tr')).toMatchObject({ text: '—', tip: 'uygulama bu ölçümü göndermiyor' });
    expect(appCpuCell(undefined, { ...st, failed: true }, 'tr')).toMatchObject({ text: '—', tip: 'uygulamanın ölçümü okunamadı' });
    expect(appMemCell(undefined, { ...st, pending: true }, 'tr').text).toBe('…');
    expect(appCpuCell(app({ cpuPct: null }), { ...st, lost: ['cpu'] }, 'tr').tip).toBe('uygulamanın ölçümü okunamadı');
    expect(appMemCell(undefined, { ...st, sameName: 3 }, 'tr')).toMatchObject({ text: '—', tip: 'bu adda 3 pod var, ölçüm ayırt edilemiyor' });
  });
  it('JVM satırı: yazılan parçalar toplamı tutar', () => {
    expect(jvmLine(app(), 1.7 * GiB, 'tr')).toBe("heap 1,2 + heap dışı 0,2 = JVM 1,4 GiB. Podun geri kalan 0,3 GiB'ı JVM'in dışında.");
    expect(jvmLine(app({ memBytes: 612 * MiB, heapBytes: 450 * MiB, nonHeapBytes: 162 * MiB }), null, 'tr')).toBe('heap 450 + heap dışı 162 = JVM 612 MiB.');
    // 0,94 + 0,14 = 1,08: ayrı ayrı yuvarlansa "0,9 + 0,1 = 1,1" yazardı.
    expect(jvmLine(app({ memBytes: 1.08 * GiB, heapBytes: 0.94 * GiB, nonHeapBytes: 0.14 * GiB }), null, 'tr')).toBe('heap 0,9 + heap dışı 0,2 = JVM 1,1 GiB.');
    expect(jvmLine(app({ nonHeapBytes: null, memBytes: 1.2 * GiB }), 1.7 * GiB, 'tr')).toBe('heap 1,2 GiB; uygulama heap dışını göndermiyor.');
    expect(jvmLine(app({ runtime: 'dotnet' }), 1.7 * GiB, 'tr')).toBe('');
  });
  it('yedek karolar', () => {
    const [mem, cpu] = appTiles([app({ memBytes: 612 * MiB, cpuPct: 9 })], st, 'tr');
    expect(mem).toMatchObject({ label: 'JVM belleği', value: '612 MiB', sub: 'uygulamanın kendi ölçümü' });
    expect(cpu).toMatchObject({ value: '%9', sub: 'uygulamanın gördüğü 1 çekirdeğin payı' });
    const old = appTiles([app({ lastSeen: (NOW - 16 * 60_000) * 1e6 })], st, 'tr');
    expect(old[0]).toMatchObject({ value: '—', sub: 'son veri 16 dk önce' });
    const two = appTiles([app({ service: 'a', runtime: 'process' }), app({ service: 'b', cpuPct: 40 })], st, 'tr');
    expect(two[0]).toMatchObject({ label: 'Süreç belleği', value: '2,8 GiB', sub: '2 uygulamanın kendi ölçümü, toplam' });
    expect(two[1].sub).toContain('b · ');
  });
});

describe('karolar', () => {
  const base: PodTilesInput = {
    memBytes: 1.7 * GiB, cpuCores: 0.31, memLimit: { value: 2.5 * GiB }, cpuLimit: { value: 1 }, limits: 'ok',
    throttle: { state: 'series', lastPct: 0 }, restarts: { total: 1, inRange: 0, state: 'ok' },
    request: { rps: 42, errPct: 0.2, p95Ms: '180 ms', avgMs: null, pending: false, none: false, failed: false },
  };
  const tile = (over: Partial<PodTilesInput>, id: string) => podTiles({ ...base, ...over }, 'tr').find(x => x.id === id)!;
  it('mockup değerleri', () => {
    expect(podTiles(base, 'tr').map(x => [x.label, x.value, x.sub])).toEqual([
      ['Bellek', '1,7 GiB', "podun sınırının %68'i"],
      ['CPU', '0,31 çekirdek', "podun sınırının %31'i"],
      ['CPU beklemesi', 'yok', 'sınıra takılıp bekleyen süre'],
      ['Yeniden başlama', '0', 'bu aralıkta · toplam 1'],
      ['İstek', '42/sn', '%0,2 hata · p95 180 ms'],
    ]);
  });
  it('sınır: tanımlı değil, okunamadı, eksik ayrı yazılır', () => {
    expect(tile({ memLimit: {} }, 'mem').sub).toBe('sınır tanımlı değil');
    expect(tile({ memLimit: {}, limits: 'failed' }, 'mem').sub).toBe('sınır okunamadı');
    expect(tile({ memLimit: {}, limits: 'pending' }, 'mem').sub).toBe('');
    expect(tile({ memLimit: { value: GiB, partial: { have: 1, of: 2 } } }, 'mem').sub).toBe('sınır 2 konteynerin yalnız 1 tanesinde tanımlı');
    expect(tile({ cpuCores: 0.004 }, 'cpu').sub).toBe("podun sınırının %1'inden azı");
  });
  it('bekleme ve yeniden başlama: "yok" ile "okunamadı" ayrı', () => {
    expect(tile({ throttle: { state: 'noLimit', lastPct: null } }, 'throttle')).toMatchObject({ value: 'yok', sub: 'CPU sınırı tanımlı değil' });
    expect(tile({ throttle: { state: 'error', lastPct: null } }, 'throttle')).toMatchObject({ value: '—', sub: 'okunamadı' });
    expect(tile({ throttle: { state: 'series', lastPct: 62 } }, 'throttle')).toMatchObject({ value: '%62', tone: 'warn' });
    expect(tile({ restarts: { state: 'ok' } }, 'restart').value).toBe('—');
    expect(tile({ restarts: { total: 0, state: 'pending' } }, 'restart')).toMatchObject({ value: '0', sub: 'hiç yeniden başlamadı' });
    expect(tile({ restarts: { total: 4, state: 'failed' } }, 'restart')).toMatchObject({ value: '4', sub: 'toplam; bu aralık okunamadı' });
  });
  it('istek yok ile okunamadı ayrı', () => {
    expect(requestTile({ ...base.request, none: true }, 'tr')).toMatchObject({ value: '—', sub: 'bu aralıkta istek görünmüyor' });
    expect(requestTile({ ...base.request, failed: true }, 'tr')).toMatchObject({ value: '—', sub: 'okunamadı' });
  });
});

describe('başlık, ad, problem satırı', () => {
  it('ayakta kalma iki birimle', () => {
    expect(podUpText('2026-12-22T08:00:00Z', NOW, 'tr')).toBe('3 gün 4 saattir ayakta');
    expect(podUpText('2026-12-25T10:55:00Z', NOW, 'tr')).toBe('1 saat 5 dakikadır ayakta');
    expect(podUpText('2026-12-25T11:48:00Z', NOW, 'tr')).toBe('12 dakikadır ayakta');
    expect(podUpText(undefined, NOW, 'tr')).toBe('');
  });
  it('başlık satırı', () => {
    expect(podHeadParts({ row: row(), gone: false, validFrom: '2026-12-22T08:00:00Z', lastDataNs: (NOW - 20_000) * 1e6, nowMs: NOW }, 'tr'))
      .toEqual(['çalışıyor, 2/2 konteyner hazır', '3 gün 4 saattir ayakta', 'son veri 20 sn önce']);
    expect(podHeadParts({ gone: true, validFrom: '2026-12-22T08:00:00Z', nowMs: NOW }, 'tr')).toEqual(['artık yok']);
  });
  it('host adı 63 karakterde kesilir, sondaki ayraç atılır', () => {
    expect(podHostname('kisa-ad')).toBe('kisa-ad');
    expect(podHostname(`${'a'.repeat(62)}-bcd`)).toBe('a'.repeat(62));
  });
  it('problem satırı: yok, okunamadı, servis bilinmiyor ayrı', () => {
    expect(problemLineText('none', 0, '', 'tr')).toBe("Bu pod'un servisinde açık problem yok.");
    expect(problemLineText('failed', 0, '', 'tr')).toBe('Açık problemler okunamadı.');
    expect(problemLineText('noService', 0, '', 'tr')).toContain('bakılamadı');
    expect(problemLineText('inherited', 2, 'Hata oranı', 'tr')).toBe("Bu pod'un servisinde 2 açık problem var: Hata oranı");
  });
  it('memText birim sınırı', () => {
    expect(memText(1023.8 * MiB, 'tr')).toBe('1,00 GiB');
    expect(memText(null, 'tr')).toBe('—');
  });
});

describe('containerUsage — konteyner başına', () => {
  const pt = (name: string, ...v: number[]) => ({ name, points: v.map((value, i) => ({ bucket: i, value })) });
  const res = {
    cpu: [pt('app', 0.1, 0.29), pt('proxy', 0.02)], mem: [pt('app', 1.7 * GiB), pt('proxy', 60 * MiB)],
    containers: [{ container: 'app', cpuLimitCores: 0.8, memLimitBytes: 2.4 * GiB }, { container: 'proxy' }],
  };
  it('değer paydasıyla; sınırı olmayan ayrı', () => {
    const [app, proxy] = containerUsage({ res, resState: 'ok', throttle: [pt('app', 0)], throttleState: 'series' }, 'tr');
    expect(app.mem.text).toBe('1,7 GiB / 2,4 GiB sınır');
    expect(app.cpu.text).toBe('0,29 / 0,8 çekirdek');
    expect(app.throttle).toEqual({ text: 'yok' });
    expect(proxy.mem).toMatchObject({ text: '60,0 MiB', tip: 'Sınır tanımlı değil' });
    expect(proxy.throttle).toMatchObject({ text: 'yok', tip: 'CPU sınırı tanımlı değil' });
  });
  it('okunamayan ile boş karışmaz', () => {
    const [app] = containerUsage({ res: { ...res, mem: null, memFailed: true, containers: null, limitsFailed: true }, resState: 'ok', throttle: [], throttleState: 'error' }, 'tr');
    expect(app.mem).toMatchObject({ text: '—', tip: 'Okunamadı' });
    expect(app.cpu).toMatchObject({ text: '0,29 çekirdek', tip: 'Sınır okunamadı' });
    expect(app.throttle).toMatchObject({ text: '—', tip: 'Okunamadı' });
  });
  it('sınıra yakın konteyner uyarı tonunda; liste boşsa satır yok', () => {
    const near = containerUsage({ res: { ...res, mem: [pt('app', 2.3 * GiB)] }, resState: 'ok', throttle: [pt('app', 60)], throttleState: 'series' }, 'en');
    expect(near[0].mem.tone).toBe('warn');
    expect(near[0].throttle).toMatchObject({ text: '60%', tone: 'warn' });
    expect(containerUsage({ res: undefined, resState: 'failed', throttle: [], throttleState: 'error' }, 'tr')).toEqual([]);
  });
  it('en yüksek son kısıtlama; seri yoksa null', () => {
    expect(lastThrottlePct([pt('app', 30, 4), pt('proxy', 7)])).toBe(7);
    expect(lastThrottlePct([])).toBeNull();
  });
  it('biten konteynerin son değeri "şimdi" değildir', () => {
    const init = { name: 'init', points: [{ bucket: 0, value: 90 }] };
    const live = pt('app', 1, 1, 1, 1, 4);
    expect(lastThrottlePct([live, init])).toBe(4);
    expect(lastThrottlePct([pt('app', 4), pt('init', 90)], ['app'])).toBe(4);
    const [app, ended] = containerUsage({ res: { ...res, mem: [pt('app', GiB), pt('init', GiB)], cpu: [], containers: [], running: ['app'] }, resState: 'ok', throttle: [], throttleState: 'noSamples' }, 'tr');
    expect(app.mem.text).toBe('1,0 GiB');
    expect(ended.mem).toMatchObject({ text: 'bitti', faint: true });
  });
  it('nearContainer: kendi sınırının %90\'ı; biten sayılmaz', () => {
    const r = { ...res, mem: [pt('app', 2.3 * GiB), pt('init', 2 * GiB)], containers: [{ container: 'app', memLimitBytes: 2.4 * GiB }, { container: 'init', memLimitBytes: 2 * GiB }, { container: 'proxy' }], running: ['app', 'proxy'] };
    expect(nearContainer(r, { mem: true, cpu: true })).toMatchObject({ name: 'app', what: 'mem' });
    expect(nearContainer(r, { mem: false, cpu: true })).toBeUndefined();
  });
});

describe('siblingsText', () => {
  it('yalnız bilinen öteki podlar', () => {
    expect(siblingsText({ siblings: sib, workloadKind: 'Deployment' }, 'tr')).toBe("Aynı deployment'ın öteki 2 pod'u 1,1 GiB civarında.");
    expect(siblingsText({ siblings: { workload: '', pods: 0, count: 0, avg: [] } }, 'tr')).toBe('');
  });
  it('kısmi okuma söylenir', () => {
    expect(siblingsText({ siblings: { ...sib, pods: 120, count: 100, truncated: true }, workloadKind: 'Deployment' }, 'tr')).toBe("Aynı deployment'ın öteki 120 pod'undan okunan 100 tanesi 1,1 GiB civarında.");
  });
});
