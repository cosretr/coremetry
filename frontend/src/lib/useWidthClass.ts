import { useSyncExternalStore } from 'react';
import { widthClassOf, type WidthClass } from './columnType';

// useWidthClass — liste şablonu FAZ 3: elle ayarlanan kolon genişliğinin
// saklandığı ekran genişliği sınıfı (window.innerWidth). Anlık görüntü sınıf
// dizgesi: yeniden çizim yalnız sınıf değişince. Pencere yoksa 'm'.
function subscribe(cb: () => void): () => void {
  if (typeof window === 'undefined') return () => {};
  window.addEventListener('resize', cb);
  return () => window.removeEventListener('resize', cb);
}
function snapshot(): WidthClass {
  return typeof window === 'undefined' ? 'm' : widthClassOf(window.innerWidth);
}
export function useWidthClass(): WidthClass {
  return useSyncExternalStore(subscribe, snapshot, () => 'm');
}
