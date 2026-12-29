import { forwardRef, useContext, type ButtonHTMLAttributes, type ReactNode } from 'react';
import { ButtonGroupSizeContext } from './buttonGroupContext';
import { Tooltip } from './Tooltip';
import type { TipSide } from '@/lib/tipPlacement';

// IconButton — the square, glyph-only affordance (v0.9.884 dalgası, MB4).
//
// Depoda 10+ site bunu dosya başına elle kuruyordu: `all: 'unset'` +
// satır-içi padding. `all: unset` bir buton için sessiz bir a11y kaybıdır —
// yalnız rengi değil, `:focus-visible` HALKASINI da siler. Klavyeyle gezen
// operatör bu butonların üzerinden geçerken hiçbir şey görmüyordu. İki
// kopya (Dashboard ⋯ ve MetricPanel ⋮) aynı 26×24 tetikti ve GLİFLERİ bile
// farklıydı.
//
// `aria-label` TİP DÜZEYİNDE ZORUNLU. Bilinçli sürtünme: glif-only bir
// butonun erişilebilir adı yoksa ekran okuyucu yalnızca "buton" der. Göç
// sırasında ~17 sitede `tsc` kırılacak — her etiketin elle yazılması
// isteniyor, çünkü doğru etiket ancak bağlama bakılarak bulunur.
//
// Boyutlar kare: xs 20 / sm 24 / md 28 px. `sm`, depodaki iki 26×24
// tetiğin de oturduğu rung.
//
// Sınıf adları `ib-*` ön ekli — `sm`/`sec` gibi paylaşılan adlar
// kullanılsaydı element-seviyesi `button.sm { padding: 3px 9px }` kuralı
// karenin padding:0'ını EZERDİ (özgüllük 0,1,1 > 0,1,0) ve buton
// dikdörtgene dönerdi.

// `danger` (v0.9.1011, etkileşim denetimi M7e / L7) — glif-only YIKICI
// tetik. Öncesinde bu ailede kırmızı yoktu, dolayısıyla glif-only bir
// silme yazan `<Button>`a kaçıyordu ve orada `aria-label` TİP DÜZEYİNDE
// ZORUNLU OLMADIĞI için erişilebilir adını kaybediyordu
// (EndpointPeekDrawer'ın ✕'i ne `title` ne `aria-label` taşıyordu).
// Yani eksik bir varyant, bir a11y kaybına dönüşmüştü.
//
// Ton `ghost-danger`la aynı gerekçede: satır-içi bir tetik için dolu
// kırmızı fazla yüksek sesli.
type Variant = 'secondary' | 'ghost' | 'bare' | 'danger';
type Size    = 'xs' | 'sm' | 'md';

export interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  /** Zorunlu: glif tek başına erişilebilir ad taşımaz. */
  'aria-label': string;
  icon: ReactNode;
  variant?: Variant;
  size?: Size;
  /** Yıldız / pin / negate gibi açık-kapalı durumlar — `aria-pressed` de basar. */
  active?: boolean;
  /** v0.10.926 (Tooltip pilotu) — yerel `title` yerine ui/Tooltip: temaya
   *  uyar, klavye odağında açılır, Esc ile kapanır. `title` ile birlikte
   *  verilirse `title` boşalır (ata title'ını da devralmaz). Devre dışı
   *  SEBEBİ farklı bir metinse onu `title`da tutun:
   *  `tooltip={dis ? undefined : …} title={dis ? neden : undefined}`.
   *  Tooltip'in `position: fixed` sınırları için ui/Tooltip.tsx başlığına
   *  bakın (transform / filter / contain / tablo-dışı content-visibility /
   *  opaklık < 1 atası). */
  tooltip?: ReactNode;
  /** İpucunun tercih edilen tarafı (varsayılan üst; sığmazsa çevrilir). */
  tooltipSide?: TipSide;
}

const variantClass: Record<Variant, string> = {
  secondary: 'ib-sec',
  ghost:     'ib-ghost',
  bare:      'ib-bare',
  danger:    'ib-danger',
};
const sizeClass: Record<Size, string> = {
  xs: 'ib-xs',
  sm: 'ib-sm',
  md: 'ib-md',
};

export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  { icon, variant = 'ghost', size, active, className, tooltip, tooltipSide,
    type = 'button', ...rest },
  ref,
) {
  // v0.10.919 — ButtonGroup `size` verirse devralınır; açık prop kazanır.
  const groupSize = useContext(ButtonGroupSizeContext);
  const effSize: Size = size ?? groupSize ?? 'sm';
  const classes = [
    'btn-icon',
    variantClass[variant],
    sizeClass[effSize],
    active ? 'active' : '',
    className,
  ].filter(Boolean).join(' ');

  const button = (
    <button
      ref={ref}
      type={type}
      className={classes}
      aria-pressed={active === undefined ? undefined : active}
      {...rest}
      // asChild tetikleyicinin data-slot'u düşer: taşısaydı shadcn sıfırlaması
      // (tokens.css button[data-slot]) düğmenin çerçevesini ve dolgusunu silerdi.
      data-slot={undefined}>
      <span className="btn-icon-glyph" aria-hidden="true">{icon}</span>
    </button>
  );
  return tooltip == null || tooltip === ''
    ? button
    : <Tooltip content={tooltip} side={tooltipSide}>{button}</Tooltip>;
});
