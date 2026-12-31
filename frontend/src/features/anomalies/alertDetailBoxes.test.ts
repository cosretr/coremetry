// alertDetailBoxes — v0.10.2127 (Problems sadeleştirme S7). Dört kutunun
// metni deterministik; alan yoksa kutu gizli (null), uydurma dolgu yok.
import { describe, it, expect } from 'vitest';
import { alertWhatText, alertWhoText, alertCause, ratioShown, detailPrioText, detailMeasureLine, alertPlainWhat, alertWhatPlainText, headMs } from './alertDetailBoxes';
import type { Problem, ProblemStandard } from '@/lib/types';

const base = {
  ruleId: 'builtin:error_rate', ruleName: 'High error rate', service: 'checkout',
  metric: 'error_rate', value: 12.4, threshold: 5,
} as Pick<Problem, 'ruleId' | 'ruleName' | 'service' | 'metric' | 'value' | 'threshold'>;

const std = (over: Partial<ProblemStandard> = {}): ProblemStandard => ({
  family: 'error', kind: 'anomaly.error_rate', subject: 'checkout', headline: 'checkout: hata oranı arttı',
  impact: { primary: { text: 'hata oranı %12,4 (normal %5)', value: 12.4, normal: 5 }, known: true, floor: {} },
  since: { startedAt: 1, durationSec: 60, ongoing: true },
  evidence: { sentence: 'Kural eşiği aşıldı; ölçü span\'lerden (örneklenmiş).', source: 'span' },
  confidence: { level: 'high', gates: [] },
  nextStep: { text: 'x' },
  notify: {},
  ...over,
} as unknown as ProblemStandard);

describe('alertWhatText', () => {
  it.each([
    ['standart yok', {}, undefined, 'High error rate — checkout: error_rate değeri 12.40, eşik 5.00.'],
    ['kanıt cümlesi eklenir', {}, std(), 'High error rate — checkout: error_rate değeri 12.40, eşik 5.00. Kural eşiği aşıldı; ölçü span\'lerden (örneklenmiş).'],
    ['öncelik gerekçesi eklenir', { priorityReason: 'kullanıcı trafiği etkileniyor' }, undefined,
      'High error rate — checkout: error_rate değeri 12.40, eşik 5.00. Öncelik gerekçesi: kullanıcı trafiği etkileniyor.'],
  ] as const)('%s', (_n, over, s, want) => {
    expect(alertWhatText({ ...base, ...over }, s)).toBe(want);
  });
});

describe('alertWhoText', () => {
  it('özne yoksa kutu yok', () => {
    expect(alertWhoText({ ...base, service: '' })).toBeNull();
  });
  it('yalnız özne', () => {
    expect(alertWhoText(base)).toBe('checkout etkileniyor.');
  });
  it('ölçülen etki + çağıranlar (3 ve fazlası) + pod + küme', () => {
    const s = std({ impact: { primary: { text: 'hata oranı %12,4 (normal %5)' }, known: true, floor: {}, callers: ['a', 'b', 'c', 'd', 'e'] } as unknown as ProblemStandard['impact'] });
    expect(alertWhoText({ ...base, pod: 'checkout-7f9', clusters: ['prod-a', 'prod-b'] }, s))
      .toBe('checkout etkileniyor (hata oranı %12,4 (normal %5)) · çağıran 5 servis: a, b, c ve 2 diğeri · pod checkout-7f9 · küme: prod-a, prod-b.');
  });
  it('etki bilinmiyorsa ölçü yazılmaz; pod servisle aynıysa yazılmaz', () => {
    const s = std({ impact: { primary: { text: 'kullanıcı etkisi doğrulanmadı' }, known: false, floor: {} } as unknown as ProblemStandard['impact'] });
    expect(alertWhoText({ ...base, pod: 'checkout' }, s)).toBe('checkout etkileniyor.');
  });
});

