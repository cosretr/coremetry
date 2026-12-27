import { useMemo, useState } from 'react';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Input } from '@/components/shadcn/input';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Empty } from '@/components/Spinner';
import { IconFlame } from '@/components/icons';
import { FlameGraph } from '@/components/FlameGraph';
import { KindBadge, kindColor, kindLabel } from '@/components/KindBadge';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { useLang, useT, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { count } from '@/lib/format/number';
import { clock } from '@/lib/format/time';
import { callerLines, callerTree, packageGroup, packageShares, profileValue, splitMethod } from '@/lib/profileMethods';
import type { ProfileCategoryBreakdown, ProfileFrameKind, ProfileHotspotRow, ProfileHotspotsResponse, ProfileUnit } from '@/lib/types';
import './profiling.css';

// Servis metot ekranı: zaman çubukları → metot tablosu (satır açılınca
// çağıranlar) ya da birleşik çağrı ağacı. Veri tek istekten gelir.

const KINDS: ProfileFrameKind[] = ['cpu', 'lock', 'io', 'sleep', 'gc'];

export function MethodHotspotsView({ service, data, value, onValue }: {
  service: string;
  data: ProfileHotspotsResponse | null | undefined;
  value: 'amount' | 'count';
  onValue: (v: 'amount' | 'count') => void;
}) {
  const t = useT();
  const lang = useLang();
  const [tab, setTab] = useState<'methods' | 'flame'>('methods');
  const [kind, setKind] = useState<ProfileFrameKind | 'all'>('all');
  if (!service) return <Empty icon={<IconFlame size={28} />} title={t('prof.pick')} />;

  // Süre türü yalnız süre profillerinde anlamlı: ayırma ve kilit tek renktir.
  const timed = data?.profileType === 'cpu' || data?.profileType === 'wall';
  const filled = !!data && data.profilesUsed > 0;
  return (
    <div className="mh">
      {filled && (
        <section className="mh-card">
          <div className="mh-bar">
            <b>{t('prof.timeline')}</b>
            {timed && <KindLegend b={data.breakdown} active={kind} onPick={setKind} lang={lang} />}
            <span className="mh-spacer" />
            <span className="cell-muted">
              {t('prof.coverage').replace('{used}', count(data.profilesUsed, lang)).replace('{total}', count(data.profilesTotal, lang))}
              {data.profilesFailed > 0 && ` · ${t('prof.skipped').replace('{n}', count(data.profilesFailed, lang))}`}
            </span>
            {data.profilesTotal > data.profilesUsed && <HelpTip text={t('prof.coverageTip')} />}
          </div>
          <Timeline data={data} timed={timed} active={kind} lang={lang} />
        </section>
      )}
      <section className="mh-card">
        <div className="mh-bar">
          <SegmentedControl aria-label={t('nav.profiling')} value={tab} onChange={setTab}
            options={[{ value: 'methods', label: t('prof.methods') }, { value: 'flame', label: t('prof.flame') }]} />
          <SegmentedControl size="sm" aria-label={t('prof.amount')} value={value} onChange={onValue}
            options={[{ value: 'amount', label: t('prof.amount') }, { value: 'count', label: t('prof.count') }]} />
        </div>
        {tab === 'flame' && filled
          ? <FlameGraph key={`${service}:${data.profileType}:${data.unit}:${data.earliest}`} root={data.flame} unit={data.unit || 'count'} />
          : <MethodTable data={data} timed={timed} kind={kind} onKind={setKind} />}
      </section>
    </div>
  );
}

function KindLegend({ b, active, onPick, lang }: {
  b: ProfileCategoryBreakdown; active: ProfileFrameKind | 'all'; onPick: (k: ProfileFrameKind | 'all') => void; lang: Lang;
}) {
  const t = useT();
  const total = KINDS.reduce((s, k) => s + b[k], 0) || 1;
  const shown = KINDS.filter(k => b[k] > 0);
  return (
    <SegmentedControl size="sm" aria-label={t('prof.kinds')} value={active}
      onChange={k => onPick(k === active ? 'all' : k)}
      options={[{ value: 'all' as const, label: t('prof.allKinds') }, ...shown.map(k => ({
        value: k,
        label: <span className="mh-key"><i style={{ background: kindColor(k) }} />{kindLabel(k)} {percent(b[k] / total, lang, { from: 'ratio', digits: 1 })}</span>,
      }))]} />
  );
}

/** Dilim başına profil ortalaması: kaç profil okunduğu yüksekliği değiştirmez. */
function Timeline({ data, timed, active, lang }: { data: ProfileHotspotsResponse; timed: boolean; active: ProfileFrameKind | 'all'; lang: Lang }) {
  const kinds = active === 'all' ? KINDS : [active];
  const slots = data.timeline.map(s => {
    const per = kinds.map(k => ({ k, v: s.profiles > 0 ? s[k] / s.profiles : 0 }));
    return { start: s.start, per, sum: per.reduce((a, p) => a + p.v, 0) };
  });
  const max = Math.max(...slots.map(s => s.sum), 1);
  const unit = data.unit || 'count';
  return (
    <>
      <div className="mh-timeline" role="img" aria-label={`max ${profileValue(max, unit, lang)}`}>
        {slots.map(s => (
          <div key={s.start} className="mh-slot" title={`${clock(s.start / 1e6)} · ${profileValue(s.sum, unit, lang)}`}>
            {s.per.map(p => p.v > 0 && (
              <i key={p.k} style={{ height: `${(p.v / max) * 100}%`, background: kindColor(timed ? p.k : 'cpu') }} />
            ))}
          </div>
        ))}
      </div>
      <div className="mh-axis"><span>{clock(slots[0].start / 1e6)}</span><span>{clock(slots[slots.length - 1].start / 1e6)}</span></div>
    </>
  );
}

function MethodTable({ data, timed, kind, onKind }: {
  data: ProfileHotspotsResponse | null | undefined; timed: boolean; kind: ProfileFrameKind | 'all'; onKind: (k: 'all') => void;
}) {
  const t = useT();
  const lang = useLang();
  const [text, setText] = useState('');
  const [pkg, setPkg] = useState('');
  const [open, setOpen] = useState('');
  const all = useMemo(() => data?.hotspots ?? [], [data]);
  const packages = useMemo(() => packageShares(all).slice(0, 20), [all]);
  const total = data?.totalSamples || 1;
  const unit: ProfileUnit = data?.unit || 'count';
  const rows = useMemo(() => {
    const f = text.trim().toLowerCase().replaceAll('/', '.');
    return all.filter(h => (kind === 'all' || !timed || h.kind === kind)
      && (!pkg || packageGroup(h.name) === pkg)
      && (!f || h.name.toLowerCase().replaceAll('/', '.').includes(f)));
  }, [all, kind, timed, pkg, text]);
  const cols = useMemo<ColumnDef<ProfileHotspotRow>[]>(() => [
    { id: 'method', label: t('prof.method'), sortValue: h => splitMethod(h.name).method, naturalDir: 'asc', width: 520, minWidth: 220 },
    { id: 'self', label: t('prof.self'), sortValue: h => h.self, numeric: true, width: 230 },
    { id: 'total', label: t('prof.total'), sortValue: h => h.total, numeric: true, width: 170 },
    { id: 'paths', label: t('prof.paths'), sortValue: h => h.paths, numeric: true, width: 80 },
  ], [t]);
  const top = Math.max(...rows.map(h => h.self), 1);
  const state: DataTableStateInput<ProfileHotspotRow> =
    data === undefined ? { kind: 'loading' }
    : data === null ? { kind: 'error', message: t('prof.error') }
    : all.length === 0 ? { kind: 'empty', message: t('prof.empty') }
    : { kind: 'no-match', onClearFilters: () => { setText(''); setPkg(''); onKind('all'); } };
  const cell = (h: ProfileHotspotRow, col: ColumnDef<ProfileHotspotRow>) => {
    if (col.id === 'paths') return count(h.paths, lang);
    switch (col.id) {
      case 'method': {
        const { pkg: p, method } = splitMethod(h.name);
        return (
          <span title={h.file ? `${h.name}\n${h.file}${h.line ? `:${h.line}` : ''}` : h.name}>
            <span className="mh-caret" aria-hidden="true">{open === h.name ? '▾' : '▸'}</span>
            <b className="mono">{method}</b>{timed && <KindBadge kind={h.kind} />}
            {p && <span className="mh-pkg cell-muted">{p}</span>}
          </span>
        );
      }
      case 'total': return (
        <span>
          {percent(h.total / total, lang, { from: 'ratio', digits: 1 })} <span className="cell-muted">{profileValue(h.total, unit, lang)}</span>
        </span>
      );
      default: return (
        <span className="mh-self">
          <span className="mh-track"><i style={{ width: `${(h.self / top) * 100}%`, background: kindColor(timed ? h.kind : 'cpu') }} /></span>
          <b>{percent(h.self / total, lang, { from: 'ratio', digits: 1 })}</b>
          <span className="cell-muted">{profileValue(h.self, unit, lang)}</span>
        </span>
      );
    }
  };
  return (
    <>
      <div className="mh-bar">
        <Input type="search" className="mh-search bg-field dark:bg-field" value={text} onChange={e => setText(e.target.value)}
          placeholder={t('prof.filter')} aria-label={t('prof.filter')} />
        <NativeSelect className="bg-field dark:bg-field" value={pkg} onChange={e => setPkg(e.target.value)} aria-label={t('prof.package')}>
          <NativeSelectOption value="">{t('prof.allPackages')}</NativeSelectOption>
          {packages.map(p => <NativeSelectOption key={p.pkg} value={p.pkg}>{p.pkg} · {percent(p.self / total, lang, { from: 'ratio', digits: 1 })}</NativeSelectOption>)}
        </NativeSelect>
        <HelpTip text={t('prof.selfTip')} />
      </div>
      <DataTable<ProfileHotspotRow>
        storageKey="service-methods" columns={cols} rows={rows} sort={{ initial: { id: 'self', dir: 'desc' } }}
        state={state} getRowKey={h => h.name} renderCell={cell} ariaLabel={t('prof.methods')}
        openRow={{ isOpen: h => open === h.name, onActivate: h => setOpen(open === h.name ? '' : h.name) }}
        detail={{ isOpen: h => open === h.name, cellClassName: () => 'row-detail', render: h => data && <Callers data={data} row={h} unit={unit} /> }}
      />
    </>
  );
}

function Callers({ data, row, unit }: { data: ProfileHotspotsResponse; row: ProfileHotspotRow; unit: ProfileUnit }) {
  const t = useT();
  const lang = useLang();
  const tree = useMemo(() => callerTree(data.flame, row.name), [data.flame, row.name]);
  const lines = useMemo(() => callerLines(tree), [tree]);
  if (lines.length === 0) return <span className="cell-muted">{t(tree.value > 0 ? 'prof.entry' : 'prof.noCallers')}</span>;
  return (
    <div className="mh-callers">
      <b>{t('prof.callers')}</b>
      {lines.map((l, i) => {
        const { pkg, method } = splitMethod(l.name);
        return (
          <div key={i} className="mh-caller" title={l.name}>
            <span className="num">{percent(l.value / tree.value, lang, { from: 'ratio', digits: 0 })}</span>
            <span className="num cell-muted">{profileValue(l.value, unit, lang)}</span>
            <span className="mono" style={{ paddingLeft: l.depth * 14 }}>↳ {method} <span className="cell-muted">{pkg}</span></span>
          </div>
        );
      })}
    </div>
  );
}
