import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Search, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { DataTable, type ColumnDef, type DataTableStateInput, type MenuItemSpec } from '@/components/coremetry/DataTable';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Field, SelectField, TextareaField, CheckboxField } from '@/components/coremetry/Field';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/coremetry/overlay/Dialog';
import { useConfirm } from '@/components/coremetry/Confirm';
import { useAuth } from '@/components/AuthProvider';
import { useBusinessCodeList, useDeleteBusinessCode, useImportBusinessCodes, useSaveBusinessCode } from '@/lib/queries/businessCodes';
import { count } from '@/lib/format/number';
import { bytes } from '@/lib/format/bytes';
import type { BusinessCodeEntry, BusinessCodeImportResult, BusinessCodeKind, BusinessCodeParsedLine } from '@/lib/types';
import { humanize } from './shared';

// BusinessCodesTab — v0.10.2514 (operatör kararı 2026-11-30): "İş kodları
// sözlüğü" — kanal ve fonksiyon kodlarının kısa adları. Sözlük sunucuda
// (system_settings `business_codes`, 20.000 kayıt / 3 MiB tavanı); liste
// SUNUCU-SAYFALI (arama + tür süzgeci sunucuda) → DataTable resize-only.
// Yazım yalnız admin; viewer / editor listeyi salt-okunur görür (Settings
// kabuğu bu sekmeyi rol kapısının dışında tutar). Settings ekranları
// çevrilmez (yalnız TR).

// Settings ekranları çevrilmez (.claude/rules/frontend.md): yönetim metni
// katalog yerine bu tek tabloda (TR).
const TXT = {
  title: 'İş kodları sözlüğü', readOnly: 'Salt okunur · düzenleme yalnız yönetici',
  search: 'Kod ya da ad ara', searchPh: 'kod ya da ad ara…', clear: 'Aramayı temizle', kindFilter: 'Tür süzgeci',
  bulk: 'Toplu yapıştır', add: 'Kayıt ekle', prev: '← Önceki', next: 'Sonraki →',
  kind: 'Tür', code: 'Kod', name: 'Ad', note: 'Not', cancel: 'Vazgeç', save: 'Kaydet',
  lines: 'Satırlar', mode: 'İçe aktarma kipi', skip: 'Hatalı satırları atla', parsed: 'Ayrıştırılan satırlar',
  preview: 'Önizle', replaceLead: 'Yapıştırılan listede olmayan',
} as const;

const PAGE_SIZE = 50;
const DEBOUNCE_MS = 300;
const KIND_LABEL: Record<BusinessCodeKind, string> = { channel: 'Kanal', function: 'Fonksiyon' };

type KindFilter = 'all' | BusinessCodeKind;
const KIND_OPTS = [
  { value: 'all' as KindFilter, label: 'Tümü' },
  { value: 'channel' as KindFilter, label: 'Kanal' },
  { value: 'function' as KindFilter, label: 'Fonksiyon' },
] as const;

const COLS: ColumnDef<BusinessCodeEntry>[] = [
  { id: 'kind', label: 'Tür', width: 100, minWidth: 80, priority: 2 },
  { id: 'code', label: 'Kod', width: 180, minWidth: 110, mono: true, priority: 1 },
  { id: 'name', label: 'Ad', flex: true, minWidth: 160, priority: 1 },
  { id: 'note', label: 'Not', width: 260, minWidth: 120, priority: 3, tone: r => (r.note ? 'muted' : 'faint') },
];

const rowKey = (r: BusinessCodeEntry) => `${r.kind}\u0000${r.code}`;

