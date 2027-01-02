import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { CopyButton } from '@/components/CopyButton';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { useT } from '@/lib/i18n';

// Windows ajanı kurulum adımları (kaynak: docs/agent/windows-agent-kurulum.md ve windows-agent-iis-izleme.md).
// Her rol okur; paketi yalnız yönetici indirir, bu yüzden düğme yalnız ona çizilir.
const INSTALL = '.\\coremetry-agent.exe install';
const POOLS = '.\\coremetry-agent.exe pools';
const POOLS_SELECT = '.\\coremetry-agent.exe pools select';
const TEXT = 'text-[length:var(--fs-md)] leading-relaxed';
const NEEDS = ['os', 'admin', 'net'] as const;
const PROBLEMS = ['collector', 'expired', 'nodata', 'pool'] as const;

function Command({ value }: { value: string }) {
  const t = useT();
  return (
    <div className="my-2 flex w-fit max-w-full items-center gap-2 rounded-md border border-(--border) bg-(--bg2) px-3 py-2">
      <code className="min-w-0 break-all font-mono text-[length:var(--fs-sm)]">{value}</code>
      <CopyButton value={value} title={t('agentGuide.copy')} />
    </div>
  );
}

function Step({ title, children }: { title: string; children: ReactNode }) {
  return <li><h3 className="m-0 mb-1 text-[length:var(--fs-md)] font-semibold">{title}</h3>{children}</li>;
}

const Head = ({ children }: { children: ReactNode }) => <h2 className="m-0 mb-2 text-[length:var(--fs-lg)] font-semibold">{children}</h2>;

export function AgentInstallGuide({ isAdmin }: { isAdmin: boolean }) {
  const t = useT();
  return (
    <div className={`flex max-w-[820px] flex-col gap-7 ${TEXT}`}>
      <section>
        <Head>{t('agentGuide.needs')}</Head>
        <ul className="m-0 list-disc pl-5">{NEEDS.map(k => <li key={k}>{t(`agentGuide.need.${k}`)}</li>)}</ul>
      </section>
      <section>
        <Head>{t('agentGuide.steps')}</Head>
        <ol className="m-0 flex list-decimal flex-col gap-5 pl-5">
          <Step title={t('agentGuide.s1')}>
            {isAdmin ? (
              <>
                <div>{t('agentGuide.s1.admin')}</div>
                <div className="mt-2 flex flex-wrap gap-2">
                  <Button asChild><Link to="/settings/agents">{t('agentGuide.s1.open')}</Link></Button>
                  <Button asChild variant="outline"><Link to="/settings/agents?asub=install">{t('agentGuide.s1.setup')}</Link></Button>
                </div>
              </>
            ) : <div>{t('agentGuide.s1.other')}</div>}
          </Step>
          <Step title={t('agentGuide.s2')}>
            <div>{t('agentGuide.s2.body')}</div>
            <Command value={INSTALL} />
            <div>{t('agentGuide.s2.after')}</div>
          </Step>
          <Step title={t('agentGuide.s3')}>
            <div>{t('agentGuide.s3.body')}</div>
            <div className="mt-2">{t('agentGuide.s3.later')}</div>
            <Command value={POOLS_SELECT} />
          </Step>
          <Step title={t('agentGuide.s4')}>
            <div>{t('agentGuide.s4.body')}</div>
            <div className="mt-2 flex flex-wrap gap-4">
              <Link to="/hosts">{t('agentGuide.s4.hosts')}</Link>
              <Link to="/services">{t('agentGuide.s4.services')}</Link>
            </div>
          </Step>
        </ol>
      </section>
      <section>
        <Head>{t('agentGuide.scope')}</Head>
        <KeyValue>
          <KeyValueRow k={t('agentGuide.scope.yes')} v={t('agentGuide.scope.yesText')} />
          <KeyValueRow k={t('agentGuide.scope.no')} v={t('agentGuide.scope.noText')} />
        </KeyValue>
        <div className="mt-2">{t('agentGuide.scope.check')}</div>
        <Command value={POOLS} />
      </section>
      <section>
        <Head>{t('agentGuide.problems')}</Head>
        <KeyValue labelWidth="wide">
          {PROBLEMS.map(k => <KeyValueRow key={k} k={t(`agentGuide.p.${k}`)} v={t(`agentGuide.p.${k}.fix`)} />)}
        </KeyValue>
      </section>
    </div>
  );
}
