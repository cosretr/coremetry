// Problem detayının sade düzeni (operatör 2027-01-01, docs/frontend/mockups/
// problemler-sade.html): üst kart (öncelik + cümle, ne zaman, Etkisi / Olası neden /
// Ne yapmalı, eylemler), başlıklı beyaz kart ve kapalı başlıklar. Yalnız çizer;
// cümleler features/anomalies/problemTopText'ten.
import { useId, useState, type ReactNode } from 'react';
import { ChevronRight } from 'lucide-react';
import { Link } from 'react-router';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/shadcn/collapsible';
import { Button } from '@/components/shadcn/button';
import { OrigLang } from '@/features/anomalies/OrigLang';
import { t, useLang } from '@/lib/i18n';

const CARD = 'mb-4 min-w-0 rounded-lg border border-border bg-card p-4 md:px-6 md:py-5';

/** Beyaz kart; içi boşsa hiç görünmez. Grafik panelinin kendi çerçevesi düşer (kart içinde kart yok). */
export function ProblemCard({ children }: { children: ReactNode }) {
  return <section className={`${CARD} empty:hidden [&_[class~=card]]:border-0! [&_[class~=card]]:p-0! [&_[class~=card]]:shadow-none!`}>{children}</section>;
}

/** Kartın içindeki başlıklı bölüm (çerçevesiz). */
export function CardSection({ title, sub, actions, children }: { title: string; sub?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <>
      <div className="mb-2 flex flex-wrap items-baseline gap-2">
        <h2 className="m-0 text-base font-semibold">{title}</h2>
        {sub && <span className="text-sm text-muted-foreground">{sub}</span>}
        {actions}
      </div>
      {children}
    </>
  );
}

/** Çerçevesiz bölümün alt satırı + gövdesi (kapalı başlığın içinde). */
export function BareSection({ sub, actions, children }: { sub?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return <div>{(sub || actions) && <div className="flex items-center gap-2">{sub}{actions}</div>}{children}</div>;
}

/** Kart düğmesi görünümünde gerçek bağlantı (yeni sekme çalışır). */
export function CardLink({ to, children, title }: { to: string; children: ReactNode; title?: string }) {
  return <Button asChild variant="secondary" size="sm"><Link to={to} title={title}>{children}</Link></Button>;
}

/** Teknik ayrıntı'nın ad / değer listesi; değeri boş satır çizilmez. */
export function FactList({ rows }: { rows: { k: string; v: ReactNode }[] }) {
  return (
    <dl className="m-0 mb-3 grid gap-x-5 gap-y-1 text-sm md:grid-cols-[140px_1fr]">
      {rows.filter(r => r.v).map(r => <div key={r.k} className="contents"><dt className="text-muted-foreground">{r.k}</dt><dd className="m-0 min-w-0 break-words">{r.v}</dd></div>)}
    </dl>
  );
}

/** Grafiğin altındaki düğmeler. */
export function CardLinks({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap items-center gap-2 not-first:mt-3">{children}</div>;
}

export function ProblemTopCard({ priority, title, orig, solved, when, normal, rows, actions }: {
  priority?: ReactNode;
  title: string;
  /** Cümle sunucu metni (EN arayüzde TR kalabilir). */
  orig?: boolean;
  /** Çözülmüş Problem: yeşil "Çözüldü.". */
  solved?: boolean;
  when: string;
  /** Grafiğin söylemediği normal değer / sınır cümlesi; yoksa ''. */
  normal?: string;
  /** Etkisi · Olası neden · Ne yapmalı; değeri boş satır çizilmez. */
  rows: { key: string; label: string; value: ReactNode }[];
  actions: ReactNode;
}) {
  const lang = useLang();
  return (
    <section className={CARD} data-testid="pd-top">
      <h1 className="m-0 text-xl font-semibold break-words" data-testid="pd-title">
        {priority && <span className="mr-2">{priority}</span>}
        {orig ? <OrigLang>{title}</OrigLang> : title}
      </h1>
      <div className="mt-1 text-sm text-muted-foreground" data-testid="pd-when">
        {solved && <span className="font-semibold text-(--ok)">{t('pp.d.solved', lang)} </span>}
        {[when, normal].filter(Boolean).join(' ')}
      </div>
      <dl className="m-0 mt-4 grid gap-x-5 gap-y-1 md:grid-cols-[140px_1fr] md:gap-y-3">
        {rows.filter(r => r.value).map(r => (
          <div key={r.key} className="contents" data-row={r.key}>
            <dt className="text-sm font-semibold text-muted-foreground">{r.label}</dt>
            <dd className="m-0 mb-2 min-w-0 break-words md:mb-0">{r.value}</dd>
          </div>
        ))}
      </dl>
      <div className="mt-4 -mb-3">{actions}</div>
    </section>
  );
}

/** Grafiğin üst satırı: solda lejant, sağda özet. */
export function ChartLegendLine({ items, summary }: { items: { name: string; color: string }[]; summary?: ReactNode }) {
  return (
    <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted-foreground">
      {items.map(i => (
        <span key={i.name} className="inline-flex items-center gap-2">
          <i aria-hidden="true" className="inline-block h-1 w-4 rounded-sm" style={{ background: i.color }} />{i.name}
        </span>
      ))}
      {summary && <span className="md:ml-auto" data-testid="pd-chart-summary">{summary}</span>}
    </div>
  );
}

/** Okunamadı satırı: boş grafik değil, ne olduğu ve "Tekrar dene". */
export function ReadFailed({ text, onRetry }: { text: string; onRetry: () => void }) {
  const lang = useLang();
  return (
    <div role="alert" className="flex flex-wrap items-center gap-2 text-sm">
      <span>{text}</span>
      <Button variant="secondary" size="sm" onClick={onRetry}>{t('pp.d.retry', lang)}</Button>
    </div>
  );
}

export interface ProblemFoldItem { key: string; title: string; render: () => ReactNode }

/** Kapalı başlıklar, tek kartta. Gövde yalnız açıkken bağlanır: okumaları açılınca başlar. */
export function ProblemFolds({ items }: { items: ProblemFoldItem[] }) {
  return <section className="mb-4 rounded-lg border border-border bg-card px-4 md:px-6" data-testid="pd-folds">{items.map(i => <Fold key={i.key} item={i} />)}</section>;
}

function Fold({ item }: { item: ProblemFoldItem }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="border-b border-border last:border-b-0" data-fold={item.key}>
      <h2 className="m-0 text-base" id={id}>
        <CollapsibleTrigger asChild>
          <Button variant="ghost" className="-ml-2 my-1 font-semibold">
            <ChevronRight aria-hidden="true" className={open ? 'rotate-90 transition-transform' : 'transition-transform'} />
            {item.title}
          </Button>
        </CollapsibleTrigger>
      </h2>
      <CollapsibleContent role="region" aria-labelledby={id}><div className="min-w-0 pb-4">{open && item.render()}</div></CollapsibleContent>
    </Collapsible>
  );
}
