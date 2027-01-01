// startBars — başlangıcından sağa çizilen çubukların (Traces şeridi) SAF
// yardımcıları, 2027-01-01. Çubuk kendi [başlangıç, başlangıç + adım)
// aralığının içinde durur; imleç de o aralığa göre okunur (en yakın başlangıca
// değil — kovanın sağ yarısı bir sonrakini gösterirdi).
// Çubuk serisi seyrek: yalnız çubuk başı indekslerinde değer, arada undefined.

type Cells = ReadonlyArray<number | null | undefined>;

/** x'i içeren çubuğun indeksi (x ilk çubuktan önceyse ilk çubuk; çubuk yoksa null). */
export function startBarIdx(xs: ReadonlyArray<number>, bar: Cells, x: number): number | null {
  let hit: number | null = null;
  for (let i = 0; i < xs.length; i++) {
    if (bar[i] === undefined) continue;
    if (hit !== null && xs[i] > x) break;
    hit = i;
  }
  return hit;
}

/** Aynı çubuğun içinde x'e en yakın DOLU çizgi örneği; yoksa null (komşu çubuğun süresi okunmaz). */
export function startBarLineIdx(xs: ReadonlyArray<number>, bar: Cells, line: Cells, x: number): number | null {
  const from = startBarIdx(xs, bar, x);
  if (from === null) return null;
  let best: number | null = null;
  for (let i = from; i < xs.length && (i === from || bar[i] === undefined); i++) {
    if (line[i] == null) continue;
    if (best === null || Math.abs(xs[i] - x) < Math.abs(xs[best] - x)) best = i;
  }
  return best;
}

export interface PartialBar { startSec: number; filledSec: number }

/** Henüz dolmamış son çubuk: aralığı pencerenin sonunda ve ŞİMDİ'den sonra bitiyor. Geçmiş pencerede yok. */
export function partialBar(barStepSec: number, windowToSec: number, nowSec: number): PartialBar | null {
  if (!(barStepSec > 0)) return null;
  const to = Math.min(windowToSec, nowSec);
  const startSec = Math.floor(to / barStepSec) * barStepSec;
  const filledSec = Math.round(to - startSec);
  if (filledSec <= 0 || startSec + barStepSec <= nowSec) return null;
  return { startSec, filledSec };
}

/** Çubuğun opaklık eki (#rrggbb'nin sonuna): imlecin altındaki çubuk tam renk, diğerleri
 *  soluk; imleç yokken yalnız dolmamış çubuk soluk ('73' ≈ %45, düşüş gibi okunmasın). */
export function startBarAlpha(x: number, hoverSec: number | null, partialSec: number | null): '' | '73' | '66' {
  if (hoverSec !== null) return x === hoverSec ? '' : '66';
  return x === partialSec ? '73' : '';
}
