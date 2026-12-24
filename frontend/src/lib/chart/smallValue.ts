// smallValue — eksen ondalığına yuvarlanınca kaybolan küçük değer (v0.10.2696). Lejant ve ipucu eksenin
// ondalığını kullanır (v0.9.1368); 0–2 çekirdeklik eksende 0,04 çekirdek "0 cores" okunuyordu. Yuvarlama
// değeri %10'dan fazla değiştiriyorsa işlemcinin kendi ondalığı yazılır, gerisi eksenle aynı kalır.
export interface DisplayText { text: string; suffix?: string }

export function keepSmall(axis: DisplayText, auto: () => DisplayText, axisDecimals: number): DisplayText {
  if (axisDecimals <= 0) return axis;
  const own = auto();
  if (own.suffix !== axis.suffix) return axis;
  const a = Number(axis.text), b = Number(own.text);
  if (!Number.isFinite(a) || !Number.isFinite(b) || b === 0) return axis;
  return Math.abs(a - b) > Math.abs(b) * 0.1 ? own : axis;
}
