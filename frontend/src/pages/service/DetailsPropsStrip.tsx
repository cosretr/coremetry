import { useMemo } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { useServiceRollouts7d } from '@/lib/queries/services';
import { useServiceGitOps } from '@/lib/queries/rollouts';
import { imageRef } from '@/lib/rolloutRow';
import { runtimeLabel, newestRollout } from './detailsProps';
import { api } from '@/lib/api';
import { LIVE_META } from '@/lib/autoRefresh';
import { tsRel, rangeToSince, fmtDateTime, timeRangeToNs } from '@/lib/utils';
import { serviceHref } from '@/lib/serviceHref';
import type { TimeRange } from '@/lib/types';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { useT, useLang, t, uiT } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { bytes } from '@/lib/format/bytes';
import { useServiceHosts } from './ServiceHostInfra';
import { k8sInstanceCount } from '@/features/entityTrio/hostStack';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

// DetailsPropsStrip — v0.8.370 (operator-approved mockup): the
// Dynatrace "Properties and tags" counterpart on the Details tab.
// One compact strip: technology/SDK, version + last rollout,
// clusters, pod count. Every datum comes from an EXISTING endpoint
// (runtime fingerprint is server-cached 5 min; the rest are the
// same reads the panels below make) — no new backend. Each group
// renders independently and simply drops out on error/empty, so
// the strip never blocks the tab.

const STALE = 60_000;

