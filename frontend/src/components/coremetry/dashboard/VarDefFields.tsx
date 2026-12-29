// coremetry/dashboard/VarDefFields — v0.10.2001 (Dashboards Faz 3 dilim 3.8).
// VariableEditor'ün yeni alanları (etiket adı, öneri metriği, çoklu seçim);
// Tailwind kaynağında dursun diye ayrı dosya (components/dashboard kaynak değil).
import { Input } from '@/components/shadcn/input';
import { Button } from '@/components/shadcn/button';
import type { DashboardVariable } from '@/lib/types';
import { t, useLang } from '@/lib/i18n';

export function VarDefFields({ v, onPatch }: { v: DashboardVariable; onPatch(p: Partial<DashboardVariable>): void }) {
  const lang = useLang();
  return (
    <>
      {v.type === 'label' && (
        <>
          <Input value={v.labelName ?? ''} placeholder={t('ui.t.labelNameEG', lang)}
            aria-label={t('ui.t.labelName', lang)} className="h-8 w-56 font-mono text-xs bg-field dark:bg-field"
            onChange={e => onPatch({ labelName: e.target.value.trim() || undefined })} />
          <Input value={v.metric ?? ''} placeholder={t('ui.t.metricOptional', lang)}
            aria-label={t('ui.t.metricThatNarrowsSuggestions', lang)} className="h-8 w-48 font-mono text-xs bg-field dark:bg-field"
            onChange={e => onPatch({ metric: e.target.value.trim() || undefined })} />
        </>
      )}
      {v.type === 'label' && (
        <Button type="button" variant="outline" size="xs" aria-pressed={!!v.multi}
          title={t('ui.t.multiSelectExpandsB', lang)}
          onClick={() => onPatch({ multi: v.multi ? undefined : true })}>
          {t('ui.t.multiSelect', lang)}
        </Button>
      )}
    </>
  );
}
