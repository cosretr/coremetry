import { useState } from 'react';
import { Button } from '@/components/shadcn/button';
import { CheckboxField } from '@/components/coremetry/Field';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { apiErrorText } from '@/lib/api';
import { useProblemEngine } from '@/lib/queries/problemEngine';
import type { ProblemEngineCoverage, ProblemEngineOldRow, ProblemEngineReport, ProblemEngineRow } from '@/lib/types';
import { tsCompact, tsLong } from '@/lib/utils';
import { ProblemEngineTransition } from './ProblemEngineTransition';

// Problem motoru v2 — bugünkü alarmlar ile yeni motorun Problemleri yan yana.
// Motor gölgededir: Problemler listesini ve bildirimi değiştirmez.

const CONFIDENCE: Record<string, string> = { strong: 'güçlü', weak: 'zayıf', unclear: 'belirsiz' };

const NEW_COLS: ColumnDef<ProblemEngineRow>[] = [
  { id: 'prio', label: 'Öncelik', sortValue: r => r.priority ?? '', naturalDir: 'asc', width: 84, minWidth: 72 },
  { id: 'title', label: 'Ne bozuk', sortValue: r => r.title ?? '', naturalDir: 'asc', flex: true, minWidth: 240, truncate: 'wrap' },
  { id: 'confidence', label: 'Kök güveni', sortValue: r => r.confidence ?? '', naturalDir: 'asc', width: 110, minWidth: 90, tone: () => 'muted' },
  { id: 'affected', label: 'Etkilenen', sortValue: r => r.affectedN, numeric: true, width: 96, minWidth: 80 },
  { id: 'old', label: 'Bugünkü kayıt', sortValue: r => r.oldN, numeric: true, width: 122, minWidth: 106 },
  { id: 'status', label: 'Durum', sortValue: r => r.status, naturalDir: 'asc', width: 112, minWidth: 100 },
  { id: 'since', label: 'Başlangıç', sortValue: r => r.startedAt, width: 140, minWidth: 120, tone: () => 'muted' },
];

const OLD_COLS: ColumnDef<ProblemEngineOldRow>[] = [
  { id: 'service', label: 'Servis', sortValue: r => r.service ?? '', naturalDir: 'asc', flex: true, minWidth: 180 },
  { id: 'rule', label: 'Kural', sortValue: r => r.ruleId, naturalDir: 'asc', width: 260, minWidth: 140, mono: true },
  { id: 'why', label: 'Neden yok', sortValue: r => r.verdict, naturalDir: 'asc', width: 230, minWidth: 190, tone: () => 'muted' },
  { id: 'since', label: 'Başlangıç', sortValue: r => r.startedAt, width: 140, minWidth: 120, tone: () => 'muted' },
];

/** Tek cümlelik özet: bugünkü kayıtların kaçı kaç Problemde toplandı. */
export function engineSummary(r: ProblemEngineReport): string {
  if (r.oldOpen === 0 && r.newOpen + r.newAnalysis === 0) return 'Açık sorun yok.';
  const merged = r.rows.filter(x => x.oldN > 0).length;
  const parts = [`Problemler listesinde ${r.oldOpen} açık kayıt var.`];
  if (r.both > 0) parts.push(`Yeni motor bunların ${r.both} tanesini ${merged} Problemde topluyor.`);
  if (r.newOnly > 0) parts.push(`Listede olmayan ${r.newOnly} Problem daha görüyor.`);
  return parts.join(' ');
}

/** Motorun kendi ölçümü: kaç servis ölçülüyor, kaçı öğreniyor, kaçı ölçülemiyor. */
export function coverageSentence(c: ProblemEngineCoverage): string {
  if (c.services === 0) return 'Henüz ölçülen servis yok.';
  const blind = c.services - c.measured;
  return `${c.services} servisin ${c.measured} tanesi ölçülüyor, ${c.learning} tanesi öğreniyor.`
    + (blind > 0 ? ` ${blind} servis şu an ölçülemiyor.` : '');
}

function CoverageDetails({ c, at }: { c: ProblemEngineCoverage; at: number }) {
  const [open, setOpen] = useState(false);
  return (
    <CollapsedSection title="Ölçüm ayrıntısı" open={open} onOpenChange={setOpen}>
      <KeyValue labelWidth="wide" items={[
        { id: 'routes', k: 'Endpoint', v: `${c.routes} endpoint'in ${c.routesMeasured} tanesi ölçülüyor, ${c.routesLearning} tanesi öğreniyor` },
        { id: 'narrow', k: 'Her dakika izlenen endpoint', v: c.routesNarrow },
        { id: 'dropped', k: 'Sınırı aştığı için izlenmeyen endpoint', v: c.routesDropped + c.routesUnasked },
        { id: 'scan', k: 'Son tam tarama', v: c.routeScanAgeSec > 0 ? when(at - c.routeScanAgeSec * 1e9) : null },
        { id: 'queries', k: 'Son dakikadaki sorgu', v: c.queries },
        { id: 'pending', k: 'Geçmişi okununca karar verilecek bulgu', v: c.pending },
        { id: 'unmeasured', k: 'Ölçülemeyenler', v: c.unmeasured?.join('\n') },
        { id: 'skipped', k: 'Bu dakika atlananlar', v: c.skipped?.join('\n') },
        { id: 'errors', k: 'Hatalar', v: c.errors?.join('\n') },
      ]} />
    </CollapsedSection>
  );
}

