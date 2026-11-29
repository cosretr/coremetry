// EntityViewSwitch — v0.10.2498: görünür geçiş bağlantısı. Klasik sayfada "Yeni görünüm",
// yeni sayfada "Klasik görünüm". Gezinme değil, tarayıcı tercihi (adres aynı kalır;
// lib/entityView). Kurulum anahtarı kapalıyken ya da adres yeni görünümde çizilemiyorken
// klasik sayfada HİÇ çizilmez (klasik sayfa bayt bayt aynı kalır). Kapıdan (EntityViewGate,
// giriş paketi) AYRI dosya: düğme atomu yalnız sayfa parçalarına girer.
import { useSearchParams } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { useT } from '@/lib/i18n';
import { entityViewAvailable, useEntityTrioEnabled, writeEntityViewPref, type EntityViewKind } from '@/lib/entityView';

export function EntityViewSwitch({ kind, to }: { kind: EntityViewKind; to: 'new' | 'classic' }) {
  const on = useEntityTrioEnabled();
  if (!on) return null;
  return <SwitchOn kind={kind} to={to} />;
}

function SwitchOn({ kind, to }: { kind: EntityViewKind; to: 'new' | 'classic' }) {
  const t = useT();
  const [sp] = useSearchParams();
  if (to === 'new' && !entityViewAvailable(kind, sp)) return null;
  return (
    <Button type="button" variant="link" size="xs" data-testid={`entity-view-${to}`}
      title={t(to === 'new' ? 'entityView.newTip' : 'entityView.classicTip')}
      onClick={() => writeEntityViewPref(to)}>
      {t(to === 'new' ? 'entityView.new' : 'entityView.classic')}
    </Button>
  );
}
