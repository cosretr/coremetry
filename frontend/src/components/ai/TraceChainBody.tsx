// TraceChainBody — v0.10.2511 (operatör onaylı düzen, 2026-11-30: "Öneri 1
// güzel, sadece karar kısmını öneri 2'deki gibi biraz daha uzun tutup arkasını
// da eski yapıdaki gibi mavi background yapabiliriz"). Trace açıklamasının
// ZİNCİR biçimi (varsayılan; cosre_conversation.traceExplainStyle = zincir):
//   1. İSTEK KİMLİĞİ — KOD (trace_evidence.identity): Operasyon (+N), Fonksiyon,
//      Kanal, Hata kodu (+ kısa mesaj), Sonuç. Model metninden ayrıştırılmaz.
//   2. KARAR — model, mavi kutu (.cx-verdict, bölümlü kartın kutusu), TÜR hapı.
//   3. NE OLDU — KOD (trace_evidence.flow): ≤5 çağrı tek durak çizgisinde
//      (coremetry/ai/TraceCallChain), hatanın kaynağı işaretli; en yavaş adım yalnız yavaşlık / zaman aşımı ya
//      da pay ≥%50 iken.
//   4. LOGLAR NE DİYOR — modelin 1-2 cümlesi + modelin KİMLİKLE seçtiği en çok
//      iki satır; satır gerçek veriden (logIndex) basılır, model metni değil.
//   5. Kod bulgusu + kaynak satırlar, önerilen düzeltme + kod (yalnız "Kodu da
//      incele"; CodeFinding) ve SONRAKİ ADIM (≤2 madde).
//   6. "Kanıt ve teknik ayrıntı" — KAPALI: yaygınlık, tam hata zinciri / kritik
//      yol, modele giden tüm log satırları, stack, iş verisi, Oracle, diğer
//      hatalı çağrılar, hata kaynağı pod'u, giriş ucu, sayımlar, kod künyesi.
import { useMemo, useState, type ReactNode } from 'react';
import '@/styles/cosreChat.css';
import { ChevronDown } from 'lucide-react';
import { Link } from 'react-router';
import { useCatalogs } from '@/lib/i18n';
import { COSRE_LANG, tCosre } from './capabilityHints';
import { Spinner } from '@/components/Spinner';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { HlText } from './HlText';
import { LinkButton } from '@/components/ui/LinkButton';
import { AiGeneratedMark } from './AiGeneratedMark';
import { AiThinking } from './AiThinking';
import { traceHref } from '@/lib/traceHref';
import { formatTraceClock } from '@/lib/traceAiContext';
import type { AICodeContext, TraceEvidenceLogRef, TraceEvidenceView } from '@/lib/types';
import { TRACE_LABEL_KEY, fmtTraceMs, shareVars, traceLogsNote, traceOtherEvidence } from '@/lib/traceNarrative';
import { dropRepeatedLogService, inlineCodeParts, parseTraceChain, replaceTraceLogIds, firstTraceLogs, resolveTraceLogRefs, traceFactRows, traceIdentityRows, traceRequestOk, traceShowSlowest } from '@/lib/traceChain';
import { TraceCallChain } from '@/components/coremetry/ai/TraceCallChain';
import { CodeFinding } from './CodeFinding';
import { ChainBlock, CriticalBlock, PrevalenceLine, TraceOtherEvidenceRows } from './TraceNarrativeBody';

const fill = (s: string, vars: Record<string, string | number>) => s.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k]) : m));
const errCls = (bad: boolean) => (bad ? 'text-(--err)' : undefined);
const LIST = { margin: '4px 0 0', paddingLeft: 20 } as const;
// v0.10.2515 (operatör: "what happened, next step ve what the logs say çok küçük yazmış; mockup'ta karar
// yazısının fontunda") — bölüm gövdeleri .cx-evidence'ın küçük (fs-xs, soluk) yazısını değil, karar
// metninin boyutunu ve rengini kullanır. Bölüm etiketi küçük kalır.
const SECTION = { fontSize: 'inherit', color: 'inherit' } as const;
const HEAD = { fontWeight: 600, margin: '2px 0 0' } as const;
const LOG_BOX = { padding: '8px 10px', border: '1px solid var(--border)', borderRadius: 'var(--radius-sm)', background: 'var(--bg2)', fontSize: 'var(--fs-sm)', overflowWrap: 'anywhere', marginTop: 6 } as const;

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

/**
 * Panelin yeni görünümünde başlık kutusu (operatör onayı 2027-01-02): üstte sunucunun ölçtüğü istek bilgisi (nötr
 * zemin), altta modelin kararı (mavi zemin). Tür etiketi cevabın ilk satırından gelir, bu yüzden karar bölümündedir.
 * Kutu `cx-verdict` taşır: cevap buradan okunmaya başlar (stickToBottom answerStartOf).
 */
