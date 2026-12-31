// alertDetailBoxes — v0.10.2127 (Problems sadeleştirme S7; operatör kararı
// 2026-11-13). Alarm problemi detayının dört kısa kutusunun METNİ, SAF ve
// deterministik (emsal lib/inboxRowText.ts, internal/api/chat_summary_card.go):
// model çağrısı yok, uydurma metin yok. Alan yoksa kutu GİZLİ — boş kutu ya da
// "bilinmiyor" dolgusu çizilmez.
//
//   Ne oluyor       alertProblemSummary (kural · metrik değer/eşik) + sunucu
//                   standardının kanıt cümlesi + öncelik gerekçesi
//   Kimi etkiliyor  özne (+ ölçülen etki) · topolojiyle doğrulanmış çağıranlar
//                   · pod · kümeler
//   Olası neden     Problem.rootCause (root_cause_hypotheses özeti, liste ve
//                   tekil okumada aynı toplu birleştirme) — şüpheli boşsa ya da
//                   güven anomali detayıyla AYNI eşiğin (%50) altındaysa null
//                   = KUTU YOK. Deploy kanıtı yalnız kutu görünürken eklenir.
//   Ne yapılabilir  bağlantılar (çağıran kurar; burada metin yok)
import type { Problem, ProblemStandard } from '@/lib/types';
import { isEngineProblem, subjectLabel } from '@/lib/problemSubject';
import { alertProblemSummary } from './detailSummary';
import { problemSummary } from './problemTitle';
import { showRootCauseInSummary } from './anomalyDetail';
import { t, tf, type Lang } from '@/lib/i18n'; // v0.10.2284 — metinler arayüz dilinde (varsayılan 'tr')
import { stdImpactView, prioReasonView, detailPrioReasonMsg, stdHeadlineView, fmtStdClock, fmtStdDuration } from '@/lib/problemStandardView'; // v0.10.2299 — etki EN anahtardan (TR aynı); v0.10.2300 gerekçe
import { count, decimal, multiplier } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { duration } from '@/lib/format/duration';
import { bytes } from '@/lib/format/bytes';

type BoxProblem = Pick<Problem, 'ruleName' | 'metric' | 'value' | 'threshold' | 'service' | 'ruleId'
  | 'priorityReason' | 'pod' | 'clusters' | 'rootCause' | 'recentDeploy'>;

/** "Ne oluyor" — her zaman dolu (alertProblemSummary her girdide cümle verir). */
export function alertWhatText(p: BoxProblem, std?: ProblemStandard | null, lang: Lang = 'tr'): string {
  // v0.10.2475 — consumer lag: ham ölçü satırı ("ml_group_lag value 17936.00,
  // threshold 5.00") yerine standart manşet (normal → şimdi, topic).
  const parts = [std?.lag ? stdHeadlineView(std, lang).text : alertProblemSummary(p, lang)];
  // v0.10.2487 (dilim 3) — kanıt cümlesi liste satırının özetiyle AYNI çiftten (EN'de anahtardan).
  const ev = problemSummary({ std }, lang)?.text.trim();
  if (ev) parts.push(ev);
  const why = prioReasonView(p.priorityReason, detailPrioReasonMsg(p.priorityReason, std), lang).text.trim();
  if (why) parts.push(tf('pd.text.prioWhy', lang, { why }));
  return parts.join(' ');
}

const CALLERS_SHOWN = 3;

/** "Kimi etkiliyor" — özne yoksa null (kutu yok). */
export function alertWhoText(p: BoxProblem, std?: ProblemStandard | null, lang: Lang = 'tr'): string | null {
  const subject = p.service ? subjectLabel(p.service) : '';
  if (!subject) return null;
  const impact = std?.impact?.known && std.impact.primary ? (stdImpactView(std, lang).text ?? '').trim() : '';
  // v0.10.2475 — consumer lag: hangi topic'te kaç mesaj geride ve ne zamandan beri.
  const parts = [std?.lag && impact
    ? tf('pd.text.lagWho', lang, { s: subject, impact, at: fmtStdClock(std.since.startedAt) })
    : impact ? tf('pd.text.affectedImpact', lang, { s: subject, impact }) : tf('pd.text.affected', lang, { s: subject })];
  const callers = std?.impact?.callers ?? [];
  if (callers.length > 0) {
    const more = callers.length - CALLERS_SHOWN;
    parts.push(tf('pd.text.callers', lang, { n: callers.length, c: callers.length, names: callers.slice(0, CALLERS_SHOWN).join(', '), more: more > 0 ? tf('pd.text.callersMore', lang, { c: more }) : '' }));
  }
  if (p.pod && p.pod !== p.service) parts.push(tf('pd.text.pod', lang, { pod: p.pod }));
  const cl = p.clusters ?? [];
  if (cl.length > 0) parts.push(tf('pd.text.cluster', lang, { list: cl.join(', ') }));
  return `${parts.join(' · ')}.`;
}

