// HostName — makine adı ortadan kısalır, alan adı ondan önce yer verir.
// Tam ad `title`da. Son 8 harf bütün satırlarda aynı alan adıydı; ayırt eden
// kısım makine adının sonunda ("…worker-014").
import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { splitHostDomain } from './hostNameSplit';

export function HostName({ name }: { name: string }) {
  const [host, domain] = splitHostDomain(name);
  if (!domain) return <MiddleEllipsis text={name} />;
  return (
    <span className="svc-name" title={name}>
      <MiddleEllipsis className="svc-name__text" text={host} title={name} />
      <span className="svc-name__dom">{domain}</span>
    </span>
  );
}
