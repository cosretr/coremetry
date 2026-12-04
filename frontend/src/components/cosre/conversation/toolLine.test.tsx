// @vitest-environment jsdom
//
// toolLine.test — v0.10.2529 (operatör ekranı: dört kez "Araçları
// çalıştırıyorum… / 1 araç çalıştı ›", çift sayılı özet satırı, İngilizce
// "Copy / Regenerate / AI-generated"). Bir cevabın BÜTÜN araç turları tek
// satır; özet satırı tekrarsız; eylem satırı sohbetin dilinde.
import { describe, it, expect, vi, afterEach, beforeAll, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { CosreUIMessage } from '@/lib/cosre/resetReducer';
import { fromPersistMessages, toPersistMessages } from '@/lib/cosre/cosrePersist';
import { MessageList, type CosreChatStatus } from './MessageList';
import { ChatBubble, ChatBubbleSlotsContext } from '@/components/ai/ChatBubble';
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark';
import { chatLinkLabel } from '@/components/ai/chatLinkLabel';
import { NARRATION_FALLBACK } from '../evidence/flowView';
import { setUserLang, t } from '@/lib/i18n';

beforeEach(() => {
  const mem = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => { mem.set(k, String(v)); }, removeItem: (k: string) => { mem.delete(k); } });
  // Arayüz dili EN: CoSRE sohbeti yine de Türkçe çizilmeli (operatör ekranı).
  setUserLang('en');
});
afterEach(() => { setUserLang(null); vi.unstubAllGlobals(); });

let host: HTMLDivElement | null = null;
let root: Root | null = null;
beforeAll(() => { (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true; });
afterEach(async () => {
  await act(async () => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
});

async function draw(node: React.ReactNode) {
  if (!host) {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
  }
  await act(async () => { root!.render(<MemoryRouter>{node}</MemoryRouter>); });
  return host!;
}
const list = (messages: readonly CosreUIMessage[], status: CosreChatStatus = 'ready', onRegenerate?: (id: string) => void) =>
  draw(<MessageList messages={messages} visibleParts={m => m.parts} status={status} onRegenerate={onRegenerate} />);

type ToolState = 'done' | 'running' | 'error';
interface Round { text?: string; tools: Array<[id: string, name: string, state?: ToolState]> }

/** Uydurma adlı bir cevap: tur başına anlatım + araç parçaları (+ sonuç, durma, metin). */
function answer(rounds: Round[], opts: { stop?: boolean | Record<string, unknown>; text?: string } = {}): CosreUIMessage {
  const parts: unknown[] = [{ type: 'step-start' }];
  rounds.forEach((r, k) => {
    parts.push({ type: 'data-narration', id: `n${k + 1}`, data: { text: r.text ?? NARRATION_FALLBACK } });
    for (const [id, name, state = 'done'] of r.tools) {
      const input = { args: { service: 'ledger-svc' }, argsText: '{"service":"ledger-svc"}' };
      if (state === 'running') { parts.push({ type: 'dynamic-tool', toolCallId: id, toolName: name, state: 'input-available', input }); continue; }
      const ok = state !== 'error';
      parts.push({ type: 'dynamic-tool', toolCallId: id, toolName: name, state: 'output-available', input,
        output: { ok, durationMs: 50, preview: ok ? '{"n":1}' : '{"error":"timeout"}', bytes: 7, truncated: false } });
      parts.push({ type: 'data-tool-result', id, data: { kind: ok ? 'text' : 'error', ok, tool: name, duration_ms: 50, text: ok ? '{"n":1}' : '{"error":"timeout"}' } });
    }
  });
  if (opts.text) parts.push({ type: 'text', text: opts.text, state: 'done' });
  if (opts.stop) parts.push({ type: 'data-stop', id: 'stop', data: { calls: 3, free: 1, elapsed_ms: 4700, reason: 'stop', rounds: 5, ...(typeof opts.stop === 'object' ? opts.stop : {}) } });
  return { id: 'a1', role: 'assistant', parts } as unknown as CosreUIMessage;
}
const user: CosreUIMessage = { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'ledger-svc neden yavaş?' }] } as unknown as CosreUIMessage;

