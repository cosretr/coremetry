// trSuffix — Türkçe sayıya iyelik / bulunma eki (Clusters S4, v0.10.2169).
//
// Düz durum cümleleri sayıyla kurulur ("8 cluster: 6 sağlıklı, 1'inde kritik
// alarm var, 1'i yanıt vermiyor"). Ek, rakamın OKUNUŞUNA göre değişir:
// 1'i · 2'si · 3'ü · 6'sı · 9'u · 10'u · 40'ı — sabit "'i" yazmak "3'i",
// "6'i" üretir. Kural: sayının son SÖYLENEN sözcüğü (son sıfır olmayan
// basamak; hepsi sıfırsa onluk / yüz / bin / milyon / milyar) ünlü uyumunu
// ve kaynaştırma "s"sini belirler. Yalnız tam sayılar (kesir kırpılır).

// bir, iki, üç, dört, beş, altı, yedi, sekiz, dokuz
const DIGIT = ['', 'i', 'si', 'ü', 'ü', 'i', 'sı', 'si', 'i', 'u'] as const;
// on, yirmi, otuz, kırk, elli, altmış, yetmiş, seksen, doksan
const TENS = ['', 'u', 'si', 'u', 'ı', 'si', 'ı', 'i', 'i', 'ı'] as const;

/** İyelik ekinin kendisi (kesme işareti hariç): 3 → "ü", 6 → "sı". */
function possSuffix(n: number): string {
  const v = Math.abs(Math.trunc(n));
  if (v === 0) return 'ı'; // sıfır
  if (v % 10) return DIGIT[v % 10];
  if (v % 100) return TENS[(v % 100) / 10];
  if (v % 1000) return 'ü'; // yüz
  if (v % 1_000_000) return 'i'; // bin
  if (v % 1_000_000_000) return 'u'; // milyon
  return 'ı'; // milyar
}

/** "3'ü", "6'sı", "10'u" — "N tanesi" anlamında iyelik. */
export function trPoss(n: number): string {
  return `${Math.trunc(n)}'${possSuffix(n)}`;
}

/** "3'ünde", "6'sında", "10'unda" — iyelik + bulunma. */
export function trPossLoc(n: number): string {
  const p = possSuffix(n);
  const back = p.endsWith('ı') || p.endsWith('u'); // kalın ünlü → -da
  return `${Math.trunc(n)}'${p}n${back ? 'da' : 'de'}`;
}

/** "6'sının", "2'sinin", "9'unun" — iyelik + tamlayan ("6'sının kendi sorunu var"). */
export function trPossGen(n: number): string {
  const p = possSuffix(n);
  return `${Math.trunc(n)}'${p}n${p[p.length - 1]}n`;
}

/** Biçimli sayıya iyelik eki: "15,4" → "15,4'ü", "0,25" → "0,25'i". Kesirde son
 *  söylenen sözcük virgülden sonraki sayıdır ("sıfır virgül yirmi beş"). */
export function trPossNum(shown: string): string {
  const [whole, frac] = shown.split(',');
  const digits = (frac ?? '').replace(/\D/g, '');
  return `${shown}'${possSuffix(Number(digits || whole.replace(/\D/g, '')))}`;
}

// -den'in ünsüzü düşünce bulunma eki kalır (altı'dan → altı'da, beş'ten → beş'te).
const ONES_LOC = ['da', 'de', 'de', 'te', 'te', 'te', 'da', 'de', 'de', 'da'] as const;
const TENS_LOC = ['', 'da', 'de', 'da', 'ta', 'de'] as const;

/** Saatin bulunma hâli: "12:06" → "12:06'da", "17:45" → "17:45'te", "06:00" → "06:00'da". */
export function trClockLoc(clock: string): string {
  const m = /(\d{2}):(\d{2})$/.exec(clock);
  if (!m) return clock;
  const n = Number(m[2]) || Number(m[1]);
  return `${clock}'${n % 10 || n === 0 ? ONES_LOC[n % 10] : TENS_LOC[n / 10]}`;
}

/** Sayının okunan son sözcüğünün eki; ondalıkta virgülden sonrası okunur ("2,5" → beş). */
function lastSpoken(n: number): string {
  const [int, frac] = String(Math.abs(n)).split('.');
  return possSuffix(Number(frac ?? int));
}

/** Belirtme eki: 5 → "i", 2 → "yi", 6 → "yı" ("%5'i aşarsa"). */
export function trAccSuffix(n: number): string {
  return lastSpoken(n).replace('s', 'y');
}

/** Tamlayan eki: 5 → "in", 2 → "nin", 6 → "nın" ("%5'in altına"). */
export function trGenSuffix(n: number): string {
  const p = lastSpoken(n);
  return p.startsWith('s') ? `n${p.slice(1)}n` : `${p}n`;
}
