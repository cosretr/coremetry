// inboxRowActions — Problemler listesi satır ⋯ menüsünün SAF eylem listesi (liste
// şablonu K27 (a), 2026-12-18). Bileşen: InboxRowMenu.tsx. Hangi eylemin hangi rolde
// göründüğü burada; çağrılan işleyiciler bugünkü satır içi kontrollerinkiyle aynı.
import type { NoiseReasonChoice } from '@/components/NoiseReasonButton';
import { entityTargetHref } from '@/lib/entityKinds';
import { subjectIsLinkable } from '@/lib/problemSubject';
import type { ServiceHrefOpts } from '@/lib/serviceHref';
import { t, tf, type Lang } from '@/lib/i18n';
import type { InboxItem, ProblemVerdictKind } from '@/lib/types';

/** Satırın TEK ekibi (owner, yoksa SRE); çok ekipli satırda yok — süzülecek tek takım yok. */
export function inboxRowTeam(it: InboxItem): string {
  if (it.teams && it.teams.length >= 2) return '';
  return it.ownerTeam || it.sreTeam || '';
}

export type InboxRowActionKey = 'take' | 'reassign' | 'real' | 'noise' | 'signals' | 'service' | 'team';

export interface InboxRowAction {
  key: InboxRowActionKey;
  label: string;
  disabled?: boolean;
  /** Gezinme eylemi: gerçek bağlantı (orta tık / yeni sekme çalışır). */
  href?: string;
  /** Eylem. `noise` için gerekçe diyaloğu onaylanınca gerekçeyle çağrılır. */
  run?: (noise?: NoiseReasonChoice) => void;
  /** Bu eylemden önce ayraç (yazma grubu → okuma / gezinme grubu). */
  separated?: boolean;
}

export interface InboxRowActionsInput {
  it: InboxItem;
  lang: Lang;
  /** editor / admin — bugünkü satır içi düğmelerin kapısı (Inbox `isAdmin`). */
  canTriage: boolean;
  userEmail: string;
  /** Satırın karar imzası var mı (inboxVerdictSubject); yoksa karar eylemi yok (olay satırı). */
  hasVerdictSubject: boolean;
  verdict?: ProblemVerdictKind | '';
  verdictPending: boolean;
  assignBusy: boolean;
  /** null = satırın sinyal listesi yok (Problem değil). */
  signalsOpen: boolean | null;
  teamFilter: string;
  serviceHref: string | null;
  on: {
    take: (problemId: string) => void;
    reassign: (problemId: string, current: string) => void;
    verdict: (v: 'real' | 'noise', noise?: NoiseReasonChoice) => void;
    toggleSignals: () => void;
    setTeam: (team: string) => void;
  };
}

/** Servis hücresinin bağlantısıyla aynı hedef (EntityLink `subject` dalı); bağlanamayan öznede null. */
export function inboxRowServiceHref(it: InboxItem, opts: ServiceHrefOpts, noLink: boolean): string | null {
  if (noLink || !subjectIsLinkable(it.service, it.subjectKind)) return null;
  return entityTargetHref({ kind: 'service', name: it.service, opts });
}

/** SAF: satırın menü eylemleri, mockup sırasıyla. Görünmeyecek eylem listeye girmez. */
export function inboxRowActions(i: InboxRowActionsInput): InboxRowAction[] {
  const { it, lang, on } = i;
  const out: InboxRowAction[] = [];
  const pid = it.kind === 'problem' ? it.problem?.id : undefined;
  if (pid && i.canTriage) {
    const assignee = it.assignee ?? '';
    // AssigneeCell: "Take it" kendi e-postan zaten atanmışsa yok; e-posta yoksa yok.
    if (i.userEmail !== '' && assignee !== i.userEmail) {
      out.push({ key: 'take', label: t('inbox.row.take', lang), disabled: i.assignBusy, run: () => on.take(pid) });
    }
    out.push({ key: 'reassign', label: t('inbox.row.reassign', lang), disabled: i.assignBusy, run: () => on.reassign(pid, assignee) });
  }
  if (i.canTriage && i.hasVerdictSubject) {
    out.push({ key: 'real', label: t('verdict.real', lang), disabled: i.verdictPending || i.verdict === 'real', run: () => on.verdict('real') });
    out.push({ key: 'noise', label: t('verdict.noise', lang), disabled: i.verdictPending || i.verdict === 'noise', run: c => on.verdict('noise', c) });
  }
  const sep = out.length > 0;
  const read: InboxRowAction[] = [];
  if (i.signalsOpen !== null) {
    read.push({ key: 'signals', label: i.signalsOpen ? t('inbox.row.sigHide', lang) : tf('inbox.row.sigShow', lang, { n: it.eventCount ?? 0 }), run: on.toggleSignals });
  }
  if (i.serviceHref) read.push({ key: 'service', label: t('inbox.row.service', lang), href: i.serviceHref });
  const team = inboxRowTeam(it);
  if (team) {
    const active = i.teamFilter === team;
    read.push({ key: 'team', label: active ? t('inbox.cell.teamOff', lang) : tf('inbox.row.team', lang, { t: team }), run: () => on.setTeam(active ? '' : team) });
  }
  if (sep && read.length) read[0] = { ...read[0], separated: true };
  return [...out, ...read];
}