// ── v0.10.2510 — düz "Ne oluyor" + kapalı "Ayrıntılar" (yalnız detay) ─────
// Operatör (prod, ML Problem'leri): "grafiksiz ve çok karışık". Kutu TEK düz
// cümle + başlangıç / süre; dedektör sözlüğü (ML kural adı, ham metrik adı,
// değer / eşik çifti, kanıt cümlesi, öncelik gerekçesi) kutunun altındaki
// kapalı "Ayrıntılar"a iner (hiçbiri silinmez: alertWhatText aynen orada).
// alertWhatText / alertWhoText DEĞİŞMEDİ (liste satırı ve bildirim bunları
// kullanmaz; testleri aynen geçer) — düz metin ayrı, detaya özel işlevlerde.

/** ML Problem'i (servis ya da grup terfisi) — grafik ve düz cümle adayı. */
export function isMLAnomalyProblem(ruleId: string | null | undefined): boolean {
  const id = ruleId ?? '';
  return id.startsWith('anomaly-auto:svc:') || id.startsWith('anomaly-auto:group:');
}

const RT_KEY = /^h\.ml(Ep)?Rt(Med|Slow)(Flat)?$/;
const MEMLEAK_KEY = /^h\.mlMemLeak(Full|NoLim)?$/; // v0.10.2515

/** SAF: oran yazılabilir mi — normal ≈ 0 ise (ya da oran anlamsız büyük) hayır. */
export function ratioShown(observed: number, normal: number): number | null {
  if (!(normal > 0) || !(observed > 0)) return null;
  const r = observed / normal;
  return r >= 1.05 && r < 100 ? r : null;
}

export interface PlainWhat {
  /** Tek düz cümle. */
  sentence: string;
  /** "Started 10:12, ongoing 10 min." */
  when: string;
  /** Normal ≈ 0 (oran yazılmaz — öncelik gerekçesinde de). */
  nearZero: boolean;
  lag: boolean;
  /** Cümlenin ölçtüğü istek sinyali (yan grafik satırı bunu iki kez çizmez). */
  signal: PlainSignal;
  /** Gecikme cümlesinin istatistiği (grafik aynı istatistiği çizer ya da başlıkta söyler). */
  stat?: 'p50' | 'p90' | 'p99';
  /** Saklı normal değer (ms) — canlı grafiğe düşülünce normal çizgisi. */
  normalMs?: number;
}

export type PlainSignal = 'latency' | 'errors' | 'rate' | 'lag' | 'other'; // v0.10.2515 — other: istek sinyali değil (OOM, exception)

type PlainProblem = Pick<Problem, 'metric' | 'value' | 'threshold' | 'startedAt' | 'resolvedAt' | 'status'>;

/** SAF: başlangıç + süre cümlesi (standart varsa onun saati / süresi). */
export function plainWhen(p: Pick<Problem, 'startedAt' | 'resolvedAt' | 'status'>, std: ProblemStandard | null | undefined, lang: Lang, nowMs: number = Date.now()): string {
  const startedAt = std?.since.startedAt || p.startedAt;
  if (!startedAt) return '';
  const ongoing = std ? std.since.ongoing : p.status !== 'resolved';
  const endNs = ongoing ? nowMs * 1e6 : (p.resolvedAt || nowMs * 1e6);
  const sec = std?.since.durationSec ?? Math.max(0, (endNs - startedAt) / 1e9);
  const vars = { at: fmtStdClock(startedAt, nowMs), d: fmtStdDuration(sec, lang) };
  return tf(ongoing ? 'pd.plain.whenOn' : 'pd.plain.whenEnd', lang, vars);
}