export function BusinessCodesTab() {
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';
  const [q, setQ] = useState('');
  const [debounced, setDebounced] = useState('');
  const [kind, setKind] = useState<KindFilter>('all');
  const [page, setPage] = useState(0);
  const [edit, setEdit] = useState<{ orig?: BusinessCodeEntry } | null>(null);
  const [bulk, setBulk] = useState(false);
  const [msg, setMsg] = useState('');
  const confirm = useConfirm();
  const del = useDeleteBusinessCode();

  useEffect(() => {
    const id = window.setTimeout(() => { setDebounced(q.trim()); setPage(0); }, DEBOUNCE_MS);
    return () => window.clearTimeout(id);
  }, [q]);

  const list = useBusinessCodeList({ q: debounced, kind: kind === 'all' ? '' : kind, page, pageSize: PAGE_SIZE });
  const data = list.data;
  const rows = data?.items ?? [];
  const total = data?.total ?? 0;
  const hasMore = (page + 1) * PAGE_SIZE < total;
  const filtered = debounced !== '' || kind !== 'all';

  const state: DataTableStateInput<BusinessCodeEntry> =
    list.isPending ? { kind: 'loading' }
    : list.isError ? { kind: 'error', message: `Sözlük okunamadı: ${humanize(list.error)}`, onRetry: () => { void list.refetch(); } }
    : filtered ? { kind: 'no-match', onClearFilters: () => { setQ(''); setKind('all'); } }
    : { kind: 'empty', message: isAdmin ? 'Sözlükte kayıt yok. "Kayıt ekle" ya da "Toplu yapıştır" ile başlayın.' : 'Sözlükte kayıt yok.' };

  const remove = async (r: BusinessCodeEntry) => {
    const ok = await confirm({
      title: 'Kayıt silinsin mi?', danger: true, confirmLabel: 'Sil',
      body: <>{KIND_LABEL[r.kind]} kodu <span className="font-mono">{r.code}</span> ({r.name}) sözlükten kaldırılır; ekranlar kodu adsız gösterir.</>,
    });
    if (!ok) return;
    setMsg('');
    del.mutate({ kind: r.kind, code: r.code }, { onError: e => setMsg(humanize(e)) });
  };

  const items = (r: BusinessCodeEntry): MenuItemSpec[] => [
    { id: 'edit', label: 'Düzenle', onSelect: () => setEdit({ orig: r }) },
    { id: 'delete', label: 'Sil', danger: true, onSelect: () => { void remove(r); } },
  ];

  const cell = (r: BusinessCodeEntry, col: ColumnDef<BusinessCodeEntry>): ReactNode => {
    switch (col.id) {
      case 'kind': return KIND_LABEL[r.kind];
      case 'code': return <span className="dt-trunc" title={r.code}>{r.code}</span>;
      case 'name': return <span className="dt-trunc" title={r.name}>{r.name}</span>;
      case 'note': return r.note ? <span className="dt-trunc" title={r.note}>{r.note}</span> : null;
      default: return null;
    }
  };

  return (
    <div className="flex flex-col gap-3" data-testid="business-codes">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h3 className="m-0 text-[length:var(--fs-md)] font-semibold">{TXT.title}</h3>
        <span className="text-[length:var(--fs-sm)] text-(--text3)" data-testid="business-codes-cap">
          {data ? `${count(data.count, 'tr')} / ${count(data.cap, 'tr')} kayıt · ${count(data.channels, 'tr')} kanal, ${count(data.functions, 'tr')} fonksiyon · ${bytes(data.bytes, 'tr')} / ${bytes(data.byteCap, 'tr')}` : ''}
        </span>
        {!isAdmin && <span className="text-[length:var(--fs-sm)] text-(--text3)" data-testid="business-codes-readonly">{TXT.readOnly}</span>}
      </div>
      <div className="flex flex-wrap items-center gap-2.5">
        <span className="relative inline-flex w-[260px] max-w-full items-center">
          <Search aria-hidden="true" className="pointer-events-none absolute left-2 size-3.5 text-(--text3)" />
          <Input type="search" value={q} onChange={e => setQ(e.target.value)} placeholder={TXT.searchPh} aria-label={TXT.search}
            className="h-8 bg-field border-(--border-control) pr-7 pl-7 text-[length:var(--fs-sm)] md:text-[length:var(--fs-sm)] dark:bg-field" />
          {q !== '' && (
            <Button variant="ghost" size="icon-xs" aria-label={TXT.clear} className="absolute right-1" onClick={() => setQ('')}>
              <X aria-hidden="true" />
            </Button>
          )}
        </span>
        <SegmentedControl<KindFilter> aria-label={TXT.kindFilter} size="sm" value={kind} options={KIND_OPTS}
          onChange={v => { setKind(v); setPage(0); }} />
        <span className="text-[length:var(--fs-sm)] text-(--text3)">
          {data && total > PAGE_SIZE ? `${count(page * PAGE_SIZE + 1, 'tr')}–${count(Math.min(total, (page + 1) * PAGE_SIZE), 'tr')} / ${count(total, 'tr')}` : data && filtered ? `${count(total, 'tr')} eşleşme` : ''}
        </span>
        {isAdmin && (
          <span className="ml-auto flex gap-2">
            <Button variant="outline" size="sm" onClick={() => setBulk(true)}>{TXT.bulk}</Button>
            <Button size="sm" onClick={() => setEdit({})}>{TXT.add}</Button>
          </span>
        )}
      </div>
      <div className="table-wrap">
        <DataTable<BusinessCodeEntry> storageKey="settings.business-codes" columns={COLS} rows={rows}
          ariaLabel={TXT.title} getRowKey={rowKey} renderCell={cell} state={state}
          sort={{ server: { page, pageSize: PAGE_SIZE, hasMore, onPage: setPage } }}
          rowActions={isAdmin ? { label: 'Kayıt eylemleri', items, triggerLabel: r => `${r.code} eylemleri` } : undefined} />
      </div>
      {(page > 0 || hasMore) && (
        <div className="flex gap-2">
          <Button variant="outline" size="sm" disabled={page === 0} onClick={() => setPage(p => Math.max(0, p - 1))}>{TXT.prev}</Button>
          <Button variant="outline" size="sm" disabled={!hasMore} onClick={() => setPage(p => p + 1)}>{TXT.next}</Button>
        </div>
      )}
      {msg && <div role="alert" className="text-[length:var(--fs-sm)] text-status-critical">{msg}</div>}
      {edit && <EntryDialog orig={edit.orig} onClose={() => setEdit(null)} />}
      {bulk && <BulkDialog current={data?.count ?? 0} onClose={() => setBulk(false)} />}
    </div>
  );
}

