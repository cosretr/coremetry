// TraceGroupedWaterfall.tsx — v0.10.2549 (operatör önerisi ve onayı
// 2026-12-04): kısmi açılan dev trace'te "×N grupla" açıkken şelale SUNUCU
// gruplarından çizilir — bütün trace (GET /api/traces/{id}/groups, kesin
// yol tabanlı gruplama). Grup = aynı ebeveyn grubunun altında aynı (servis,
// span adı). Satır: servis rozeti, ad, ×sayı, toplam (ortalama) süre, hata;
// çubuk grubun ilk başlangıç–son bitiş aralığı (trace ölçeğinde). Genişletme
// tembel (yolun çocuk grupları istenince); "Örnekler" en yavaş + hatalı
// span'leri açar, örnek o span'in dilimine atlar (v0.10.2548 imleci).
// İstemci ×N (yüklü 5.000 span üzerinde) kısmi trace'te sayıları yanıltıyordu;
// tam trace'te istemci gruplaması aynen kalır (Trace.tsx). Tembel yüklenir.
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { Button } from '@/components/ui/Button';
import { SvcBadge } from '@/components/traces/shared';
import { useT, useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { durationNs } from '@/lib/format/duration';
import type { TraceDetailPartial, TraceGroup, TraceGroupKey } from '@/lib/types';
import { StepSamples } from './TraceStepsPanel';
import { groupBar, groupedBannerText } from './tracePartial';
import './TraceGroupedWaterfall.css';

export default function TraceGroupedWaterfall({ traceId, partial, onGroupOff, onJump }: {
  traceId: string;
  partial: TraceDetailPartial;
  onGroupOff: () => void;
  onJump: (cursor: string, spanId: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  // Bildirimin grup sayısı adım özetiyle AYNI okuma (önbellekte paylaşılır).
  const steps = useQuery({
    queryKey: ['trace-steps', traceId],
    queryFn: ({ signal }) => api.traceSteps(traceId, signal),
    staleTime: 60_000,
  });
  const t = partial.totals;
  const scale = { startNs: t?.startNs ?? 0, endNs: t?.endNs ?? 0 };
  return (
    <div className="tgw" data-testid="trace-grouped">
      <div className="trace-partial-banner" role="status" data-testid="trace-grouped-banner">
        {groupedBannerText(partial.total, steps.data?.groups, tr, lang)}
      </div>
      <div className="tgw-head">
        <span className="tgw-head__title">{tr('traceD.groups.title')}</span>
        <Button variant="secondary" size="xs" active title={tr('traceD.groups.toggleOff')} onClick={onGroupOff} data-testid="trace-grouped-toggle">
          {tr('traceD.groups.toggle')}
        </Button>
      </div>
      <GroupLevel traceId={traceId} path={[]} depth={0} scale={scale} onJump={onJump} />
    </div>
  );
}

function GroupLevel({ traceId, path, depth, scale, onJump }: {
  traceId: string; path: TraceGroupKey[]; depth: number;
  scale: { startNs: number; endNs: number };
  onJump: (cursor: string, spanId: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  const q = useQuery({
    queryKey: ['trace-groups', traceId, path],
    queryFn: ({ signal }) => api.traceGroups(traceId, path, signal),
    staleTime: 60_000,
  });
  if (q.isPending) return <div className="tgw-note"><Indent depth={depth} />…</div>;
  if (q.isError) return <div className="tgw-note"><Indent depth={depth} />{tr('traceD.groups.error')}</div>;
  const groups = q.data.groups;
  const hidden = q.data.total - groups.length;
  return (
    <>
      {groups.map(g => (
        <GroupRow key={g.orphan ? '\u0001orphans' : `${g.service}\u0000${g.name}`} traceId={traceId} path={path} group={g} depth={depth}
          // Tek kök grubu kendiliğinden açılır (trace'in asıl gövdesi onun altında).
          defaultOpen={depth === 0 && groups.length === 1} scale={scale} onJump={onJump} />
      ))}
      {(hidden > 0 || q.data.groupsCapped) && (
        <div className="tgw-note" data-testid="trace-grouped-more">
          <Indent depth={depth} />
          {hidden > 0 && tr('traceD.steps.more').replace('{n}', count(hidden, lang))}
          {q.data.groupsCapped && <> · {tr('traceD.steps.capped').replace('{n}', count(q.data.total, lang))}</>}
        </div>
      )}
    </>
  );
}

function GroupRow({ traceId, path, group: g, depth, defaultOpen, scale, onJump }: {
  traceId: string; path: TraceGroupKey[]; group: TraceGroup; depth: number; defaultOpen: boolean;
  scale: { startNs: number; endNs: number };
  onJump: (cursor: string, spanId: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  const [open, setOpen] = useState(defaultOpen);
  const [samples, setSamples] = useState(false);
  const bar = groupBar(g, scale);
  // v0.10.2553 — yetim düğümü (ebeveyni trace'te olmayan span'ler): adsız,
  // altı yetim dalı; örnek düğmesi yok (gruplar genişletilince kendi örnekleri).
  const label = g.orphan ? tr('traceD.groups.orphans') : `${g.service} · ${g.name}`;
  const key: TraceGroupKey = g.orphan ? { service: '', name: '', orphan: true } : { service: g.service, name: g.name };
  return (
    <>
      <div className="tgw-row" data-testid="trace-grouped-row">
        <div className="tgw-name">
          <Indent depth={depth} />
          {g.hasChildren
            ? <Button variant="ghost" size="xs" className="tgw-toggle" aria-expanded={open}
                aria-label={tr(open ? 'traceD.groups.collapse' : 'traceD.groups.expand').replace('{name}', label)}
                onClick={() => setOpen(v => !v)}>{open ? '▾' : '▸'}</Button>
            : <span className="tgw-toggle-spacer" aria-hidden="true" />}
          {g.orphan
            ? <span className="tgw-op" title={tr('traceD.groups.orphansTip')} data-testid="trace-grouped-orphans">{label}</span>
            : <><SvcBadge name={g.service} /><span className="tgw-op mono" title={g.name}>{g.name}</span></>}
          <span className="tgw-count">×{count(g.calls, lang)}</span>
          {g.errors > 0 && <span className="tgw-err">{tr('traceD.groups.errors').replace('{n}', count(g.errors, lang))}</span>}
          <span className="tgw-dur" title={tr('traceD.groups.avg').replace('{v}', durationNs(g.avgNs, lang))}>
            {durationNs(g.totalNs, lang)}
          </span>
          {!g.orphan && (
            <Button variant="ghost" size="xs" aria-expanded={samples} onClick={() => setSamples(v => !v)}>
              {tr('traceD.groups.samples')}
            </Button>
          )}
        </div>
        <div className="tgw-bar" title={tr('traceD.groups.barTip')}>
          <svg viewBox="0 0 1000 10" preserveAspectRatio="none" aria-hidden="true" focusable="false">
            <rect className={g.errors > 0 ? 'tgw-bar__rect is-err' : 'tgw-bar__rect'} x={bar.x} y="2" width={bar.w} height="6" />
          </svg>
        </div>
      </div>
      {samples && (
        <div className="tgw-samples"><Indent depth={depth + 1} /><StepSamples traceId={traceId} step={g} path={[...path, key]} onJump={onJump} /></div>
      )}
      {open && g.hasChildren && (
        <GroupLevel traceId={traceId} path={[...path, key]} depth={depth + 1} scale={scale} onJump={onJump} />
      )}
    </>
  );
}

function Indent({ depth }: { depth: number }) {
  return <>{Array.from({ length: depth }, (_, i) => <span key={i} className="tgw-indent" aria-hidden="true" />)}</>;
}
