import { useRef, useState, type ReactNode } from 'react';
import { uiT } from '@/lib/i18n';
import { Button } from '@/components/shadcn/button';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { Field, TextareaField } from '@/components/coremetry/Field';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { useConfirm } from '@/components/coremetry/Confirm';
import { useOpampInstall, usePutOpampInstall, useRevokeOpampPackage } from '@/lib/queries/opampInstall';
import { count } from '@/lib/format/number';
import { tsCompact, tsMinute } from '@/lib/format/time';
import type { OpampInstall, OpampInstallInput, OpampInstallSettings, OpampPackage } from '@/lib/types';
import { FlashBox, humanize } from './shared';

// AgentInstall — Settings → Agents → Kurulum: paketlere yazılan adresler ve
// indirilen paketler. Yalnız yönetici. Buradaki değişiklik kurulu sunucuları
// etkilemez. Sertifikanın içeriği geri okunmaz; yalnız adı ve bitişi görünür.

const msToNs = (ms: number) => ms * 1e6;
const TEXT = 'text-[length:var(--fs-sm)] leading-relaxed';
const CERT_MAX = 256 << 10;

type PackageState = 'valid' | 'expired' | 'revoked';
const packageState = (p: OpampPackage): PackageState => (p.revoked ? 'revoked' : p.expiresAt <= Date.now() ? 'expired' : 'valid');
const scopeOf = (p: OpampPackage) => (p.fleet ? `${p.env} / ${p.fleet}` : p.env);

const COLS: ColumnDef<OpampPackage>[] = [
  { id: 'scope', label: 'Ortam / grup', flex: true, minWidth: 130, sortValue: scopeOf, naturalDir: 'asc', priority: 1 },
  { id: 'createdBy', label: 'İndiren', width: 190, minWidth: 110, sortValue: p => p.createdBy, naturalDir: 'asc', priority: 3, tone: () => 'muted' },
  { id: 'createdAt', label: 'İndirme', width: 140, minWidth: 110, sortValue: p => p.createdAt, priority: 3, tone: () => 'muted' },
  { id: 'expiresAt', label: 'Bitiş', width: 140, minWidth: 110, sortValue: p => p.expiresAt, priority: 2, tone: () => 'muted' },
  { id: 'servers', label: 'Eklenen sunucu', width: 130, minWidth: 110, numeric: true, sortValue: p => p.servers, priority: 1 },
  { id: 'state', label: 'Durum', width: 120, minWidth: 104, sortValue: p => ({ valid: 0, expired: 1, revoked: 2 })[packageState(p)], naturalDir: 'asc', priority: 1 },
  { id: 'actions', label: 'Eylemler', kind: 'actions', width: 100, minWidth: 100 },
];

export function InstallSection() {
  const q = useOpampInstall();
  return (
    <>
      <PackagesTable data={q.data} pending={q.isPending} error={q.error} onRetry={() => { void q.refetch(); }} />
      {/* Ayar okunmadan form çizilmez: boş form kayıtlı adresin üstüne yazılabilirdi. */}
      {q.data && <AddressForm saved={q.data.settings} />}
    </>
  );
}

