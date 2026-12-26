// pages/explore/DimCell.tsx — boyut değeri hücresi: basınca o değere inilir.
// Boyutlar tablosu ve A/B tablosu birlikte kullanır.
import { Button } from '@/components/shadcn/button';
import { t, tf, useLang } from '@/lib/i18n';
import { dimValue } from './dims';

export function DimCell({ dim, label, value, grouped, onDrill }: {
  dim: string;
  label: string;
  value: string | undefined;
  /** Gruplu süzgeç açık: satırdan süzgeç eklenemez. */
  grouped: boolean;
  onDrill: (k: string, v: string) => void;
}) {
  const lang = useLang();
  const text = dimValue(dim, value, lang);
  if (value === undefined) return <>{text}</>;
  return (
    <Button variant="link" className="explore-dim-val" disabled={grouped}
      title={grouped ? t('exploreP.dims.grouped', lang) : tf('exploreP.dims.drillTip', lang, { dim: label, value: text })}
      onClick={() => onDrill(dim, value)}>
      <span className="dt-trunc">{text}</span>
    </Button>
  );
}
