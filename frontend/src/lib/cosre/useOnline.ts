// useOnline — v0.10.2536 (chat-improvement dilim 7): tarayıcının çevrimiçi
// durumu (navigator.onLine + online / offline olayları). Navigator yoksa
// (SSR / test) çevrimiçi sayılır.
import { useSyncExternalStore } from 'react';

function subscribe(fn: () => void): () => void {
  window.addEventListener('online', fn);
  window.addEventListener('offline', fn);
  return () => {
    window.removeEventListener('online', fn);
    window.removeEventListener('offline', fn);
  };
}

const read = () => (typeof navigator === 'undefined' ? true : navigator.onLine !== false);

export function useOnline(): boolean {
  return useSyncExternalStore(subscribe, read, () => true);
}
