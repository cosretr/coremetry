// Windows ajanı tanıtımı — saf kapı. Kişi başına bir kez, yalnız girişten sonra açılan sayfada (HomeRedirect → /services):
// mailden trace ya da Problem açan kişinin önüne çıkmaz. Rehberli tur başlayacaksa ya da bu sekmede başladıysa bekler.
import { isTourBlockedLocation } from '@/features/tour/autoStart';
import { STORAGE_KEYS } from '@/lib/storage';

export const AGENT_INSTALL_PATH = '/hosts/install';
export const LANDING_PATH = '/services';
export const agentPromoSeenKey = (uid: string) => `${STORAGE_KEYS.agentPromoSeen}.${uid}`;

export interface AgentPromoInput {
  uid: string;
  pathname: string;
  search: string;
  seen: boolean;
  /** Bu rolün kurulum sayfasını açma izni var mı (özel roller). */
  allowed: boolean;
  tourStartedInTab: boolean;
}

/** Popup bu konumda aday mı; tur durumu ancak adaysa sorulur. */
export function isAgentPromoCandidate(i: AgentPromoInput): boolean {
  return !!i.uid && i.allowed && !i.seen && !i.tourStartedInTab
    && i.pathname === LANDING_PATH && !isTourBlockedLocation(i.pathname, i.search);
}