function PackagesTable({ data, pending, error, onRetry }: { data?: OpampInstall; pending: boolean; error: unknown; onRetry: () => void }) {
  const confirm = useConfirm();
  const revoke = useRevokeOpampPackage();
  const state: DataTableStateInput<OpampPackage> =
    pending ? { kind: 'loading' }
    : !data ? { kind: 'error', message: `Kurulum ayarı okunamadı: ${humanize(error)}`, onRetry }
    : !data.ready ? { kind: 'empty', message: 'Ajan tabloları henüz hazır değil (küme kipinde birkaç dakika sürebilir).' }
    : { kind: 'empty', message: 'Henüz paket indirilmedi. "Sunucu ekle" ile başlayın.' };

  const doRevoke = async (p: OpampPackage) => {
    if (!await confirm({
      title: 'Paket iptal edilsin mi?', danger: true, confirmLabel: 'Paketi iptal et',
      body: <><b>{scopeOf(p)}</b> paketiyle artık yeni sunucu eklenemez. Eklenmiş {count(p.servers, 'tr')} sunucu bağlı kalır. İptal geri alınamaz.</>,
    })) return;
    revoke.mutate(p.id);
  };

  const cell = (p: OpampPackage, col: ColumnDef<OpampPackage>): ReactNode => {
    const st = packageState(p);
    switch (col.id) {
      case 'scope': return <span className="dt-trunc" title={scopeOf(p)}>{scopeOf(p)}</span>;
      case 'createdBy': return <span className="dt-trunc" title={p.createdBy}>{p.createdBy}</span>;
      case 'createdAt': return <span title={tsMinute(msToNs(p.createdAt))}>{tsCompact(msToNs(p.createdAt))}</span>;
      case 'expiresAt': return <span title={tsMinute(msToNs(p.expiresAt))}>{tsCompact(msToNs(p.expiresAt))}</span>;
      case 'servers': return count(p.servers, 'tr');
      case 'state': return st === 'valid' ? <StatusBadge status="ok">Geçerli</StatusBadge>
        : <StatusBadge status="unknown">{st === 'expired' ? 'Süresi doldu' : 'İptal edildi'}</StatusBadge>;
      case 'actions': return st === 'valid' && (
        <Button variant="ghost-danger" size="sm" disabled={revoke.isPending} onClick={() => { void doRevoke(p); }}>İptal et</Button>
      );
      default: return null;
    }
  };

  return (
    <section className="flex flex-col gap-2" aria-label="Kurulum paketleri">
      <h4 className="m-0 text-[length:var(--fs-sm)] font-semibold">Kurulum paketleri</h4>
      {data?.ready && !data.agentIncluded && (
        <div role="status" className={`${TEXT} text-status-warn`}>Bu Coremetry kurulumunda Windows ajanının dosyası yok; paket indirilemez. Resmi Coremetry imajıyla güncelleyin.</div>
      )}
      <div className="table-wrap">
        <DataTable<OpampPackage> storageKey="settings.agents.packages" columns={COLS} rows={data?.packages ?? []}
          ariaLabel="Kurulum paketleri" getRowKey={p => p.id} renderCell={cell} state={state}
          sort={{ initial: { id: 'createdAt', dir: 'desc' } }} />
      </div>
      {revoke.isError && <div role="alert" className={`${TEXT} text-status-critical`}>Paket iptal edilemedi: {humanize(revoke.error)}</div>}
      <span className={`${TEXT} text-(--text3)`}>Süresi dolan ya da iptal edilen paketle yeni sunucu eklenemez. Eklenmiş sunucular çalışmaya devam eder.</span>
    </section>
  );
}

interface Form { collectorEndpoint: string; coremetryEndpoint: string; domains: string; proxy: string; noProxy: string }
const toForm = (s: OpampInstallSettings): Form => ({
  collectorEndpoint: s.collectorEndpoint, coremetryEndpoint: s.coremetryEndpoint, domains: s.allowedDomains.join('\n'), proxy: s.proxy, noProxy: s.noProxy,
});

