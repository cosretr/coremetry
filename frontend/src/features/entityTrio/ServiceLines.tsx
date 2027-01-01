// ServiceLines — v0.10.2721: Genel sekmesinin iki kısa cümlesi (hesap: lineMath.ts).
import { useMemo } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { tf, useLang } from '@/lib/i18n';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { NEIGHBORS_CAP_S } from '@/pages/service/Overview';
import type { TrioNav } from './nav';
import { Note } from './frame';
import { useS } from './i18n';
import { callerSummary, comparedSeconds, topIncrease } from './lineMath';
import { isUnread } from '@/lib/unreadParts';

/** "Önceki pencere" kıyası açıkken: toplam süresi en çok artan operasyon. Artış yoksa hiçbir şey.
 *  Operasyon okuması cluster almaz: seçiliyken kapsam yazılır. */
export function TopIncreaseLine({ nav, service, from, to, env, cluster, nowMs }: { nav: TrioNav; service: string; from: number; to: number; env: string; cluster: string; nowMs: number }) {
  const s = useS();
  const lang = useLang();
  const q = useQuery({
    queryKey: keys.services.operations(service, { from, to }, false, true, env),
    queryFn: () => api.serviceOperations(service, { from, to }, false, true, env),
    staleTime: 60_000, retry: 1, placeholderData: undefined,
  });
  const unread = isUnread(q);
  const inc = useMemo(() => topIncrease(q.data ?? [], comparedSeconds(from / 1e9, to / 1e9, nowMs / 1000, env)), [q.data, from, to, nowMs, env]);
  if (unread) return <div className="ov-mb"><Note>{tf('readErr.parts', lang, { list: s('fail.compare') })}</Note></div>;
  if (!inc) return null;
  // Adreste ?op= kalmış olabilir: eklenmez, değiştirilir (get ilkini okur).
  const [path, qs] = nav.href({ tab: 'operasyon', panel: '' }).split('?');
  const target = new URLSearchParams(qs);
  target.set('op', inc.name);
  return (
    <div className="ov-mb" data-testid="top-increase">
      <Note>{s('inc.lead')} <Link to={`${path}?${target}`}>{inc.name}</Link> (+{duration(inc.deltaMs, lang)}{cluster && `, ${s('callers.allClusters')}`}).</Note>
    </div>
  );
}

/** Kaç servis çağırıyor, en çok hangisi. Komşu okuması hep "şu an"da biter ve ortam /
 *  cluster almaz: geçmiş aralıkta satır çizilmez, süzgeç seçiliyken kapsam yazılır. */
export function CallerLine({ nav, service, windowSec, live, env, cluster }: { nav: TrioNav; service: string; windowSec: number; live: boolean; env: string; cluster: string }) {
  const s = useS();
  const lang = useLang();
  const since = `${Math.max(1, Math.round(windowSec / 60))}m` as const;
  // İlişkiler sekmesindeki tabloyla aynı anahtar: sekme açılınca ikinci istek yok.
  const q = useQuery({ queryKey: ['trio-neighbors', service, since], queryFn: () => api.serviceNeighbors(service, since),
    enabled: live && windowSec <= NEIGHBORS_CAP_S, staleTime: 60_000, retry: 1, placeholderData: undefined });
  if (live && isUnread(q)) return <span className="trio-sech__s" data-testid="callers">{tf('readErr.parts', lang, { list: s('fail.callers') })}</span>;
  const c = live ? callerSummary(q.data, service) : null;
  if (!c) return null;
  const scope = [env && s('callers.allEnvs'), cluster && s('callers.allClusters')].filter(Boolean).join(', ');
  return (
    <span className="trio-sech__s" data-testid="callers">
      {s(c.share == null ? 'callers.atLeast' : c.n === 1 ? 'callers.one' : 'callers.many', { n: c.n })}{scope && ` (${scope})`}
      {c.share != null && c.n === 1 ? ': ' : `; ${s('callers.top')} `}
      <Link to={nav.hopHref('service', c.top.name)}>{c.top.name}</Link>
      {c.share != null && c.n > 1 && ` (${s('callers.share', { p: percent(c.share, lang, { from: 'ratio', digits: 0 }) })})`}
      {'. '}<Link to={nav.href({ tab: 'iliski', panel: '' })}>{s('callers.more')}</Link>
    </span>
  );
}
