import { useEffect, useState, type ReactNode } from 'react';
import { useSearchParams } from 'react-router';
import { Search, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/coremetry/overlay';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { DetailSheet, SheetSection, useSheetParam } from '@/components/coremetry/DetailSheet';
import { Field, SelectField, CheckboxField } from '@/components/coremetry/Field';
import { KeyValue, type KeyValueItem } from '@/components/coremetry/KeyValue';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { useConfirm } from '@/components/coremetry/Confirm';
import { useAuth } from '@/components/AuthProvider';
import { useOpampAgents, useOpampAgent, useOpampTokens, useCreateOpampToken, useRevokeOpampToken } from '@/lib/queries';
import { count } from '@/lib/format/number';
import { tsCompact, tsLong, tsMinute } from '@/lib/format/time';
import { copyToClipboard } from '@/lib/clipboard';
import { urlSpec, useUrlParams, z, zInt, zParam } from '@/lib/urlSchema';
import type { OpampAgent, OpampAgentEvent, OpampAgentKind, OpampHealth, OpampToken } from '@/lib/types';
import { humanize } from './shared';
import { ConfigsSection } from './AgentConfigs';
import { AgentConfigPanel, runningHash } from './AgentConfigPanel';
import { ServerLogsCard } from './ServerLogsCard';
import { AddServerDialog, Notice } from './AddServerDialog';
import { InstallSection } from './AgentInstall';
import { HEALTH_LABEL, HealthBadge } from './AgentHealth';
import { DELIVERY_LABEL, deliveryReason } from './agentDelivery';

// AgentsTab — OpAMP dilim 1d (docs/agent/opamp-server-design.md K8): OpAMP ile
// bağlanan ajanların envanteri (Collector'lar ve Coremetry Windows ajanı) ve
// cma_ kayıt token'ları. Liste SUNUCU-SAYFALI (süzgeçler sunucuda) →
// DataTable resize-only. Viewer / editor listeyi ve çekmeceyi salt-okunur
// görür (Settings kabuğu bu sekmeyi rol kapısı dışında tutar); konfig
// katmanları AgentConfigs.tsx'te (yazma yalnız admin); sunucu logları tablosu ServerLogsCard.tsx'te; token'lar, Kurulum
// (AgentInstall.tsx) ve "Sunucu ekle" (AddServerDialog.tsx) yalnız admin. Süzgeçler, sayfa ve çekmece URL'de. Settings ekranları
// çevrilmez (yalnız TR).

const TXT = {
  title: 'Agents', readOnly: 'Salt okunur · konfig ve token yönetimi yalnız yönetici',
  search: 'Ajan ara', searchPh: 'host, pod, uid ya da servis ara…', clear: 'Aramayı temizle',
  prev: '← Önceki', next: 'Sonraki →', sub: 'Agents bölümü',
  tokens: "Token'lar", agents: 'Ajanlar', configs: 'Konfigler', logs: 'Sunucu logları', install: 'Kurulum', add: 'Sunucu ekle',
} as const;

const PAGE_SIZE = 50;
const DEBOUNCE_MS = 300;

const HEALTH_ORDER: OpampHealth[] = ['offline', 'config_error', 'unhealthy', 'no_data', 'applying', 'healthy', 'unknown'];
const KIND_LABEL: Record<OpampAgentKind, string> = {
  'collector': 'Collector', 'windows-agent': 'Windows ajanı', 'collector-gateway': 'Collector gateway',
};
const KINDS = Object.keys(KIND_LABEL) as OpampAgentKind[];

/** Sabit küme seçimi (URL'de geçersiz değer → varsayılan). */
function zPick<const T extends string>(values: readonly T[]) {
  return z.pipe(z.string(), z.transform(s => s as T)).check(z.refine(s => (values as readonly string[]).includes(s)));
}

type Conn = 'all' | '1' | '0';
type Sub = 'agents' | 'configs' | 'logs' | 'install' | 'tokens';

interface UrlVals {
  aq: string; aenv: string; akind: '' | OpampAgentKind; ahealth: '' | OpampHealth;
  aconn: Conn; aforgot: number; apage: number; asub: Sub;
}

const URL_SPEC = urlSpec<UrlVals>({
  aq: zParam(z.string().check(z.maxLength(128)), ''),
  aenv: zParam(z.string().check(z.maxLength(128)), ''),
  akind: zParam(zPick<'' | OpampAgentKind>(['', ...KINDS]), ''),
  ahealth: zParam(zPick<'' | OpampHealth>(['', ...HEALTH_ORDER]), ''),
  aconn: zParam(zPick<Conn>(['all', '1', '0']), 'all'),
  aforgot: zParam(zInt({ min: 0, max: 1 }), 0),
  apage: zParam(zInt({ min: 0, max: 400 }), 0),
  asub: zParam(zPick<Sub>(['agents', 'configs', 'logs', 'install', 'tokens']), 'agents'),
});

const CONN_OPTS = [
  { value: 'all' as Conn, label: 'Tümü' },
  { value: '1' as Conn, label: 'Bağlı' },
  { value: '0' as Conn, label: 'Bağlı değil' },
] as const;

const COLS: ColumnDef<OpampAgent>[] = [
  { id: 'host', label: 'Host / pod', flex: true, minWidth: 160, priority: 1 },
  { id: 'health', label: 'Durum', width: 130, minWidth: 110, priority: 1 },
  { id: 'issues', label: 'Sorun', width: 80, minWidth: 64, numeric: true, priority: 2 },
  { id: 'connected', label: 'Bağlantı', width: 100, minWidth: 84, priority: 2 },
  { id: 'env', label: 'Ortam', width: 120, minWidth: 90, priority: 2 },
  { id: 'kind', label: 'Tür', width: 140, minWidth: 100, priority: 3 },
  { id: 'version', label: 'Sürüm', width: 110, minWidth: 80, mono: true, priority: 3 },
  { id: 'lastSeen', label: 'Son görülme', width: 150, minWidth: 110, priority: 3, tone: () => 'muted' },
];

const msToNs = (ms: number) => ms * 1e6;

export function AgentsTab() {
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';
  const [u, setU] = useUrlParams(URL_SPEC);
  const [, setSp] = useSearchParams();
  const [adding, setAdding] = useState(false);
  const sub: Sub = !isAdmin && (u.asub === 'tokens' || u.asub === 'install') ? 'agents' : u.asub;
  const subs: { value: Sub; label: string }[] = [{ value: 'agents', label: TXT.agents }, { value: 'configs', label: TXT.configs }, { value: 'logs', label: TXT.logs }];
  if (isAdmin) subs.push({ value: 'install', label: TXT.install }, { value: 'tokens', label: TXT.tokens });
  // Bölüm ve çekmece tek yazımda: ardışık iki yazım birbirini geri alırdı.
  const openAgent = (uid: string) => {
    setAdding(false);
    setSp(prev => { const n = new URLSearchParams(prev); n.delete('asub'); n.set('agent', uid); return n; });
  };
  return (
    <div className="flex flex-col gap-3" data-testid="settings-agents">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h3 className="m-0 text-[length:var(--fs-md)] font-semibold">{TXT.title}</h3>
        {!isAdmin && <span className="text-[length:var(--fs-sm)] text-(--text3)" data-testid="agents-readonly">{TXT.readOnly}</span>}
        <SegmentedControl<Sub> className="ml-auto" aria-label={TXT.sub} size="sm" value={sub} options={subs}
          onChange={v => setU({ asub: v })} />
        {/* Dolu yalnız Ajanlar'da: öteki bölümlerin kendi ana eylemi var. */}
        {isAdmin && <Button variant={sub === 'agents' ? 'default' : 'outline'} size="sm" onClick={() => setAdding(true)}>{TXT.add}</Button>}
      </div>
      {sub === 'tokens' ? <TokensSection />
        : sub === 'configs' ? <ConfigsSection isAdmin={isAdmin} />
        : sub === 'logs' ? <ServerLogsCard isAdmin={isAdmin} />
        : sub === 'install' ? <InstallSection />
        : <AgentsSection u={u} setU={setU} isAdmin={isAdmin} />}
      {adding && <AddServerDialog onClose={() => setAdding(false)} onOpenAgent={openAgent}
        onOpenSetup={() => { setAdding(false); setU({ asub: 'install' }); }} />}
    </div>
  );
}

function AgentsSection({ u, setU, isAdmin }: { u: UrlVals; setU: (p: Partial<UrlVals>) => void; isAdmin: boolean }) {
  const [q, setQ] = useState(u.aq);
  const [env, setEnv] = useState(u.aenv);
  const [openId, setOpenId] = useSheetParam('agent');

  // Serbest metin → URL debounce'lu; geri/ileri ile URL değişirse girdi izler.
  useEffect(() => {
    const id = window.setTimeout(() => {
      if (q.trim() !== u.aq || env.trim() !== u.aenv) setU({ aq: q.trim(), aenv: env.trim(), apage: 0 });
    }, DEBOUNCE_MS);
    return () => window.clearTimeout(id);
  }, [q, env, u.aq, u.aenv, setU]);
  useEffect(() => { setQ(prev => (prev.trim() === u.aq ? prev : u.aq)); }, [u.aq]);
  useEffect(() => { setEnv(prev => (prev.trim() === u.aenv ? prev : u.aenv)); }, [u.aenv]);

  const page = u.apage;
  const list = useOpampAgents({
    q: u.aq, env: u.aenv, kind: u.akind, health: u.ahealth,
    connected: u.aconn === 'all' ? '' : u.aconn, forgotten: u.aforgot ? '1' : '',
    offset: page * PAGE_SIZE, limit: PAGE_SIZE,
  });
  const data = list.data;
  const rows = data?.items ?? [];
  const total = data?.total ?? 0;
  const hasMore = (page + 1) * PAGE_SIZE < total;
  const filtered = u.aq !== '' || u.aenv !== '' || u.akind !== '' || u.ahealth !== '' || u.aconn !== 'all' || u.aforgot === 1;
  const clear = () => { setQ(''); setEnv(''); setU({ aq: '', aenv: '', akind: '', ahealth: '', aconn: 'all', aforgot: 0, apage: 0 }); };

  const state: DataTableStateInput<OpampAgent> =
    list.isPending ? { kind: 'loading' }
    : list.isError ? { kind: 'error', message: `Ajan listesi okunamadı: ${humanize(list.error)}`, onRetry: () => { void list.refetch(); } }
    // Dinleyici bu süreçte kapalıysa (all modu, COREMETRY_OPAMP_ENABLED yok) ajanı
    // :4320'ye yönlendirmek yanıltır: kapalı olduğunu ve nasıl açılacağını söyle.
    : data?.listener === 'off' && rows.length === 0 && !filtered
      ? { kind: 'empty', message: 'OpAMP dinleyicisi kapalı: all modunda COREMETRY_OPAMP_ENABLED=true ayarlı değil (ya da ayrı bir opamp rolü yok). Açılana dek ajanlar bağlanamaz.' }
    : data && !data.ready ? { kind: 'empty', message: 'OpAMP tabloları henüz hazır değil (küme kipinde DDL birkaç dakika gecikebilir).' }
    : filtered ? { kind: 'no-match', onClearFilters: clear }
    : { kind: 'empty', message: `${isAdmin ? 'Henüz sunucu yok. Windows sunucusu için "Sunucu ekle" düğmesini kullanın.' : 'Henüz OpAMP ile bağlanan ajan yok.'} Elle kurulan ajan, Token'lar bölümünde üretilen cma_ token ile :4320/v1/opamp adresine bağlanır.` };

  const cell = (r: OpampAgent, col: ColumnDef<OpampAgent>): ReactNode => {
    switch (col.id) {
      case 'host': return <span className="dt-trunc" title={`${r.host} · ${r.uid}`}>{r.host || r.uid}</span>;
      case 'health': return <HealthBadge h={r.health} />;
      case 'issues': return r.issueCount > 0 ? <span className="cell-warn">{count(r.issueCount, 'tr')}</span> : null;
      case 'connected': return r.connected ? 'Bağlı' : (r.forgotten ? 'Unutuldu' : 'Bağlı değil');
      case 'env': return <span className="dt-trunc" title={r.env}>{r.env}</span>;
      case 'kind': return KIND_LABEL[r.kind as OpampAgentKind] ?? r.kind;
      case 'version': return <span className="dt-trunc" title={r.version}>{r.version}</span>;
      case 'lastSeen': return r.lastSeen ? <span title={tsLong(msToNs(r.lastSeen))}>{tsCompact(msToNs(r.lastSeen))}</span> : null;
      default: return null;
    }
  };

  const counts = data?.counts ?? {};
  return (
    <>
      <div className="flex flex-wrap items-center gap-2.5">
        <span className="relative inline-flex w-[240px] max-w-full items-center">
          <Search aria-hidden="true" className="pointer-events-none absolute left-2 size-3.5 text-(--text3)" />
          <Input type="search" value={q} onChange={e => setQ(e.target.value)} placeholder={TXT.searchPh} aria-label={TXT.search}
            className="h-8 bg-field border-(--border-control) pr-7 pl-7 text-[length:var(--fs-sm)] md:text-[length:var(--fs-sm)] dark:bg-field" />
          {q !== '' && (
            <Button variant="ghost" size="icon-xs" aria-label={TXT.clear} className="absolute right-1" onClick={() => setQ('')}>
              <X aria-hidden="true" />
            </Button>
          )}
        </span>
        <Input value={env} onChange={e => setEnv(e.target.value)} placeholder="ortam" aria-label="Ortam süzgeci" maxLength={128}
          className="h-8 w-[120px] bg-field border-(--border-control) text-[length:var(--fs-sm)] md:text-[length:var(--fs-sm)] dark:bg-field" />
        <SelectField label="Tür" small value={u.akind} onChange={e => setU({ akind: e.target.value as '' | OpampAgentKind, apage: 0 })}>
          <option value="">Tümü</option>
          {KINDS.map(k => <option key={k} value={k}>{KIND_LABEL[k]}</option>)}
        </SelectField>
        <SelectField label="Durum" small value={u.ahealth} onChange={e => setU({ ahealth: e.target.value as '' | OpampHealth, apage: 0 })}>
          <option value="">Tümü</option>
          {HEALTH_ORDER.map(h => <option key={h} value={h}>{HEALTH_LABEL[h]}{counts[h] ? ` (${count(counts[h] ?? 0, 'tr')})` : ''}</option>)}
        </SelectField>
        <SegmentedControl<Conn> aria-label="Bağlantı süzgeci" size="sm" value={u.aconn} options={CONN_OPTS}
          onChange={v => setU({ aconn: v, apage: 0 })} />
        <CheckboxField label="Unutulanlar" checked={u.aforgot === 1} onCheckedChange={v => setU({ aforgot: v ? 1 : 0, apage: 0 })} />
        <span className="text-[length:var(--fs-sm)] text-(--text3)" data-testid="agents-count">
          {data && total > PAGE_SIZE ? `${count(page * PAGE_SIZE + 1, 'tr')}–${count(Math.min(total, (page + 1) * PAGE_SIZE), 'tr')} / ${count(total, 'tr')}` : data ? `${count(total, 'tr')} ajan` : ''}
          {data?.capped ? ' · ilk 20.000 satır' : ''}
        </span>
      </div>
      <div className="table-wrap">
        <DataTable<OpampAgent> storageKey="settings.agents" columns={COLS} rows={rows}
          ariaLabel="OpAMP ajanları" getRowKey={r => r.uid} renderCell={cell} state={state}
          sort={{ server: { page, pageSize: PAGE_SIZE, hasMore, onPage: p => setU({ apage: p }) } }}
          openRow={{ isOpen: r => r.uid === openId, onActivate: r => setOpenId(r.uid) }} />
      </div>
      {(page > 0 || hasMore) && (
        <div className="flex gap-2">
          <Button variant="outline" size="sm" disabled={page === 0} onClick={() => setU({ apage: Math.max(0, page - 1) })}>{TXT.prev}</Button>
          <Button variant="outline" size="sm" disabled={!hasMore} onClick={() => setU({ apage: page + 1 })}>{TXT.next}</Button>
        </div>
      )}
      {openId && <AgentSheet id={openId} isAdmin={isAdmin} onClose={() => setOpenId(null)} />}
    </>
  );
}

const EVENT_COLS: ColumnDef<OpampAgentEvent>[] = [
  { id: 'time', label: 'Zaman', width: 150, minWidth: 110, sortValue: e => e.time, priority: 1, tone: () => 'muted' },
  { id: 'kind', label: 'Olay', width: 130, minWidth: 100, sortValue: e => e.kind, naturalDir: 'asc', priority: 1 },
  { id: 'detail', label: 'Ayrıntı', flex: true, minWidth: 140, priority: 2 },
];

function AgentSheet({ id, isAdmin, onClose }: { id: string; isAdmin: boolean; onClose: () => void }) {
  const q = useOpampAgent(id);
  const d = q.data;
  const a = d?.agent;
  const attrs = (m?: Record<string, string> | null): KeyValueItem[] =>
    Object.entries(m ?? {}).sort(([x], [y]) => x.localeCompare(y)).map(([k, v]) => ({ k, v, title: v }));
  const evState: DataTableStateInput<OpampAgentEvent> = { kind: 'empty', message: 'Olay yok.' };
  return (
    <DetailSheet open onOpenChange={o => { if (!o) onClose(); }} width={640} resizeKey="coremetry-agents-drawer-w"
      title={a ? (a.host || a.uid) : 'Ajan'} badges={a ? <HealthBadge h={a.health} /> : undefined}>
      {q.isPending ? <div className="p-3 text-(--text3)">Yükleniyor…</div>
        : q.isError ? <div role="alert" className="p-3 text-status-critical">Ajan okunamadı: {humanize(q.error)}</div>
        : !d?.found || !a ? <div className="p-3 text-(--text3)">Ajan bulunamadı.</div>
        : (
          <>
            {a.health === 'no_data' && <NoDataNotice error={d.deliveryError} since={d.deliverySince} />}
            <SheetSection title="Kimlik">
              <KeyValue items={[
                { k: 'Instance UID', v: a.uid, mono: true, title: a.uid },
                { k: 'Tür', v: KIND_LABEL[a.kind as OpampAgentKind] ?? a.kind },
                { k: 'Servis', v: a.serviceName },
                { k: 'Sürüm', v: a.version, mono: true },
                { k: 'Ortam', v: a.env },
                { k: 'Fleet', v: a.fleet ?? '' },
                { k: 'Host ID', v: d.hostId ?? '', mono: true },
                ...(a.k8sPod ? [
                  { k: 'K8s cluster', v: a.k8sCluster ?? '' },
                  { k: 'K8s namespace', v: a.k8sNamespace ?? '' },
                  { k: 'K8s pod', v: a.k8sPod },
                ] : []),
              ]} />
            </SheetSection>
            <SheetSection title="Bağlantı">
              <KeyValue items={[
                { k: 'Durum', v: a.connected ? 'Bağlı' : (a.forgotten ? 'Unutuldu (7 gün görülmedi)' : 'Bağlı değil') },
                { k: 'Taşıma', v: a.transport ?? '' },
                { k: 'Coremetry pod', v: a.pod ?? '', mono: true },
                { k: 'İlk görülme', v: a.firstSeen ? tsLong(msToNs(a.firstSeen)) : '', mono: true },
                { k: 'Son görülme', v: a.lastSeen ? tsLong(msToNs(a.lastSeen)) : '', mono: true },
                { k: 'Token', v: d.tokenId ?? '', mono: true },
              ]} />
            </SheetSection>
            <SheetSection title="Sağlık ve konfig">
              <KeyValue items={[
                { k: 'Durum', v: <HealthBadge h={a.health} /> },
                ...(a.delivery ? [{ k: 'Collector\'a giden veri', v: DELIVERY_LABEL[a.delivery] }] : []),
                { k: 'Son hata', v: d.lastError ?? '', title: d.lastError },
                { k: 'Konfig durumu', v: a.configStatus ?? '' },
                { k: 'Efektif konfig', v: a.effectiveHash ? a.effectiveHash.slice(0, 12) : '', mono: true, title: a.effectiveHash },
                { k: 'Uygulanan hash', v: runningHash(a.configStatus, d.appliedHash).slice(0, 12), mono: true, title: runningHash(a.configStatus, d.appliedHash) },
              ]} />
            </SheetSection>
            {d.config && <AgentConfigPanel agent={a} config={d.config} desiredHash={d.desiredHash} appliedHash={d.appliedHash} isAdmin={isAdmin} />}
            <SheetSection title={`Sorunlar (${count(d.issues?.length ?? 0, 'tr')})`}>
              {(d.issues?.length ?? 0) === 0
                ? <div className="text-[length:var(--fs-sm)] text-(--text3)">Sözleşme sorunu yok.</div>
                : <KeyValue items={(d.issues ?? []).map(is => ({
                    k: is.key, v: <StatusBadge status={is.blocking ? 'critical' : 'warn'}>{is.code}</StatusBadge>,
                  }))} />}
            </SheetSection>
            <SheetSection title="Tanımlayıcı öznitelikler">
              <KeyValue items={attrs(d.identifying)} />
            </SheetSection>
            <SheetSection title="Diğer öznitelikler">
              <KeyValue items={attrs(d.nonIdentifying)} />
            </SheetSection>
            <SheetSection title="Son olaylar">
              <DataTable<OpampAgentEvent> storageKey="settings.agents.events" columns={EVENT_COLS} rows={d.events ?? []}
                ariaLabel="Ajan olayları" getRowKey={(e, i) => `${e.time}-${e.kind}-${i}`} state={evState}
                sort={{ initial: { id: 'time', dir: 'desc' } }}
                renderCell={(e, col) => col.id === 'time' ? <span title={tsLong(msToNs(e.time))}>{tsCompact(msToNs(e.time))}</span>
                  : col.id === 'kind' ? e.kind
                  : col.id === 'detail' ? <span className="dt-trunc font-mono" title={e.detail ? JSON.stringify(e.detail) : ''}>{e.detail ? JSON.stringify(e.detail) : ''}</span>
                  : null} />
            </SheetSection>
          </>
        )}
    </DetailSheet>
  );
}

/** "Veri gitmiyor": neden ve ne yapılacağı düz cümleyle; ham hata kapalı durur. */
function NoDataNotice({ error, since }: { error?: string; since?: number }) {
  const { why, next } = deliveryReason(error);
  return (
    <Notice title={why}>
      <p className="m-0">{next}{since ? ` ${tsMinute(msToNs(since))} tarihinden beri veri gitmiyor.` : ''} Ajan çalışıyor ve kendiliğinden yeniden dener.</p>
      {error && (
        <details className="mt-1">
          <summary className="cursor-pointer text-(--text2)">Hata metni</summary>
          <code className="font-mono text-[length:var(--fs-xs)] [overflow-wrap:anywhere]">{error}</code>
        </details>
      )}
    </Notice>
  );
}

const TOKEN_COLS: ColumnDef<OpampToken>[] = [
  { id: 'name', label: 'Ad', flex: true, minWidth: 140, sortValue: t => t.name, naturalDir: 'asc', priority: 1 },
  { id: 'prefix', label: 'Token', width: 130, minWidth: 110, mono: true, sortValue: t => t.prefix, naturalDir: 'asc', priority: 2, tone: () => 'muted' },
  { id: 'scope', label: 'Kapsam', width: 160, minWidth: 110, sortValue: t => `${t.scopeEnv}/${t.scopeFleet ?? ''}`, naturalDir: 'asc', priority: 1 },
  { id: 'createdBy', label: 'Üreten', width: 150, minWidth: 100, sortValue: t => t.createdBy, naturalDir: 'asc', priority: 3, tone: () => 'muted' },
  { id: 'createdAt', label: 'Tarih', width: 150, minWidth: 110, sortValue: t => t.createdAt, priority: 3, tone: () => 'muted' },
  { id: 'expiresAt', label: 'Bitiş', width: 150, minWidth: 110, sortValue: t => t.expiresAt ?? Number.MAX_SAFE_INTEGER, priority: 3, tone: () => 'muted' },
  { id: 'revoked', label: 'Durum', width: 100, minWidth: 90, sortValue: t => (t.revoked ? 0 : 1), priority: 1 },
  { id: 'actions', label: 'Eylemler', kind: 'actions', width: 110, minWidth: 110 },
];

function TokensSection() {
  const confirm = useConfirm();
  const list = useOpampTokens(true);
  const revoke = useRevokeOpampToken();
  const [creating, setCreating] = useState(false);
  const [msg, setMsg] = useState('');
  const tokens = list.data?.tokens ?? [];
  const now = Date.now();

  const state: DataTableStateInput<OpampToken> =
    list.isPending ? { kind: 'loading' }
    : list.isError ? { kind: 'error', message: `Token'lar okunamadı: ${humanize(list.error)}`, onRetry: () => { void list.refetch(); } }
    : { kind: 'empty', message: "Henüz ajan token'ı yok. \"Token üret\" ile ortam kapsamlı bir cma_ token oluşturun." };

  const doRevoke = async (t: OpampToken) => {
    if (!await confirm({
      title: 'Ajan token\'ı iptal edilsin mi?', danger: true, confirmLabel: 'Token\'ı iptal et',
      body: <><b>{t.name}</b> ({t.scopeEnv}{t.scopeFleet ? ` / ${t.scopeFleet}` : ''}) iptal edilecek. Bu token ile bağlı ajanlar
        yaklaşık 1 saniye içinde düşer ve yeniden bağlanamaz; iptal geri alınamaz.</>,
    })) return;
    setMsg('');
    revoke.mutate(t.id, {
      onSuccess: r => { if (!r.published) setMsg('Token iptal edildi; ajanlara anında bildirilemedi, bağlantılar en geç 30 sn içinde düşer.'); },
      onError: e => setMsg(humanize(e)),
    });
  };

  const cell = (t: OpampToken, col: ColumnDef<OpampToken>): ReactNode => {
    const expired = !!t.expiresAt && t.expiresAt < now;
    switch (col.id) {
      case 'name': return <span className="dt-trunc font-semibold" title={t.name} data-revoked={t.revoked || expired ? '' : undefined}>{t.name}</span>;
      case 'prefix': return `${t.prefix}…`;
      case 'scope': return <span className="dt-trunc" title={`${t.scopeEnv}${t.scopeFleet ? ` / ${t.scopeFleet}` : ''}`}>{t.scopeEnv}{t.scopeFleet ? ` / ${t.scopeFleet}` : ''}</span>;
      case 'createdBy': return <span className="dt-trunc" title={t.createdBy}>{t.createdBy}</span>;
      case 'createdAt': return t.createdAt ? <span title={tsLong(msToNs(t.createdAt))}>{tsCompact(msToNs(t.createdAt))}</span> : null;
      case 'expiresAt': return t.expiresAt ? <span title={tsLong(msToNs(t.expiresAt))}>{tsCompact(msToNs(t.expiresAt))}</span> : 'Süresiz';
      case 'revoked': return t.revoked ? <StatusBadge status="unknown">İptal</StatusBadge>
        : expired ? <StatusBadge status="warn">Süresi doldu</StatusBadge>
        : <StatusBadge status="ok">Etkin</StatusBadge>;
      case 'actions': return !t.revoked && (
        <Button variant="ghost-danger" size="sm" onClick={() => { void doRevoke(t); }}>İptal et</Button>
      );
      default: return null;
    }
  };

  return (
    <>
      <div className="flex flex-wrap items-center gap-2.5">
        <span className="text-[length:var(--fs-sm)] text-(--text3)">
          Ajanların OpAMP kaydı için ortam kapsamlı token'lar (<code>Authorization: Bearer cma_…</code>). Düz token yalnız üretimde bir kez gösterilir.
        </span>
        <Button className="ml-auto" size="sm" onClick={() => setCreating(true)}>+ Token üret</Button>
      </div>
      <div className="table-wrap [&_tr:has([data-revoked])]:opacity-55">
        <DataTable<OpampToken> storageKey="settings.agents.tokens" columns={TOKEN_COLS} rows={tokens}
          ariaLabel="Ajan token'ları" getRowKey={t => t.id} renderCell={cell} state={state}
          sort={{ initial: { id: 'createdAt', dir: 'desc' } }} />
      </div>
      {msg && <div role="status" className="text-[length:var(--fs-sm)] text-status-warn">{msg}</div>}
      {creating && <CreateTokenDialog onClose={() => setCreating(false)} />}
    </>
  );
}

const EXPIRY_OPTS = [
  { value: 0, label: 'Süresiz' }, { value: 30, label: '30 gün' }, { value: 90, label: '90 gün' }, { value: 365, label: '1 yıl' },
] as const;

function CreateTokenDialog({ onClose }: { onClose: () => void }) {
  const create = useCreateOpampToken();
  const [name, setName] = useState('');
  const [scopeEnv, setScopeEnv] = useState('');
  const [scopeFleet, setScopeFleet] = useState('');
  const [expiresDays, setExpiresDays] = useState(90);
  // Düz token yalnız bu bileşenin belleğinde; diyalog kapanınca gider.
  const [fresh, setFresh] = useState<string | null>(null);
  const [copyOk, setCopyOk] = useState<boolean | null>(null);
  const err = create.error ? humanize(create.error) : '';
  const submit = () => create.mutate(
    { name: name.trim(), scopeEnv: scopeEnv.trim(), scopeFleet: scopeFleet.trim(), expiresDays },
    { onSuccess: r => setFresh(r.token) },
  );
  return (
    <Dialog open onOpenChange={o => { if (!o) onClose(); }}>
      <DialogContent className="sm:max-w-[520px]" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{fresh ? 'Token üretildi' : 'Ajan token\'ı üret'}</DialogTitle>
        </DialogHeader>
        {fresh ? (
          <div className="flex flex-col gap-3 text-[length:var(--fs-sm)]">
            <b>Token'ı ŞİMDİ kopyala — bir daha gösterilmeyecek:</b>
            <div className="flex items-center gap-2">
              <code className="flex-1 rounded-sm bg-(--bg2) px-2 py-1 font-mono [overflow-wrap:anywhere]" data-testid="opamp-token-fresh">{fresh}</code>
              <Button variant="secondary" size="sm" onClick={async () => { setCopyOk(await copyToClipboard(fresh)); }}>
                {copyOk === true ? '✓ Kopyalandı' : 'Kopyala'}
              </Button>
            </div>
            {copyOk === false && <div role="alert" className="text-status-critical">Kopyalanamadı — token'ı yukarıdan elle seçip kopyala.</div>}
            <DialogFooter>
              <Button type="button" onClick={onClose}>Kapat</Button>
            </DialogFooter>
          </div>
        ) : (
          <form className="flex flex-col gap-3" onSubmit={e => { e.preventDefault(); submit(); }}>
            <Field label="Ad" hint="ör. windows-prod-iis" value={name} maxLength={128} onChange={e => setName(e.target.value)} />
            <Field label="Ortam kapsamı" hint="Zorunlu; ajanın deployment.environment.name değeriyle eşleşmeli." value={scopeEnv} maxLength={128}
              onChange={e => setScopeEnv(e.target.value)} />
            <Field label="Fleet kapsamı" hint="İsteğe bağlı; [a-z0-9-], en çok 63 karakter." controlClassName="font-mono" value={scopeFleet} maxLength={63}
              onChange={e => setScopeFleet(e.target.value)} />
            <SelectField label="Geçerlilik" value={String(expiresDays)} onChange={e => setExpiresDays(Number(e.target.value))}>
              {EXPIRY_OPTS.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
            </SelectField>
            {err && <div role="alert" className="text-[length:var(--fs-sm)] text-status-critical">{err}</div>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>Vazgeç</Button>
              <Button type="submit" disabled={create.isPending || !name.trim() || !scopeEnv.trim()}>Üret</Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