const FOUR_GENERIC: Round[] = [
  { tools: [['s1', 'get_service_health']] },
  { tools: [['s2', 'list_problems']] },
  { tools: [['s3', 'search_logs']] },
  { tools: [['s4', 'find_traces']] },
];

const toggles = (el: Element) => [...el.querySelectorAll<HTMLButtonElement>('[data-cosre-flow-toggle]')];
const lineText = (el: Element) => toggles(el)[0]?.textContent?.trim();

describe('araç satırı — bir cevap, tek satır', () => {
  it('bitmiş: dört genel tur → tek "4 araç çalıştı", şimdiki zaman yok; açılınca dört çağrı', async () => {
    const el = await list([user, answer(FOUR_GENERIC, { stop: true, text: 'Kuyruk birikiyor.' })]);
    expect(toggles(el)).toHaveLength(1);
    expect(lineText(el)).toBe('4 araç çalıştı');
    expect(el.textContent).not.toContain(NARRATION_FALLBACK);
    expect(el.querySelector('[data-cosre-step-purpose]')).toBeNull(); // katlı
    await act(async () => { toggles(el)[0].click(); });
    expect(el.querySelectorAll('[data-cosre-step-purpose]')).toHaveLength(4);
    // Genel cümle açılır listede de yazılmaz (bilgi taşımaz).
    expect(el.querySelectorAll('[data-cosre-narration]')).toHaveLength(0);
  });

  it('akarken: tek "Araçları çalıştırıyorum… (N)" satırı, tur başına satır yok', async () => {
    const rounds: Round[] = [...FOUR_GENERIC.slice(0, 3), { tools: [['s4', 'find_traces', 'running']] }];
    const el = await list([user, answer(rounds)], 'streaming');
    expect(toggles(el)).toHaveLength(1);
    expect(el.querySelectorAll('[data-cosre-flow-running]')).toHaveLength(1);
    expect(lineText(el)).toBe(`${NARRATION_FALLBACK} (4)`);
    expect(el.querySelector('[data-cosre-flow-summary]')).toBeNull();
  });

  it('akarken son turun özgül anlatımı genel cümlenin yerine geçer; bitince satırda kalmaz, açılırda kalır', async () => {
    const rounds: Round[] = [
      { tools: [['s1', 'get_service_health']] },
      { text: 'Kuyruk derinliğine bakıyorum…', tools: [['s2', 'query_metrics', 'running']] },
    ];
    const live = await list([user, answer(rounds)], 'streaming');
    expect(lineText(live)).toBe('Kuyruk derinliğine bakıyorum… (2)');
    const doneRounds: Round[] = [rounds[0], { ...rounds[1], tools: [['s2', 'query_metrics']] }];
    const el = await list([user, answer(doneRounds, { stop: true, text: 'Tamam.' })]);
    expect(toggles(el)).toHaveLength(1);
    expect(lineText(el)).toBe('2 araç çalıştı');
    await act(async () => { toggles(el)[0].click(); });
    expect([...el.querySelectorAll('[data-cosre-narration]')].map(n => n.textContent)).toEqual(['Kuyruk derinliğine bakıyorum…']);
  });

  it('hatalı çağrı açmadan görünür: "· 1 hata"', async () => {
    const rounds: Round[] = [...FOUR_GENERIC.slice(0, 3), { tools: [['s4', 'find_traces', 'error']] }];
    const el = await list([user, answer(rounds, { stop: true, text: 'Kısmi cevap.' })]);
    expect(toggles(el)).toHaveLength(1);
    expect(lineText(el)).toBe('4 araç çalıştı· 1 hata');
    expect(el.querySelector('[data-cosre-flow-errors]')?.className).toContain('text-status-critical');
  });

  it('kayıtlı eski konuşma (tur başına anlatım) da tek satır çizilir', async () => {
    const saved = toPersistMessages([user, answer(FOUR_GENERIC, { stop: true, text: 'Kuyruk birikiyor.' })]);
    expect(saved.find(m => m.role === 'assistant')?.flow).toHaveLength(4); // arşiv biçimi değişmedi
    const el = await list(fromPersistMessages(JSON.parse(JSON.stringify(saved)), 'c1'));
    expect(toggles(el)).toHaveLength(1);
    expect(lineText(el)).toBe('4 araç çalıştı');
  });
});

