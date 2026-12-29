// TraceGroupedWaterfall.tsx — v0.10.2549 (operatör önerisi ve onayı
// 2026-12-04): kısmi açılan dev trace'te "×N grupla" açıkken şelale SUNUCU
// gruplarından çizilir — bütün trace (GET /api/traces/{id}/groups, kesin
// yol tabanlı gruplama). Grup = aynı ebeveyn grubunun altında aynı (servis,
// span adı). Genişletme tembel (yolun çocuk grupları istenince).
//
// v0.10.2554 (operatör: "daha çok eski satır içi ×N şeklinde gösterimi
// istemiştim") — gruplar artık KLASİK şelalenin kendisiyle çizilir
// (components/TraceWaterfall, `serverGroups`): aynı satır, aynı çubuk, aynı
// ×N rozeti, aynı "×N grupla" çipi. Her grup sentetik bir SpanRow'dur (çubuk
// = grubun ilk başlangıç–son bitiş aralığı). "Örnekler" düğmesi her satırdan
// kalktı: satıra tıklayınca grubun özeti ile en yavaş + hatalı örnekler
// satırın ALTINDA açılır (klasik satır içi ayrıntı); örnek o span'in dilimine
// atlar (v0.10.2548 imleci). Tam trace'te istemci gruplaması aynen
// (Trace.tsx). Tembel yüklenir.
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useQueries, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { TraceWaterfall, type WfServerGroups } from '@/components/TraceWaterfall';
import { useTraceSvcColors } from '@/components/traces/shared';
import { useT, useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { durationNs } from '@/lib/format/duration';
import type { SpanRow, TraceDetailPartial, TraceGroup, TraceGroupKey, TraceGroups } from '@/lib/types';
import { StepSamples } from './TraceStepsPanel';
import { groupedBannerText, groupPathId, groupRowKey, groupSpanRow } from './tracePartial';
import './TraceGroupedWaterfall.css';

interface Levels { data: (TraceGroups | undefined)[]; status: UseQueryResult['status'][] }
// Modül düzeyinde: useQueries sonucu değişmedikçe aynı nesne döner (memo anahtarı).
const combineLevels = (rs: UseQueryResult<TraceGroups>[]): Levels => ({ data: rs.map(r => r.data), status: rs.map(r => r.status) });

interface Model {
  spans: SpanRow[];
  groups: Map<string, { group: TraceGroup; path: TraceGroupKey[] }>;
  server: Omit<WfServerGroups, 'onExpand'>;
  /** Tavanlı düzeyler: "+N grup daha" notu (ebeveyn etiketiyle). */
  more: { id: string; label: string; hidden: number; capped: number }[];
  failed: Set<string>;
}

function buildModel(traceId: string, open: TraceGroupKey[][], levels: Levels, orphanLabel: string): Model {
  const m: Model = {
    spans: [], groups: new Map(), more: [], failed: new Set(),
    server: { info: new Map(), lazy: new Set(), loading: new Set() },
  };
  const info = new Map<string, { count: number; totalNs: number; avgNs: number; maxNs: number; errors: number }>();
  const loaded = new Set<string>();
  const loading = new Set<string>();
  open.forEach((path, i) => {
    const pid = groupPathId(path);
    const d = levels.data[i];
    if (!d) {
      if (levels.status[i] === 'error') m.failed.add(pid); else loading.add(pid);
      return;
    }
    loaded.add(pid);
    for (const g of d.groups) {
      const cp = [...path, groupRowKey(g)];
      const id = groupPathId(cp);
      m.groups.set(id, { group: g, path: cp });
      m.spans.push(groupSpanRow(traceId, id, path.length > 0 ? pid : '', g, orphanLabel));
      info.set(id, { count: g.calls, totalNs: g.totalNs, avgNs: g.avgNs, maxNs: g.maxNs, errors: g.errors });
    }
    const hidden = d.total - d.groups.length;
    if (hidden > 0 || d.groupsCapped) {
      const parent = m.groups.get(pid)?.group;
      m.more.push({
        id: pid, hidden, capped: d.groupsCapped ? d.total : 0,
        label: !parent ? '' : parent.orphan ? orphanLabel : `${parent.service} · ${parent.name}`,
      });
    }
  });
  const lazy = new Set<string>();
  m.groups.forEach((v, id) => { if (v.group.hasChildren && !loaded.has(id)) lazy.add(id); });
  m.server = { info, lazy, loading };
  return m;
}

export default function TraceGroupedWaterfall({ traceId, partial, onGroupOff, onJump, svcColors }: {
  traceId: string;
  partial: TraceDetailPartial;
  /** Sayfanın servis renkleri; açılan düzeylerin yeni servisleri bunlara çakışmaz. */
  svcColors?: ReadonlyMap<string, string>;
  onGroupOff: () => void;
  onJump: (cursor: string, spanId: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  const qc = useQueryClient();
  // Bildirimin grup sayısı adım özetiyle AYNI okuma (önbellekte paylaşılır).
  const steps = useQuery({
    queryKey: ['trace-steps', traceId],
    queryFn: ({ signal }) => api.traceSteps(traceId, signal),
    staleTime: 60_000,
  });
  // Açılmış yollar; kök ([]) her zaman. Katlama şelalenin kendi durumudur
  // (yüklenen düzey bellekte kalır, yeniden açınca istek gitmez).
  const [open, setOpen] = useState<TraceGroupKey[][]>([[]]);
  const [selected, setSelected] = useState<string | null>(null);
  const levels = useQueries({
    queries: open.map(path => ({
      queryKey: ['trace-groups', traceId, path],
      queryFn: ({ signal }: { signal: AbortSignal }) => api.traceGroups(traceId, path, signal),
      staleTime: 60_000,
    })),
    combine: combineLevels,
  });
  const orphanLabel = tr('traceD.groups.orphans');
  const model = useMemo(() => buildModel(traceId, open, levels, orphanLabel), [traceId, open, levels, orphanLabel]);

  const colors = useTraceSvcColors(model.spans, undefined, svcColors);

  // Tek kök grubu kendiliğinden açılır (trace'in asıl gövdesi onun altında).
  const root = levels.data[0];
  useEffect(() => {
    if (!root || root.groups.length !== 1 || !root.groups[0].hasChildren) return;
    setOpen(o => (o.length === 1 ? [[], [groupRowKey(root.groups[0])]] : o));
  }, [root]);

  const onExpand = useCallback((id: string) => {
    const hit = model.groups.get(id);
    if (!hit) return;
    // Yüklenemeyen düzey: yeniden tıklamak yeniden dener.
    if (model.failed.has(id)) void qc.refetchQueries({ queryKey: ['trace-groups', traceId, hit.path], exact: true });
    setOpen(o => (o.some(p => groupPathId(p) === id) ? o : [...o, hit.path]));
  }, [model, qc, traceId]);
  const server = useMemo<WfServerGroups>(() => ({ ...model.server, onExpand }), [model, onExpand]);

  const renderDetail = (id: string) => {
    const hit = model.groups.get(id);
    if (!hit) return null;
    const g = hit.group;
    const stat = (k: string, v: string) => <span><span className="tgw-stat__k">{tr(k)}</span> {v}</span>;
    return (
      <div className="tgw-detail" data-testid="trace-grouped-detail">
        <div className="tgw-stats">
          {stat('traceD.steps.col.calls', count(g.calls, lang))}
          {stat('traceD.steps.col.total', durationNs(g.totalNs, lang))}
          {stat('traceD.steps.col.avg', durationNs(g.avgNs, lang))}
          {stat('traceD.steps.col.max', durationNs(g.maxNs, lang))}
          {g.errors > 0 && <span className="tgw-err">{tr('traceD.groups.errors').replace('{n}', count(g.errors, lang))}</span>}
        </div>
        {/* Yetim düğümü adsızdır: örnekleri altındaki gruplar açılınca. */}
        {g.orphan
          ? <span className="trace-nav__note">{tr('traceD.groups.orphansTip')}</span>
          : <StepSamples traceId={traceId} step={g} path={hit.path} onJump={onJump} />}
      </div>
    );
  };

  return (
    <div className="tgw" data-testid="trace-grouped">
      <div className="trace-partial-banner" role="status" data-testid="trace-grouped-banner">
        {groupedBannerText(partial.total, steps.data?.groups, tr, lang)}
      </div>
      {model.more.map(n => (
        <div key={n.id} className="tgw-note" data-testid="trace-grouped-more">
          {n.label && <span className="mono">{n.label}:</span>}
          {n.hidden > 0 && <span>{tr('traceD.steps.more').replace('{n}', count(n.hidden, lang))}</span>}
          {n.capped > 0 && <span>{tr('traceD.steps.capped').replace('{n}', count(n.capped, lang))}</span>}
        </div>
      ))}
      {model.failed.size > 0 && <div className="tgw-note" role="alert">{tr('traceD.groups.error')}</div>}
      {model.spans.length === 0
        ? (model.failed.size === 0 && <div className="tgw-note">…</div>)
        : (
          <TraceWaterfall spans={model.spans} selectedId={selected} svcColors={colors}
            onSelect={id => setSelected(prev => (prev === id ? null : id))}
            groupSimilar onGroupSimilarChange={on => { if (!on) onGroupOff(); }}
            serverGroups={server} renderDetail={renderDetail} />
        )}
    </div>
  );
}
