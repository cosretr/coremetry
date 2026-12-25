// hostAttention — /hosts "Dikkat" sütunu ve sayfa başındaki cümle: SAF
// (Host'lar planı §3, operatör onayı 2026-12-25).
//
// Üç ayrı küme: host'un KENDİ sorunu, veri göndermeyen host, servisinde açık
// problem olan host. Bir servis problemi onlarca pod'u işaretler; ayrı sayılmazsa
// "87 host dikkat istiyor" tek bir hata oranı olabilir. Host tek kümede sayılır
// (bu sırayla), cümledeki sayılar bu yüzden toplanır.
//
// Boş hücre = denetlendi, sorun yok. "—" = denetlenemedi, nedeni ipucunda.
import type { HostListGap, HostProblem } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { durationCoarse } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { trPoss, trPossGen } from '@/lib/trSuffix';
import { problemHref, subjectProblemsHref } from '../messaging/queueProblems';
import { attentionText, attentionTone, DISK_WARN_PCT, shortList } from './hostStackView';
import { isSilent, lastAge, nodeIssues, type HostListRow } from './hostRows';

export type NoteCat = 'own' | 'silent' | 'service';
export interface AttNote { cat: NoteCat; tone: 'err' | 'warn'; text: string; href?: string; title?: string }
/** Yapılamayan denetim. key cümlede gruplar; past = seçili aralık geçmişte, arıza değil. */
export interface Unchecked { key: string; text: string }
export interface RowAttention {
  notes: AttNote[];
  unchecked: Unchecked[];
  /** Boş hücrenin ipucu: neye bakıldığı. */
  checked: string;
  cat?: NoteCat;
  /** Sıra: 3 kendi sorunu (kırmızı), 2 servis problemi (kırmızı), 1 öteki notlar, 0 yok. */
  rank: 0 | 1 | 2 | 3;
}

export interface ProblemIndex { byPod: Map<string, HostProblem[]>; byService: Map<string, HostProblem[]> }

export function indexProblems(items: readonly HostProblem[]): ProblemIndex {
  const ix: ProblemIndex = { byPod: new Map(), byService: new Map() };
  for (const p of items) {
    const [m, k] = p.pod ? [ix.byPod, p.pod] : [ix.byService, p.service];
    m.set(k, [...(m.get(k) ?? []), p]);
  }
  return ix;
}

/** Kaynakların durumu; satır hangi denetimin yapılamadığını buradan bilir. */
export interface AttentionSources {
  /** /api/hosts/attention (IIS havuzu, Windows diski) okundu. */
  attentionRead: boolean;
  /** Açık problemler: okundu | okunamadı | tavana çarptı | geçmiş aralıkta sorulmaz. */
  problems: 'read' | 'failed' | 'cut' | 'past';
}

const crit = (p: HostProblem) => p.severity === 'critical';
const PROBLEM_NAMES = 5;

function problemNote(cat: NoteCat, items: readonly HostProblem[], lang: Lang): AttNote {
  const sorted = [...items].sort((a, b) => Number(crit(b)) - Number(crit(a)));
  const tone = crit(sorted[0]) ? 'err' : 'warn';
  const names = sorted.slice(0, PROBLEM_NAMES).map(p => `${p.service}: ${p.rule}`).join('\n');
  const title = sorted.length > PROBLEM_NAMES ? `${names}\n+${sorted.length - PROBLEM_NAMES}` : names;
  if (sorted.length === 1) return { cat, tone, text: tf('hosts.att.problem', lang, { rule: sorted[0].rule }), href: problemHref(sorted[0].id), title };
  const oneService = sorted.every(p => p.service === sorted[0].service);
  return {
    cat, tone, title,
    text: tf('hosts.att.problems', lang, { n: count(sorted.length, lang) }),
    href: oneService && sorted[0].service ? subjectProblemsHref(sorted[0].service) : problemHref(sorted[0].id),
  };
}