function VerdictBox({ view, label, ok, busy, byAi, fallback, tr, children }: {
  view: TraceEvidenceView | null; label: string | null; ok: boolean; busy: boolean; byAi: boolean; fallback: boolean;
  tr: (k: string) => string; children: ReactNode;
}) {
  const facts = useMemo(() => traceFactRows(view, fmtTraceMs, ok), [view, ok]);
  // Beklerken ayrılan üç satırlık yer metin akarken ve bitince de kalır: alttaki bölümler yukarı sıçramaz.
  const [live, setLive] = useState(busy);
  if (busy && !live) setLive(true);
  return (
    <div className="cx-verdict cosre-tr__box">
      {facts.length > 0 && (
        <dl className="cosre-dl cosre-tr__facts" data-tc-facts="">
          {facts.map(f => (
            <div key={f.key}>
              <dt>{tr(`ai.tc.fact.${f.key}`)}</dt>
              <dd data-tc-fact={f.key}>
                {f.parts.map((p, i) => (
                  <span key={i}>{i > 0 && ' · '}{p.k && `${tr(`ai.tc.fact.k.${p.k}`)} `}
                    <span className={[p.mono && 'mono', p.strong && 'is-strong', p.bad && 'is-bad'].filter(Boolean).join(' ') || undefined}>{p.v}</span>
                  </span>
                ))}
              </dd>
            </div>
          ))}
        </dl>
      )}
      <section className="cosre-tr__ai" data-tc-verdict="" aria-busy={busy}>
        <div className="cosre-tr__top">
          <span className="cosre-tr__k">{tr('ai.tn.verdict')}</span>
          {label && <strong data-tc-label="">{label}</strong>}
          {fallback ? <span className="cosre-tr__by" data-tc-fallback="">{tr('ai.tc.byServer')}</span>
            : byAi && <AiGeneratedMark lang={COSRE_LANG} style={AI_MARK} />}
        </div>
        <div className={live ? 'cosre-tr__wait' : undefined}>{children}</div>
      </section>
    </div>
  );
}
const AI_MARK = { marginLeft: 'auto', border: 0, padding: 0, fontSize: 'var(--fs-sm)', background: 'none' } as const;

