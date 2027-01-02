// traceCallChain — CoSRE trace kartı "Ne oldu" bölümünün durak çizgisi (operatör onaylı,
// docs/frontend/mockups/cosre-cagri-zinciri-once-sonra.html "Sonra"). SAF: satırlar → duraklar, çağrılar, kollar.
//
// Zincir satırları TEK bir ata → çocuk yoludur (Go buildTraceFlow): her satır öncekinin altındadır, aralarında
// kol olmaz. Bağlantı yalnız veride varsa çizilir:
//   - satırın çağıranı son durak ise aynı duraktan sürer (servis bir kez yazılır);
//   - çağıran daha önce geçen bir duraksa satır önceki adımın İÇİNDEDİR (SDK istemcisi altında HTTP istemcisi);
//   - çağıran hiç geçmediyse yeni durak, kesik çizgi.
// Çağrılanı boş ya da çağıranla aynı olan satır servisin kendi adımıdır: yeni durak açmaz. Sunucu, üst span'i aynı
// serviste olan SERVER / CONSUMER satırında çağıranı boş bırakır; o da servisin kendi adımıdır.
// Zincirde olmayan en yavaş adım sona eklenir; yeri yalnız kesinse çizilir (place), değilse "apart".
// Hatalı kollar (Go flowArms) ondan sonra gelir; ayrıldıkları durağı sunucu söyler, tahmin edilmez. Aynı duraktan
// ayrılan kollar yan çizgiyi paylaşır; başka duraktan ayrılanın yerini yalnız başlığı söyler.
import type { TraceEvidenceFlow } from './types';

export interface ChainSeg { bad: boolean; dash?: boolean }
/** Soldaki çizginin parçaları; yoksa çizilmez. */
export interface ChainRail { in?: ChainSeg; out?: ChainSeg; fork?: ChainSeg; join?: ChainSeg; side?: ChainSeg }
export interface ChainStop { t: 'stop'; name: string; row?: number; bad: boolean; gap: boolean; rail: ChainRail }
export interface ChainCall { t: 'call'; row: number; inner: boolean; bad: boolean; rail: ChainRail }
export interface ChainSkip { t: 'skip'; n: number; rail: ChainRail }
/** `row` satırının çıktığı durağın öteki çağrıları; durak adının hemen altında. */
export interface ChainOthers { t: 'others'; row: number; rail: ChainRail }
export type ChainLeaf = ChainStop | ChainCall | ChainSkip | ChainOthers;
/** Hatalı kol; `at` = ayrıldığı duraktan çıkan satırın indeksi, -1 = durak çizgide yok. */
export interface ChainArmIn { row: TraceEvidenceFlow; at: number }
/** branch = ayrı kol (linked: çizgisi çekilir) · inside = `inside` numaralı adımın içi · apart = yeri veriden kesin değil. */
export interface ChainArm { t: 'arm'; kind: 'branch' | 'inside' | 'apart'; inside?: number; from: string; linked: boolean; bad: boolean; items: ChainLeaf[]; rail: ChainRail }
export type ChainItem = ChainLeaf | ChainArm;

const isBad = (r: TraceEvidenceFlow) => r.failed || !!r.errOrigin;

/**
 * `client` = adı olmayan çağıranın yazısı ("istemci"); `slowLast` = son satır zincirde olmayan en yavaş adım.
 * Kolların satır indeksi rows.length'ten sürer.
 */