describe('özet satırı — sade (v0.10.2553), ayrıntı ipucunda ve listede', () => {
  it('görünen "N araç · süre"; olağan bitişte durma eki yok; ipucu ve liste altı eski satırın tamamı', async () => {
    const el = await list([user, answer(FOUR_GENERIC.slice(0, 3), { stop: true, text: 'x' })]);
    const sum = el.querySelector('[data-cosre-flow-summary]')!;
    expect(sum.textContent).toBe('Adımlar · 3 araç · 4,7 sn');
    const detail = 'Adımlar · 3 araç · bütçeden 3 çağrı (+1 bütçe dışı) · 5 tur · 4,7 sn · Durdu: cevap tamamlandı'.replace('Adımlar · ', '');
    expect(sum.getAttribute('title')).toBe(detail);
    await act(async () => { el.querySelector<HTMLButtonElement>('[data-cosre-flow-toggle]')!.click(); });
    expect(el.querySelector('[data-cosre-flow-detail]')!.textContent).toBe(detail);
  });

  it('ilk sayı araç satırının toplamıyla aynı; bütçe hakkı adıyla ayrı (7 araç, 1 hak)', async () => {
    const rounds: Round[] = [
      { tools: [['s1', 'get_service_health']] },
      { tools: [['s2', 'list_problems'], ['s3', 'search_logs'], ['s4', 'find_traces'], ['s5', 'query_metrics'], ['s6', 'get_topology'], ['s7', 'list_deploys']] },
    ];
    const el = await list([user, answer(rounds, { stop: { calls: 1, free: 1, rounds: 3, elapsed_ms: 11300 }, text: 'x' })]);
    expect(lineText(el)).toBe('7 araç çalıştı');
    expect(el.querySelector('[data-cosre-flow-summary]')!.textContent).toBe('Adımlar · 7 araç · 11,3 sn');
    expect(el.querySelector('[data-cosre-flow-summary]')!.getAttribute('title'))
      .toBe('7 araç · bütçeden 1 çağrı (+1 bütçe dışı) · 3 tur · 11,3 sn · Durdu: cevap tamamlandı');
  });

  it('tavanda "sınıra yaklaşıldı", süre / iptal / hatada "Durdu: …"', async () => {
    const cap = await list([user, answer(FOUR_GENERIC.slice(0, 2), { stop: { reason: 'call_cap', calls: 8, free: 2, rounds: 5, elapsed_ms: 9000 }, text: 'x' })]);
    expect(cap.querySelector('[data-cosre-flow-summary]')!.textContent).toBe('Adımlar · 2 araç · 9 sn· sınıra yaklaşıldı (araç bütçesi doldu)');
    const dl = await list([user, answer(FOUR_GENERIC.slice(0, 2), { stop: { reason: 'deadline', calls: 2, rounds: 2, elapsed_ms: 60000 }, text: 'x' })]);
    expect(dl.querySelector('[data-cosre-stop-notice]')!.textContent).toBe('· Durdu: süre doldu');
  });
});

