// MessageList — v0.10.1650 (CoSRE v2 Faz 2b B2, plan §3 / §10). v2'nin CEVAP
// yolu: AI SDK mesajları v1 balonlarıyla çizilir — operatör aynı sohbeti
// görür, yalnız akış farklıdır.
//   • Asistan metni: visibleParts(m) — akışta reset edilen taslak GİZLİ, bitince
//     kalıcı silinmiş (2a çekirdeği).
//   • v0.10.1656 (B3): asistan mesajı lib/cosre/toChatTurn ile v1 ChatTurn'üne
//     katlanır ve v1 ChatBubble çizer — "Nasıl cevapladım" adım açılırı (akarken
//     açık, bitince kapalı), araç çipleri + şeffaflık paneli, bütçe özeti;
//     durdurma notu ve hata satırı da v1'inki.
//   • v0.10.1659 (B4): exchangeId + cevabın kanıt çipleri (data-evidence-summary);
//     açılan her araç kanıtının altında İlgili / İlgisiz, eylem satırında Not
//     (components/ai/EvidenceRelevance → cosre_signals). 👍/👎 yok.
//   • v0.10.1710: adımlar YALNIZ kartlarda (StepList) — balonun "Nasıl
//     cevapladım" açılırı hideSteps ile çizilmez; İlgili / İlgisiz kartın
//     altında (aynı s<i>, aynı exchangeId), rozetler data-stop satırında.
//   • v0.10.1660 (B5): veri blokları (data-block-* 13 tür → v1 kartları), Aç →
//     link çipleri (data-links + link blokları), Kaynaklar listesi (source-*),
//     kod kilidi (codeRead), takip çipleri (v1 FollowupChips, son cevap),
//     hata satırı + "↺ Yeniden dene" (regenerate), durdurma notu — hepsi v1'in.
//   • agent-core S5: data-approval → balonun altında ApprovalCard (Onayla /
//     Reddet); yalnız son mesaj ve akış yokken cevaplanır.
//   • v0.10.2101 (experience-audit D4): data-links title/summary taşıyorsa
//     balonun altında SummaryLinkCard; o linkler balonda çip olarak çizilmez.
//   • v0.10.2102 (D2): data-question → balonun altında QuestionCard; son, bitmiş
//     cevapta etkin, sonraki turdan sonra pasif + seçilen işaretli.
//   • v0.10.2353 (interaction-audit I5): data-action → balonun altında ActionCard
//     (Onayla / İptal; bitmiş cevapta); onayın data-action-result'ı mesaja eklenir.
//   • v0.10.2363 (investigation-design S5): data-block-{exception,trace,logs,
//     anomaly} → balonun altında tembel kanıt kartları (evidence/parts).
//   • v0.10.2472: her bitmiş cevapta "Yeniden üret" (aynı kullanıcı turu, bu
//     cevabın yerine), son kullanıcı mesajında "Düzenle" (MessageTurnActions).
//   • v0.10.2533 (chat-improvement dilim 7): hata satırı chatFailure ile (kopma /
//     çevrimdışı cümlesi, tanınmayan hata genel metin + ayrıntı ipucu; ham metin
//     basılmaz); bitmiş ama metinsiz turda boş balon yerine not + Yeniden üret;
//     tur / çağrı / bağlam bütçesiyle duran son cevapta "Devam et" çipi (takip
//     sorusu; data-stop reason'dan).
//   • Bilinmeyen parça çizilmez (çökmez).
// Sunumsal: Chat örneği yok (katalog ve testler statik mesajla da çizer).
import { useMemo } from 'react';
import '@/styles/cosreChat.css';
import { ChatBubble, ChatBubbleSlotsContext, type ChatBubbleSlots } from '@/components/ai/ChatBubble';
import { MessageNote } from '@/components/ai/EvidenceRelevance';
import { CosreCorrectButton } from '@/components/ai/CosreCorrectButton'; // CoSRE Faz E
import { COSRE_LANG } from '@/components/ai/capabilityHints';
import { AiThinking } from '@/components/ai/AiThinking';
import { FollowupChips } from '@/components/ai/FollowupChips';
import type { ChatSendOpts } from '@/components/ai/useChatThread';
import { conversationFollowups } from '@/components/ai/explainTurn';
import { Button } from '@/components/shadcn/button';
import { tf } from '@/lib/i18n';
import { toChatTurn, userTurn } from '@/lib/cosre/toChatTurn';
import type { CosreUIMessage } from '@/lib/cosre/resetReducer';
import type { ChatExplainAsk, ChatTurn, CosreApprovalAnswer, CosreEndpointPick, CosreQuestion, CosreSuggestion } from '@/lib/types';
import { approvalAnswer, approvalViews } from '@/lib/cosre/approval';
import { ApprovalCard } from './ApprovalCard';
import { InlineSteps, StepList, flowView, scopeChangeNotes, scopeOf, stepsView, stopBadges, summarizeToken, type StepView } from '../evidence';
import { EVIDENCE_STRINGS as ET } from '../evidence/strings';
import type { CosreStepDirective } from '@/lib/types';
import { TeamPickCard } from './TeamPickCard';
import { showTeamPick } from './teamPick';
import { EndpointPickCard } from './EndpointPickCard';
import { pickOf, showEndpointPick } from './endpointPick';
import { SummaryLinkCard } from './SummaryLinkCard';
import { QuestionCard } from './QuestionCard';
import { questionOf } from './question';
import { questionChoice } from '@/lib/cosre/cosrePersist';
import { bubbleTurnForCard, linkCardOf } from './linkCard';
import { ActionCard } from './ActionCard';
import { parseDataAction, parseDataActionResult, parseDataSuggestions } from '@/lib/cosre/protocol';
import { SuggestionChips } from './SuggestionChips';
import { evidencePartsOf } from '@/lib/cosre/evidenceParts';
import { EvidenceParts } from '../evidence/parts/EvidenceParts';
import { EditableUserMessage, RegenerateButton } from './MessageTurnActions';
import { Chip } from '@/components/ui';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { tCosre } from '@/components/ai/capabilityHints';
import { useOnline } from '@/lib/cosre/useOnline';
import { cosreFailure, failureClassOf } from './chatFailure';
import type { CosreStopReason } from '@/lib/types';

