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
//   5. Kod bulgusu + kaynak satırlar, önerilen düzeltme + kod (yalnız "Kodu da
//      incele"; CodeFinding) ve SONRAKİ ADIM (≤2 madde).
//   6. "Kanıt ve teknik ayrıntı" — KAPALI: yaygınlık, tam hata zinciri / kritik
//      yol, modele giden tüm log satırları, stack, iş verisi, Oracle, diğer
//      hatalı çağrılar, hata kaynağı pod'u, giriş ucu, sayımlar, kod künyesi.
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useCatalogs } from '@/lib/i18n';
import { tCosre } from './capabilityHints';
import { Spinner } from '@/components/Spinner';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { HlText } from './HlText';
import { LinkButton } from '@/components/ui/LinkButton';
import { traceHref } from '@/lib/traceHref';
import { formatTraceClock } from '@/lib/traceAiContext';
import type { AICodeContext, TraceEvidenceFlow, TraceEvidenceLogRef, TraceEvidenceView } from '@/lib/types';
import { TRACE_LABEL_KEY, fmtTraceMs, traceLogsNote, traceOtherEvidence } from '@/lib/traceNarrative';
import { dropRepeatedLogService, inlineCodeParts, parseTraceChain, replaceTraceLogIds, resolveTraceLogRefs, traceIdentityRows, traceShowSlowest } from '@/lib/traceChain';
import { CodeFinding } from './CodeFinding';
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

// v0.10.2520 (operatör: "mockup'ta Ne oldu kısmını ekteki gibi gösteriyordun; prod'da --> şeklinde
// yazıyorsun") — onaylı mockup'ın satırı: no · kalın "kim → kime" + altında mono işlem · sağda sonuç ve
// süre (hata kırmızı, başarı yeşil); hatanın kaynağı satırı renkli zeminde. Çerçeveli tek kutu.
const FLOW_BOX = { border: '1px solid var(--border)', borderRadius: 'var(--radius-sm)', overflow: 'hidden', marginTop: 6 } as const;
const FLOW_ROW = { display: 'grid', gridTemplateColumns: '20px minmax(0, 1fr) auto', columnGap: 10, alignItems: 'baseline', padding: '8px 12px' } as const;
const FLOW_SUB = { fontSize: 'var(--fs-sm)', color: 'var(--text3)', overflowWrap: 'anywhere' } as const;
// v0.10.2523 (operatör: "hatanın / kaynağı" iki satıra bölündü) — etiket bölünmez; başlık uzunsa bütün olarak alt satıra iner.
const FLOW_TAG = { fontSize: 'var(--fs-xs)', fontWeight: 600, marginLeft: 8, whiteSpace: 'nowrap', display: 'inline-block' } as const;
const HEAD = { fontWeight: 600, margin: '2px 0 0' } as const;
const LOG_BOX = { padding: '8px 10px', border: '1px solid var(--border)', borderRadius: 'var(--radius-sm)', background: 'var(--bg2)', fontSize: 'var(--fs-sm)', overflowWrap: 'anywhere', marginTop: 6 } as const;

function FlowRow({ r, no, first, tag, tr }: { r: TraceEvidenceFlow; no: number; first: boolean; tag?: string; tr: (k: string) => string }) {
  const bad = r.failed || !!r.errOrigin;
  return (
    <div style={{ ...FLOW_ROW, ...(first ? null : { borderTop: '1px solid var(--border)' }), ...(r.errOrigin ? { background: 'var(--err-bg)' } : null) }}>
      <span style={{ fontSize: 'var(--fs-sm)', color: r.errOrigin ? 'var(--err)' : 'var(--text3)', fontWeight: r.errOrigin ? 700 : 400 }}>{no}</span>
      <div style={{ minWidth: 0 }}>
        <div>
          <b>{r.from || tr('ai.tc.flow.client')}</b>
          {r.to && r.to !== r.from ? <> → <b>{r.to}</b></> : null}
          {r.errOrigin && <span style={{ ...FLOW_TAG, color: 'var(--err)' }} data-tc-origin="">{tr('ai.tc.flow.origin')}</span>}
          {tag && <span style={{ ...FLOW_TAG, color: 'var(--text3)' }} data-tc-slowtag="">{tag}</span>}
        </div>
        <div className="mono" style={FLOW_SUB} data-tc-op="">{r.op}</div>
        {r.okUnderFail && <div className="field-hint" data-tc-okunder="">{fill(tr('ai.tc.flow.okUnderFail'), { result: r.result })}</div>}
      </div>
      <span style={{ fontSize: 'var(--fs-sm)', fontWeight: 600, whiteSpace: 'nowrap', color: bad ? 'var(--err)' : 'var(--ok)' }} data-tc-result="">{r.result} · {fmtTraceMs(r.durMs)}</span>
    </div>
  );
}

