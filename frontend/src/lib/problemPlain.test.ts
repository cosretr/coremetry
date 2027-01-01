import { describe, expect, it } from 'vitest';
import { engineRoot, inboxPlainInput, plainDuration, plainImpact, plainProblem, splitEngineTitle, type PlainInput } from './problemPlain';
import { trClockLoc, trPossNum } from './trSuffix';
import type { InboxItem, ProblemStandard, StdMsgArg } from './types';

const std = (k: string, a: Record<string, StdMsgArg> = {}, over: Partial<ProblemStandard> = {}) => ({
  kind: 'x', subject: 'svc-a', headline: 'sunucu metni', headlineMsg: { k, a }, impact: { primary: { text: '', value: 0, normal: 0 }, known: false },
  ...over,
}) as unknown as ProblemStandard;
const pm = (ruleName: string, over: Partial<PlainInput> = {}): PlainInput => ({ ruleId: 'pm:error', service: 'svc-a', ruleName, ...over });
const sp = 'svc-a: ';
const T0 = 1_790_000_000;

/** [ad, girdi, TR başlık, TR soluk satır, EN başlık, EN soluk satır] */
const CASES: [string, PlainInput, string, string, string, string][] = [
  // Yeni motor
  ['motor: hata oranı', pm("svc-a servisinde hata oranı %0,3'ten %23'e çıktı, 2 servis daha etkileniyor, deploy sonrası",
    { metric: 'error_rate', value: 23.2, threshold: 0.3, startedAt: T0 * 1e9, recentDeploy: { version: '4.19.0', timeUnixNs: (T0 - 370) * 1e9, ageSeconds: 9 } }),
  "svc-a isteklerinin %23'ü hata veriyor, 2 servis etkileniyor", 'Normali %0,3. 4.19.0 sürümünden 6 dakika sonra başladı.',
  '23% of svc-a requests are failing, affecting 2 services', 'Normally 0.3%. Started 6 minutes after release 4.19.0.'],
  ['motor: uç nokta, normali bilinmiyor', pm("svc-a servisinde POST /pay hata oranı %15,4'e çıktı (prod-1)", { metric: 'error_rate', value: 15.4, threshold: 5 }),
    "svc-a servisinde POST /pay isteklerinin %15'i hata veriyor", 'Nedeni henüz belli değil.',
    '15% of POST /pay requests on svc-a are failing', 'The cause is not known yet.'],
  ['motor: yanıt süresi', pm("svc-a servisinde yanıt süresi 20 ms'den 800 ms'ye çıktı, 6 servis daha etkileniyor", { metric: 'p50_ms', value: 800, threshold: 20, description: 'x\nKök neden: orders-db (belirsiz): Kök neden belirsiz; ilk bozulan orders-db' }),
    'svc-a yavaşladı, 6 servis etkileniyor', 'Yanıt 20 ms yerine 800 ms. Nedeni henüz belli değil.',
    'svc-a is slow, affecting 6 services', 'Response takes 800 ms instead of 20 ms. The cause is not known yet.'],
  ['motor: ortak veritabanı', pm('Ortak veritabanı orders-db yavaşladı, 6 servis etkileniyor', { metric: 'pm.dep_latency' }),
    'orders-db veritabanı yavaşladı, 6 servis etkileniyor', 'Nedeni henüz belli değil.',
    'database orders-db is slow, affecting 6 services', 'The cause is not known yet.'],
  ['motor: bağımlılık çağrısı, kök başka', pm('svc-a servisinde rates-api çağrıları hata veriyor', { description: 'x\nKök neden: dns-edge (güven zayıf): Bozulan tek varlık dns-edge' }),
    'svc-a servisinin rates-api çağrıları hata veriyor', 'dns-edge kaynaklı olabilir.',
    'Calls from svc-a to rates-api are failing', 'It may be caused by dns-edge.'],
  ['motor: disk', pm('report-host-02 sunucusunda disk dolmak üzere', { ruleId: 'pm:resource', metric: 'pm.disk', value: 92, threshold: 0 }),
    'report-host-02 sunucusunda disk dolmak üzere', 'Doluluk %92.', 'A disk on host report-host-02 is almost full', '92% full.'],
  ['motor: kuyruk', pm('invoice-events kuyruğunda bekleyen kayıt birikiyor', { ruleId: 'pm:resource', metric: 'pm.lag', value: 41000, threshold: 120 }),
    'invoice-events kuyruğunda kayıt birikiyor', '41.000 kayıt bekliyor.', 'Records are piling up in queue invoice-events', '41,000 records are waiting.'],
  ['motor: hazır pod yok, kapandı', pm('billing iş yükünde hazır pod yok (prod-1), 1 servis etkileniyor', { resolved: true }),
    'billing iş yükü çalışmadı, hazır pod yoktu, 1 servis etkilendi', '', 'workload billing was down, no pod was ready, affected 1 service', ''],
  ['motor: kaynak eşiği', pm("svc-a-7f pod'unda heap doluluğu eşiği aştı"), "svc-a-7f pod'u uygulama belleği dolmak üzere", '', 'pod svc-a-7f application memory is almost full', ''],
  ['motor: izleme', pm('İzleme kesildi: thanos-1, prod-1'), 'thanos-1, prod-1 artık veri göndermiyor', 'Durumu bu sürede bilinmiyor.', 'thanos-1, prod-1 stopped sending data', 'Its state is unknown meanwhile.'],
  // Makine öğrenmesi
  ['ML: hata', { service: 'svc-a', std: std('h.mlErr', { svc: 'svc-a', n: '0.4%', v: '6.8%', x: '17' }) },
    "svc-a isteklerinin %6,8'i hata veriyor", 'Normali %0,4. Nedeni henüz belli değil.', '6.8% of svc-a requests are failing', 'Normally 0.4%. The cause is not known yet.'],
  ['ML: tepe + şimdi', { service: 'svc-a', std: std('h.mlEpErrPeak', { svc: 'svc-a', op: 'GET /x', p: '40%', v: '0.9%', n: '0.4%' }) },
    "svc-a servisinde GET /x isteklerinin en çok %40'ı hata verdi", 'Şimdi %0,9. Normali %0,4. Nedeni henüz belli değil.',
    'Up to 40% of GET /x requests on svc-a failed', 'Now 0.9%. Normally 0.4%. The cause is not known yet.'],
  ['ML: en yavaş istekler', { service: 'svc-a', std: std('h.mlRtSlow', { svc: 'svc-a', n: '800 ms', v: '2,900 ms', x: '3.6' }) },
    'svc-a yavaşladı', 'En yavaş isteklerde yanıt 800 ms yerine 2,9 saniye. Nedeni henüz belli değil.',
    'svc-a is slow', 'The slowest requests take 2.9 seconds instead of 800 ms. The cause is not known yet.'],
  ['ML: kuyruk', { service: 'billing', std: std('h.mlLagT', { svc: 'billing', n: '120', v: '41,000', t: 'invoice-events' }, { lag: { topic: 'invoice-events', observed: 41000, baseline: 120 } }) },
    'billing kuyruğa yetişemiyor', 'invoice-events kuyruğunda 41.000 kayıt bekliyor, normali 120.',
    'billing cannot keep up with its queue', '41,000 records are waiting in invoice-events, normally 120.'],
  ['ML: bellek sınırı', { std: std('h.mlOom', { wl: 'billing', n: '3', win: '10', m: '5', lim: '512' }) },
    'billing bellek sınırına takılıp yeniden başlıyor', '10 dakikada 5 kez bellek yetersizliğinden kapandı.', 'billing keeps hitting its memory limit and restarting', 'Killed 5 times for lack of memory in 10 minutes.'],
  // Kural, veritabanı, sunucu, kontrol, dış kaynak, hata grubu
  ['kullanıcı kuralı', { service: 'svc-a', ruleId: 'r-1', ruleName: 'Ödeme hatası', metric: 'error_rate', value: 12.4, threshold: 5, std: std('h.rule', { sp, name: 'Ödeme hatası' }, { kind: 'rule.user' }) },
    "svc-a isteklerinin %12'si hata veriyor", 'Sınır %5. Kural: Ödeme hatası. Nedeni henüz belli değil.', '12% of svc-a requests are failing', 'Limit 5%. Rule: Ödeme hatası. The cause is not known yet.'],
  ['ürün kuralı: ad görünmez', { service: 'svc-a', ruleId: 'builtin-p99', ruleName: 'High p99', metric: 'p99_ms', value: 1234, threshold: 1000, std: std('h.rule', { sp, name: 'High p99' }, { kind: 'rule.builtin' }) },
    'svc-a yavaşladı', 'Yanıt süresi 1,2 saniye. Sınır 1 saniye. Nedeni henüz belli değil.', 'svc-a is slow', 'Response takes 1.2 seconds. Limit 1 second. The cause is not known yet.'],
  ['veritabanı', { service: 'db:oracle@10.0.0.1', ruleId: 'db-health:oracle@10.0.0.1/CORE', threshold: 5, std: std('h.dbErr', { sp, vPct: 9 }) },
    "CORE veritabanı çağrılarının %9'u hata veriyor", 'Sınır %5. Nedeni henüz belli değil.', '9% of calls to database CORE are failing', 'Limit 5%. The cause is not known yet.'],
  ['sunucu diski', { service: 'svc-a', ruleId: 'host-disk', metric: 'x', value: 92.4, threshold: 90, description: '`C:` diski %92 dolu, 12.3 GB boş · sunucu app-host-1', std: std('h.rule', { sp, name: 'Host disk' }, { kind: 'runtime.host_disk' }) },
    'app-host-1 sunucusunda C: diski dolmak üzere', 'Doluluk %92.', 'Disk C: on host app-host-1 is almost full', '92% full.'],
  ['sunucu servisi', { service: 'svc-a', ruleId: 'host-service', std: std('h.hostService', { sp: 'app-host-1: ', name: 'Spooler' }) },
    'app-host-1 sunucusunda Spooler servisi durdu', '', 'Service Spooler stopped on host app-host-1', ''],
  ['sentetik', { service: 'checkout', std: std('h.monitor', { sp: 'Login ping: ' }) }, 'Login ping kontrolü başarısız', '', 'Check Login ping is failing', ''],
  ['dış kaynak', { service: 'ext:grid-1', std: std('h.extDown', { sp: 'grid-1: ' }) }, 'grid-1 dış kaynağına ulaşılamıyor', 'Ölçüleri bu sürede okunamıyor.', 'External source grid-1 is unreachable', 'Its metrics cannot be read meanwhile.'],
  ['hata grubu geri geldi', { service: 'svc-a', std: std('h.ex.tech.reg', { sp, t: 'HTTP 503' }) }, 'svc-a hata veriyor: HTTP 503', 'Çözülmüştü, yeniden başladı.', 'svc-a is failing: HTTP 503', 'It was resolved and came back.'],
  ['çözülmüş', { service: 'svc-a', resolved: true, std: std('h.errUp', { sp, vPct: 15.4, nPct: 0.3 }) }, "svc-a isteklerinin %15'i hata verdi", 'Normali %0,3.', '15% of svc-a requests failed', 'Normally 0.3%.'],
  ['tanınmayan: sunucu metni, iç sözcük düşer', { service: 'svc-a', std: std('h.yeni', {}, { headline: 'svc-a: kural ihlali — Özel' }) }, 'svc-a: Özel', '', 'svc-a: Özel', ''],
];

