// CosreChatV2 — v0.10.1647 (CoSRE v2 Faz 2b B1, plan §1.2 / §4). v2 sohbetinin
// kapsayıcısı; kabuk kapısı (CopilotChatGate) bunu YALNIZ dinamik import() ile
// çeker (ayrı tembel chunk) ve bayrak açıkken ilk açılma niyetinde mount eder.
// Bir kez mount olunca mount kalır (v1 deseni: taslak/thread gezinmede korunur).
//
// v0.10.1650 (B2, plan §10 bağlayıcı revizyon): v2, v1'in açılış ekranını ve
// composer'ını AYNEN kullanır — v0.10.1697: karşılama artık v2'nin kendi
// CosreWelcomeV2'si (mockup B, operatör onayı 2026-10-31; v1 CosreWelcome aynen),
// CosreComposerForm (Aa / Derin / Kod, model seçici, `@` kapsam + `/` komut,
// Soru kapsamı + pin) — aynı kancalarla (ai/cosreAsk).
// Yalnız cevap yolu farklı: gönderim useCosreChat → POST /api/cosre/v2/chat,
// gövdenin `context`i v1 kuralıyla (requestContext); cevap MessageList
// (renderMessage motoru, visibleParts ile reset gizleme). Sohbet state'i bu
// her-zaman-mount bileşende: Sheet kapanınca içerik söker, konuşma kalır.
//
// v0.10.1660 (B5) — takip çipleri askChip'e, "↺ Yeniden dene" SDK regenerate'ine,
// cevabın `open` yönergesi bir kez SPA navigasyonuna bağlı.
//
// v0.10.1672 (B7) — bağlam paritesi: gövdeye `conversation`, `wikiRefs` ve son
// açıklama turunun takip bağlamı (ai/useExplainContext — v1 ile AYNI kanca:
// explain / subject / trace / page / env / pencere; bağlam şeridinde "✨ trace"
// çipi, canlı TraceContextLine). Kullanıcı mesajı niyeti metadata'da taşır
// (explainAsk fresh'siz + pencere) → bekleyen cevap baştan açıklama balonu,
// "↺ Yeniden dene" aynı niyet ve pencereyle.
//
// Açılış yolları (v1 ile aynı):
//   • FAB (kapalıyken bu bileşen çizer; kritik-problem rozeti aynı RQ anahtarı)
//   • `?chat=<id>` → açılır ve o konuşma YÜKLENİR (v0.10.1664 B6); açık
//     thread ⇔ `?chat=` (lib/chatUrl.syncChatParam, v1 ile aynı saf çekirdek,
//     replace:true). Kayıt finish'ten sonra chat.messages'tan (useConversation):
//     aynı uç + aynı blob → bayrak çevrilince thread iki UI'da da açılır.
//     Başlıkta 🕘 Geçmiş (v1 paneli, CopilotChat ChatHistoryPanel); sol kenar tutamağı
//     (SheetResizeHandle) v1 ile aynı genişlik anahtarı.
//   • `coremetry:ai-ask` → açılır + soruyu gönderir; AI_PREFILL_EVENT → açılır +
//     composer'ı doldurur (GÖNDERMEZ) — v1 köprüleriyle aynı.
//   • `?ai=<özne>` (✨ Explain düğmeleri, nudge, derin linkler) → v0.10.1672
//     (B7) v1 ile aynı TEK SEFERLİK niyet: Sheet açılır, açıklama SOHBET TURU
//     olarak gider (context.explainAsk), `?ai=` (+ `?aicode=`) hemen düşer.
import { apiErrorText } from '@/lib/apiErrorText';
import { codeAskReply } from '@/components/ai/codeQuestion';
import { useEffect, useMemo, useRef, useState } from 'react';
import '@/styles/cosreChat.css';
import { useCatalogs } from '@/lib/i18n';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { mergeOpenHref } from '@/lib/openHref';
import { isSafeAppPath } from '@/lib/safeAppPath';
import { useOpenP1Count } from '@/lib/queries';
import { useCosreBriefing } from '@/lib/queries/copilot';
import { AI_CODE_PARAM, AI_SRC_PARAM, formatAiParam } from '@/lib/aiSubject';
import { takeMetricPanelAsk } from '@/lib/pageContextOverlay';
import { toChatTurns } from '@/lib/cosre/toChatTurn';
import { useAiSubject } from '@/components/ai/useAiSubject';
import { useExplainContext } from '@/components/ai/useExplainContext';
import { prevWikiRefs } from '@/components/ai/chatWikiRefs';
import { TraceContextLine } from '@/components/coremetry/ai/TraceContextLine';
import { getRaw } from '@/lib/storage';
import { useTraceAiContext } from '@/lib/traceAiContext';
import { syncChatParam } from '@/lib/chatUrl';
import type { AiConversationSummary, ChatTurn, CosreApprovalAnswer, CosreEndpointPick, CosreStepDirective, CosreStepRedirect, CosreSuggestion, CosreSuggestionPick } from '@/lib/types';
import { noteSuggestionsIgnored } from './SuggestionChips';
import { useChatHistory } from '@/components/ai/useChatHistory';
import { cosreFullPageHref } from '@/components/ai/drawerFullPage';
import { useConversation } from './useConversation';
import { SheetResizeHandle } from './SheetResizeHandle';
import type { ChatExplainAsk } from '@/lib/types';
import { COSRE_DRAWER_WIDTH_KEY, cosreSheetWidth } from '@/lib/cosre/sheetWidth';
import { useCosreChat } from '@/lib/cosre/useCosreChat';
import { hasCodeLock, hasCompletedExchange, toPersistMessages } from '@/lib/cosre/cosrePersist';
import { isPlainLeftClick } from '@/lib/a11y';
import { toast } from '@/lib/toast';
import { AI_PREFILL_EVENT, COSRE_PANEL_EVENT, nextPanelOpen, type AIAskDetail, type AIPrefillDetail, type CosrePanelDetail } from '@/components/ai/aiEvents';
import { tCosre } from '@/components/ai/capabilityHints'; // sohbetin dili (karşılamayla aynı)
import { pageStarters as buildPageStarters } from '@/lib/cosre/pageStarters'; // wave 3 — sayfa türüne göre hazır sorular
import { useCosreDock, useCosreDockPref } from '@/lib/cosre/dock'; // v0.10.2459 — docked isteğe bağlı
import { AI_DRAWER_WIDTH } from '@/components/ai/answerCard';
import { CopilotFab } from '@/components/ai/CopilotFab';
import { useCosreAskContext, useCosreComposerInput, useCosreWelcomeData } from '@/components/ai/cosreAsk';
import { answerStartOf, useStickToBottomState } from '@/components/ai/stickToBottom';
import { explainAskFor, explainAskSubject, explainContextLabel, explainTurnSendOpts, withoutFresh } from '@/components/ai/explainTurn';
import type { ChatSendOpts } from '@/components/ai/useChatThread';
import { ChatHistoryPanel, CosreComposerForm, deleteConversation } from '@/components/CopilotChat';
import { CosreTeamScopeChip, CosreWelcomeV2 } from './CosreWelcomeV2';
import { useCosreTeamScope } from './useCosreTeamScope';
import { withTeamPick, type TeamPickResend } from './teamPick';
import { endpointInspectText, withEndpointInspect, withEndpointSummarize } from './endpointPick';
import { withClarifyOption } from './question';
import { briefingView } from './briefingView';
import { useOpenTeamServices } from './useOpenTeamServices';
import type { BriefingLineRef } from './BriefingFeed';
import { ArrowDown, Clock, PanelRight, SquareArrowOutUpRight, Trash2 } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { convStateLine, convWindow, latestConvState, withStateEcho, withWindowDrop } from './convState';
import { withConversationItems, type ContextKey } from '@/components/ai/chatContextScope';
import { useBusinessCodeLabel } from '@/components/coremetry/BusinessCode';
import { CosreSheet } from './CosreSheet';
import { CosrePageLayout } from '../page/CosrePageLayout';
import { MessageList } from './MessageList';
import { ChatNotices } from './ChatNotices';
import { useOnline } from '@/lib/cosre/useOnline';
import { ScopeBadge, latestScope, type StepView } from '../evidence';
import { EVIDENCE_STRINGS as ET } from '../evidence/strings';
import { cosreRequestContext } from './requestContext';
import { COSRE_V2_STRINGS as T } from './strings';

