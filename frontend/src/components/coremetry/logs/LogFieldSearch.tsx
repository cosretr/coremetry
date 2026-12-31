// coremetry/logs/LogFieldSearch — kayıt ayrıntısındaki "Alan süz" kutusu. Satır
// detayı çekmecesi ve Loglar tablosunun satır içi ayrıntısı aynı kutuyu takar
// (2026-12-31). Yalnız ekrandaki alan listesini süzer; istek yok.
import { Input } from '@/components/shadcn/input';
import { t, useLang } from '@/lib/i18n';

export function LogFieldSearch({ value, onChange }: { value: string; onChange(v: string): void }) {
  const lang = useLang();
  return (
    <Input className="h-7 w-40 text-[length:var(--fs-sm)] bg-field dark:bg-field" placeholder={t('logs.x.fieldFilterPh', lang)} aria-label={t('logs.x.fieldFilter', lang)}
      value={value} onChange={e => onChange(e.target.value)} />
  );
}
