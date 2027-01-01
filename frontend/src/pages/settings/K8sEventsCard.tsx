// K8sEventsCard — Kubernetes olaylarının anahtarı ve cluster başına okuma durumu.
// Yazma yalnız admin (audit: settings.k8s_events.update). Saklama burada GÖSTERİLİR,
// düzenleme yeri Data retention sekmesi. Değişikliğin sonucu beklenirken 10 s'de, yoksa
// 30 s'de bir okunur; gizli sekmede durur (React Query varsayılanı).
import { useState } from 'react';
import { Link } from 'react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { CheckboxField } from '@/components/coremetry/Field';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { useConfirm } from '@/components/coremetry/Confirm';
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { uiT } from '@/lib/i18n';
import { FlashBox, SettingsLoadError, humanize } from './shared';
import { K8S_EVENTS_KEY as KEY, k8sEventsCluster, k8sEventsKeep, k8sEventsPollMs, k8sEventsState, k8sEventsWarnings } from './k8sEventsText';

const BODY = 'text-[length:var(--fs-sm)] leading-relaxed';

export function K8sEventsCard({ isAdmin }: { isAdmin: boolean }) {
  const qc = useQueryClient();
  const confirm = useConfirm();
  const q = useQuery({ queryKey: KEY, queryFn: () => api.k8sEventsSettings(), retry: false, staleTime: 0,
    refetchInterval: x => k8sEventsPollMs(x.state.data) });
  const [busy, setBusy] = useState(false);
  const [flash, setFlash] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const s = q.data;
  if (!s) return q.isError ? <SettingsLoadError error={humanize(q.error)} onRetry={() => { void q.refetch(); }} /> : <Spinner />;

  const keep = k8sEventsKeep(s);

  const toggle = async (enabled: boolean) => {
    if (!await confirm({
      title: uiT(enabled ? 'ui.m.k8sEvOnTitle' : 'ui.m.k8sEvOffTitle'),
      confirmLabel: uiT(enabled ? 'ui.m.k8sEvOn' : 'ui.m.k8sEvOff'),
      body: keep === null ? uiT(enabled ? 'ui.m.k8sEvOnBodyNoKeep' : 'ui.m.k8sEvOffBodyNoKeep')
        : uiT(enabled ? 'ui.m.k8sEvOnBody' : 'ui.m.k8sEvOffBody', { a: keep }),
    })) return;
    setBusy(true); setFlash(null);
    try {
      const next = await api.putK8sEventsSettings(enabled);
      await qc.cancelQueries({ queryKey: KEY }); // yolda olan eski okuma yeni durumu ezmesin
      qc.setQueryData(KEY, next);
      setFlash({ kind: 'ok', text: uiT(enabled ? 'ui.m.k8sEvTurnedOn' : 'ui.m.k8sEvTurnedOff') });
    } catch (e) {
      setFlash({ kind: 'err', text: uiT('ui.m.k8sEvSaveFailed', { a: humanize(e) }) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="card-static mt-4 flex flex-col gap-3" data-testid="k8s-events-card" aria-label={uiT('ui.m.k8sEvTitle')}>
      <h3 className="m-0 text-[length:var(--fs-md)] font-semibold">{uiT('ui.m.k8sEvTitle')}</h3>
      <CheckboxField label={uiT('ui.m.k8sEvEnable')} checked={s.settings.enabled} disabled={!isAdmin || busy}
        onCheckedChange={v => { void toggle(v); }} hint={uiT('ui.m.k8sEvHint')} />
      <div className={BODY} data-testid="k8s-events-state">{k8sEventsState(s)}</div>
      {q.isError && <div className={`${BODY} text-(--warn)`}>{uiT('ui.m.k8sEvRefreshFailed', { a: humanize(q.error) })}</div>}
      {k8sEventsWarnings(s).map(w => (
        <div key={w.text} className={`${BODY} ${w.lost ? 'text-(--err)' : 'text-(--warn)'}`}>{w.text}</div>
      ))}
      <KeyValue items={[
        { k: uiT('ui.m.k8sEvRetention'), v: <>{keep === null ? uiT('ui.m.k8sEvKeepUnread') : s.retention.isDefault ? uiT('ui.m.k8sEvDefault', { a: keep }) : keep}
          {isAdmin && <> · <Link to="/settings/retention">{uiT('ui.m.k8sEvChange')}</Link></>}</> },
        ...s.clusters.map(c => {
          const r = k8sEventsCluster(s, c);
          return { k: c.name, v: <><span className={r.bad ? 'text-(--err)' : undefined}>{r.state}</span>{r.stats && ` · ${r.stats}`}</> };
        }),
      ]} />
      <div className={`${BODY} text-(--text2)`}>{uiT('ui.m.k8sEvSetup')} <code>docs/operator/openshift-api.md</code></div>
      <div><Button variant="outline" size="sm" onClick={() => { void q.refetch(); }}>{uiT('ui.m.k8sEvRefresh')}</Button></div>
      {flash && <FlashBox kind={flash.kind}>{flash.text}</FlashBox>}
    </section>
  );
}
