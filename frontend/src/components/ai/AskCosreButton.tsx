import type { ComponentProps } from 'react';
import { Button } from '@/components/shadcn/button';
import { IconSparkles } from '@/components/icons';
import { markCosreUsed, useCosreUsed } from '@/lib/cosreUsed';
import { t, useLang } from '@/lib/i18n';
import { cn } from '@/lib/cn';

/** "CoSRE'ye sor" düğmesinin TEK görünümü: dolu hap, yıldız simge, komşularıyla aynı boy.
 *  Tablo satırında (`row`) küçük ve nötr. İlk kullanıma dek mavi hale (lib/cosreUsed). */
export function AskCosreButton({ row = false, className, children, onClick, ...rest }:
  Omit<ComponentProps<typeof Button>, 'variant' | 'size'> & { row?: boolean }) {
  const lang = useLang();
  const used = useCosreUsed();
  return (
    <Button variant={row ? 'secondary' : 'default'} size={row ? 'xs' : 'sm'} {...rest}
      className={cn(!used && 'ai-attn', className)}
      onClick={e => { markCosreUsed(); onClick?.(e); }}>
      {children ?? <><IconSparkles /> {t('ai.askCosre', lang)}</>}
    </Button>
  );
}
