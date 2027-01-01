import { t, tf, useLang } from '@/lib/i18n';
import { QueryErrorInline } from '@/components/QueryError';
import { isUnread } from '@/lib/unreadParts';
import { useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/coremetry/overlay';
import { Field, SelectField } from '@/components/coremetry/Field';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { useDownloadOpampPackage, useOpampInstall, useOpampPackageServers } from '@/lib/queries/opampInstall';
import { api } from '@/lib/api';
import { copyToClipboard } from '@/lib/clipboard';
import { count } from '@/lib/format/number';
import { tsMinute } from '@/lib/format/time';
import type { OpampAgent, OpampInstall } from '@/lib/types';
import { HealthBadge } from './AgentHealth';
import { joinState } from './agentDelivery';
import { humanize } from './shared';

// AddServerDialog — Settings → Agents → "Sunucu ekle" (mockup
// docs/frontend/mockups/windows-ajan-kurulum.html): ortam seç, paketi indir,
// sunucuda tek komut, sonra sunucu burada görünür. Paketteki token bu ekrana
// hiç gelmez: yanıt doğrudan dosyaya kaydedilir. Yalnız yönetici açar.

export const INSTALL_COMMAND = '.\\coremetry-agent.exe install';
const OTHER = '__other__';
// agentpkg.Target.Validate aynası: geçersiz ad yazılırken söylenir.
const ENV_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$/;
const FLEET_RE = /^[a-z0-9-]{1,63}$/;
const TEXT = 'text-[length:var(--fs-sm)] leading-relaxed';

interface Ready { id: string; fileName: string; scope: string; until: number }
interface Props { onClose: () => void; onOpenSetup: () => void; onOpenAgent: (uid: string) => void }

/** Paket neden hazırlanamaz; null = hazırlanabilir. */
function blocker(d: OpampInstall): { title: string; body: string; setup?: boolean } | null {
  if (!d.ready) return { title: 'Ajan tabloları henüz hazır değil.', body: 'Küme kipinde birkaç dakika sürebilir. Biraz sonra yeniden deneyin.' };
  if (!d.agentIncluded) return { title: 'Bu Coremetry kurulumunda Windows ajanının dosyası yok.', body: 'Resmi Coremetry imajıyla güncelleyin, sonra yeniden deneyin.' };
  if (!d.settings.ready) return { title: 'Önce Collector ve Coremetry adresini girin.', body: 'Paket bu adreslerle hazırlanır. Bir kez girmeniz yeterli.', setup: true };
  return null;
}

export function Notice({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className={`rounded-md border border-status-warn-border bg-status-warn-bg px-3 py-2 ${TEXT}`}>
      <b>{title}</b>
      {children && <div>{children}</div>}
    </div>
  );
}

export function AddServerDialog({ onClose, onOpenSetup, onOpenAgent }: Props) {
  const install = useOpampInstall();
  const [pkg, setPkg] = useState<Ready | null>(null);
  const d = install.data;
  const block = d ? blocker(d) : null;
  return (
    <Dialog open onOpenChange={o => { if (!o) onClose(); }}>
      <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-[560px]" aria-describedby={undefined}>
        <DialogHeader><DialogTitle>Sunucu ekle</DialogTitle></DialogHeader>
        {pkg ? <WaitStep pkg={pkg} onClose={onClose} onOpenAgent={onOpenAgent} />
          : install.isPending ? <div className={`${TEXT} text-(--text3)`}>Yükleniyor…</div>
          : !d ? (
            <>
              <div role="alert" className={`${TEXT} text-status-critical`}>Kurulum ayarı okunamadı: {humanize(install.error)}</div>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={onClose}>Kapat</Button>
                <Button type="button" disabled={install.isFetching} onClick={() => { void install.refetch(); }}>Yeniden dene</Button>
              </DialogFooter>
            </>
          ) : block ? (
            <>
              <Notice title={block.title}>{block.body}</Notice>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={onClose}>Kapat</Button>
                {block.setup
                  ? <Button type="button" onClick={onOpenSetup}>Kurulum ayarlarını aç</Button>
                  : <Button type="button" disabled={install.isFetching} onClick={() => { void install.refetch(); }}>Yeniden dene</Button>}
              </DialogFooter>
            </>
          ) : <PackageForm d={d} onClose={onClose} onReady={setPkg} />}
      </DialogContent>
    </Dialog>
  );
}

function PackageForm({ d, onClose, onReady }: { d: OpampInstall; onClose: () => void; onReady: (p: Ready) => void }) {
  const envs = useQuery({ queryKey: ['environments', ''], queryFn: () => api.environments(''), staleTime: 120_000, refetchOnWindowFocus: false, retry: false });
  const lang = useLang();
  const download = useDownloadOpampPackage();
  const [pick, setPick] = useState('');
  const [typed, setTyped] = useState('');
  const [fleet, setFleet] = useState('');
  const [days, setDays] = useState(7);
  // Bilinen ortamlar yalnız öneri: listede olmayan ad elle yazılır.
  const known = [...new Set([...d.packages.map(p => p.env), ...(envs.data?.environments ?? [])])].filter(e => ENV_RE.test(e)).sort((a, b) => a.localeCompare(b, 'tr'));
  const manual = pick === OTHER || (known.length === 0 && !envs.isPending);
  const env = (manual ? typed : pick).trim();
  const f = fleet.trim();
  const envBad = manual && env !== '' && !ENV_RE.test(env);
  const fleetBad = f !== '' && !FLEET_RE.test(f);
  const canSubmit = ENV_RE.test(env) && !fleetBad && !download.isPending;
  const submit = () => {
    if (!canSubmit) return;
    download.mutate({ env, fleet: f, days }, {
      onSuccess: r => onReady({ ...r, scope: f ? `${env} / ${f}` : env, until: Date.now() + days * 86_400_000 }),
    });
  };
  return (
    <form className="flex flex-col gap-3" onSubmit={e => { e.preventDefault(); submit(); }}>
      {known.length > 0 || envs.isPending ? (
        <SelectField label="Ortam" value={pick} disabled={download.isPending} onChange={e => setPick(e.target.value)}>
          <option value="">Seçin</option>
          {known.map(e => <option key={e} value={e}>{e}</option>)}
          <option value={OTHER}>Başka bir ortam</option>
        </SelectField>
      ) : null}
      {manual && (
        <Field label={pick === OTHER ? 'Ortamın adı' : 'Ortam'} value={typed} maxLength={63} disabled={download.isPending} onChange={e => setTyped(e.target.value)}
          hint="Bu sunucudaki servislerin kullandığı ortam adı, ör. prep." error={envBad ? 'Harf, rakam, nokta, alt çizgi ve tire kullanın.' : undefined} />
      )}
      {isUnread(envs) && <QueryErrorInline text={tf('readErr.short', lang, { name: t('unread.envList', lang) })} onRetry={() => { void envs.refetch(); }} />}
      <Field label="Grup" value={fleet} maxLength={63} disabled={download.isPending} onChange={e => setFleet(e.target.value)}
        hint="İsteğe bağlı. Aynı gruptaki sunuculara birlikte ayar yayınlayabilirsiniz."
        error={fleetBad ? 'Yalnız küçük harf, rakam ve tire kullanın.' : undefined} />
      <SelectField label="Paket geçerliliği" value={String(days)} disabled={download.isPending} onChange={e => setDays(Number(e.target.value))}>
        <option value="7">7 gün</option>
        <option value="1">1 gün</option>
        <option value="30">30 gün</option>
      </SelectField>
      <span className={`${TEXT} text-(--text2)`}>
        Aynı paketi istediğiniz kadar sunucuda kullanabilirsiniz. Paket sunucu ekleme yetkisi taşır; yetkisiz kişilerle paylaşmayın.
      </span>
      {d.listener === 'off' && <Notice title="Coremetry şu anda ajan bağlantısı kabul etmiyor.">COREMETRY_OPAMP_ENABLED=true ayarlanana dek sunucular bağlanamaz.</Notice>}
      {download.isError && <div role="alert" className={`${TEXT} text-status-critical`}>Paket indirilemedi: {humanize(download.error)}</div>}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>Vazgeç</Button>
        <Button type="submit" disabled={!canSubmit} loading={download.isPending}>Paketi indir</Button>
      </DialogFooter>
    </form>
  );
}

function Step({ n, done, title, children }: { n: number; done: boolean; title: string; children: ReactNode }) {
  return (
    <li className="flex gap-3">
      <span aria-hidden="true" className={`flex size-6 shrink-0 items-center justify-center rounded-full border text-[length:var(--fs-xs)] ${done ? 'border-status-ok-border bg-status-ok-bg text-status-ok' : 'border-(--border) text-(--text2)'}`}>{done ? '✓' : n}</span>
      <div className={`flex min-w-0 flex-1 flex-col gap-1 ${TEXT}`}><b>{title}</b>{children}</div>
    </li>
  );
}

function WaitStep({ pkg, onClose, onOpenAgent }: { pkg: Ready; onClose: () => void; onOpenAgent: (uid: string) => void }) {
  const q = useOpampPackageServers(pkg.id);
  const [copyOk, setCopyOk] = useState<boolean | null>(null);
  const servers = q.data?.items ?? [];
  const total = q.data?.total ?? 0;
  const joined = total > 0;

  return (
    <>
      <ol className="m-0 flex list-none flex-col gap-4 p-0">
        <Step n={1} done title="Paket indi">
          <span className="text-(--text2)"><span className="font-mono [overflow-wrap:anywhere]">{pkg.fileName}</span> · {pkg.scope} · {tsMinute(pkg.until * 1e6)} tarihine kadar geçerli</span>
        </Step>
        <Step n={2} done={joined} title="Sunucuda paketi açın, yönetici olarak açılmış komut penceresinde çalıştırın">
          <div className="flex items-center gap-2">
            <code className="min-w-0 flex-1 rounded-sm bg-(--bg2) px-2 py-1 font-mono [overflow-wrap:anywhere]" data-testid="install-command">{INSTALL_COMMAND}</code>
            <Button type="button" variant="outline" size="sm" onClick={async () => { setCopyOk(await copyToClipboard(INSTALL_COMMAND)); }}>
              {copyOk ? 'Kopyalandı' : 'Kopyala'}
            </Button>
          </div>
          {copyOk === false && <span role="alert" className="text-status-critical">Kopyalanamadı; komutu elle seçip kopyalayın.</span>}
          <span className="text-(--text3)">Sunucuya başka bir şey kurulmaz. IIS varsa hangi uygulama havuzlarının izleneceği sorulur.</span>
        </Step>
        <Step n={3} done={joined} title={joined ? `${count(total, 'tr')} sunucu bağlandı` : pkg.id ? 'Sunucu bekleniyor' : 'Sunucu listede görünecek'}>
          <div role="status" className="flex flex-col gap-1">
            {joined ? (
              <ul className="m-0 flex list-none flex-col gap-1 p-0" data-testid="joined-servers">
                {servers.map(a => <JoinedServer key={a.uid} a={a} onOpen={() => onOpenAgent(a.uid)} />)}
              </ul>
            ) : (
              <span className="text-(--text2)">
                Kurulumdan sonra yaklaşık bir dakika içinde {pkg.id ? 'burada' : 'Ajanlar listesinde'} görünür. Bu pencereyi kapatabilirsiniz; sunucu listeye de eklenir.
                Daha önce eklenmiş bir sunucu burada görünmez, listede aynı sunucu olarak kalır.
              </span>
            )}
            {total > servers.length && <span className="text-(--text3)">ve {count(total - servers.length, 'tr')} sunucu daha</span>}
          </div>
          {q.isError && <span role="alert" className="text-status-critical">Sunucular okunamadı: {humanize(q.error)} Yeniden deneniyor.</span>}
          {q.data?.listener === 'off' && !joined && <Notice title="Coremetry şu anda ajan bağlantısı kabul etmiyor.">COREMETRY_OPAMP_ENABLED=true ayarlanana dek sunucular bağlanamaz.</Notice>}
        </Step>
      </ol>
      <DialogFooter>
        <Button type="button" variant={joined ? 'default' : 'outline'} onClick={onClose}>{joined ? 'Bitti' : 'Kapat'}</Button>
      </DialogFooter>
    </>
  );
}

function JoinedServer({ a, onOpen }: { a: OpampAgent; onOpen: () => void }) {
  const s = joinState(a);
  return (
    <li className="flex flex-wrap items-center gap-2">
      <span className="min-w-0 truncate font-mono" title={a.host || a.uid}>{a.host || a.uid}</span>
      {s ? <StatusBadge status={s.status} dot>{s.label}</StatusBadge> : <HealthBadge h={a.health} />}
      {!s && <Button type="button" variant="link" size="sm" onClick={onOpen}>{a.health === 'no_data' ? 'Ne yapmalı?' : 'Ayrıntı'}</Button>}
    </li>
  );
}