describe('alertCause', () => {
  it.each([
    ['hipotez yok', undefined, null],
    ['şüpheli boş', { topSuspect: '', topScore: 0, confidence: 0.9 }, null],
    ['güven eşiğin altında (0.49)', { topSuspect: 'payments', topScore: 1, confidence: 0.49 }, null],
  ] as const)('%s → kutu yok', (_n, rc, want) => {
    expect(alertCause({ ...base, rootCause: rc })).toBe(want);
  });
  it('eşikte (0.5) başka servis', () => {
    expect(alertCause({ ...base, rootCause: { topSuspect: 'payments', topScore: 1, confidence: 0.5 } }))
      .toEqual({ text: 'En olası kaynak: payments.', confidence: '%50 güven', suspect: 'payments', label: 'payments', before: 'En olası kaynak: ', after: '.' });
  });
  it('kendisi + deploy', () => {
    expect(alertCause({
      ...base, rootCause: { topSuspect: 'checkout', topScore: 1, confidence: 0.724 },
      recentDeploy: { version: 'v2.0.0', timeUnixNs: 1, ageSeconds: 600 },
    })).toMatchObject({ suspect: 'checkout', before: 'Sorun büyük olasılıkla ', text: 'Sorun büyük olasılıkla checkout servisinin kendisinde. Başlangıçtan 10 dk önce v2.0.0 deploy edildi.', confidence: '%72 güven' });
  });
});

// v0.10.2475 — consumer lag Problem'i: ham ölçü satırı ("ml_group_lag value
// 17936.00, threshold 5.00") yerine manşet; "kim" topic + mesaj + başlangıç.
describe('consumer lag kutuları', () => {
  const lagP = { ruleId: 'anomaly-auto:group:a', ruleName: 'ML · anomali grubu', service: 'checkout', metric: 'ml_group_lag', value: 17936, threshold: 5 } as typeof base;
  const s = std({
    family: 'rule', kind: 'anomaly_auto',
    headline: 'checkout · Kafka consumer lag: normalde ~5 mesaj, şimdi 26 (topic orders-topic).',
    headlineMsg: { k: 'h.mlLagT', a: { svc: 'checkout', n: '5', v: '26', t: 'orders-topic' } },
    impact: { primary: { text: 'topic orders-topic: 26 mesaj geride (normalde ~5)', msg: { k: 'imp.lagT', a: { t: 'orders-topic', v: '26', n: '5' } } }, known: true, floor: {} } as unknown as ProblemStandard['impact'],
    evidence: { sentence: 'Lag etki kuralının eşiğini aştı; ölçü VictoriaMetrics\'ten (örneklenmemiş).', source: 'vm' } as ProblemStandard['evidence'],
    since: { startedAt: new Date(2026, 10, 26, 12, 35).getTime() * 1e6, durationSec: 60, ongoing: true },
    lag: { topic: 'orders-topic', observed: 26, baseline: 5 },
  });
  it('ne oluyor: manşet + kanıt, ham ölçü adı yok', () => {
    const txt = alertWhatText(lagP, s);
    expect(txt).toBe('checkout · Kafka consumer lag: normalde ~5 mesaj, şimdi 26 (topic orders-topic). Lag etki kuralının eşiğini aştı; ölçü VictoriaMetrics\'ten (örneklenmemiş).');
    expect(txt).not.toMatch(/ml_group_lag|eşik 5/);
  });
  it('kim etkileniyor: topic, mesaj ve başlangıç (TR / EN)', () => {
    expect(alertWhoText(lagP, s)).toMatch(/^checkout \(consumer\) — topic orders-topic: 26 mesaj geride \(normalde ~5\) · (26\.11 )?12:35 başladı\.$/);
    expect(alertWhoText(lagP, s, 'en')).toMatch(/^checkout \(consumer\) — topic orders-topic: 26 messages behind \(normally ~5\) · started (26\.11 )?12:35\.$/);
  });
});

