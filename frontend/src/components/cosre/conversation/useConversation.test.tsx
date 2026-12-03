// @vitest-environment jsdom
//
// useConversation.test — v0.10.2536 (chat-improvement dilim 7): kayıt hatası
// artık yutulmaz — saveFailed kalkar, retrySave yeniden yazar, başarılı yazım
// ve yeni konuşma uyarıyı indirir.
import { describe, it, expect, vi, afterEach, beforeAll } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { api } from '@/lib/api';
import type { ChatMessage } from '@/lib/types';
import { useConversation, type CosreConversation } from './useConversation';

let root: Root | null = null;
let host: HTMLDivElement | null = null;
beforeAll(() => { (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true; });
afterEach(async () => {
  await act(async () => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  vi.restoreAllMocks();
});

async function mount(): Promise<{ current: CosreConversation }> {
  const ref = { current: null as unknown as CosreConversation };
  function Probe() { ref.current = useConversation(); return null; }
  host = document.createElement('div');
  root = createRoot(host);
  await act(async () => { root!.render(<Probe />); });
  return ref;
}

const MSGS: ChatMessage[] = [{ role: 'user', text: 'q' }, { role: 'assistant', text: 'a' }];
const flush = () => act(async () => { await new Promise(r => setTimeout(r, 0)); });

describe('useConversation kayıt hatası', () => {
  it('persist hatası saveFailed; retrySave başarıyla uyarıyı indirir', async () => {
    const save = vi.spyOn(api, 'saveAiConversation')
      .mockRejectedValueOnce(new Error('503'))
      .mockResolvedValueOnce({ id: 'c1' } as Awaited<ReturnType<typeof api.saveAiConversation>>);
    const c = await mount();
    await act(async () => { c.current.persist(MSGS); });
    await flush();
    expect(c.current.saveFailed).toBe(true);
    expect(c.current.conversationId).toBeNull();
    await act(async () => { c.current.retrySave(); });
    await flush();
    expect(save).toHaveBeenCalledTimes(2);
    expect(save.mock.calls[1][0].messages).toEqual(MSGS);
    expect(c.current.saveFailed).toBe(false);
    expect(c.current.conversationId).toBe('c1');
  });

  it('yeni konuşma (clear) uyarıyı indirir', async () => {
    vi.spyOn(api, 'saveAiConversation').mockRejectedValue(new Error('503'));
    const c = await mount();
    await act(async () => { c.current.persist(MSGS); });
    await flush();
    expect(c.current.saveFailed).toBe(true);
    await act(async () => { c.current.clear(); });
    expect(c.current.saveFailed).toBe(false);
  });
});
