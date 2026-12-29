import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useLocation, useNavigationType } from 'react-router';

// returnMemory — listeden detaya gidip GERİ dönünce liste bırakıldığı gibi açılır:
// kaydırma yeri (useScrollMemory, AppShell) ve son satırlar (useReturnSnapshot, elle yazılmış
// okumalar; React Query'li sayfada önbellek zaten verir). Anahtar geçmiş kaydıdır
// (location.key): menüden yeniden açılan liste baştan başlar. Yalnız bellekte.

const MAX_ENTRIES = 50;
function put<V>(m: Map<string, V>, key: string, v: V): void {
  m.delete(key);
  m.set(key, v);
  if (m.size > MAX_ENTRIES) m.delete(m.keys().next().value as string);
}

// ── satırlar ────────────────────────────────────────────────────────────
const SNAPSHOT_TTL_MS = 5 * 60_000; // main.tsx gcTime ile aynı
const snapshots = new Map<string, { at: number; value: unknown }>();

/** [geri dönüşte önceki değer | undefined, son değeri bildir]. Değer sayfa kapanınca saklanır;
 *  çağıran onu ilk durum yapar ve her zamanki okumasını yine başlatır. */
export function useReturnSnapshot<T>(slot: string): [T | undefined, (v: T | undefined) => void] {
  const { key } = useLocation();
  const type = useNavigationType();
  const [initial] = useState<T | undefined>(() => {
    if (type !== 'POP') return undefined;
    const hit = snapshots.get(`${key}|${slot}`);
    return hit && Date.now() - hit.at < SNAPSHOT_TTL_MS ? hit.value as T : undefined;
  });
  const at = useRef(key);
  const last = useRef<T | undefined>(undefined);
  useEffect(() => { at.current = key; }, [key]);
  useEffect(() => () => {
    if (last.current !== undefined) put(snapshots, `${at.current}|${slot}`, { at: Date.now(), value: last.current });
  }, [slot]);
  const [keep] = useState(() => (v: T | undefined) => { last.current = v; });
  return [initial, keep];
}

// ── kaydırma ────────────────────────────────────────────────────────────
const SCROLLERS = '#content, .page-body';
/** İçerik bu süre içinde yeterince uzamazsa vazgeçilir. */
const RESTORE_LIMIT_MS = 4000;
/** Yer tuttuktan sonra geç gelen bölümler listeyi oynatmasın diye izlenen süre. */
const SETTLE_MS = 800;
const USER_INPUT = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const;
const offsets = new Map<string, number>();

/** Gizli gövdeler (detay açıkken `display: none` kuyruk) sayılmaz. */
function scroller(): HTMLElement | null {
  const all = [...document.querySelectorAll<HTMLElement>(SCROLLERS)];
  return all.find(el => el.style.display !== 'none') ?? null;
}

function restore(target: number, onEnd: () => void): () => void {
  const started = performance.now();
  let heldAt = 0;
  let raf = 0;
  const stop = () => {
    cancelAnimationFrame(raf);
    USER_INPUT.forEach(n => window.removeEventListener(n, stop, true));
    onEnd();
  };
  const step = () => {
    const now = performance.now();
    const el = scroller();
    if (el && el.scrollHeight - el.clientHeight >= target) {
      if (Math.abs(el.scrollTop - target) > 1) { el.scrollTop = target; heldAt = now; }
      else if (!heldAt) heldAt = now;
    } else heldAt = 0;
    if (now - started > RESTORE_LIMIT_MS || (heldAt && now - heldAt > SETTLE_MS)) stop();
    else raf = requestAnimationFrame(step);
  };
  // Kullanıcı kaydırmaya ya da tıklamaya başladıysa yerini o belirler.
  USER_INPUT.forEach(n => window.addEventListener(n, stop, { capture: true, passive: true }));
  step();
  return stop;
}

export function useScrollMemory(routeKey: string): void {
  const { key } = useLocation();
  const type = useNavigationType();
  const at = useRef({ key, routeKey });
  const pending = useRef<{ target: number; stop: () => void } | null>(null);

  useEffect(() => {
    const onScroll = (e: Event) => {
      const el = e.target;
      if (pending.current || !(el instanceof HTMLElement) || !el.isConnected || el !== scroller()) return;
      put(offsets, at.current.key, el.scrollTop);
    };
    document.addEventListener('scroll', onScroll, true);
    return () => { document.removeEventListener('scroll', onScroll, true); pending.current?.stop(); };
  }, []);

  useLayoutEffect(() => {
    const prev = at.current;
    if (prev.key === key && prev.routeKey === routeKey) return;
    at.current = { key, routeKey };
    // Aynı sayfada süzgeç / sekme yazımı yeni kayıt açar: yer yeni kayda taşınır.
    if (prev.routeKey === routeKey) {
      put(offsets, key, pending.current?.target ?? scroller()?.scrollTop ?? 0);
      return;
    }
    pending.current?.stop();
    const target = type === 'POP' ? offsets.get(key) ?? 0 : 0;
    if (target <= 0) { put(offsets, key, 0); return; }
    let ended = false;
    const stop = restore(target, () => { ended = true; pending.current = null; });
    if (!ended) pending.current = { target, stop };
  }, [key, routeKey, type]);
}
