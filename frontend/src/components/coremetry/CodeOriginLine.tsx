import { ExternalLink } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { CodeBlock, dedent } from '@/components/Markdown';
import { codeLocationFromAttrs, codeLocationLabel, codeLocationTitle, spanStack } from '@/lib/codeOrigin';
import { useCodeLink, useCodeLinkConfigured, useStackOrigin } from '@/lib/queries';
import { appLinkKind, openSafeLink } from '@/lib/safeAppPath';
import { tf, useLang, useT } from '@/lib/i18n';
import type { CodeLinkCode, CodeLinkResult, SpanRow } from '@/lib/types';

// CodeOriginLine — 2026-12-30: span'i üreten kodun yeri, tek satır.
//
// Kaynak sırası: span'in code.* öznitelikleri ("Kod yeri"), yoksa exception
// stack izinin ilk uygulama çerçevesi ("Hatanın çıktığı yer"). İkisi de yoksa
// satır HİÇ çizilmez. DevOps'a yalnız "Kodu aç" tıklanınca gidilir; bulunan
// adres düğmede gerçek bağlantı olarak kalır (açılır pencere engellense de çalışır).
// 2026-12-31: cevap hatanın satırını ve ±1 komşusunu taşır; satır kesinse altta
// çizilir ve yeni sekme kendiliğinden açılmaz. Kesin değilse satır yok, nedeni
// yazılır, sayfa DevOps'ta açılır. Dosyayı sunucu span'den bulur.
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
  'span-not-found': 'codeOrigin.fail.span',
};
const NO_CODE_KEY: Partial<Record<string, string>> = {
  line: 'codeOrigin.noCode.line',
  version: 'codeOrigin.noCode.version',
  path: 'codeOrigin.noCode.path',
  denied: 'codeOrigin.noCode.denied',
  read: 'codeOrigin.noCode.read',
};

function CodeLines({ path, code }: { path: string; code: CodeLinkCode }) {
  const lang = useLang();
  const tr = useT();
  const lines = dedent(code.lines).map((l, i) => `${code.from + i === code.line ? '>>> ' : ''}${code.from + i}| ${l}`);
  return (
    <div data-testid="span-code-lines">
      <CodeBlock lang={/\.(\w+)$/.exec(path)?.[1] ?? ''} anatomy ui={{ lang, markLabel: tr('codeOrigin.markedLine') }}
        lines={[`// ${path}:${code.from}-${code.from + code.lines.length - 1}`, ...lines]} />
    </div>
  );
}

function LinkNote({ r }: { r: CodeLinkResult }) {
  const lang = useLang();
  const tr = useT();
  if (!r.url) {
    const cappedMiss = r.outcome === 'tree-miss' && r.capped;
    return <span role="status" title={r.reason || undefined}>{tf(cappedMiss ? 'codeOrigin.fail.capped' : FAIL_KEY[r.outcome] ?? 'codeOrigin.fail.other', lang, { repo: r.repo })}</span>;
  }
  const branch = r.branch || tr('codeOrigin.defaultBranch');
  return (
    <span role="status" title={r.path}>
      {r.commit ? tf('codeOrigin.ref.commit', lang, { v: r.version, sha: r.commit.slice(0, 8) })
        : r.version ? tf('codeOrigin.ref.versionMissing', lang, { v: r.version, branch })
          : tf('codeOrigin.ref.versionUnknown', lang, { branch })}
      {r.uncertain && ` ${tr('codeOrigin.ref.uncertain')}`}
      {NO_CODE_KEY[r.noCode] && ` ${tr(NO_CODE_KEY[r.noCode]!)}`}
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
    { traceId: span.traceId, spanId: span.spanId },
    { onSuccess: r => { if (!r.code) openSafeLink(r.url, () => {}); } },
  );
  const url = link.data && appLinkKind(link.data.url) === 'external' ? link.data.url : '';
  const label = <>{tr(link.data?.code ? 'codeOrigin.openRepo' : 'codeOrigin.open')}<ExternalLink aria-hidden="true" /></>;
  return (
    <>
    <div className="kiosk-span__facts items-center" data-testid="span-code-origin">
      <span>
        <b>{fromAttrs ? tr('codeOrigin.label') : tr(stackQ.data?.frame?.likely ? 'codeOrigin.errorLabelLikely' : 'codeOrigin.errorLabel')}:</b>{' '}
        <code className="break-all" title={codeLocationTitle(loc)}>{codeLocationLabel(loc)}</code>
      </span>
      {linkable && configured && (url
        ? <Button asChild variant="secondary" size="xs"><a href={url} target="_blank" rel="noopener noreferrer">{label}</a></Button>
        : <Button variant="secondary" size="xs" loading={link.isPending} onClick={open}>{label}</Button>)}
      {link.data && <LinkNote r={link.data} />}
      {link.isError && <span role="status">{tr('codeOrigin.fail.other')}</span>}
    </div>
    {link.data?.code && <CodeLines path={link.data.path} code={link.data.code} />}
    </>
  );
}
