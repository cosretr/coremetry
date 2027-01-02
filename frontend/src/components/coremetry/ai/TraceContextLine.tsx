// TraceContextLine — CoSRE panelinin üst satırı: açıklanan trace'in bağlamı tek satırda, tıklayınca tam değerler
// (operatör onayı 2027-01-02). Veri ve kurallar TraceContextStrip ile aynı: bilinmeyen alan çizilmez.
import { useMemo } from 'react';
import '@/styles/cosreChat.css';
import { ChevronDown } from 'lucide-react';
import { tCosre as tr } from '@/components/ai/capabilityHints';
import { formatTraceClock, formatTraceWindow, type TraceAiContext } from '@/lib/traceAiContext';

export function TraceContextLine({ traceId, ctx }: { traceId: string; ctx: TraceAiContext | null }) {
  const win = useMemo(() => (ctx ? formatTraceWindow(ctx.fromNs, ctx.toNs) : null), [ctx]);
  const clusterNs = [ctx?.cluster, ctx?.namespace].filter(Boolean).join(' / ');
  const span = ctx?.spanId ? ctx.spanName || ctx.spanId.slice(0, 8) : '';
  const start = win && ctx ? formatTraceClock(ctx.fromNs)?.time.slice(0, 8) : '';
  const rows: [string, string | undefined, string?][] = [
    ['ai.ctx.trace', traceId],
    ['ai.ctx.span', ctx?.spanId && (ctx.spanName ? `${ctx.spanName} · ${ctx.spanId}` : ctx.spanId)],
    ['ai.ctx.service', ctx?.service, ctx?.version && tr('ai.ctx.version').replace('{v}', ctx.version)],
    ['ai.ctx.env', ctx?.env], ['ai.ctx.clusterNs', clusterNs], ['ai.ctx.window', win?.text, win?.tzLabel],
  ];
  return (
    <details className="cosre-ctx" aria-label={tr('ai.ctx.aria')}>
      <summary title={tr('ai.ctx.open')}>
        <span className="cosre-ctx__line">
          <span>{tr('ai.ctx.trace')} <span className="mono">{traceId.slice(0, 8)}</span></span>
          {[span, ctx?.service, ctx?.env, start, clusterNs].filter(Boolean).map((v, i) => <span key={i}>{v}</span>)}
        </span>
        <ChevronDown size={16} aria-hidden="true" />
      </summary>
      <dl className="cosre-dl">
        {rows.filter(r => r[1]).map(([k, v, extra]) => (
          <div key={k}><dt>{tr(k)}</dt><dd>{v}{extra && <span className="cosre-ctx__more"> {extra}</span>}</dd></div>
        ))}
      </dl>
    </details>
  );
}