const TR_SINCE: Record<string, string> = { s: "'dir", dk: "'dır", sa: "'tir", gün: "'dür" };
/** "42 dk'dır" / "42 min". */
export function sinceText(sec: number, lang: Lang): string {
  const s = durationCoarse(sec, lang);
  return lang === 'tr' ? s + (TR_SINCE[s.split(' ').pop() ?? ''] ?? '') : s;
}

export function rowAttention(r: HostListRow, problems: ProblemIndex, src: AttentionSources, toNs: number, lang: Lang): RowAttention {
  const notes: AttNote[] = [];
  const own = attentionText(r.attention, lang);
  if (own) notes.push({ cat: 'own', tone: attentionTone(r.attention) ?? 'warn', text: own });
  if (r.node) {
    for (const i of nodeIssues(r.node, lang)) notes.push({ cat: 'own', ...i });
    if (r.node.diskUsedPct != null && r.node.diskUsedPct >= DISK_WARN_PCT) {
      notes.push({ cat: 'own', tone: 'warn', text: tf('hosts.att.rootDisk', lang, { pct: percent(r.node.diskUsedPct, lang, { from: 'pct', digits: 0 }) }) });
    }
  }
  const podNames = new Set([r.host, ...(r.pod ? [r.pod.name] : [])]);
  const podProblems = src.problems === 'past' ? [] : [...podNames].flatMap(n => problems.byPod.get(n) ?? []);
  if (podProblems.length) notes.push(problemNote('own', podProblems, lang));
  if (isSilent(r)) notes.push({ cat: 'silent', tone: 'warn', text: r.lastSeen > 0 ? tf('hosts.att.silent', lang, { since: sinceText(lastAge(r, toNs), lang) }) : t('hosts.att.silent0', lang) });
  const svcProblems = src.problems === 'past' ? [] : r.services.flatMap(s => problems.byService.get(s) ?? []);
  if (svcProblems.length) notes.push(problemNote('service', svcProblems, lang));

  // Kırmızı önce; eşitlikte kendi sorunu → sustu → servis (eklenme sırası).
  notes.sort((a, b) => Number(b.tone === 'err') - Number(a.tone === 'err'));

  const unchecked: Unchecked[] = [];
  const miss = (key: string) => unchecked.push({ key, text: t(`hosts.miss.${key}`, lang) });
  if (r.cls === 'unk') miss('kind');
  if (!src.attentionRead && (r.cls === 'server' || r.cls === 'unk')) miss('attention');
  if (src.attentionRead && r.att?.kind && !r.att.diskRead) miss('disk');
  if (r.node && r.node.ready == null) miss('ready');
  if (r.node && r.node.diskUsedPct == null) miss('rootDisk');
  if ((r.services.length > 0 || r.cls === 'pod') && src.problems !== 'read') miss(`problems.${src.problems}`);

  const has = (cat: NoteCat, tone?: 'err') => notes.some(n => n.cat === cat && (!tone || n.tone === tone));
  const cat: NoteCat | undefined = has('own') ? 'own' : has('silent') ? 'silent' : has('service') ? 'service' : undefined;
  const checks = [
    ...(r.nodeOnly ? [] : ['flow']),
    ...(r.services.length > 0 || r.cls === 'pod' ? ['problems'] : []),
    ...(r.att?.kind === 'iis' ? ['pools'] : []), ...(r.att?.kind ? ['disk'] : []), ...(r.node ? ['node', 'rootDisk'] : []),
  ].map(k => t(`hosts.check.${k}`, lang));
  return {
    notes, unchecked, cat,
    checked: tf('hosts.att.clean', lang, { checks: checks.join(', ') }),
    rank: has('own', 'err') ? 3 : has('service', 'err') ? 2 : notes.length ? 1 : 0,
  };
}

export interface HostSentence {
  lead: string;
  detail: string;
  /** En acil iki host; sayfa adı bağlantı yapar. */
  worst: { row: HostListRow; text: string; tone: 'err' | 'warn' }[];
  /** Soluk kapsam notları, sırayla. */
  scope: string[];
}

