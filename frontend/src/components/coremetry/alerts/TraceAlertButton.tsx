import { useNavigate } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { useAuth } from '@/components/AuthProvider';
import { useLang, useT } from '@/lib/i18n';
import { traceRuleSeed, type AlertsNavState, type TraceSearch } from './traceRule';

/** "Alarm kur": ekrandaki trace aramasıyla dolu kural formunu açar. Kural yazamayan rolde çizilmez. */
export function TraceAlertButton({ search, size = 'xs' }: { search: TraceSearch; size?: 'xs' | 'sm' }) {
  const { user } = useAuth();
  const navigate = useNavigate();
  const lang = useLang();
  const t = useT();
  if (user?.role !== 'admin' && user?.role !== 'editor') return null;
  return (
    <Button type="button" variant="outline" size={size} title={t('alertsP.t.createTip')}
      onClick={() => navigate('/alerts', { state: { traceRuleSeed: traceRuleSeed(search, lang) } satisfies AlertsNavState })}>
      {t('alertsP.t.create')}
    </Button>
  );
}
