import '@/styles/cosreChat.css';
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

/** Cevabın başı ile kabın üst kenarı arasında kalan boşluk. */
export const ANSWER_GAP_PX = 8;

/**
 * answerStartOf — son sorunun cevabının okunmaya başlandığı yer: Karar kutusu,
 * yoksa cevap gövdesi. Cevap henüz yoksa null.
 */
export function answerStartOf(thread: HTMLElement): HTMLElement | null {
  const users = thread.querySelectorAll<HTMLElement>('.cm-msg--user');
  const user = users.length ? users[users.length - 1] : null;
  const first = (sel: string) => Array.from(thread.querySelectorAll<HTMLElement>(sel))
    .find(n => !user || !!(user.compareDocumentPosition(n) & Node.DOCUMENT_POSITION_FOLLOWING)) ?? null;
  return first('.cx-verdict') ?? first('.cm-msg-ai');
}

/** startTop — SAF: `start`ı kabın üstüne getiren scrollTop; yerleşim yoksa null. */
export function startTop(el: HTMLElement, start: HTMLElement | null): number | null {
  const box = start?.getBoundingClientRect();
  if (!box || box.height <= 0) return null;
  return Math.max(0, box.top - el.getBoundingClientRect().top + el.scrollTop - ANSWER_GAP_PX);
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
export function useStickToBottomState(
  ref: RefObject<HTMLElement | null>, deps: unknown[],
  /** v1.0.66 (operatör: "cevap gelince karar yukarıda kalıyor, en aşağıya çekiyor; karardan başlasın
   *  okumaya") — verilirse cevap ekrana sığmadığında dibe değil bu elemanın başına inilir ve orada kalınır. */
  answerStart?: (thread: HTMLElement) => HTMLElement | null,
) {
  const stuck = useRef(true);
  const startOf = useRef(answerStart);
  const parked = useRef(false); // cevabın başında bekliyor
  const toEnd = useRef(false); // kullanıcı dibe kendisi indi: cevap aksa da dipte kal
  const seen = useRef<HTMLElement | null>(null); // yeni soru gönderilirken ekranda olan eski cevap
  const elRef = useRef<HTMLElement | null>(null);
  const [atBottom, setAtBottomState] = useState(true);
  // Yalnız değer DEĞİŞİNCE yazılır. settle() akan cevabın her parçasında effect içinden koşar; aynı değeri
  // yeniden yazmak React'te ek yenileme kuyruğa alır ve hızlı gelen cevap 50 sınırını aşıp yarıda kalır (#185).
  const atBottomRef = useRef(true);
  const setAtBottom = useCallback((v: boolean) => {
    if (atBottomRef.current === v) return;
    atBottomRef.current = v;
    setAtBottomState(v);
  }, []);

  // v0.10.1137 — dinleyici kap DEĞİŞİNCE yeniden bağlanır. Eskiden yalnız
  // ilk commit'te ([ref]) bağlanıyordu: çekmece kapalı / sohbet yüklenirken
  // kap henüz yoktu, dinleyici hiç kurulmuyor ve "dipte değil" hiç
  // öğrenilmiyordu (yukarı kaydıran operatör yine dibe fırlatılırdı).
  const unbindRef = useRef<(() => void) | null>(null);
  const lastTop = useRef(0);
  const pinGuardUntil = useRef(0);
  const settle = useCallback((el: HTMLElement) => {
    const start = toEnd.current ? null : startOf.current?.(el) ?? null;
    const top = start && start !== seen.current ? startTop(el, start) : null;
    parked.current = top != null && top < el.scrollHeight - el.clientHeight;
    el.scrollTop = parked.current ? top! : el.scrollHeight;
    lastTop.current = el.scrollTop;
    setAtBottom(!parked.current || isNearBottom(el));
  }, [setAtBottom]);
  const bind = useCallback((el: HTMLElement | null) => {
    if (el === elRef.current) return;
    unbindRef.current?.();
    unbindRef.current = null;
    elRef.current = el;
    if (!el) return;
    // Yeni kap: eski konum yok (DOM düğümü yeniden kuruldu) → dipten başla.
    stuck.current = true;
    toEnd.current = false;
    settle(el);
    const onScroll = () => {
      if (parked.current) {
        if (Math.abs(el.scrollTop - lastTop.current) <= 1) return; // kendi kaydırmamızın olayı
        parked.current = false; // kullanıcı okumaya devam etti: yerini bir daha değiştirme
        stuck.current = toEnd.current = isNearBottom(el);
        lastTop.current = el.scrollTop;
        setAtBottom(stuck.current);
        return;
      }
      const next = nextStuck(stuck.current, lastTop.current, el);
      if (!next && stuck.current && Date.now() < pinGuardUntil.current) {
        // pin() koruması: programatik inişin ara konumu; dibe yeniden in.
        el.scrollTop = el.scrollHeight;
        lastTop.current = el.scrollTop;
        return;
      }
      if (next && !stuck.current) toEnd.current = true;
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
        if (stuck.current) settle(el);
      });
      ro.observe(el);
      for (const c of Array.from(el.children)) ro.observe(c);
    }
    unbindRef.current = () => {
      el.removeEventListener('scroll', onScroll);
      for (const ev of INTENT) el.removeEventListener(ev, endGuard);
      ro?.disconnect();
    };
  }, [settle, setAtBottom]);
  useEffect(() => () => { unbindRef.current?.(); unbindRef.current = null; elRef.current = null; }, []);

  useEffect(() => {
    bind(findScrollParent(ref.current));
    const el = elRef.current;
    if (!el || !stuck.current) return;
    settle(el);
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
    parked.current = false;
    toEnd.current = false;
    setAtBottom(true);
    const el = elRef.current ?? findScrollParent(ref.current);
    seen.current = el ? startOf.current?.(el) ?? null : null;
    if (!el) return;
    const reduce = typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    pinGuardUntil.current = Date.now() + PIN_GUARD_MS;
    // Bir ekran boyundan uzun iniş anlık: uzun smooth animasyon içerik büyümesiyle yarışır.
    const far = el.scrollHeight - el.scrollTop - el.clientHeight > el.clientHeight;
    if (!far && !reduce && typeof el.scrollTo === 'function') el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    else el.scrollTop = el.scrollHeight;
    lastTop.current = el.scrollTop;
  }, [ref, setAtBottom]);

  /** "↓ En alta" düğmesi: cevabın başında durma, dibe in ve orada kal. */
  const toBottom = useCallback(() => { pin(); toEnd.current = true; }, [pin]);

  return { pin, toBottom, atBottom, attach };
}