function AddressForm({ saved }: { saved: OpampInstallSettings }) {
  const save = usePutOpampInstall();
  const [form, setForm] = useState(() => toForm(saved));
  // undefined = kayıtlı sertifika kalır, null = kaldırılacak.
  const [cert, setCert] = useState<{ name: string; pem: string } | null | undefined>(undefined);
  const [certErr, setCertErr] = useState('');
  const fileRef = useRef<HTMLInputElement>(null);
  const before = toForm(saved);
  const dirty = cert !== undefined || (Object.keys(before) as (keyof Form)[]).some(k => form[k] !== before[k]);
  const set = (k: keyof Form) => (e: { target: { value: string } }) => { save.reset(); setForm(f => ({ ...f, [k]: e.target.value })); };

  const pickCert = async (f: File) => {
    setCertErr(''); save.reset();
    if (f.size > CERT_MAX) { setCertErr('Dosya çok büyük (en çok 256 KB).'); return; }
    const pem = await f.text();
    // Özel anahtar sunucuya da gönderilmez.
    if (pem.includes('PRIVATE KEY')) { setCertErr('Dosyada özel anahtar var; yalnız sertifikayı seçin.'); return; }
    if (!pem.includes('-----BEGIN CERTIFICATE-----')) { setCertErr('Dosyada PEM biçiminde sertifika yok.'); return; }
    setCert({ name: f.name, pem });
  };
  const submit = () => {
    const body: OpampInstallInput = {
      collectorEndpoint: form.collectorEndpoint.trim(), coremetryEndpoint: form.coremetryEndpoint.trim(),
      allowedDomains: form.domains.split(/[\s,;]+/).filter(Boolean), proxy: form.proxy.trim(), noProxy: form.noProxy.trim(),
    };
    if (cert !== undefined) body.caPem = cert?.pem ?? '';
    save.mutate(body, { onSuccess: r => { setForm(toForm(r.settings)); setCert(undefined); } });
  };

  const stored = saved.certificates;
  return (
    <form className="card-static flex max-w-[720px] flex-col gap-3" aria-label="Paketlere yazılan adresler" onSubmit={e => { e.preventDefault(); submit(); }}>
      <div className="flex flex-col gap-1">
        <h4 className="m-0 text-[length:var(--fs-sm)] font-semibold">Paketlere yazılan adresler</h4>
        <span className={`${TEXT} text-(--text3)`}>Bir kez girilir, sonraki her pakette hazır gelir. Buradaki değişiklik yalnız yeni paketleri etkiler.</span>
      </div>
      <Field label="Collector adresi" value={form.collectorEndpoint} onChange={set('collectorEndpoint')} controlClassName="font-mono" autoComplete="off"
        placeholder="otel-collector.example.internal:4317" hint="Sunucuların veriyi göndereceği merkezi Collector: sunucu:port ya da https://sunucu." />
      <TextareaField label="İzinli alan adları" rows={2} value={form.domains} onChange={set('domains')} controlClassName="font-mono"
        placeholder="example.internal" hint="Her satıra bir ad; alt adları da kapsar. Boşsa Collector'ın adı yazılır. Ajan yalnız bu adlardaki bir Collector'a veri gönderir." />
      <Field label="Coremetry adresi" value={form.coremetryEndpoint} onChange={set('coremetryEndpoint')} controlClassName="font-mono" autoComplete="off"
        placeholder="https://coremetry-opamp.example.internal" hint="Sunucuların Coremetry'ye bağlanacağı adres; https olmalı." />
      <div className="flex flex-col gap-1">
        <span className="text-[length:var(--fs-sm)] text-(--text2)">Kurum sertifikası</span>
        <div className={`flex flex-wrap items-center gap-2 ${TEXT}`} data-testid="install-cert">
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {cert ? `${cert.name} · kaydedilince geçerli olur`
              : cert === null ? 'Kaydedince kaldırılacak'
              : stored.length === 0 ? <span className="text-(--text3)">Yok</span>
              : `Kayıtlı: ${stored.map(c => `${c.subject}, bitiş ${tsMinute(msToNs(c.notAfter))}`).join(' · ')}`}
          </span>
          <input ref={fileRef} type="file" accept=".pem,.crt,.cer" className="hidden" aria-label="Sertifika dosyası" tabIndex={-1}
            onChange={e => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void pickCert(f); }} />
          <Button type="button" variant="outline" size="sm" onClick={() => fileRef.current?.click()}>{stored.length > 0 || cert ? 'Değiştir' : 'Dosya seç'}</Button>
          {cert === undefined
            ? stored.length > 0 && <Button type="button" variant="ghost-danger" size="sm" onClick={() => { save.reset(); setCert(null); }}>Kaldır</Button>
            : <Button type="button" variant="ghost" size="sm" onClick={() => setCert(undefined)}>Vazgeç</Button>}
        </div>
        {cert === undefined && stored.some(c => c.notAfter <= Date.now()) && <span className={`${TEXT} text-status-warn`}>Kayıtlı sertifikanın süresi dolmuş.</span>}
        {certErr
          ? <span role="alert" className="text-[length:var(--fs-xs)] text-status-critical">{certErr}</span>
          : <span className="text-[length:var(--fs-xs)] text-(--text3)">Yalnız adresler kurumun kendi sertifikasını kullanıyorsa gerekir. PEM dosyası.</span>}
      </div>
      <Field label="Vekil sunucu" value={form.proxy} onChange={set('proxy')} controlClassName="font-mono" autoComplete="off"
        placeholder="Yok" hint="Yalnız Collector'a giden veri için. Boşsa doğrudan bağlanır." />
      <Field label="Vekil sunucu kullanılmayacak adresler" value={form.noProxy} onChange={set('noProxy')} controlClassName="font-mono" autoComplete="off"
        placeholder="Yok" hint="İsteğe bağlı, virgülle ayırın." />
      {save.isError && <FlashBox kind="err">Kaydedilmedi: {humanize(save.error)}</FlashBox>}
      {save.isSuccess && !dirty && <FlashBox kind="ok">Kaydedildi. Yeni paketler bu adreslerle hazırlanır.</FlashBox>}
      <div><Button type="submit" size="sm" disabled={!dirty || save.isPending}>{uiT('ui.m.save')}</Button></div>
    </form>
  );
}