// v0.10.2510 — düz cümlenin oran kuralı ve Ayrıntılar'daki öncelik gerekçesi.
describe('ratioShown / detailPrioText (v0.10.2510)', () => {
  it.each([
    [1250, 375, 1250 / 375],
    [7419, 0, null],
    [7419, 1, null],
    [380, 375, null],
  ] as const)('%s / %s', (v, n, want) => {
    expect(ratioShown(v, n)).toBe(want);
  });
  it('normal ≈ 0: oran yazılmaz', () => {
    expect(detailPrioText('critical + 7419.0x threshold', null, true, 'en')).toBe('critical');
    expect(detailPrioText('critical + 7419.0x threshold', null, false, 'en')).toBe('critical');
  });
  it('oran tek ondalık, × işaretiyle', () => {
    expect(detailPrioText('critical + 3.3x threshold', null, false, 'en')).toBe('critical, 3.3× the threshold');
    expect(detailPrioText('critical + 3.3x threshold', null, false, 'tr')).toBe('critical, eşiğin 3,3×');
  });
  it('başka gerekçe aynen', () => {
    expect(detailPrioText('kullanıcı trafiği etkileniyor', null, false, 'tr')).toBe('kullanıcı trafiği etkileniyor');
  });
});

// v0.10.2512 — Ayrıntılar'daki ölçü satırı okunur ad + lib/format; diğer istek türlerinin düz cümlesi.
describe('detailMeasureLine (v0.10.2512)', () => {
  it.each([
    ['ML gecikme', { ruleId: 'anomaly-auto:svc:payments', ruleName: 'x', service: 'payments', metric: 'p50_ms', value: 1250, threshold: 375 }, 'ML · service anomaly', 'en',
      'ML · service anomaly — payments: median response time 1.25 s, threshold 375 ms.'],
    ['ML hata oranı (0–1 kesir)', { ruleId: 'anomaly-auto:svc:payments', ruleName: 'x', service: 'payments', metric: 'error_rate', value: 0.042, threshold: 0.003 }, 'ML · service anomaly', 'en',
      'ML · service anomaly — payments: failure rate 4.2%, threshold 0.3%.'],
    ['kural hata oranı (yüzde)', { ruleId: 'builtin:error_rate', ruleName: 'High error rate', service: 'checkout', metric: 'error_rate', value: 12.4, threshold: 5 }, '', 'tr',
      'High error rate — checkout: hata oranı %12,4, eşik %5.'],
    ['z-skor anomali: normal', { ruleId: 'anomaly:checkout:http_p99_ms', ruleName: 'Anomaly', service: 'checkout', metric: 'http_p99_ms', value: 900, threshold: 300 }, '', 'en',
      'Anomaly — checkout: p99 response time 900 ms, normal 300 ms.'],
  ] as const)('%s', (_n, p, name, lang, want) => {
    expect(detailMeasureLine(p as never, name, lang)).toBe(want);
  });
});

