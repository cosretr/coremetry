// ChatNotices — v0.10.2533 (chat-improvement dilim 7): composer'ın üstünde
// engellemeyen iki uyarı — çevrimdışı ve konuşma kaydı hatası (+ Yeniden
// kaydet). Hiçbiri yoksa hiçbir şey çizmez. Metinler sohbetin dilinde.
import '@/styles/cosreChat.css';
import { Button } from '@/components/shadcn/button';
import { tCosre as t } from '@/components/ai/capabilityHints';

export function ChatNotices({ online, saveFailed, saving, onRetrySave }: {
  online: boolean; saveFailed: boolean; saving?: boolean; onRetrySave: () => void;
}) {
  if (online && !saveFailed) return null;
  return (
    <div className="flex flex-col gap-1 px-3 pt-1.5" role="status" data-cosre-notices="">
      {!online && <div className="cm-msg-note text-muted-foreground" data-cosre-offline="">⚠ {t('cosre.offline.note')}</div>}
      {saveFailed && (
        <div className="flex flex-wrap items-center gap-1.5" data-cosre-save-failed="">
          <span className="cm-msg-note text-muted-foreground">⚠ {t('cosre.save.failed')}</span>
          <Button variant="outline" size="xs" onClick={onRetrySave} disabled={saving}>
            {saving ? t('cosre.save.retrying') : t('cosre.save.retry')}
          </Button>
        </div>
      )}
    </div>
  );
}
