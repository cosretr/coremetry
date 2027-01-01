import { Link } from 'react-router';
import { useT } from '@/lib/i18n';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import type { ProblemEngineMissed, ProblemEngineTransition as Transition } from '@/lib/types';
import { tsCompact, tsLong } from '@/lib/utils';

// Yeni motora geçiş kararının verisi: kaç gündür kesintisiz ölçüyor, hangi
// P1'leri kaçırdı, günde kaç Problem açıyor.

/** chstore.EngineReadyDays ile aynı. */
export const READY_DAYS = 7;
const DAY_NS = 86_400e9;

/** Kendi tespitiyle kesintisiz tam gün. */
export function ownDays(t: Transition): number {
  return Math.max(0, Math.floor((t.lastAt - t.ownSince) / DAY_NS));
}

export function missedCount(t: Transition): number {
  return t.missed.filter(m => !m.pending).length + (t.missedDropped ?? 0);
}

/** Kararın üç cümlesi. */
export function transitionSentences(t: Transition): string[] {
  const days = ownDays(t);
  const since = days === 0 ? 'Yeni motor sorunları bir günden kısa süredir kendisi buluyor.'
    : `Yeni motor sorunları ${days} gündür kesintisiz kendisi buluyor.`;
  const out = [days >= READY_DAYS ? since : `${since} Karar için en az ${READY_DAYS} gün gerekir.`];
  const p1 = t.days.reduce((n, d) => n + d.oldP1, 0);
  const missed = missedCount(t);
  if (missed > 0) out.push(`Bugünkü motorun P1 saydığı ${missed} kaydı yeni motor hiç açmadı. Aşağıdan tek tek bak.`);
  else if (p1 > 0) out.push(`Bugünkü motorun P1 saydığı ${p1} kaydın hepsini yeni motor da açtı.`);
  else out.push('Bu sürede bugünkü motor hiç P1 açmadı.');
  const sum = (k: 'old' | 'new') => t.days.reduce((n, d) => n + d[k], 0);
  out.push(`Son günlerde bugünkü motor ${sum('old')}, yeni motor ${sum('new')} Problem açtı.`);
  return out;
}

/** Bildirim açık olsaydı kaç mesaj giderdi. */
export function wouldSentence(t: Transition | undefined, tr: ReturnType<typeof useT>): string {
  const days = t?.days ?? [];
  if (days.length === 0) return tr('problemEngine.notify.none');
  const sum = (k: 'would' | 'wouldP1') => days.reduce((n, d) => n + (d[k] ?? 0), 0);
  return tr('problemEngine.notify.would').replace('{days}', String(days.length))
    .replace('{n}', String(sum('would'))).replace('{p1}', String(sum('wouldP1')));
}

/** Karar şartlarından eksik kalanlar; boşsa hepsi tamam. */
export function switchBlockers(t: Transition | undefined): string[] {
  if (!t) return ['Yeni motor sorunları henüz kendisi bulmuyor. Kaç gün koştuğu ve hangi P1\'leri kaçırdığı bilinmiyor.'];
  const out: string[] = [];
  const days = ownDays(t);
  if (days < READY_DAYS) out.push(`Yeni motor kesintisiz ${days} gün koştu, en az ${READY_DAYS} gün gerekir.`);
  const missed = missedCount(t);
  if (missed > 0) out.push(`Bugünkü motorun P1 saydığı ${missed} kaydı yeni motor hiç açmadı. Bunlara tek tek bakılmalı.`);
  return out;
}

/** Sayıların neyi kapsamadığı ve karar 9'un ölçümü. */
export function transitionNote(t: Transition): string {
  const c = t.clusters;
  return "Senin yazdığın kurallar, SLO, öz sağlık ve sunucu kayıtları sayılmaz: onlar geçişte değişmez. Hatalar sayfasındaki P1'ler de bu sayılara girmez."
    + (c && c.services > 0
      ? ` ${c.services} servis birden çok cluster'da çalışıyor; her cluster'ı ayrı izlemek yaklaşık ${c.series} ek seri okutur.` : '');
}

type Day = Transition['days'][number];
const DAY_COLS: ColumnDef<Day>[] = [
  { id: 'day', label: 'Gün', sortValue: r => r.day, width: 120, minWidth: 100, mono: true },
  { id: 'old', label: 'Bugünkü motor', sortValue: r => r.old, numeric: true, width: 124, minWidth: 110 },
  { id: 'oldP1', label: 'Bunun P1 olanı', sortValue: r => r.oldP1, numeric: true, width: 128, minWidth: 110 },
  { id: 'new', label: 'Yeni motor', sortValue: r => r.new, numeric: true, width: 110, minWidth: 96 },
];
const dayCell = (r: Day, col: ColumnDef<Day>) => r[col.id as 'day' | 'old' | 'oldP1' | 'new'];

const MISSED_COLS: ColumnDef<ProblemEngineMissed>[] = [
  { id: 'service', label: 'Servis', sortValue: r => r.service ?? '', naturalDir: 'asc', flex: true, minWidth: 180 },
  { id: 'rule', label: 'Kural', sortValue: r => r.ruleId, naturalDir: 'asc', width: 260, minWidth: 140, mono: true },
  { id: 'reason', label: 'Neden P1', sortValue: r => r.reason ?? '', naturalDir: 'asc', width: 220, minWidth: 140, tone: () => 'muted' },
  { id: 'closed', label: 'Durum', sortValue: r => (r.closed ? 1 : 0), width: 96, minWidth: 84 },
  { id: 'since', label: 'Başlangıç', sortValue: r => r.startedAt, width: 140, minWidth: 120, tone: () => 'muted' },
];

function missedCell(r: ProblemEngineMissed, col: ColumnDef<ProblemEngineMissed>) {
  switch (col.id) {
    case 'service': return <Link to={`/problem?id=${encodeURIComponent(r.id)}`}>{r.service || r.id}</Link>;
    case 'rule': return r.ruleId;
    case 'reason': return r.reason;
    case 'closed': return r.closed ? 'Kapandı' : 'Açık';
    case 'since': return <span className="font-mono" title={tsLong(r.startedAt)}>{tsCompact(r.startedAt)}</span>;
    default: return null;
  }
}

export function ProblemEngineTransition({ t }: { t: Transition }) {
  const tr = useT();
  const missed = t.missed.filter(m => !m.pending);
  return (
    <section className="mb-5">
      <SectionHead title={tr('problemEngine.transition')} />
      {transitionSentences(t).map(s => <p key={s} className="mb-1 text-[length:var(--fs-sm)]">{s}</p>)}
      <div className="table-wrap mt-2 max-w-[520px]">
        <DataTable<Day> storageKey="settings-problem-engine-days" columns={DAY_COLS} rows={t.days}
          sort={{ initial: { id: 'day', dir: 'desc' } }} state={{ kind: 'empty', message: '' }} getRowKey={x => x.day} renderCell={dayCell} />
      </div>
      <p className="mt-2 text-[length:var(--fs-xs)] text-(--text2)">{transitionNote(t)}</p>
      {missed.length > 0 && (
        <div className="mt-3">
          <SectionHead title={tr('problemEngine.missed')} />
          <div className="table-wrap">
            <DataTable<ProblemEngineMissed> storageKey="settings-problem-engine-missed" columns={MISSED_COLS} rows={missed}
              sort={{ initial: { id: 'since', dir: 'desc' } }} contentVisibility
              state={{ kind: 'empty', message: '' }} getRowKey={x => x.id} renderCell={missedCell} />
          </div>
        </div>
      )}
    </section>
  );
}
