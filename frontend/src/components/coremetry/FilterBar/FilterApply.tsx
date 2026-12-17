// coremetry/FilterBar/FilterApply — filtre çubuğu FAZ 3 (karar 5 "B: hepsi Ara
// ile"). Bekleyen değişiklik "● uygulanmadı" yazısıyla görünür; "Ara" (ya da
// ⌘Enter / Ctrl+Enter) tek tur gönderir. Net değişiklik yoksa istek
// göndermemek çağıranın işi (taslak modeli).
// Kısayol: hooks.ts useApplyShortcut.
import { Button } from '@/components/shadcn/button';
import { t as tl, useLang } from '@/lib/i18n';
import { cn } from '@/lib/cn';

type DataAttrs = { [k: `data-${string}`]: string | boolean | undefined };

export type FilterApplyProps = DataAttrs & {
  pending: boolean;
  onApply(): void;
  label?: string;
  className?: string;
};

export function FilterApply({ pending, onApply, label, className, ...rest }: FilterApplyProps) {
  const lang = useLang();
  return (
    <span {...rest} className={cn('fb-apply inline-flex items-center gap-2', className)}>
      {pending && <span role="status" className="text-xs whitespace-nowrap text-(--warn)">{tl('fb.pending', lang)}</span>}
      <Button onClick={onApply} title={tl('fb.pendingTip', lang)}>{label ?? tl('fb.apply', lang)}</Button>
    </span>
  );
}

