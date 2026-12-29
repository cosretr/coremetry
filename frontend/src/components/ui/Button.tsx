import { forwardRef, useContext, type ButtonHTMLAttributes, type ReactNode } from 'react';
import { ButtonGroupSizeContext } from './buttonGroupContext';

// Button is the typed shell for the existing globals.css button
// rules. Maps `variant`/`size` props to the same class names the
// raw <button> uses today (`<button>` = primary, `<button
// className="sec">` = secondary, etc.) so existing CSS keeps
// driving theme + hover/focus states. The React component just
// adds typing, an optional loading state, and a forwarded ref so
// callers can imperatively focus.
//
// Why not styled-components / CSS-in-JS? globals.css is already
// the design-token source of truth (--bg, --accent, --err). A
// runtime CSS lib would duplicate the work + add bundle weight
// without giving anything back.

// `accent` (v0.8.540) is the "emphasised but NOT primary" layer: a
// tinted chip, not a solid fill. It exists because a solid-accent
// Share would sit next to the solid-accent `Resolve` in the
// ProblemDetail action bar — two equally loud blues, which is exactly
// the "too prominent" critique Grafana#84110 took. Reach for it when a
// control must out-rank `secondary` without claiming `primary`.
// `ghost-danger` (v0.9.884) is the "quiet destructive" layer. Six
// sites had already invented it by hand (`secondary`/`ghost` + an
// inline `color: var(--err)`) because solid `danger` is too loud for
// a row-level Remove/Revoke sitting inside a list. Three different
// hand-rolled looks for one meaning; this is the single contract.
type Variant = 'primary' | 'secondary' | 'danger' | 'ghost' | 'accent'
             | 'ghost-danger';
// `xs` (v0.9.884) absorbs the made-up 10-11px buttons that live under
// charts and inside the command palette. They were off the scale
// entirely, so every one of them re-declared its own padding.
type Size    = 'xs' | 'sm' | 'md' | 'lg';

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  // ZORUNLU (v0.9.1005, etkileşim denetimi M3/O7). Eskiden
  // `variant?: Variant` + `variant = 'primary'` varsayılanıydı ve bu
  // sessiz bir karar veriyordu: ağırlık BEYAN EDİLMEDİĞİNDE en gürültülü
  // seçenek düşüyordu. Ölçüldü — 426 çağrının 49'u (%11,5) varyant
  // yazmıyordu ve hepsi dolu accent oluyordu. En sinsi yanı denetlenemez
  // olmasıydı: kaynağa bakan yazar `<Button>Preview diff</Button>` görüyor,
  // "primary" sözcüğünü görmüyor — yan yana iki dolu mavi buton
  // (BackupTab "Preview diff" + "Upload + apply") kaynakta ihlal gibi
  // GÖRÜNMÜYORDU.
  //
  // Kapı tip sisteminin kendisi: statik tarama tahmin eder, `tsc`
  // zorlar. K4 ("grup başına tek birincil") için depodaki tek %100
  // kesin, sıfır yanlış-pozitifli kapı bu.
  variant: Variant;
  size?: Size;
  loading?: boolean;
  // leftIcon/rightIcon let callers stick a glyph on either side
  // without managing the gap themselves.
  leftIcon?: ReactNode;
  rightIcon?: ReactNode;
  // v0.10.1318 (K3) — açık/kapalı DURUM (Logs "With trace", "Live tail",
  // problem kararı). `true` → `aria-pressed="true"` + `.is-active` accent
  // TINT'i (ikincilin açık hâli); `false` → `aria-pressed="false"`, sınıf
  // yok; verilmezse buton bir anahtar değildir (aria-pressed basılmaz).
  // Yalnız `secondary` | `ghost` ile: durum birincilin DOLGUSU değildir —
  // `variant={on ? 'primary' : 'secondary'}` grup başına tek birincil
  // kuralını (K4) bozuyor ve "açık" ile "asıl eylem"i aynı dille söylüyordu
  // (buttonStateRatchet çiviliyor). Seçenekler arasında TEK seçim
  // (radyo anlamı) → SegmentedControl, bu prop değil.
  active?: boolean;
}

const variantClass: Record<Variant, string> = {
  primary:        '',
  secondary:      'sec',
  danger:         'danger',
  ghost:          'ghost',
  accent:         'accent',
  'ghost-danger': 'ghost-danger',
};
const sizeClass: Record<Size, string> = {
  xs: 'xs',
  sm: 'sm',
  md: '',
  lg: 'lg',
};

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant, size, loading, leftIcon, rightIcon, active,
    className, disabled, children, type = 'button', ...rest },
  ref,
) {
  // v0.10.919 — ButtonGroup `size` verirse çocuk onu devralır; açık prop kazanır.
  const groupSize = useContext(ButtonGroupSizeContext);
  const effSize: Size = size ?? groupSize ?? 'md';
  const classes = [
    variantClass[variant],
    sizeClass[effSize],
    loading ? 'is-loading' : '',
    active ? 'is-active' : '',
    className,
  ].filter(Boolean).join(' ');

  // v0.10.919 (buton bütünlüğü, Seçenek B) — GENİŞLİK KORUNUR. Eskiden
  // yükleme dalı `[spinner][etiket]` basıyordu: ikonsuz bir buton istek
  // anında 18px büyüyor (10px spinner + 8px gap), ikonlu olanın sağ ikonu
  // düşüyordu — operatör tam beklerken satır kayıyordu. Artık etiket
  // (ikonlarıyla) yerinde kalır ve `opacity: 0` ile gizlenir; spinner
  // üstüne ortalanır (`button.is-loading`, globals.css). `visibility`
  // DEĞİL `opacity`: etiket erişilebilirlik ağacında kalsın, buton
  // yüklenirken adını kaybetmesin.
  return (
    <button
      ref={ref}
      type={type}
      className={classes || undefined}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      // v0.10.1318 — `{...rest}`ten ÖNCE: çağıranın açık aria-pressed'i kazanır.
      aria-pressed={active === undefined ? undefined : active}
      {...rest}
      // asChild tetikleyicinin data-slot'u düşer: taşısaydı shadcn sıfırlaması
      // (tokens.css button[data-slot]) düğmenin çerçevesini ve dolgusunu silerdi.
      data-slot={undefined}>
      <span className="row gap-2">
        {leftIcon}
        {children}
        {rightIcon}
      </span>
      {/* v0.9.884: was a static `…`, which read as "truncated label"
          rather than "working". `.spinner.sm` is the sub-14px variant
          sized for a button's line box. */}
      {loading && <span className="spinner sm" aria-hidden="true" />}
    </button>
  );
});
