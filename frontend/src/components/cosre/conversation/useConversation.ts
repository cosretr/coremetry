// useConversation — v0.10.1664 (CoSRE v2 Faz 2b B6, plan §1.4). v2 sohbetinin
// kalıcı kimliği: v1 useChatThread'in saveNow / load / clear üçlüsünün ikizi,
// AYNI uç ve AYNI blob (saved_views page='ai-chat') → bayrak çevrilince thread
// iki UI'da da açılır.
//   • persist(msgs): useCosreChat onFinish'ten (reset temizliği SONRASI
//     chat.messages; durdurulan tur partial, hatalı tur hiç çağırmaz) TEK yazım.
//     Kimliği SUNUCU basar; yanıttan devralınır, sonraki yazımlar taşır.
//     Ateşle-ve-unut; v0.10.2536 (chat dilim 7): hata artık yutulmaz —
//     `saveFailed` kalkar (engellemeyen uyarı), `retrySave` son mesajları
//     yeniden yazar; başarılı her yazım (sonraki tur dahil) uyarıyı indirir.
//   • load(id): arşiv → fromPersistMessages → setMessages; akış sürerken
//     yüklemez (yarım cevabın üstüne başka konuşma basılmaz).
//   • clear(): yeni konuşma — kimlik düşer.
//   • save(msgs): v0.10.1675 — "Tam sayfada aç" (v1 flushSave, v0.10.1138/1139
//     ikizi): AYNI yazım yolu ama STRICT (hata reddedilir → çağıran gezinmez)
//     ve kimliği döner. Uçuştaki persist önce beklenir: ikisi de id'siz
//     gidip iki ayrı thread açmasın (aynı kimliğe tekrar yazım = idempotent).
// Kuşak (gen): load/clear her geçişte artar; uçuştaki kaydın yanıtı yeni
// konuşmanın kimliğini ezmez (v1 v0.10.944 kuralı).
import { useCallback, useRef, useState } from 'react';
import { api } from '@/lib/api';
import type { ChatMessage } from '@/lib/types';
import { fromPersistMessages } from '@/lib/cosre/cosrePersist';
import type { CosreUIMessage } from '@/lib/cosre/resetReducer';

export interface CosreConversation {
  conversationId: string | null;
  /** Gönderim anında okunur (bayat closure yok). */
  idRef: { readonly current: string | null };
  persist(msgs: ChatMessage[]): void;
  /** Strict kayıt; konuşma kimliğini döner, hata reddedilir (v0.10.1675). */
  save(msgs: ChatMessage[]): Promise<string | null>;
  load(id: string, busy: () => boolean, setMessages: (m: CosreUIMessage[]) => void): Promise<boolean>;
  clear(): void;
  /** v0.10.2536 — son persist yazımı başarısız (engellemeyen uyarı). */
  saveFailed: boolean;
  /** v0.10.2536 — başarısız son persist'i yeniden yazar (uçuşta değilse). */
  retrySave(): void;
  /** v0.10.2536 — retrySave sürüyor. */
  saving: boolean;
}

export function useConversation(): CosreConversation {
  const [conversationId, setConversationId] = useState<string | null>(null);
  const idRef = useRef<string | null>(null);
  const gen = useRef(0);

  const inflight = useRef<Promise<unknown>>(Promise.resolve());
  const [saveFailed, setSaveFailed] = useState(false);
  const [saving, setSaving] = useState(false);
  const failedMsgs = useRef<ChatMessage[] | null>(null);

  const write = useCallback((msgs: ChatMessage[]): Promise<string | null> => {
    const g = gen.current;
    const p = inflight.current.catch(() => {}).then(() => {
      if (g !== gen.current) return idRef.current;
      return api.saveAiConversation({ id: idRef.current ?? undefined, messages: msgs }).then(c => {
        if (g !== gen.current) return c.id;
        idRef.current = c.id;
        setConversationId(c.id);
        return c.id;
      });
    });
    inflight.current = p;
    return p;
  }, []);

  const persist = useCallback((msgs: ChatMessage[]) => {
    const g = gen.current;
    write(msgs).then(() => {
      if (g !== gen.current) return;
      failedMsgs.current = null;
      setSaveFailed(false);
    }, () => {
      if (g !== gen.current) return;
      failedMsgs.current = msgs;
      setSaveFailed(true);
    });
  }, [write]);

  const retrySave = useCallback(() => {
    const msgs = failedMsgs.current;
    if (!msgs || saving) return;
    const g = gen.current;
    setSaving(true);
    write(msgs).then(() => {
      if (g !== gen.current) return;
      failedMsgs.current = null;
      setSaveFailed(false);
    }, () => { /* uyarı kalır */ }).finally(() => setSaving(false));
  }, [write, saving]);

  const load = useCallback(async (id: string, busy: () => boolean, setMessages: (m: CosreUIMessage[]) => void) => {
    if (busy()) return false;
    const c = await api.aiConversation(id);
    if (busy()) return false;
    gen.current++;
    failedMsgs.current = null;
    setSaveFailed(false);
    setMessages(fromPersistMessages(c.messages, c.id));
    idRef.current = c.id;
    setConversationId(c.id);
    return true;
  }, []);

  const clear = useCallback(() => {
    gen.current++;
    failedMsgs.current = null;
    setSaveFailed(false);
    idRef.current = null;
    setConversationId(null);
  }, []);

  return { conversationId, idRef, persist, save: write, load, clear, saveFailed, retrySave, saving };
}
