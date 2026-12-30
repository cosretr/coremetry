// coremetry/logs/TraceLogsView — v0.10.1889 (Log Search Faz 3 dilim 3.6; audit
// §4 "Birleşik görünüm", §6 "Trace + log"; mockup görünüm 3). /logs'un
// `panel=trace` görünümü: trace şelalesi + o trace'in logları span satırının
// altında (`TraceWaterfall` `logRows`), span_id'siz / eşleşmeyen loglar ayrı
// grup ("Span'e bağlanamayan loglar").
//
// Veri TEK istek: GET /api/traces/{id}/bundle?hint=<log zamanı> (span + log
// + Oracle bacakları; log penceresi sunucuda span'lerden ±1 dk, ES 3 sn pivot
// bütçesi). İstek yalnız operatör görünümü açınca (çip menüsü / t / detay
// çekmecesi / yapıştırılan trace_id) gider; sayfa açılışına yeni ES isteği
// eklenmez. Trace bulunamazsa (örneklenmiş / henüz yazılmadı) sunucu log
// bacağını HİÇ koşmaz (pencere span'lerden kurulur) → ES isteği yok.
//
// Mockup sapmaları: "N servis" sayısı (MV'de yok — 3.9) ve kapsam genişletme +
// "kapsam dışı" etiketi (3.7) yok.
//
// Log Search Faz 6 dilim 6.5 — "Bu trace’te ne oldu?": MEVCUT trace açıklaması
// (AIExplainButton, `trace` öznesi → CoSRE sohbet turu; sunucu
// explain_trace_input.go span'leri ve trace'in loglarını okur). Yeni uç ve
// yeni ES yolu yok; düğme yalnız tıkla çalışır, copilot kapalıyken çizilmez.
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { Toggle } from '@/components/shadcn/toggle';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { CopyButton } from '@/components/CopyButton';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { IconSparkles } from '@/components/icons';
import { Spinner, Empty } from '@/components/Spinner';
import { TraceWaterfall } from '@/components/TraceWaterfall';
import { LogTable } from '@/components/LogTable';
import { useTraceBundle } from '@/lib/queries';
import { groupTraceLogs, spansWithLogsAndAncestors } from '@/lib/traceLogRows';
import { traceHref } from '@/lib/traceHref';
import { fmtClock } from '@/lib/utils';
import { fmtTraceDuration } from './TraceChip';
import type { LogRow, SpanRow } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';

export interface TraceLogsViewProps {
  traceId: string;
  /** log zamanı ipucu (unix sn; 0 = yok). */
  hintSec: number;
  /** "Bu trace'e filtrele" — Logs görünümüne `traceId=` süzgeciyle döner. */
  onFilter(traceId: string): void;
  /** ✕ — birleşik görünümü kapatır (Logs görünümü). */
  onClose(): void;
}

const NO_ROWS: LogRow[] = [];

function rootOf(spans: SpanRow[]): SpanRow | undefined {
  const ids = new Set(spans.map(s => s.spanId));
  let root: SpanRow | undefined;
  for (const s of spans) {
    if (s.parentSpanId && ids.has(s.parentSpanId)) continue;
    if (!root || s.startTime < root.startTime) root = s;
  }
  return root;
}

