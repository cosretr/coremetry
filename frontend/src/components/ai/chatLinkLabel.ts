// chatLinkLabel — v0.10.2529 (operatör ekranı: Türkçe sohbette "<servis> ·
// Overview" çipi). Sunucu derin-link etiketleri servis sayfası sekmesinin adını
// İngilizce yazar ("· Overview", "· Topology", …); sekmenin kendisi arayüzde
// katalogdan çizilir (TR "Genel", "Topoloji", …). Çip, sekmeyle AYNI adı
// göstersin: son ek katalog anahtarına çevrilir. Sunucu etiketi (arşiv, model
// girdisi, altın dosyalar) değişmez; eski kayıtlı konuşmalar da çevrilir.
import { t, type Lang } from '@/lib/i18n';

const TAB_KEYS: Record<string, string> = {
  Overview: 'tab.overview',
  Topology: 'tab.topology',
  Operations: 'tab.operations',
  Infrastructure: 'tab.infra',
};
const SUFFIX_RE = / · (Overview|Topology|Operations|Infrastructure)$/;

/** SAF: "<x> · Overview" → "<x> · Genel" (lang'ın sekme adı); başka etiket aynen. */
export function chatLinkLabel(label: string, lang: Lang): string {
  const m = SUFFIX_RE.exec(label);
  if (!m) return label;
  return `${label.slice(0, m.index)} · ${t(TAB_KEYS[m[1]], lang)}`;
}
