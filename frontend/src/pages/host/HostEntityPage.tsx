// HostEntityPage — K8s dışı host'un kendi detay sayfası (/entity?id=host:<ad>).
//
// Operatör (2026-12-16): "host birinci sınıf entity, pod gibi ayrı sayfa";
// /hosts çekmecesi kalktı, her host bağlantısı buraya gelir (entityHref).
// Kimlik + görülme + host → servis ilişkisi entity API'sinden
// (GET /api/entity?id=host:<ad>; ad eşleştirmesi yok), CPU / bellek trendi ve
// servis başına süreç değerleri /api/hosts/detail'den (CH ya da VM, metrik
// kaynağına göre; system.* varsa ana seri host düzeyi, süreç toplamı ayrı
// seri). Örneksiz dakika boşluk çizilir. OS, host üstündeki servisin runtime
// parmak izinden (os.type). Host'a bağlı Problem / olay listesi YOK: problem
// API'si host entity'siyle süzülemiyor (ad eşleştirmesi yapılmaz).
// Gövde coremetry/host/HostServerView: servis sayfasının "Sunucu" sekmesiyle ortak.
// Ad bir pod'a aitse pages/pod/PodUnplacedHost: yeri biliniyorsa /pod bağlantısı,
// bilinmiyorsa uygulamanın kendi CPU / belleği.
import { useMemo } from 'react';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { timeRangeToNs } from '@/lib/utils';
import { t, useLang } from '@/lib/i18n';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { Empty } from '@/components/Spinner';
import { HostOrPodView } from '@/pages/pod/PodUnplacedHost';
import { hostNameFromId } from './hostPage';

export function HostEntityPage({ id, at }: { id: string; at: number }) {
  const lang = useLang();
  const name = hostNameFromId(id);
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  const windowNs = useMemo(() => timeRangeToNs(range), [range]);
  return (
    <>
      <Topbar title={`${t('hostpage.kind', lang)} · ${name || id}`} range={range} onRangeChange={setRange} />
      <PageShell>
        {name
          ? <HostOrPodView name={name} at={at} range={range} windowNs={windowNs} onZoom={handleZoom} onZoomReset={handleZoomReset} />
          : <Empty icon="—" title={t('entityD.noId', lang)} />}
      </PageShell>
    </>
  );
}
