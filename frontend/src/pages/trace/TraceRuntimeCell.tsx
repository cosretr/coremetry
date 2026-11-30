// TraceRuntimeCell — v0.10.2516 — Trace › Metrics "Runtime" görünümünün Heap /
// GC / DB havuzu hücresi. TraceMetricCell'in deseni: sparkline (süs,
// aria-hidden, trace anı işaretli) + değer; ipucu tüm hücrede (değer + kaynak
// etiketi). Hücrede rozet / çip yok; eksik değer soluk "—" (sıfır asla).
import { Tooltip } from '@/components/ui';
import { Sparkline } from '@/components/Sparkline';
import { Skeleton } from '@/components/Skeleton';
import { useLang } from '@/lib/i18n';
import { rtCellText, rtStateTip, type RtCell, type RtCellState } from './traceRuntime';

export function TraceRuntimeCell({ state, which }: { state: RtCellState; which: RtCell }) {
  const lang = useLang();
  if (state.kind === 'loading') {
    return (
      <span className="tpm-mcell" role="img" aria-label={rtStateTip(state, lang)}>
        <Skeleton width={48} height={8} inline />
      </span>
    );
  }
  if (state.kind !== 'ok') {
    return (
      <Tooltip content={rtStateTip(state, lang)}>
        <span className="tpm-mcell">—</span>
      </Tooltip>
    );
  }
  const { text, tip } = rtCellText(which, state, lang);
  const finite = state.series.filter((v): v is number => v != null && Number.isFinite(v));
  const smax = finite.length ? Math.max(...finite) : 0;
  const domainMax = Math.max(state.ref ?? 0, smax) || undefined;
  const color = state.level === 'err' ? 'var(--err)' : state.level === 'warn' ? 'var(--warn)' : 'var(--text3)';
  // TraceMetricCell kuralı: mutlak değer (limitsiz heap, "852 MiB") hücrenin tamamını
  // alır — sparkline yalnız oran / kısa değer varken (limitli heap, GC payı, havuz).
  const spark = finite.length > 1 && (which !== 'heap' || (state.ref ?? 0) > 0);
  return (
    <Tooltip content={tip}>
      <span className="tpm-mcell">
        {spark && (
          <span className="tpm-spark" aria-hidden="true">
            <Sparkline values={state.series} width={40} height={16} color={color} domainMax={domainMax} markerAt={state.markAt} />
          </span>
        )}
        <span className="tpm-mval">{text}</span>
      </span>
    </Tooltip>
  );
}
