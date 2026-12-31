// PodHeader — pod sayfasının üst bölümü: adlı yol, durum satırı, cümle + açık
// problem satırı, karolar. Metin ve kurallar podStory.ts'te (SAF); burada yalnız
// çizim. Klasik /pod, yeni görünüm ve yeri bilinmeyen pod aynı parçaları çizer.
import '@/styles/podStory.css';
import type { ReactNode } from 'react';
import { Link, useLocation } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { navHref } from '@/lib/navHref';
import { t, useLang } from '@/lib/i18n';
import { podStatusWordText, type PodStatusWord } from './podSentence';
import type { PodLead, PodTile } from './podStory';

export interface PathItem { label: string; value: string | undefined; href?: string | null; mono?: boolean }

/** "Host'lar › Cluster kume-a › Node worker-07 › …"; bilinmeyen basamak yazılmaz. */
export function PodPath({ items, back }: { items: PathItem[]; /** Gelinen sayfaya dönüş; yolun solunda. */ back?: { label: string; title: string; href: string } }) {
  const lang = useLang();
  const { search } = useLocation();
  return (
    <nav className="podst-path row gap-2" aria-label={t('podpage.path.aria', lang)}>
      {back && <Button asChild variant="link" size="xs"><Link to={back.href} title={back.title}>{back.label}</Link></Button>}
      <ol>
        <li><Link to={navHref('/hosts', search)}>{t('nav.hosts', lang)}</Link></li>
        {items.filter(i => i.value).map(i => (
          <li key={i.label}>
            <span className="podst-path__k">{i.label}</span>
            {i.href ? <Link to={i.href} className={i.mono ? 'podst-path__v mono' : 'podst-path__v'}>{i.value}</Link>
              : <span className={i.mono ? 'podst-path__v mono' : 'podst-path__v'}>{i.value}</span>}
          </li>
        ))}
      </ol>
    </nav>
  );
}

const WORD_CLS: Record<PodStatusWord, string | undefined> = { 'Sağlıklı': undefined, 'Dikkat': 'is-warn', 'Sorunlu': 'is-err' };

/** "Dikkat · çalışıyor, 2/2 konteyner hazır · 3 gün 4 saattir ayakta · son veri 20 sn önce" */
export function PodHeadLine({ word, parts }: { word: PodStatusWord | null; parts: string[] }) {
  const lang = useLang();
  if (!word && parts.length === 0) return null;
  return (
    <span className="podst-head" data-testid="pod-head">
      {word && <b className={WORD_CLS[word]}>{podStatusWordText(word, lang)}</b>}
      {word && parts.length > 0 ? ' · ' : ''}{parts.join(' · ')}
    </span>
  );
}

export function PodLeadCard({ lead, problem, problemHref, after }: { lead: PodLead; /** Cümlenin sonundaki bağlantı. */ after?: ReactNode; /** Boşsa satır çizilmez (açık Problem şeridi zaten altında). */ problem?: string; problemHref?: string }) {
  return (
    <section className="podst-lead" data-testid="pod-lead">
      <div><b>{lead.bold}</b>{lead.tail}{after && <> {after}</>}</div>
      {problem && <div className="podst-lead__pl" data-testid="pod-problem-line">{problemHref ? <Link to={problemHref}>{problem}</Link> : problem}</div>}
    </section>
  );
}

export function PodTiles({ tiles }: { tiles: PodTile[] }) {
  if (tiles.length === 0) return null;
  return (
    <dl className="podst-tiles" data-testid="pod-tiles">
      {tiles.map(x => (
        <div key={x.id} className="podst-tile">
          <dt>{x.label}</dt>
          <dd className={x.tone ? `podst-tile__v cell-${x.tone}` : 'podst-tile__v'}>{x.value}</dd>
          {x.sub && <dd className="podst-tile__s">{x.sub}</dd>}
        </div>
      ))}
    </dl>
  );
}

export function PodLine({ children }: { children: ReactNode }) { return <div className="podst-line">{children}</div>; }
