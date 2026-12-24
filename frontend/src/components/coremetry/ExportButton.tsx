import { useState } from 'react';
import { Button } from '@/components/shadcn/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';
import { api } from '@/lib/api';
import { t as tl, tf, useLang } from '@/lib/i18n';
import { toast } from '@/lib/toast';

/** ExportButton — v0.10.2692: Exceptions ve Problems listelerinin dışa aktarımı.
 *  Liste CSV'sini sunucu üretir (ekrandaki süzgeçler, sayfalama yok); onExport true dönerse
 *  satır sınırı aşılmıştır ve eksik dosya sessiz geçilmez. `full` (yalnız admin): süzgeçsiz
 *  30 günlük paket de menüde; uç zaten admin ister. */
export function ExportButton({ onExport, full, variant = 'outline' }: {
  onExport(): Promise<boolean>; full: boolean; variant?: 'outline' | 'link';
}) {
  const lang = useLang();
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);
  const list = async () => {
    setBusy(true);
    try {
      if (await onExport()) toast.info(tl('export.truncated', lang));
    } catch (e) {
      toast.error(tf('export.failed', lang, { err: e instanceof Error ? e.message : String(e) }));
    } finally { setBusy(false); }
  };
  const props = {
    variant, size: 'sm', disabled: busy, 'aria-busy': busy,
    className: variant === 'link' ? 'h-auto p-0' : undefined,
  } as const;
  if (!full) {
    return (
      <Button {...props} title={tl('export.list', lang)} onClick={() => void list()}>
        {tl('export.button', lang)}
      </Button>
    );
  }
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild><Button {...props}>{tl('export.button', lang)}</Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => void list()}>{tl('export.list', lang)}</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => api.exportTriageBundle()}>{tl('export.full', lang)}</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
