import { useState } from 'react';
import { Sparkles } from 'lucide-react';
import { AlertSourceBadge } from '@/components/AlertSourceBadge';
import { Button } from '@/components/shadcn/button';
import { api, apiErrorText } from '@/lib/api';
import { count, decimal } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';
import type { Draft } from './ruleForm';
import { limitText, unitOf } from './ruleForm';

type Baseline = Awaited<ReturnType<typeof api.alertBaseline>>;

// LimitSuggest — ölçünün son 7 günlük dağılımından sınır önerisi; yalnız düğmeyle
// okunur. Uyarı ve kritik önerileri önceliği de yazar.
export function LimitSuggest({ draft, onPick }: { draft: Draft; onPick: (limit: number, severity?: string) => void }) {
  const lang = useLang();
  const key = JSON.stringify([draft.service, draft.metric, draft.comparator, draft.windowSec]);
  const [res, setRes] = useState<{ key: string; busy?: boolean; data?: Baseline; error?: string } | null>(null);
  const cur = res?.key === key ? res : null; // kural değişince eski öneri kalkar
  const run = async () => {
    setRes({ key, busy: true });
    try {
      const data = await api.alertBaseline({
        service: draft.service || undefined, metric: draft.metric ?? 'error_rate', comparator: draft.comparator ?? '>', windowSec: draft.windowSec,
      });
      setRes({ key, data });
    } catch (e) {
      setRes({ key, error: apiErrorText(e, t('ui.m.suggestionFailed', lang)) });
    }
  };
  const d = cur?.data;
  const unit = unitOf(draft.metric);
  const text = (v: number) => limitText(Number(decimal(v, 'en').replace(/,/g, '')), unit, lang);
  const picks: [string, number, string?][] = d ? [
    ['p50', d.p50], ['p95', d.p95], ['p99', d.p99],
    [t('alertsP.x.sug.warning', lang), d.suggestedWarning, 'warning'], [t('alertsP.x.sug.critical', lang), d.suggestedCritical, 'critical'],
  ] : [];
  return (
    <>
      <Button type="button" variant="ghost" size="sm" disabled={cur?.busy} title={t('ui.m.suggestThresholdFromTheLast7', lang)} onClick={() => void run()}>
        <Sparkles aria-hidden="true" />{t('alertsP.x.sug', lang)}
      </Button>
      {cur?.error && <span role="alert" className="field-error">{cur.error}</span>}
      {d && (
        <div className="flex basis-full flex-wrap items-center gap-1.5 text-xs text-(--text2)" data-limit-suggest>
          <span>
            {tf('alertsP.x.sug.head', lang, { n: count(d.sampleCount, lang) })}
            {(d.bucketSec ?? 0) > 0 && tf('ui.g.onMinBucketAverages', lang, { a: (d.bucketSec ?? 0) / 60 })}
            {d.sampleCount < 100 && ` · ${t('ui.m.thinData', lang)}`}
          </span>
          {picks.map(([name, v, severity]) => (
            <Button key={name} type="button" variant="outline" size="xs" onClick={() => onPick(v, severity)}>{name}: {text(v)}</Button>
          ))}
          {d.source && <AlertSourceBadge source={d.source} />}
        </div>
      )}
    </>
  );
}
