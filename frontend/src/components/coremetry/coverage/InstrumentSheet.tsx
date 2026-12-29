// InstrumentSheet — Kapsama → "Nasıl izlenir". İz göndermeyen iş yükü için
// kopyalanacak işaret + cluster'a bir kez kurulan Instrumentation örneği.
// Coremetry cluster'a yazmaz. Dil bilinmez, sorulur. Durum yalnız kapsama
// okumasından: iz geldi / henüz yok; "işaret eklendi mi" bilinmediği için
// "bekliyor" ile "gelmedi" ayrılmaz. Seçim URL'de (sayfa yazar); Collector
// adresi yazılırsa yalnız metne girer, saklanmaz.
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { DetailSheet } from '@/components/coremetry/DetailSheet';
import { Field } from '@/components/coremetry/Field';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Empty, Spinner } from '@/components/Spinner';
import { copyToClipboard } from '@/lib/clipboard';
import { entityHref } from '@/lib/entityHref';
import { tsCompact } from '@/lib/format/time';
import { t, tf, useLang } from '@/lib/i18n';
import { useCoverageRecheck, useCoverageWorkloads } from '@/lib/queries';
import type { CoverageSource, CoverageWorkload, CoverageWorkloadQuery } from '@/lib/types';
import {
  findCoverageRow, INSTRUMENT_KINDS, INSTRUMENTATION_NAMESPACE, instrumentationYaml, parseCollector, parseWorkloadId, patchCommand,
  podTemplateFragment, resolveTarget, undoCommand, yamlFragment, type InstrumentKind, type InstrumentLang,
} from './instrumentGuide';

const TEXT = 'm-0 text-[length:var(--fs-sm)] leading-relaxed';
const LANG_OPTIONS: Array<{ value: InstrumentLang; label: string }> = [
  { value: 'java', label: 'Java' },
  { value: 'dotnet', label: '.NET' },
  { value: 'nodejs', label: 'Node.js' },
  { value: 'python', label: 'Python' },
];

function CopyBlock({ label, text }: { label: string; text: string }) {
  const lang = useLang();
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = async () => {
    if (!await copyToClipboard(text)) return;
    setCopied(true);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopied(false), 1500);
  };
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[length:var(--fs-sm)] text-(--text2)">{label}</span>
        <Button variant="outline" size="xs" aria-label={tf('coverage.how.copyAria', lang, { what: label })} onClick={() => void copy()}>
          {t(copied ? 'coverage.how.copied' : 'coverage.how.copy', lang)}
        </Button>
      </div>
      <pre aria-label={label} className="m-0 max-h-[320px] overflow-auto rounded-md border border-border bg-[color:var(--bg1)] p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]">{text}</pre>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2" aria-label={title}>
      <h3 className="m-0 text-[length:var(--fs-sm)] font-semibold">{title}</h3>
      {children}
    </section>
  );
}

export interface InstrumentSheetProps {
  /** İş yükü id'si (?cvHow=). */
  id: string;
  appLang: '' | InstrumentLang;
  onAppLang: (v: InstrumentLang) => void;
  sources: readonly CoverageSource[];
  /** Kaynak özeti: yüklenirken ya da okunamazken "ad yok" denmez. */
  sourcesState: 'loading' | 'error' | 'ready';
  onRetrySources: () => void;
  onClose: () => void;
}

