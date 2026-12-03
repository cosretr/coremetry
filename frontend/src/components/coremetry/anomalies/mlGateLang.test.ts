// v0.10.2528 — ML olay kartı / replay: Problem kapısı satırları ve durum çipi
// UI dilinde. TR = sunucu cümlesi aynen; EN = kodlu alanlardan (reasonMsg,
// statusCode + statusMin); kodlu alan yoksa (eski kayıt) sunucu cümlesi.
// Servis adları sentetik.
import { describe, it, expect } from 'vitest';
import type { MLGroupDecision, MLSvcShadow } from '@/lib/types';
import { groupGateLine, svcGateLine } from './mlGroupDetail';
import { cardStatusText, detailStatus } from './mlGroupRows';

const multiTR = 'açardı: 2 farklı sinyal teyit etti (log, trace), en büyük sapma 5.0 kat';
const dec = (o: Partial<MLGroupDecision>): MLGroupDecision => ({
  group: 'mlg-1', wouldOpen: true, rule: 'anomaly-auto:group:ev1', priority: 'P2', reason: multiTR, detectors: [], at: 10,
  reasonMsg: { k: 'mlGate.multi', a: { n: '2', sigs: 'log, trace', r: '5.0' } }, ...o,
});

describe('grup kapısı satırı', () => {
  it('TR: sunucu cümlesi aynen (anahtar olsa da)', () => {
    expect(groupGateLine(dec({}), 'tr')).toBe(groupGateLine(dec({ reasonMsg: undefined }), 'tr'));
    expect(groupGateLine(dec({}), 'tr').endsWith(` — ${multiTR}`)).toBe(true);
  });
  it('EN: anahtardan', () => {
    expect(groupGateLine(dec({}), 'en')).toMatch(/ · P2 — would open: 2 different signals confirmed \(log, trace\), largest deviation 5\.0×$/);
    expect(groupGateLine(dec({ wouldOpen: false, priority: undefined, reason: 'açmazdı: grup bitti (açık olay kalmadı)', reasonMsg: { k: 'mlGate.finished' } }), 'en'))
      .toMatch(/ — would not open: group ended \(no open event left\)$/);
  });
  it('EN: iç içe anahtar (tek güçlü sinyal + etki kuralı + günlük desen)', () => {
    const d = dec({
      singleWouldOpen: true,
      reason: 'açardı: tek güçlü sinyal (metric) — metric_kafka etki kuralı: son 5 dakikada 3 ihlal, eşik 2000, şimdi 3000 (normalde 1000) · beklenen günlük desen: son 7 günün 4 gününde benzer saatte görüldü',
      reasonMsg: { k: 'mlGate.withPattern', a: {
        baseM: { k: 'mlGate.singleOpen', a: { sigs: 'metric', whyM: { k: 'mlGate.why.impact', a: { det: 'metric_kafka', win: '5', v: '3', thr: '2000', obs: '3000', normalM: { k: 'mlGate.why.normal', a: { base: '1000' } } } } } },
        patM: { k: 'prio.lagPattern', a: { d: '4' } },
      } },
    });
    expect(groupGateLine(d, 'en')).toMatch(/ — would open: single strong signal \(metric\) — metric_kafka impact rule: 3 violations in the last 5 minutes, threshold 2000, now 3000 \(normally 1000\) · expected daily pattern: seen at a similar hour on 4 of the last 7 days$/);
    expect(groupGateLine(d, 'tr').endsWith(` — ${d.reason}`)).toBe(true);
  });
  it('anahtar yok ya da çizilemez → sunucu cümlesi (eski kayıt)', () => {
    expect(groupGateLine(dec({ reasonMsg: undefined }), 'en').endsWith(` — ${multiTR}`)).toBe(true);
    expect(groupGateLine(dec({ reasonMsg: { k: 'mlGate.unknownKey' } }), 'en').endsWith(` — ${multiTR}`)).toBe(true);
    // iç içe gerekçe çizilemezse bütün cümle düşer
    expect(groupGateLine(dec({ reasonMsg: { k: 'mlGate.singleOpen', a: { sigs: 'trace', whyM: { k: 'mlGate.nope' } } } }), 'en').endsWith(` — ${multiTR}`)).toBe(true);
  });
});

const svc = (o: Partial<MLSvcShadow>): MLSvcShadow => ({
  wouldOpen: true, owner: true, rule: 'anomaly-auto:svc:cart', priority: 'P3', value: 76, threshold: 5.4, at: 10,
  reason: 'kapıdan geçti: anomaly-auto:svc:cart, öncelik P3 (bellek düzenli artıyor)',
  reasonMsg: { k: 'mlGate.svc.passed', a: { rule: 'anomaly-auto:svc:cart', prio: 'P3', whyM: { k: 'prio.memLeakFull', a: { usedPct: 76 } } } }, ...o,
});

