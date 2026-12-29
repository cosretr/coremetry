// InstrumentButton — Kapsama listesinin İz hücresindeki "Nasıl izlenir" düğmesi.
// Simge boyutunda: sütunu genişletmez (pages/clusters/coverageCols.ts).
import { Wrench } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { t, tf, useLang } from '@/lib/i18n';

export function InstrumentButton({ name, onOpen }: { name: string; onOpen: () => void }) {
  const lang = useLang();
  return (
    <Button variant="ghost" size="icon-xs" className="size-5 align-middle" title={t('coverage.how.open', lang)}
      aria-label={tf('coverage.how.openAria', lang, { name })}
      onClick={e => { e.stopPropagation(); onOpen(); }}><Wrench aria-hidden="true" /></Button>
  );
}