export function TraceChainBody({ text, busy, view, traceId, code, sade, waitLabel }: {
  text: string;
  busy: boolean;
  /** sunucunun kanıt bloğu; gelmediyse kod-çizimli bölümler yerine yükleniyor */
  view: TraceEvidenceView | null;
  traceId: string;
  code?: AICodeContext | null;
  /** CoSRE panelinin yeni görünümü (v2 sohbeti); verilmezse v1 düzeni aynen. */
  sade?: boolean;
  /** İlk kelime gelmeden gösterilen bekleme yazısı (sunucunun durum satırı). */
  waitLabel?: string;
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
  const picked = useMemo(() => resolveTraceLogRefs(view, c.logRefs), [view, c.logRefs]);
  // Cevap yarım kaldıysa log yorumu hiç yazılmamıştır: bölüm boş durmaz, sunucunun okuduğu satırlar gösterilir.
  const logsUnwritten = !!sade && !busy && !c.logs && !picked.length && !!view?.logIndex?.length;
  const decisive = logsUnwritten ? firstTraceLogs(view) : picked;
  const slow = traceShowSlowest(view, c.label);
  const slowTag = slow ? fill(tr('ai.tc.flow.slowest'), shareVars(slow.step.sharePct ?? 0)) : undefined;
  const arms = view?.flowArms ?? [];
  const slowArm = slow && slow.row < 0 ? arms.findIndex(a => a.row.spanId === slow.step.spanId) : -1; // hatalı kolun kendisi
  const slowest = slow && slow.row < 0 && slowArm < 0 ? slow.step : null; // zincirde değilse ek satır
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
  const ok = traceRequestOk(view, c.label);
  const head = (k: string) => (sade ? <h3>{tr(k)}</h3> : <div style={HEAD}>{tr(k)}</div>);
  const Steps = sade ? 'ol' : 'ul';
  const openLogs = <Link to={logsHref}>{tr('ai.tn.openLogs')}</Link>;
  const logsCount = !view ? '' : logsNote?.kind === 'failed' ? tr('ai.tc.sum.logsFailed')
    : view.logRows ? fill(tr('ai.tc.sum.logs'), { n: view.logRows }) : tr('ai.tc.sum.noLogs');
  return (
    <div data-trace-chain="" lang="tr" className={sade ? 'cosre-tr' : undefined}>{/* içerik Türkçe: büyük harf dönüşümü Türkçe kuralla (İ / I) */}
      {!sade && ids.length > 0 && (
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
      {!sade && (!!c.paras.length || fallback || busy) && (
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
      {sade && (
        <VerdictBox view={view} label={c.label && tr(`ai.tn.label.${TRACE_LABEL_KEY[c.label]}`)} ok={ok} busy={busy}
          byAi={!!c.paras.length || (!busy && !!c.label)} fallback={fallback} tr={tr}>
          {c.paras.map((p, i) => (
            <p key={i} data-tc-para={i + 1}><ChainText text={p} />{busy && i === c.paras.length - 1 && <span className="cm-ai-cursor" />}</p>
          ))}
          {fallback && <p>{view!.fallback}</p>}
          {busy && !c.paras.length && !fallback && <AiThinking label={waitLabel || tr('ai.tc.writing')} />}
          {!busy && !c.paras.length && !fallback && <p>{tr('ai.tc.noVerdict')}</p>}
        </VerdictBox>
      )}
      {!view && <div className="cx-evidence"><Spinner label={tr('ai.tn.loading')} /></div>}
      {(!!flow.length || !!slowest) && (
        <div className="cx-evidence" data-tc-flow="" style={SECTION}>
          {head('ai.tc.flow')}
          {view?.partial && <div className="field-hint" data-tc-partial="">{tr('ai.tc.flow.partial')}</div>}
          <TraceCallChain rows={slowest ? [...flow, slowest] : flow} arms={arms} armsMore={view?.flowArmsMore} partial={view?.partial}
            slow={ok && (c.label === 'Yavaşlık' || c.label === 'Zaman aşımı')} slowestRow={slowest ? flow.length : slowArm >= 0 ? flow.length + slowArm : slow?.row ?? -1}
            slowTag={slowTag} separateSlowest={!!slowest} tr={tr} originTag={sade && ok ? tr('ai.tc.flow.sideError') : undefined} />
        </div>
      )}
      {(!!c.logs || !!decisive.length || !!view) && (
        <div className="cx-evidence" data-tc-logs="" style={SECTION}>
          {sade ? <div className="cosre-tr__row">{head('ai.tc.logs')}{view && openLogs}</div> : head('ai.tc.logs')}
          {c.logs && !logsMissing && <p className="cm-md-p" style={{ margin: '4px 0 0' }}><ChainText text={c.logs} /></p>}
          {logsUnwritten && !logsMissing && <p className="cm-md-p" style={{ margin: '4px 0 0' }} data-tc-logsunwritten="">{tr('ai.tc.logsUnwritten')}</p>}
          {logsMissing && <p className="cm-md-p" style={{ margin: '4px 0 0' }} data-tc-logsmissing="">{logsNoteText}; {tr('ai.tn.logs.spansOnly')}.</p>}
          {decisive.length > 0 && (
            <div data-tc-decisive="">
              {decisive.map(l => <div key={l.id} style={LOG_BOX} data-tc-decrow=""><DecisiveLog l={l} tr={tr} /></div>)}
            </div>
          )}
          {view && !logsUnwritten && (!sade || (logsNote && !logsMissing)) && (
            <div className="field-hint" data-tc-logsnote={logsNote?.kind ?? ''}>
              {logsNote && !logsMissing && <span>{logsNoteText}{sade ? '' : ' · '}</span>}
              {!sade && openLogs}
            </div>
          )}
        </div>
      )}
      <CodeFinding code={c.code} codeBlock={c.codeBlock} fix={c.fix} fixBlock={c.fixBlock} tr={tr} renderText={t => <ChainText text={t} />} />
      {c.next.length > 0 && (
        <div className="cx-evidence" data-tc-next="" style={SECTION}>
          {head('ai.tn.next')}
          <Steps {...(sade ? {} : { style: LIST })}>{c.next.map((n, i) => <li key={i}><ChainText text={n} /></li>)}</Steps>
        </div>
      )}
      {view && other && (
        <details className="cm-md-details" data-tc-details="">
          <summary>{tr('ai.tc.details')}{sade && <><span className="cosre-tr__sum">{fill(tr('ai.tc.sum.spans'), { n: view.spans })} · {logsCount}</span><ChevronDown size={16} aria-hidden="true" /></>}</summary>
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
      {!busy && <div className="field-hint" data-tc-footer="">{tr(!sade || c.paras.length ? 'ai.tc.footer' : c.logs || c.next.length || c.code ? 'ai.tc.footerFallback' : 'ai.tc.footerNoAi')}</div>}
    </div>
  );
}
