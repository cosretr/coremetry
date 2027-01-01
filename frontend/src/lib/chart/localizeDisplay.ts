import type { DisplayProcessor } from '@grafana/data';
import { activeLang } from '@/lib/format/lang';
import { fmtInt } from '@/lib/format/number';

// Grafana'nın birim biçimleyicisi İngilizce yazar ("12.5" + "%"). TR arayüzde
// yanındaki tablo "%12,5" bastığı için eksen, ipucu ve lejant tek yerden aynı
// yazıma çevrilir (A7). Sayı ve ondalık hanesi değişmez; EN çıktısı aynıdır.
const TIERS: Record<string, { tr: string; en: string } | undefined> = {
  K: { tr: 'bin', en: 'K' }, Mil: { tr: 'mn', en: 'M' }, Bil: { tr: 'mr', en: 'B' }, Tri: { tr: 'tn', en: 'T' },
};

// Süre ekleri (Grafana 1'in üstünde "s" ekler): sayfanın süre yazımıyla aynı ("4,17 dk").
// ns, µs, ms ve s iki dilde aynıdır.
const TIME_TR: Record<string, string | undefined> = {
  min: 'dk', mins: 'dk', hour: 'sa', hours: 'sa', day: 'gün', days: 'gün',
  week: 'hafta', weeks: 'hafta', year: 'yıl', years: 'yıl',
};

/** Birimsiz eksen ve lejant sayısı: tam sayı YAZILAN 10.000 ve üstü binlik ayraçlı ("30.000" / "30,000"); yazılan değer yuvarlanmaz. */
export function axisLabel(value: number, d: { text: string; suffix?: string }): string {
  return !d.suffix && Math.abs(value) >= 1e4 && /^-?\d+$/.test(d.text)
    ? fmtInt(Number.isInteger(value) ? value : Number(d.text)) : `${d.text}${d.suffix ?? ''}`;
}

/** Yerelleşmiş metni ölçek okuyan yer (displayScaleOf) için noktalı sayıya çevirir: "%6,85" → "6.85". */
export function numericText(text: string): string {
  return activeLang() === 'tr' ? text.replace('%', '').replace(',', '.') : text;
}

export function localizeDisplay(proc: DisplayProcessor): DisplayProcessor {
  return (value, decimals) => {
    const raw = proc(value, decimals);
    // "short" ailesinin eki (" K", " Mil") sayfa metninin ekine çevrilir: "2.85K" / "2,85 bin".
    const tier = raw.suffix ? TIERS[raw.suffix.trim()] : undefined;
    const d = tier ? { ...raw, suffix: activeLang() === 'tr' ? ` ${tier.tr}` : tier.en } : raw;
    if (activeLang() !== 'tr' || !/\d/.test(d.text)) return d;
    const text = d.text.replace(/\./g, ',');
    const time = d.suffix ? TIME_TR[d.suffix.trim()] : undefined;
    if (time) return { ...d, text, suffix: ` ${time}` };
    return d.suffix === '%'
      ? { ...d, text: text.startsWith('-') ? `-%${text.slice(1)}` : `%${text}`, suffix: '' }
      : { ...d, text };
  };
}