/** SAF (v0.10.2564): manşet argümanı "1,234 ms" → 1234 (dilden bağımsız biçim: binlik virgül). */
export function headMs(x: unknown): number {
  if (typeof x !== 'string') return NaN;
  const mm = /^\s*([0-9][0-9,]*(?:\.[0-9]+)?)\s*ms\s*$/.exec(x);
  return mm ? Number(mm[1].replace(/,/g, '')) : NaN;
}

/** SAF: ML Problem'inin düz cümlesi (consumer lag · yanıt süresi); tanınmazsa null. */
export function alertPlainWhat(p: PlainProblem, std: ProblemStandard | null | undefined, lang: Lang = 'tr', nowMs: number = Date.now()): PlainWhat | null {
  if (!std) return null;
  const when = plainWhen(p, std, lang, nowMs);
  if (std.lag) {
    const l = std.lag;
    const vars = { t: l.topic ?? '', v: count(l.observed, lang), n: count(l.baseline, lang), more: l.more ?? 0 };
    const key = !l.topic ? 'pd.plain.lag' : (l.more ?? 0) > 0 ? 'pd.plain.lagTM' : 'pd.plain.lagT';
    return { sentence: tf(key, lang, vars), when, nearZero: !(l.baseline >= 1), lag: true, signal: 'lag' };
  }
  const k = std.headlineMsg?.k ?? '';
  const a = std.headlineMsg?.a ?? {};
  const str = (x: unknown) => (typeof x === 'string' ? x : '');
  const num = (x: unknown) => (typeof x === 'number' && Number.isFinite(x) ? x : NaN);
  const op = str(a.op) || std.operation || '';
  const subj = op || std.subject || '';
  // v0.10.2515 — pod belleği düzenli artıyor (pod_mem_leak): sayılar sunucunun ham
  // argümanlarından (bayt, saniye, yüzde), biçim lib/format; Go cümlesi MLPodMemLeakSentence.
  const leak = MEMLEAK_KEY.exec(k);
  if (leak) {
    const fromB = num(a.fromB), toB = num(a.toB), rateB = num(a.rateB), win = Number(str(a.win));
    if (![fromB, toB, rateB, win].every(Number.isFinite) || !str(a.wl)) return null;
    const many = num(a.tot) > 1;
    const who = many ? tf('pd.plain.memLeak.many', lang, { n: count(num(a.n), lang), tot: count(num(a.tot), lang) }) : t('pd.plain.memLeak.one', lang);
    const head = tf('pd.plain.memLeak', lang, { wl: str(a.wl), who, win: count(win, lang), from: bytes(fromB, lang), to: bytes(toB, lang), rate: bytes(rateB, lang) });
    let tail: string;
    if (leak[1] === 'NoLim') tail = t('pd.plain.memLeak.noLim', lang);
    else if (leak[1] === 'Full') tail = tf('pd.plain.memLeak.full', lang, { pct: percent(num(a.usedPct), lang, { from: 'pct' }), lim: bytes(num(a.limB), lang) });
    else tail = tf('pd.plain.memLeak.eta', lang, { lim: bytes(num(a.limB), lang), eta: duration(num(a.etaSec) * 1000, lang) });
    return { sentence: `${head} ${tail}`, when, nearZero: false, lag: false, signal: 'other' };
  }
  // ML yanıt süresi (servis / uç nokta). v0.10.2564: sayılar MANŞETİN değer / normal çiftinden
  // (başlıkla aynı değer, aynı ölçü; Problem Value'su tepe değeridir, başlık güncel 5 dk değeri);
  // manşet argümanı okunamazsa Problem'in değer / normal çifti (ms).
  const m = RT_KEY.exec(k);
  if (m) {
    const hv = headMs(a.v), hn = headMs(a.n);
    const fromHead = Number.isFinite(hv) && Number.isFinite(hn);
    const v = fromHead ? hv : p.value, n = fromHead ? hn : p.threshold;
    if (!fromHead && !(p.metric ?? '').endsWith('_ms')) return null;
    if (!Number.isFinite(v) || !Number.isFinite(n)) return null;
    const slow = m[2] === 'Slow';
    const r = ratioShown(v, n);
    const vars = {
      op, m: t(slow ? 'pd.plain.m.slow' : 'pd.plain.m.med', lang), M: t(slow ? 'pd.plain.M.slow' : 'pd.plain.M.med', lang),
      v: duration(v, lang), n: duration(n, lang), x: r ? tf('pd.plain.slower', lang, { x: multiplier(r, lang) }) : '',
    };
    return { sentence: tf(op ? 'pd.plain.rtOp' : 'pd.plain.rt', lang, vars), when, nearZero: !(n > 0), lag: false,
      signal: 'latency', stat: slow ? 'p90' : 'p50', normalMs: n > 0 ? n : undefined };
  }
  // Kural / anomali p99 artışı ve yaygın yavaşlama (sunucu ham ms argümanı).
  if ((k === 'h.p99Up' || k === 'h.slowdown') && subj) {
    const v = num(a.vMs), n = num(a.nMs);
    if (!Number.isFinite(v)) return null;
    const r = Number.isFinite(n) ? ratioShown(v, n) : null;
    const key = Number.isFinite(n) ? 'pd.plain.rtOp' : 'pd.plain.rtOpNoN';
    const vars = { op: subj, m: t('pd.plain.m.p99', lang), v: duration(v, lang), n: duration(n, lang), x: r ? tf('pd.plain.slower', lang, { x: multiplier(r, lang) }) : '' };
    return { sentence: tf(key, lang, vars), when, nearZero: !(n > 0), lag: false, signal: 'latency', stat: 'p99', normalMs: n > 0 ? n : undefined };
  }
  // Hata oranı: ML (biçimli "6.8%" argümanı) ya da kural / anomali (ham yüzde).
  // 2026-12-19 (D5): açık Problem'in tepe + şimdi manşeti (h.ml(Ep)ErrPeak[Zero]).
  const ml = /^h\.ml(Ep)?Err(Peak)?(Flat|Zero)?$/.exec(k);
  if ((ml || k === 'h.errUp' || k === 'h.errRamp') && subj) {
    const pct = (x: unknown) => { const v = parseFloat(str(x).replace(/[%,\s]/g, '')); return Number.isFinite(v) ? v : NaN; };
    const v = ml ? pct(a.v) : num(a.vPct);
    const n = ml ? (ml[3] === 'Zero' ? 0 : pct(a.n)) : num(a.nPct);
    const pk = ml?.[2] ? pct(a.p) : NaN;
    if (!Number.isFinite(v)) return null;
    const near = !(n > 0);
    const vars = { s: subj, v: percent(v, lang, { from: 'pct' }), n: percent(n, lang, { from: 'pct' }), p: percent(pk, lang, { from: 'pct' }) };
    let sentence = Number.isFinite(pk)
      ? tf(near ? 'pd.plain.errPeakZero' : 'pd.plain.errPeak', lang, vars)
      : tf(near ? 'pd.plain.errZero' : 'pd.plain.err', lang, vars);
    const rq = std.impact?.requests;
    if (rq && rq.failedPerMin >= 0 && rq.okPerMin >= 0 && rq.failedPerMin + rq.okPerMin > 0) {
      sentence += tf('pd.plain.errReq', lang, { f: count(rq.failedPerMin, lang), n: count(rq.failedPerMin + rq.okPerMin, lang) });
    }
    return { sentence, when, nearZero: near, lag: false, signal: 'errors' };
  }
  // v0.10.2515 — OOM ve exception türleri (kendi bloğu; diğer türlere dokunmaz).
  const other = plainOomOrException(k, a, std, lang);
  if (other) return { sentence: other, when, nearZero: true, lag: false, signal: 'other' };
  // İstek hızı düşüşü / artışı / sessizlik.
  if ((k === 'h.rateDrop' || k === 'h.rateUp' || k === 'h.rateDropPct' || k === 'h.silent') && subj) {
    if (k === 'h.silent') return { sentence: tf('pd.plain.silent', lang, { s: subj }), when, nearZero: true, lag: false, signal: 'rate' };
    const v = num(a.vNum);
    if (!Number.isFinite(v)) return null;
    if (k === 'h.rateDropPct') {
      const d = num(a.dPct);
      if (!Number.isFinite(d)) return null;
      return { sentence: tf('pd.plain.rateDropPct', lang, { s: subj, d: percent(d, lang, { from: 'pct' }), v: decimal(v, lang) }), when, nearZero: false, lag: false, signal: 'rate' };
    }
    const n = num(a.nNum);
    const key = n > 0 ? 'pd.plain.rate' : 'pd.plain.rateNoN';
    return { sentence: tf(key, lang, { s: subj, v: decimal(v, lang), n: decimal(n, lang) }), when, nearZero: !(n > 0), lag: false, signal: 'rate' };
  }
  return null;
}

