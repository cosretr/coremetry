// HostListSentence — /hosts sayfasının ilk satırı: ne dikkat istiyor ve neye
// bakıldı (Host'lar planı §3, operatör onayı 2026-12-25). Metin ve sayılar
// pages/host/hostListAttention.ts hostSentence'tan; burada yalnız çizim.
import { Fragment } from 'react';
import { Link } from 'react-router';
import { t, useLang } from '@/lib/i18n';
import type { HostSentence } from '@/pages/host/hostListAttention';
import type { HostListRow } from '@/pages/host/hostRows';

/** sentence null = okumalar sürüyor; sayı ancak hepsi bitince yazılır. */
export function HostListSentence({ sentence, hrefOf }: { sentence: HostSentence | null; hrefOf: (r: HostListRow) => string | null }) {
  const lang = useLang();
  if (!sentence) return <p className="mb-3 text-sm text-(--text2)" data-testid="hosts-say" role="status">{t('hosts.say.wait', lang)}</p>;
  const { lead, detail, worst, scope } = sentence;
  return (
    <p className="mb-3 max-w-[110ch] text-sm" data-testid="hosts-say">
      <strong className="font-semibold">{lead}</strong>{detail && `: ${detail}`}.
      {worst.length > 0 && (
        <>
          {` ${t('hosts.say.worst', lang)} `}
          {worst.map(({ row, text, tone }, i) => {
            const href = hrefOf(row);
            return (
              <Fragment key={row.key}>
                {i > 0 && ', '}
                {href ? <Link to={href} className="mono cell-link-tone">{row.host}</Link> : <span className="mono">{row.host}</span>}
                {' ('}<span className={tone === 'err' ? 'cell-err' : 'cell-warn'}>{text}</span>)
              </Fragment>
            );
          })}.
        </>
      )}
      {scope.length > 0 && <span className="cell-faint" data-testid="hosts-say-scope">{` ${scope.join(' ')}`}</span>}
    </p>
  );
}
