import { useCallback, useEffect, useRef, useState, type RefObject } from 'react';

// stickToBottom — v0.10.650 (ai-ui-patterns bulgusu #4). İki sohbet yüzeyi
// de her `turns` değişiminde (yani her delta'da) dibe kaydırıyordu: operatör
// yukarıdaki cevabı okurken her token onu dibe geri fırlatıyordu. Kalıp:
// yalnız zaten dipteyken yapış; kullanıcı yukarı kaydırdıysa rahat bırak;
// kullanıcı yeni soru gönderince (pin) her hâlükârda dibe in.
//
// Delta yapışması ANLIK (scrollTop ataması): smooth kaydırma sırasında ara
// konumlar "dipte değil" okunur ve yapışma kendi kendini kapatırdı. Smooth
// yalnız pin'de.
//
// v0.10.2319 — yapışmayı yalnız YUKARI hareket kapatır. Eskiden her scroll
// olayı "dipte mi?" diye okunuyordu; olay eşzamansız geldiği için kendi
// programatik kaydırmamızın olayı, içerik o arada büyüdüyse (çekmece yeniden
// açılınca eski mesajlar yeniden çizilir, yükseklik sonradan oturur) "dipte
// değil" okunup yapışmayı kapatıyordu: sohbet üstte kalıyor, cevap aksa da
// dibe inmiyordu. İçerik büyümesi scrollTop'u DEĞİŞTİRMEZ; kullanıcının
// yukarı kaydırması AZALTIR — ayrım bu. Ayrıca: yeni bağlanan kap (çekmece
// yeniden açıldı) konumunu zaten yitirmiştir, dipten başlar; yapışıkken
// içerik boyu değişirse (ResizeObserver) dibe yeniden inilir.

// v0.10.2507 (operatör: "bir trace açıkladım, başka bir trace'i açıklayınca
// sohbet en aşağıda açılmıyor") — pin() koruması. Uzun bir cevabı yukarıdan
// okuyan kullanıcı yeni soru gönderince pin() uzun bir smooth iniş başlatıyordu;
// iniş sürerken yeni tur çizilip içerik büyüyor, animasyonun eski hedefe giden
// ara konumu "yukarı hareket" okunup yapışmayı kapatıyordu: sohbet eski dipte
// kalıyor, yeni cevap görünmüyordu. Artık (1) bir ekran boyundan uzun iniş
// ANLIK, (2) pin()'den sonraki kısa pencerede yukarı hareket yapışmayı
// kapatmaz, dibe yeniden inilir; pencereyi yalnız kullanıcının kendi girdisi
// (tekerlek, dokunma, tuş, işaretçi) erken bitirir.
export const PIN_GUARD_MS = 1500;

/** Dibe bu kadar px yakınsa "dipte" sayılır (son satırın yarısı payı). */
export const STICK_THRESHOLD_PX = 48;

export function isNearBottom(
  el: { scrollTop: number; scrollHeight: number; clientHeight: number },
  threshold = STICK_THRESHOLD_PX,
): boolean {
  return el.scrollHeight - el.scrollTop - el.clientHeight <= threshold;
}

/**
 * nextStuck — SAF: bir scroll olayından sonra yapışma durumu. Dibe yakınsa
 * yapışık; değilse yalnız YUKARI hareket (scrollTop azaldı) yapışmayı kapatır.
 * scrollTop aynı kaldıysa ya da arttıysa (içerik büyüdü, programatik/smooth
 * iniş sürüyor) önceki durum korunur.
 */
export function nextStuck(
  prev: boolean,
  lastTop: number,
  el: { scrollTop: number; scrollHeight: number; clientHeight: number },
): boolean {
  if (isNearBottom(el)) return true;
  if (el.scrollTop < lastTop - 1) return false;
  return prev;
}

/**
 * findScrollParent — el'in kendisi ya da en yakın kaydırılabilir atası
 * (overflow-y auto/scroll). Bulunamazsa null (çağıran yapışmayı atlar).
 */
export function findScrollParent(el: HTMLElement | null): HTMLElement | null {
  let cur: HTMLElement | null = el;
  while (cur) {
    const oy = (cur.style.overflowY || (typeof getComputedStyle === 'function' ? getComputedStyle(cur).overflowY : '')) ?? '';
    if (oy === 'auto' || oy === 'scroll') return cur;
    cur = cur.parentElement;
  }
  return null;
}

/**
 * useStickToBottom — `ref` (kaydırma kabı ya da kabın içindeki bir düğüm;
 * kap findScrollParent ile bulunur) için: deps değişince yalnız kullanıcı
 * dipteyse dibe kaydır. Dönen `pin()` koşulsuz dibe indirir ve yapışmayı
 * yeniden açar (yeni soru gönderimi).
 */
export function useStickToBottom(ref: RefObject<HTMLElement | null>, deps: unknown[]) {
  return useStickToBottomState(ref, deps).pin;
}