// v0.10.2515 — OOM (h.mlOom*; sayılar "Kim etkileniyor" ölçüsünün imp.oom
// anahtarından, yoksa manşetten) ve exception türleri (fırtına, paylaşılan
// bağımlılık, hata grubu). Ölümcül altyapı hatası (h.fatal) değer taşımaz:
// null → eski metin. Oran yok.
const EX_WHAT: Record<string, string> = { 'h.ex.generic': 'pd.plain.exw.generic', 'h.ex.tech': 'pd.plain.exw.tech', 'h.ex.http': 'pd.plain.exw.http', 'h.ex.oracle': 'pd.plain.exw.oracle' };

function plainOomOrException(k: string, a: Record<string, unknown>, std: ProblemStandard, lang: Lang): string | null {
  const str = (x: unknown) => (typeof x === 'string' ? x : typeof x === 'number' && Number.isFinite(x) ? String(x) : '');
  const int = (x: unknown) => { const v = typeof x === 'number' ? x : parseFloat(str(x).replace(/,/g, '')); return Number.isFinite(v) ? v : NaN; };
  const sp = (x: unknown) => str(x).replace(/:\s*$/, '').trim();
  if (k === 'h.mlOom' || k === 'h.mlOomNoLim') {
    const wl = str(a.wl) || std.subject;
    const im = std.impact?.primary?.msg;
    const ia = im?.k === 'imp.oom' ? (im.a ?? {}) : {};
    // v0.10.2515 — sayım penceresi ve sayısı BAŞLIKLA aynı (manşet: m kez / win dk); etki
    // ölçüsünün 30 dk sayısı farklıysa parantezde eklenir (yerini almaz).
    const kills = Number.isFinite(int(a.m)) ? int(a.m) : int(ia.k);
    const win = Number.isFinite(int(a.win)) ? int(a.win) : int(ia.win);
    const n = Number.isFinite(int(ia.n)) ? int(ia.n) : int(a.n);
    const tot = int(ia.t);
    if (!wl || !Number.isFinite(kills) || !Number.isFinite(win)) return null;
    const k30 = int(ia.k), w30 = int(ia.win);
    const extra = Number.isFinite(k30) && Number.isFinite(w30) && (k30 !== kills || w30 !== win)
      ? tf('pd.plain.oomAlso', lang, { k: count(k30, lang), win: count(w30, lang) }) : '';
    const vars = { wl, k: count(kills, lang), win: count(win, lang), n: count(n, lang), t: count(tot, lang), also: extra };
    return tf(Number.isFinite(tot) && Number.isFinite(n) ? 'pd.plain.oomT' : Number.isFinite(n) ? 'pd.plain.oomN' : 'pd.plain.oom', lang, vars);
  }
  if (k === 'h.storm') {
    const n = int(a.cNum);
    return Number.isFinite(n) ? tf('pd.plain.storm', lang, { n: count(n, lang) }) : null;
  }
  if (k === 'h.shared') {
    const n = int(a.cNum), s = sp(a.sp) || std.subject;
    return Number.isFinite(n) && s ? tf('pd.plain.shared', lang, { s, n: count(n, lang) }) : null;
  }
  const ex = /^(h\.ex\.(?:generic|tech|http|oracle))(\.reg)?$/.exec(k);
  if (ex) {
    const s = sp(a.sp) || std.subject, tx = str(a.t);
    const im = std.impact?.primary?.msg;
    const ev = std.evidence?.msg;
    const n = im?.k === 'imp.occur' ? int(im.a?.cNum) : ev?.k === 'ev.group' ? int(ev.a?.cNum) : NaN;
    if (!s || !tx || !Number.isFinite(n)) return null;
    const vars = { s, t: tx, what: t(EX_WHAT[ex[1]], lang), n: count(n, lang), reg: ex[2] ? t('pd.plain.exReg', lang) : '' };
    return tf(n === 1 ? 'pd.plain.exOnce' : 'pd.plain.ex', lang, vars);
  }
  return null;
}

