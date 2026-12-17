// explainAnatomy.ts — v0.10.165: CoSRE cevap kartının SABİT anatomisi için
// saf çözümleyiciler (etüt seçenek A «Yapılandırılmış kart», dilim 1):
//   - verdictLine: «**Kök Neden ve Sonraki Adım**» (trace/exception,
//     prompts.go:84/249) ya da düz `Olası neden: …` (problem, prompts.go:172;
//     kalın DEĞİL) bölümünün ilk cümlesi = Karar satırı; bölüm o cümleden
//     ibaretse Karar ÇİZİLMEZ (yargıç must-fix: kopya). span/incident/
//     anomaly/service-health cevapları başlıksız ("no headers") → Karar yok,
//     bilinçli. v0.10.1065 — v0.10.948/972 inceleme cevabının şekli (**Bulgu**
//     başlığı, «Kök neden» + "Güven:" satırı) ve "Kaynak durumu" dipnotunun
//     ayrılması (splitSourceFooter) erişilemeyen inceleme hattıyla silindi.
//   - dropVerdictSentence: Karar çizilince AYNI cümle gövdeden düşer (madde
//     kalanını korur) — çift basım yok (inceleme #3).
//   - hoistCodeQuotes: gövdedeki OLUKLU kod alıntıları (N| önekli ya da
//     `// yol:a-b` başlıklı çitler) Kanıt'ın hemen altına taşınır; yerinde
//     «↑ kod alıntısı yukarıda» işareti kalır ki «aşağıdaki blok» gibi
//     göndermeler boşa düşmesin (#6); stack çitleri (oluksuz) «Stacktrace
//     Detayı»nda kalır.
// Sözleşme explainAnatomy.test.ts'te pinli. Akış SÜRERKEN çağrılmaz
// (yarım çit titremesin) — CopilotExplain yalnız bitmiş metne uygular.
import { hasGutter, parseFileHeader, stripMarker } from '@/lib/codeQuote';
import { dedent } from '@/components/Markdown';

// Kalın başlık (trace/exception) YA DA satır başı düz `Olası neden:` (problem).
// v0.10.1543 (operatör: gemma4 cevabında Karar kutusu yoktu, qwen'de vardı) —
// gemma başlığı markdown başlığı yazar (`### Kök Neden ve Sonraki Adım`);
// o biçim de tanınır, iki model aynı kartı alır.
const VERDICT_HDR = /(?:\*\*\s*(?:kök\s*neden[^*]*|olası\s*neden[^*]*|root\s*cause[^*]*)\*\*\s*:?\s*|^[ \t]*#{1,6}[ \t]+(?:\*\*)?\s*(?:kök\s*neden|olası\s*neden|root\s*cause)[^\n]*|^[ \t]*(?:kök\s*neden|olası\s*neden|root\s*cause)\s*:\s*)/im;

function stripInline(s: string): string {
  return s.replace(/\*\*([^*]+)\*\*/g, '$1').replace(/`([^`]+)`/g, '$1').replace(/^\s*[-*]\s+/, '').trim();
}

// Cümle sonu: [.!?] + boşluk + BÜYÜK harf / rakam / `kod` ya da metin sonu —
// «246. satırda» gibi sıra sayısı noktaları cümleyi bölmez; «2 span
// etkilendi.» ve «`orderId` boş.» gibi cevap-tipik cümle başları böler (#9).
function firstSentence(p: string): string {
  const m = p.match(/^(.+?[.!?])(?=\s+[A-ZÇĞİÖŞÜ0-9`]|\s*$)/);
  return (m ? m[1] : p).trim();
}

/** Karar cümlesinin başladığı konum (başlıktan sonrası); başlık yoksa null. */
function verdictStart(text: string): number | null {
  const m = text.match(VERDICT_HDR);
  if (!m || m.index === undefined) return null;
  return m.index + m[0].length;
}

/** Karar satırı; yoksa ya da bölüm tek cümleyse null. ≤ 220 karakter. */
export function verdictLine(text: string | null | undefined): string | null {
  if (!text) return null;
  const start = verdictStart(text);
  if (start === null) return null;
  const after = text.slice(start);
  // bölümün ilk paragrafı: boş satıra ya da bir sonraki **başlığa** kadar
  const para = after.split(/\n\s*\n|\n(?=\s*\*\*)/)[0] ?? '';
  const lines = para.split('\n').map(stripInline).filter(Boolean);
  if (lines.length === 0) return null;
  const sentence = firstSentence(lines[0]);
  if (!sentence) return null;
  const whole = lines.join(' ').trim();
  if (whole === sentence) return null; // bölüm = tek cümle → kopya olur
  // v0.10.358 — Operator-reported: "kod incelemesinde kök neden kesilmiş".
  // 220 karakterlik kesim cümleyi ortadan kırpıyordu ve dropVerdictSentence
  // cümleyi gövdeden de düşürdüğü için kalan yarısı HİÇBİR yerde
  // görünmüyordu. Karar cümlesi bütün gösterilir; yalnız patolojik (>1000)
  // çıktıya karşı tavan.
  return sentence.length > 1000 ? sentence.slice(0, 999) + '…' : sentence;
}

