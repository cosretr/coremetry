// TraceChainBody — v0.10.2511 (operatör onaylı düzen, 2026-11-30: "Öneri 1
// güzel, sadece karar kısmını öneri 2'deki gibi biraz daha uzun tutup arkasını
// da eski yapıdaki gibi mavi background yapabiliriz"). Trace açıklamasının
// ZİNCİR biçimi (varsayılan; cosre_conversation.traceExplainStyle = zincir):
//   1. İSTEK KİMLİĞİ — KOD (trace_evidence.identity): Operasyon (+N), Fonksiyon,
//      Kanal, Hata kodu (+ kısa mesaj), Sonuç. Model metninden ayrıştırılmaz.
//   2. KARAR — model, mavi kutu (.cx-verdict, bölümlü kartın kutusu), TÜR hapı.
//   3. NE OLDU — KOD (trace_evidence.flow): ≤5 "çağıran → çağrılan" satırı,
//      hatanın kaynağı işaretli; en yavaş adım yalnız yavaşlık / zaman aşımı ya
//      da pay ≥%50 iken.
//   4. LOGLAR NE DİYOR — modelin 1-2 cümlesi + modelin KİMLİKLE seçtiği en çok
//      iki satır; satır gerçek veriden (logIndex) basılır, model metni değil.
//   5. Kod bulgusu (yalnız "Kodu da incele") ve SONRAKİ ADIM (≤2 madde).
//   6. "Kanıt ve teknik ayrıntı" — KAPALI: yaygınlık, tam hata zinciri / kritik
//      yol, modele giden tüm log satırları, stack, iş verisi, Oracle, diğer
//      hatalı çağrılar, hata kaynağı pod'u, giriş ucu, sayımlar, kod künyesi.
import { useMemo } from 'react';
import { Link } from 'react-router';
import { useT } from '@/lib/i18n';
import { Spinner } from '@/components/Spinner';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { HlText } from './HlText';
import { traceHref } from '@/lib/traceHref';
import { formatTraceClock } from '@/lib/traceAiContext';
import type { AICodeContext, TraceEvidenceFlow, TraceEvidenceLogRef, TraceEvidenceView } from '@/lib/types';
import { TRACE_LABEL_KEY, fmtTraceMs, traceLogsNote, traceOtherEvidence } from '@/lib/traceNarrative';
import { parseTraceChain, resolveTraceLogRefs, traceIdentityRows, traceShowSlowest } from '@/lib/traceChain';
import { ChainBlock, CriticalBlock, PrevalenceLine, TraceOtherEvidenceRows } from './TraceNarrativeBody';

const fill = (s: string, vars: Record<string, string | number>) => s.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k]) : m));
const errCls = (bad: boolean) => (bad ? 'text-(--err)' : undefined);
const LIST = { margin: '4px 0 0', paddingLeft: 20 } as const;
// v0.10.2515 (operatör: "what happened, next step ve what the logs say çok küçük yazmış; mockup'ta karar
// yazısının fontunda") — bölüm gövdeleri .cx-evidence'ın küçük (fs-xs, soluk) yazısını değil, karar
// metninin boyutunu ve rengini kullanır. Bölüm etiketi küçük kalır.
const SECTION = { fontSize: 'inherit', color: 'inherit' } as const;
// v0.10.2519 (operatör: satır "core-host… → /APP/rest/for…" diye kesiliyordu) — sunucu tam yolu verir
// (yalnız ≥160 karakterde ortadan keser); boşluksuz uzun yol kartta sarar.
const OP = { overflowWrap: 'anywhere' } as const;

function FlowRow({ r, tag }: { r: TraceEvidenceFlow; tag?: string }) {
  const tr = useT();
  return (
    <>
      {r.errOrigin && <><span className="chip" data-tc-origin="">{tr('ai.tc.flow.origin')}</span>{' '}</>}
      {tag && <><span className="chip">{tag}</span>{' '}</>}
      <b>{r.from || tr('ai.tc.flow.client')}</b>
      {r.to && r.to !== r.from ? <> → <b>{r.to}</b></> : null}
      {' · '}<span className="mono" style={OP}>{r.op}</span>
      {' · '}<span className={errCls(r.failed)}>{r.result}</span>
      {' · '}{fmtTraceMs(r.durMs)}
      {r.okUnderFail && <div className="field-hint" data-tc-okunder="">{fill(tr('ai.tc.flow.okUnderFail'), { result: r.result })}</div>}
    </>
  );
}

