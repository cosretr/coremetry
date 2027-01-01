// ProblemSignals — v0.10.2481 (Problems tek sayfa): Problem satırı kendi
// sinyallerini YERİNDE gösterir; kapalı başlar. Liste şablonu K27 (a),
// 2026-12-18: aç / kapa "Kanıt" hücresindeki düğmeden satırın ⋯ menüsüne
// taşındı ("Sinyalleri göster / gizle", components/coremetry/problems/InboxRowMenu; klavyeyle
// açılır, satır tıkını tetiklemez); Kanıt hücresi yalnız sayıyı gösterir. İlk açılışta Problem detayının olay çizelgesi
// ucu okunur (GET /api/problems/{id}/events — useProblemEvents, aynı satır
// verisi); kapatınca satır DOM'da gizli kalır → tekrar açmak istek atmaz.
// En çok 5 kısa satır + "tümünü gör" (Problem sayfası). Liste önceden
// getirme yapmaz (ES-cost kuralı: yalnız açılınca).
import { useCallback, useState } from 'react';
import { Link } from 'react-router';
import { useProblemEvents } from '@/lib/queries/problems';
import { fmtClock } from '@/lib/utils';
import { ReadFailed } from '@/components/coremetry/problems/ProblemTopCard';
import { t, tf, useLang } from '@/lib/i18n';
import { problemSignalLines } from '@/features/anomalies/problemEvents';

/** Açık + en az bir kez açılmış satır kimlikleri. */
export function useRowExpand() {
  const [open, setOpen] = useState<ReadonlySet<string>>(() => new Set());
  const [seen, setSeen] = useState<ReadonlySet<string>>(() => new Set());
  const toggle = useCallback((id: string) => {
    setOpen(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
    setSeen(prev => (prev.has(id) ? prev : new Set(prev).add(id)));
  }, []);
  return { isOpen: (id: string) => open.has(id), wasOpened: (id: string) => seen.has(id), toggle };
}


const clock = (ns: number) => fmtClock(new Date(ns / 1e6)).slice(0, 5);

export function ProblemSignalsRow({ id, open, problemId, service, href, state, colSpan }: {
  id: string; open: boolean; problemId: string; service: string; href: string | null; /** Gezinme durumu (listeden açıldı işareti). */ state?: unknown; colSpan: number;
}) {
  const lang = useLang();
  const q = useProblemEvents(problemId, true);
  const { lines, total } = problemSignalLines(q.data?.items, service, clock, lang);
  return (
    <tr id={id} hidden={!open} className="ib-sig-row" data-testid="problem-signals">
      <td colSpan={colSpan}>
        {q.isLoading ? <span className="cell-faint">{t('inbox.sig.loading', lang)}</span>
          : q.isError ? <ReadFailed text={t('inbox.sig.error', lang)} onRetry={() => { void q.refetch(); }} />
            : lines.length === 0 ? <span className="cell-faint">{t('inbox.sig.empty', lang)}</span>
              : (
                <ul className="ib-sig-list" aria-label={t('inbox.sig.aria', lang)}>
                  {lines.map(l => (
                    <li key={l.key} className={l.live ? undefined : 'is-ended'}>
                      <span className="mono">{l.time}</span>
                      {' · '}<span className="mono">{l.service}</span>
                      {' · '}{l.href ? <Link to={l.href}>{l.what}</Link> : l.what}
                      {l.vals && <> ({l.vals})</>}
                      {!l.live && <> {t('pev.ended', lang)}</>}
                    </li>
                  ))}
                </ul>
              )}
        {href && total > 0 && (
          <Link to={href} state={state} className="ib-sig-all">{total > lines.length ? tf('inbox.sig.allN', lang, { n: total }) : t('inbox.sig.all', lang)}</Link>
        )}
      </td>
    </tr>
  );
}
