// ProblemRowTitle — Problemler listesinin "Ne oldu" hücresi (operatör 2027-01-01,
// docs/frontend/mockups/problemler-sade.html): kesilmeden saran tek cümle + altında tek
// soluk satır. Cümleler lib/problemPlain'den; burada yalnız hangisinin yazılacağı seçilir.
import type { ReactNode } from 'react';
import { tf, type Lang } from '@/lib/i18n';
import { OrigLang } from '@/features/anomalies/OrigLang';
import { isInboxExcFamily } from '@/lib/inboxHref';
import type { PlainProblem } from '@/lib/problemPlain';
import type { InboxItem } from '@/lib/types';

/** SAF: süzgeçten anlaşılmayan durum, kısa cümle; anlaşılıyorsa ''. */
export function rowStateNote(it: InboxItem, view: string, lang: Lang): string {
  const s = (it.status ?? '').toLowerCase();
  const out: string[] = [];
  if (s === 'acknowledged') out.push(tf('pp.note.ack', lang));
  if (view === 'all' && (s === 'ignored' || s === 'muted')) out.push(tf('pp.note.ignored', lang));
  if (view === 'all' && s === 'resolved') out.push(tf('pp.note.resolved', lang));
  if (it.std?.contextMsgs?.some(m => m.k.startsWith('ctx.held'))) out.push(tf('pp.note.held', lang));
  return out.join(' ');
}

/** SAF: soluk satır. Exception ailesinde hatanın mesajı, diğerlerinde normal değer + neden. */
export function rowSubText(it: InboxItem, p: PlainProblem, view: string, lang: Lang, excText?: string): string {
  const lead = isInboxExcFamily(it)
    ? [p.normal, excText ?? it.exception?.message ?? '']
    : [p.normal, p.cause];
  return [rowStateNote(it, view, lang), ...lead].filter(Boolean).join(' ');
}

export function ProblemRowTitle({ plain, sub, meta, hover, wrap }: {
  plain: PlainProblem;
  sub: string;
  /** Dar ekranda düşen kolonların (Etki, Ne zamandır) değeri; kolonlar duruyorsa ''. */
  meta?: string;
  /** Sunucunun tam metni (küme, teknik başlık) — ipucu. */
  hover?: string;
  /** Başlığı satırın bağlantısına saran işlev; satır açılmıyorsa verilmez. */
  wrap?: (title: ReactNode) => ReactNode;
}) {
  const text = plain.orig ? <OrigLang>{plain.title}</OrigLang> : plain.title;
  return (
    <div className="min-w-0 whitespace-normal break-words" data-testid="ib-what">
      <div className="font-semibold" title={hover}>{wrap ? wrap(text) : text}</div>
      {sub && <div className="line-clamp-2 text-muted-foreground" title={sub} data-testid="ib-sub">{sub}</div>}
      {meta && <div className="text-muted-foreground" data-testid="ib-meta">{meta}</div>}
    </div>
  );
}

/** Listenin başlığı: "4 açık problem, 1 tanesi acil". Öncelik dökümü ve en eskisi ipucunda. */
export function ProblemListHeading({ text, hint }: { text: string; hint?: string }) {
  return <h2 className="m-0 text-lg font-semibold text-foreground" title={hint} data-testid="inbox-count-sentence">{text}</h2>;
}

/** Saran kısa hücre metni (Etki, Ne zamandır). */
export function WrapText({ children, title, testId }: { children: ReactNode; title?: string; testId?: string }) {
  return <span className="whitespace-normal" title={title} data-testid={testId}>{children}</span>;
}