describe('servis kapısı satırı (pod_mem_leak dahil)', () => {
  it('TR aynen, EN anahtardan', () => {
    expect(svcGateLine(svc({}), 'tr')).toBe(svcGateLine(svc({ reasonMsg: undefined }), 'tr'));
    expect(svcGateLine(svc({}), 'tr').endsWith(' — kapıdan geçti: anomaly-auto:svc:cart, öncelik P3 (bellek düzenli artıyor)')).toBe(true);
    expect(svcGateLine(svc({}), 'en')).toMatch(/ · P3 — passed the gate: anomaly-auto:svc:cart, priority P3 \(76% of the memory limit used and still rising\)$/);
    expect(svcGateLine(svc({ reason: "aynı servisin svc Problem'ine (anomaly-auto:svc:cart) üye, öncelik P3", reasonMsg: { k: 'mlGate.svc.member', a: { rule: 'anomaly-auto:svc:cart', prio: 'P3' } } }), 'en'))
      .toMatch(/ — joins the same service's svc Problem \(anomaly-auto:svc:cart\), priority P3$/);
    expect(svcGateLine(svc({ joinsRule: 'anomaly-auto:group:ev1', reason: "servisin grup Problem'i (anomaly-auto:group:ev1) var — ona üye, öncelik P3", reasonMsg: { k: 'mlGate.svc.joinGroup', a: { rule: 'anomaly-auto:group:ev1', prio: 'P3' } } }), 'en'))
      .toMatch(/ — service's group Problem \(anomaly-auto:group:ev1\) exists — joins it, priority P3$/);
  });
  it('anahtar yok → sunucu cümlesi', () => {
    expect(svcGateLine(svc({ reasonMsg: undefined }), 'en').endsWith(' — kapıdan geçti: anomaly-auto:svc:cart, öncelik P3 (bellek düzenli artıyor)')).toBe(true);
  });
});

describe('kart durum çipi', () => {
  const now = Date.now() * 1e6;
  it('TR: sunucu cümlesi aynen', () => {
    expect(cardStatusText({ status: 'Bitti · 1 sa 30 dk sürdü', statusCode: 'done', statusMin: 90 }, 'tr')).toBe('Bitti · 1 sa 30 dk sürdü');
    expect(detailStatus(null, { open: true, status: 'Sürüyor · 14 dk', statusCode: 'running', statusMin: 14 }, now, 'tr').text).toBe('Sürüyor · 14 dk');
  });
  it('EN: koddan', () => {
    expect(cardStatusText({ status: 'Bitti · 1 sa 30 dk sürdü', statusCode: 'done', statusMin: 90 }, 'en')).toBe('Ended · lasted 1 h 30 min');
    expect(cardStatusText({ status: 'Sürüyor · 14 dk', statusCode: 'running', statusMin: 14 }, 'en')).toBe('Ongoing · 14 min');
    expect(cardStatusText({ status: 'Kronik desen · 3 g', statusCode: 'chronic', statusMin: 4320 }, 'en')).toBe('Chronic pattern · 3 d');
    expect(cardStatusText({ status: "Problem'e taşındı · 20 dk", statusCode: 'promoted', statusMin: 20 }, 'en')).toBe('Moved to Problem · 20 min');
    expect(cardStatusText({ status: 'Veri gelmedi, izlenemedi · 20 dk izlendi', statusCode: 'noData', statusMin: 20 }, 'en')).toBe('No data, could not be tracked · tracked 20 min');
    expect(detailStatus(null, { open: false, status: 'Bitti · 30 dk sürdü', statusCode: 'done', statusMin: 30 }, now, 'en')).toEqual({ running: false, text: 'Ended · lasted 30 min' });
  });
  it('kod / süre yok ya da bilinmiyor → sunucu cümlesi (eski yanıt)', () => {
    expect(cardStatusText({ status: 'Bitti · 30 dk sürdü' }, 'en')).toBe('Bitti · 30 dk sürdü');
    expect(cardStatusText({ status: 'Bitti · 30 dk sürdü', statusCode: 'done' }, 'en')).toBe('Bitti · 30 dk sürdü');
    expect(cardStatusText({ status: 'Bitti · 30 dk sürdü', statusCode: 'other', statusMin: 30 }, 'en')).toBe('Bitti · 30 dk sürdü');
  });
});
