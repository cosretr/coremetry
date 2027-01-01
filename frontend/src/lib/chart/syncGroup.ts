// syncGroup — bir sayfanın bütün grafiklerini tek imleç grubunda toplar. Taban addır: ad alanı ekini
// (msSyncKey) okuyan taraf koyar. Sağlayıcı yoksa her kart kendi grubunda kalır.
import { createContext, useContext } from 'react';

export const ChartSyncGroup = createContext<string | null>(null);

/** Sayfanın grubu, yoksa kartın kendi tabanı. */
export function useSyncBase(own: string): string {
  return useContext(ChartSyncGroup) ?? own;
}
