// hostAttentionText — dikkat notlarının kısa sözcükleri: liste hücresi, "Durum"
// kolonu ve node sayfası aynı şeye aynı adı verir. SAF; kural hostAttention'da.
import { t, tf, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { problemHref, subjectProblemsHref } from '../messaging/queueProblems';
import { ROOT_DISK, type AttentionNote } from './hostAttention';

const PRESSURE: Record<string, string> = {
  MemoryPressure: 'hosts.node.memPressure', DiskPressure: 'hosts.node.diskPressure', PIDPressure: 'hosts.node.pidPressure',
};
/** "disk baskısı"; tanınmayan koşul olduğu gibi. */
export const pressureWord = (c: string, lang: Lang): string => (PRESSURE[c] ? t(PRESSURE[c], lang) : c);

export interface NoteText { tone: 'err' | 'warn'; text: string }

/** Notların metni, verilen sırayla. Durmuş havuzlar tek notta toplanır; data_stopped'ın yaşını çağıran yazar. */
export function noteTexts(notes: readonly AttentionNote[], lang: Lang): NoteText[] {
  const pools = notes.filter(n => n.kind === 'pool_stopped');
  return notes.flatMap(n => {
    const text = (() => {
      switch (n.kind) {
        case 'node_not_ready': return t(n.tone === 'err' ? 'hosts.node.notReady' : 'hosts.node.unknown', lang);
        case 'pool_stopped': return n !== pools[0] ? '' : pools.length === 1 ? tf('hoststack.att.pool', lang, { pool: n.name ?? '' }) : tf('hoststack.att.pools', lang, { count: pools.length });
        case 'data_stopped': return t('hosts.att.silent0', lang);
        case 'disk_full': {
          const pct = percent(n.pct ?? null, lang, { from: 'pct', digits: 0 });
          return n.name === ROOT_DISK ? tf('hosts.att.rootDisk', lang, { pct }) : tf('hoststack.att.disk', lang, { disk: n.name ?? '', pct });
        }
        case 'node_pressure': return pressureWord(n.name ?? '', lang);
        case 'node_cordon': return t('hosts.node.cordon', lang);
      }
    })();
    return text ? [{ tone: n.tone, text }] : [];
  });
}

export interface ProblemText extends NoteText { href: string; title: string }
const PROBLEM_NAMES = 5;
const crit = (p: { severity: string }) => p.severity === 'critical';

/** Açık problemlerin tek notu: adı ya da sayısı, bağlantısı, ipucunda kuralları. Boş liste → null.
 *  nameOnly: eşleşme yalnız pod adıyla; ipucu bunu söyler. */
export function problemText(items: readonly { id: string; service: string; rule: string; severity: string }[], lang: Lang, nameOnly = false): ProblemText | null {
  if (!items.length) return null;
  const sorted = [...items].sort((a, b) => Number(crit(b)) - Number(crit(a)));
  const [first] = sorted;
  const names = sorted.slice(0, PROBLEM_NAMES).map(p => `${p.service}: ${p.rule}`).join('\n');
  const oneService = !!first.service && sorted.every(p => p.service === first.service);
  return {
    tone: crit(first) ? 'err' : 'warn',
    text: sorted.length === 1 ? tf('hosts.att.problem', lang, { rule: first.rule }) : tf('hosts.att.problems', lang, { n: count(sorted.length, lang) }),
    href: sorted.length > 1 && oneService ? subjectProblemsHref(first.service) : problemHref(first.id),
    title: [names, sorted.length > PROBLEM_NAMES ? `+${sorted.length - PROBLEM_NAMES}` : '', nameOnly ? t('hosts.att.nameOnly', lang) : ''].filter(Boolean).join('\n'),
  };
}
