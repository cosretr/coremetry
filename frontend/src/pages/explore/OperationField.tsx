import { useState } from 'react';
import { OperationPicker } from '@/components/OperationPicker';
import { useT } from '@/lib/i18n';

// OperationField — sorgu satırında Servis'in yanındaki Operasyon alanı.
// Yazılan metin yerel kalır, süzgeç yalnız SEÇİMLE (ya da Enter / ✕ ile)
// değişir: her tuşta yazılsaydı yarım adla sorgu koşar, çip satırı titrerdi.
export function OperationField({ service, value, onCommit }: {
  service: string;
  value: string;
  onCommit: (operation: string) => void;
}) {
  const t = useT();
  const [draft, setDraft] = useState(value);
  const [seen, setSeen] = useState(value);
  if (seen !== value) { setSeen(value); setDraft(value); }
  const commit = (v: string) => { if (v !== value) onCommit(v); };
  return (
    // Seçmeden çıkınca kutu uygulanan değere döner.
    <div onBlur={() => setDraft(value)}>
      <OperationPicker service={service} value={draft} width={200}
        placeholder={t('exploreP.cfg.operationAll')}
        onChange={v => { setDraft(v); if (!v) commit(''); }}
        onPick={commit}
        onEnter={picked => {
          // Listeden seçimi onPick yazdı. Joker sorgu (pay*) bir ad değildir.
          if (picked === undefined && !/[*?]/.test(draft)) commit(draft.trim());
        }} />
    </div>
  );
}