/** v0.10.2533 — "Devam et" çipinin çıktığı durma nedenleri (tur / çağrı / bağlam bütçesi). */
const CONTINUE_STOPS: ReadonlySet<CosreStopReason> = new Set<CosreStopReason>(['round_cap', 'call_cap', 'token_budget']);

/** useChat durumu (ai ChatStatus ile aynı küme; tip importu katalogdan bağımsız). */
export type CosreChatStatus = 'submitted' | 'streaming' | 'ready' | 'error';
/** v2 sohbet mesajı (katalog / testler lib/cosre'yi doğrudan anmasın diye). */
export type CosreChatMessage = CosreUIMessage;
type Part = CosreUIMessage['parts'][number];

export interface MessageListProps {
  messages: readonly CosreUIMessage[];
  visibleParts: (m: CosreUIMessage) => Part[];
  status: CosreChatStatus;
  error?: Error;
  /** v0.10.1660 (B5) — takip çipi tıkı (v1 askChip: metin + çipin kapsamı). Yoksa çip çizilmez. */
  onAsk?: (text: string, opts?: ChatSendOpts) => void;
  /** v0.10.1660 (B5) — hatalı son turda "↺ Yeniden dene" (SDK regenerate). */
  onRetry?: () => void;
  /** agent-core S5 — onay kartı cevabı (son mesaj, akış yokken). Yoksa kart salt-okur. */
  onApproval?: (a: CosreApprovalAnswer) => void;
  /** v0.10.1725 — "Takımını seç" kartı (son cevap, data-scope teamPick, akış yokken). Yoksa kart çizilmez. */
  teamPick?: { initial?: string; onPick(team: string): void; onPickService(service: string): void; onUnscoped(): void };
  /** v0.10.1737 — "Endpoint seç" kartı (son cevap, data-pick, akış yokken). Yoksa kart çizilmez. */
  endpointPick?: { onInspect(pick: CosreEndpointPick, route: string): void; onSummarize(): void };
  /** v0.10.1787 — /cosre v2 tam sayfası: adımlar katlı tek satır (StepList compact). Sheet vermez. */
  compactSteps?: boolean;
  /** v0.10.2102 — netleştirme sorusu kartının tıkı (son cevap, akış yokken). Yoksa kart pasif. */
  onQuestion?: (option: CosreQuestion['options'][number]) => void;
  /** v0.10.2333 (F1) — geçerli ara durum cümlesi (transient data-status); yalnız akan son cevapta. */
  statusLine?: string | null;
  /** v0.10.2353 — onaylı aksiyon kartı: onayın sonucu mesaja eklenir; yoksa kart salt okur. */
  action?: { conversationId(): string | null; onResult(messageId: string, part: { type: string; id?: string; data?: unknown }): void };
  /** v0.10.2364 (I3) — öneri çipi tıkı (son, bitmiş cevap); yoksa çip çizilmez. */
  onSuggest?: (chip: CosreSuggestion) => void;
  /** v0.10.2368 (I2) — adım menüsü (akış yokken); yoksa menü çizilmez. */
  onStepRedirect?: (messageId: string, step: StepView, d: CosreStepDirective) => void;
  /** v0.10.2368 (I2) — akan cevabı durdurup özet ister (son jetonlu adımın jetonu). */
  onStopSummarize?: (token: string) => void;
  /** v0.10.2472 — bitmiş her cevapta "Yeniden üret" (asistan mesajı kimliği); yoksa düğme yok. */
  onRegenerate?: (messageId: string) => void;
  /** v0.10.2472 — son kullanıcı mesajında "Düzenle" (mesaj kimliği + yeni metin); yoksa düğme yok. */
  onEdit?: (messageId: string, text: string) => void;
}

