// coremetry/FilterBar/FilterUndo — filtre çubuğu FAZ 3. × ile kaldırınca kısa
// süreli "Geri al" bildirimi (mockup: "Süzgeç kaldırıldı · Geri al"). Tek yuva:
// son kaldırılan kazanır. 8 sn kalır; üstüne gelince ya da odaktayken süre
// durur. role=status. Kopyala da aynı yuvayı kullanır (Geri alsız).
// DOM yeri çağıranın: çubuğun hemen ardında (Tab sırası çubuk → bildirim →
// tablo).
import { useEffect, useRef, useState } from 'react';
import { X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { t as tl, useLang } from '@/lib/i18n';
import { UNDO_TIMEOUT_MS } from './fbParts';

export interface UndoEntry {
  id: number;
  message: string;
  text?: string;
  /** Verilmezse "Geri al" düğmesi yok (ör. Kopyalandı). */
  undo?(): void;
}



export interface FilterUndoProps {
  entry: UndoEntry | null;
  onDismiss(): void;
  timeoutMs?: number;
  className?: string;
}

export function FilterUndo({ entry, onDismiss, timeoutMs = UNDO_TIMEOUT_MS, className }: FilterUndoProps) {
  const lang = useLang();
  const [hold, setHold] = useState(false);
  const left = useRef(timeoutMs);
  const id = entry?.id;
  useEffect(() => { left.current = timeoutMs; }, [id, timeoutMs]);
  useEffect(() => {
    if (id === undefined || hold) return;
    const start = Date.now();
    const t = window.setTimeout(onDismiss, left.current);
    return () => { window.clearTimeout(t); left.current = Math.max(0, left.current - (Date.now() - start)); };
  }, [id, hold, onDismiss]);
  if (!entry) return <div role="status" className="sr-only" />;
  return (
    <div role="status" className={className ?? 'flex items-center gap-2 rounded-md border bg-popover px-3 py-2 text-sm shadow-md'}
      data-testid="fb-undo"
      onMouseEnter={() => setHold(true)} onMouseLeave={() => setHold(false)}
      onFocus={() => setHold(true)} onBlur={() => setHold(false)}>
      <span className="grid min-w-0 flex-1">
        <b className="text-xs">{entry.message}</b>
        {entry.text && <span className="truncate font-mono text-xs text-muted-foreground">{entry.text}</span>}
      </span>
      {entry.undo && (
        <Button size="xs" variant="outline" onClick={() => { entry.undo?.(); onDismiss(); }}>{tl('fb.undo.undo', lang)}</Button>
      )}
      <Button size="icon-xs" variant="ghost" aria-label={tl('fb.undo.close', lang)} onClick={onDismiss}><X /></Button>
    </div>
  );
}
