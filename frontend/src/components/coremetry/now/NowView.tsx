// NowView — "Şu an" sayfasının gövdesi: durum cümlesi, bozuklar, yeni hatalar, yayınlar.
import { useMemo } from 'react';
import { t, tf, useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import type { NowPage } from '@/lib/types';
import { NowBroken } from './NowBroken';
import { NowErrors, NowRecovered, NowReleases, NowTrafficUp } from './NowAround';
import { nowIsComplete, nowRowText, nowSince } from './nowModel';

export function NowView({ page, team, open, onOpen }: {
  page: NowPage; team: string; open: string | null; onOpen: (key: string | null) => void;
}) {
  const lang = useLang();
  const rows = useMemo(() => (team ? page.rows.filter(r => r.team === team) : page.rows), [page.rows, team]);
  const top = rows[0];
  const complete = nowIsComplete(page);
  return (
    <div className="flex flex-col gap-4">
      <div>
        {rows.length > 0
          ? <p className="text-base font-semibold">{tf('now.lead.n', lang, { n: count(rows.length, lang) })}</p>
          : complete && <p className="text-base font-semibold">{t(team ? 'now.lead.calmTeam' : 'now.lead.calm', lang)}</p>}
        {top && (
          <p className="mt-1 text-sm text-(--text2)">
            {tf('now.lead.top', lang, { s: top.service, w: nowRowText(top, lang), d: nowSince(top, page.toNs, lang).text })}
          </p>
        )}
        {!complete && <p role="alert" className="mt-1 text-sm">{t('now.partial', lang)}</p>}
      </div>
      <NowBroken page={page} rows={rows} open={open} onOpen={onOpen} />
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <NowErrors page={page} />
        <NowReleases page={page} />
      </div>
      <NowRecovered page={page} />
      <NowTrafficUp page={page} />
    </div>
  );
}
