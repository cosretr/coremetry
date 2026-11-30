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
import { subjectLabel } from '@/lib/problemSubject';
import { alertProblemSummary } from './detailSummary';
import { problemSummary } from './problemTitle';
import { showRootCauseInSummary } from './anomalyDetail';
import { t, tf, type Lang } from '@/lib/i18n'; // v0.10.2284 — metinler arayüz dilinde (varsayılan 'tr')
import { stdImpactView, prioReasonView, detailPrioReasonMsg, stdHeadlineView, fmtStdClock, fmtStdDuration } from '@/lib/problemStandardView'; // v0.10.2299 — etki EN anahtardan (TR aynı); v0.10.2300 gerekçe
import { count, multiplier } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';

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
}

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

/** SAF: ML Problem'inin düz cümlesi (consumer lag · yanıt süresi); tanınmazsa null. */
export function alertPlainWhat(p: PlainProblem, std: ProblemStandard | null | undefined, lang: Lang = 'tr', nowMs: number = Date.now()): PlainWhat | null {
  if (!std) return null;
  const when = plainWhen(p, std, lang, nowMs);
  if (std.lag) {
    const l = std.lag;
    const vars = { t: l.topic ?? '', v: count(l.observed, lang), n: count(l.baseline, lang), more: l.more ?? 0 };
    const key = !l.topic ? 'pd.plain.lag' : (l.more ?? 0) > 0 ? 'pd.plain.lagTM' : 'pd.plain.lagT';
    return { sentence: tf(key, lang, vars), when, nearZero: !(l.baseline >= 1), lag: true };
  }
  const m = RT_KEY.exec(std.headlineMsg?.k ?? '');
  const v = p.value, n = p.threshold;
  if (!m || !(p.metric ?? '').endsWith('_ms') || !Number.isFinite(v) || !Number.isFinite(n)) return null;
  const slow = m[2] === 'Slow';
  const opArg = std.headlineMsg?.a?.op;
  const op = (typeof opArg === 'string' && opArg) || std.operation || '';
  const r = ratioShown(v, n);
  const vars = {
    op, m: t(slow ? 'pd.plain.m.slow' : 'pd.plain.m.med', lang), M: t(slow ? 'pd.plain.M.slow' : 'pd.plain.M.med', lang),
    v: duration(v, lang), n: duration(n, lang), x: r ? tf('pd.plain.slower', lang, { x: multiplier(r, lang) }) : '',
  };
  return { sentence: tf(op ? 'pd.plain.rtOp' : 'pd.plain.rt', lang, vars), when, nearZero: !(n > 0), lag: false };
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

/** "Ayrıntılar" satırları: ölçü cümlesi (ML kural adı arayüz dilinde), kanıt,
 *  öncelik gerekçesi, ölçülen etki — eski kutunun metninin TAMAMI. */
export function alertDetailLines(p: BoxProblem, std: ProblemStandard | null | undefined, ruleNameView: string, plain: PlainWhat | null, lang: Lang = 'tr'): string[] {
  const out: string[] = [];
  out.push(std?.lag ? stdHeadlineView(std, lang).text : alertProblemSummary({ ...p, ruleName: ruleNameView || p.ruleName }, lang));
  if (std?.lag) out.push(alertProblemSummary({ ...p, ruleName: ruleNameView || p.ruleName }, lang));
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
export function alertWhatPlainText(p: BoxProblem & PlainProblem, std: ProblemStandard | null | undefined, plain: PlainWhat | null, lang: Lang = 'tr', nowMs: number = Date.now()): string {
  const head = plain ? plain.sentence : (std?.lag ? stdHeadlineView(std, lang).text : alertProblemSummary(p, lang));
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
}

/** "Olası neden" — hipotez yoksa ya da güven eşiğin altındaysa null (kutu yok). */
export function alertCause(p: BoxProblem, lang: Lang = 'tr'): AlertCause | null {
  const rc = p.rootCause;
  const suspect = rc?.topSuspect?.trim() ?? '';
  if (!rc || !suspect || !showRootCauseInSummary(rc.confidence)) return null;
  let text = p.service && suspect === p.service
    ? tf('pd.text.causeSelf', lang, { s: subjectLabel(suspect) })
    : tf('pd.text.causeOther', lang, { s: subjectLabel(suspect) });
  const d = p.recentDeploy;
  if (d?.version) {
    text += tf('pd.text.causeDeploy', lang, { m: Math.max(1, Math.round(d.ageSeconds / 60)), v: d.version });
  }
  return { text, confidence: tf('pd.text.conf', lang, { p: Math.round(rc.confidence * 100) }) };
}
