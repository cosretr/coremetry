import { useMemo, useState, type ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/coremetry/overlay';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { DetailSheet, SheetSection, useSheetParam } from '@/components/coremetry/DetailSheet';
import { Field, SelectField, TextareaField } from '@/components/coremetry/Field';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { useConfirm } from '@/components/coremetry/Confirm';
import { useOpampConfigs, useOpampConfig, useOpampConfigWrite } from '@/lib/queries';
import { api } from '@/lib/api';
import { cn } from '@/lib/cn';
import { count } from '@/lib/format/number';
import { tsCompact, tsLong } from '@/lib/format/time';
import { diffLines, EMPTY_INTENT_FORM, formFromIntent, intentFromForm, type IntentForm, type ListMode } from '@/lib/opampIntent';
import type {
  OpampConfigForm, OpampConfigResult, OpampImpact, OpampLayer, OpampLayerDetail, OpampLayerReview, OpampLayerScope, OpampOnOff, OpampRevision,
} from '@/lib/types';
import { humanize } from './shared';

// AgentConfigs — OpAMP dilim 2a (docs/agent/opamp-server-design.md K6, K8, S4):
// Settings → Agents → Konfigler. Katmanlar yalnız Coremetry Windows ajanına
// gider. Form izinli alanlardır; YAML'ı sunucu yazar. Prod'a ulaşan yayın
// ikinci yöneticinin onayını bekler. Viewer her şeyi salt okunur görür.

const msToNs = (ms: number) => ms * 1e6;

export const SCOPE_LABEL: Record<OpampLayerScope, string> = { base: 'Genel', env: 'Ortam', fleet: 'Fleet', host: 'Host' };
const ACTION_LABEL: Record<OpampRevision['action'], string> = { publish: 'Yayın', rollback: 'Geri alma', remove: 'Kaldırma' };

/** Katmanın hedefi, tek satır. */
function target(l: OpampLayer): string {
  if (l.scope === 'host') return `${l.name} · ${l.env ?? ''}`;
  if (l.scope === 'fleet') return `${l.fleet ?? ''} · ${l.env || 'bütün ortamlar'}`;
  return l.env || 'bütün ortamlar';
}

/** Yazma sonucunun tek cümlesi. */
export function resultText(r: OpampConfigResult): string {
  if (r.status === 'pending') return 'Onaya gönderildi. İkinci bir yönetici onaylayınca yayınlanır.';
  if (r.status === 'rejected') return 'Bekleyen değişiklik düşürüldü.';
  return `r${r.revision} yayınlandı, ${count(r.affected, 'tr')} ajan.${r.notified ? '' : ' Anında bildirilemedi; ajanlar en geç 60 sn içinde alır.'}`;
}

const COLS: ColumnDef<OpampLayer>[] = [
  { id: 'name', label: 'Katman', flex: true, minWidth: 150, sortValue: l => l.name, naturalDir: 'asc', priority: 1 },
  { id: 'scope', label: 'Kapsam', width: 90, minWidth: 76, sortValue: l => l.fileKey, naturalDir: 'asc', priority: 2 },
  { id: 'target', label: 'Hedef', width: 210, minWidth: 130, sortValue: target, naturalDir: 'asc', priority: 1 },
  { id: 'agents', label: 'Ajan', width: 80, minWidth: 64, numeric: true, sortValue: l => l.impact.affected, priority: 2 },
  { id: 'revision', label: 'Revizyon', width: 96, minWidth: 84, numeric: true, sortValue: l => l.revision, priority: 3 },
  { id: 'state', label: 'Durum', width: 140, minWidth: 120, sortValue: l => (l.pending ? 0 : l.active ? 1 : 2), naturalDir: 'asc', priority: 1 },
  { id: 'updatedAt', label: 'Son yayın', width: 150, minWidth: 110, sortValue: l => (l.revision ? l.updatedAt : 0), priority: 3, tone: () => 'muted' },
];

function LayerState({ l }: { l: OpampLayer }) {
  if (l.pending) return <StatusBadge status="warn">Onay bekliyor</StatusBadge>;
  return l.active ? <StatusBadge status="ok">Yayında</StatusBadge> : <StatusBadge status="unknown">Kaldırıldı</StatusBadge>;
}

export function ConfigsSection({ isAdmin }: { isAdmin: boolean }) {
  const list = useOpampConfigs();
  const [openId, setOpenId] = useSheetParam('layer');
  const [creating, setCreating] = useState(false);
  const [msg, setMsg] = useState('');
  const layers = list.data?.layers ?? [];

  const state: DataTableStateInput<OpampLayer> =
    list.isPending ? { kind: 'loading' }
    : list.isError ? { kind: 'error', message: `Katmanlar okunamadı: ${humanize(list.error)}`, onRetry: () => { void list.refetch(); } }
    : !list.data?.ready ? { kind: 'empty', message: 'Konfig tabloları henüz hazır değil (küme kipinde DDL birkaç dakika gecikebilir).' }
    : { kind: 'empty', message: 'Henüz katman yok. Ajanlar kendi yerel ayarlarıyla çalışır.' };

  const cell = (l: OpampLayer, col: ColumnDef<OpampLayer>): ReactNode => {
    switch (col.id) {
      case 'name': return <span className="dt-trunc font-semibold" title={l.fileKey}>{l.name}</span>;
      case 'scope': return SCOPE_LABEL[l.scope];
      case 'target': return <span className="dt-trunc" title={target(l)}>{target(l)}</span>;
      case 'agents': return count(l.impact.affected, 'tr');
      case 'revision': return l.revision ? `r${l.revision}` : null;
      case 'state': return <LayerState l={l} />;
      case 'updatedAt': return l.revision ? <span title={`${tsLong(msToNs(l.updatedAt))} · ${l.updatedBy ?? ''}`}>{tsCompact(msToNs(l.updatedAt))}</span> : null;
      default: return null;
    }
  };

  return (
    <>
      <div className="flex min-h-8 flex-wrap items-center gap-2.5">
        <span className="text-[length:var(--fs-sm)] text-(--text3)">Yalnız Windows ajanları; Collector'lar GitOps'ta kalır.</span>
        {isAdmin && list.data?.ready && <Button className="ml-auto" size="sm" onClick={() => setCreating(true)}>+ Katman</Button>}
      </div>
      <div className="table-wrap">
        <DataTable<OpampLayer> storageKey="settings.agents.configs" columns={COLS} rows={layers}
          ariaLabel="Konfig katmanları" getRowKey={l => l.id} renderCell={cell} state={state}
          sort={{ initial: { id: 'scope', dir: 'asc' } }}
          openRow={{ isOpen: l => l.id === openId, onActivate: l => setOpenId(l.id) }} />
      </div>
      {msg && <div role="status" className="text-[length:var(--fs-sm)] text-(--text2)">{msg}</div>}
      {creating && <ConfigDialog onClose={() => setCreating(false)} onDone={r => { setCreating(false); setMsg(resultText(r)); }} />}
      {openId && <LayerSheet id={openId} isAdmin={isAdmin} onClose={() => setOpenId(null)} />}
    </>
  );
}

const DIFF_CLS = { same: 'text-(--text2)', add: 'bg-status-ok/10 text-status-ok', del: 'bg-status-critical/10 text-status-critical' } as const;
const DIFF_MARK = { same: ' ', add: '+', del: '-' } as const;

/** Satır farkı; `before` verilmezse düz metin. */
function BodyView({ before, body, label }: { before?: string; body: string; label: string }) {
  const rows = useMemo(() => diffLines(before ?? body, body), [before, body]);
  if (rows.length === 0) return <div className="text-[length:var(--fs-sm)] text-(--text3)">Gövde yok.</div>;
  return (
    <pre aria-label={label} className="m-0 max-h-[320px] overflow-auto rounded-sm border border-(--border) bg-(--bg2) py-1.5 font-mono text-[length:var(--fs-xs)] leading-relaxed">
      {rows.map((r, i) => (
        <div key={i} className={cn('px-2', DIFF_CLS[r.kind])}>{before !== undefined ? `${DIFF_MARK[r.kind]} ` : ''}{r.text}</div>
      ))}
    </pre>
  );
}

const REV_COLS: ColumnDef<OpampRevision>[] = [
  { id: 'revision', label: 'Rev.', width: 64, minWidth: 56, numeric: true, sortValue: r => r.revision, priority: 1 },
  { id: 'action', label: 'İşlem', width: 120, minWidth: 90, sortValue: r => r.action, naturalDir: 'asc', priority: 1 },
  { id: 'author', label: 'Yazan', flex: true, minWidth: 120, sortValue: r => r.author, naturalDir: 'asc', priority: 2 },
  { id: 'createdAt', label: 'Tarih', width: 140, minWidth: 110, sortValue: r => r.createdAt, priority: 2, tone: () => 'muted' },
  { id: 'actions', label: 'Eylemler', kind: 'actions', width: 96, minWidth: 96 },
];

function LayerSheet({ id, isAdmin, onClose }: { id: string; isAdmin: boolean; onClose: () => void }) {
  const q = useOpampConfig(id);
  const d = q.data;
  return (
    <DetailSheet open onOpenChange={o => { if (!o) onClose(); }} width={640} resizeKey="coremetry-agent-layer-w"
      title={d ? d.layer.name : 'Katman'} badges={d ? <LayerState l={d.layer} /> : undefined}>
      {q.isPending ? <div className="p-3 text-(--text3)">Yükleniyor…</div>
        : q.isError ? <div role="alert" className="p-3 text-status-critical">Katman okunamadı: {humanize(q.error)}</div>
        : <LayerBody d={q.data} isAdmin={isAdmin} />}
    </DetailSheet>
  );
}

function LayerBody({ d, isAdmin }: { d: OpampLayerDetail; isAdmin: boolean }) {
  const confirm = useConfirm();
  const write = useOpampConfigWrite();
  const [editing, setEditing] = useState(false);
  const [review, setReview] = useState<OpampLayerReview | null>(null);
  const [sel, setSel] = useState<number | null>(null);
  const [msg, setMsg] = useState('');
  const { layer: l, revisions } = d;
  const current = l.active ? revisions.find(r => r.current)?.body ?? '' : '';
  const p = l.pending;
  const run = (fn: () => Promise<OpampConfigResult>) => { setMsg(''); write.mutate(fn, { onSuccess: r => setMsg(resultText(r)) }); };
  const canWrite = isAdmin && !p && !write.isPending;
  const impactLine = `${count(l.impact.affected, 'tr')} ajan etkilenecek`;

  const remove = async () => {
    if (!await confirm({
      title: 'Katman kaldırılsın mı?', danger: true, confirmLabel: l.impact.needsApproval ? 'Onaya gönder' : 'Kaldır',
      body: <><b>{l.name}</b> kaldırılacak, {impactLine}. Ajanlar kalan katmanlara ya da yerel ayarlarına döner; revizyonlar saklanır.</>,
    })) return;
    run(() => api.reviseOpampConfig(l.id, { intent: {}, comment: '', expectedRevision: l.revision, remove: true }));
  };
  const rollback = async (r: OpampRevision) => {
    if (!await confirm({
      title: `r${r.revision} geri alınsın mı?`, confirmLabel: l.impact.needsApproval ? 'Onaya gönder' : 'Geri al',
      body: <>r{r.revision} gövdesi yeni revizyon olarak yayınlanır, {impactLine}.</>,
    })) return;
    run(() => api.rollbackOpampConfig(l.id, { expectedRevision: l.revision, toRevision: r.revision, comment: '' }));
  };
  const openReview = async () => {
    setMsg('');
    try { setReview(await api.reviewOpampConfig(l.id)); } catch (e) { setMsg(humanize(e)); }
  };

  const picked = revisions.find(r => r.revision === sel);
  const beforePicked = picked ? revisions.find(r => r.revision < picked.revision && !r.neverLive)?.body ?? '' : '';
  return (
    <>
      {(msg || write.error) && (
        <div role={write.error ? 'alert' : 'status'} className={cn('text-[length:var(--fs-sm)]', write.error ? 'text-status-critical' : 'text-(--text2)')}>
          {write.error ? humanize(write.error) : msg}
        </div>
      )}
      {p && (
        <SheetSection title="Onay bekleyen değişiklik">
          <KeyValue items={[
            { k: 'İşlem', v: p.action === 'rollback' ? `Geri alma (r${p.sourceRev ?? 0})` : ACTION_LABEL[p.action] },
            { k: 'İsteyen', v: p.author },
            { k: 'Tarih', v: tsLong(msToNs(p.at)), mono: true },
            { k: 'Not', v: p.comment ?? '' },
            { k: 'Etki', v: impactLine },
          ]} />
          <div className="mt-2"><BodyView before={current} body={p.body ?? ''} label="Bekleyen değişikliğin farkı" /></div>
          {isAdmin && (
            <div className="mt-2 flex flex-wrap items-center gap-2">
              {!p.mine && <Button size="sm" disabled={write.isPending} onClick={() => { void openReview(); }}>İncele ve onayla</Button>}
              <Button variant="outline" size="sm" disabled={write.isPending} onClick={() => run(() => api.rejectOpampConfig(l.id))}>
                {p.mine ? 'Geri çek' : 'Reddet'}
              </Button>
              {p.mine && <span className="text-[length:var(--fs-sm)] text-(--text3)">Başka bir yönetici onaylamalı.</span>}
            </div>
          )}
        </SheetSection>
      )}
      <SheetSection title="Katman">
        <KeyValue items={[
          { k: 'Kapsam', v: SCOPE_LABEL[l.scope] },
          { k: 'Hedef', v: target(l) },
          { k: 'Ajan', v: `${count(l.impact.affected, 'tr')} (${count(l.impact.connected, 'tr')} bağlı)`, title: l.impact.hosts.join(', ') },
          { k: 'Dosya', v: l.fileKey, mono: true },
        ]} />
      </SheetSection>
      <SheetSection title={l.active ? `Yayındaki konfig (r${l.revision})` : 'Yayındaki konfig'}>
        {l.active ? <BodyView body={current} label="Yayındaki konfig" /> : <div className="text-[length:var(--fs-sm)] text-(--text3)">Yayında değil.</div>}
        {canWrite && (
          <div className="mt-2 flex gap-2">
            <Button size="sm" onClick={() => setEditing(true)}>{l.active ? 'Düzenle' : 'Yeniden yayınla'}</Button>
            {l.active && <Button variant="ghost-danger" size="sm" onClick={() => { void remove(); }}>Kaldır</Button>}
          </div>
        )}
      </SheetSection>
      <SheetSection title="Revizyonlar">
        <DataTable<OpampRevision> storageKey="settings.agents.configs.revisions" columns={REV_COLS} rows={revisions}
          ariaLabel="Katman revizyonları" getRowKey={r => String(r.revision)} state={{ kind: 'empty', message: 'Henüz yayın yok.' }}
          sort={{ initial: { id: 'revision', dir: 'desc' } }}
          openRow={{ isOpen: r => r.revision === sel, onActivate: r => setSel(s => (s === r.revision ? null : r.revision)) }}
          renderCell={(r, col) => {
            switch (col.id) {
              case 'revision': return `r${r.revision}`;
              case 'action':
                if (r.neverLive) return <span className="text-(--text3)" title="Yazım yarıda kaldı; ajanlara hiç gitmedi">Yayına girmedi</span>;
                return r.action === 'rollback' ? `${ACTION_LABEL.rollback} (r${r.sourceRev ?? 0})` : ACTION_LABEL[r.action];
              case 'author': return <span className="dt-trunc" title={`${r.author}${r.approvedBy ? ` · onaylayan ${r.approvedBy}` : ''}${r.comment ? ` · ${r.comment}` : ''}`}>{r.author}{r.approvedBy ? ` + ${r.approvedBy}` : ''}</span>;
              case 'createdAt': return <span title={tsLong(msToNs(r.createdAt))}>{tsCompact(msToNs(r.createdAt))}</span>;
              case 'actions': return canWrite && !r.neverLive && r.body !== '' && !(l.active && r.body === current) && (
                <Button variant="ghost" size="sm" onClick={e => { e.stopPropagation(); void rollback(r); }}>Geri al</Button>
              );
              default: return null;
            }
          }} />
        {picked && (
          <div className="mt-2 flex flex-col gap-1">
            <span className="text-[length:var(--fs-sm)] text-(--text2)">r{picked.revision} farkı{picked.comment ? ` · ${picked.comment}` : ''}</span>
            <BodyView before={beforePicked} body={picked.body} label={`r${picked.revision} farkı`} />
          </div>
        )}
      </SheetSection>
      {editing && <ConfigDialog edit={d} onClose={() => setEditing(false)} onDone={r => { setEditing(false); setMsg(resultText(r)); }} />}
      {review && <ReviewDialog review={review} onClose={() => setReview(null)} onDone={r => { setReview(null); setMsg(resultText(r)); }} />}
    </>
  );
}

function ReviewDialog({ review, onClose, onDone }: { review: OpampLayerReview; onClose: () => void; onDone: (r: OpampConfigResult) => void }) {
  const write = useOpampConfigWrite();
  const { layer: l, revisions } = review;
  const current = l.active ? revisions.find(r => r.current)?.body ?? '' : '';
  return (
    <Dialog open onOpenChange={o => { if (!o) onClose(); }}>
      <DialogContent className="sm:max-w-[560px]" aria-describedby={undefined}>
        <DialogHeader><DialogTitle>{l.name}: değişikliği onayla</DialogTitle></DialogHeader>
        <ImpactLine impact={l.impact} />
        <BodyView before={current} body={l.pending?.body ?? ''} label="Onaylanacak fark" />
        {write.error && <div role="alert" className="text-[length:var(--fs-sm)] text-status-critical">{humanize(write.error)}</div>}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>Vazgeç</Button>
          <Button type="button" disabled={write.isPending}
            onClick={() => write.mutate(() => api.approveOpampConfig(l.id, review.token), { onSuccess: onDone })}>Onayla ve yayınla</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ImpactLine({ impact }: { impact: OpampImpact }) {
  const envs = Object.entries(impact.byEnv).sort(([a], [b]) => a.localeCompare(b)).map(([e, n]) => `${e} ${count(n, 'tr')}`).join(' · ');
  return (
    <div className="text-[length:var(--fs-sm)]" data-testid="opamp-impact" title={impact.hosts.join(', ')}>
      <b>{count(impact.affected, 'tr')} ajan etkilenecek</b>
      <span className="text-(--text3)">{` (${count(impact.connected, 'tr')} bağlı)${envs ? ` · ${envs}` : ''}`}</span>
    </div>
  );
}

/** S4 kabul eder ama bugünkü ajan (Windows Faz 1-2) henüz uygulamaz; Faz 3 ajanıyla kalkar. */
const NOT_YET = <span className="text-[length:var(--fs-xs)] text-(--text3)">ajan henüz uygulamıyor</span>;

type SetForm = (p: Partial<IntentForm>) => void;

function OnOff({ label, value, onChange }: { label: string; value: '' | OpampOnOff; onChange: (v: '' | OpampOnOff) => void }) {
  return (
    <SelectField label={label} value={value} onChange={e => onChange(e.target.value as '' | OpampOnOff)}>
      <option value="">Olduğu gibi</option><option value="on">Açık</option><option value="off">Kapalı</option>
    </SelectField>
  );
}

function ListField({ label, aside, mode, none, text, placeholder, onMode, onText }: {
  label: string; aside?: ReactNode; mode: ListMode; none: string; text: string; placeholder: string; onMode: (m: ListMode) => void; onText: (t: string) => void;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <SelectField label={label} labelAside={aside} value={mode} onChange={e => onMode(e.target.value as ListMode)}>
        <option value="">Olduğu gibi</option><option value="none">{none}</option><option value="list">Liste</option>
      </SelectField>
      {mode === 'list' && <TextareaField label={`${label}, satır başına bir`} rows={3} controlClassName="font-mono" value={text} placeholder={placeholder} onChange={e => onText(e.target.value)} />}
    </div>
  );
}

function IntentFields({ f, set }: { f: IntentForm; set: SetForm }) {
  return (
    <>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <OnOff label="Ajan" value={f.agent} onChange={agent => set({ agent })} />
        <SelectField label="Enstrümantasyon" labelAside={NOT_YET} value={f.instrumentation} onChange={e => set({ instrumentation: e.target.value as IntentForm['instrumentation'] })}>
          <option value="">Olduğu gibi</option><option value="auto">Otomatik</option><option value="off">Kapalı</option>
        </SelectField>
        <Field label="Toplama aralığı" value={f.interval} placeholder="olduğu gibi (ör. 30s)" onChange={e => set({ interval: e.target.value })} />
        <OnOff label="Host metrikleri" value={f.hostmetrics} onChange={hostmetrics => set({ hostmetrics })} />
        <OnOff label="Performans sayaçları" value={f.windowsperfcounters} onChange={windowsperfcounters => set({ windowsperfcounters })} />
        <OnOff label="IIS" value={f.iis} onChange={iis => set({ iis })} />
      </div>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <ListField label="Olay günlüğü kanalları" none="Kapalı" mode={f.channelMode} text={f.channels} placeholder={'Application\nSystem'}
          onMode={channelMode => set({ channelMode })} onText={channels => set({ channels })} />
        <ListField label="Hariç tutulan süreçler" aside={NOT_YET} none="Hiçbiri" mode={f.excludeMode} text={f.exclude} placeholder={'iis:HavuzAdi\nsvc:ServisAdi*'}
          onMode={excludeMode => set({ excludeMode })} onText={exclude => set({ exclude })} />
      </div>
      <TextareaField label="Servis adları" labelAside={NOT_YET} rows={2} controlClassName="font-mono" value={f.serviceNames} placeholder="svc:ServisAdi = servis-adi"
        onChange={e => set({ serviceNames: e.target.value })} />
    </>
  );
}

/** Yeni katman ya da var olanın yeni revizyonu: form → önizleme → yayın. */
function ConfigDialog({ edit, onClose, onDone }: { edit?: OpampLayerDetail; onClose: () => void; onDone: (r: OpampConfigResult) => void }) {
  const write = useOpampConfigWrite();
  const l = edit?.layer;
  const [scope, setScope] = useState<OpampLayerScope>(l?.scope ?? 'env');
  const [name, setName] = useState(l?.name ?? '');
  const [env, setEnv] = useState(l?.env ?? '');
  const [fleet, setFleet] = useState(l?.fleet ?? '');
  const [f, setF] = useState<IntentForm>(() => (edit ? formFromIntent(edit.intent) : EMPTY_INTENT_FORM));
  const [comment, setComment] = useState('');
  const [preview, setPreview] = useState<{ impact: OpampImpact; body: string } | null>(null);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const current = edit && l?.active ? edit.revisions.find(r => r.current)?.body ?? '' : '';
  const form = (): OpampConfigForm => ({
    scope, name: name.trim(), env: env.trim(), fleet: fleet.trim(), uid: l?.uid, intent: intentFromForm(f).intent, comment: comment.trim(),
  });
  const ready = scope === 'env' ? env.trim() !== '' : scope === 'fleet' ? fleet.trim() !== '' : name.trim() !== '';

  const doPreview = async () => {
    const e = intentFromForm(f).error;
    setErr(e);
    if (e) return;
    setBusy(true);
    try { setPreview(await api.previewOpampConfig(form())); } catch (x) { setErr(humanize(x)); }
    setBusy(false);
  };
  const publish = () => {
    const b = form();
    write.mutate(() => (l
      ? api.reviseOpampConfig(l.id, { intent: b.intent, comment: b.comment, expectedRevision: l.revision })
      : api.createOpampConfig(b)), { onSuccess: onDone });
  };
  const error = err || (write.error ? humanize(write.error) : '');

  return (
    <Dialog open onOpenChange={o => { if (!o) onClose(); }}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-[680px]" aria-describedby={undefined}>
        <DialogHeader><DialogTitle>{preview ? 'Önizleme' : l ? `${l.name}: düzenle` : 'Yeni katman'}</DialogTitle></DialogHeader>
        {preview ? (
          <div className="flex flex-col gap-3">
            <ImpactLine impact={preview.impact} />
            {preview.impact.needsApproval && (
              <div className="text-[length:var(--fs-sm)] text-status-warn">
                {env.trim() ? 'Üretim ortamı' : 'Ortam seçilmedi, üretime de gidebilir'}: ikinci bir yönetici onaylayınca yayınlanır.
              </div>
            )}
            <BodyView before={current} body={preview.body} label="Yayınlanacak fark" />
            <Field label="Not" value={comment} maxLength={500} onChange={e => setComment(e.target.value)} />
            {error && <div role="alert" className="text-[length:var(--fs-sm)] text-status-critical">{error}</div>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => { setPreview(null); write.reset(); }}>Geri</Button>
              <Button type="button" disabled={write.isPending} onClick={publish}>{preview.impact.needsApproval ? 'Onaya gönder' : 'Yayınla'}</Button>
            </DialogFooter>
          </div>
        ) : (
          <form className="flex flex-col gap-3" onSubmit={e => { e.preventDefault(); void doPreview(); }}>
            {!l && (
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                <SelectField label="Kapsam" value={scope} onChange={e => setScope(e.target.value as OpampLayerScope)}>
                  <option value="env">Ortam</option><option value="fleet">Fleet</option><option value="base">Genel</option>
                </SelectField>
                {scope === 'base' && <Field label="Ad" value={name} maxLength={63} placeholder="ör. standart" onChange={e => setName(e.target.value)} />}
                {scope === 'fleet' && <Field label="Fleet" value={fleet} maxLength={63} onChange={e => setFleet(e.target.value)} />}
                <Field label="Ortam" value={env} maxLength={128} placeholder={scope === 'env' ? 'ör. test' : 'bütün ortamlar'} onChange={e => setEnv(e.target.value)} />
              </div>
            )}
            <IntentFields f={f} set={p => setF(prev => ({ ...prev, ...p }))} />
            {error && <div role="alert" className="text-[length:var(--fs-sm)] text-status-critical">{error}</div>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>Vazgeç</Button>
              <Button type="submit" disabled={busy || !ready}>Önizle</Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