const BREACH = /^(critical|warning) \+ ([0-9]+(?:\.[0-9]+)?)x threshold$/;

/** SAF: Ayrıntılar'daki öncelik gerekçesi — "+ 7419.0x threshold" biçimi lib/format
 *  çarpanıyla (tek ondalık, ×); normal ≈ 0 ya da oran ≥ 100 ise oran HİÇ yazılmaz. */
export function detailPrioText(reason: string | null | undefined, std: ProblemStandard | null | undefined, nearZero: boolean, lang: Lang = 'tr'): string {
  const m = BREACH.exec((reason ?? '').trim());
  if (!m) return prioReasonView(reason, detailPrioReasonMsg(reason, std), lang).text.trim();
  const r = Number(m[2]);
  if (nearZero || !(r > 0) || r >= 100) return m[1];
  return tf('pd.plain.prioBreach', lang, { sev: m[1], x: multiplier(r, lang) });
}

const MNAME_KEYS = new Set(['error_rate', 'error_count', 'request_rate', 'ml_group_lag', 'ml_group_signals']);

/** SAF: ölçü adının okunur hâli (ham anahtar yazılmaz); tanınmayan ad alt çizgisiz. */
export function readableMetric(metric: string, lang: Lang = 'tr'): string {
  const m = metric.trim();
  const lat = /(?:^|_)(p50|p90|p95|p99|avg)_ms$/.exec(m);
  if (lat) return t(`pd.mname.${lat[1]}`, lang);
  if (MNAME_KEYS.has(m)) return t(`pd.mname.${m}`, lang);
  return m.replace(/^pm\./, '').replace(/_/g, ' ');
}

