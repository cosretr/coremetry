// coremetry/ServiceHealthcheck — v0.10.2039 (servis sağlık kontrolü, dilim 1;
// spec docs/plans/spec-service-healthcheck-runbook.md).
//
// Önce tek düz cümle, altında 4 sütunlu kontrol listesi: Kontrol · Durum ·
// Ne görüldü · Nereye bakmalı. Renk YALNIZ sapan satırda (Dikkat / Sorun);
// "Ölçülemedi" gri ve nedenini yazar — asla "İyi" gibi çizilmez. Teknik kanıt
// (PromQL / SQL) kapalı ayrıntıda.
//
// Tablo kararı (/frontend-design-system §5, CLAUDE.md "dört tablo türü"):
// statik shadcn Table — kontrol listesi sabit ve sıralı (katalog sırası, en çok
// ~20 satır: 5 servis kontrolü + cluster başına 3), sıralanmaz, satır
// tıklanmaz (bağlantı yalnız son sütunda). useDataTable'ın sıralama/genişlik
// kaydı bu listeye anlam katmaz.
//
// Yük: istek YALNIZ panel açıkken (useServiceHealthcheck enabled); sayfa
// açılışına eklenmez. "Yeniden çalıştır" sunucunun 60 sn önbelleğini AŞMAZ —
// art arda tıklama kaynakları yeniden dövmez; ölçüm saati yazılır.
import { readErrorMessage } from '@/lib/readError';
import { Link } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/shadcn/table';
import { DetailSheet, useSheetParam } from '@/components/coremetry/DetailSheet';
import { Spinner, Empty } from '@/components/Spinner';
import { ServicePicker } from '@/components/ServicePicker';
import { useServiceHealthcheck } from '@/lib/queries';
import { cn } from '@/lib/cn';
import { fmtClock, fmtFixed } from '@/lib/utils';
import type { HealthcheckResult, HealthcheckRow, HealthcheckState } from '@/lib/types';
import { t, useLang, tf, uiT } from '@/lib/i18n';
import { langStrings } from '@/lib/langStrings';

/** Durum etiketi (arayüz dilinde; renk değil metin taşır). 2026-12-19 (audit S6, D2 a):
 *  CoSRE HÜKÜM sözcükleri (Go healthverdict.Label*; sohbet healthcheckStateTR). */
export const HC_STATE_LABEL: Readonly<Record<HealthcheckState, string>> = langStrings({
  ok: 'ui.g.hc.ok', warn: 'ui.g.hc.warn', crit: 'ui.g.hc.crit', unknown: 'ui.g.hc.unknown',
});

/** SAF: durum → hücre sınıfı. İyi nötr; yalnız sapma renkli; Ölçülemedi gri. */
export function hcStateClass(s: HealthcheckState): string {
  switch (s) {
    case 'crit': return 'text-(--err) font-medium';
    case 'warn': return 'text-(--warn) font-medium';
    case 'unknown': return 'text-(--text3)';
    default: return '';
  }
}

function rowTitle(r: HealthcheckRow): string {
  // " · " ayırıcı: datasource öznesi zaten "ORDERS_DS (cluster-a)" biçiminde.
  return r.subject ? `${r.title} · ${r.subject}` : r.title;
}

/** Sonucun gövdesi — cümle + tablo + kapalı kanıt. Servis sayfası, /runbooks
 *  ve sohbet aynı görünümü kullanır. */
