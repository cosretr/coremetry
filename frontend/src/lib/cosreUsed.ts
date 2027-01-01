// cosreUsed — "CoSRE'ye sor" ilk kez kullanılana dek mavi hale yayar. Kullanım
// bu tarayıcıda hatırlanır ve hale hiçbir sayfada geri gelmez.
import { useSyncExternalStore } from 'react';
import { STORAGE_KEYS, getRaw, setRaw } from './storage';

const listeners = new Set<() => void>();
/** Depolama kapalıysa (gizli pencere) en azından bu sekmede hatırlanır. */
let usedHere = false;

export const cosreUsed = (): boolean => usedHere || getRaw(STORAGE_KEYS.cosreUsed) === '1';

export function markCosreUsed(): void {
  if (cosreUsed()) return;
  setRaw(STORAGE_KEYS.cosreUsed, '1');
  usedHere = !cosreUsed();
  listeners.forEach(f => f());
}

function subscribe(f: () => void) {
  listeners.add(f);
  return () => { listeners.delete(f); };
}

export const useCosreUsed = (): boolean => useSyncExternalStore(subscribe, cosreUsed, cosreUsed);
