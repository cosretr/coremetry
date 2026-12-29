import { Button } from '@/components/ui/Button';
import { Empty } from '@/components/Spinner';
import { t, useLang } from '@/lib/i18n';

// SessionEndedCard — v0.10.673 (trace kiosk modu Dilim 3; audit §6 + §11
// soru 7 → overlay). Kiosk penceresinde (yalnız /trace?kiosk=1) bir API
// çağrısı 401 verince AuthProvider /login'e ATLAMAZ; kabuk donmuş görünümün
// üstüne bu overlay'i çizer — operatör bağlamı (şelale + loglar) görmeye
// devam eder. "Yeniden giriş yap" aynı pencerede /login'e gider; dönüş
// kayıtlı derin bağlantıyla (v0.8.367, sessionStorage). Atomlar: Empty +
// Button; elle buton yok.
export function SessionEndedCard({ onRelogin }: { onRelogin: () => void }) {
  const lang = useLang();
  return (
    <div className="session-ended" role="alertdialog" aria-modal="true" aria-label={t('ui.t.sessionEnded', lang)}>
      <div className="session-ended-card">
        <Empty icon="🔒" title={t('ui.t.sessionEnded', lang)} compact
          action={<Button variant="primary" onClick={onRelogin}>{t('ui.t.signAgain', lang)}</Button>}>
          {t('ui.t.viewFrozenSignAgain', lang)}
        </Empty>
      </div>
    </div>
  );
}