export function HealthcheckResultView({ data }: { data: HealthcheckResult }) {
  const lang = useLang();
  const evid = data.rows.filter(r => r.evidence);
  const at = fmtClock(data.measuredAt);
  return (
    <div className="flex flex-col gap-3">
      <p className={cn('m-0 text-[length:var(--fs-md)]', data.verdict === 'crit' && 'text-(--err)')}>{data.sentence}</p>
      <div className="field-hint m-0">
        {tf('ui.f.hcMeta', lang, { w: data.window, a: at, s: fmtFixed(data.durationMs / 1000, 1) })}
        {data.env ? ` · ${tf('ui.f.hcEnv', lang, { v: data.env })}` : ''}
        {data.partial ? ` · ${t('ui.f.hcPartial', lang)}` : ''}
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('ui.f.hcCheck', lang)}</TableHead><TableHead>{t('ui.f.hcState', lang)}</TableHead>
            <TableHead>{t('ui.t.whatWasSeen', lang)}</TableHead><TableHead>{t('ui.t.whereLook', lang)}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {data.rows.map((r, i) => (
            <TableRow key={`${r.check}:${r.subject ?? ''}:${i}`} data-state-hc={r.state}>
              <TableCell>{rowTitle(r)}</TableCell>
              <TableCell className={hcStateClass(r.state)}>{HC_STATE_LABEL[r.state]}</TableCell>
              <TableCell className="whitespace-normal [overflow-wrap:anywhere]">{r.seen}</TableCell>
              <TableCell>{r.link ? <Link to={r.link}>{r.linkLabel || t('exploreP.dims.open', lang)}</Link> : <span className="text-(--text3)">—</span>}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {data.notApplicable && data.notApplicable.length > 0 && (
        <div className="field-hint m-0">{t('ui.f.hcNa', lang)} {data.notApplicable.join(', ')}</div>
      )}
      {evid.length > 0 && (
        <details>
          <summary className="field-hint cursor-pointer">{t('ui.t.technicalEvidenceQueriesThat', lang)}</summary>
          {evid.map((r, i) => (
            <div key={i} className="mt-2">
              <div className="field-hint">{rowTitle(r)}</div>
              <pre className="m-0 font-mono text-[length:var(--fs-xs)] whitespace-pre-wrap [overflow-wrap:anywhere]">{r.evidence}</pre>
            </div>
          ))}
        </details>
      )}
    </div>
  );
}

/** Koşu + durumlar. `active` false iken istek atılmaz. */
export function ServiceHealthcheckPanel({ service, env = '', window = '15m', active = true }: {
  service: string; env?: string; window?: string; active?: boolean;
}) {
  const lang = useLang();
  const q = useServiceHealthcheck(service, env, window, active);
  if (q.isPending || (q.isFetching && !q.data)) {
    return <Spinner label={t('ui.t.healthCheckRunning', lang)} hint={t('ui.t.readingPodClusterService', lang)} />;
  }
  if (q.isError) {
    return (
      <Empty icon="!" title={t('ui.t.healthCheckCouldNot', lang)}
        action={<Button variant="secondary" size="sm" onClick={() => void q.refetch()}>{t('mxTile.retry', lang)}</Button>}>
        {readErrorMessage(q.error, lang, true, true)}
      </Empty>
    );
  }
  if (!q.data || q.data.rows.length === 0) {
    return <Empty icon="—" title={t('ui.t.noCheckResult', lang)}>{t('ui.t.serverReturnedEmptyResult', lang)}</Empty>;
  }
  return (
    <div className="flex flex-col gap-3">
      <HealthcheckResultView data={q.data} />
      <div>
        <Button variant="secondary" size="sm" loading={q.isFetching} onClick={() => void q.refetch()}>{t('ui.t.runAgain', lang)}</Button>
      </div>
    </div>
  );
}

/** v0.10.2047 — /runbooks'un yerleşik satırı (kayıt değil; tablonun başında,
 *  sıralanmaz). Sütunlar sayfanın RUNBOOK_COLS sırasıyla: başlık · adım ·
 *  açık · etiket · güncelleme · eylem. Seçici sunucu aramalı (ServicePicker). */
export function HealthcheckRunbookRow({ value, onChange, onRun }: {
  value: string; onChange: (v: string) => void; onRun: (svc: string) => void;
}) {
  const lang = useLang();
  return (
    <tr data-builtin="healthcheck">
      <td>
        <span className="font-semibold">{t('ui.t.serviceHealthCheck', lang)}</span>{' '}
        <span className="badge b-gray">{t('ui.t.built', lang)}</span>
        <div className="field-hint">{t('ui.t.readOnlyCheckPod', lang)}</div>
      </td>
      <td className="num">13</td>
      <td><span className="badge b-gray">{uiT('ui.m.on')}</span></td>
      <td><span className="badge b-gray">{t('ui.t.built2', lang)}</span></td>
      <td className="cell-faint">—</td>
      <td>
        <div className="cell-actions end">
          <ServicePicker value={value} onChange={onChange} width={150} placeholder={t('ui.t.chooseService', lang)}
            onEnter={v => onRun(v ?? value)} />
          <Button size="sm" disabled={!value.trim()} onClick={() => onRun(value)}>{t('ui.t.run', lang)}</Button>
        </div>
      </td>
    </tr>
  );
}

/** v0.10.2047 — /runbooks'ta sayfa içi sonuç bölümü. */
export function HealthcheckRunbookResult({ service }: { service: string }) {
  const lang = useLang();
  return (
    <section className="mt-4 flex flex-col gap-2" aria-label={t('ui.t.serviceHealthCheckResult', lang)}>
      <h2 className="m-0 text-[length:var(--fs-lg)]">{HEALTHCHECK_LABEL} · {service}</h2>
      <ServiceHealthcheckPanel service={service} />
    </section>
  );
}

export const HEALTHCHECK_LABEL = 'Healthcheck';

/** Servis sayfası düğmesi + çekmece. Açık durum URL'de (`?hc=1`). */
export function ServiceHealthcheckButton({ service, env }: { service: string; env?: string }) {
  const lang = useLang();
  const [hc, setHc] = useSheetParam('hc');
  const open = hc !== null;
  return (
    <>
      <Button variant="secondary" size="sm" onClick={() => setHc('1')}
        title={t('ui.t.readOnlyCheckPod2', lang)}>
        {/* Operatör 2026-11-28: "sağlık kontrolü demeyelim, healthcheck diyelim" — iki dilde aynı. */}
        {HEALTHCHECK_LABEL}
      </Button>
      {open && (
        <DetailSheet open onOpenChange={o => { if (!o) setHc(null); }} width={760}
          resizeKey="coremetry-healthcheck-drawer-w" title={`${HEALTHCHECK_LABEL} · ${service}`}
          ariaLabel={t('ui.t.serviceHealthCheck', lang)}>
          <ServiceHealthcheckPanel service={service} env={env} />
        </DetailSheet>
      )}
    </>
  );
}
