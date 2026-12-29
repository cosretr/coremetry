// coremetry/metrics/KindBadge — v0.10.1862. Metrik tür rozeti (sayaç /
// gösterge / histogram / özet); tür ad son ekinden TAHMİN edildiyse
// "tahmini" eki (audit §1 risk 1: yanlış tahmin yanlış fonksiyon seçer —
// operatör kaynağı görmeli).
import { Badge } from '@/components/shadcn/badge';
import type { MxKind } from '@/lib/metricsExplorer/model';
import { KIND_LABEL } from './labels';
import { t, useLang } from '@/lib/i18n';

export function KindBadge({ kind, estimated }: { kind: MxKind; estimated?: boolean }) {
  const lang = useLang();
  return (
    <Badge variant="secondary" className="font-sans font-normal"
      title={estimated ? t('mx.x.kindGuessed', lang) : undefined}>
      {KIND_LABEL[kind]}{estimated ? t('mx.x.estimated', lang) : ''}
    </Badge>
  );
}