describe('eylem satırı — sohbetin dili (arayüz EN iken TR)', () => {
  it('Kopyala, Yeniden üret, Not, Düzelt ve AI etiketi Türkçe; İngilizce sızıntı yok', async () => {
    const el = await list([user, answer(FOUR_GENERIC.slice(0, 1), { stop: true, text: 'Cevap.' })], 'ready', () => {});
    const bar = el.querySelector('[role="toolbar"]')!;
    expect(bar.getAttribute('aria-label')).toBe(t('chatB.actions.aria', 'tr'));
    const texts = [...bar.querySelectorAll('button')].map(b => b.textContent?.trim());
    expect(texts).toEqual([t('chatB.copy', 'tr'), 'Yeniden üret', '✎ Not', '✎ Düzelt']);
    const labels = [...bar.querySelectorAll('button')].map(b => `${b.getAttribute('aria-label') ?? ''} ${b.getAttribute('title') ?? ''}`).join(' ');
    expect(labels).not.toMatch(/Copy|Regenerate|answer|note/);
    const mark = el.querySelector('[data-ai-generated]')!;
    expect(mark.textContent).toContain('AI üretimi');
    expect(mark.getAttribute('title')).toBe(t('ai.generated.title', 'tr'));
  });

  it('kullanıcı mesajının "Düzenle"si, "Aç →" ve "<servis> · Genel" çipi Türkçe', async () => {
    const withLink = answer(FOUR_GENERIC.slice(0, 1), { stop: true, text: 'Cevap.' });
    (withLink.parts as unknown[]).push({ type: 'data-links', id: 'links', data: { links: [{ label: 'ledger-svc · Overview', href: '/service?name=ledger-svc' }] } });
    const el = await draw(<MessageList messages={[user, withLink]} visibleParts={m => m.parts} status="ready" onEdit={() => {}} />);
    expect(el.querySelector('[data-cosre-edit]')?.textContent).toBe('Düzenle');
    const links = el.querySelector('.ai-links')!;
    expect(links.querySelector('.ai-links__cap')?.textContent).toBe('Aç →');
    expect(links.querySelector('.ai-link')?.textContent).toContain('ledger-svc · Genel');
    expect(links.textContent).not.toMatch(/Open|Overview/);
  });

  it('chatLinkLabel: sekme son eki dilin sekme adı; başka etiket aynen', () => {
    expect(chatLinkLabel('ledger-svc · Overview', 'tr')).toBe('ledger-svc · Genel');
    expect(chatLinkLabel('ledger-svc · Topology', 'tr')).toBe('ledger-svc · Topoloji');
    expect(chatLinkLabel('ledger-svc · Overview', 'en')).toBe('ledger-svc · Overview');
    expect(chatLinkLabel("Hatalı trace'ler", 'tr')).toBe("Hatalı trace'ler");
    expect(chatLinkLabel('Overview notes', 'tr')).toBe('Overview notes');
  });

  it('EN katalog: aynı anahtarlar İngilizce', async () => {
    const el = await draw(
      <ChatBubbleSlotsContext.Provider value={{ lang: 'en' }}>
        <ChatBubble turn={{ role: 'assistant', text: 'Answer.' }} />
      </ChatBubbleSlotsContext.Provider>,
    );
    const bar = el.querySelector('[role="toolbar"]')!;
    expect(bar.querySelector('button')?.textContent).toBe('⧉ Copy');
    expect(el.querySelector('[data-ai-generated]')?.textContent).toContain('AI-generated');
    const mark = await draw(<AiGeneratedMark lang="tr" />);
    expect(mark.querySelector('[data-ai-generated]')?.textContent).toContain('AI üretimi');
    for (const k of ['cosre.msg.regenerate', 'cosre.msg.note', 'cosre.msg.note.title', 'cosre.msg.note.aria', 'cosre.msg.correct', 'cosre.msg.correct.title', 'cosre.msg.correct.aria', 'cosre.flow.runningAll', 'cosre.flow.errors']) {
      expect(t(k, 'en'), k).not.toBe(k);
      expect(t(k, 'tr'), k).not.toBe(k);
      expect(t(k, 'en'), k).not.toBe(t(k, 'tr'));
    }
    expect(t('cosre.flow.runningAll', 'tr')).toBe(NARRATION_FALLBACK);
  });
});
