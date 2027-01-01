// KubeApiSection — cluster kaydının "OpenShift API" bölümü: Kubernetes olayları
// API sunucusundan salt okunur belirteçle okunur. Adres üstteki listenin ilk
// satırıdır. Secret sözleşmesi Thanos token'ıyla aynı; ek olarak saklı token
// açıkça silinir ve yalnız girildiği adrese gider (sunucu uygular, form söyler).
import { useState } from 'react';
import { Button } from '@/components/shadcn/button';
import { CheckboxField, Field, TextareaField } from '@/components/coremetry/Field';
import { api } from '@/lib/api';
import { uiT } from '@/lib/i18n';
import type { ClusterKubeApiTestInput, ClusterKubeApiTestResult } from '@/lib/types';
import { kubeAccessLines, kubeApiAddress, kubeApiNeedsHttps, kubeTestFailure, type KubeApiFields, type KubeLine } from './kubeApiFields';

const NOTE = 'text-[length:var(--fs-sm)] leading-relaxed';

export function KubeApiSection({ clusterId, apiServerUrls, value: v, onChange }: {
  clusterId: string;
  apiServerUrls: string;
  value: KubeApiFields;
  onChange(p: Partial<KubeApiFields>): void;
}) {
  const [test, setTest] = useState<{ sig: string; busy?: boolean; lines: KubeLine[] } | null>(null);
  const address = kubeApiAddress(apiServerUrls);
  // Referans doluysa sunucu onu kullanır: token yeniden istenmez.
  const moved = v.kubeApiHasToken && !v.kubeApiClearToken && !v.kubeApiToken.trim()
    && !v.kubeApiTokenRef.trim() && address !== v.savedKubeApiAddress;
  const input: ClusterKubeApiTestInput = {
    // Silinecek saklı token denemede de kullanılmaz: id gitmezse sunucu onu bulamaz.
    id: v.kubeApiClearToken ? '' : clusterId,
    url: address, token: v.kubeApiToken, tokenRef: v.kubeApiTokenRef.trim(),
    caCert: v.kubeApiCaCert, insecure: v.kubeApiInsecure,
  };
  // Sonuç yalnız denenen değerler için geçerli: alan değişince kaybolur.
  const sig = JSON.stringify(input);
  const shown = test?.sig === sig ? test : null;

  const noToken = !v.kubeApiToken.trim() && !v.kubeApiTokenRef.trim() && !(v.kubeApiHasToken && !v.kubeApiClearToken);

  const run = async () => {
    // Sunucunun kesin reddedeceği deneme gönderilmez; neden arayüz dilinde yazılır.
    if (moved || noToken) {
      setTest({ sig, lines: [{ text: uiT(moved ? 'ui.m.kubeApiMoved' : 'ui.m.kubeApiNeedToken'), ok: false }] });
      return;
    }
    setTest({ sig, busy: true, lines: [] });
    let lines: KubeLine[];
    try {
      const res: ClusterKubeApiTestResult = await api.clusterKubeApiTest(input);
      lines = kubeAccessLines(res);
    } catch (err) {
      lines = [kubeTestFailure(err)];
    }
    setTest(t => (t?.sig === sig ? { sig, lines } : t));
  };

  return (
    <section data-testid="kube-api" aria-label="OpenShift API" className="mt-1 flex flex-col gap-2.5 border-t border-(--divider) pt-3">
      <div className="flex flex-wrap items-baseline gap-2">
        <h3 className="m-0 text-[length:var(--fs-sm)] font-semibold text-(--text)">OpenShift API</h3>
        <span className="text-[length:var(--fs-xs)] text-(--text3)">{uiT('ui.m.kubeApiIntro')}</span>
      </div>
      <CheckboxField label={uiT('ui.m.kubeApiEnable')} checked={v.kubeApiEnabled} disabled={!v.kubeApiKnown}
        onCheckedChange={on => onChange({ kubeApiEnabled: on })}
        hint={!v.kubeApiKnown ? uiT('ui.m.kubeApiOldPod') : address ? uiT('ui.m.kubeApiAddress', { a: address }) : uiT('ui.m.kubeApiNoAddress')} />
      {(v.kubeApiEnabled || v.kubeApiHasToken || v.kubeApiTokenRef !== '') && <>
        <div className="flex flex-wrap items-start gap-2.5">
          <Field className="min-w-[200px] flex-1" label={uiT('ui.m.kubeApiToken')} type="password" autoComplete="new-password"
            value={v.kubeApiToken}
            labelAside={v.kubeApiHasToken && !v.kubeApiClearToken
              ? <span className="text-[length:var(--fs-sm)] text-(--text3)">· {uiT('ui.m.kubeApiStored')}</span> : undefined}
            onChange={e => onChange({ kubeApiToken: e.target.value })}
            placeholder={v.kubeApiHasToken && !v.kubeApiClearToken ? uiT('ui.m.kubeApiKeepStored') : uiT('ui.m.kubeApiPasteToken')}
            error={moved ? uiT('ui.m.kubeApiMoved') : undefined}
            hint={v.kubeApiClearToken ? uiT('ui.m.kubeApiWillClear') : undefined} />
          <Field className="min-w-[200px] flex-1" label={uiT('ui.m.orATokenReference')} value={v.kubeApiTokenRef}
            onChange={e => onChange({ kubeApiTokenRef: e.target.value })}
            placeholder="env:COREMETRY_KUBE_TOKEN_PROD  ·  file:/var/run/secrets/kube/token"
            autoComplete="off" spellCheck={false}
            error={v.kubeApiTokenError || undefined}
            hint={v.kubeApiTokenResolved ? uiT('ui.m.resolved2') : uiT('ui.m.envHelmExtraenvExistingsecretFileMounted')} />
        </div>
        <TextareaField label={uiT('ui.m.kubeApiCa')} rows={3} value={v.kubeApiCaCert} controlClassName="font-mono"
          onChange={e => onChange({ kubeApiCaCert: e.target.value })}
          placeholder="-----BEGIN CERTIFICATE-----" autoComplete="off" spellCheck={false}
          hint={uiT('ui.m.kubeApiCaHint')} />
        <CheckboxField label={uiT('ui.m.kubeApiInsecure')} checked={v.kubeApiInsecure}
          onCheckedChange={on => onChange({ kubeApiInsecure: on })} />
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" loading={shown?.busy} disabled={!address || kubeApiNeedsHttps(v, apiServerUrls)} onClick={() => { void run(); }}>
            {uiT('ui.m.kubeApiTest')}
          </Button>
          {v.kubeApiHasToken && (
            <Button variant="ghost" size="sm" onClick={() => onChange({ kubeApiClearToken: !v.kubeApiClearToken })}>
              {v.kubeApiClearToken ? uiT('ui.m.kubeApiKeepToken') : uiT('ui.m.kubeApiClearToken')}
            </Button>
          )}
        </div>
      </>}
      <div role="status" className={NOTE}>
        {shown?.lines.map(l => <div key={l.text} className={l.ok ? 'text-status-ok' : 'text-status-critical'}>{l.text}</div>)}
      </div>
    </section>
  );
}