export function InstrumentSheet({ id, appLang, onAppLang, sources, sourcesState, onRetrySources, onClose }: InstrumentSheetProps) {
  const lang = useLang();
  const ref = parseWorkloadId(id);
  // DeploymentConfig'te sürüm değişir; arama sürümsüz adla yapılır.
  const name = ref ? resolveTarget(ref.kind, ref.name).name : '';
  const query: CoverageWorkloadQuery = {
    cluster: ref?.clusterId, namespace: ref?.namespace, q: name.slice(0, 128), includeSystem: '1', offset: 0, limit: 200,
  };
  const q = useCoverageWorkloads(query, ref !== null);
  const recheck = useCoverageRecheck(query);
  const check = () => recheck.mutate();
  const row = findCoverageRow(q.data?.items ?? [], id);
  const src = sources.find(s => s.clusterId === ref?.clusterId);

  let body: ReactNode = <Empty icon="◇" title={t('coverage.how.notFound', lang)} />;
  if (row) {
    body = (
      <Guide key={id} row={row} spanCluster={src?.spanCluster} sourcesState={sourcesState} onRetrySources={onRetrySources}
        appLang={appLang} onAppLang={onAppLang} checking={q.isFetching || recheck.isPending} checkFailed={recheck.isError} onCheck={check} />
    );
  } else if (q.isError) {
    body = (
      <Empty icon="◇" title={t('coverage.err', lang)}>
        <Button variant="outline" size="sm" disabled={recheck.isPending} onClick={check}>{t('coverage.how.check', lang)}</Button>
      </Empty>
    );
  } else if (ref && (q.isPending || q.isPlaceholderData)) body = <Spinner />;

  return (
    <DetailSheet open onOpenChange={o => { if (!o) onClose(); }} width={680} ariaLabel={t('coverage.how.open', lang)}
      title={ref ? tf('coverage.how.title', lang, { name }) : t('coverage.how.open', lang)}
      pageHref={ref ? entityHref({ type: 'workload', id: row?.id ?? id, name: row?.name ?? ref.name, clusterId: ref.clusterId }) : undefined}>
      {body}
    </DetailSheet>
  );
}

