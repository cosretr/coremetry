// coremetry/logs/DisplayOptions — v0.10.1830 (Log Search Faz 1 dilim 1.7;
// audit §6 "Görünüm seçenekleri", mockup görünüm 1 "Görünüm ▾").
//
// Doküman tablosunun görünüm ayarları tek açılır pencerede: gövde satır
// yüksekliği 1/2/3/Otomatik, başlık satır yüksekliği 1/2/3/Otomatik, yoğunluk
// Sıkı/Normal/Geniş, sayfa başına satır 50/100/250/500. Saf sunum: değer ve
// değişiklik çağıranın (URL `rh/hh/den/pp`, lib/logsDisplay). `children`
// yuvası sonraki ayarlar için (örnek boyutu, dilim 1.8). Paylaşılan bileşik:
// servis Logs sekmesinin kompakt kipi de aynısını takacak (dilim 3.10).
import { useEffect, useState, type ReactNode } from 'react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { SegmentedControl, type SegmentedOption } from '@/components/coremetry/SegmentedControl';
import { Button } from '@/components/shadcn/button';
import { Checkbox } from '@/components/shadcn/checkbox';
import { Input } from '@/components/shadcn/input';
import type { LogsDisplay, LogsLines, LogsDensity, LogsPageSize } from '@/lib/types';
import { count } from '@/lib/format/number';
import { t, tf, useLang, type Lang } from '@/lib/i18n';

// 2026-12-19 audit S9 (D6 a) — Görünüm ▾ kabuğu TR + EN katalogdan.
const lines = (lang: Lang): ReadonlyArray<SegmentedOption<string>> => [
  { value: '1', label: '1' }, { value: '2', label: '2' }, { value: '3', label: '3' }, { value: 'auto', label: t('logs.do.auto', lang) },
];
const density = (lang: Lang): ReadonlyArray<SegmentedOption<LogsDensity>> => [
  { value: 'compact', label: t('logs.do.compact', lang) },
  { value: 'normal', label: t('logs.do.normal', lang), title: t('logs.do.normalTitle', lang) },
  { value: 'expanded', label: t('logs.do.expanded', lang) },
];
const PAGE: ReadonlyArray<SegmentedOption<string>> = [
  { value: '50', label: '50' }, { value: '100', label: '100' }, { value: '250', label: '250' }, { value: '500', label: '500' },
];
const toLines = (v: string): LogsLines => (v === 'auto' ? 'auto' : (Number(v) as LogsLines));

export interface DisplayOptionsProps {
  value: LogsDisplay;
  onChange(patch: Partial<LogsDisplay>): void;
  /** Ek alanlar (ör. örnek boyutu) — sayfa başına satırdan önce. */
  children?: ReactNode;
  /** Alt not (ör. "Tercih kullanıcıya kaydedilir"). */
  note?: ReactNode;
  /** v0.10.1831 (dilim 1.8) — örnek boyutu (URL `smp`); üst sınır Settings'ten. */
  sample?: { value: number; min: number; max: number; onChange(n: number): void };
  /** 2026-12-31 — sıra yönü (URL `asc`); yön değişince ilk sayfaya dönülür. Canlı kuyrukta verilmez. */
  order?: { asc: boolean; onToggleAsc(): void };
  /** 2026-12-31 — "Trace'e göre grupla" (URL `group=trace`; yüklenen örnek içinde). */
  group?: { on: boolean; disabled?: boolean; onChange(on: boolean): void };
}

export function DisplayOptions({ value, onChange, children, note, sample, order, group }: DisplayOptionsProps) {
  const [open, setOpen] = useState(false);
  const lang = useLang();
  const LINES = lines(lang);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="secondary" size="sm" aria-haspopup="dialog" data-testid="logs-display-trigger">{t('logs.do.trigger', lang)} ▾</Button>
      </PopoverTrigger>
      <PopoverContent align="end" aria-label={t('logs.do.aria', lang)} className="grid max-h-(--radix-popover-content-available-height) w-80 gap-3 overflow-y-auto text-sm">
        {order && (
          <Group label={t('logs.do.order', lang)}>
            <SegmentedControl size="sm" aria-label={t('logs.do.order', lang)} value={order.asc ? 'asc' : 'desc'}
              onChange={v => { if ((v === 'asc') !== order.asc) order.onToggleAsc(); }}
              options={[
                { value: 'desc', label: t('logs.tb.desc', lang), title: t('logs.tb.orderTitle', lang) },
                { value: 'asc', label: t('logs.tb.asc', lang), title: t('logs.tb.orderTitle', lang) },
              ]} />
          </Group>
        )}
        {group && (
          <label className="flex items-center gap-2" title={t('logs.tb.groupTitle', lang)}>
            <Checkbox checked={group.on} disabled={group.disabled} onCheckedChange={v => group.onChange(v === true)} data-testid="logs-group-trace" />
            {t('logs.tb.group', lang)}
          </label>
        )}
        <Group label={t('logs.do.bodyLines', lang)}>
          <SegmentedControl size="sm" aria-label={t('logs.do.bodyAria', lang)} options={LINES}
            value={String(value.rowLines)} onChange={v => onChange({ rowLines: toLines(v) })} />
        </Group>
        <Group label={t('logs.do.headLines', lang)}>
          <SegmentedControl size="sm" aria-label={t('logs.do.headLines', lang)} options={LINES}
            value={String(value.headerLines)} onChange={v => onChange({ headerLines: toLines(v) })} />
        </Group>
        <Group label={t('logs.do.density', lang)}>
          <SegmentedControl size="sm" aria-label={t('logs.do.density', lang)} options={density(lang)}
            value={value.density} onChange={v => onChange({ density: v })} />
        </Group>
        {sample && <SampleField {...sample} />}
        {children}
        <Group label={t('logs.do.pageSize', lang)}>
          <SegmentedControl size="sm" aria-label={t('logs.do.pageSize', lang)} options={PAGE}
            value={String(value.pageSize)} onChange={v => onChange({ pageSize: Number(v) as LogsPageSize })} />
        </Group>
        {note && <p className="m-0 text-xs text-muted-foreground">{note}</p>}
      </PopoverContent>
    </Popover>
  );
}

// SampleField — taslak yazılır, Enter / odak kaybında uygulanır (her tuşta
// istek atılmaz); aralık dışı değer sınıra kırpılır.
function SampleField({ value, min, max, onChange }: NonNullable<DisplayOptionsProps['sample']>) {
  const lang = useLang();
  const [draft, setDraft] = useState(String(value));
  useEffect(() => { setDraft(String(value)); }, [value]);
  const commit = () => {
    const n = Number(draft);
    if (!Number.isFinite(n) || draft.trim() === '') { setDraft(String(value)); return; }
    const c = Math.max(min, Math.min(Math.round(n), max));
    setDraft(String(c));
    if (c !== value) onChange(c);
  };
  const id = 'logs-sample-size';
  return (
    <div className="grid gap-1">
      <label htmlFor={id} className="text-xs text-muted-foreground">
        {tf('logs.do.sample', lang, { min: count(min, lang), max: count(max, lang) })}
      </label>
      <Input id={id} type="number" inputMode="numeric" min={min} max={max} value={draft}
        className="h-7 w-28 bg-field dark:bg-field" data-testid="logs-sample-size"
        onChange={e => setDraft(e.target.value)}
        onBlur={commit}
        onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); commit(); } }} />
    </div>
  );
}

function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-1">
      <span className="text-xs text-muted-foreground">{label}</span>
      {children}
    </div>
  );
}