/**
 * v0.10.2523 (operatör: ekranda ham ters tırnak) — modelin yazdığı metin: eşli ters tırnak satır içi kod
 * (otomatik vurgunun kod biçimi, .cm-hl), eşsiz ters tırnak atılır; kalan düz metin HlText.
 */
function ChainText({ text }: { text: string }) {
  return <>{inlineCodeParts(text).map((p, i) => (p.code ? <code key={i} className="cm-hl">{p.v}</code> : <HlText key={i} text={p.v} />))}</>;
}

const clockOf = (ns: number) => formatTraceClock(ns)?.time ?? '';

function LogHead({ l }: { l: TraceEvidenceLogRef }) {
  const bad = /^(error|fatal|crit)/i.test(l.level);
  return (
    <>
      <span className="mono">{formatTraceClock(l.tsNs)?.time ?? ''}</span>{' '}
      <b>{l.service}</b> <span className={errCls(bad)}>{l.level}</span>
    </>
  );
}

// v0.10.2524 (operatör: "Bazı loglar daha uzun, çok satırlı olabiliyor") — log metni VERİDİR: satırları
// korunur (pre-wrap), ters tırnak ve kimlik işlemi uygulanmaz; HlText kodları her satırda vurgular.
// Belirleyici satır 40 satıra dek TAM gösterilir; daha uzunsa (satır sayısı ya da uzunluk — veriden, DOM ölçümü
// değil) altında tek düğme kalanını açar / kapatır. Kapalı ayrıntı listesinde tek satır (ilk satır + …).
const LOG_LINES = 40; // operatör: "Sınırlama kendini" — 40 satıra dek tam, ötesi düğmeyle
const LOG_LINE_CHARS = 90; // 600 px kartta bir görsel satırın kabaca karakteri
const LOG_TEXT = { whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', marginTop: 2 } as const;
const LOG_CLAMP = { display: '-webkit-box', WebkitLineClamp: LOG_LINES, WebkitBoxOrient: 'vertical', overflow: 'hidden' } as const;
const LOG_TOGGLE = { marginTop: 4, fontSize: 'var(--fs-xs)' } as const;
const LOG_ONE = { whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' } as const;

/** Veriden: kayıt LOG_LINES görsel satırdan uzun mu (satır sayısı ya da toplam uzunluk). */
function traceLogIsLong(key: string): boolean {
  const lines = key.split('\n');
  return lines.length > LOG_LINES || lines.reduce((n, ln) => n + Math.max(1, Math.ceil(ln.length / LOG_LINE_CHARS)), 0) > LOG_LINES;
}

function DecisiveLog({ l, tr }: { l: TraceEvidenceLogRef; tr: (k: string) => string }) {
  const [open, setOpen] = useState(false);
  const long = traceLogIsLong(l.key);
  const text = long && !open ? l.key.split('\n').slice(0, LOG_LINES).join('\n') : l.key;
  return (
    <>
      <LogHead l={l} />
      <div style={long && !open ? { ...LOG_TEXT, ...LOG_CLAMP } : LOG_TEXT} data-tc-logtext=""><HlText text={text} /></div>
      {long && (
        <div style={LOG_TOGGLE}>
          <LinkButton aria-expanded={open} onClick={() => setOpen(o => !o)} data-tc-logtoggle="">
            {tr(open ? 'ai.tc.log.less' : 'ai.tc.log.more')}
          </LinkButton>
        </div>
      )}
    </>
  );
}

function LogLine({ l }: { l: TraceEvidenceLogRef }) {
  const nl = l.key.indexOf('\n');
  return <><LogHead l={l} /> · <HlText text={nl >= 0 ? `${l.key.slice(0, nl)}…` : l.key} /></>;
}

export function TraceChainBody({ text, busy, view, traceId, code }: {
  text: string;
  busy: boolean;
  /** sunucunun kanıt bloğu; gelmediyse kod-çizimli bölümler yerine yükleniyor */
  view: TraceEvidenceView | null;
  traceId: string;
  code?: AICodeContext | null;
}) {
  // v0.10.2520 (operatör: "Sonraki adım yerine İngilizce NEXT STEP diyorsun") — kartın etiketleri arayüz
  // dilini değil İÇERİĞİN dilini izler: açıklama metni her zaman Türkçe üretilir (AnswerInTurkish); İngilizce
  // arayüzde "NEXT STEP" başlığının altında Türkçe cümle duruyordu. İngilizce açıklama gelirse kart onu izler.
  // tCosre = sohbet yüzeyinin sabit dili (Türkçe); İngilizce oturumda TR kataloğu tembel yüklenir —
  // useCatalogs katalog gelince yeniden çizer (o ana dek İngilizce metin görünür, ham anahtar değil).
  useCatalogs();
  const tr = tCosre;
  const c = useMemo(() => {
    const p = parseTraceChain(text, busy);
    // v0.10.2523 — metne sızan satır kimliği (Belirleyici satır hariç) saat + servis olur ya da düşer.
    const fix = (s: string) => dropRepeatedLogService(replaceTraceLogIds(s, view?.logIndex, clockOf), view?.logIndex);
    return { ...p, paras: p.paras.map(fix), logs: fix(p.logs), next: p.next.map(fix), code: fix(p.code), fix: fix(p.fix) };
  }, [text, busy, view]);
  const ids = useMemo(() => traceIdentityRows(view, fmtTraceMs), [view]);
  const decisive = useMemo(() => resolveTraceLogRefs(view, c.logRefs), [view, c.logRefs]);
  const slow = traceShowSlowest(view, c.label);
  const slowTag = slow ? fill(tr('ai.tc.flow.slowest'), { n: slow.step.sharePct ?? 0 }) : undefined;
  const slowest = slow && slow.row < 0 ? slow.step : null; // zincirde değilse ek satır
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
    <div data-trace-chain="" lang="tr">{/* içerik Türkçe: büyük harf dönüşümü Türkçe kuralla (İ / I) */}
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
              <ChainText text={p} />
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
          <div style={HEAD}>{tr('ai.tc.flow')}</div>
          <div style={FLOW_BOX} data-tc-flowbox="">
            {flow.map((r, i) => (
              <div key={`${r.spanId}${i}`} data-tc-flowrow={i + 1}>
                {r.skip ? <div className="field-hint" style={{ padding: '4px 12px 0' }}>{fill(tr('ai.tc.flow.skipped'), { n: r.skip })}</div> : null}
                <FlowRow r={r} no={i + 1} first={i === 0 && !r.skip} tr={tr} tag={slow?.row === i ? slowTag : undefined} />
              </div>
            ))}
            {slowest && (
              <div data-tc-slowest=""><FlowRow r={slowest} no={flow.length + 1} first={!flow.length} tr={tr} tag={slowTag} /></div>
            )}
          </div>
        </div>
      )}
      {(!!c.logs || !!decisive.length || !!view) && (
        <div className="cx-evidence" data-tc-logs="" style={SECTION}>
          <div style={HEAD}>{tr('ai.tc.logs')}</div>
          {c.logs && !logsMissing && <p className="cm-md-p" style={{ margin: '4px 0 0' }}><ChainText text={c.logs} /></p>}
          {logsMissing && <p className="cm-md-p" style={{ margin: '4px 0 0' }} data-tc-logsmissing="">{logsNoteText}; {tr('ai.tn.logs.spansOnly')}.</p>}
          {decisive.length > 0 && (
            <div data-tc-decisive="">
              {decisive.map(l => <div key={l.id} style={LOG_BOX} data-tc-decrow=""><DecisiveLog l={l} tr={tr} /></div>)}
            </div>
          )}
          {view && (
            <div className="field-hint" data-tc-logsnote={logsNote?.kind ?? ''}>
              {logsNote && !logsMissing && <span>{logsNoteText} · </span>}
              <Link to={logsHref}>{tr('ai.tn.openLogs')}</Link>
            </div>
          )}
        </div>
      )}
      <CodeFinding code={c.code} codeBlock={c.codeBlock} fix={c.fix} fixBlock={c.fixBlock} tr={tr} renderText={t => <ChainText text={t} />} />
      {c.next.length > 0 && (
        <div className="cx-evidence" data-tc-next="" style={SECTION}>
          <div style={HEAD}>{tr('ai.tn.next')}</div>
          <ul style={LIST}>{c.next.map((n, i) => <li key={i}><ChainText text={n} /></li>)}</ul>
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
                  {view.logIndex.map((l, i) => <li key={`${l.id ?? ''}${i}`} style={LOG_ONE} data-tc-logline=""><LogLine l={l} /></li>)}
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