/**
 * v0.10.1137 — aynı kalıp + `atBottom` durumu: kullanıcı yukarı kaydırınca
 * false olur ve sohbet "↓ En alta" düğmesini gösterir; düğme `pin()`i çağırır.
 */
export function useStickToBottomState(ref: RefObject<HTMLElement | null>, deps: unknown[]) {
  const stuck = useRef(true);
  const elRef = useRef<HTMLElement | null>(null);
  const [atBottom, setAtBottom] = useState(true);

  // v0.10.1137 — dinleyici kap DEĞİŞİNCE yeniden bağlanır. Eskiden yalnız
  // ilk commit'te ([ref]) bağlanıyordu: çekmece kapalı / sohbet yüklenirken
  // kap henüz yoktu, dinleyici hiç kurulmuyor ve "dipte değil" hiç
  // öğrenilmiyordu (yukarı kaydıran operatör yine dibe fırlatılırdı).
  const unbindRef = useRef<(() => void) | null>(null);
  const lastTop = useRef(0);
  const pinGuardUntil = useRef(0);
  const bind = useCallback((el: HTMLElement | null) => {
    if (el === elRef.current) return;
    unbindRef.current?.();
    unbindRef.current = null;
    elRef.current = el;
    if (!el) return;
    // Yeni kap: eski konum yok (DOM düğümü yeniden kuruldu) → dipten başla.
    stuck.current = true;
    setAtBottom(true);
    el.scrollTop = el.scrollHeight;
    lastTop.current = el.scrollTop;
    const onScroll = () => {
      const next = nextStuck(stuck.current, lastTop.current, el);
      if (!next && stuck.current && Date.now() < pinGuardUntil.current) {
        // pin() koruması: programatik inişin ara konumu; dibe yeniden in.
        el.scrollTop = el.scrollHeight;
        lastTop.current = el.scrollTop;
        return;
      }
      stuck.current = next;
      lastTop.current = el.scrollTop;
      setAtBottom(stuck.current);
    };
    el.addEventListener('scroll', onScroll, { passive: true });
    // Kullanıcının kendi girdisi korumayı hemen bitirir (yukarı kaydırma niyeti).
    const endGuard = () => { pinGuardUntil.current = 0; };
    const INTENT = ['wheel', 'touchmove', 'keydown', 'pointerdown'] as const;
    for (const ev of INTENT) el.addEventListener(ev, endGuard, { passive: true });
    // Yapışıkken içerik boyu değişirse (geç oturan yükseklik, akan cevap) dibe in.
    let ro: ResizeObserver | null = null;
    if (typeof ResizeObserver === 'function') {
      ro = new ResizeObserver(() => {
        if (!stuck.current) return;
        el.scrollTop = el.scrollHeight;
        lastTop.current = el.scrollTop;
      });
      ro.observe(el);
      for (const c of Array.from(el.children)) ro.observe(c);
    }
    unbindRef.current = () => {
      el.removeEventListener('scroll', onScroll);
      for (const ev of INTENT) el.removeEventListener(ev, endGuard);
      ro?.disconnect();
    };
  }, []);
  useEffect(() => () => { unbindRef.current?.(); unbindRef.current = null; elRef.current = null; }, []);

  useEffect(() => {
    bind(findScrollParent(ref.current));
    const el = elRef.current;
    if (!el || !stuck.current) return;
    el.scrollTop = el.scrollHeight;
    lastTop.current = el.scrollTop;
    // deps çağıranın listesi (turns/open): kuralın statik doğrulaması bilerek atlanır.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  // v0.10.2507 — kap DOM'a girdiği AN bağlanır (callback ref). Yukarıdaki effect
  // yalnız deps değişince koşar; v2 paneli Radix portalında bir commit SONRA
  // kurulur ve o commit çağıran bileşeni yeniden çizmez: effect kabı hiç
  // görmüyor, eski konuşmayla açılan panel ilk cevap parçası gelene dek EN
  // ÜSTTE duruyordu (operatör: ikinci trace açıklamasında sohbet en aşağıda
  // açılmıyor). Kap kalkınca (panel kapandı) bağ da çözülür: pin() kopmuş
  // düğüme yazmaz.
  const attach = useCallback((node: HTMLElement | null) => {
    ref.current = node;
    bind(node ? findScrollParent(node) : null);
  }, [ref, bind]);

  const pin = useCallback(() => {
    stuck.current = true;
    setAtBottom(true);
    const el = elRef.current ?? findScrollParent(ref.current);
    if (!el) return;
    const reduce = typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    pinGuardUntil.current = Date.now() + PIN_GUARD_MS;
    // Bir ekran boyundan uzun iniş anlık: uzun smooth animasyon içerik büyümesiyle yarışır.
    const far = el.scrollHeight - el.scrollTop - el.clientHeight > el.clientHeight;
    if (!far && !reduce && typeof el.scrollTo === 'function') el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    else el.scrollTop = el.scrollHeight;
    lastTop.current = el.scrollTop;
  }, [ref]);

  return { pin, atBottom, attach };
}
