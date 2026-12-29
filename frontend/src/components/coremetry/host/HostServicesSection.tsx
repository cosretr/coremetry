// HostServicesSection — bir sunucunun Windows servisleri (operatör 2026-12-28).
// Kapalıyken yalnız çalışmayanlar: onlarca çalışan servis sayfayı doldurmaz,
// sayısı başlıkta ve düğmede durur. Verisi gelmeyen sunucuda bölüm çizilmez.
import { useMemo, useState, type ReactNode } from 'react';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { durationSec } from '@/lib/format/duration';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { Button } from '@/components/ui/Button';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { windowsServiceWhy } from '@/lib/windowsService';
import type { HostService } from '@/lib/types';

const ORDER: readonly HostService['state'][] = ['failed', 'stopped', 'changing', 'paused', 'running'];

const cols = (lang: Lang): ColumnDef<HostService>[] => [
  { id: 'name', label: t('hostsrv.wsvc.col.name', lang), sortValue: s => s.display.toLowerCase(), naturalDir: 'asc', flex: true, minWidth: 240 },
  { id: 'state', label: t('hoststack.col.state', lang), sortValue: s => (s.alarming ? -1 : ORDER.indexOf(s.state)), naturalDir: 'asc', width: 180, keepWidth: true,
    tone: s => (s.alarming ? 'err' : s.state === 'failed' ? 'warn' : undefined) },
  { id: 'why', label: t('hostsrv.wsvc.col.why', lang), sortValue: s => s.exitCode ?? '', naturalDir: 'asc', width: 300 },
  { id: 'since', label: t('hoststack.col.since', lang), sortValue: s => s.sinceSec ?? -1, numeric: true, width: 130 },
  { id: 'start', label: t('hostsrv.wsvc.col.start', lang), sortValue: s => (s.auto ? 0 : 1), naturalDir: 'asc', width: 120, keepWidth: true },
];

function cell(s: HostService, id: string, lang: Lang): ReactNode {
  switch (id) {
    case 'state': return t(`hostsrv.wsvc.${s.state}`, lang);
    case 'why': return windowsServiceWhy(s.exitCode, lang);
    case 'since': return s.state === 'failed' ? durationSec(s.sinceSec ?? 0, lang) : '';
    case 'start': return t(s.auto ? 'hostsrv.wsvc.auto' : 'hostsrv.wsvc.manual', lang);
    default: return s.display === s.name ? s.display : <>{s.display} <span className="cell-faint mono">{s.name}</span></>;
  }
}

export function HostServicesSection({ services, failed }: { services: HostService[] | undefined; failed: boolean }) {
  const lang = useLang();
  const [all, setAll] = useState(false);
  const columns = useMemo(() => cols(lang), [lang]);
  if (failed) return <div className="pod-cap" data-testid="host-win-services-failed">{t('hostsrv.wsvc.failedRead', lang)}</div>;
  if (!services?.length) return null;
  const n = (state: HostService['state']) => services.filter(s => s.state === state).length;
  const running = n('running');
  const idle = services.filter(s => s.state !== 'running');
  const rows = all ? services : idle;
  const meta = tf(n('failed') > 0 ? 'hostsrv.wsvc.metaFailed' : 'hostsrv.wsvc.meta', lang,
    { failed: count(n('failed'), lang), running: count(running, lang), stopped: count(n('stopped'), lang) });
  return (
    <div className="pod-sec" data-testid="host-win-services">
      <SectionHead id="host-win-services" title={t('hostsrv.wsvc', lang)} meta={meta} badges={<HelpTip text={t('hostsrv.wsvc.hint', lang)} />} />
      {rows.length === 0 ? <div className="pod-cap">{t('hostsrv.wsvc.allRun', lang)}</div> : (
        <div className="table-wrap">
          <DataTable<HostService> storageKey="host-page-win-services" columns={columns} rows={rows} contentVisibility
            sort={{ initial: { id: 'state', dir: 'asc' } }} getRowKey={s => s.name} ariaLabel={t('hostsrv.wsvc', lang)}
            state={{ kind: 'empty' }} renderCell={(s, c) => cell(s, c.id, lang)} />
        </div>
      )}
      {running > 0 && (
        <Button size="sm" variant="secondary" className="mt-2" onClick={() => setAll(v => !v)}>
          {all ? t('hostsrv.wsvc.showFew', lang) : tf('hostsrv.wsvc.showAll', lang, { n: count(running, lang) })}
        </Button>
      )}
    </div>
  );
}