export function DetailsPropsStrip({ service, range }: { service: string; range: TimeRange }) {

  const runtimeQ = useQuery({
    queryKey: ['svc-runtime', service],
    queryFn: () => api.serviceRuntime(service),
    enabled: !!service, staleTime: 5 * 60_000, retry: false,
  });
  // v0.9.360 — panelle AYNI 7g okuma (tek istek, tek cache girdisi).
  // Bonus: Version çipi artık 7 güne bakıyor — varsayılan 30dk pencerede
  // sürüm-değiştiren rollout neredeyse hiç olmadığı için çip hiç çıkmıyordu.
  const rolloutsQ = useServiceRollouts7d(service);
  // v0.10.1257 (operatör: "envanter ve cluster kısmına gerek yok; Java
  // versiyon, image ve son deploy yazsın") — Envs/Clusters çıktı (aşağıdaki
  // Clusters bölümü zaten aynı bilgiyi taşıyor); image + son deploy GitOps
  // sekmesiyle AYNI rollout okumasından (tek cache girdisi).
  const gitopsQ = useServiceGitOps(service);
  // v0.9.261 — was `range.preset` straight through. The preset vocabulary
  // includes '2d' / '7d' / '30d', which Go's time.ParseDuration rejects, so
  // internal/api.parseDuration fell back to this endpoint's 15-MINUTE default:
  // picking a 7-day window quietly showed a quarter hour of instances. It also
  // never handled 'custom'. rangeToSince covers both and can only emit h/m/s.
  const instancesSince = rangeToSince(range).since;
  // v0.10.2585 — özel aralık mutlak pencereyle (Backtrace ile aynı sınıf).
  const instancesWin = useMemo(() => range.preset === 'custom' ? timeRangeToNs(range) : undefined, [range]);
  const instancesQ = useQuery({
    queryKey: ['svc-instances-strip', service, instancesSince, instancesWin?.from ?? 0, instancesWin?.to ?? 0],
    queryFn: () => api.serviceInstances(service, instancesSince, instancesWin),
    enabled: !!service, staleTime: STALE, retry: false,
    meta: LIVE_META, // v0.10.1430 — since anahtarlı; global tik'te tazelenir
  });

  const rt = runtimeQ.data;
  const tech = rt?.language
    ? `${runtimeLabel(rt.language, rt.runtimeName, rt.runtimeVersion)}${rt.sdkVersion ? ' · otel ' + rt.sdkVersion : ''}`
    : null;
  const lastRollout = useMemo(() => newestRollout(gitopsQ.data?.rollouts.rows ?? []), [gitopsQ.data]);
  const image = lastRollout ? imageRef(lastRollout.image, lastRollout.imageTag) : '';
  const rollouts = rolloutsQ.data?.rollouts ?? [];
  // v0.8.405 — the header chip means "the new code shipped": key it
  // on the last VERSION-CHANGING rollout, not a restart/reschedule.
  const deploys = rollouts.filter(r => r.kind !== 'restart' && r.versionAfter);
  const last = deploys.length ? deploys[deploys.length - 1] : null;
  const version = last?.versionAfter || null;
  // v0.9.374 — "Pods" ŞU AN yaşayanlar: strip'te 28 okuyan operatör güncel
  // replika sayısı anlar; 7g penceresinde bu "hafta boyunca var olmuş her
  // pod"du (günlük deploy'lu 4-replika servis 28+ gösteriyordu). `up`
  // (2dk tazelik) zaten wire'da — sıfır yeni sorgu.
  // K8s dışı servis (fikstür bulgusu: Windows servisinde "Pods 1" yazıyordu —
  // o örnek host'tu): entity modelinin host'ları pod sayılmaz; yerine Host /
  // OS / süreç (servisin o host'taki süreç CPU / belleği) satırları.
  const svcHosts = useServiceHosts(service);
  const upInst = instancesQ.data?.filter(i => i.up) ?? [];
  const pods = k8sInstanceCount(upInst.map(i => i.id), svcHosts.names);
  const hostSet = new Set(svcHosts.names);
  const hostInst = upInst.filter(i => hostSet.has(i.id));
  const hosts = svcHosts.names;
  const tl = useT();
  const lang = useLang();
  const proc = hostInst.length === 1 ? hostInst[0] : null;
  const procText = proc
    ? [proc.cpuPct > 0 ? `CPU ${percent(proc.cpuPct, lang, { from: 'pct' })}` : '', proc.memBytes > 0 ? bytes(proc.memBytes, lang) : ''].filter(Boolean).join(' · ')
    : '';

  // Okunamayan parça satırını kaybeder; "yok" sanılmasın.
  const unread = unreadParts([[tl('svc.unread.runtime'), runtimeQ], [tl('svc.unread.deploys'), rolloutsQ], [tl('svc.unread.deploys'), gitopsQ], [tl('svc.unread.pods'), instancesQ]], lang);
  const note = unread && <QueryErrorInline {...unread} />;
  if (!tech && !version && !lastRollout && pods === 0 && hosts.length === 0) return note;

  // v0.10.2133 (servis sekmeleri S2, mockup operatör onayı 2026-11-13) —
  // çerçeveli çip şeridi yerine DÜZ etiket-değer (coremetry/KeyValue);
  // içerik ve kaynaklar aynı (K5, v0.10.1257), satır içi stil yok.
  return (<>
    <KeyValue className="ov-mb" aria-label={t('ui.t.serviceProperties', lang)}>
      {tech && <KeyValueRow k={uiT('ui.m.technology2')} v={tech} />}
      {version && (
        <KeyValueRow k={uiT('ui.m.version')} v={<>
          <span className="mono">{version}</span>
          {last && (
            <>
              {' · '}
              <a href="#deploys" title={uiT('ui.m.recentRolloutsPanel')} onClick={reopenDeploys}>
                {uiT('ui.m.deployed')} {tsRel(last.timeUnixNs)}
              </a>
            </>
          )}
        </>} />
      )}
      {image && image !== '—' && (
        <KeyValueRow k="Image" mono title={image} v={image.length > 60 ? '…' + image.slice(-60) : image} />
      )}
      {lastRollout && (
        <KeyValueRow k="Son deploy" v={
          <Link to={serviceHref(service, { tab: 'gitops' })}
            title={`${fmtDateTime(new Date(lastRollout.startedAt))} — GitOps sekmesinde rollout'lar`}>
            {tsRel(lastRollout.startedAt * 1e6)}
          </Link>
        } />
      )}
      {pods > 0 && <KeyValueRow k="Pods" v={pods} />}
      {hosts.length > 0 && (
        <KeyValueRow k={tl('svcprops.host')} v={<>
          {hosts.slice(0, 3).map((h, i) => (
            <span key={h}>{i > 0 && ', '}
              <EntityLink to={{ kind: 'record', rec: { type: 'host', id: `host:${h}`, name: h, clusterId: '(host)' }, opts: { range } }} className="mono">{h}</EntityLink>
            </span>
          ))}
          {hosts.length > 3 && ` +${hosts.length - 3}`}
        </>} />
      )}
      {hosts.length > 0 && rt?.os && <KeyValueRow k={tl('svcprops.os')} v={rt.os} />}
      {procText && <KeyValueRow k={tl('svcprops.process')} v={procText} />}
    </KeyValue>
    {note}
  </>);
}

// reopenDeploys — v0.10.2133: adres zaten #deploys iken tık hashchange
// üretmez; Dağıtımlar bölümü kapatılmışsa yeniden açılsın diye olay elle
// yayınlanır (Service.tsx çapa dinleyicisi aynı yoldan açar).
function reopenDeploys() {
  if (window.location.hash === '#deploys') window.dispatchEvent(new HashChangeEvent('hashchange'));
}
