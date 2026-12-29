// AiToolExamples — araç dizisi örnekleri dilim 1 (docs/cosre/tool-sequence-
// examples-spec.md; operatör kararı 1: havuza giriş otomatik, admin gizler).
// Değerlendirme sekmesinde havuzun salt-okur listesi: şablonlanmış soru ve
// araç sırası (argüman şekli satırın title'ında). Tek eylem: Gizle / Geri aç
// (audit sunucuda). Satır tıklanabilir değil; havuz ≤ 500 satır →
// content-visibility. Yönetim ekranı (çevrilmez).
import { useMemo, useState, type ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { useToolExamples, useHideToolExample } from '@/lib/queries';
import { dateTime } from '@/lib/format/time';
import type { ToolExample } from '@/lib/types';
import { FlashBox, humanize } from './shared';

const MODE_LABEL: Record<string, string> = { off: 'kapalı', shadow: 'gölge', on: 'açık' };

const COLS: ColumnDef<ToolExample>[] = [
  { id: 'at',       label: 'Tur',         sortValue: e => e.at, width: 150, keepWidth: true },
  { id: 'team',     label: 'Takım',       sortValue: e => e.team, naturalDir: 'asc', width: 120 },
  { id: 'question', label: 'Soru',        sortValue: e => e.questionTpl, naturalDir: 'asc', truncate: 'wrap', width: 320, flex: true },
  { id: 'steps',    label: 'Araç sırası', sortValue: e => e.steps.map(s => s.tool).join(' '), naturalDir: 'asc', truncate: 'wrap', width: 300 },
  { id: 'action',   label: 'Durum',       sortValue: e => (e.hidden ? 1 : 0), width: 120, keepWidth: true },
];

/** Adımın argüman şekli: tool(k=v, …). */
export function stepText(s: ToolExample['steps'][number]): string {
  const args = Object.entries(s.args ?? {}).map(([k, v]) => `${k}=${v}`).join(', ');
  return `${s.tool}(${args})`;
}

export function AiToolExamples() {
  const q = useToolExamples();
  const hideM = useHideToolExample();
  const [err, setErr] = useState<string | null>(null);
  const rows = useMemo(() => q.data?.examples ?? [], [q.data]);
  const mode = q.data?.mode ?? 'off';

  const state: DataTableStateInput<unknown> = q.isPending ? { kind: 'loading' }
    : q.isError ? { kind: 'error', message: humanize(q.error), onRetry: () => { void q.refetch(); } }
    : { kind: 'empty', message: mode === 'off'
      ? 'Havuz boş — ayar kapalı (CoSRE › Araç dizisi örnekleri); gölge açılınca gece kalite işi doldurur'
      : 'Havuz boş — gece kalite işi bir sonraki koşuda son 30 günün başarılı döngü-önce turlarını ekler' };

  const toggle = (e: ToolExample) => {
    setErr(null);
    hideM.mutate({ id: e.id, hidden: !e.hidden }, { onError: x => setErr(humanize(x)) });
  };

  const cell = (e: ToolExample, col: ColumnDef<ToolExample>): ReactNode => {
    switch (col.id) {
      case 'at': return dateTime(e.at);
      case 'team': return e.team;
      case 'question': return <span title={e.model ? `model: ${e.model}` : undefined}>{e.questionTpl}</span>;
      case 'steps': return <span title={e.steps.map(stepText).join('\n')}>{e.steps.map(s => s.tool).join(' → ')}</span>;
      case 'action': return (
        <Button size="sm" variant="outline" onClick={() => toggle(e)}
          loading={hideM.isPending && hideM.variables?.id === e.id} disabled={hideM.isPending}>
          {e.hidden ? 'Geri aç' : 'Gizle'}
        </Button>
      );
      default: return undefined;
    }
  };

  const hidden = rows.filter(e => e.hidden).length;
  return (
    <>
      <SectionHead title="Araç dizisi örnekleri"
        meta={`${MODE_LABEL[mode] ?? mode} · ${rows.length} / ${q.data?.poolMax ?? 500}${hidden ? ` · ${hidden} gizli` : ''}`} />
      {err && <FlashBox kind="err">{err}</FlashBox>}
      <div className="table-wrap">
        <DataTable<ToolExample> storageKey="settings-ai-tool-examples" columns={COLS} rows={rows}
          getRowKey={e => e.id} renderCell={cell} state={state} contentVisibility />
      </div>
    </>
  );
}
