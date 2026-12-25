import { Link } from 'react-router';
import { Sparkles } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { emitAiPrefill } from '@/components/ai/aiEvents';
import type { TimeRange } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';
import { podAgeText, podCosreQuestion } from './podMeta';
import { podReadyTimeText } from '@/pages/clusters/podUsage';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// PodMetaRow — /pod meta satırı + "CoSRE'ye sor" eylemi (Clusters S10, plan
// docs/frontend/clusters-shadcn-plan.md §0 D8, §10.1; operatör yanıtları
// 2026-11-15). KPI şeridinin yerini alır (şerit RED serilerinden türüyordu;
// RED artık kapalı bölümde). Alanlar zaten yüklü veriden: Servis (URL ya da
// entity_seen ilk servis, "N servis" ipucu), İş yükü (entity zinciri ya da
// pod adı sezgiseli), Node (Thanos pod satırı, S8), Yaş (entity ömrü), Sürüm
// (service.version / app.kubernetes.io/version etiketi). Olmayan alan çizilmez.
// "CoSRE'ye sor": CoSRE çekmecesini açar, soruyu cluster / namespace / servis
// bağlamıyla DOLDURUR, göndermez (emitAiPrefill — tur ve komut paleti emsali).
export interface PodMeta {
  service?: string;
  serviceCount?: number;
  workload?: { label: string; href?: string };
  node?: string;
  validFrom?: string;
  version?: string;
  /** v0.10.2622 — hazır olma süresi, saniye (Thanos pod satırı); yoksa alan çizilmez. */
  readySeconds?: number;
}

/** "CoSRE'ye sor": klasik sayfada meta satırında, yeni görünümde başlıkta. */
export function PodCosreButton({ cluster, namespace, pod, service }: { cluster: string; namespace: string; pod: string; service?: string }) {
  const lang = useLang();
  return (
    <Button variant="outline" size="sm"
      onClick={() => emitAiPrefill({ question: podCosreQuestion({ cluster, namespace, pod, service }, lang) })}>
      <Sparkles aria-hidden="true" /> {t('podpage.meta.ask', lang)}
    </Button>
  );
}

export function PodMetaRow({ meta, cluster, namespace, pod, range, nowMs }: {
  meta: PodMeta;
  cluster: string;
  namespace: string;
  pod: string;
  range: TimeRange;
  nowMs: number;
}) {
  const lang = useLang(); // v0.10.2246 — metinler arayüz dilinde (podpage.meta.*)
  const age = meta.validFrom ? podAgeText(meta.validFrom, nowMs, lang) : '';
  const readyTime = podReadyTimeText(meta.readySeconds, lang);
  return (
    <div className="pod-meta">
      <dl className="pod-meta__list">
        {meta.service && (
          <div><dt>{t('podpage.meta.service', lang)}</dt><dd title={meta.serviceCount && meta.serviceCount > 1 ? tf('podpage.meta.svcMore', lang, { n: meta.serviceCount }) : undefined}>
            <EntityLink to={{ kind: 'service', name: meta.service, opts: { range } }}>{meta.service}</EntityLink>
            {meta.serviceCount && meta.serviceCount > 1 ? <span className="pod-meta__more"> +{meta.serviceCount - 1}</span> : null}
          </dd></div>
        )}
        {meta.workload && (
          <div><dt>{t('podpage.meta.workload', lang)}</dt><dd>{meta.workload.href ? <Link to={meta.workload.href}>{meta.workload.label}</Link> : <span className="mono">{meta.workload.label}</span>}</dd></div>
        )}
        {meta.node && <div><dt>Node</dt><dd className="mono">{meta.node}</dd></div>}
        {age && <div><dt>{t('podpage.meta.age', lang)}</dt><dd>{age}</dd></div>}
        {readyTime && <div data-testid="pod-meta-ready"><dt title={t('clusters.pod.readyTimeTip', lang)}>{t('podpage.meta.readyTime', lang)}</dt><dd>{readyTime}</dd></div>}
        {meta.version && <div><dt>{t('podpage.meta.version', lang)}</dt><dd className="mono">{meta.version}</dd></div>}
      </dl>
      <PodCosreButton cluster={cluster} namespace={namespace} pod={pod} service={meta.service} />
    </div>
  );
}