describe('plainProblem', () => {
  it.each(CASES)('%s', (_n, p, trTitle, trSub, enTitle, enSub) => {
    const view = (lang: 'tr' | 'en') => { const r = plainProblem(p, lang); return [r.title, [r.normal, r.cause].filter(Boolean).join(' ')]; };
    expect(view('tr')).toEqual([trTitle, trSub]);
    expect(view('en')).toEqual([enTitle, enSub]);
  });

  it('kök aday Problem\'in kendisiyse ya da deploy Problem\'den sonraysa neden yazılmaz', () => {
    const own = pm('svc-a servisinde rates-api çağrıları yavaşladı', { description: 'Kök neden: svc-a: Bozulan tek varlık svc-a' });
    expect(plainProblem(own, 'tr').cause).toBe('Nedeni henüz belli değil.');
    const late = pm('svc-a erişilemiyor', { startedAt: 10e9, recentDeploy: { version: '2', timeUnixNs: 20e9, ageSeconds: 1 } });
    expect(plainProblem(late, 'tr').cause).toBe('Nedeni henüz belli değil.');
  });

  it('motor başlığının ekleri ve kök satırı', () => {
    expect(splitEngineTitle('X erişilemiyor (prod-1), 3 servis daha etkileniyor, deploy sonrası')).toEqual({ core: 'X erişilemiyor', cluster: 'prod-1', affected: 3, deploy: true });
    expect(engineRoot('a\nKök neden: orders-db (güven zayıf): Bozulan')).toEqual({ name: 'orders-db', sure: false });
    expect(engineRoot('a\nKök neden: orders-db (belirsiz): x')).toBeNull();
  });
});

