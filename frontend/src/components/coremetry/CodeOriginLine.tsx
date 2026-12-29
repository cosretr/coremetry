import { ExternalLink } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { codeLocationFromAttrs, codeLocationLabel, codeLocationTitle, spanStack } from '@/lib/codeOrigin';
import { useCodeLink, useCodeLinkConfigured, useStackOrigin } from '@/lib/queries';
import { runningVersion } from '@/lib/runningVersion';
import { tf, useLang, useT } from '@/lib/i18n';
import type { CodeLinkResult, SpanRow } from '@/lib/types';

// CodeOriginLine — 2026-12-30: span'i üreten kodun yeri, tek satır.
//
// Kaynak sırası: span'in code.* öznitelikleri ("Kod yeri"), yoksa exception
// stack izinin ilk uygulama çerçevesi ("Hatanın çıktığı yer"). İkisi de yoksa
// satır HİÇ çizilmez. DevOps'a yalnız "Kodu aç" tıklanınca gidilir; bulunan
// adres düğmede gerçek bağlantı olarak kalır (açılır pencere engellense de çalışır).
// Kod metni gösterilmez: tarayıcıya kod göndermek ayrı operatör kararı.
//
// Çağıran `key={spanId}` verir: tıklama sonucu başka span'e taşınmaz.

const FAIL_KEY: Partial<Record<string, string>> = {
  unconfigured: 'codeOrigin.fail.unconfigured',
  'repo-unresolved': 'codeOrigin.fail.repo',
  'repo-not-found': 'codeOrigin.fail.repo',
  'project-dead-end': 'codeOrigin.fail.repo',
  'tree-miss': 'codeOrigin.fail.file',
  'empty-tree': 'codeOrigin.fail.file',
  ambiguous: 'codeOrigin.fail.ambiguous',
  deadline: 'codeOrigin.fail.deadline',
};

function LinkNote({ r }: { r: CodeLinkResult }) {
  const lang = useLang();
  const tr = useT();
  if (!r.url) {
    return <span role="status" title={r.reason || undefined}>{tf(FAIL_KEY[r.outcome] ?? 'codeOrigin.fail.other', lang, { repo: r.repo })}</span>;
  }
  const branch = r.branch || tr('codeOrigin.defaultBranch');
  return (
    <span role="status" title={r.path}>
      {r.commit ? tf('codeOrigin.ref.commit', lang, { v: r.version, sha: r.commit.slice(0, 8) })
        : r.version ? tf('codeOrigin.ref.versionMissing', lang, { v: r.version, branch })
          : tf('codeOrigin.ref.versionUnknown', lang, { branch })}
    </span>
  );
}

export function CodeOriginLine({ span, linksOn }: {
  span: SpanRow;
  /** false = anonim paylaşım sayfası: hiçbir istek ve düğme yok. */
  linksOn: boolean;
}) {
  const tr = useT();
  const fromAttrs = codeLocationFromAttrs(span.attributes);
  const stackQ = useStackOrigin(fromAttrs || !linksOn ? '' : spanStack(span));
  const loc = fromAttrs ?? stackQ.data?.frame ?? null;
  const linkable = linksOn && !!loc && !!span.serviceName && !!(loc.class || loc.file);
  const configured = useCodeLinkConfigured(linkable).data?.configured === true;
  const link = useCodeLink();
  if (!loc) return null;

  const open = () => link.mutate(
    { service: span.serviceName, version: runningVersion(span.resourceAttributes), class: loc.class, file: loc.file, line: loc.line },
    { onSuccess: r => { if (r.url) window.open(r.url, '_blank', 'noopener,noreferrer'); } },
  );
  const label = <>{tr('codeOrigin.open')}<ExternalLink aria-hidden="true" /></>;
  return (
    <div className="kiosk-span__facts items-center" data-testid="span-code-origin">
      <span>
        <b>{fromAttrs ? tr('codeOrigin.label') : tr('codeOrigin.errorLabel')}:</b>{' '}
        <code className="break-all" title={codeLocationTitle(loc)}>{codeLocationLabel(loc)}</code>
      </span>
      {linkable && configured && (link.data?.url
        ? <Button asChild variant="secondary" size="xs"><a href={link.data.url} target="_blank" rel="noopener noreferrer">{label}</a></Button>
        : <Button variant="secondary" size="xs" loading={link.isPending} onClick={open}>{label}</Button>)}
      {link.data && <LinkNote r={link.data} />}
      {link.isError && <span role="status">{tr('codeOrigin.fail.other')}</span>}
    </div>
  );
}
