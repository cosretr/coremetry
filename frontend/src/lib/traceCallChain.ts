// traceCallChain — CoSRE trace kartı "Ne oldu" bölümünün durak çizgisi (operatör onaylı,
// docs/frontend/mockups/cosre-cagri-zinciri-once-sonra.html "Sonra"). SAF: satırlar → duraklar, çağrılar, kollar.
//
// Bağlantı yalnız veride varsa çizilir:
//   - satırın çağıranı son durak ise aynı duraktan sürer (servis bir kez yazılır);
//   - çağıran daha önce geçen bir duraksa "Ayrı kol"; çizgisi yalnız o ad ana hatta TEK duraksa çekilir
//     (ad iki kez geçiyorsa hangisi olduğu bilinmez; kol adıyla yazılır, çizgisiz);
//   - çağıran hiç geçmediyse ya da boşsa yeni durak, kesik çizgi.
// Çağrılanı boş ya da çağıranla aynı olan satır servisin kendi adımıdır: yeni durak açmaz.
import type { TraceEvidenceFlow } from './types';

export interface ChainSeg { bad: boolean; dash?: boolean }
/** Soldaki çizginin parçaları; yoksa çizilmez. */
export interface ChainRail { in?: ChainSeg; out?: ChainSeg; fork?: ChainSeg; join?: ChainSeg; side?: ChainSeg }
export interface ChainStop { t: 'stop'; name: string; row?: number; bad: boolean; gap: boolean; rail: ChainRail }
export interface ChainCall { t: 'call'; row: number; inner: boolean; bad: boolean; rail: ChainRail }
export interface ChainSkip { t: 'skip'; n: number; rail: ChainRail }
export type ChainLeaf = ChainStop | ChainCall | ChainSkip;
export interface ChainArm { t: 'arm'; from: string; linked: boolean; bad: boolean; items: ChainLeaf[]; rail: ChainRail }
export type ChainItem = ChainLeaf | ChainArm;

const isBad = (r: TraceEvidenceFlow) => r.failed || !!r.errOrigin;

/** `client` = adı olmayan çağıranın yazısı ("istemci"). */
export function traceCallChain(rows: readonly TraceEvidenceFlow[], client: string): ChainItem[] {
  const trunk: ChainItem[] = [];
  let group: ChainItem[] = trunk; // ana hat ya da süren kol
  let tail: ChainLeaf | null = null; // çizginin süreceği son öğe
  let at: string | null = null; // son durağın servisi ("" = adı bilinmeyen çağıran)
  let spine: ChainStop | null = null; // kolların ayrıldığı tek durak
  const seen = new Map<string, ChainStop[]>();

  const stop = (svc: string, row?: number, bad = false, gap = false): ChainStop => {
    const s: ChainStop = { t: 'stop', name: svc || client, row, bad, gap, rail: {} };
    if (svc) seen.set(svc, [...(seen.get(svc) ?? []), s]);
    group.push(s);
    tail = s;
    at = svc;
    return s;
  };
  const skip = (n: number, joined: boolean) => {
    const s: ChainSkip = { t: 'skip', n, rail: {} };
    if (joined && tail) {
      tail.rail.out = { bad: false, dash: true };
      s.rail = { in: { bad: false, dash: true }, out: { bad: false, dash: true } };
      tail = s;
    }
    group.push(s);
  };

  rows.forEach((r, i) => {
    const from = r.from ?? '';
    const bad = isBad(r);
    const past = from ? seen.get(from) : undefined;
    let joined = false; // çağrı yan çizgiden geliyor (kolun ilk satırı)
    if (!tail) {
      if (r.skip) skip(r.skip, false);
      stop(from);
    } else if (from && from === at) {
      if (r.skip) skip(r.skip, true);
    } else if (past) {
      group = trunk;
      if (r.skip) skip(r.skip, false);
      const origin = past[0];
      const linked = past.length === 1 && trunk.includes(origin) && (!spine || spine === origin);
      if (linked) spine = origin;
      const arm: ChainArm = { t: 'arm', from, linked, bad, items: [], rail: {} };
      trunk.push(arm);
      group = arm.items;
      tail = null;
      joined = linked;
    } else {
      if (r.skip) skip(r.skip, true);
      (tail as ChainLeaf).rail.out = { bad: false, dash: true };
      stop(from, undefined, false, !r.skip).rail.in = { bad: false, dash: true };
    }

    const inner = !r.to || r.to === from;
    const call: ChainCall = { t: 'call', row: i, inner, bad, rail: {} };
    const before = tail as ChainLeaf | null;
    if (before && !before.rail.out) before.rail.out = { bad };
    if (!joined) call.rail.in = { bad };
    else if (inner) call.rail.join = { bad };
    group.push(call);
    tail = call;
    if (inner) {
      at = from;
    } else {
      if (!joined) call.rail.out = { bad };
      stop(r.to!, i, bad).rail[joined ? 'join' : 'in'] = { bad };
    }
  });

  drawSide(trunk, spine);
  return trunk;
}

/** Kol çizgisi: ayrılan duraktan son bağlı kolun ilk durağına dek kesintisiz iner. */
function drawSide(trunk: ChainItem[], spine: ChainStop | null) {
  if (!spine) return;
  const arms = trunk.filter((x): x is ChainArm => x.t === 'arm' && x.linked);
  const left = (from: number): ChainSeg => ({ bad: arms.slice(from).some(a => a.bad) });
  spine.rail.fork = left(0);
  let done = 0; // bağlanan kol sayısı
  for (const it of trunk.slice(trunk.indexOf(spine) + 1)) {
    if (done >= arms.length) return;
    it.rail.side = left(done);
    if (it.t !== 'arm') continue;
    for (const leaf of it.items) {
      if (leaf.rail.join) done++;
      if (done < arms.length) leaf.rail.side = left(done);
    }
  }
}