describe('alertPlainWhat — diğer istek türleri (v0.10.2512)', () => {
  const mk = (k: string, a: Record<string, unknown>) => std({ subject: 'checkout', headlineMsg: { k, a }, since: { startedAt: 0, durationSec: 300, ongoing: true } } as never);
  const p = { metric: 'x', value: NaN, threshold: NaN, startedAt: 0, status: 'open' } as never;
  it.each([
    ['p99 artışı', 'h.p99Up', { sp: 'checkout: ', vMs: 1450, nMs: 320 }, 'checkout: p99 response time is 1.45 s; normally 320 ms (4.5× slower).'],
    ['kural hata artışı', 'h.errUp', { sp: 'checkout: ', vPct: 3.25, nPct: 0.4 }, 'checkout: failure rate is 3.25%; normally 0.4%.'],
    ['normal ≈ 0 hata', 'h.mlErrZero', { svc: 'checkout', v: '6.8%' }, 'checkout: failure rate is 6.8%; normally about 0.'],
    // 2026-12-19 (D5): açık Problem — tepe ve ayrı "now".
    ['tepe + şimdi', 'h.mlErrPeak', { svc: 'checkout', p: '6.8%', v: '0.9%', n: '0.4%' }, 'checkout: failure rate 6.8% (peak), now 0.9%; normally 0.4%.'],
    ['tepe + şimdi, normal ≈ 0', 'h.mlErrPeakZero', { svc: 'checkout', p: '1.3%', v: '0%' }, 'checkout: failure rate 1.3% (peak), now 0%; normally about 0.'],
    ['trafik düşüşü', 'h.rateDrop', { sp: 'checkout: ', vNum: 3.5, nNum: 40 }, 'checkout: request rate is 3.5 requests/s; normally 40.'],
    ['trafik düşüşü %', 'h.rateDropPct', { sp: 'checkout: ', vNum: 3.5, dPct: 91.25 }, 'checkout: request rate dropped by 91.3%, now 3.5 requests/s.'],
    ['sessizlik', 'h.silent', { sp: 'checkout: ' }, 'checkout: no requests in recent minutes.'],
  ] as const)('%s', (_n, k, a, want) => {
    const r = alertPlainWhat(p, mk(k, a), 'en');
    expect(r?.sentence).toBe(want);
    expect(r?.sentence).not.toMatch(/\d+\.\dx/);
  });
  it('OOM / exception: düz cümle yok (değer çifti yok)', () => {
    expect(alertPlainWhat(p, mk('h.mlOom', { wl: 'w', n: 2 }), 'en')).toBeNull();
    expect(alertPlainWhat(p, mk('h.ex.generic', { sp: 'a: ', t: 'NPE' }), 'en')).toBeNull();
  });
});

// v0.10.2564 — "Ne oluyor" cümlesi başlıkla AYNI değeri ve ölçüyü söyler: Problem Value'su tepe
// değeridir (yalnız yükselir), başlık güncel 5 dk değeri; sayı manşetten okunur.
describe('alertPlainWhat — yanıt süresi başlıkla aynı (v0.10.2564)', () => {
  const mk = (k: string, a: Record<string, unknown>) => std({ subject: 'checkout', headlineMsg: { k, a }, since: { startedAt: 0, durationSec: 300, ongoing: true } } as never);
  const peak = { metric: 'p50_ms', value: 2400, threshold: 61, startedAt: 0, status: 'open' } as never;
  it('değer başlıktan (tepe değil), ölçü başlıktan', () => {
    const r = alertPlainWhat(peak, mk('h.mlRtMed', { svc: 'checkout', n: '61 ms', v: '1,250 ms', x: '20.5' }), 'en');
    expect(r?.sentence).toContain('1.25 s');
    expect(r?.sentence).toContain('61 ms');
    expect(r?.sentence).not.toContain('2.4 s');
    expect(r?.stat).toBe('p50');
    const slow = alertPlainWhat(peak, mk('h.mlRtSlow', { svc: 'checkout', n: '90 ms', v: '1,500 ms', x: '16.7' }), 'en');
    expect(slow?.stat).toBe('p90');
    expect(slow?.normalMs).toBe(90);
  });
  it('manşet argümanı okunamazsa Problem değeri', () => {
    const r = alertPlainWhat(peak, mk('h.mlRtMed', { svc: 'checkout' }), 'en');
    expect(r?.sentence).toContain('2.4 s');
  });
  it('headMs biçimleri', () => {
    expect(headMs('1,250 ms')).toBe(1250);
    expect(headMs('61 ms')).toBe(61);
    expect(headMs('x')).toBeNaN();
    expect(headMs(5)).toBeNaN();
  });
});

