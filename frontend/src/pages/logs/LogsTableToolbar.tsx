// LogsTableToolbar — v0.10.1502 (/logs Kibana-Discover dilim 4; operatör
// onaylı taslak 2026-10-24).
//
// Tablonun hemen üstündeki TEK araç satırı: yerel daraltma kutusu (v0.9.294 —
// yalnız yüklenmiş satırlar, yeni sorgu YOK) · Columns ▾ · Görünüm ▾ · sıra ·
// dışa aktarma ⋯. Hepsi tabloya etki eder, o yüzden tablonun yanında; sayfa
// düzeyi eylemler sorgu çubuğunda kalır. Saf sunum: durum Logs.tsx'te.
//
// v0.10.1830 (Log Search Faz 1 dilim 1.7) — shadcn dilimi (ui/ importu ve
// satır içi stil yok). "⤶ sar" anahtarı Görünüm ▾ içindeki gövde satır
// yüksekliğine katıldı (Otomatik = sarılı; mockup görünüm 1): düğmenin
// tarayıcı tercihi (`logs.wrap`) URL'de `rh` yokken varsayılanı belirler.
import type { ReactNode, RefObject } from 'react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { Toggle } from '@/components/shadcn/toggle';
import { LogsColumnPicker } from './LogsColumnPicker';
import { LogsExportMenu } from './LogsActionsMenus';
import { count } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';

export interface LogsTableToolbarProps {
  /** Yüklenmiş satır sayısı (0 → daraltma kutusu çizilmez). */
  loadedCount: number;
  /** Daraltma sonrası görünen satır. */
  shownCount: number;
  narrow: string;
  onNarrow: (v: string) => void;
  narrowRef: RefObject<HTMLInputElement | null>;
  /** v0.10.1882 — "Yalnız kritik hatalar" (yüklenen örnekte; kaynak tükenmesi ya da FATAL). */
  critOnly?: boolean;
  /** Örnekte exception özeti var mı (yoksa düğme çizilmez — CH log yolu). */
  critAvailable?: boolean;
  onCritOnly?: (v: boolean) => void;
  /** v0.10.1884 — "Trace'e göre grupla" (URL `group=trace`; yüklenen örnek içinde). */
  groupByTrace?: boolean;
  onGroupByTrace?: (v: boolean) => void;
  columns: string[];
  fields: string[];
  fieldsTotal?: number;
  onColumns: (next: string[]) => void;
  /** Görünüm ▾ (coremetry/logs/DisplayOptions) — Columns'ın sağında. */
  display: ReactNode;
  /** v0.10.1834 — akışlı yükleme göstergesi (coremetry/logs/LoadStatus);
   *  sağ grubun başında: çip genişliği değişse de düğmeler yerinde kalır. */
  status?: ReactNode;
  live: boolean;
  asc: boolean;
  onToggleAsc: () => void;
  onExport: (kind: 'csv' | 'ndjson') => void;
  /** 2026-12-19 (S16) — "✨ Logları açıkla" (LogsExplainControl); sağ grubun başında. */
  explain?: ReactNode;
}

export function LogsTableToolbar(p: LogsTableToolbarProps) {
  // 2026-12-19 audit S9 (D6 a) — araç çubuğu kabuğu TR + EN katalogdan.
  const lang = useLang();
  const loaded = count(p.loadedCount, lang);
  const shown = count(p.shownCount, lang);
  return (
    <div className="ld-tbar" role="toolbar" aria-label={t('logs.tb.aria', lang)}>
      {/* v0.9.294 — narrow within results: it says LOADED in the placeholder
          because it filters the rows already in the page; it does not
          re-query. At 10B docs/day the cheapest query is the one you don't send. */}
      {/* v0.10.24xx (CLS) — süzgeç kutusu ve grupla düğmesi satırlar gelmeden de
          çizilir (devre dışı): sonradan belirmeleri sağ öbeği alt satıra itip
          tabloyu kaydırıyordu. */}
      <Input
        ref={p.narrowRef}
        className="ld-narrow h-7 bg-field dark:bg-field"
        value={p.narrow}
        disabled={p.loadedCount === 0}
        aria-label={t('logs.tb.narrowAria', lang)}
        onChange={e => p.onNarrow(e.target.value)}
        placeholder={p.loadedCount > 0 ? tf('logs.tb.narrowPh', lang, { n: loaded }) : t('logs.tb.narrowPhEmpty', lang)}
        title={t('logs.tb.narrowTitle', lang)} />
      {p.loadedCount > 0 && p.narrow.trim() && (
        <>
          <span className={p.shownCount === 0 ? 'ld-tbar-note is-warn' : 'ld-tbar-note'}>
            {tf('logs.tb.narrowMatch', lang, { n: shown, total: loaded })}
          </span>
          <Button variant="ghost" size="sm" onClick={() => p.onNarrow('')}>{t('logs.tb.clear', lang)}</Button>
        </>
      )}
      {p.critAvailable && p.onCritOnly && (
        <Toggle variant="outline" size="sm" pressed={!!p.critOnly} onPressedChange={p.onCritOnly} className="px-3"
          data-testid="logs-crit-only"
          title={t('logs.tb.critTitle', lang)}>
          {t('logs.tb.crit', lang)}
        </Toggle>
      )}
      {p.critOnly && p.loadedCount > 0 && (
        <span className={p.shownCount === 0 ? 'ld-tbar-note is-warn' : 'ld-tbar-note'} data-testid="logs-crit-note">
          {tf('logs.tb.critNote', lang, { n: shown, total: loaded })}
        </span>
      )}
      {!p.live && p.onGroupByTrace && (
        <Toggle variant="outline" size="sm" pressed={!!p.groupByTrace} onPressedChange={p.onGroupByTrace} className="px-3"
          disabled={p.loadedCount === 0}
          data-testid="logs-group-trace"
          title={t('logs.tb.groupTitle', lang)}>
          {t('logs.tb.group', lang)}
        </Toggle>
      )}
      {p.groupByTrace && p.loadedCount > 0 && (
        <span className="ld-tbar-note" data-testid="logs-group-note">{tf('logs.tb.groupNote', lang, { n: loaded })}</span>
      )}
      <span className="ld-tbar-right">
        {p.explain}
        <LogsColumnPicker columns={p.columns} fields={p.fields} fieldsTotal={p.fieldsTotal} onChange={p.onColumns} />
        {p.display}
        {/* v0.9.295 — sort direction; hidden in live tail (the stream is by
            definition newest-arriving). Flipping returns to page one — the
            keyset cursor is tied to its direction. */}
        {!p.live && (
          <Button variant="secondary" size="sm" onClick={p.onToggleAsc}
            title={t(p.asc ? 'logs.tb.ascTitle' : 'logs.tb.descTitle', lang)}>
            {t(p.asc ? 'logs.tb.asc' : 'logs.tb.desc', lang)}
          </Button>
        )}
        <LogsExportMenu exportCount={p.shownCount} onExport={p.onExport} />
      </span>
      {/* v0.10.24xx (CLS) — yükleme durumu kendi satırında (sağa yaslı): sağ
          öbeğin içindeyken Inter yüklenince öbek iki satıra sarılıp tabloyu
          ~38 px itiyordu (/logs CLS ~0,2). Satır baştan var; çip yuvaları
          LoadStatus'ta sabit. */}
      {p.status && <span className="ld-tbar-status">{p.status}</span>}
    </div>
  );
}
