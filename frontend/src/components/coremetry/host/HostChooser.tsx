// HostChooser — aynı servis adını birden çok sunucu kullanınca hangisinin
// gösterileceği. Seçenek sayısı sunucuda sınırlıdır (en çok 200).
import { SelectField } from '@/components/coremetry/Field';
import { t, useLang } from '@/lib/i18n';

export function HostChooser({ hosts, value, hint, onChange }: {
  hosts: string[]; value: string; hint?: string; onChange: (host: string) => void;
}) {
  const lang = useLang();
  return (
    <SelectField className="mb-3 max-w-80" label={t('svc.server.choose', lang)} value={value} hint={hint}
      onChange={e => onChange(e.target.value)}>
      {hosts.map(h => <option key={h} value={h}>{h}</option>)}
    </SelectField>
  );
}
