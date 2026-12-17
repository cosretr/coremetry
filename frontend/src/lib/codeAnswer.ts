// codeAnswer — "Kodu da incele" cevabının kod parçaları (Go copilot/code_answer.go
// ikizi; operatör, 2026-12-17: kod bloğu + önerilen düzeltme gösterilsin).
// Çitli bloklar bölüm ayrıştırmasından ÖNCE metinden kaldırılır ki kodun içindeki
// bir satır başlık sanılmasın. Saf modül.

export interface CodeBlockText { lang: string; lines: string[] }

/** "Önerilen düzeltme:" başlığı (satır başında; kalın / madde işareti toleranslı). */
export const FIX_HEAD = String.raw`önerilen[ \t]+düzeltme`;

// eslint-disable-next-line no-control-regex -- yer tutucu jeton NUL ile ayrılır (cevap metninde olamaz)
const TOKEN = /\u0000F(\d+)\u0000/g;
const isFence = (l: string) => l.trimStart().startsWith('```');

/** Çitli bloklar kendi satırında jetona döner; kapanmamış çit metnin sonuna kadardır (akış). */
export function liftFences(s: string): { text: string; blocks: CodeBlockText[] } {
  if (!s.includes('```')) return { text: s, blocks: [] };
  const src = s.split('\n');
  const out: string[] = [];
  const blocks: CodeBlockText[] = [];
  for (let i = 0; i < src.length; i++) {
    if (!isFence(src[i])) { out.push(src[i]); continue; }
    let j = i + 1;
    while (j < src.length && !isFence(src[j])) j++;
    out.push(`\u0000F${blocks.length}\u0000`);
    blocks.push({ lang: src[i].trimStart().slice(3).trim(), lines: src.slice(i + 1, j) });
    i = j;
  }
  return { text: out.join('\n'), blocks };
}

/** Bölüm metni → düzyazı (jetonsuz) + ilk dolu kod bloğu. */
export function splitFences(part: string, blocks: CodeBlockText[]): { prose: string; block: CodeBlockText | null } {
  let block: CodeBlockText | null = null;
  for (const m of part.matchAll(TOKEN)) {
    const b = blocks[Number(m[1])];
    if (!block && b?.lines.some(l => l.trim())) block = b;
  }
  return { prose: part.replace(TOKEN, ''), block };
}

/** Kod bölümü dışındaki jeton düz metin olarak geri döner (bilgi atılmaz). */
export function unliftFlat(s: string, blocks: CodeBlockText[]): string {
  return blocks.length ? s.replace(TOKEN, (_, n: string) => (blocks[Number(n)]?.lines ?? []).join(' ').replace(/\s+/g, ' ').trim()) : s;
}