const possOf = (n: number, lang: Lang) => ({ n: count(n, lang), p: lang === 'tr' ? trPoss(n) : '', g: lang === 'tr' ? trPossGen(n) : '' });

/** Sayfa başındaki cümle. Yalnız bütün okumalar bitince (ya da düşünce) kurulur. */
export function hostSentence({ rows, att, total, truncated, gaps, unread, past, clamped = false, lang }: {
  rows: readonly HostListRow[];
  att: ReadonlyMap<string, RowAttention>;
  total: number;
  truncated: boolean;
  gaps: readonly HostListGap[];
  /** Okunamayan kaynakların adları (cluster, tür okuması…). */
  unread: readonly string[];
  past: boolean;
  /** Seçili aralık sunucunun 6 saatlik sınırından uzun. */
  clamped?: boolean;
  lang: Lang;
}): HostSentence {
  const n: Record<NoteCat, number> = { own: 0, silent: 0, service: 0 };
  const reasons = new Map<string, { text: string; n: number }>();
  let unchecked = 0;
  for (const r of rows) {
    const a = att.get(r.key);
    if (!a) continue;
    if (a.cat) { n[a.cat]++; continue; }
    // Geçmiş aralık arıza değil; kendi cümlesi var.
    const why = a.unchecked.filter(u => u.key !== 'problems.past');
    if (!why.length) continue;
    unchecked++;
    const e = reasons.get(why[0].key) ?? { text: why[0].text, n: 0 };
    reasons.set(why[0].key, { ...e, n: e.n + 1 });
  }
  const sum = n.own + n.silent + n.service;
  const parts = (['own', 'silent', 'service'] as const).filter(c => n[c] > 0).map(c => tf(`hosts.say.${c}`, lang, possOf(n[c], lang)));
  const checked = rows.length - unchecked;
  const worst = rows
    .map(row => ({ row, a: att.get(row.key) }))
    .filter((x): x is { row: HostListRow; a: RowAttention } => !!x.a && x.a.rank > 0)
    .sort((x, y) => y.a.rank - x.a.rank)
    .slice(0, 2)
    .map(({ row, a }) => ({ row, text: a.notes[0].text, tone: a.notes[0].tone }));
  const scope: string[] = [];
  if (unchecked > 0) {
    const list = [...reasons.values()].sort((a, b) => b.n - a.n).map(x => `${x.text} (${count(x.n, lang)})`).join(', ');
    scope.push(tf('hosts.say.unchecked', lang, { n: count(unchecked, lang), reasons: list }));
  }
  if (past) scope.push(t('hosts.say.past', lang));
  else if (rows.some(r => r.cls === 'pod' || (r.cls === 'server' && !r.att?.kind))) scope.push(t('hosts.say.podScope', lang));
  if (clamped) scope.push(t('hosts.say.clamped', lang));
  // Tam liste kolon başlığındaki (?) ipucunda.
  if (unread.length) scope.push(tf('hosts.say.unread', lang, { names: shortList(unread) }));
  if (total > rows.filter(r => !r.nodeOnly).length) {
    scope.push(tf('hosts.say.cut', lang, { total: count(total, lang), shown: count(rows.filter(r => !r.nodeOnly).length, lang) }));
  }
  if (truncated && gaps.includes('series_cap')) scope.push(t('hosts.say.seriesCap', lang));
  if (gaps.includes('older_unread')) scope.push(t('hosts.say.older', lang));
  if (gaps.includes('keep_unread')) scope.push(t('hosts.say.keep', lang));
  return {
    lead: sum > 0 ? tf('hosts.say.lead', lang, { ...possOf(sum, lang), total: count(rows.length, lang) })
      : checked > 0 ? tf('hosts.say.clean', lang, { n: count(checked, lang) }) : t('hosts.say.none', lang),
    detail: parts.join(', '),
    worst,
    scope,
  };
}