export interface CosreChatV2Props {
  defaultOpen?: boolean;
  /** v0.10.1785 — 'page': /cosre tam sayfası (CosrePageLayout: kenar çubuğu +
   *  gövde, Sheet / FAB / tutamak yok, hep açık). Varsayılan 'sheet' bugünkü yol. */
  variant?: 'sheet' | 'page';
}

export function CosreChatV2({ defaultOpen = false, variant = 'sheet' }: CosreChatV2Props) {
  useCatalogs(); // v0.10.2421 — sabit Türkçe CoSRE metni TR kataloğu gelince yeniden çizilsin
  const isPage = variant === 'page';
  const [openState, setOpen] = useState(defaultOpen);
  const open = isPage || openState; // v0.10.1785 — sayfa kipinde hep açık (v1 isPage ile aynı)
  const [sp] = useSearchParams();

  // Adres niyeti render sırasında (türetilmiş state; kapı deseni).
  const chatParam = sp.get('chat') ?? '';
  const [seenChat, setSeenChat] = useState('');
  if (chatParam !== seenChat) {
    setSeenChat(chatParam);
    if (chatParam && !open) setOpen(true);
  }

  // v1 ile ORTAK kancalar (ai/cosreAsk): bağlam, composer girdisi, karşılama.
  const ask = useCosreAskContext();
  const conv = useConversation();
  const online = useOnline(); // v0.10.2533 (chat dilim 7) — çevrimdışı uyarısı
  const { messages, status, error, sendMessage, stop, setMessages, regenerate, visibleParts, answerApproval, statusLine } = useCosreChat({ onPersist: conv.persist });
  const busy = status === 'submitted' || status === 'streaming';
  const busyRef = useRef(busy);
  busyRef.current = busy;
  const codeLocked = useMemo(() => messages.some(hasCodeLock), [messages]);
  // araç seti dilim 5 — başlık rozeti: son cevabın data-scope'u (yoksa rozet yok).
  const scope = useMemo(() => latestScope(messages), [messages]);
  // v0.10.2325 — konuşma durumu (data-state): salt okunur tek satır + Redis'siz yankı.
  const convState = useMemo(() => latestConvState(messages), [messages]);
  const stateChName = useBusinessCodeLabel('channel', convState?.channelCode); // v0.10.2525 — iş kodları sözlüğü
  const stateFnName = useBusinessCodeLabel('function', convState?.functionCode);
  // v0.10.2550 — tek pencere göstergesi: konuşmanın açık penceresi ve kapsamı bağlam şeridinde
  // (eski ayrı "Konuşma bağlamı" satırı kalktı). ✕ ile düşen pencere: sonraki istek statePatch taşır.
  const scopeLine = convStateLine(convState, { channel: stateChName, function: stateFnName }, { noWindow: true });
  const convWin = convWindow(convState);
  const [convWinOff, setConvWinOff] = useState<string | null>(null);
  const convWinShown = convWin && convWin.key !== convWinOff ? convWin : null;
  const dropWindow = !!convWin && convWin.key === convWinOff;
  // v0.10.1664 (B6) — taslak konuşmanın yuvasında (v1 ile aynı anahtar).
  const composer = useCosreComposerInput(conv.conversationId, ask.page, ask.chipTrace);
  // v2 karşılaması (mockup B, 2026-10-31): hata hapı yok → selam isteği de yok; takım tek kapsam.
  const welcomeActive = ask.enabled === true && open && messages.length === 0;
  const welcome = useCosreWelcomeData(welcomeActive, ask.env, { greeting: false });
  const teamScope = useCosreTeamScope(welcome.team, welcome.teamSettled);
  // v0.10.2418 — takım seçimi arkadaki sayfayı süzülü /services yapar.
  const openTeamServices = useOpenTeamServices();
  // v0.10.1700 — brifing kartı (Faz 1 ucu); yalnız karşılama ekrandayken, kendi poll'u yok.
  // v0.10.2417 — brifing karşılamada gösterilmiyor: istek de atılmaz.
  const briefingQ = useCosreBriefing(false, ask.env);
  const briefing = useMemo(() => briefingView(briefingQ.data, teamScope.picked), [briefingQ.data, teamScope.picked]);
  const scrollRef = useRef<HTMLDivElement>(null);
  const { pin: pinBottom, toBottom, atBottom, attach: attachScroll } = useStickToBottomState(scrollRef, [messages, open], answerStartOf);

  // Gönderim: v1 send'in v2 karşılığı. Akarken gelen soru: akışı durdur, sonra
  // gönder (v1 "durdur ve gönder"). Güncel değerler ref'ten (dinleyiciler bayat
  // closure çağırmasın — v1 useChatThread deseni).
  // v0.10.1672 (B7) — konuşmanın v1 tur görünümü: takip bağlamı + wikiRefs v1
  // saf yardımcılarından (activeExplainFrom / prevWikiRefs) aynı kuralla.
  const turns = useMemo(() => toChatTurns(messages, visibleParts), [messages, visibleParts]);
  const explainCtx = useExplainContext({
    turns, ctxExcluded: ask.ctxExcluded, setCtxExcluded: ask.setCtxExcluded,
    baseCtxItems: ask.baseCtxItems, conversationId: conv.conversationId,
    ctxOverride: ask.ctxOverride, setCtxOverride: ask.setCtxOverride, // v0.10.2536
  });
  // 2027-01-02 — bağlam satırı cevap yazılırken de durur: cevap bitince belirip paneli itmesin.
  const lastTurn = turns[turns.length - 1];
  // Soru gidince başlar; metinsiz biten cevapta da (durduruldu / hata) kutuyla birlikte kalır.
  const asked = lastTurn?.role === 'user' ? lastTurn.explainAsk : busy || !lastTurn?.text?.trim() ? lastTurn?.explain : undefined;
  const stripMeta = asked?.kind === 'trace' ? asked : explainCtx.activeExplain?.meta;
  const stripId = stripMeta?.kind === 'trace' ? stripMeta.id : null;
  const stripCtx = useTraceAiContext(stripId);
  const ignoredSent = useRef(new Set<string>()); // v0.10.2364 (I4) — suggestion_ignored alışveriş başına bir kez
  const live = useRef({ ask, codeLocked, busy, sendMessage, stop, pinBottom, prefill: composer.prefill, turns, explainCtx, conv, teamScope, convState, dropWindow });
  live.current = { ask, codeLocked, busy, sendMessage, stop, pinBottom, prefill: composer.prefill, turns, explainCtx, conv, teamScope, convState, dropWindow };
  /** Gönderimin `context`i — v1 useChatThread.send ile aynı katmanlar. */
  const contextFor = (q: string, so: ChatSendOpts | undefined, base: readonly ChatTurn[]) => {
    const c = live.current;
    const { explain, subject, ...scope } = c.explainCtx.resolve(base);
    // v0.10.1725 — bu tarayıcıda seçilen takım (karşılama / "Takımını seç" deposu) sunucu kapsamını çözer.
    const picked = c.teamScope.picked;
    return withWindowDrop(withStateEcho(withTeamPick(cosreRequestContext({ ...c.ask.reqCtx, ...scope }, { profile: c.ask.profile, deep: c.ask.deep, code: c.ask.code }, q, so, c.codeLocked,
      { conversation: c.conv.idRef.current, wikiRefs: prevWikiRefs(base), explain, subject }), picked ? { userTeam: picked } : undefined), c.convState), c.dropWindow);
  };
  // v0.10.1716 (brifing dilim 7) — "Sor" satırının ref'i; YALNIZ sonraki
  // gönderim taşır (context.briefingId + briefingLine), sonra düşer.
  const briefingAsk = useRef<BriefingLineRef | null>(null);
  // v0.10.1737 — `decorate`: kart gönderimi bağlamı (ör. "Endpoint seç" İncele) son katman olarak ekler.
  // v0.10.2104 (D5) — `meta`: kullanıcı turunun ek künyesi (soru kartı tıkının clarifyOption'ı).
  // v0.10.2364 (I3) — `meta.suggestion`: öneri çipi tıkı gövdeye (context'in yanına) gider.
  const send = (text: string, so?: ChatSendOpts, decorate?: (c: Record<string, unknown> | undefined) => Record<string, unknown> | undefined, meta?: { clarifyOption?: string; suggestion?: CosreSuggestionPick; stepRedirect?: CosreStepRedirect }) => {
    const c = live.current;
    const q = text.trim();
    if (!q) return;
    const bref = briefingAsk.current;
    briefingAsk.current = null;
    const base = contextFor(q, so, c.turns);
    const ctx0 = bref ? { ...base, briefingId: bref.briefingId, briefingLine: bref.line } : base;
    const context = decorate ? decorate(ctx0) : ctx0;
    // Kullanıcı turu niyeti `fresh`SİZ saklar (v1 v0.10.1406) + sabit pencere.
    const metadata = {
      ...(so?.explainAsk ? { explainAsk: withoutFresh(so.explainAsk) } : {}),
      ...(so?.window ? { window: so.window } : {}),
      ...(meta?.clarifyOption ? { clarifyOption: meta.clarifyOption } : {}),
    };
    const body = { ...(context ? { context } : {}), ...(meta?.suggestion ? { suggestion: meta.suggestion } : {}), ...(meta?.stepRedirect ? { stepRedirect: meta.stepRedirect } : {}) };
    const go = () => c.sendMessage({ text: q, ...(Object.keys(metadata).length ? { metadata } : {}) }, Object.keys(body).length ? { body } : undefined);
    if (c.busy) void c.stop().then(go);
    else void go();
  };
  // "↺ Yeniden dene": SDK regenerate aynı geçmişi yeniden yollar; gövde v1 retry
  // gibi aynı niyet (fresh'siz) + aynı pencere + attempt:'retry'.
  const retry = () => {
    const c = live.current;
    const idx = c.turns.map(t => t.role).lastIndexOf('user');
    if (idx < 0) return;
    const ut = c.turns[idx];
    const so: ChatSendOpts = { attempt: 'retry', ...(ut.explainAsk ? { explainAsk: ut.explainAsk } : {}), ...(ut.window ? { window: ut.window } : {}) };
    const context = contextFor(ut.text ?? '', so, c.turns.slice(0, idx));
    pinBottom();
    void regenerate(context ? { body: { context } } : undefined);
  };
  // v0.10.2472 — mesaj kimliğinin v1 tur dizisindeki yeri (toChatTurns yalnız
  // user / assistant mesajlarını katlar) ve bir asistan cevabının kullanıcı turu.
  const turnIndexOf = (id: string) => {
    let n = 0;
    for (const m of messages) {
      if (m.id === id) return n;
      if (m.role === 'user' || m.role === 'assistant') n++;
    }
    return -1;
  };
  // v0.10.2472 — "Yeniden üret": bu cevabın kullanıcı turu aynı bağlamla yeniden
  // gider, cevabın yerine yenisi gelir (SDK regenerate messageId; sonrası düşer).
  // attempt:'regenerate' — öğrenme bu turu yeni soru saymaz (router boşluğu tek satır).
  const regenerateAt = (messageId: string) => {
    const c = live.current;
    if (c.busy) return;
    const ai = messages.findIndex(m => m.id === messageId);
    const user = messages.slice(0, Math.max(ai, 0)).findLast(m => m.role === 'user');
    if (ai < 0 || !user) return;
    const idx = turnIndexOf(user.id);
    const ut = c.turns[idx];
    if (!ut) return;
    const so: ChatSendOpts = { attempt: 'regenerate', ...(ut.explainAsk ? { explainAsk: { ...ut.explainAsk, fresh: true } } : {}), ...(ut.window ? { window: ut.window } : {}) };
    const context = contextFor(ut.text ?? '', so, c.turns.slice(0, idx));
    pinBottom();
    void regenerate({ messageId, ...(context ? { body: { context } } : {}) });
  };
  // v0.10.2472 — "Düzenle": son kullanıcı mesajı yerinde değişir, sonraki cevaplar
  // düşer (SDK sendMessage messageId) ve soru yeniden sorulur (attempt:'edit').
  const editLast = (messageId: string, text: string) => {
    const c = live.current;
    const q = text.trim();
    if (c.busy || !q) return;
    const idx = turnIndexOf(messageId);
    const ut = c.turns[idx];
    if (!ut) return;
    const so: ChatSendOpts = { attempt: 'edit', ...(ut.window ? { window: ut.window } : {}) };
    const context = contextFor(q, so, c.turns.slice(0, idx));
    pinBottom();
    void c.sendMessage({ text: q, messageId, ...(ut.window ? { metadata: { window: ut.window } } : {}) }, context ? { body: { context } } : undefined);
  };
  // v0.10.2353 (interaction-audit I5) — onaylı aksiyon kartı: onayın sonucu
  // (data-action-result) aynı asistan mesajına eklenir; paylaşım konuşma kimliğini okur.
  const actionHooks = useMemo(() => ({
    conversationId: () => conv.idRef.current,
    onResult: (id: string, part: { type: string; id?: string; data?: unknown }) => setMessages(ms => ms.map(m => (m.id === id
      ? { ...m, parts: [...m.parts.filter(p => p.type !== 'data-action-result'), part as (typeof m.parts)[number]] } : m))),
  }), [conv.idRef, setMessages]);
  // agent-core S5 — onay kartı: son kullanıcı turunun bağlamıyla aynı sohbet
  // approvals[] ile devam eder (karar ve yürütme sunucuda).
  const approve = (a: CosreApprovalAnswer) => {
    const c = live.current;
    if (c.busy) return;
    const idx = c.turns.map(t => t.role).lastIndexOf('user');
    const ut = idx >= 0 ? c.turns[idx] : undefined;
    const context = ut ? contextFor(ut.text ?? '', ut.window ? { window: ut.window } : undefined, c.turns.slice(0, idx)) : undefined;
    pinBottom();
    void answerApproval(a, context);
  };
  // v0.10.1725 — "Takımını seç" kartı: son kullanıcı turu aynı soruyla yeniden
  // sorulur (SDK regenerate, retry gibi) — seçilen takımla ya da açık kapsamsız bayrağıyla.
  const resendTeamPick = (r: TeamPickResend) => {
    const c = live.current;
    if (c.busy) return;
    const idx = c.turns.map(t => t.role).lastIndexOf('user');
    if (idx < 0) return;
    const ut = c.turns[idx];
    const so: ChatSendOpts = { ...(ut.explainAsk ? { explainAsk: ut.explainAsk } : {}), ...(ut.window ? { window: ut.window } : {}) };
    const context = withTeamPick(contextFor(ut.text ?? '', so, c.turns.slice(0, idx)), r);
    pinBottom();
    void regenerate(context ? { body: { context } } : undefined);
  };
  const teamPick = {
    initial: teamScope.picked,
    onPick: (name: string) => { teamScope.choose(name); openTeamServices(name); resendTeamPick({ userTeam: name }); },
    onPickService: (name: string) => resendTeamPick({ service: name }),
    onUnscoped: () => resendTeamPick({ unscoped: true }),
  };
  // v0.10.1737 — "Endpoint seç" kartı: İncele → seçilen route aynı sohbette YENİ
  // tur (servis + env + kartın penceresi); Hepsini özetle → son soru kart atlanarak
  // yeniden sorulur (regenerate, teamPick gibi).
  const endpointPick = {
    onInspect: (p: CosreEndpointPick, route: string) => {
      if (live.current.busy) return;
      pinBottom();
      send(endpointInspectText(p, route), undefined, b => withEndpointInspect(b, p));
    },
    onSummarize: () => {
      const c = live.current;
      if (c.busy) return;
      const idx = c.turns.map(t => t.role).lastIndexOf('user');
      if (idx < 0) return;
      const ut = c.turns[idx];
      const so: ChatSendOpts = { ...(ut.explainAsk ? { explainAsk: ut.explainAsk } : {}), ...(ut.window ? { window: ut.window } : {}) };
      const context = withEndpointSummarize(contextFor(ut.text ?? '', so, c.turns.slice(0, idx)));
      pinBottom();
      void regenerate({ body: { context } });
    },
  };
  // v0.10.2102 (D2) — soru kartı: seçeneğin etiketi yeni kullanıcı mesajı +
  // context.clarifyOption (sunucu bekleyen soruya birebir eşler).
  const answerQuestion = (o: { id: string; label: string }) => {
    if (live.current.busy) return;
    pinBottom();
    send(o.label, undefined, b => withClarifyOption(b, o.id), { clarifyOption: o.id });
  };
  const sendRef = useRef(send);
  sendRef.current = send;

  const submit = (text: string) => {
    noteSuggestionsIgnored(messages, ignoredSent.current); // v0.10.2364 (I4) — çipler görünürken kullanıcı yazdı
    const picked = composer.chosen;
    composer.setInput(''); composer.setChosen([]); pinBottom();
    send(text, { chosen: picked, ...codeAskReply(live.current.turns[live.current.turns.length - 1]?.followups, text) });
  };
  // Takip / başlangıç çipi: composer seçimleri taşınmaz, çipin kapsamı gider (v1 askChip).
  const askChip = (text: string, so?: ChatSendOpts) => {
    composer.setInput(''); composer.setChosen([]); pinBottom();
    send(text, so);
  };
  // v0.10.2364 (I3) — öneri çipi: etiket kullanıcı mesajı, niyet sunucuda jetondan.
  const askSuggestion = (chip: CosreSuggestion) => {
    composer.setInput(''); composer.setChosen([]); pinBottom();
    send(chip.label, undefined, undefined, { suggestion: { id: chip.id, token: chip.token } });
  };
  // v0.10.2368 (I2) — adım menüsü: hedef cevaptan sonraki mesajlar düşer (yeni dal;
  // hedefin adımları görünür kalır), yönerge kullanıcı mesajı + stepRedirect gövdesi.
  const redirectStep = (messageId: string, step: StepView, d: CosreStepDirective) => {
    if (!step.token || live.current.busy) return;
    setMessages(ms => { const i = ms.findIndex(x => x.id === messageId); return i < 0 ? ms : ms.slice(0, i + 1); });
    pinBottom();
    send(ET.redirectAsk[d](step.title), undefined, undefined, { stepRedirect: { stepToken: step.token, directive: d } });
  };
  // v0.10.2368 (I2) — "Durdur ve özetle": akış durur, sunucu saklı adım özetlerinden kısa özet yazar.
  const stopSummarize = (token: string) => {
    pinBottom();
    send(ET.redirectAsk.summarize(), undefined, undefined, { stepRedirect: { stepToken: token, directive: 'summarize' } });
  };
  // "Bu trace'i açıkla" (bağlam çipi): v1 ile aynı niyet (context.explainAsk).
  const askExplain = (a: ChatExplainAsk) => {
    const x = explainAskFor(explainAskSubject(a), a.src, undefined, undefined, a.panel);
    if (x) askChip(x.userText, explainTurnSendOpts(x));
  };
  // Temizle: v1 startNew — akış durur, mesajlar + pin + bağlam çıkarmaları düşer,
  // yeni konuşmanın taslağı yüklenir.
  const clear = () => {
    if (busy) void stop();
    setMessages([]);
    conv.clear();
    ask.setPinned(null);
    ask.setCtxExcluded(new Set());
    ask.setCtxOverride({}); // v0.10.2536 — şerit seçimi de konuşmaya bağlı
    composer.expectDraft(null);
  };

  // v0.10.1664 (B6) — `?chat=<id>` URL → state (ref sig-guard: aynı değer bir
  // kez yüklenir; akış sürerken load kendini iptal eder) ve state → URL
  // (syncChatParam; replace:true, yabancı paramlar korunur). v1 ile birebir.
  const { sp: askSp, setSp } = ask;
  const loadRef = useRef(conv.load);
  loadRef.current = conv.load;
  const chatParamRef = useRef('');
  const openConversation = (id: string) => {
    composer.expectDraft(id);
    return loadRef.current(id, () => busyRef.current, setMessages);
  };
  const openRef = useRef(openConversation);
  openRef.current = openConversation;
  useEffect(() => {
    const want = askSp.get('chat') ?? '';
    if (!want || chatParamRef.current === want) return;
    chatParamRef.current = want;
    if (want !== conv.conversationId) {
      // Silinmiş / okunamayan thread: v1 gibi boş sohbet kalır (karşılama çizilir).
      openRef.current(want).catch(() => {});
    }
  }, [askSp, conv.conversationId]);
  useEffect(() => {
    const next = syncChatParam(askSp, conv.conversationId, open);
    if (next) setSp(next, { replace: true });
  }, [askSp, setSp, conv.conversationId, open]);

  // ── Geçmiş (v1 paneli + kancası; liste yalnız açılışta) ──
  const [showHistory, setShowHistory] = useState(false);
  // v0.10.1785 — sayfada liste hep görünür (kenar çubuğu): v1 sayfa kipi gibi
  // konuşma kimliği değişince bir kez yenilenir, yenilerken eski liste kalır.
  const history = useChatHistory(open && (isPage || showHistory), isPage ? (conv.conversationId ?? '') : '', isPage);
  const openThread = async (t: AiConversationSummary) => {
    try {
      await openConversation(t.id);
      setShowHistory(false);
    } catch (e) {
      history.setError(apiErrorText(e));
    }
  };
  const removeThread = async (t: AiConversationSummary) => {
    if (await history.remove(t, deleteConversation) && conv.conversationId === t.id) clear();
  };

  // v0.10.1660 (B5) — sunucunun `open` yönergesi (v1 answer.open, D7b): bitmiş
  // cevapta BİR KEZ, yalnız uygulama-içi güvenli yol, SPA ile (Sheet açık kalır).
  const navigate = useNavigate();
  const opened = useRef(new Set<string>());
  const lastMsg = messages.at(-1);
  useEffect(() => {
    if (status !== 'ready' || lastMsg?.role !== 'assistant') return;
    const to = lastMsg.metadata?.open;
    if (!to || opened.current.has(lastMsg.id)) return;
    opened.current.add(lastMsg.id);
    // v0.10.1672 (B7) — v1 onOpen ile aynı: isSafeAppPath kapısı + aynı sayfada
    // parametre birleştirme (mergeOpenHref), replace (hedef ?ai= ise AYNI Sheet'te tur).
    if (!isSafeAppPath(to)) return;
    // v0.10.1785 — tam sayfada başka sayfaya gezinme yok (v1 isPage kuralı): sohbet sayfası kalır.
    if (isPage && to.split('?')[0] !== window.location.pathname) return;
    const href = mergeOpenHref(to, window.location.pathname, window.location.search);
    if (href) navigate(href, { replace: true });
  }, [status, lastMsg, navigate, isPage]);

  // v0.10.1672 (B7) — `?ai=<özne>` TEK SEFERLİK niyet (v1 v0.10.1400/1405/1407 ile
  // aynı): Sheet açılır, açıklama sohbet turu olarak gider, `?ai=` + `?aicode=`
  // düşer. Ref muhafızı: StrictMode çift effect'i / yeniden render tek tur.
  const [rawSubject, setSubject] = useAiSubject();
  const rawSubjectKey = rawSubject ? formatAiParam(rawSubject) : '';
  const explainAskSentRef = useRef('');
  useEffect(() => {
    if (!rawSubject) { explainAskSentRef.current = ''; return; }
    if (ask.enabled !== true || explainAskSentRef.current === rawSubjectKey) return;
    explainAskSentRef.current = rawSubjectKey;
    const panel = rawSubject.kind === 'metric_panel' ? takeMetricPanelAsk(rawSubjectKey) : undefined;
    const x = explainAskFor(rawSubject, sp.get(AI_SRC_PARAM) || 'ai-param', undefined, sp.get(AI_CODE_PARAM) === '1', panel);
    setOpen(true);
    setSubject(null);
    if (x) { live.current.pinBottom(); sendRef.current(x.userText, explainTurnSendOpts(x)); }
  }, [rawSubject, rawSubjectKey, ask.enabled, sp, setSubject]);

  useEffect(() => {
    const onAsk = (e: Event) => {
      setOpen(true);
      const d = (e as CustomEvent<AIAskDetail>).detail;
      const q = d?.question;
      if (q) { live.current.pinBottom(); sendRef.current(q, d.explainAsk ? { explainAsk: d.explainAsk } : undefined); } // S16
    };
    const onPrefill = (e: Event) => {
      setOpen(true);
      const q = (e as CustomEvent<AIPrefillDetail>).detail?.question;
      if (q) live.current.prefill(q, q.length);
    };
    // wave 3 — ⌘I / Ctrl+I ve palet: aç ya da aç-kapa; konuşma state'i korunur (bileşen mount kalır).
    const onPanel = (e: Event) => {
      const d = (e as CustomEvent<CosrePanelDetail>).detail;
      setOpen(o => nextPanelOpen(o, d));
    };
    window.addEventListener('coremetry:ai-ask', onAsk);
    window.addEventListener(AI_PREFILL_EVENT, onPrefill);
    window.addEventListener(COSRE_PANEL_EVENT, onPanel);
    return () => {
      window.removeEventListener('coremetry:ai-ask', onAsk);
      window.removeEventListener(AI_PREFILL_EVENT, onPrefill);
      window.removeEventListener(COSRE_PANEL_EVENT, onPanel);
    };
  }, []);

  // v0.10.1675 — "Tam sayfada aç ↗" v1 openFullPage (v0.10.1138/1139) ikizi:
  // href her zaman gerçek (Ctrl/Cmd/orta tık yeni sekme); düz tıkta konuşma
  // chat.messages'tan B6 yoluyla ÖNCE kaydedilir, kimlik o yanıttan, sonra Sheet
  // kapanır ve aynı sekmede gezinilir. Kayıt hatası → gezinme yok + toast.
  const [opening, setOpening] = useState(false);
  const openFullPage = (e: React.MouseEvent<HTMLAnchorElement>) => {
    if (!isPlainLeftClick(e)) return;
    e.preventDefault();
    if (busy || opening) return;
    const go = (id: string | null) => {
      setOpening(false);
      setOpen(false);
      navigate(cosreFullPageHref(messages.length > 0 ? id : null));
    };
    const msgs = toPersistMessages(messages);
    if (!hasCompletedExchange(msgs)) { go(conv.idRef.current); return; }
    setOpening(true);
    void conv.save(msgs).then(go, (err: unknown) => {
      setOpening(false);
      toast.error(`Konuşma kaydedilemedi — tam sayfaya geçilmedi. ${apiErrorText(err)}`.trim());
    });
  };

  // Rozet: kapalıyken (FAB görünürken) poll; RQ gizli sekmede durur.
  const p1Open = useOpenP1Count({ enabled: !open }).data ?? 0;
  // Genişlik her açılışta okunur (v1'de sürüklenip saklanmış olabilir).
  // v0.10.1664 (B6) — tutamakla seçilen genişlik (anahtara da yazılır) saklanandan önce gelir.
  const [dragW, setDragW] = useState<number | null>(null);
  const storedW = useMemo(
    () => (open ? cosreSheetWidth(getRaw(COSRE_DRAWER_WIDTH_KEY), AI_DRAWER_WIDTH, window.innerWidth) : AI_DRAWER_WIDTH),
    [open],
  );
  const width = dragW ?? storedW;
  // v0.10.2459 — varsayılan overlay; docked yalnız izleyici "Sabitle" dediyse (≥1280 px).
  const [docked, setDocked] = useCosreDockPref();
  useCosreDock(open && !isPage && docked, width);
  const starters = useMemo(() => buildPageStarters(ask.page, tCosre), [ask.page]);

  // v0.10.1785 — gövde TEK yerde; Sheet ve /cosre sayfası aynı düğümleri sarar.
  // v0.10.2550 — bağlam şeridi: konuşma penceresi + kapsam + etiketli ekran aralığı (chatContextScope.withConversationItems).
  const stripItems = withConversationItems(explainCtx.ctxItems, ask.reqCtx,
    messages.length > 0 ? { windowLabel: convWinShown?.label ?? '', scopeLine } : null, Date.now());
  const removeStripItem = (k: ContextKey) => {
    if (k === 'conv') { setConvWinOff(convWin?.key ?? null); return; }
    explainCtx.removeCtx(k);
  };
  const bodyNode = (<>
      {/* v0.10.1672 (B7) — etkin açıklama turu bir trace ve sayfa canlı bağlamını
          yayınlıyorsa şerit (v1 ile aynı yer: başlığın altı). */}
      {stripId && stripCtx && <TraceContextLine traceId={stripId} ctx={stripCtx} />}
      {showHistory && (
        <ChatHistoryPanel history={history} activeId={conv.conversationId}
          onNew={() => { clear(); setShowHistory(false); }}
          onOpen={t => void openThread(t)} onDelete={t => void removeThread(t)} />
      )}
      <div className="cm-thread-wrap">
        <div ref={attachScroll} className="cm-thread flex-1 overflow-y-auto" role="log" aria-live="polite" aria-busy={busy} aria-label={T.threadLabel}>
          <div className="cm-thread__col">
            {messages.length === 0 ? (
              <CosreWelcomeV2 firstName={ask.user?.firstName} scope={teamScope} wiki={ask.wikiOn} ctxStarter={ask.ctxStarter} pageStarters={starters}
                briefing={briefing} onPrefill={composer.prefill} onAskBriefingLine={r => { briefingAsk.current = r ?? null; }} onAsk={askChip} onAskExplain={askExplain} />
            ) : (
              <MessageList messages={messages} visibleParts={visibleParts} status={status} error={error}
                onAsk={askChip} onRetry={retry} onApproval={approve} teamPick={teamPick} endpointPick={endpointPick}
                compactSteps={isPage || undefined} onQuestion={answerQuestion} statusLine={statusLine} action={actionHooks}
                onSuggest={askSuggestion} onStepRedirect={redirectStep} onStopSummarize={stopSummarize}
                onRegenerate={regenerateAt} onEdit={editLast} />
            )}
          </div>
        </div>
        {!atBottom && messages.length > 0 && (
          // v0.10.1729 (mockup A) — ortada küçük gölgeli hap (cosre-jump-pill, cosreChat.css).
          // Yerleşim ve köşe yardımcı sınıfla: Button tabanı (utilities) .cm-jump kuralını (legacy) yener.
          <Button variant="outline" size="xs" className="cm-jump cosre-jump-pill absolute rounded-full px-3 border-border bg-card" onClick={toBottom}
            title={T.jumpBottomTitle} aria-label={T.jumpBottomLabel}><ArrowDown aria-hidden="true" />{T.jumpBottom}</Button>
        )}
      </div>
      <ChatNotices online={online} saveFailed={conv.saveFailed} saving={conv.saving} onRetrySave={conv.retrySave} />
      <CosreComposerForm input={composer} ask={ask} busy={busy} stop={() => void stop()} codeLocked={codeLocked}
        ctxItems={stripItems} scopePending={asked?.kind === 'trace' ? explainContextLabel(asked) : undefined} onRemoveCtx={removeStripItem} submit={submit} segmented
        scopeRow={messages.length === 0 ? <CosreTeamScopeChip scope={teamScope} /> : undefined} />
  </>);

  if (isPage) {
    return (
      <CosrePageLayout
        headerBadge={scope ? <ScopeBadge scope={scope} /> : undefined}
        history={history} activeId={conv.conversationId}
        onNew={clear} onOpen={t => void openThread(t)} onDelete={t => void removeThread(t)}>
        {bodyNode}
      </CosrePageLayout>
    );
  }

  return (
    <>
      {!open && <CopilotFab p1Open={p1Open} onClick={() => setOpen(true)} />}
      <CosreSheet
        open={open}
        onOpenChange={setOpen}
        width={width}
        headerBadge={scope ? <ScopeBadge scope={scope} /> : undefined}
        headerActions={<>
          <Button variant="ghost" size="sm" className="cm-head-btn" onClick={() => setShowHistory(h => !h)}
            aria-expanded={showHistory} title={T.historyTitle}><Clock aria-hidden="true" />{T.history}</Button>
          {messages.length > 0 && (
            <Button variant="ghost" size="sm" className="cm-head-btn" onClick={clear} title={T.clearTitle}><Trash2 aria-hidden="true" />{T.clear}</Button>
          )}
          <span className="h-4 w-px shrink-0 bg-border" aria-hidden="true" />
          <Button variant="ghost" size="icon-sm" className="cm-head-btn" data-testid="cosre-dock-toggle"
            onClick={() => setDocked(!docked)} aria-pressed={docked} aria-label={T.dock} title={T.dockTitle}><PanelRight aria-hidden="true" /></Button>
          <Button asChild variant="ghost" size="icon-sm" className="cm-head-btn cm-fullpage" aria-label={T.fullPage}>
            <Link to={cosreFullPageHref(messages.length > 0 ? conv.conversationId : null)}
              data-fullpage="" aria-disabled={busy || opening || undefined}
              title={busy ? T.fullPageBusyTitle : T.fullPageTitle} onClick={openFullPage}><SquareArrowOutUpRight aria-hidden="true" /></Link>
          </Button>
        </>}>
        <SheetResizeHandle width={width} onWidth={setDragW}
          onReset={() => setDragW(cosreSheetWidth(null, AI_DRAWER_WIDTH, window.innerWidth))} />
        <div className="cosre-root cosre-root--drawer" data-cosre-body="">
          {bodyNode}
        </div>
      </CosreSheet>
    </>
  );
}
