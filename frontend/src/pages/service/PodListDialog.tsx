// PodListDialog — kartın bütün pod'ları (2026-12-30): ara, sırala, satıra tıkla → pod bütün
// grafiklerde sabitlenir. Eski kapalı "Seri" listesinin yerini alır (o liste tam ekranda durur).
import { useMemo, useState, type ReactNode } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/coremetry/overlay';
import { DataTable, MiddleEllipsis, type ColumnDef } from '@/components/coremetry/DataTable';
import { cn } from '@/lib/cn';
import { Input } from '@/components/shadcn/input';
import { tf, useLang, useT } from '@/lib/i18n';
import { runtimeValue } from './podLines';

export interface PodListRow { key: string; pod: string; cluster: string; last: number | null; peak: number }

/** Pencere kabuğu: başlık, arama ve tablo yuvası (heap bandı kendi tablosunu verir). */
export function PodListShell({ open, onOpenChange, title, count, children }: {
  open: boolean; onOpenChange: (v: boolean) => void; title: string; count: number; children: (q: string) => ReactNode;
}) {
  const tr = useT();
  const lang = useLang();
  const [q, setQ] = useState('');
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="rtp-dialog" data-testid="rtp-pod-list">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{tf('rt.pl.listDesc', lang, { n: count })}</DialogDescription>
        </DialogHeader>
        <Input type="search" className={cn('bg-field dark:bg-field')} value={q} onChange={e => setQ(e.target.value)} placeholder={tr('rt.pl.search')} aria-label={tr('rt.pl.search')} />
        <div className="rtp-dialog-body">{children(q.trim().toLowerCase())}</div>
      </DialogContent>
    </Dialog>
  );
}

export function PodListDialog({ open, onOpenChange, title, unit, rows, pinned, onPick }: {
  open: boolean; onOpenChange: (v: boolean) => void; title: string; unit?: string;
  rows: PodListRow[]; pinned: string | null; onPick: (pod: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  const columns = useMemo<ColumnDef<PodListRow>[]>(() => [
    { id: 'pod', label: 'Pod', sortValue: r => r.pod, naturalDir: 'asc', flex: true, minWidth: 220 },
    { id: 'cluster', label: 'Cluster', sortValue: r => r.cluster, naturalDir: 'asc', width: 190 },
    { id: 'last', label: tr('rt.pl.colNow'), sortValue: r => r.last ?? -Infinity, numeric: true, width: 100 },
    { id: 'peak', label: tr('rt.pl.colPeak'), sortValue: r => r.peak, numeric: true, width: 110 },
  ], [tr]);
  return (
    <PodListShell open={open} onOpenChange={onOpenChange} title={title} count={rows.length}>
      {q => (
        <DataTable storageKey="service-runtime-pods" columns={columns}
          rows={q ? rows.filter(r => `${r.pod} ${r.cluster}`.toLowerCase().includes(q)) : rows}
          sort={{ initial: { id: 'last', dir: 'desc' } }}
          getRowKey={r => r.key} contentVisibility
          openRow={{ isOpen: r => r.key === pinned, onActivate: r => onPick(r.key) }}
          renderCell={(r, c) => (c.id === 'pod' ? <span className="mono" title={r.pod}><MiddleEllipsis text={r.pod} tail={16} /></span>
            : c.id === 'cluster' ? (r.cluster || '—')
              : runtimeValue(c.id === 'last' ? r.last : r.peak, unit, lang))}
          state={{ kind: 'empty', message: tr('rt.pl.noMatch') }} />
      )}
    </PodListShell>
  );
}
