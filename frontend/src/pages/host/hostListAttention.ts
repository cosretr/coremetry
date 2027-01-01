// hostListAttention — /hosts "Dikkat" sütunu ve sayfa başındaki cümle: SAF
// (Host'lar planı §3, operatör onayı 2026-12-25). Neyin dikkat istediğine
// hostAttention karar verir (sayfalarla ortak); burada satıra uygulanır.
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
import { trPoss, trPossGen } from '@/lib/trSuffix';
import { attentionNotes, problemsAt, ROOT_DISK, type ProblemIndex } from './hostAttention';
import { noteTexts, problemText } from './hostAttentionText';
import { shortList } from './hostStackView';
import { batchEnded, isSilent, lastAge, type HostListRow } from './hostRows';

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
  /** Sıra: 4 kendi sorunu (kırmızı), 3 kendi uyarısı, 2 servis problemi (kırmızı), 1 öteki notlar, 0 yok.
   *  Yalnız yeni pod almayan (bilerek kapatılmış) node 1'de kalır. */
  rank: 0 | 1 | 2 | 3 | 4;
}

/** Kaynakların durumu; satır hangi denetimin yapılamadığını buradan bilir. */
export interface AttentionSources {
  /** /api/hosts/attention (IIS havuzu, Windows diski) okundu. */
  attentionRead: boolean;
  /** Açık problemler: okundu | okunamadı | tavana çarptı | geçmiş aralıkta sorulmaz. */
  problems: 'read' | 'failed' | 'cut' | 'past';
}

const TR_SINCE: Record<string, string> = { s: "'dir", dk: "'dır", sa: "'tir", gün: "'dür" };
/** "42 dk'dır" / "42 min". */
export function sinceText(sec: number, lang: Lang): string {
  const s = durationCoarse(sec, lang);
  return lang === 'tr' ? s + (TR_SINCE[s.split(' ').pop() ?? ''] ?? '') : s;
}