// v0.10.2505 (operatör: "karar kısmındaki yazıyı da uzatalım") — bölümlü trace
// açıklaması artık kendi **Karar:** paragrafıyla başlar (2-3 düz cümle; Go
// copilot.systemTraceBody). Şerit o paragrafın TAMAMIDIR; paragraf gövdeden
// düşer, "Olası Neden" bölünmeden kalır. Paragraf cevabın İLK bölümü olmalı
// (önünde yalnız sunucunun "dış bağımlılık bekleme:" satırı olabilir): arşivdeki
// eski cevaplarda yoktur → null → eski kural (verdictLine) aynen çalışır.
const KARAR_HDR = /^[ \t]*(?:#{1,6}[ \t]+)?(?:\*\*|__)?[ \t]*karar[ \t]*(?:\*\*|__)?[ \t]*[:：][ \t]*(?:\*\*|__)?[ \t]*/i;
const KARAR_HEAD_ONLY = /^[ \t]*(?:#{1,6}[ \t]+)(?:\*\*|__)?[ \t]*karar[ \t]*(?:\*\*|__)?[ \t]*$/i;
const WAIT_LINE = /^[ \t]*[*_#>\s]*dış bağımlılık bekleme:/i;
const NEXT_BLOCK = /^[ \t]*(?:\*\*|__|#{1,6}[ \t]|[-*+][ \t]|```|~~~)/;

/** Açık Karar paragrafı (tamamı) ve onsuz gövde; cevap onunla başlamıyorsa null. */
export function verdictSection(text: string | null | undefined): { verdict: string; rest: string } | null {
  if (!text) return null;
  const lines = text.split('\n');
  let i = 0;
  while (i < lines.length && (!lines[i].trim() || WAIT_LINE.test(lines[i]))) i++;
  if (i >= lines.length) return null;
  const parts: string[] = [];
  let j: number;
  if (KARAR_HEAD_ONLY.test(lines[i])) {
    j = i + 1;
    while (j < lines.length && !lines[j].trim()) j++;
  } else if (KARAR_HDR.test(lines[i])) {
    const first = lines[i].replace(KARAR_HDR, '').trim();
    if (first) parts.push(first);
    j = i + 1;
  } else {
    return null;
  }
  // paragraf: boş satıra, bir sonraki başlığa, maddeye ya da çite kadar
  for (; j < lines.length && lines[j].trim() && !NEXT_BLOCK.test(lines[j]); j++) parts.push(lines[j].trim());
  const verdict = stripInline(parts.join(' ')).replace(/\s+/g, ' ').trim();
  if (!verdict) return null;
  while (j < lines.length && !lines[j].trim()) j++;
  const head = lines.slice(0, i).join('\n').trimEnd();
  const tail = lines.slice(j).join('\n');
  return { verdict, rest: head ? `${head}\n\n${tail}` : tail };
}

// v0.10.2505 — "log okunamadı / bulunamadı" olgusu kartta BİR kez: Kanıt satırı
// (sunucunun log okuma sonucu) onu zaten söylüyorsa modelin yalnız bunu yazan
// "Log kanıtı" maddesi gövdeden düşer. Madde başka bir şey de söylüyorsa kalır.
const LOG_STATE_BULLET = /^[ \t]*[-*+][ \t]+(?:\*\*|__)?[ \t]*log kanıtı[ \t]*(?:\*\*|__)?[ \t]*[:：]?[ \t]*(?:\*\*|__)?[ \t]*["“]?[ \t]*(?:bu trace için[ \t]+)?log(?:lar)?[ \t]+(?:okunamadı|bulunamadı|yok)[ \t]*["”]?[ \t]*\.?[ \t]*$/i;

/** Yalnız log yokluğunu söyleyen "Log kanıtı" maddesini düşürür (çit içi hariç). */
export function dropLogStateBullet(text: string): string {
  let fence = false;
  return text.split('\n').filter(l => {
    if (/^\s{0,3}(```|~~~)/.test(l)) fence = !fence;
    return fence || !LOG_STATE_BULLET.test(l);
  }).join('\n');
}

/**
 * Karar cümlesini gövdeden düşürür: başlıktan sonraki ilk dolu satırda,
 * inline işaretler soyulunca `sentence` ile başlayan en kısa ham önek kesilir
 * (kalın/kod işaretleri kalanında korunur); satır boşalırsa satır gider,
 * madde imi kalanın başına taşınır. Bulunamazsa metin aynen.
 */
export function dropVerdictSentence(text: string, sentence: string): string {
  const start = verdictStart(text);
  if (start === null) return text;
  // başlığın bittiği satır (inline «Olası neden: …» aynı satırda sürer)
  let lineStart = text.lastIndexOf('\n', start - 1) + 1;
  let lineEnd = text.indexOf('\n', start); if (lineEnd < 0) lineEnd = text.length;
  let raw = text.slice(lineStart, lineEnd);
  let off = start - lineStart; // satır içinde cümlenin başladığı yer
  if (raw.slice(off).trim() === '') {
    // başlık kendi satırında → ilk dolu satır
    let p = lineEnd + 1;
    while (p < text.length) {
      let e = text.indexOf('\n', p); if (e < 0) e = text.length;
      if (text.slice(p, e).trim() !== '') { lineStart = p; lineEnd = e; raw = text.slice(p, e); off = 0; break; }
      p = e + 1;
    }
    if (off !== 0) return text;
  }
  const head = raw.slice(0, off);
  const tail = raw.slice(off);
  const bullet = tail.match(/^\s*[-*]\s+/)?.[0] ?? '';
  let cut = -1;
  for (let k = bullet.length + 1; k <= tail.length; k++) {
    if (stripInline(tail.slice(0, k)) === sentence) { cut = k; break; }
  }
  if (cut < 0) return text;
  const remainder = tail.slice(cut).trim();
  const keepHead = head.trim() !== '' && off > 0 && !/\*\*\s*$/.test(head) ? head : '';
  const line = remainder ? (keepHead || bullet.trimStart() || '') + remainder : keepHead.trim();
  const before = text.slice(0, lineStart);
  const after = text.slice(lineEnd);
  return line ? before + line + after : before + after.replace(/^\n/, '');
}

export interface CodeQuote { lang: string; lines: string[] }
const HOIST_MARK = '*↑ kod alıntısı yukarıda*';

/** Oluklu/başlıklı kod çitlerini gövdeden çıkarır; öteki çitler (stack) yerinde kalır. */
export function hoistCodeQuotes(text: string): { quotes: CodeQuote[]; rest: string } {
  const src = text.split('\n');
  const quotes: CodeQuote[] = [];
  const out: string[] = [];
  let i = 0;
  let fix = false; // "Önerilen düzeltme" altındaki blok kaynak alıntısı değildir, yerinde kalır
  while (i < src.length) {
    const line = src[i];
    if (/^[\s*_#>-]*önerilen[ \t]+düzeltme/i.test(line)) fix = true;
    else if (/^\s*(?:#{1,6}\s|\*\*)/.test(line)) fix = false;
    if (line.trimStart().startsWith('```')) {
      const lang = line.trimStart().slice(3).trim();
      const body: string[] = [];
      let j = i + 1;
      while (j < src.length && !src[j].trimStart().startsWith('```')) { body.push(src[j]); j++; }
      const closed = j < src.length;
      const dedented = dedent(body);
      const isQuote = closed && !fix && (hasGutter(dedented) || !!parseFileHeader(dedented[0]));
      if (isQuote) {
        quotes.push({ lang, lines: dedented });
        // çitin yerinde işaret: madde/prose göndermeleri boşa düşmesin (#6)
        out.push(line.slice(0, line.length - line.trimStart().length) + HOIST_MARK);
        i = j + 1;
        continue;
      }
      // çit olduğu gibi kalır
      for (let k = i; k <= Math.min(j, src.length - 1); k++) out.push(src[k]);
      i = j + 1;
      continue;
    }
    out.push(line);
    i++;
  }
  return { quotes, rest: out.join('\n').replace(/\n{3,}/g, '\n\n') };
}

export { stripMarker };

/** Cevapta "Önerilen düzeltme" altında kod bloğu var mı (altına "denenmedi" notu yazılır). */
export function hasFixBlock(text: string): boolean {
  return /(?:^|\n)[\s*_#>-]*önerilen[ \t]+düzeltme[^\n]*\n(?:(?![ \t]*(?:#{1,6}[ \t]|\*\*))[^\n]*\n)*?[ \t]*```/i.test(text);
}
