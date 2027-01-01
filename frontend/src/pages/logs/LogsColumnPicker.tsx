// LogsColumnPicker — v0.10.1502 (/logs Kibana-Discover dilim 4; operatör
// onaylı taslak 2026-10-24).
//
// "Columns ▾": tablonun orta sütunlarını sırala (↑ ↓), kaldır (×; Message
// kaldırılamaz), ZATEN YÜKLÜ alan listesinden ekle (/api/logs/fields — açılışta
// yeni istek YOK; liste kesilmişse yazınca sunucuda aranır, useLogFieldSearch; yerleşik level/service/cluster/pod da aday) ve "Reset columns"
// ile DEFAULT_LOG_COLUMNS'a dön. Her değişiklik tek yoldan: `onChange` =
// Logs.tsx changeCols (state + localStorage + sunucu tercihi + URL `cols=`).
// Sunucu tercihine burada YAZILMAZ — tek yazım Logs.tsx changeCols içinde
// (Logs.prefs.test). Saf sunum.
//
// v0.10.1516 — liste/↑↓/×/Reset gövdesi ui/ColumnsPicker'a taşındı (/traces
// aynı atomu kullanır); burada yalnız logs'a özgü ekleme yuvası kaldı.
import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { ColumnsPicker } from '@/components/ui/ColumnsPicker';
import {
  BUILTIN_LOG_COLUMNS, DEFAULT_LOG_COLUMNS, isRemovableLogColumn, logColumnLabel, normalizeLogColumns,
} from '@/components/LogTable';
import { addLogColumn, addableLogColumns, moveLogColumn, removeLogColumn } from './logColumns';
import { useLogFieldSearch, type LogFieldsStatus } from '@/lib/queries/logs';
import { useT } from '@/lib/i18n';

export interface LogsColumnPickerProps {
  columns: string[];
  /** Yüklenmiş alan listesi (alan paneli + KQL tamamlaması ile AYNI state). */
  fields: string[];
  /** Eşlemenin gerçek yol sayısı; fields'tan büyükse liste kesilmiştir. */
  fieldsTotal?: number;
  /** Alan listesi okuması: düştüyse "eşleşen alan yok" yazılmaz. */
  fieldsStatus?: LogFieldsStatus;
  onChange: (next: string[]) => void;
}

export function LogsColumnPicker({ columns, fields, fieldsTotal, fieldsStatus, onChange }: LogsColumnPickerProps) {
  const tr = useT();
  const [needle, setNeedle] = useState('');
  const list = normalizeLogColumns(columns);
  const search = useLogFieldSearch(needle, (fieldsTotal ?? 0) > fields.length);
  const addable = addableLogColumns(columns, BUILTIN_LOG_COLUMNS, search.data ? [...search.data.fields, ...fields] : fields, needle);
  const failed = search.failed || (fieldsStatus?.error != null && fields.length === 0);
  const isDefault = list.join(',') === normalizeLogColumns(DEFAULT_LOG_COLUMNS).join(',');
  return (
    <ColumnsPicker
      items={list.map(id => ({ id, label: logColumnLabel(id), removable: isRemovableLogColumn(id) }))}
      labels={{
        trigger: tr('logs.dv.columns'), title: tr('logs.dv.columnsTitle'), shown: tr('logs.dv.columnsShown'),
        up: tr('logs.dv.colUp'), down: tr('logs.dv.colDown'), remove: tr('logs.dv.colRemove'),
        fixedNote: tr('logs.dv.colMessageFixed'), reset: tr('logs.dv.colReset'),
      }}
      onMove={(id, dir) => onChange(moveLogColumn(columns, id, dir))}
      onRemove={id => onChange(removeLogColumn(columns, id))}
      onReset={() => onChange([...DEFAULT_LOG_COLUMNS])}
      isDefault={isDefault}>
      <input
        placeholder={tr('logs.dv.colAddPlaceholder')}
        aria-label={tr('logs.dv.colAddPlaceholder')}
        value={needle}
        onChange={e => setNeedle(e.target.value)}
        onKeyDown={e => {
          if (e.key === 'Enter' && addable[0]) { e.preventDefault(); onChange(addLogColumn(columns, addable[0])); setNeedle(''); }
        }} />
      <div className="colpick-add">
        {search.loading && <span className="colpick-none" role="status">{tr('logs.x.fieldsSearching')}</span>}
        {failed && (
          <span className="colpick-none" role="alert">
            {tr('logs.x.fieldsSearchErr')}{' '}
            <Button variant="secondary" size="xs" onClick={search.failed ? search.retry : fieldsStatus?.onRetry}>{tr('logs.x.fieldsRetry')}</Button>
          </span>
        )}
        {addable.length === 0 && !search.loading && !failed && <span className="colpick-none">{tr('logs.dv.colNoMatch')}</span>}
        {addable.map(f => (
          <Button key={f} variant="ghost" size="xs" className="colpick-cand" title={f}
            onClick={() => onChange(addLogColumn(columns, f))}>
            + {logColumnLabel(f)}
          </Button>
        ))}
      </div>
    </ColumnsPicker>
  );
}
