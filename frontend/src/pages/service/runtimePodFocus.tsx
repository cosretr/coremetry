// runtimePodFocus — Runtime bölümünün ortak pod odağı (2026-12-30). İmlecin bulduğu ya da
// sabitlenen pod bütün pod grafiklerinde birlikte öne çıkar. İmleç durumu React durumu DEĞİL:
// kare başına en çok bir bildirim, yalnız abone olan küçük parçalar yeniden çizilir.
// Sabitlenen pod URL'dedir (?rtpod=<pod>[@cluster]).
import { createContext, useCallback, useContext, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from 'react';
import { useEscLayer } from '@/lib/escLayer';
import { SERIES_SLOTS } from '@/lib/chartFmt';
import { podName, resolvePod } from './podLines';
import { urlSpec, useUrlParams, z, zParam } from '@/lib/urlSchema';

const PIN_SPEC = urlSpec({ rtpod: zParam(z.string().check(z.maxLength(320)), '') });

/** Son yuva öne çıkan soluk pod'a ayrılır: hiçbir renkli pod'la karışmaz. */
export const HIGHLIGHT_SLOT = SERIES_SLOTS - 1;

export class PodFocus {
  hover: string | null = null;
  pinned: string | null = null;
  /** İmleç bir grafiğin üstünde (ya da klavye ile bir anda). */
  active = false;
  private source: object | null = null;
  private version = 0;
  private frame = 0;
  private readonly listeners = new Set<() => void>();
  private readonly slots = new Map<string, number>();

  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn); }; };
  snapshot = () => this.version;
  notify = () => { this.version++; this.listeners.forEach(fn => fn()); };
  private schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => { this.frame = 0; this.notify(); });
  }
  /** İmlecin olduğu grafik en yakın pod'u bildirir. */
  point(source: object, pod: string | null) { this.source = source; this.hover = pod; this.active = true; this.schedule(); }
  /** Eşlenen grafiğin kendi imleci yerleşti; yeni an okunsun. */
  touch() { this.schedule(); }
  leave(source: object) {
    if (this.source !== source) return;
    this.source = null; this.hover = null; this.active = false; this.schedule();
  }
  private readonly cards = new Map<object, readonly string[] | null>();
  /** Kart çizdiği pod'ları bildirir; null = okuma sürüyor ya da hatalı, verilmezse kart kalktı. */
  report(card: object, pods?: readonly string[] | null) {
    if (pods === undefined) this.cards.delete(card); else this.cards.set(card, pods);
    this.schedule();
  }
  /** Sabitlenen pod hiçbir kartta yok; okunmamış kart varken söylenmez. */
  pinnedMissing(): boolean {
    const lists = [...this.cards.values()];
    return !!this.pinned && lists.length > 0 && lists.every(k => k !== null && !resolvePod(k, this.pinned));
  }
  setPinned(pod: string | null) { if (pod !== this.pinned) { this.pinned = pod; this.notify(); } }

  /** Kartın renkli pod'larına yuva: pod her grafikte aynı rengi ister; aynı kartta çakışırsa
   *  yalnız o kartta boş yuva. */
  slotsFor(pods: readonly string[]): number[] {
    const taken = new Set<number>();
    // Yuva yalnız ADA bağlı: bir kaynak cluster'ı verip öteki vermese de renk aynı kalır.
    const out = pods.map(key => {
      const p = podName(key);
      if (!this.slots.has(p)) this.slots.set(p, this.slots.size % HIGHLIGHT_SLOT);
      const s = this.slots.get(p)!;
      if (taken.has(s)) return -1;
      taken.add(s);
      return s;
    });
    return out.map(s => {
      if (s >= 0) return s;
      let k = 0;
      while (taken.has(k) && k < HIGHLIGHT_SLOT - 1) k++;
      taken.add(k);
      return k;
    });
  }
}

interface FocusApi { focus: PodFocus; pinned: string; togglePin: (pod: string) => void; unpin: () => void }
const Ctx = createContext<FocusApi | null>(null);

function useFocusApi(): FocusApi {
  const [focus] = useState(() => new PodFocus());
  const [{ rtpod }, set] = useUrlParams(PIN_SPEC);
  useEffect(() => { focus.setPinned(rtpod || null); }, [focus, rtpod]);
  const unpin = useCallback(() => { focus.setPinned(null); set({ rtpod: '' }); }, [focus, set]);
  const togglePin = useCallback((pod: string) => {
    const next = focus.pinned === pod ? null : pod;
    focus.setPinned(next);
    set({ rtpod: next ?? '' });
  }, [focus, set]);
  return useMemo(() => ({ focus, pinned: rtpod, togglePin, unpin }), [focus, rtpod, togglePin, unpin]);
}

export function RuntimeFocusProvider({ children }: { children: ReactNode }) {
  const api = useFocusApi();
  useEscLayer(!!api.pinned, api.unpin);
  return <Ctx.Provider value={api}>{children}</Ctx.Provider>;
}

/** Bölümün ortak odağı; sağlayıcı yoksa kartın kendi odağı. */
export function useRuntimeFocus(): FocusApi {
  const own = useFocusApi();
  return useContext(Ctx) ?? own;
}

/** İmleç her kıpırdadığında yeniden çizilecek küçük parça için abonelik. */
export function useFocusTick(focus: PodFocus): number {
  return useSyncExternalStore(focus.subscribe, focus.snapshot, focus.snapshot);
}
