// LogsTableToolbar — v0.10.1502 (/logs Kibana-Discover dilim 4). 2026-12-31
// (onaylı mockup docs/frontend/mockups/loglar-discover.html): tablonun üstünde
// İKİ satır.
//   LogsTableTools — görünüm anahtarının sağı: Logları açıkla · Sütunlar ▾ ·
//                    Görünüm ▾ (sıra ve gruplama da onda) · Dışa aktar ▾.
//   LogsLoadedRow  — yüklü satırlar: yerel daraltma (v0.9.294, yeni sorgu YOK),
//                    eşleşme notu, "Yalnız kritik hatalar", kaldırılabilir
//                    "Trace'e göre" çipi; sağda yükleme özeti ve klavye simgesi.
// Saf sunum: durum Logs.tsx'te. ui/ importu ve satır içi stil yok.
import type { ReactNode, RefObject } from 'react';
import { X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { Toggle } from '@/components/shadcn/toggle';
import { LogsColumnPicker } from './LogsColumnPicker';
import type { LogFieldsStatus } from '@/lib/queries/logs';
import { LogsExportMenu } from './LogsActionsMenus';
import { count } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';

export interface LogsTableToolsProps {
  /** "Logları açıkla" (LogsExplainControl). */
  explain?: ReactNode;
  columns: string[];
  fields: string[];
  fieldsTotal?: number;
  onColumns: (next: string[]) => void;
  fieldsStatus?: LogFieldsStatus;
  /** Görünüm ▾ (coremetry/logs/DisplayOptions). */
  display: ReactNode;
  /** Dışa aktarılacak (yüklü + daraltılmış) satır sayısı. */
  exportCount: number;
  onExport: (kind: 'csv' | 'ndjson') => void;
}

export function LogsTableTools(p: LogsTableToolsProps) {
  const lang = useLang();
  return (
    // data-lp-slot: liste sayfalarının düğme boyu (32 px hap, styles/sadeControls.css).
    <div className="ld-tools" data-lp-slot="viewOptions" role="toolbar" aria-label={t('logs.tb.aria', lang)}>
      {p.explain}
      <LogsColumnPicker columns={p.columns} fields={p.fields} fieldsTotal={p.fieldsTotal} fieldsStatus={p.fieldsStatus} onChange={p.onColumns} />
      {p.display}
      <LogsExportMenu exportCount={p.exportCount} onExport={p.onExport} />
    </div>
  );
}

export interface LogsLoadedRowProps {
  /** Yüklenmiş satır sayısı (0 → daraltma kutusu devre dışı). */
  loadedCount: number;
  /** Daraltma sonrası görünen satır. */
  shownCount: number;
  narrow: string;
  onNarrow: (v: string) => void;
  narrowRef: RefObject<HTMLInputElement | null>;
  /** v0.10.1882 — "Yalnız kritik hatalar" (yüklenen örnekte; kaynak tükenmesi ya da FATAL). */
  critOnly: boolean;
  /** Örnekte exception özeti var mı (yoksa düğme çizilmez — CH log yolu). */
  critAvailable: boolean;
  onCritOnly: (v: boolean) => void;
  /** Gruplama açık (Görünüm ▾'den): kaldırılabilir çip. */
  grouped: boolean;
  onUngroup: () => void;
  /** Yükleme özeti (coremetry/logs/LoadStatus) ve klavye simgesi. */
  children?: ReactNode;
}

export function LogsLoadedRow(p: LogsLoadedRowProps) {
  const lang = useLang();
  const loaded = count(p.loadedCount, lang);
  const shown = count(p.shownCount, lang);
  const note = p.shownCount === 0 ? 'ld-note is-warn' : 'ld-note';
  return (
    <div className="ld-loaded">
      {/* v0.9.294 — narrow within results: it says LOADED in the placeholder
          because it filters the rows already in the page; it does not
          re-query. At 10B docs/day the cheapest query is the one you don't send.
          Satırlar gelmeden de çizilir (devre dışı): sonradan belirmesi satırı kaydırırdı. */}
      <Input
        ref={p.narrowRef}
        className="ld-narrow bg-field dark:bg-field"
        value={p.narrow}
        disabled={p.loadedCount === 0}
        aria-label={t('logs.tb.narrowAria', lang)}
        onChange={e => p.onNarrow(e.target.value)}
        placeholder={p.loadedCount > 0 ? tf('logs.tb.narrowPh', lang, { n: loaded }) : t('logs.tb.narrowPhEmpty', lang)}
        title={t('logs.tb.narrowTitle', lang)} />
      {p.loadedCount > 0 && p.narrow.trim() && (
        <>
          <span className={note}>{tf('logs.tb.narrowMatch', lang, { n: shown, total: loaded })}</span>
          <Button variant="ghost" size="xs" onClick={() => p.onNarrow('')}>{t('logs.tb.clear', lang)}</Button>
        </>
      )}
      {p.critAvailable && (
        <Toggle variant="outline" size="sm" pressed={p.critOnly} onPressedChange={p.onCritOnly} className="px-3"
          data-testid="logs-crit-only" title={t('logs.tb.critTitle', lang)}>
          {t('logs.tb.crit', lang)}
        </Toggle>
      )}
      {p.critOnly && p.loadedCount > 0 && (
        <span className={note} data-testid="logs-crit-note">{tf('logs.tb.critNote', lang, { n: shown, total: loaded })}</span>
      )}
      {p.grouped && (
        <span className="trace-lock ld-group" data-testid="logs-group-chip" title={tf('logs.tb.groupNote', lang, { n: loaded })}>
          {t('logs.tb.grouped', lang)}
          <Button variant="ghost" size="icon-xs" onClick={p.onUngroup} aria-label={t('logs.tb.ungroup', lang)} title={t('logs.tb.ungroup', lang)}><X /></Button>
        </span>
      )}
      <span className="ld-loaded-r">{p.children}</span>
    </div>
  );
}