// v0.10.2515 — OOM ve exception türlerinde düz cümle (değerler saklı kanıttan), oran yok.
describe('alertPlainWhat — OOM ve exception (v0.10.2515)', () => {
  const p = { metric: 'x', value: NaN, threshold: NaN, startedAt: 0, status: 'open' } as never;
  const mk = (k: string, a: Record<string, unknown>, over: Record<string, unknown> = {}) =>
    std({ subject: 'orders', headlineMsg: { k, a }, since: { startedAt: 0, durationSec: 300, ongoing: true }, ...over } as never);
  const oomImp = { impact: { primary: { text: '2/3 pod OOMKilled, 30 dk\'da 4 kez', msg: { k: 'imp.oom', a: { n: '2', t: '3', k: '4', win: '30' } } }, known: true, floor: {} } };
  it.each([
    ['OOM, 30 dk sayısı farklı EN', 'h.mlOom', { wl: 'orders-api', n: '2', win: '15', m: '3', lim: '512' }, oomImp, 'en', 'orders-api: OOMKilled 3 times in 15 min (4 in 30 min); 2 of 3 pods affected.'],
    ['OOM, 30 dk sayısı farklı TR', 'h.mlOom', { wl: 'orders-api', n: '2', win: '15', m: '3', lim: '512' }, oomImp, 'tr', "orders-api: 15 dk'da 3 kez OOMKilled (30 dk'da 4); 3 pod'un 2 tanesi etkilendi."],
    ['OOM, sayılar aynı → parantez yok', 'h.mlOom', { wl: 'orders-api', n: '2', win: '30', m: '4', lim: '512' }, oomImp, 'en', 'orders-api: OOMKilled 4 times in 30 min; 2 of 3 pods affected.'],
    ['OOM (yalnız manşet)', 'h.mlOomNoLim', { wl: 'orders-api', n: '2', win: '15', m: '3' }, {}, 'en', 'orders-api: OOMKilled 3 times in 15 min; 2 pods affected.'],
    ['fırtına EN', 'h.storm', { cNum: 7 }, {}, 'en', 'New errors appeared in 7 services at the same time.'],
    ['fırtına TR', 'h.storm', { cNum: 7 }, {}, 'tr', '7 serviste aynı anda yeni hata görüldü.'],
    ['paylaşılan', 'h.shared', { sp: 'orders: ', cNum: 3 }, {}, 'en', 'orders: the same error appeared in 3 services at once (shared dependency).'],
    ['exception grubu EN', 'h.ex.generic', { sp: 'orders: ', t: 'NullPointerException' },
      { impact: { primary: { text: '', msg: { k: 'imp.occur', a: { cNum: 1234 } } }, known: true, floor: {} } }, 'en', 'orders: NullPointerException (exception) occurred 1,234 times.'],
    ['exception grubu TR geri döndü', 'h.ex.tech.reg', { sp: 'orders: ', t: 'HTTP 503' },
      { evidence: { sentence: '', source: 'exception', sampled: false, msg: { k: 'ev.group', a: { cNum: 12 } } } }, 'tr', 'orders: HTTP 503 (teknik hata) 12 kez görüldü; çözüldükten sonra geri döndü.'],
  ] as const)('%s', (_n, k, a, over, lang, want) => {
    const r = alertPlainWhat(p, mk(k, a, over), lang);
    expect(r?.sentence).toBe(want);
    expect(r?.signal).toBe('other');
    expect(r?.sentence).not.toMatch(/×|\dx\b/);
  });
  it('ölümcül altyapı hatası: değer yok → düz cümle yok (eski metin)', () => {
    expect(alertPlainWhat(p, mk('h.fatal', { sp: 'orders: ' }), 'en')).toBeNull();
  });
  it('exception sayısı yoksa düz cümle yok', () => {
    expect(alertPlainWhat(p, mk('h.ex.generic', { sp: 'orders: ', t: 'X' }, { impact: { primary: { text: '' }, known: false, floor: {} }, evidence: { sentence: '', source: 'exception', sampled: false } }), 'en')).toBeNull();
  });
});