function LogRow({ l }: { l: TraceEvidenceLogRef }) {
  const bad = /^(error|fatal|crit)/i.test(l.level);
  return (
    <>
      <span className="mono">{formatTraceClock(l.tsNs)?.time ?? ''}</span>{' '}
      <b>{l.service}</b> <span className={errCls(bad)}>{l.level}</span> · <HlText text={l.key} />
    </>
  );
}

export function TraceChainBody({ text, busy, view, traceId, code }: {
  text: string;
  busy: boolean;
  /** sunucunun kanıt bloğu; gelmediyse kod-çizimli bölümler yerine yükleniyor */
  view: TraceEvidenceView | null;
  traceId: string;
  code?: AICodeContext | null;
}) {
  const tr = useT();
  const c = useMemo(() => parseTraceChain(text, busy), [text, busy]);
  const ids = useMemo(() => traceIdentityRows(view, fmtTraceMs), [view]);
  const decisive = useMemo(() => resolveTraceLogRefs(view, c.logRefs), [view, c.logRefs]);
  const slowest = traceShowSlowest(view, c.label);
  const fallback = !busy && !c.paras.length && !!view?.fallback;
  const logsHref = traceHref(traceId, { tab: 'logs' });
  const logsNote = view ? traceLogsNote(view) : null;
  // v0.10.2516 — log okunamadıysa / yoksa TEK satır, arayüz dilinde ve gövde boyutunda: modelin aynı şeyi
  // söyleyen Türkçe cümlesi ile arayüzün notu üst üste çıkıyordu (İngilizce arayüzde karışık dil).
  const logsMissing = !!logsNote && (logsNote.kind === 'none' || logsNote.kind === 'failed' || logsNote.kind === 'nostore');
  const logsNoteText = logsNote ? fill(tr(`ai.tn.logs.${logsNote.kind}`), {
    n: 'total' in logsNote ? logsNote.total : 0, m: logsNote.kind === 'some' ? logsNote.sent : 0,
  }) + (logsNote.kind === 'failed' && view?.logReason && view.logReason !== 'nostore' ? ` (${tr(`ai.tn.logs.reason.${view.logReason}`)})` : '') : '';
  const other = view ? traceOtherEvidence(view) : null;
  const flow = view?.flow ?? [];
  return (
    <div data-trace-chain="">
      {ids.length > 0 && (
        <div className="cx-evidence" data-tc-identity="">
          <span className="cx-verdict-k">{tr('ai.tc.identity')}</span>
          <KeyValue>
            {ids.map(r => (
              <KeyValueRow key={r.key} k={tr(r.key === 'error' && !r.value ? 'ai.tc.id.errorMsg' : `ai.tc.id.${r.key}`)}
                v={<span data-tc-id={r.key}>
                  {r.value && <span className={`${r.mono ? 'mono ' : ''}${errCls(!!r.bad) ?? ''}`}>{r.value}</span>}
                  {r.extra ? <>{r.value ? ' · ' : ''}{r.extra}</> : null}
                </span>} />
            ))}
          </KeyValue>
        </div>
      )}
      {(!!c.paras.length || fallback || busy) && (
        <div className="cx-verdict" data-tc-verdict="">
          <span className="cx-verdict-k">{tr('ai.tn.verdict')}</span>
          {c.label && <span className="chip" data-tc-label=""><b>{tr(`ai.tn.label.${TRACE_LABEL_KEY[c.label]}`)}</b></span>}
          {c.paras.map((p, i) => (
            <p className="cm-md-p" key={i} data-tc-para={i + 1} style={{ margin: i ? '6px 0 0' : '4px 0 0', fontWeight: 400 }}>{/* kutu sınıfı kalın; 90–130 kelimelik karar düz ağırlıkta okunur */}
              <HlText text={p} />
              {busy && i === c.paras.length - 1 && <span className="cm-ai-cursor" />}
            </p>
          ))}
          {fallback && <p className="cm-md-p" style={{ margin: '4px 0 0', fontWeight: 400 }}>{view!.fallback}</p>}
          {busy && !c.paras.length && <span className="cm-ai-cursor" />}
          {fallback && <div className="field-hint" data-tc-fallback="">{tr('ai.tn.fallbackNote')}</div>}
        </div>
      )}
      {!view && <div className="cx-evidence"><Spinner label={tr('ai.tn.loading')} /></div>}
      {(!!flow.length || !!slowest) && (
        <div className="cx-evidence" data-tc-flow="" style={SECTION}>
          <span className="cx-verdict-k">{tr('ai.tc.flow')}</span>
          <ol style={LIST}>
            {flow.map((r, i) => (
              <li key={`${r.spanId}${i}`} data-tc-flowrow={i + 1}>
                {r.skip ? <div className="field-hint">{fill(tr('ai.tc.flow.skipped'), { n: r.skip })}</div> : null}
                <FlowRow r={r} />
              </li>
            ))}
            {slowest && (
              <li data-tc-slowest=""><FlowRow r={slowest} tag={fill(tr('ai.tc.flow.slowest'), { n: slowest.sharePct ?? 0 })} /></li>
            )}
          </ol>
        </div>
      )}
      {(!!c.logs || !!decisive.length || !!view) && (
        <div className="cx-evidence" data-tc-logs="" style={SECTION}>
          <span className="cx-verdict-k">{tr('ai.tc.logs')}</span>
          {c.logs && !logsMissing && <p className="cm-md-p" style={{ margin: '4px 0 0' }}><HlText text={c.logs} /></p>}
          {logsMissing && <p className="cm-md-p" style={{ margin: '4px 0 0' }} data-tc-logsmissing="">{logsNoteText}; {tr('ai.tn.logs.spansOnly')}.</p>}
          {decisive.length > 0 && (
            <ul style={LIST} data-tc-decisive="">
              {decisive.map(l => <li key={l.id}><LogRow l={l} /></li>)}
            </ul>
          )}
          {view && (
            <div className="field-hint" data-tc-logsnote={logsNote?.kind ?? ''}>
              {logsNote && !logsMissing && <span>{logsNoteText} · </span>}
              <Link to={logsHref}>{tr('ai.tn.openLogs')}</Link>
            </div>
          )}
        </div>
      )}
      {c.code && <p className="cm-md-p" data-tc-code=""><b>{tr('ai.tn.code')}:</b> <HlText text={c.code} /></p>}
      {c.next.length > 0 && (
        <div className="cx-evidence" data-tc-next="" style={SECTION}>
          <span className="cx-verdict-k">{tr('ai.tn.next')}</span>
          <ul style={LIST}>{c.next.map((n, i) => <li key={i}><HlText text={n} /></li>)}</ul>
        </div>
      )}
      {view && other && (
        <details className="cm-md-details" data-tc-details="">
          <summary>{tr('ai.tc.details')}</summary>
          <div className="cm-md-details__b">
            {view.prevalence && <PrevalenceLine p={view.prevalence} />}
            {view.chain?.length ? <ChainBlock view={view} /> : null}
            {!view.chain?.length && view.critPath?.length ? <CriticalBlock steps={view.critPath} /> : null}
            {view.logIndex?.length ? (
              <div className="cx-evidence" data-tc-alllogs="">
                <span className="cx-verdict-k">{tr('ai.tc.det.logs')}</span>
                <ul style={LIST}>
                  {view.logIndex.map((l, i) => <li key={`${l.id ?? ''}${i}`}><LogRow l={l} /></li>)}
                </ul>
              </div>
            ) : null}
            <TraceOtherEvidenceRows view={view} code={code} critical={!!view.critical} />
            <KeyValue labelWidth="wide">
              {view.origin && <KeyValueRow k={tr('ai.tc.det.origin')} v={`${view.origin.service}${view.origin.pod ? ` · ${view.origin.pod}` : ''}`} />}
              {view.identity?.endpoint && (
                <KeyValueRow k={tr('ai.tc.det.entry')} mono
                  v={[view.identity.endpoint, [view.identity.service, view.identity.version].filter(Boolean).join(' ')].filter(Boolean).join(' · ')} />
              )}
              <KeyValueRow k={tr('ai.tc.det.counts')} v={fill(tr('ai.tc.det.countsV'), {
                spans: view.spans, total: view.totalSpans, logs: view.logRows, oracle: view.oracleRows,
              })} />
            </KeyValue>
          </div>
        </details>
      )}
      {!busy && <div className="field-hint" data-tc-footer="">{tr('ai.tc.footer')}</div>}
    </div>
  );
}