export function rowAttention(r: HostListRow, problems: ProblemIndex<HostProblem>, src: AttentionSources, toNs: number, lang: Lang): RowAttention {
  const notes: AttNote[] = [];
  const node = r.node;
  const ended = batchEnded(r);
  const rules = attentionNotes({
    // Dikkat okuması yalnız durmuş havuzu, hatayla durmuş servisi ve dolu diski döndürür.
    pools: r.attention.filter(i => i.kind === 'pool_stopped').map(i => ({ name: i.name, state: 'stopped' })),
    services: r.attention.filter(i => i.kind === 'service_failed').map(i => i.name),
    disks: [
      ...r.attention.flatMap(i => (i.kind === 'disk_full' ? [{ name: i.name, usedPct: i.pct ?? 100 }] : [])),
      ...(node?.diskUsedPct != null ? [{ name: ROOT_DISK, usedPct: node.diskUsedPct }] : []),
    ],
    node,
    silent: isSilent(r) && !ended,
    nowMs: toNs / 1e6,
  });
  const stopped = rules.find(n => n.kind === 'data_stopped');
  if (stopped) notes.push({ cat: 'silent', tone: stopped.tone, text: r.lastSeen > 0 ? tf('hosts.att.silent', lang, { since: sinceText(lastAge(r, toNs), lang) }) : t('hosts.att.silent0', lang) });
  for (const n of noteTexts(rules.filter(n => n !== stopped), lang)) notes.push({ cat: 'own', ...n });
  let ownWarn = rules.some(n => n !== stopped && n.kind !== 'node_cordon');
  if (src.problems !== 'past') {
    const shared = r.podMatches > 1;
    const at = problemsAt(problems, {
      pods: [...new Set([r.host, ...(r.pod ? [r.pod.name] : [])])].map(name => ({ name, services: r.services, shared })), services: r.services,
    });
    const own = problemText(at.own, lang, at.nameOnly.length > 0);
    if (own) { notes.push({ cat: 'own', ...own }); ownWarn = true; }
    const service = problemText(at.inherited, lang);
    if (service) notes.push({ cat: 'service', ...service });
  }

  // Satır kendi uyarısıyla öne geldiyse o uyarı, servisinin probleminden önce yazılır (rank ile aynı sıra).
  // Sonra kırmızı önce; eşitlikte sustu → kendi sorunu → servis (eklenme sırası).
  const late = (n: AttNote) => Number(ownWarn && n.cat === 'service');
  notes.sort((a, b) => late(a) - late(b) || Number(b.tone === 'err') - Number(a.tone === 'err'));

  const unchecked: Unchecked[] = [];
  const miss = (key: string) => unchecked.push({ key, text: t(`hosts.miss.${key}`, lang) });
  if (r.cls === 'unk' && !ended) miss('kind');
  if (!src.attentionRead && !ended && (r.cls === 'server' || r.cls === 'unk')) miss('attention');
  if (src.attentionRead && r.att?.kind && !r.att.diskRead) miss('disk');
  if (src.attentionRead && r.att?.servicesUnread) miss('services');
  if (node && node.ready == null) miss('ready');
  if (node && node.diskUsedPct == null) miss('rootDisk');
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
    checked: ended ? t('hosts.st.batch', lang) : tf('hosts.att.clean', lang, { checks: checks.join(', ') }),
    rank: has('own', 'err') ? 4 : ownWarn ? 3 : has('service', 'err') ? 2 : notes.length ? 1 : 0,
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

/** Okunamayan bölüm → cümlesi. series_cap ayrı: yalnız liste gerçekten kesildiyse yazılır. */
const GAP_SAY: readonly (readonly [HostListGap, string])[] = [
  ['cpu_unread', 'hosts.say.cpuUnread'], ['memory_unread', 'hosts.say.memoryUnread'], ['limit_unread', 'hosts.say.limitUnread'],
  ['system_unread', 'hosts.say.systemUnread'], ['seen_unread', 'hosts.say.seenUnread'], ['partial', 'hosts.say.partial'],
  ['older_unread', 'hosts.say.older'],
];

/** Sayfa başındaki cümle. Yalnız bütün okumalar bitince (ya da düşünce) kurulur. */
export function hostSentence({ rows, att, truncated, gaps, staleSec, unread, past, clamped = false, lang }: {
  rows: readonly HostListRow[];
  att: ReadonlyMap<string, RowAttention>;
  /** Okuma tavanına çarpıldı (series_cap). */
  truncated: boolean;
  gaps: readonly HostListGap[];
  /** Liste eldeki son tam ölçümse yaşı (sn). */
  staleSec?: number;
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
  if (staleSec != null) scope.push(tf('hosts.say.stale', lang, { n: count(Math.max(1, Math.round(staleSec / 60)), lang) }));
  if (unchecked > 0) {
    const list = [...reasons.values()].sort((a, b) => b.n - a.n).map(x => `${x.text} (${count(x.n, lang)})`).join(', ');
    scope.push(tf('hosts.say.unchecked', lang, { n: count(unchecked, lang), reasons: list }));
  }
  if (past) scope.push(t('hosts.say.past', lang));
  else if (rows.some(r => r.cls === 'pod' || (r.cls === 'server' && !r.att?.kind))) scope.push(t('hosts.say.podScope', lang));
  if (clamped) scope.push(t('hosts.say.clamped', lang));
  // Tam liste kolon başlığındaki (?) ipucunda.
  if (unread.length) scope.push(tf('hosts.say.unread', lang, { names: shortList(unread) }));
  if (truncated && gaps.includes('series_cap')) scope.push(t('hosts.say.seriesCap', lang));
  for (const [gap, key] of GAP_SAY) if (gaps.includes(gap)) scope.push(t(key, lang));
  return {
    lead: sum > 0 ? tf('hosts.say.lead', lang, { ...possOf(sum, lang), total: count(rows.length, lang) })
      : checked > 0 ? tf('hosts.say.clean', lang, { n: count(checked, lang) }) : t('hosts.say.none', lang),
    detail: parts.join(', '),
    worst,
    scope,
  };
}