describe('manşet anahtarı olmayan satır', () => {
  it.each([
    [{ service: 'a-api', ruleName: 'ML · servis anomalisi', metric: 'error_rate', value: 12 }, "a-api isteklerinin %12'si hata veriyor", ''],
    [{ service: 'a-api', ruleName: 'ML · x', metric: 'p95_ms', value: 2400, threshold: 3 }, 'a-api yavaşladı', 'Yanıt süresi 2,4 saniye.'],
    [{ service: 'a-api', ruleName: 'ML · servis anomalisi', metric: 'foo' }, 'a-api olağan dışı davranıyor', ''],
    [{ service: 'a-api', ruleName: 'Sepet kuralı', metric: 'foo' }, 'Sepet kuralı', ''],
  ])('%j', (p, title, normal) => {
    expect(plainProblem(p, 'tr')).toMatchObject({ title, normal });
  });
});

describe('plainImpact', () => {
  const item = (over: Partial<InboxItem>) => ({ kind: 'problem', title: '', service: 's', startedAt: 1, status: 'open', ...over }) as InboxItem;
  it.each<[string, Partial<InboxItem>, string, string]>([
    ['hatalı istek', { std: std('x', {}, { impactSummary: { kind: 'errors', perMin: 139.6, rank: 1, text: '' } }) }, 'dakikada 140 hatalı istek', '140 failed requests per minute'],
    ['kuyruk', { std: std('x', {}, { impactSummary: { kind: 'lag', backlog: 41000, rank: 1, text: '' } }) }, '41.000 kayıt', '41,000 records'],
    ['motor: servis', { title: 'X erişilemiyor, 1 servis etkileniyor', problem: { id: 'p', ruleId: 'pm:unavail', metric: '', value: 0, threshold: 0 } }, '1 servis', '1 service'],
    ['hata grubu', { kind: 'exception', exception: { fingerprint: 'f', type: 'T', message: '', occurrences: 1204 } }, '1.204 kez görüldü', 'seen 1,204 times'],
    ['ölçülmemiş', {}, '', ''],
  ])('%s', (_n, over, tr, en) => {
    expect([plainImpact(item(over), 'tr'), plainImpact(item(over), 'en')]).toEqual([tr, en]);
  });
  it('inboxPlainInput kapanmış satırı geçmiş zamana çevirir', () => {
    expect(inboxPlainInput(item({ resolvedAt: 5 })).resolved).toBe(true);
  });
});

describe('ekler ve süre', () => {
  it.each([['15,4', "15,4'ü"], ['0,3', "0,3'ü"], ['0,25', "0,25'i"], ['100', "100'ü"], ['6,8', "6,8'i"], ['0,06', "0,06'sı"]])('%s', (v, want) => { expect(trPossNum(v)).toBe(want); });
  it.each([['12:06', "12:06'da"], ['17:45', "17:45'te"], ['06:40', "06:40'ta"], ['09:00', "09:00'da"], ['24.10 08:20', "24.10 08:20'de"]])('%s', (v, want) => { expect(trClockLoc(v)).toBe(want); });
  it.each([[12, '12 saniye'], [1620, '27 dakika'], [18000, '5 saat'], [266000, '3 gün']])('%i sn', (s, want) => { expect(plainDuration(s, 'tr')).toBe(want); });
});
