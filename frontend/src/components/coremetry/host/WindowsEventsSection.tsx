// WindowsEventsSection — Windows sitesinin Metrics sekmesindeki olay listesi
// (docs/frontend/mockups/windows-servis-metrikleri.html). Satır düz cümledir; açılınca açıklama ve
// Windows'un kendi metni. Tablo değil liste: satır yerinde açılır, sıra sabittir (en yeni önce).
import { useState } from 'react';
import { Link } from 'react-router';
import { ChevronRight } from 'lucide-react';
import { t, tf, useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { absTime, tsCompact } from '@/lib/format/time';
import { fmtDateTime } from '@/lib/utils';
import { tracesPivotHref } from '@/lib/pivotHref';
import { Spinner } from '@/components/Spinner';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/shadcn/collapsible';
import { Button } from '@/components/shadcn/button';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { eventText } from '@/pages/service/windowsEvents';
import type { TimeRange, WindowsEvent, WindowsEvents } from '@/lib/types';

const FIRST = 10;
const MINUTE_MS = 60_000;

/** Siteyi kesen son olay, sekmenin üstünde tek cümle. */
export function WindowsIncidentLine({ text }: { text: string }) {
  const lang = useLang();
  return (
    <p data-testid="svcwin-incident" className="mt-0 mb-3 text-[length:var(--fs-lg)]">
      <strong className="text-(--err)">{text}</strong>{' '}<a href="#svc-events">{t('svcwin.ev.see', lang)}</a>
    </p>
  );
}

function EventRow({ e, service, range }: { e: WindowsEvent; service: string; range: TimeRange }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const x = eventText(e, lang);
  const at = Math.floor(e.time / 1e6 / MINUTE_MS) * MINUTE_MS;
  const window: TimeRange = { preset: 'custom', fromMs: at - MINUTE_MS, toMs: at + 2 * MINUTE_MS };
  return (
    <li className="border-t border-(--divider) first:border-t-0 [content-visibility:auto] [contain-intrinsic-size:auto_36px]">
      <Collapsible open={open} onOpenChange={setOpen}>
        <CollapsibleTrigger asChild>
          <Button variant="ghost" className="grid h-auto w-full grid-cols-[14px_minmax(0,1fr)] items-baseline justify-start gap-x-2 gap-y-0.5 rounded-none px-1 py-2 text-left font-normal whitespace-normal md:grid-cols-[14px_120px_minmax(0,1fr)_160px_250px]">
            <ChevronRight aria-hidden="true" className={`self-center transition-transform ${open ? 'rotate-90' : ''}`} />
            <span className="tabular-nums text-(--text2)" title={absTime(e.time)}>{tsCompact(e.time)}</span>
            <span className={`col-start-2 md:col-start-auto ${x.tone === 'err' ? 'text-(--err)' : x.tone === 'warn' ? 'text-(--warn)' : ''}`}>{x.title}</span>
            <span className="mono col-start-2 truncate md:col-start-auto" title={e.host}>{e.host}</span>
            <span className="col-start-2 truncate text-(--text3) md:col-start-auto" title={e.provider}>{e.provider} · {e.eventId}</span>
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent className="pr-1 pb-3 pl-7">
          {x.detail && <p className="mt-0 mb-2">{x.detail}</p>}
          <pre className="m-0 max-h-80 overflow-auto rounded-(--radius) border border-(--border) bg-(--bg0) p-2 text-[length:var(--fs-sm)] whitespace-pre-wrap [overflow-wrap:anywhere]">{e.text}</pre>
          {e.textCut && <div className="pod-cap">{t('svcwin.ev.cut', lang)}</div>}
          <div className="mt-2 flex flex-wrap gap-4">
            <Link to={tracesPivotHref({ service, window })}>{t('svcwin.ev.traces', lang)}</Link>
            <EntityLink to={{ kind: 'record', rec: { type: 'host', id: `host:${e.host}`, name: e.host, clusterId: '(host)' }, opts: { range } }}>{t('svcwin.ev.server', lang)}</EntityLink>
          </div>
        </CollapsibleContent>
      </Collapsible>
    </li>
  );
}

/** `data`: undefined = okunuyor, null = okunamadı. */
export function WindowsEventsSection({ service, range, data }: { service: string; range: TimeRange; data: WindowsEvents | null | undefined }) {
  const lang = useLang();
  const [scope, setScope] = useState<'mine' | 'all'>('mine');
  const [full, setFull] = useState(false);
  const tr = (key: string, v?: Record<string, string>) => (v ? tf(`svcwin.ev.${key}`, lang, v) : t(`svcwin.ev.${key}`, lang));
  const all = data?.events ?? [];
  const mine = all.filter(e => e.belongs);
  const rows = scope === 'mine' ? mine : all;
  const notes: string[] = !data ? [] : [
    data.status === 'none' && tr('none'),
    data.status === 'none' && !!data.neverSeen?.length && tr('neverSeen', { hosts: data.neverSeen.join(', ') }),
    data.status === 'ok' && rows.length === 0 && tr('noneMine'),
    data.truncated && tr('truncated'),
    !!data.completeFrom && tr('since', { since: fmtDateTime(new Date(data.completeFrom)) }),
  ].filter(x => typeof x === 'string');
  return (
    <section className="trio-card" data-testid="svcwin-events">
      <SectionHead id="svc-events" title={tr('title')} actions={all.length > 0 && (
        <SegmentedControl aria-label={tr('scope')} size="sm" value={scope} onChange={setScope}
          options={[{ value: 'mine', label: tr('mine', { n: count(mine.length, lang) }) }, { value: 'all', label: tr('all', { n: count(all.length, lang) }) }]} />
      )} />
      {data === undefined && <Spinner />}
      {(data === null || data?.status === 'degraded') && <div className="pod-cap">{tr('failed')}</div>}
      {data?.status === 'no_table' && <div className="pod-cap">{tr('noTable')}</div>}
      {data?.status === 'off' && <div className="pod-cap">{tr('off')} <Link to="/settings/agents?asub=logs">{tr('settings')}</Link></div>}
      {rows.length > 0 && (
        <ul className="m-0 list-none p-0" aria-label={tr('title')}>
          {(full ? rows : rows.slice(0, FIRST)).map((e, i) => <EventRow key={`${e.host}-${e.time}-${e.eventId}-${i}`} e={e} service={service} range={range} />)}
        </ul>
      )}
      {!full && rows.length > FIRST && <Button variant="secondary" size="sm" className="mt-2" onClick={() => setFull(true)}>{tr('more', { n: count(rows.length, lang) })}</Button>}
      {notes.length > 0 && <div className="pod-cap" data-testid="svcwin-events-note">{notes.map(n => <div key={n}>{n}</div>)}</div>}
    </section>
  );
}