/** SAF: Ayrıntılar'daki ölçü satırı — okunur ölçü adı, değer ve normal / eşik
 *  lib/format ile (ms → süre, hata oranı → yüzde; ML'de 0–1 kesir). Değer yoksa null. */
export function detailMeasureLine(p: Pick<Problem, 'metric' | 'value' | 'threshold' | 'service' | 'ruleId' | 'ruleName'>, ruleNameView: string, lang: Lang = 'tr'): string | null {
  const metric = (p.metric ?? '').trim();
  if (!metric || !Number.isFinite(p.value)) return null;
  const id = p.ruleId ?? '';
  const ml = id.startsWith('anomaly-auto:');
  const fmt = (v: number) => {
    if (/_ms$/.test(metric)) return duration(v, lang);
    if (metric === 'error_rate') return percent(v, lang, { from: ml ? 'ratio' : 'pct' });
    if (metric === 'ml_group_lag' || metric === 'error_count') return count(v, lang);
    return decimal(v, lang);
  };
  const name = (ruleNameView || p.ruleName || '').trim();
  const head = p.service ? (name ? `${name} — ${subjectLabel(p.service)}` : subjectLabel(p.service)) : name;
  const vars = { head, metric: readableMetric(metric, lang), v: fmt(p.value), t: Number.isFinite(p.threshold) ? fmt(p.threshold) : '',
    word: t(isEngineProblem(id) || (id.startsWith('anomaly:') && !id.startsWith('anomaly:ext:')) ? 'pd.plain.word.normal' : 'pd.plain.word.thr', lang) }; // alertProblemSummary ile aynı kelime kuralı
  return tf(Number.isFinite(p.threshold) ? 'pd.plain.measure' : 'pd.plain.measureV', lang, vars);
}

/** "Ayrıntılar" satırları: ölçü cümlesi (ML kural adı arayüz dilinde), kanıt,
 *  öncelik gerekçesi, ölçülen etki — eski kutunun metninin TAMAMI. */
export function alertDetailLines(p: BoxProblem, std: ProblemStandard | null | undefined, ruleNameView: string, plain: PlainWhat | null, lang: Lang = 'tr'): string[] {
  const out: string[] = [];
  const measured = detailMeasureLine(p, ruleNameView, lang);
  if (std?.lag) out.push(stdHeadlineView(std, lang).text);
  if (measured) out.push(measured);
  // v0.10.2515 — ham ölçü cümlesi ("error_rate değeri 12.40, eşik 5.00") yalnız burada.
  if (!plain && !std?.lag && (p.metric ?? '').trim() && !isEngineProblem(p.ruleId)) out.push(alertProblemSummary(p, lang));
  const ev = problemSummary({ std }, lang)?.text.trim();
  if (ev) out.push(ev);
  const why = detailPrioText(p.priorityReason, std, !!plain?.nearZero, lang);
  if (why) out.push(tf('pd.text.prioWhy', lang, { why }));
  if (plain) {
    const impact = std?.impact?.known && std.impact.primary ? (stdImpactView(std, lang).text ?? '').trim() : '';
    if (impact) out.push(impact);
  }
  return out;
}

