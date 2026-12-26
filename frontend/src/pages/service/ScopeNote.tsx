// ScopeNote — v0.10.2721 (H8): kart sayfadaki ortam / cluster süzgecini
// uygulayamıyorsa başlığında bunu söyler. Verilen boyut UYGULANMAYAN boyuttur;
// süzgeç seçili değilse (boş) hiçbir şey çizilmez.
import { useT } from '@/lib/i18n';

export function ScopeNote({ env, cluster }: { env?: string; cluster?: string }) {
  const t = useT();
  if (!env && !cluster) return null;
  const parts = [...(env ? [t('ov.scope.allEnvs')] : []), ...(cluster ? [t('ov.scope.allClusters')] : [])];
  return <span className="badge b-gray" title={t('ov.scope.tip')}>{parts.join(' · ')}</span>;
}