export function TraceLogsView({ traceId, hintSec, onFilter, onClose }: TraceLogsViewProps) {
  const lang = useLang();
  const q = useTraceBundle(traceId, { hint: hintSec });
  const [selected, setSelected] = useState<string | null>(null);
  const [logSpansOnly, setLogSpansOnly] = useState(true);
  const [errorsOnly, setErrorsOnly] = useState(false);
  const data = q.data;
  const spans = useMemo(() => data?.spans ?? [], [data]);
  const logs = useMemo(() => {
    const all = data?.logs?.logs ?? NO_ROWS;
    return errorsOnly ? all.filter(l => l.severity >= 17) : all;
  }, [data, errorsOnly]);
  const groups = useMemo(() => groupTraceLogs(logs, spans), [logs, spans]);
  const focusIds = useMemo(
    () => (logSpansOnly && groups.bySpan.size > 0 ? spansWithLogsAndAncestors(spans, new Set(groups.bySpan.keys())) : undefined),
    [logSpansOnly, groups, spans]);
  const root = useMemo(() => rootOf(spans), [spans]);
  const summary = useMemo(() => {
    if (spans.length === 0) return null;
    let lo = Infinity, hi = -Infinity, errs = 0;
    for (const s of spans) {
      lo = Math.min(lo, s.startTime); hi = Math.max(hi, s.endTime);
      if (s.statusCode === 'error') errs++;
    }
    return { durMs: (hi - lo) / 1e6, errs, startNs: lo };
  }, [spans]);

  const head = (
    <div className="ld-trace-head">
      <span className="ld-trace-pill" data-testid="logs-trace-pill">
        <span className="ld-trace-tag">trace</span>
        <span className="ld-trace-id" title={traceId}>{traceId}</span>
        <CopyButton value={traceId} title={t('logs.x.copyTraceId', lang)} />
        <Button variant="ghost" size="xs" aria-label={t('logs.x.closeUnified', lang)} onClick={onClose}>✕</Button>
      </span>
      <span className="flex-1" />
      <AIExplainButton subject={{ kind: 'trace', id: traceId }} size="sm"
        title={t('logs.x.storyTitle', lang)}
        label={<><IconSparkles /> <span>{t('logs.x.story', lang)}</span></>} />
      <Button variant="outline" size="sm" onClick={() => onFilter(traceId)}>{t('logs.x.filterTrace', lang)}</Button>
      <Button variant="outline" size="sm" asChild>
        <Link to={traceHref(traceId)}>{t('logs.x.openTracePage', lang)} ↗</Link>
      </Button>
    </div>
  );

  if (q.isPending) return <>{head}<Spinner label={t('logs.x.traceLoading', lang)} /></>;
  if (q.isError) {
    return (
      <>{head}
        <Empty icon="⚠" title={t('logs.x.traceUnread', lang)}
          action={<Button variant="outline" size="sm" onClick={() => void q.refetch()}>{t('logs.x.retry', lang)}</Button>}>
          {t('logs.x.backendNoAnswer', lang)}
        </Empty>
      </>
    );
  }
  if (!data || spans.length === 0) {
    return (
      <>{head}
        <Empty icon="○" title={data?.source === 'mv_only' ? t('logs.x.noRawSpans', lang) : t('logs.x.notInCh', lang)}>
          {data?.source === 'mv_only'
            ? t('logs.x.mvOnly', lang)
            : t('logs.x.notWritten', lang)}
        </Empty>
      </>
    );
  }

  const logsSlot = data.logs;
  const total = data.logs?.logs?.length ?? 0;
  return (
    <>
      {head}
      <div className="card" data-testid="logs-trace-view">
        <div className="ld-trace-bar">
          {/* 2026-12-27 — süzgeçler solda, trace özeti arkasında. */}
          <Toggle variant="outline" size="sm" pressed={logSpansOnly} onPressedChange={setLogSpansOnly} className="px-3"
            title={t('logs.x.logSpansTitle', lang)}>{t('logs.x.logSpansOnly', lang)}</Toggle>
          <Toggle variant="outline" size="sm" pressed={errorsOnly} onPressedChange={setErrorsOnly} className="px-3"
            title={t('logs.x.errorsOnlyTitle', lang)}>{t('logs.x.errorsOnly', lang)}</Toggle>
          <StatusBadge size="sm" status={summary && summary.errs > 0 ? 'critical' : 'ok'}>
            {summary && summary.errs > 0 ? t('logs.x.hasError', lang) : t('logs.x.okNoError', lang)}
          </StatusBadge>
          <b>{count(spans.length, lang)} span · {fmtTraceDuration(summary?.durMs ?? 0)}</b>
          {root && (
            <span className="text-(--text2)">{t('logs.x.root', lang)} <span className="font-mono">{root.name}</span> · {fmtClock((summary?.startNs ?? 0) / 1e6)}</span>
          )}
        </div>
        <p className="ld-trace-note" data-testid="logs-trace-note">
          {logsSlot?.degraded
            ? tf('logs.x.traceDegraded', lang, { reason: logsSlot.reason || t('logs.x.slowShort', lang) })
            : tf('logs.x.linked', lang, { total: count(total, lang), linked: count(groups.linked, lang) })
              + (data.truncated?.logs ? tf('logs.x.truncLogs', lang, { n: total }) : '')
              + (errorsOnly ? t('logs.x.onlyErr', lang) : '')}
        </p>
        <TraceWaterfall spans={spans} selectedId={selected} onSelect={id => setSelected(s => (s === id ? null : id))}
          analysis={data.analysis} focusIds={focusIds} logRows={groups.bySpan} />
        {groups.orphans.length > 0 && (
          <section className="ld-trace-orphans" aria-label={t('logs.x.orphans', lang)}>
            <h4>{t('logs.x.orphans', lang)} ({count(groups.orphans.length, lang)}) <span className="text-(--text3)">{t('logs.x.noSpanId', lang)}</span></h4>
            <LogTable logs={groups.orphans} hideTraceColumn />
          </section>
        )}
      </div>
    </>
  );
}
