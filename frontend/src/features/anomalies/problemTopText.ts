// problemTopText — Problem detayının üst kartındaki cümleler, SAF (operatör 2027-01-01,
// docs/frontend/mockups/problemler-sade.html). Bilinmeyen şey yazılmaz: etkisi
// ölçülmemişse satır yok, nedeni bilinmiyorsa "Nedeni henüz belli değil".
// "Ne yapmalı" yalnız eldeki kanıttan (yeni sürüm, kök aday) kurulur.
import type { Problem, ProblemStandard } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { count, decimal } from '@/lib/format/number';
import { trClockLoc } from '@/lib/trSuffix';
import { isEngineProblem, parseRolloutSubject } from '@/lib/problemSubject';
import { fmtStdClock } from '@/lib/problemStandardView';
import { engineRoot, plainDeploy, plainDuration, splitEngineTitle, type PlainInput, type PlainProblem } from '@/lib/problemPlain';
import { alertCause } from './alertDetailBoxes';
import { isProblemLive } from './alertMetricSeries';
import { monitorCheck } from './monitorProblem';
import type { ChartFacts } from './mainChartPlan';
import type { HostServiceProblem } from './hostServiceProblem';

type P = Pick<Problem, 'ruleId' | 'ruleName' | 'service' | 'metric' | 'value' | 'threshold' | 'status' | 'startedAt' | 'resolvedAt' | 'description'> & Partial<Pick<Problem, 'recentDeploy' | 'rootCause' | 'rootCauseUnread'>>;
type Std = ProblemStandard | null | undefined;

/** SAF: Problem → düz cümlenin girdisi (liste satırıyla aynı cümle). */
export function problemPlainInput(p: Problem, std: Std): PlainInput {
  return {
    service: p.service, ruleId: p.ruleId, ruleName: p.ruleName, description: p.description, metric: p.metric,
    value: p.value, threshold: p.threshold, startedAt: p.startedAt, resolved: !isProblemLive(p), recentDeploy: p.recentDeploy, causeUnread: p.rootCauseUnread, std,
  };
}

const SINCE: [RegExp, string][] = [[/saniye$/, 'dir'], [/dakika$/, 'dır'], [/saat$/, 'tir'], [/gün$/, 'dür']];

/** SAF: "12:06'da başladı, 27 dakikadır sürüyor." / "…, 12 dakika sürdü." */
export function topWhen(p: P, std: Std, lang: Lang, nowNs = Date.now() * 1e6): string {
  const from = std?.since.startedAt || p.startedAt;
  if (!from) return '';
  const live = isProblemLive(p);
  const d = plainDuration(((live ? nowNs : Math.max(p.resolvedAt || from, from)) - from) / 1e9, lang);
  const at = fmtStdClock(from, nowNs / 1e6);
  const since = lang === 'tr' ? d + (SINCE.find(([re]) => re.test(d))?.[1] ?? '') : d;
  return tf(live ? 'pp.d.when' : 'pp.d.whenEnd', lang, { at: lang === 'tr' ? trClockLoc(at) : at, d: live ? since : d });
}

const shown = (n: number, lang: Lang) => (n < 1 ? '<1' : count(Math.round(n), lang));

/** Cümledeki hız: 41, 2,2, 0,4. */
const rate = (n: number, lang: Lang) => (n >= 10 ? count(Math.round(n), lang) : decimal(Math.round(n * 10) / 10 || n, lang));

/** SAF: "Etkisi" cümleleri; hiçbiri ölçülmemişse ''. */
export function topEffect(p: P, std: Std, facts: ChartFacts | null, hs: Pick<HostServiceProblem, 'who'> | null, lang: Lang): string {
  const live = isProblemLive(p);
  const say = (k: string, vars: Record<string, string | number>) => tf(`pp.d.${k}${live ? '' : '.p'}`, lang, vars);
  if (hs) return hs.who ?? '';
  const out: string[] = [];
  const s = std?.impactSummary;
  const failed = s?.kind === 'errors' ? s.perMin : std?.impact?.failedPerMin;
  if (failed && failed > 0) out.push(say('failed', { n: shown(failed, lang) }));
  else if (facts?.failedPerSec) out.push(tf(/^(db|ext):/.test(p.service ?? '') ? 'pp.d.failedPeakCalls' : 'pp.d.failedPeak', lang, { n: rate(facts.failedPerSec, lang) }));
  else if (s?.kind === 'latency' && s.perMin && s.perMin > 0) out.push(say('slowReq', { n: shown(s.perMin, lang) }));
  else if (s?.kind === 'oom' && s.pods && s.killed) out.push(tf('pp.d.pods', lang, { n: s.killed, all: s.pods }));
  else if (s?.kind === 'lag' && s.backlog) out.push(say('backlog', { n: shown(s.backlog, lang) }));
  const a = std?.headlineMsg?.a?.cNum, k = std?.headlineMsg?.k;
  const services = isEngineProblem(p.ruleId) ? splitEngineTitle(p.ruleName ?? '').affected
    : (k === 'h.storm' || k === 'h.shared') && typeof a === 'number' ? a : std?.impact?.callers?.length ?? 0;
  if (services > 0) out.push(say('services', { n: services }));
  if (!out.length && (k === 'h.iisPool' || k === 'h.iisPoolCrashes' || (p.ruleId ?? '').startsWith('host-disk'))) out.push(say('hosts', { n: 1 }));
  if (!out.length && k === 'h.iisPools' && typeof a === 'number') out.push(say('hosts', { n: a }));
  if (facts?.jump) out.push(tf('pp.d.jump', lang, { x: facts.jump < 10 ? decimal(Math.round(facts.jump * 2) / 2, lang) : count(Math.round(facts.jump), lang) }));
  return out.slice(0, 3).join(' ');
}

