// LogsKeyHints — v0.10.1857 (Log Search Faz 2 dilim 2.6). 2026-12-31 (Discover
// düzeni): tablonun altındaki satır yerine yüklü satırlar satırındaki klavye
// simgesinde açılır. Saf sunum; bağlamalar Logs.tsx'te (useShortcuts, yalnız
// /logs bağlıyken). `?` yardım ekranı aynı kayıtlardan.
import { useState } from 'react';
import { Keyboard } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { Button } from '@/components/shadcn/button';
import { t, useLang } from '@/lib/i18n';

const HINTS: ReadonlyArray<[keys: string[], label: string]> = [
  [['/'], 'logs.x.kh.focus'],
  [['Enter'], 'logs.x.kh.search'],
  [['j', 'k'], 'logs.x.kh.rows'],
  [['Enter'], 'logs.x.kh.detail'],
  [['f'], 'logs.x.kh.filter'],
  [['e'], 'logs.x.kh.exclude'],
  [['t'], 'logs.x.kh.trace'],
];

export function LogsKeyHints() {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const label = t('logs.x.shortcuts', lang);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label={label} title={label} data-testid="logs-keys-trigger"><Keyboard /></Button>
      </PopoverTrigger>
      <PopoverContent align="end" aria-label={label} className="w-64 p-3 text-[length:var(--fs-sm)]">
        <div className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-1.5" data-testid="logs-key-hints">
          {HINTS.map(([keys, text]) => (
            <div key={text} className="contents">
              <span className="inline-flex gap-1">{keys.map(k => <kbd key={k} className="kbd">{k}</kbd>)}</span>
              <span>{t(text, lang)}</span>
            </div>
          ))}
          <span className="col-span-2 text-(--text3)">{t('logs.x.kh.note', lang)}</span>
        </div>
      </PopoverContent>
    </Popover>
  );
}