export function MessageList({ messages, visibleParts, status, error, onAsk, onRetry, onApproval, teamPick, endpointPick, compactSteps, onQuestion, statusLine, action, onSuggest, onStepRedirect, onStopSummarize, onRegenerate, onEdit }: MessageListProps) {
  const busy = status === 'submitted' || status === 'streaming';
  const last = messages.at(-1);
  const errText = status === 'error' && error ? error.message : undefined;
  // araç seti dilim 5 — kapsam önceki cevaptan farklıysa mesajın üstünde tek satır.
  const scopeNotes = useMemo(() => scopeChangeNotes(messages), [messages]);
  const lastUserId = useMemo(() => messages.findLast(m => m.role === 'user')?.id, [messages]);
  // v0.10.2624 — özne çekmecesinde yedek çipler öznenin (explainTurn.conversationFollowups).
  const followupFallback = useMemo(
    () => conversationFollowups(messages.filter(m => m.role === 'user').map(m => m.metadata?.explainAsk)), [messages]);
  const online = useOnline();
  return (
    <>
      {messages.map((m, i) => {
        if (m.role === 'user') {
          if (onEdit && m.id === lastUserId && !busy) {
            return (
              <EditableUserMessage key={m.id} text={userTurn(m).text ?? ''} onEdit={t => onEdit(m.id, t)}>
                <UserMessage m={m} />
              </EditableUserMessage>
            );
          }
          return <UserMessage key={m.id} m={m} />;
        }
        if (m.role !== 'assistant') return null;
        const isLast = i === messages.length - 1;
        const prev = messages[i - 1];
        const next = messages[i + 1];
        return <AssistantMessage key={m.id} m={m} visibleParts={visibleParts} live={isLast && busy} error={isLast ? errText : undefined}
          explainAsk={prev?.role === 'user' ? prev.metadata?.explainAsk : undefined} scopeNote={scopeNotes.get(m.id)} followupFallback={followupFallback}
          followups={isLast && status === 'ready' ? onAsk : undefined} onRetry={isLast && errText ? onRetry : undefined}
          onApproval={isLast && !busy ? onApproval : undefined} teamPick={isLast && !busy ? teamPick : undefined}
          endpointPick={isLast && !busy ? endpointPick : undefined} compactSteps={compactSteps}
          onQuestion={isLast && !busy ? onQuestion : undefined} next={next}
          statusLine={isLast && busy ? statusLine : undefined} action={action}
          onSuggest={isLast && status === 'ready' ? onSuggest : undefined}
          onStepRedirect={!busy ? onStepRedirect : undefined} onStopSummarize={isLast && busy ? onStopSummarize : undefined}
          onRegenerate={!busy && !(isLast && errText) && onRegenerate ? () => onRegenerate(m.id) : undefined}
          online={online} onContinue={isLast && status === 'ready' ? onAsk : undefined} />;
      })}
      {/* İlk parça gelmeden (yalnız soru gitti): v1 bekleyiş göstergesi. */}
      {busy && last?.role !== 'assistant' && (last?.metadata?.explainAsk
        // v0.10.1672 (B7) — açıklama turu: v1 gibi baştan künyeli bekleyen balon (ExplainBody yükleniyor).
        ? <ChatBubble turn={{ role: 'assistant', text: '', pending: true, explain: { kind: last.metadata.explainAsk.kind, id: last.metadata.explainAsk.id } }} />
        : <div className="cm-msg cm-msg--ai cm-wait-row" data-cosre-thinking=""><AiThinking /></div>
      )}
      {/* Asistan mesajı oluşmadan gelen hata: balon yok, v1 dilinde satır. */}
      {errText && last?.role !== 'assistant' && <ErrorLine message={errText} online={online} onRetry={onRetry} />}
    </>
  );
}