export interface TopCause {
  before: string;
  /** Kendi sayfası olabilecek ad; yoksa cümle bütünüyle `before`. */
  label: string;
  after: string;
  /** Kök aday kimliği (causeTarget); kurulumda null. */
  suspect: string | null;
  /** Kurulum: listesine bağlantı + ham kimlik (yalnız ipucunda). */
  rollout?: { href: string; id: string };
  /** Kök adayın güveni ("%62 güven") — Teknik ayrıntı'da yazılır. */
  confidence?: string;
}
const flat = (before: string, confidence?: string): TopCause => ({ before, label: '', after: '', suspect: null, confidence });

function around(key: string, label: string, lang: Lang, rest: Omit<TopCause, 'before' | 'label' | 'after'>): TopCause {
  const slot = '\u0000';
  const [before, after = ''] = tf(key, lang, { s: slot }).split(slot);
  return { before, label, after, ...rest };
}

/** SAF: "Olası neden". Sıra: yeni sürüm → motorun kök adayı → kök neden hipotezi → saklı neden → bilinmiyor. */
export function topCause(p: P, plain: Pick<PlainProblem, 'cause'>, lang: Lang): TopCause {
  const rc = alertCause(p, lang);
  const deploy = plainDeploy(p.recentDeploy, p.startedAt, lang);
  if (deploy) return flat(deploy, rc?.confidence);
  const root = isEngineProblem(p.ruleId) ? engineRoot(p.description) : null;
  if (root && root.name !== p.service && plain.cause) return flat(plain.cause);
  if (rc) {
    const ro = parseRolloutSubject(rc.suspect);
    if (ro) {
      const q = new URLSearchParams({ cluster: ro.clusterId, namespace: ro.namespace, workload: ro.workload });
      return around('pp.d.causeRollout', ro.workload, lang, { suspect: null, confidence: rc.confidence, rollout: { href: `/rollouts?${q.toString()}`, id: rc.suspect } });
    }
    return around(rc.suspect === p.service ? 'pp.d.causeSelf' : 'pp.d.causeOther', rc.label, lang, { suspect: rc.suspect, confidence: rc.confidence });
  }
  const check = monitorCheck(p, lang);
  if (check?.reason) return flat(tf('pp.d.causeCheck', lang, { r: check.target ? `${check.reason} (${check.target})` : check.reason }));
  const known = plain.cause && plain.cause !== t('pp.causeUnknown', lang) ? plain.cause : '';
  return flat(known || t(p.rootCauseUnread ? 'pp.d.causeUnread' : isProblemLive(p) ? 'pp.d.causeNone' : 'pp.d.causeNone.p', lang));
}

/** SAF: "Ne yapmalı"; kanıt yoksa ''. */
export function topTodo(p: P, lang: Lang): string {
  const d = p.recentDeploy;
  if (d?.timeUnixNs && p.startedAt && d.timeUnixNs <= p.startedAt) return d.version ? tf('pp.d.todoDeployV', lang, { v: d.version }) : t('pp.d.todoDeploy', lang);
  const root = isEngineProblem(p.ruleId) ? engineRoot(p.description) : null;
  if (root && root.name !== p.service) return tf('pp.d.todoRoot', lang, { s: root.name });
  const rc = alertCause(p, lang);
  if (!rc || rc.suspect === p.service) return '';
  return parseRolloutSubject(rc.suspect) ? t('pp.d.todoRollout', lang) : tf('pp.d.todoRoot', lang, { s: rc.label });
}

