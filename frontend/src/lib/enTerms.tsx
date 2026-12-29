import type { ReactNode } from 'react';

// Türkçe büyük harfe çevrilen başlıktaki İngilizce terimler. Belge dili tr iken
// CSS uppercase bunları "TOPİC", "CLİENT" yapar; terim lang="en" içine alınınca
// "TOPIC" kalır. Yalnız içinde küçük i geçen terimler gerekir.
export const EN_TERMS = [
  'client', 'endpoint', 'exception', 'partition', 'pipeline',
  'runtime', 'sampling', 'topic', 'windows',
] as const;

const RE = new RegExp(`(?<!\\p{L})(${EN_TERMS.join('|')})(?!\\p{L})`, 'giu');

// enTerms — metindeki terimleri işaretler; metin olmayan ya da terimsiz içerik aynen döner.
export function enTerms(node: ReactNode): ReactNode {
  if (typeof node !== 'string') return node;
  const parts = node.split(RE);
  if (parts.length === 1) return node;
  return parts.map((p, i) => (i % 2 ? <span key={i} lang="en">{p}</span> : p));
}
