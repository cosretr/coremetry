import { lazy, Suspense, useState } from 'react';
import { useLocation } from 'react-router';
import { useAuth } from '@/components/AuthProvider';
import { shouldAutoStart } from '@/features/tour/autoStart';
import { useTourStateQuery } from '@/features/tour/queries';
import { getRaw, getSessionRaw, setRaw, STORAGE_KEYS, tourSeenKey } from '@/lib/storage';
import { agentPromoSeenKey, isAgentPromoCandidate } from './agentPromo';

const AgentPromoDialog = lazy(() => import('./AgentPromoDialog').then(m => ({ default: m.AgentPromoDialog })));

/** Windows ajanı popup'ının kapısı (kural: agentPromo.ts). Pencere kodu yalnız gösterilecekse iner. */
export function AgentPromoGate({ allowed }: { allowed: boolean }) {
  const { user } = useAuth();
  const { pathname, search } = useLocation();
  const [closed, setClosed] = useState(false);
  const uid = user?.id ?? '';
  const candidate = !closed && isAgentPromoCandidate({
    uid, pathname, search, allowed,
    seen: getRaw(agentPromoSeenKey(uid)) === '1',
    tourStartedInTab: getSessionRaw(STORAGE_KEYS.tourAutoStarted) === '1',
  });
  const tour = useTourStateQuery(candidate);
  if (!candidate || tour.isPending) return null;
  // Tur durumu okunamadıysa tur da başlamaz; popup beklemez.
  const d = tour.data;
  if (d && shouldAutoStart({
    enabled: d.enabled, status: d.status, newUser: d.newUser, sessionAutoStarted: false,
    localSeen: getRaw(tourSeenKey(uid)) === '1', pathname, search,
  })) return null;
  const close = () => { setRaw(agentPromoSeenKey(uid), '1'); setClosed(true); };
  return <Suspense fallback={null}><AgentPromoDialog onClose={close} /></Suspense>;
}
