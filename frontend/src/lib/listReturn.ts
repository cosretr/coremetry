// listReturn — ayrıntı sayfasının kırıntısı geldiği listeyi (arama, görünüm,
// kapsam) açar. Ayrıntı adresi listenin süzgecini taşımaz; liste ayrılırken
// sekmeye "şu aramayla bırakıldım, şu adrese gidildi" yazar. Kayıt yalnız o
// ayrıntı için geçerlidir: başka yerden (trace, arama) açılan ayrıntı, eski ve
// ilgisiz bir aramayı geri getirmez. Kenar çubuğu ve tarayıcı geri tuşu etkilenmez.
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useLocation } from 'react-router';
import { backHref } from './navHref';

interface Left { search: string; next: string }
const keyOf = (list: string) => `coremetry.listReturn:${list}`;
const here = () => window.location.pathname + window.location.search;

function read(list: string): Left | null {
  try {
    const v = JSON.parse(sessionStorage.getItem(keyOf(list)) ?? 'null') as Left | null;
    return v && typeof v.search === 'string' && typeof v.next === 'string' ? v : null;
  } catch { return null; }
}
function write(list: string, v: Left) {
  try { sessionStorage.setItem(keyOf(list), JSON.stringify(v)); } catch { /* depo kapalı: kırıntı yalnız aralığı taşır */ }
}

/** Liste sayfası çağırır. */
export function useRememberList(list: string): void {
  const { search } = useLocation();
  const latest = useRef(search);
  useEffect(() => { latest.current = search; }, [search]);
  // Ayrılırken adres çoktan yenisidir (BrowserRouter eşzamanlı gezinir).
  useLayoutEffect(() => () => write(list, { search: latest.current, next: here() }), [list]);
}

/** SAF: `left` bu ayrıntıya aitse listenin adresi; değilse yalnız aralık + ortam. */
export function listBackHref(to: string, left: Left | null, pathname: string, search: string, identity: readonly string[]): string {
  const cur = new URLSearchParams(search);
  const [nextPath, nextSearch = ''] = (left?.next ?? '').split('?');
  const next = new URLSearchParams(nextSearch);
  if (!left || nextPath !== pathname || identity.some(k => next.get(k) !== cur.get(k))) return backHref(to, search);
  const [base, own = ''] = to.split('?');
  const q = new URLSearchParams(left.search);
  new URLSearchParams(own).forEach((v, k) => q.set(k, v));
  // Ayrıntıda seçilen aralık ve ortam listedekini geçer.
  const range = cur.get('range');
  if (range) q.set('range', range);
  const env = cur.get('env');
  if (env) q.set('env', env); else q.delete('env');
  const qs = q.toString();
  return qs ? `${base}?${qs}` : base;
}

/** Ayrıntı sayfası çağırır. `identity`: sayfanın kimlik parametreleri. */
export function useListBackHref(to: string, identity: string): string {
  const { pathname, search } = useLocation();
  const list = to.split('?')[0];
  const ids = useMemo(() => identity.split(','), [identity]);
  const [left, setLeft] = useState<Left | null>(null);
  // Çizim sırasında değil yerleşimde okunur: liste kaydını bu sayfa bağlanırken yazar.
  useLayoutEffect(() => {
    const cur = read(list);
    setLeft(cur);
    // Listenin altındaki başka bir ayrıntıya geçiliyorsa (grup → hedef) kayıt onunla yürür.
    return () => {
      if (cur && cur.next.startsWith(`${pathname}?`) && window.location.pathname.startsWith(`${list}/`)) {
        write(list, { ...cur, next: here() });
      }
    };
  }, [list, pathname]);
  return listBackHref(to, left, pathname, search, ids);
}