/** "Ne oluyor" kutusu: düz cümle + başlangıç / süre; düz cümle kurulamazsa
 *  ölçü cümlesi (lag'de manşet) + başlangıç / süre. */
export function alertWhatPlainText(p: BoxProblem & PlainProblem, std: ProblemStandard | null | undefined, plain: PlainWhat | null, lang: Lang = 'tr', nowMs: number = Date.now(), ruleNameView = ''): string {
  // v0.10.2515 — düz cümle yoksa okunur ölçü satırı (ölçü adı + lib/format); ham biçim yalnız Ayrıntılar'da.
  const head = isEngineProblem(p.ruleId) && p.ruleName ? `${p.ruleName}.` : plain ? plain.sentence : (std?.lag ? stdHeadlineView(std, lang).text : (detailMeasureLine(p, ruleNameView, lang) ?? alertProblemSummary(p, lang)));
  const when = plain ? plain.when : plainWhen(p, std, lang, nowMs);
  return when ? `${head} ${when}` : head;
}

/** "Kimi etkiliyor" (düz cümleli Problem): sayılar ilk kutuda — burada özne
 *  (lag'de consumer rolü ve topic), doğrulanmış çağıranlar, pod, kümeler. */
export function alertWhoPlainText(p: BoxProblem, std: ProblemStandard | null | undefined, lang: Lang = 'tr'): string | null {
  const subject = p.service ? subjectLabel(p.service) : '';
  if (!subject) return null;
  const topic = std?.lag?.topic;
  const parts = [std?.lag
    ? (topic ? tf('pd.plain.whoLagT', lang, { s: subject, t: topic }) : tf('pd.plain.whoLag', lang, { s: subject }))
    : tf('pd.text.affected', lang, { s: subject })];
  const callers = std?.impact?.callers ?? [];
  if (callers.length > 0) {
    const more = callers.length - CALLERS_SHOWN;
    parts.push(tf('pd.text.callers', lang, { n: callers.length, c: callers.length, names: callers.slice(0, CALLERS_SHOWN).join(', '), more: more > 0 ? tf('pd.text.callersMore', lang, { c: more }) : '' }));
  }
  if (p.pod && p.pod !== p.service) parts.push(tf('pd.text.pod', lang, { pod: p.pod }));
  const cl = p.clusters ?? [];
  if (cl.length > 0) parts.push(tf('pd.text.cluster', lang, { list: cl.join(', ') }));
  return `${parts.join(' · ')}.`;
}

export interface AlertCause {
  text: string;
  /** "%72 güven" */
  confidence: string;
  /** Şüphelinin ham kimliği ve cümlenin adın önündeki / arkasındaki parçaları (ad bağlantı olabilsin). */
  suspect: string;
  label: string;
  before: string;
  after: string;
}

/** "Olası neden" — hipotez yoksa ya da güven eşiğin altındaysa null (kutu yok). */
export function alertCause(p: BoxProblem, lang: Lang = 'tr'): AlertCause | null {
  const rc = p.rootCause;
  const suspect = rc?.topSuspect?.trim() ?? '';
  if (!rc || !suspect || !showRootCauseInSummary(rc.confidence)) return null;
  const label = subjectLabel(suspect);
  const slot = '\u0000';
  const [before, rest] = tf(p.service && suspect === p.service ? 'pd.text.causeSelf' : 'pd.text.causeOther', lang, { s: slot }).split(slot);
  let after = rest;
  const d = p.recentDeploy;
  if (d?.version) {
    after += tf('pd.text.causeDeploy', lang, { m: Math.max(1, Math.round(d.ageSeconds / 60)), v: d.version });
  }
  return { text: before + label + after, confidence: tf('pd.text.conf', lang, { p: Math.round(rc.confidence * 100) }), suspect, label, before, after };
}
