// ServiceServerTab — servis sayfasının "Sunucu" sekmesi: ajanlı sunucunun kendi
// servisinde sunucu sayfasının gövdesi (aynı bileşen). Yalnız eşleme bu servisin
// en az bir sunucusu olduğunu söyleyince görünür (/api/services/{name}/servers).
import { tf, useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { urlSpec, useUrlParams, zParam, zText } from '@/lib/urlSchema';
import { HostChooser } from '@/components/coremetry/host/HostChooser';
import { HostServerView } from '@/components/coremetry/host/HostServerView';
import { Spinner } from '@/components/Spinner';
import type { ServiceServers, TimeRange } from '@/lib/types';
import { pickServer } from './serverPick';

const URL_SPEC = urlSpec({ server: zParam(zText(255), '') });

export default function ServiceServerTab({ servers, range, windowNs, onZoom, onZoomReset }: {
  /** undefined = eşleme okunuyor ya da açılış sekmesi henüz belli değil. */
  servers: ServiceServers | undefined;
  range: TimeRange;
  windowNs: { from: number; to: number };
  onZoom: (fromSec: number, toSec: number) => void;
  onZoomReset: () => void;
}) {
  const lang = useLang();
  const [{ server }, setUrl] = useUrlParams(URL_SPEC);
  if (!servers) return <Spinner />;
  const host = pickServer(servers, server);
  if (!host) return null;
  // Kesik listede adresteki sunucu listede olmayabilir: seçenek olarak eklenir.
  const options = servers.hosts.includes(host) ? servers.hosts : [host, ...servers.hosts];
  const capped = servers.more || servers.total > servers.hosts.length;
  const total = count(servers.total, lang) + (servers.more ? '+' : '');
  return (
    <div data-testid="service-server-tab">
      {options.length > 1 && (
        <HostChooser hosts={options} value={host}
          hint={capped ? tf('svc.server.capped', lang, { n: count(servers.hosts.length, lang), total }) : undefined}
          onChange={h => setUrl({ server: h === servers.hosts[0] ? '' : h })} />
      )}
      <HostServerView key={host} name={host} range={range} windowNs={windowNs} onZoom={onZoom} onZoomReset={onZoomReset} embedded />
    </div>
  );
}