function UserMessage({ m }: { m: CosreUIMessage }) {
  const turn = useMemo<ChatTurn>(() => userTurn(m), [m]); // v0.10.1672 (B7) — açıklama niyeti dahil
  return <ChatBubble turn={turn} />;
}

function AssistantMessage({ m, visibleParts, live, error, followups, followupFallback, onRetry, explainAsk, onApproval, scopeNote, teamPick, endpointPick, compactSteps, onQuestion, next, statusLine, action, onSuggest, onStepRedirect, onStopSummarize, onRegenerate, online, onContinue }: {
  m: CosreUIMessage; visibleParts: (m: CosreUIMessage) => Part[]; live: boolean; error?: string;
  /** araç seti dilim 5 — kapsam değişimi notu (önceki cevaptan farklıysa). */
  scopeNote?: string;
  /** Son, bitmiş cevap: takip çiplerinin sahibi (v1 showFollowups). */
  followups?: (text: string, opts?: ChatSendOpts) => void;
  onRetry?: () => void;
  /** v0.10.1672 (B7) — önceki kullanıcı turunun açıklama niyeti (geçici künye). */
  explainAsk?: ChatExplainAsk;
  /** v0.10.2624 — çipsiz turun yedek listesi (özne çekmecesinde öznenin çipleri). */
  followupFallback: string[];
  /** agent-core S5 — onay kartı cevabı; yoksa kart düğmesiz. */
  onApproval?: (a: CosreApprovalAnswer) => void;
  teamPick?: MessageListProps['teamPick'];
  endpointPick?: MessageListProps['endpointPick'];
  compactSteps?: boolean;
  onQuestion?: MessageListProps['onQuestion'];
  /** v0.10.2102 — sonraki mesaj (pasif soru kartının seçimi; v0.10.2104 tık kimliği önce). */
  next?: CosreUIMessage;
  /** v0.10.2333 (F1) — ara durum cümlesi; "Düşünüyor…" yerine, metin gelince kaybolur. */
  statusLine?: string | null;
  action?: MessageListProps['action'];
  onSuggest?: MessageListProps['onSuggest'];
  onStepRedirect?: MessageListProps['onStepRedirect'];
  onStopSummarize?: MessageListProps['onStopSummarize'];
  /** v0.10.2472 — bu cevabı yeniden üret (bitmiş, akış yokken). */
  onRegenerate?: () => void;
  /** v0.10.2533 — tarayıcı çevrimiçi mi (hata metni: kopma / çevrimdışı). */
  online: boolean;
  /** v0.10.2533 — son, bitmiş cevap: "Devam et" takip sorusunu gönderir. */
  onContinue?: (text: string, opts?: ChatSendOpts) => void;
}) {
  const actionCard = useMemo(() => { // v0.10.2353
    const p = m.parts.findLast(x => x.type === 'data-action');
    return p ? parseDataAction(p as { type: string; data?: unknown }) : null;
  }, [m.parts]);
  const actionResult = useMemo(() => {
    const p = m.parts.findLast(x => x.type === 'data-action-result');
    return p ? parseDataActionResult(p as { type: string; data?: unknown }) : null;
  }, [m.parts]);
  const suggestions = useMemo(() => { // v0.10.2364 — I3
    const p = m.parts.findLast(x => x.type === 'data-suggestions');
    return p ? parseDataSuggestions(p as { type: string; data?: unknown }) : null;
  }, [m.parts]);
  const approvals = useMemo(() => approvalViews(m), [m]);
  const epPick = useMemo(() => pickOf(m.parts), [m.parts]); // v0.10.1737
  const linkCard = useMemo(() => linkCardOf(m.parts), [m.parts]); // v0.10.2101
  const question = useMemo(() => questionOf(m.parts), [m.parts]); // v0.10.2102
  const evParts = useMemo(() => evidencePartsOf(m.parts as readonly { type: string; id?: string; data?: unknown }[]), [m.parts]); // v0.10.2362
  // araç seti dilim 5 (G4) — adım kartları cevabın ÜSTÜNDE (data-tool-result / data-stop).
  const steps = useMemo(() => stepsView(visibleParts(m)), [m, visibleParts]);
  // v0.10.2491 — inline akış: anlatım parçası varsa adımlar gruplar hâlinde
  // cevabın içinde (InlineSteps); yoksa (block kipi / eski arşiv) StepList aynen.
  const flow = useMemo(() => flowView(visibleParts(m), steps), [m, visibleParts, steps]);
  // SDK akışta son mesajı her parçada yeni nesneyle değiştirir; bitmiş
  // mesajlar kimliğini korur → ChatBubble (memo) yalnız akan balonu çizer.
  const turn = useMemo(() => toChatTurn(m, visibleParts(m), { pending: live, error, explainAsk, statusLine }), [m, visibleParts, live, error, explainAsk, statusLine]);
  const showCard = !!linkCard && !live && !turn.error;
  const bubbleTurn = useMemo(() => (showCard ? bubbleTurnForCard(turn, linkCard) : turn), [showCard, turn, linkCard]);
  const xid = live ? undefined : turn.exchangeId;
  const failCls = useMemo(() => failureClassOf(m.parts as readonly { type: string; data?: unknown }[]), [m.parts]);
  // v0.10.2533 — bitmiş, hatasız, metinsiz ve kartsız tur: boş balon yerine not.
  const empty = !live && !turn.error && !turn.stopped && !turn.text?.trim() && !turn.explain && !turn.blocks?.length
    && !approvals.length && !actionCard && !question && !linkCard && !evParts.length
    && !showEndpointPick(epPick) && !showTeamPick(scopeOf(m.parts)) && steps.stop?.reason !== 'approval_pending';
  const slots = useMemo<ChatBubbleSlots>(() => ({
    hideSteps: true,
    sade: true,
    // v0.10.2529 — balonun eylem satırı + AI etiketi sohbetin dilinde (sabit TR).
    lang: COSRE_LANG,
    // CoSRE Faz E — "Düzelt": açık düzeltme → ekip notu (tık-only kayıt).
    actionsExtra: <>
      {onRegenerate && !live && <RegenerateButton onRegenerate={onRegenerate} />}
      <MessageNote exchangeId={xid} /><CosreCorrectButton exchangeId={xid} />
    </>,
    errorView: e => <FailureText view={cosreFailure(e, { online, cls: failCls })} />,
    emptyNote: empty ? (
      <div className="flex flex-wrap items-center gap-1.5" data-cosre-empty="">
        <span className="cm-msg-note">{tCosre('cosre.empty.answer')}</span>
        {onRegenerate && <RegenerateButton onRegenerate={onRegenerate} />}
      </div>
    ) : undefined,
  }), [xid, onRegenerate, live, online, failCls, empty]);
  const badges = useMemo(() => stopBadges(turn, steps.stop), [turn, steps.stop]);
  const sumToken = live && onStopSummarize ? summarizeToken(steps) : undefined; // v0.10.2368 — I2
  // v1 showFollowups: bitmiş, hatasız, metinli son cevap.
  const showFu = !!followups && !turn.error && !!turn.text;
  // v0.10.2364 (I3) — sunucunun öneri çipleri varsa takip çiplerinin yerine geçer.
  const showSg = !!suggestions && !!onSuggest && !turn.error && !!turn.text;
  // v0.10.2533 — bütçeyle duran son cevap: "Devam et" (kaldığı yerden sürdürmesini isteyen takip sorusu).
  const showContinue = !!onContinue && !live && !turn.error && !!steps.stop && CONTINUE_STOPS.has(steps.stop.reason);
  // Açıklama turu baştan ExplainBody çizer (v1: bekleyen künye, kendi yükleniyor'u).
  if (live && !turn.text && !turn.steps?.length && !turn.explain) {
    return <div className="cm-msg cm-msg--ai cm-wait-row" data-cosre-thinking=""><AiThinking label={turn.statusLine} /></div>;
  }
  return (
    <div data-cosre-message={m.id} className="contents">
      {scopeNote && <div className="cm-msg-note text-muted-foreground" data-cosre-scope-note="">{scopeNote}</div>}
      {flow ? (
        <InlineSteps flow={flow} view={steps} live={live} exchangeId={xid} badges={badges}
          onRedirect={onStepRedirect ? (s, d) => onStepRedirect(m.id, s, d) : undefined} />
      ) : (
        <StepList view={steps} live={live} exchangeId={xid} badges={badges} compact={compactSteps}
          onRedirect={onStepRedirect ? (s, d) => onStepRedirect(m.id, s, d) : undefined} />
      )}
      {live && onStopSummarize && sumToken && (
        <Button variant="outline" size="xs" className="cm-msg cm-msg--ai self-start" data-cosre-stop-summarize=""
          onClick={() => onStopSummarize(sumToken)}>{ET.stopSummarize}</Button>
      )}
      <ChatBubbleSlotsContext.Provider value={slots}>
        <ChatBubble turn={bubbleTurn} onRetry={onRetry} shownFollowups={showFu ? turn.followups : undefined} />
      </ChatBubbleSlotsContext.Provider>
      <EvidenceParts parts={evParts} />
      {showCard && linkCard && <SummaryLinkCard card={linkCard} />}
      {question && !live && !turn.error && (
        <QuestionCard question={question} onAnswer={onQuestion} chosen={questionChoice(question, next)} />
      )}
      {approvals.map(v => (
        <ApprovalCard key={v.approval.toolCallId} view={v} disabled={!onApproval}
          onAnswer={onApproval ? ok => onApproval(approvalAnswer(v, ok)) : undefined} />
      ))}
      {actionCard && !live && (
        <ActionCard card={actionCard} result={actionResult} conversationId={action?.conversationId}
          onResult={action ? part => action.onResult(m.id, part) : undefined} />
      )}
      {/* v0.10.2543 — hatayla biten turda kart çizilmez: "Yeniden dene" ile "Seç ve yeniden sor" yan
          yana iki ayrı çare gibi duruyordu, oysa takım seçmek model / bağlantı hatasını gidermez. */}
      {teamPick && !turn.error && showTeamPick(scopeOf(m.parts)) && (
        <TeamPickCard initial={teamPick.initial} onPick={teamPick.onPick} onPickService={teamPick.onPickService} onUnscoped={teamPick.onUnscoped} />
      )}
      {endpointPick && showEndpointPick(epPick) && (
        <EndpointPickCard pick={epPick} onInspect={route => endpointPick.onInspect(epPick, route)} onSummarize={endpointPick.onSummarize} />
      )}
      {showContinue && (
        <div className="cm-followups" data-cosre-continue="">
          <Chip pill title={tCosre('cosre.continue.title')} onClick={() => onContinue?.(tCosre('cosre.continue.ask'))}>
            {tCosre('cosre.continue')}
          </Chip>
        </div>
      )}
      {showSg && suggestions && <SuggestionChips suggestions={suggestions} onSuggest={onSuggest} />}
      {showFu && !showSg && (
        <div className="cm-followups" data-cosre-followups="">
          <FollowupChips plain followups={turn.followups} suggestions={turn.suggestions} fallback={followupFallback}
            exchangeId={turn.exchangeId} onAsk={followups} />
        </div>
      )}
    </div>
  );
}

function ErrorLine({ message, online, onRetry }: { message: string; online: boolean; onRetry?: () => void }) {
  return (
    <>
      <div className="cm-msg-note text-destructive"><FailureText view={cosreFailure(message, { online })} /></div>
      {onRetry && <Button variant="secondary" size="sm" onClick={onRetry}>{tCosre('chatB.retryBtn')}</Button>}
    </>
  );
}

/** v0.10.2533 — v2 hata cümlesi; ham metin yalnız ayrıntı ipucunda (HelpTip). */
function FailureText({ view }: { view: ReturnType<typeof cosreFailure> }) {
  return (
    <span className="inline-flex items-start gap-1 text-destructive" role="alert" data-cosre-failure={view.kind}>
      <span>⚠ {view.text}</span>
      {view.raw && <HelpTip text={tf('cosre.fail.detail', COSRE_LANG, { raw: view.raw })} testId="cosre-failure-detail" />}
    </span>
  );
}
