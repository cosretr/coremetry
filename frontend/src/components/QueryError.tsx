import { Empty } from './Spinner';
import { Button } from './ui/Button';
import { uiT, useLang } from '@/lib/i18n';
import { readErrorMessage, readErrorRaw } from '@/lib/readError';

// QueryError — v0.9.858 (UX denetimi K6). The one error state for a failed
// read, so "the query failed" can never again be rendered as "there is no
// data".
//
// The bug class this closes was the audit's widest: ~12 surfaces caught the
// error and collapsed it into the EMPTY branch. The three most expensive:
//
//   • /services printed "No services yet — point your OTLP exporter at the
//     collector". A backend outage was presented as an INSTRUMENTATION
//     problem, sending the operator to the collector for hours.
//   • /traces aggregate rendered nothing at all — no spinner, no message.
//   • /problems exception list rendered nothing at all, which reads as
//     "no exceptions, we're clean". Signal loss, in the one place that
//     exists to show signal.
//
// Plus: /alerts offered "No alert rules" + a "+ New rule" CTA, /slos "No SLOs
// defined", /monitors "No monitors yet", Settings→Channels "No channels yet",
// the metric catalogue "No metrics match", and the Service page silently
// shedding sections.
//
// The tri-state contract (`undefined` = loading, `null` = failed, value =
// data) was already documented and honoured on ~30 surfaces; these had simply
// never been converted. The template is Traces' list leg (v0.9.6xx): say it
// failed, show what the server said, offer a retry.
//
// `onRetry` is optional but strongly preferred — an error state with no way
// forward is only marginally better than a wrong empty state.
export function QueryError({ title, message, error, noRange, data, onRetry, children }: {
  /** Defaults to the Traces wording; override when a page has a better noun. */
  title?: string;
  /** Server/exception text. Rendered verbatim — operators paste these. */
  message?: string | null;
  /** İsteğin hatası: başlık hatanın türüne göre düz cümle, ham metin altta (lib/readError). */
  error?: unknown;
  noRange?: boolean;
  /** Liste değil, grafik ya da tek kayıt okunuyordu. */
  data?: boolean;
  onRetry?: () => void;
  children?: React.ReactNode;
}) {
  const lang = useLang(); // uiT kanca değil: dil değişince yeniden çiz
  return (
    <Empty icon="⚠" title={title ?? (error ? readErrorMessage(error, lang, noRange, data) : uiT('ui.m.queryFailed'))}
      action={onRetry ? <Button variant="secondary" size="sm" onClick={onRetry}>{uiT('ui.m.retry')}</Button> : undefined}>
      <span>
        {children ?? (error ? null : uiT('ui.m.theQueryErroredOrTimedOut'))}
      </span>
      {error ? <span className="read-err-raw mono">{readErrorRaw(error)}</span> : null}
      {message && (
        <span className="mono" style={{
          display: 'block', fontSize: 12, color: 'var(--text2)',
          wordBreak: 'break-word', marginTop: 8,
        }}>{message}</span>
      )}
    </Empty>
  );
}

// QueryErrorInline — the same honesty in a card body / chart slot, where a
// full Empty block would blow the layout out. Used where the failing read
// backs one panel rather than the page (Service RED charts, problem-detail
// occurrence chart, sample panels).
export function QueryErrorInline({ text, onRetry }: { text?: string; onRetry?: () => void }) {
  useLang(); // uiT kanca değil: dil değişince yeniden çiz
  return (
    <div style={{ color: 'var(--warn)', fontSize: 12, display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
      <span>⚠ {text ?? uiT('ui.m.queryFailedThisIsAnError')}</span>
      {onRetry && <Button variant="ghost" size="sm" onClick={onRetry}>{uiT('ui.m.retry')}</Button>}
    </div>
  );
}
