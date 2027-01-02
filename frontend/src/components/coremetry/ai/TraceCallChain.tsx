// TraceCallChain — CoSRE trace kartı "Ne oldu" (operatör onaylı: docs/frontend/mockups/
// cosre-cagri-zinciri-once-sonra.html, "Sonra"). Art arda çağrılar tek durak çizgisi: servis bir kez yazılır,
// aradaki satır işlemi, sonucu ve süreyi taşır. Hangi bağlantının çizileceğine lib/traceCallChain karar verir.
import '@/styles/traceCallChain.css';
import { fmtTraceMs } from '@/lib/traceNarrative';
import { traceCallChain, type ChainCall, type ChainItem, type ChainRail, type ChainSeg, type ChainStop } from '@/lib/traceCallChain';
import type { TraceEvidenceFlow } from '@/lib/types';

const seg = (name: string, s: ChainSeg | undefined) =>
  s && <i className={`tcc-${name}${s.bad ? ' is-bad' : ''}${s.dash ? ' is-dash' : ''}`} />;

/** Yalnız çizim; anlamı metin taşır. */
function Rail({ rail, node, bad, head }: { rail: ChainRail; node?: 'stop' | 'step'; bad?: boolean; head?: boolean }) {
  return (
    <span className={`tcc-rail tcc-rail--${node ?? 'through'}`} aria-hidden="true">
      {seg('side', rail.side)}{seg('fork', rail.fork)}{seg('join', rail.join)}{seg('in', rail.in)}{seg('out', rail.out)}
      {head && rail.in && !rail.in.dash && seg('head', rail.in)}
      {head && rail.join && seg('head tcc-head--side', rail.join)}
      {node && <i className={`tcc-node tcc-node--${node}${bad ? ' is-bad' : ''}`} />}
    </span>
  );
}

export function TraceCallChain({ rows, slowestRow, slowTag, separateSlowest, tr, originTag }: {
  rows: readonly TraceEvidenceFlow[];
  /** en yavaş adımın satırı; yoksa -1 */
  slowestRow: number;
  slowTag?: string;
  /** en yavaş adım zincirde yoktu, sona ayrı satır olarak eklendi */
  separateSlowest: boolean;
  tr: (k: string) => string;
  /** verilirse "hatanın kaynağı" yerine (istek başarılıysa "yan hata") */
  originTag?: string;
}) {
  const fill = (k: string, v: Record<string, string | number>) => tr(k).replace(/\{(\w+)\}/g, (_m, x: string) => String(v[x] ?? ''));

  const tags = (row: number) => {
    const origin = rows[row].errOrigin;
    const slow = row === slowestRow && slowTag;
    return (origin || slow) && (
      <span className="tcc-tags">
        {origin && <span className="tcc-tag tcc-bad" data-tc-origin="">{originTag ?? tr('ai.tc.flow.origin')}</span>}
        {slow && <span className="tcc-tag tcc-mut" data-tc-slowtag="">{slowTag}</span>}
      </span>
    );
  };
  const tint = (row: number | undefined) => (row !== undefined && rows[row].errOrigin ? ' is-origin' : '');

  const stop = (s: ChainStop, key: number) => (
    <li key={key} className={`tcc-row${tint(s.row)}`}>
      <Rail rail={s.rail} node="stop" bad={s.bad} head />
      <div className="tcc-stop">
        {s.gap && <span className="sr-only">{tr('ai.tc.flow.gap')}: </span>}
        <b className="tcc-name">{s.name}</b>
        {s.row !== undefined && tags(s.row)}
      </div>
    </li>
  );

  const call = (c: ChainCall, key: number) => {
    const r = rows[c.row];
    const separate = separateSlowest && c.row === rows.length - 1;
    return (
      <li key={key} className={`tcc-row${tint(c.row)}`} data-tc-flowrow={separate ? undefined : c.row + 1} data-tc-slowest={separate ? '' : undefined}>
        <Rail rail={c.rail} node={c.inner ? 'step' : undefined} bad={c.bad} />
        <div className="tcc-call">
          <div className="tcc-top">
            <span className={`tcc-no${c.bad ? ' tcc-bad' : ''}`}>{c.row + 1}</span>
            <span className="mono tcc-op" data-tc-op="">{r.op}</span>
            <span className={`tcc-res ${c.bad ? 'tcc-bad' : 'tcc-ok'}`} data-tc-result="">{r.result} · {fmtTraceMs(r.durMs)}</span>
          </div>
          {c.inner && <span className="sr-only">{tr('ai.tc.flow.inner')}</span>}
          {r.okUnderFail && <div className="tcc-hint" data-tc-okunder="">{fill('ai.tc.flow.okUnderFail', { result: r.result })}</div>}
          {c.inner && tags(c.row)}
        </div>
      </li>
    );
  };

  const item = (x: ChainItem, key: number) => {
    if (x.t === 'stop') return stop(x, key);
    if (x.t === 'call') return call(x, key);
    if (x.t === 'skip') {
      return (
        <li key={key} className="tcc-row">
          <Rail rail={x.rail} />
          <span className="tcc-hint tcc-skip">{fill('ai.tc.flow.skipped', { n: x.n })}</span>
        </li>
      );
    }
    const first = x.items.find((i): i is ChainCall => i.t === 'call');
    return (
      <li key={key} className="tcc-arm" data-tc-arm={x.kind}>
        <div className={`tcc-row${tint(first?.row)}`}>
          <Rail rail={x.linked ? { side: x.rail.side } : { side: x.rail.side, out: { bad: x.bad } }} node={x.linked ? undefined : 'stop'} />
          <span className="tcc-hint tcc-from">{fill(`ai.tc.flow.${x.kind}`, { n: x.inside ?? '' })} · <b>{x.from}</b></span>
        </div>
        <ol className="tcc">{x.items.map(item)}</ol>
      </li>
    );
  };

  return <ol className="tcc tcc--root" data-tc-flowbox="">{traceCallChain(rows, tr('ai.tc.flow.client'), separateSlowest).map(item)}</ol>;
}