function EntryDialog({ orig, onClose }: { orig?: BusinessCodeEntry; onClose: () => void }) {
  const [d, setD] = useState<BusinessCodeEntry>(orig ?? { kind: 'channel', code: '', name: '', note: '' });
  const save = useSaveBusinessCode();
  const err = save.error ? humanize(save.error) : '';
  const submit = () => save.mutate({ orig: orig ? { kind: orig.kind, code: orig.code } : undefined, entry: d }, { onSuccess: onClose });
  return (
    <Dialog open onOpenChange={o => { if (!o) onClose(); }}>
      <DialogContent className="sm:max-w-[480px]" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{orig ? `Kaydı düzenle — ${orig.code}` : 'Kayıt ekle'}</DialogTitle>
        </DialogHeader>
        <form className="flex flex-col gap-3" onSubmit={e => { e.preventDefault(); submit(); }}>
          <SelectField label={TXT.kind} value={d.kind} onChange={e => setD({ ...d, kind: e.target.value as BusinessCodeKind })}>
            <option value="channel">{KIND_LABEL.channel}</option>
            <option value="function">{KIND_LABEL.function}</option>
          </SelectField>
          <Field label={TXT.code} hint="Telemetride göründüğü gibi; eşleme büyük/küçük harf duyarsız." controlClassName="font-mono"
            value={d.code} maxLength={64} onChange={e => setD({ ...d, code: e.target.value })} />
          <Field label={TXT.name} hint="Kısa insan adı (en çok 80 karakter)." value={d.name} maxLength={80} onChange={e => setD({ ...d, name: e.target.value })} />
          <Field label={TXT.note} hint="İsteğe bağlı." value={d.note ?? ''} maxLength={200} onChange={e => setD({ ...d, note: e.target.value })} />
          {err && <div role="alert" className="text-[length:var(--fs-sm)] text-status-critical">{err}</div>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>{TXT.cancel}</Button>
            <Button type="submit" disabled={save.isPending || !d.code.trim() || !d.name.trim()}>{TXT.save}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

const PREVIEW_COLS: ColumnDef<BusinessCodeParsedLine>[] = [
  { id: 'line', label: 'Satır', width: 70, minWidth: 56, numeric: true, sortValue: r => r.line },
  { id: 'kind', label: 'Tür', width: 90, minWidth: 70, sortValue: r => r.kind ?? '' },
  { id: 'code', label: 'Kod', width: 140, minWidth: 90, mono: true, sortValue: r => r.code ?? '' },
  { id: 'name', label: 'Ad', flex: true, minWidth: 120, sortValue: r => r.name ?? '' },
  { id: 'error', label: 'Durum', width: 220, minWidth: 120, sortValue: r => r.error ?? '', tone: r => (r.error ? 'err' : 'muted') },
];

/** Önizlemenin sunucu cevabı: 400 gövdesi de (hatalı satırlar) önizlemedir. */
function importResultOf(e: unknown): BusinessCodeImportResult | null {
  const msg = e instanceof Error ? e.message : '';
  try {
    const j = JSON.parse(msg.replace(/^HTTP \d+:\s*/, ''));
    return j && Array.isArray(j.preview) ? (j as BusinessCodeImportResult) : null;
  } catch { return null; }
}

export function BulkDialog({ current, onClose }: { current: number; onClose: () => void }) {
  const [text, setText] = useState('');
  const [mode, setMode] = useState<'merge' | 'replace'>('merge');
  const [skipInvalid, setSkipInvalid] = useState(false);
  // Önizleme hangi metin + kip için alındıysa yalnız onunla geçerli: metin ya
  // da kip değişince bayatlar, Kaydet yeniden önizleme ister.
  const sig = `${mode}\u0000${text}`;
  const [shot, setShot] = useState<{ sig: string; r: BusinessCodeImportResult } | null>(null);
  const preview = shot?.sig === sig ? shot.r : null;
  const [err, setErr] = useState('');
  const imp = useImportBusinessCodes();
  const confirm = useConfirm();

  const run = (dryRun: boolean, confirmReplace = false) => {
    setErr('');
    imp.mutate({ text, mode, skipInvalid, dryRun, confirmReplace }, {
      onSuccess: r => { if (dryRun) setShot({ sig, r }); else onClose(); },
      onError: e => { const r = importResultOf(e); if (r) setShot({ sig, r }); setErr(r?.error || humanize(e)); },
    });
  };
  const apply = async () => {
    if (!preview) return;
    if (mode === 'replace') {
      const ok = await confirm({
        title: 'Sözlüğün tamamı değiştirilsin mi?', danger: true, confirmLabel: `Değiştir (${count(preview.counts.removed, 'tr')} kayıt silinir)`,
        body: <>{TXT.replaceLead} <strong>{count(preview.counts.removed, 'tr')}</strong> kayıt silinecek
          (mevcut {count(current, 'tr')} kayıt; sonrası {count(preview.counts.total, 'tr')}). Bu geri alınamaz.</>,
      });
      if (!ok) return;
      run(false, true);
      return;
    }
    run(false);
  };
  const blocked = !preview || preview.valid === 0 || (preview.invalid > 0 && !skipInvalid);
  const c = preview?.counts;
  const rows = useMemo(() => preview?.preview ?? [], [preview]);

  return (
    <Dialog open onOpenChange={o => { if (!o) onClose(); }}>
      <DialogContent className="sm:max-w-[760px]" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{TXT.bulk}</DialogTitle>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <TextareaField label={TXT.lines} rows={8} controlClassName="font-mono" value={text} onChange={e => setText(e.target.value)}
            hint="Her satır: tür,kod,ad[,not] — CSV ya da sekmeyle (Excel'den yapıştırma). Tür: channel / kanal, function / fonksiyon. Başlık satırı isteğe bağlı; adda virgül varsa tırnak." />
          <div className="flex flex-wrap items-center gap-4">
            <SegmentedControl<'merge' | 'replace'> aria-label={TXT.mode} size="sm" value={mode} onChange={setMode}
              options={[{ value: 'merge', label: 'Birleştir' }, { value: 'replace', label: 'Tümünü değiştir' }]} />
            <CheckboxField label={TXT.skip} checked={skipInvalid} onCheckedChange={setSkipInvalid} />
          </div>
          {preview && c && (
            <div className="text-[length:var(--fs-sm)]" data-testid="bulk-summary">
              {count(preview.valid, 'tr')} geçerli · <span className={preview.invalid ? 'text-status-critical' : undefined}>{count(preview.invalid, 'tr')} hatalı</span>
              {' · '}{count(c.added, 'tr')} yeni, {count(c.updated, 'tr')} güncellenen, {count(c.unchanged, 'tr')} aynı
              {mode === 'replace' && <>, <span className="text-status-critical">{count(c.removed, 'tr')} silinecek</span></>}
              {preview.truncated && ' · önizleme ilk satırları gösteriyor (hatalılar önce)'}
            </div>
          )}
          {preview && (
            <div className="table-wrap is-scroll max-h-[260px]">
              <DataTable<BusinessCodeParsedLine> storageKey="settings.business-codes.preview" columns={PREVIEW_COLS} rows={rows}
                ariaLabel={TXT.parsed} getRowKey={r => String(r.line)} contentVisibility={rows.length > 100}
                renderCell={(r, col) => {
                  switch (col.id) {
                    case 'line': return r.line;
                    case 'kind': return r.kind ? KIND_LABEL[r.kind] : '';
                    case 'code': return r.code ?? '';
                    case 'name': return r.name ?? '';
                    case 'error': return r.error || 'geçerli';
                    default: return null;
                  }
                }}
                state={{ kind: 'empty', message: 'Satır yok.' }} />
            </div>
          )}
          {err && <div role="alert" className="text-[length:var(--fs-sm)] text-status-critical">{err}</div>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{TXT.cancel}</Button>
          <Button variant="outline" disabled={imp.isPending || !text.trim()} onClick={() => run(true)}>{TXT.preview}</Button>
          <Button disabled={imp.isPending || blocked} onClick={() => { void apply(); }}>{TXT.save}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