export function traceCallChain(rows: readonly TraceEvidenceFlow[], client: string, slowLast = false, arms: readonly ChainArmIn[] = []): ChainItem[] {
  const trunk: ChainItem[] = [];
  let group: ChainItem[] = trunk; // ana hat ya da süren kol
  let tail: ChainLeaf | null = null; // çizginin süreceği son öğe
  let at: string | null = null; // son durağın servisi ("" = adı bilinmeyen çağıran)
  let atStop: ChainStop | null = null; // `at`ın kendisi
  let spine: ChainStop | undefined; // yan çizginin indiği durak
  const linked: ChainArm[] = []; // yan çizgiye bağlanan kollar
  const exits: (ChainStop | null)[] = []; // satır → çıktığı durak
  const seen = new Map<string, ChainStop[]>();

  const stop = (svc: string, row?: number, bad = false, gap = false): ChainStop => {
    const s: ChainStop = { t: 'stop', name: svc || client, row, bad, gap, rail: {} };
    if (svc) seen.set(svc, [...(seen.get(svc) ?? []), s]);
    group.push(s);
    tail = s;
    at = svc;
    atStop = s;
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

  const openArm = (a: Pick<ChainArm, 'kind' | 'inside' | 'from' | 'linked' | 'bad'>): ChainArm => {
    const arm: ChainArm = { t: 'arm', ...a, items: [], rail: {} };
    trunk.push(arm);
    group = arm.items;
    tail = null;
    return arm;
  };
  const capped = rows.some(r => !!r.skip);
  // Ek satırın yeri. Atlanan satır varsa onlardan biri olabilir. Aynı servisin önceki çağrılarından birinin içinde
  // de olabilir; hepsinden uzunsa olamaz.
  const place = (r: TraceEvidenceFlow, before: readonly TraceEvidenceFlow[]): 'next' | 'branch' | 'apart' => {
    if (capped || !r.from || !seen.has(r.from)) return 'apart';
    const same = before.at(-1)!.from === r.from;
    if (r.from === at && (group === trunk || !same)) return 'next';
    const nested = same || trunk.some(x => x.t === 'arm');
    return !nested || before.every(x => x.from !== r.from || x.durMs < r.durMs) ? 'branch' : 'apart';
  };

  rows.forEach((r, i) => {
    const to = r.to ?? '';
    const from = r.from || (i > 0 && to && (r.skip || seen.has(to)) ? to : '');
    const bad = isBad(r);
    const past = from ? seen.get(from) : undefined;
    const spot = slowLast && i > 0 && i === rows.length - 1 ? place(r, rows.slice(0, i)) : null;
    let joined = false; // çağrı yan çizgiden geliyor (kolun ilk satırı)
    if (!tail) {
      if (r.skip) skip(r.skip, false);
      stop(from);
    } else if (spot === 'apart') {
      openArm({ kind: 'apart', from: from || client, linked: false, bad });
    } else if (spot === 'branch') {
      const origin = past![0];
      joined = past!.length === 1 && trunk.includes(origin);
      const arm = openArm({ kind: 'branch', from, linked: joined, bad });
      if (joined) {
        spine = origin;
        linked.push(arm);
      }
    } else if (from && from === at) {
      if (r.skip) skip(r.skip, true);
    } else if (past) {
      group = trunk;
      if (r.skip) skip(r.skip, false);
      openArm({ kind: 'inside', inside: i, from, linked: false, bad });
    } else {
      if (r.skip) skip(r.skip, true);
      (tail as ChainLeaf).rail.out = { bad: false, dash: true };
      stop(from, undefined, false, !r.skip).rail.in = { bad: false, dash: true };
    }

    exits.push(from === at ? atStop : null);
    const inner = !to || to === from;
    const call: ChainCall = { t: 'call', row: i, inner, bad, rail: {} };
    const before = tail as ChainLeaf | null;
    if (before && !before.rail.out) before.rail.out = { bad };
    if (!joined) call.rail.in = { bad };
    else if (inner) call.rail.join = { bad };
    group.push(call);
    tail = call;
    if (inner) {
      if (from !== at) atStop = null; // önceki adımın içi: çizgide kendi durağı yok
      at = from;
    } else {
      if (!joined) call.rail.out = { bad };
      stop(to, i, bad).rail[joined ? 'join' : 'in'] = { bad };
    }
  });

  arms.forEach(({ row: r, at: k }, i) => {
    const origin = exits[k] ?? null;
    const arm = openArm({ kind: origin ? 'branch' : 'apart', from: r.from || client, linked: false, bad: true });
    if (origin && trunk.includes(origin) && (!spine || spine === origin)) {
      spine = origin;
      arm.linked = true;
      linked.push(arm);
    }
    const bad: ChainSeg = { bad: true };
    const inner = !r.to || r.to === r.from;
    const call: ChainCall = { t: 'call', row: rows.length + i, inner, bad: true, rail: {} };
    group.push(call);
    if (inner) call.rail[arm.linked ? 'join' : 'in'] = bad;
    else {
      if (!arm.linked) call.rail = { in: bad, out: bad };
      stop(r.to!, rows.length + i, true).rail[arm.linked ? 'join' : 'in'] = bad;
    }
  });

  rows.forEach((r, i) => {
    const s = r.others && exits[i];
    if (!s) return;
    const box = trunk.includes(s) ? trunk : trunk.flatMap(x => (x.t === 'arm' && x.items.includes(s) ? [x.items as ChainItem[]] : []))[0];
    box.splice(box.indexOf(s) + 1, 0, { t: 'others', row: i, rail: { in: s.rail.out, out: s.rail.out } });
  });
  if (spine) drawSide(trunk, spine, linked);
  return trunk;
}

/** Kol çizgisi: ayrılan duraktan son bağlı kolun ilk durağına dek kesintisiz iner; aşağıda hatalı kol varsa kırmızı. */
function drawSide(trunk: ChainItem[], spine: ChainStop, linked: readonly ChainArm[]) {
  const left = [...linked];
  const side = (): ChainSeg | undefined => (left.length ? { bad: left.some(a => a.bad) } : undefined);
  spine.rail.fork = side();
  for (const it of trunk.slice(trunk.indexOf(spine) + 1)) {
    if (!left.length) return;
    it.rail.side = side();
    if (it.t !== 'arm') continue;
    for (const leaf of it.items) {
      if (it === left[0] && leaf.rail.join) left.shift();
      const s = side();
      if (s) leaf.rail.side = s;
    }
  }
}
