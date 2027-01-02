import { Topbar } from '@/components/Topbar';
import { useAuth } from '@/components/AuthProvider';
import { PageShell } from '@/components/coremetry/PageShell';
import { AgentInstallGuide } from '@/components/coremetry/host/AgentInstallGuide';
import { useT } from '@/lib/i18n';

/** /hosts/install — Windows ajanı kurulum adımları (giriş popup'ının bağlandığı sayfa). */
export default function AgentInstallPage() {
  const t = useT();
  const { user } = useAuth();
  return (
    <>
      <Topbar title={t('agentGuide.title')} />
      <PageShell><AgentInstallGuide isAdmin={user?.role === 'admin'} /></PageShell>
    </>
  );
}
