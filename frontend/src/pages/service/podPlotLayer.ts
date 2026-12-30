// podPlotLayer — pod kartının uPlot üstündeki etkileşim katmanı (2026-12-30). Grafik motoru
// CorePanel'dir; burada yalnız (1) imlece en yakın pod, (2) öne çıkan pod'un üst katman çizgisi
// ve noktası, (3) klavye var. Öne çıkan çizgi ayrı bir saydam canvas'ta: imleç kıpırdayınca
// 55 serili grafik yeniden çizilmez.
import type uPlot from 'uplot';
import { nearestIndex, valueNear } from './podLines';
import type { PodFocus } from './runtimePodFocus';

export interface PlotPod { key: string; /** u.data sütunu. */ col: number }
export interface PodPlotView {
  pods: readonly PlotPod[];
  /** Öne çıkacak pod (sabitlenen ya da imleçteki); bu grafikte yoksa null. */
  active: () => string | null;
  /** Sabitlenen pod bu grafikte varsa sabitin kendisi; tık onu bırakır. */
  pinned: () => string | null;
  colorOf: (key: string) => string;
  dotFill: () => string;
  ariaLabel: string;
  onPin: (key: string) => void;
}

export interface PodPlot {
  /** İmlecin kovası; imleç yoksa null. */
  index: () => number | null;
  timeMs: (idx: number) => number | null;
  value: (col: number, idx: number) => number | null;
  /** Basıldığı andaki pod (tık 250 ms sonra işlenir; imleç o arada kayabilir). */
  pressed: () => string | null;
  detach: () => void;
}

export function attachPodPlot(u: uPlot, focus: PodFocus, view: () => PodPlotView): PodPlot {
  const canvas = document.createElement('canvas');
  canvas.className = 'rtp-layer';
  canvas.setAttribute('aria-hidden', 'true');
  u.over.appendChild(canvas);
  const me = {};
  let pressedPod: string | null = null;

  const cursorIdx = () => (u.cursor.left != null && u.cursor.left >= 0 && u.cursor.idx != null ? u.cursor.idx : null);
  const yAt = (col: number, idx: number) => {
    const v = valueNear(u.data[col] as (number | null)[] | undefined, idx);
    return v == null ? null : u.valToPos(v, 'y');
  };

  const draw = () => {
    const w = u.over.clientWidth, h = u.over.clientHeight;
    const dpr = window.devicePixelRatio || 1;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
    }
    const c = canvas.getContext('2d');
    if (!c) return;
    c.setTransform(dpr, 0, 0, dpr, 0, 0);
    c.clearRect(0, 0, w, h);
    const v = view();
    const key = v.active();
    const pod = key == null ? undefined : v.pods.find(p => p.key === key);
    if (!pod) return;
    const xs = u.data[0] as number[];
    const ys = u.data[pod.col] as (number | null)[];
    c.lineWidth = 3;
    c.lineJoin = 'round';
    c.strokeStyle = v.colorOf(pod.key);
    c.beginPath();
    let pen = false;
    for (let i = 0; i < xs.length; i++) {
      const y = ys[i];
      if (y == null) { pen = false; continue; }
      const px = u.valToPos(xs[i], 'x'), py = u.valToPos(y, 'y');
      if (pen) c.lineTo(px, py); else c.moveTo(px, py);
      pen = true;
    }
    c.stroke();
    const idx = cursorIdx();
    const y = idx == null ? null : yAt(pod.col, idx);
    if (idx == null || y == null) return;
    c.beginPath();
    c.arc(u.valToPos(xs[idx], 'x'), y, 4, 0, Math.PI * 2);
    c.fillStyle = v.dotFill();
    c.fill();
    c.lineWidth = 2;
    c.stroke();
  };

  const nearest = (idx: number, top: number): string | null => {
    const pods = view().pods;
    const i = nearestIndex(pods.map(p => yAt(p.col, idx)), top);
    return i < 0 ? null : pods[i].key;
  };

  const onCursor = () => {
    const idx = cursorIdx();
    // uPlot cursor.event yalnız imlecin gerçekten üstünde olduğu grafikte dolu.
    if ((u.cursor as { event?: unknown }).event != null && idx != null) focus.point(me, nearest(idx, u.cursor.top ?? 0));
    else if (idx == null) focus.leave(me);
    else focus.touch();
  };

  const go = (idx: number, key: string) => {
    const pod = view().pods.find(p => p.key === key);
    const xs = u.data[0] as number[];
    if (!pod || xs[idx] == null) return;
    focus.point(me, key);
    u.setCursor({ left: u.valToPos(xs[idx], 'x'), top: yAt(pod.col, idx) ?? 0 });
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.target !== u.root) return;
    const last = (u.data[0]?.length ?? 0) - 1;
    const pods = view().pods;
    if (last < 0 || pods.length === 0) return;
    const idx = cursorIdx() ?? last;
    const cur = view().active() ?? pods[0].key;
    if (e.key === 'ArrowLeft') go(Math.max(0, idx - 1), cur);
    else if (e.key === 'ArrowRight') go(Math.min(last, idx + 1), cur);
    else if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      const order = pods
        .map(p => ({ key: p.key, v: valueNear(u.data[p.col] as (number | null)[], idx) }))
        .filter((p): p is { key: string; v: number } => p.v != null)
        .sort((a, b) => b.v - a.v);
      const at = order.findIndex(p => p.key === cur);
      const next = order[Math.min(order.length - 1, Math.max(0, at + (e.key === 'ArrowUp' ? -1 : 1)))];
      if (next) go(idx, next.key);
    } else if (e.key === 'Enter') view().onPin(cur);
    else return;
    e.preventDefault();
  };
  const onBlur = () => { u.setCursor({ left: -10, top: -10 }); focus.leave(me); };
  // Basılan yerin pod'u olayın kendi konumundan: dokunmada pointerdown, imleci taşıyan
  // taklit mousemove'dan ÖNCE gelir; focus.hover o an boş ya da önceki dokunuşundur.
  const onDown = (e: PointerEvent) => {
    const box = u.over.getBoundingClientRect();
    pressedPod = view().pinned() ?? nearest(u.posToIdx(e.clientX - box.left), e.clientY - box.top);
  };

  u.hooks.setCursor = [...(u.hooks.setCursor ?? []), onCursor];
  u.hooks.draw = [...(u.hooks.draw ?? []), draw];
  u.over.addEventListener('pointerdown', onDown);
  u.root.tabIndex = 0;
  u.root.setAttribute('role', 'group');
  u.root.setAttribute('aria-label', view().ariaLabel);
  u.root.addEventListener('keydown', onKey);
  u.root.addEventListener('blur', onBlur);
  const off = focus.subscribe(draw);
  draw();

  return {
    index: cursorIdx,
    timeMs: idx => (u.data[0] as number[])[idx] ?? null,
    value: (col, idx) => valueNear(u.data[col] as (number | null)[] | undefined, idx),
    pressed: () => pressedPod,
    detach: () => {
      off();
      u.hooks.setCursor = u.hooks.setCursor?.filter(fn => fn !== onCursor);
      u.hooks.draw = u.hooks.draw?.filter(fn => fn !== draw);
      u.over.removeEventListener('pointerdown', onDown);
      u.root.removeEventListener('keydown', onKey);
      u.root.removeEventListener('blur', onBlur);
      canvas.remove();
      focus.leave(me);
    },
  };
}