describe('alertWhatPlainText — düz cümlesiz tür (v0.10.2515)', () => {
  it('okunur ölçü adı + lib/format, ham anahtar yok', () => {
    const txt = alertWhatPlainText({ ...base, startedAt: 0, status: 'open' } as never, null, null, 'en', 0, 'High error rate');
    expect(txt.startsWith('High error rate — checkout: failure rate 12.4%, threshold 5%.')).toBe(true);
    expect(txt).not.toMatch(/error_rate|12\.40/);
  });
});

// v0.10.2515 — pod belleği düzenli artıyor (pod_mem_leak): sunucunun ham
// argümanları (bayt / saniye / yüzde) lib/format ile; TR + EN; istek grafiği yok.
describe('alertPlainWhat — bellek sızıntısı (v0.10.2515)', () => {
  const MiB = 1024 * 1024;
  const mk = (k: string, a: Record<string, unknown>) => std({ subject: 'cart-api', headlineMsg: { k, a }, since: { startedAt: 0, durationSec: 300, ongoing: true } } as never);
  const p = { metric: 'mem_leak', value: 76, threshold: 5.4, startedAt: 0, status: 'open' } as never;
  const args = { wl: 'cart', n: 1, tot: 1, win: '6', fromB: 512 * MiB, toB: 780 * MiB, rateB: 45 * MiB, limB: 1024 * MiB, etaSec: 5 * 3600 };
  it.each([
    ['süre TR', 'h.mlMemLeak', args, 'tr', 'cart: pod belleği düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45,0 MiB); bu hızla 1,00 GiB limitine yaklaşık 5 sa içinde ulaşır.'],
    ['süre EN', 'h.mlMemLeak', args, 'en', 'cart: pod memory is rising steadily — 512 MiB → 780 MiB in 6 h (+45.0 MiB per hour); at this rate it reaches the 1.00 GiB limit in about 5 h.'],
    ['çok pod TR', 'h.mlMemLeak', { ...args, n: 2, tot: 3 }, 'tr', 'cart: 3 pod\'un 2 tanesinde bellek düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45,0 MiB); bu hızla 1,00 GiB limitine yaklaşık 5 sa içinde ulaşır.'],
    ['dolu EN', 'h.mlMemLeakFull', { ...args, usedPct: 86 }, 'en', 'cart: pod memory is rising steadily — 512 MiB → 780 MiB in 6 h (+45.0 MiB per hour); 86% of the 1.00 GiB limit is used.'],
    ['limitsiz TR', 'h.mlMemLeakNoLim', args, 'tr', 'cart: pod belleği düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45,0 MiB); bellek limiti tanımlı değil.'],
  ] as const)('%s', (_n, k, a, lang, want) => {
    const r = alertPlainWhat(p, mk(k, a), lang);
    expect(r?.sentence).toBe(want);
    expect(r?.signal).toBe('other');
    expect(r?.sentence).not.toMatch(/working_set|kube_/);
  });
  it('sayı eksik → düz cümle yok', () => {
    expect(alertPlainWhat(p, mk('h.mlMemLeak', { wl: 'cart' }), 'en')).toBeNull();
  });
});

// Yeni Problem motorunun satırı: "Ne oluyor" motorun düz cümlesidir; `threshold` eşik değil olağan değerdir.
describe('pm: satırı', () => {
  const pm = { ...base, ruleId: 'pm:resource', ruleName: 'checkout bağlantı havuzu doldu', metric: 'pm.pool', value: 95, threshold: 40, startedAt: 1e18, status: 'open' } as unknown as Problem;
  it('cümle motorun başlığı, ham ölçü adı yok', () => {
    const text = alertWhatPlainText(pm, undefined, null, 'tr', 1e12 + 60_000);
    expect(text.startsWith('checkout bağlantı havuzu doldu.')).toBe(true);
    expect(text).not.toContain('pm.pool');
  });
  it('ölçü satırı "normal" der ve iç öneki göstermez', () => {
    const line = detailMeasureLine(pm, '', 'tr')!;
    expect(line).toContain('normal');
    expect(line).not.toMatch(/eşik|pm\./);
  });
});