function Guide({ row, spanCluster, sourcesState, onRetrySources, appLang, onAppLang, checking, checkFailed, onCheck }: {
  row: CoverageWorkload; spanCluster?: string; appLang: '' | InstrumentLang; onAppLang: (v: InstrumentLang) => void;
  sourcesState: InstrumentSheetProps['sourcesState']; onRetrySources: () => void;
  checking: boolean; checkFailed: boolean; onCheck: () => void;
}) {
  const lang = useLang();
  const resolved = resolveTarget(row.kind, row.name);
  const [picked, setPicked] = useState<'' | InstrumentKind>('');
  const [address, setAddress] = useState('');
  const kind = resolved.kind ?? (picked || undefined);
  const target = kind ? { kind, namespace: row.namespace, name: resolved.name } : null;
  const collector = parseCollector(address);
  const badAddress = address.trim() !== '' && !collector;

  const trace = row.signals.trace;
  const status = trace === 'yes'
    ? (row.lastTraceAt ? tf('coverage.how.st.arrivedAt', lang, { at: tsCompact(row.lastTraceAt * 1e6) }) : t('coverage.how.st.arrived', lang))
    : trace === 'no' ? t('coverage.how.st.none', lang)
    : trace === 'stale' ? t('coverage.how.st.stale', lang) : t('coverage.how.st.unknown', lang);

  let annotate: ReactNode = <p className={TEXT}>{t(appLang ? 'coverage.how.needKind' : 'coverage.how.needLang', lang)}</p>;
  if (appLang && resolved.mode === 'manual') {
    annotate = (
      <>
        <p className={TEXT}>{tf('coverage.how.manual', lang, { kind: row.kind })}</p>
        <CopyBlock label={t('coverage.how.fragLabel', lang)} text={podTemplateFragment(resolved.name, appLang)} />
      </>
    );
  } else if (appLang && target) {
    annotate = (
      <>
        <p className={`${TEXT} font-semibold`}>{t(target.kind === 'CronJob' ? 'coverage.how.restartCron' : 'coverage.how.restart', lang)}</p>
        {target.kind === 'DeploymentConfig' && <p className={TEXT}>{t('coverage.how.dc', lang)}</p>}
        {(target.kind === 'StatefulSet' || target.kind === 'DaemonSet') && <p className={TEXT}>{t('coverage.how.onDelete', lang)}</p>}
        <CopyBlock label={t('coverage.how.cmdLabel', lang)} text={patchCommand(target, appLang)} />
        <p className={`${TEXT} text-(--text3)`}>{t('coverage.how.shell', lang)}</p>
        <CopyBlock label={t('coverage.how.yamlLabel', lang)} text={yamlFragment(target, appLang)} />
        <p className={`${TEXT} text-(--text3)`}>{t('coverage.how.git', lang)}</p>
        <CopyBlock label={t('coverage.how.undoLabel', lang)} text={undoCommand(target, appLang)} />
      </>
    );
  }

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col gap-1">
        <p className={TEXT}>{tf('coverage.how.where', lang, { cluster: row.cluster, ns: row.namespace, kind: resolved.kind ?? row.kind, name: resolved.name })}</p>
        <div className="flex flex-wrap items-center gap-2">
          <p className={TEXT} role="status">{status}</p>
          <Button variant="outline" size="xs" disabled={checking} onClick={onCheck}>{t('coverage.how.check', lang)}</Button>
        </div>
        {checkFailed && <p className={`${TEXT} text-status-warn`} role="alert">{t('coverage.err', lang)}</p>}
        <p className={`${TEXT} text-(--text3)`}>{t('coverage.how.fresh', lang)}</p>
        {trace === 'no' && row.signals.metric === 'yes' && (
          <p className={`${TEXT} font-semibold text-status-warn`}>{t('coverage.how.maybeOtel', lang)}</p>
        )}
        {trace === 'no' && <p className={TEXT}>{t('coverage.how.already', lang)}</p>}
      </div>

      <Section title={t('coverage.how.s1', lang)}>
        <p className={TEXT}>{t('coverage.how.langAsk', lang)}</p>
        <SegmentedControl<'' | InstrumentLang> aria-label={t('coverage.how.langAria', lang)} size="sm" className="self-start"
          value={appLang} options={LANG_OPTIONS} onChange={v => { if (v) onAppLang(v); }} />
        {resolved.mode === 'ask' && (
          <>
            <p className={TEXT}>{t('coverage.how.kindAsk', lang)}</p>
            <SegmentedControl<'' | InstrumentKind> aria-label={t('coverage.how.kindAria', lang)} size="sm" className="flex-wrap self-start"
              value={picked} options={INSTRUMENT_KINDS.map(k => ({ value: k, label: k }))} onChange={setPicked} />
          </>
        )}
        {resolved.fromRC && <p className={TEXT}>{tf('coverage.how.rc', lang, { rc: row.name, name: resolved.name })}</p>}
      </Section>

      <Section title={t('coverage.how.s2', lang)}>
        <ul className={`${TEXT} grid gap-1 pl-5`}>
          <li>{t('coverage.how.pre.operator', lang)}</li>
          <li>{t('coverage.how.pre.collector', lang)}</li>
          <li>{t('coverage.how.pre.images', lang)}</li>
          <li>{tf('coverage.how.pre.ns', lang, { ns: INSTRUMENTATION_NAMESPACE })}</li>
        </ul>
        <Field label={t('coverage.how.addr', lang)} value={address} onChange={e => setAddress(e.target.value)} autoComplete="off"
          controlClassName="font-mono" hint={t('coverage.how.addrHint', lang)} error={badAddress ? t('coverage.how.addrBad', lang) : undefined} />
        {!collector && <p className={`${TEXT} text-status-warn`}>{t('coverage.how.addrMissing', lang)}</p>}
        {collector?.scheme === 'https' && <p className={TEXT}>{t('coverage.how.tls', lang)}</p>}
        {!spanCluster && sourcesState === 'ready' && <p className={`${TEXT} text-status-warn`}>{t('coverage.how.clusterMissing', lang)}</p>}
        {!spanCluster && sourcesState === 'error' && (
          <div className="flex flex-wrap items-center gap-2">
            <p className={`${TEXT} text-status-warn`}>{t('coverage.how.clusterErr', lang)}</p>
            <Button variant="outline" size="xs" onClick={onRetrySources}>{t('coverage.how.retry', lang)}</Button>
          </div>
        )}
        {!spanCluster && sourcesState === 'loading' ? <Spinner /> : <CopyBlock label={t('coverage.how.crLabel', lang)} text={instrumentationYaml({ collector, spanCluster }, {
          collectorPlaceholder: t('coverage.how.phCollector', lang), clusterPlaceholder: t('coverage.how.phCluster', lang),
          logsComment: t('coverage.how.cLogs', lang), nodeComment: t('coverage.how.cNode', lang),
        })} />}
      </Section>

      <Section title={t('coverage.how.s3', lang)}>
        {annotate}
        {appLang && (
          <ul className={`${TEXT} grid gap-1 pl-5`}>
            <li>{t('coverage.how.container', lang)}</li>
            {appLang === 'python' && <li>{t('coverage.how.muslPython', lang)}</li>}
            {appLang === 'dotnet' && <li>{t('coverage.how.muslDotnet', lang)}</li>}
          </ul>
        )}
      </Section>
    </div>
  );
}
