import type { DisplayProcessor } from '@grafana/data';
import { activeLang } from '@/lib/format/lang';

// Grafana'nın birim biçimleyicisi İngilizce yazar ("12.5" + "%"). TR arayüzde
// yanındaki tablo "%12,5" bastığı için eksen, ipucu ve lejant tek yerden aynı
// yazıma çevrilir (A7). Sayı ve ondalık hanesi değişmez; EN çıktısı aynıdır.
export function localizeDisplay(proc: DisplayProcessor): DisplayProcessor {
  return (value, decimals) => {
    const d = proc(value, decimals);
    if (activeLang() !== 'tr' || !/\d/.test(d.text)) return d;
    const text = d.text.replace(/\./g, ',');
    return d.suffix === '%'
      ? { ...d, text: text.startsWith('-') ? `-%${text.slice(1)}` : `%${text}`, suffix: '' }
      : { ...d, text };
  };
}
