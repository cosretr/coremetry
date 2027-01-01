import { Link } from 'react-router';
import { isTraceRule, traceRuleTracesHref } from '@/components/coremetry/alerts/traceRule';
import { useAlertRules } from '@/lib/queries';
import { t, useLang } from '@/lib/i18n';
import type { Problem } from '@/lib/types';
import { isProblemLive } from './alertMetricSeries';

// Trace kuralından açılan Problem → kuralın saydığı bütün trace'ler: aynı
// süzgeç, ilk ihlalin penceresinden Problem'in sonuna (açıksa şimdi) kadar.
export function TraceRuleTracesLink({ problem }: { problem: Problem }) {
  const lang = useLang();
  const rule = useAlertRules().data?.find(r => r.id === problem.ruleId);
  if (!rule || !isTraceRule(rule)) return null; // kural silinmiş: süzgeci bilinmiyor
  const href = traceRuleTracesHref(rule, {
    fromNs: problem.startedAt - (rule.windowSec + (rule.forSec ?? 0) + 60) * 1e9,
    toNs: isProblemLive(problem) ? Date.now() * 1e6 : problem.resolvedAt!,
  });
  return <div style={{ marginBottom: 6 }}><Link to={href} className="pd-act-link">{t('alertsP.t.related', lang)} →</Link></div>;
}
