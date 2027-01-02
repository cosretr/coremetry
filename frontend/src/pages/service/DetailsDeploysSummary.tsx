import { useServiceRollouts7d } from '@/lib/queries/services';
import { deploysSummary } from './detailsSummaries';
import { useLang, tf, t } from '@/lib/i18n';
import { isUnread } from '@/lib/unreadParts';
import { useServiceGitOps } from '@/lib/queries/rollouts';
import { stuckRollouts } from './detailsProps';

// DetailsDeploysSummary — v0.10.2132 (servis sekmeleri S1): "Runtime &
// rollouts" kapalı satırının cümlesi. Props şeridiyle (DetailsPropsStrip)
// AYNI 7 günlük okuma — aynı React Query anahtarı, ek istek YOK; yalnız
// Details sekmesinde monte edilir (diğer sekmelerde okuma doğmasın diye
// Service.tsx gövdesinde değil burada).
export function DetailsDeploysSummary({ service }: { service: string }) {
  const q = useServiceRollouts7d(service);
  const lang = useLang();
  if (isUnread(q)) return <>{tf('readErr.short', lang, { name: t('svc.unread.deploys', lang) })}</>;
  return <>{deploysSummary(q.data ? q.data.rollouts ?? [] : undefined)} <StuckRollout service={service} /></>;
}

/** Takılan rollout bölüm kapalıyken de görünür (Özellikler'in rollout okuması; ek istek yok). */
function StuckRollout({ service }: { service: string }) {
  const lang = useLang();
  const stuck = stuckRollouts(useServiceGitOps(service).data?.rollouts?.rows ?? []);
  if (stuck.length === 0) return null;
  const [r] = stuck;
  return (
    <span className="badge b-warn">
      {stuck.length > 1 ? tf('dep.stuckN', lang, { n: stuck.length })
        : r.specReplicas ? tf('dep.stuckReplicas', lang, { a: r.updatedReplicas ?? 0, b: r.specReplicas }) : t('dep.stuck', lang)}
    </span>
  );
}
