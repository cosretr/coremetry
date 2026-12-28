// pages/explore/AbBar.tsx — A ve B taraflarının süzgeçleri (explore-ab S6).
// Satırdan seçilir ya da burada elle yazılır; çipler sorgu satırındakinin aynısı.
import { Button } from '@/components/shadcn/button';
import { t, tf, useLang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import { abReady, type Ab } from './ab';
import { ExploreFilterChips } from './ExploreFilterChips';
import { EXPLORE_STATIC_SEEDS } from './presets';

export function AbBar({ ab, service, onChange, onClose }: {
  ab: Ab;
  /** Karşılaştırılan sorgunun servisi: öneriler ona göre gelir. */
  service?: string;
  onChange: (ab: Ab) => void;
  onClose: () => void;
}) {
  const lang = useLang();
  const side = (s: 'a' | 'b') => (
    <div className="explore-ab-side" role="group" aria-label={tf('exploreP.ab.side', lang, { s: s.toUpperCase() })}>
      <b>{s.toUpperCase()}</b>
      <ExploreFilterChips service={service} value={ab[s]} onChange={(v: FilterExpr[]) => onChange({ ...ab, [s]: v })}
        recentKey="explore-recent-filters" suggestedValues={EXPLORE_STATIC_SEEDS} />
    </div>
  );
  return (
    <div className="explore-ab-bar" data-testid="ab-bar">
      {side('a')}
      {side('b')}
      <div className="explore-ab-acts">
        {!abReady(ab) && <span className="cell-faint">{t('exploreP.ab.pickBoth', lang)}</span>}
        <Button variant="outline" size="xs" disabled={!abReady(ab)} onClick={() => onChange({ a: ab.b, b: ab.a })}>
          {t('exploreP.ab.swap', lang)}
        </Button>
        <Button variant="outline" size="xs" onClick={onClose}>{t('exploreP.ab.close', lang)}</Button>
      </div>
    </div>
  );
}
