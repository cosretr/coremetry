import { Link } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/coremetry/overlay';
import { useT } from '@/lib/i18n';
import { AGENT_INSTALL_PATH } from './agentPromo';

/** Giriş sonrası bir kez: Windows ajanı IIS uygulamalarını da izler + kurulum sayfasının bağlantısı. */
export function AgentPromoDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  return (
    <Dialog open onOpenChange={o => { if (!o) onClose(); }}>
      <DialogContent className="sm:max-w-[480px]">
        <DialogHeader className="text-left">
          <DialogTitle>{t('agentPromo.title')}</DialogTitle>
          <DialogDescription className="text-[length:var(--fs-md)] leading-relaxed text-(--text)">{t('agentPromo.body')}</DialogDescription>
        </DialogHeader>
        <p className="m-0 text-[length:var(--fs-sm)] leading-relaxed text-(--text2)">{t('agentPromo.detail')}</p>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>{t('agentPromo.close')}</Button>
          <Button asChild><Link to={AGENT_INSTALL_PATH} onClick={onClose}>{t('agentPromo.open')}</Link></Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