const when = (ns: number) => <span className="font-mono" title={tsLong(ns)}>{tsCompact(ns)}</span>;

function newCell(r: ProblemEngineRow, col: ColumnDef<ProblemEngineRow>) {
  switch (col.id) {
    case 'prio': return r.priority && (
      <StatusBadge status={r.priority === 'P1' ? 'critical' : r.priority === 'P2' ? 'warn' : 'unknown'} size="sm">{r.priority}</StatusBadge>
    );
    case 'title': return (
      <div>
        <div className="font-semibold">{r.title}</div>
        {r.reason && <div className="text-[length:var(--fs-xs)] text-(--text2)">{r.reason}</div>}
      </div>
    );
    case 'confidence': return CONFIDENCE[r.confidence ?? ''];
    case 'affected': return <span title={r.affected?.join('\n')}>{r.affectedN}</span>;
    case 'old': return r.oldN;
    case 'status': return r.status === 'open' ? 'Açık' : 'İnceleniyor';
    case 'since': return when(r.startedAt);
    default: return null;
  }
}

function oldCell(r: ProblemEngineOldRow, col: ColumnDef<ProblemEngineOldRow>) {
  switch (col.id) {
    case 'service': return r.service;
    case 'rule': return r.ruleId;
    case 'why': return r.verdict === 'old_only' ? 'Yeni motor sorun saymadı' : 'Bu tür henüz karşılaştırılmıyor';
    case 'since': return when(r.startedAt);
    default: return null;
  }
}

export function ProblemEngineTab() {
  const { mode, report, save } = useProblemEngine();
  const on = mode.data?.mode === 'shadow';
  const own = !!mode.data && mode.data.detect !== 'legacy';
  const r = report.data;
  const coverage = on && own && r?.detect === 'own' ? r.coverage : undefined;
  const tableState = <T,>(empty: string): DataTableStateInput<T> =>
    report.isPending ? { kind: 'loading' }
    : report.isError ? { kind: 'error', message: 'Karşılaştırma okunamadı.', onRetry: () => { void report.refetch(); } }
    : { kind: 'empty', message: empty };
  const waiting = on ? 'Henüz sonuç yok. İlk karşılaştırma birkaç dakika içinde gelir.' : 'Karşılaştırma kapalı.';
  const partial = !!r && (r.read.mlTruncated || r.read.resolvedTruncated || r.read.topologyTruncated || r.rowsDropped + r.oldRowsDropped > 0);

  return (
    <div>
      <div className="controls mb-3">
        <CheckboxField label="Yeni motoru yan yana çalıştır" hint="Problemler listesi ve bildirimler değişmez."
          checked={on} disabled={!mode.data || save.isPending}
          onCheckedChange={v => save.mutate({ mode: v ? 'shadow' : 'off' })} />
        <CheckboxField label="Sorunları kendisi bulsun"
          hint="VictoriaMetrics'e dakikada en çok 8 sorgu ekler. Problemler listesi ve bildirimler değişmez."
          checked={own} disabled={!on || save.isPending}
          onCheckedChange={v => save.mutate({ mode: 'shadow', detect: v ? 'own' : 'legacy' })} />
        <Button className="ml-auto" variant="outline" size="sm" disabled={report.isFetching}
          onClick={() => { void report.refetch(); }}>Yenile</Button>
      </div>
      {(mode.isError || save.isError) && (
        <div role="alert" className="mb-3 text-[length:var(--fs-sm)] text-(--err)">
          {apiErrorText(save.error ?? mode.error, 'Ayar okunamadı')}
        </div>
      )}
      {r && (
        <div className="mb-3 text-[length:var(--fs-sm)]">
          <div className="font-semibold">{engineSummary(r)}</div>
          <div className="mt-1 text-(--text2)">
            Son karşılaştırma <span title={tsLong(r.at)}>{tsCompact(r.at)}</span>.
            {!on && ' Motor kapalı, sonuç eski.'}
            {partial && ' Veri çok olduğu için bir bölümü eksik.'}
          </div>
          {coverage && <div className="mt-1">{coverageSentence(coverage)}</div>}
        </div>
      )}
      {r && coverage && <CoverageDetails c={coverage} at={r.at} />}
      {coverage && r?.transition && <ProblemEngineTransition t={r.transition} />}
      <div className="table-wrap">
        <DataTable<ProblemEngineRow> storageKey="settings-problem-engine-new" columns={NEW_COLS} rows={r?.rows ?? []}
          sort={{ initial: { id: 'since', dir: 'desc' } }} contentVisibility
          state={tableState(r ? 'Yeni motor açık Problem görmüyor.' : waiting)} getRowKey={x => x.id} renderCell={newCell} />
      </div>
      {!!r && r.oldRows.length > 0 && (
        <div className="mt-5">
          <SectionHead title="Yeni motorda karşılığı olmayan kayıtlar" />
          <div className="table-wrap">
            <DataTable<ProblemEngineOldRow> storageKey="settings-problem-engine-old" columns={OLD_COLS} rows={r.oldRows}
              sort={{ initial: { id: 'since', dir: 'desc' } }} contentVisibility
              state={tableState('')} getRowKey={x => x.id} renderCell={oldCell} />
          </div>
        </div>
      )}
    </div>
  );
}
