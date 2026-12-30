// Trace saklama kartı (Settings → Pipeline, en üstte). Üç sayı: ilk gün %100,
// sonraki günler %N, toplam saklama. Operatör isteği 2026-12-17: "ayarlar çok
// karışık, Pipeline'da bu basitlikte olsun".
//
// shadow ("Yalnız ölç") hiçbir şey silmez; on gerçek silmedir ve onaysız
// kaydedilmez (sunucu da confirmDelete ister). Saklama süresi Data retention
// sekmesindeki Spans ayarının AYNISIDIR (retention.spans), ikinci bir ayar değil.
import { useEffect, useState } from 'react';
import { uiT } from '@/lib/i18n';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { useConfirm } from '@/components/coremetry/Confirm';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { Field } from '@/components/coremetry/Field';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Spinner } from '@/components/Spinner';
import { api, apiErrorDetail } from '@/lib/api';
import { fmtBytes, fmtNum, tsLong } from '@/lib/utils';
import type { TraceThinningStatus } from '@/lib/types';
import { FlashBox } from './shared';
import { classShares, deletesMore, partitionDay, pct, rowNumbers, thinRows, validateThinning, type ThinningForm, type ThinRow } from './traceThinning';

const QK = ['admin-trace-thinning'];

const COLS: ColumnDef<ThinRow>[] = [
  { id: 'day', label: 'Gün', width: 110, minWidth: 110, priority: 1, sortValue: r => r.day },
  { id: 'state', label: 'Durum', width: 140, minWidth: 130, priority: 1, sortValue: r => r.run?.stage ?? '' },
  { id: 'spans', label: 'Span', width: 100, minWidth: 80, numeric: true, priority: 2, sortValue: r => rowNumbers(r)?.spans ?? -1 },
  { id: 'bytes', label: 'Disk', width: 100, minWidth: 80, numeric: true, priority: 2, sortValue: r => rowNumbers(r)?.bytes ?? -1 },
  { id: 'keep', label: 'Kalan span', width: 110, minWidth: 100, numeric: true, priority: 1, sortValue: r => rowNumbers(r)?.keepPct ?? -1 },
  { id: 'saved', label: 'Kazanç', width: 100, minWidth: 80, numeric: true, priority: 1, sortValue: r => rowNumbers(r)?.saved ?? -1 },
  { id: 'imp', label: 'Hatalı / bağlı / yavaş', width: 190, minWidth: 180, numeric: true, priority: 3,
    sortValue: r => (r.est?.byClass.error?.traces ?? 0) + (r.est?.byClass.ref?.traces ?? 0) + (r.est?.byClass.slow?.traces ?? 0) },
  { id: 'note', label: 'Ölçüm', width: 260, minWidth: 140, flex: true, priority: 3 },
];

const formOf = (d: TraceThinningStatus): ThinningForm => ({
  mode: d.settings.mode, fullDays: String(d.settings.fullDays), keepPercent: String(d.settings.keepPercent), retentionDays: String(d.retentionDays),
});

function StatusLine({ d }: { d: TraceThinningStatus }) {
  const { settings: s, run, totals: t } = d;
  if (s.mode === 'on' || run.doneDays > 0) {
    return (
      <>
        <b>{run.doneDays} gün inceltildi, {fmtBytes(run.bytesSaved)} yer açıldı.</b>
        {run.active && ` Şu an ${partitionDay(run.active)} işleniyor.`}
        {run.note && ` ${run.note}`}
        {s.mode !== 'on' && ' İnceltme kapalı, yeni gün işlenmiyor.'}
      </>
    );
  }
  if (s.mode === 'shadow') {
    return t.days > 0
      ? <><b>Açılırsa yaklaşık {fmtBytes(t.bytesSaved)} yer açılır</b> (%{pct(t.bytesSaved, t.bytes)}). {t.days}/{d.bandDays} gün ölçüldü, hiçbir şey silinmedi.</>
      : <>Ölçüm başladı, ilk gün 10 dakika içinde gelir. Hiçbir şey silinmez.</>;
  }
  return <>Kapalı: bütün trace&apos;ler {d.retentionDays} gün saklanıyor.</>;
}

export function TraceThinningCard() {
  const qc = useQueryClient();
  const confirm = useConfirm();
  const q = useQuery({ queryKey: QK, queryFn: () => api.traceThinningStatus(), staleTime: 60_000 });
  const d = q.data;
  const [f, setF] = useState<ThinningForm | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const [days, setDays] = useState(false);
  const saved = d ? JSON.stringify(formOf(d)) : '';
  useEffect(() => { if (saved) setF(JSON.parse(saved) as ThinningForm); }, [saved]);

  if (q.isError) return <FlashBox kind="err">Trace saklama ayarı okunamadı: {apiErrorDetail(q.error).message}</FlashBox>;
  if (!d || !f) return <Spinner />;

  const errs = validateThinning(f);
  const dirty = JSON.stringify(f) !== saved;
  const set = (p: Partial<ThinningForm>) => { setF({ ...f, ...p }); setMsg(null); };
  const save = async () => {
    const more = deletesMore(d.settings, d.retentionDays, f);
    if ((more.thin || more.retention) && !await confirm({
      title: 'Eski trace\'ler kalıcı olarak silinsin mi?',
      body: (
        <>
          {more.thin && <p>Bugün ve önceki {f.fullDays} gün dokunulmadan kalır. Daha eski günlerde trace&apos;lerin yalnız <b>%{f.keepPercent}</b> kadarı ile hatalı, çok yavaş ve bir probleme, paylaşıma ya da CoSRE konuşmasına bağlı olanlar kalır.</p>}
          {more.retention && <p><b>{f.retentionDays} günden</b> eski trace&apos;lerin tamamı silinir (şu an {d.retentionDays} gün).</p>}
          <p>Silinen trace geri getirilemez.</p>
        </>
      ),
      confirmLabel: 'Kaydet ve sil',
      danger: true,
    })) return;
    setBusy(true); setMsg(null);
    try {
      if (Number(f.retentionDays) !== d.retentionDays) {
        await api.putRetention({ spans: `${Number(f.retentionDays)}d`, logs: '', metrics: '', profiles: '' });
      }
      const next = await api.traceThinningSave({
        mode: f.mode, keepPercent: Number(f.keepPercent), fullDays: Number(f.fullDays), ...(f.mode === 'on' ? { confirmDelete: true } : {}),
      });
      qc.setQueryData(QK, next);
      setMsg({ kind: 'ok', text: 'Kaydedildi' });
    } catch (e) {
      setMsg({ kind: 'err', text: apiErrorDetail(e).message });
      void q.refetch();
    } finally { setBusy(false); }
  };

  const shares = classShares(d.totals.byClass, d.totals.keepTraces);
  return (
    <div className="card-static">
      {/* i18n-exempt: Türkçe metin; dil sayacı Türkçe harf görmediği için İngilizce sayıyor */}
      <h2 className="mb-1 text-[length:var(--fs-lg)] font-semibold">Trace saklama</h2>
      <p className="mb-3.5 text-[length:var(--fs-sm)] text-(--text2)">
        Hatalı, çok yavaş ve bir probleme bağlı trace&apos;ler saklama süresi boyunca hep kalır.
      </p>
      <div className="flex flex-wrap items-start gap-x-4 gap-y-3">
        <Field small label="İlk kaç gün %100" type="number" min={1} max={89} value={f.fullDays} error={errs.fullDays}
          hint={`bugün ve önceki ${f.fullDays || '…'} gün`} onChange={e => set({ fullDays: e.target.value })} />
        <Field small label="Sonraki günler (%)" type="number" min={1} max={100} value={f.keepPercent} error={errs.keepPercent}
          onChange={e => set({ keepPercent: e.target.value })} />
        <Field small label="Toplam saklama (gün)" type="number" min={1} value={f.retentionDays} error={errs.retentionDays}
          onChange={e => set({ retentionDays: e.target.value })} />
      </div>
      <div className="mt-3.5 flex flex-wrap items-center gap-3">
        <SegmentedControl<ThinningForm['mode']> aria-label="İnceltme" size="sm" value={f.mode} onChange={mode => set({ mode })}
          options={[
            { value: 'off', label: 'Kapalı', title: 'Her şey saklama süresi boyunca kalır' },
            { value: 'shadow', label: 'Yalnız ölç', title: 'Kazanılacak yeri ölçer, hiçbir şey silmez' },
            { value: 'on', label: 'Açık', title: 'Eski trace\'leri siler' },
          ]} />
        <Button type="button" size="sm" loading={busy} disabled={!dirty || Object.keys(errs).length > 0} onClick={() => void save()}>{uiT('ui.m.save')}</Button>
      </div>
      {msg && <div className="mt-3"><FlashBox kind={msg.kind}>{msg.text}</FlashBox></div>}
      <p className="mt-3.5 text-[length:var(--fs-sm)] text-(--text2)" data-testid="thinning-status"><StatusLine d={d} /></p>
      {(d.run.lastError || d.lastError) && (
        <p className="cell-err mt-1 text-[length:var(--fs-sm)]">Son hata: {d.run.lastError || d.lastError}</p>
      )}
      <div className="mt-4">
        <CollapsedSection title="Gün gün" open={days} onOpenChange={setDays} source="trace_summary_5m · system.parts"
          summary={`${thinRows(d.days, d.run.days).length} gün`}
          meta={d.lastRunAt ? `son ölçüm ${tsLong(d.lastRunAt * 1e6)}` : undefined}>
          {d.totals.days > 0 && (
            <div className="mb-2 flex flex-wrap items-center gap-2">
              {shares.map(s => <span key={s.id} className="badge b-gray" title={s.hint}>{s.label} %{s.share} ({fmtNum(s.traces)})</span>)}
            </div>
          )}
          <div className="table-wrap mb-3">
          <DataTable<ThinRow> storageKey="admin-trace-thinning-days" columns={COLS} rows={thinRows(d.days, d.run.days)} ariaLabel="Gün gün trace inceltme"
            getRowKey={r => r.day}
            sort={{ initial: { id: 'day', dir: 'desc' } }}
            state={{ kind: 'empty', message: d.settings.mode === 'off' ? 'Kapalı: ölçülen ya da inceltilen gün yok.' : 'Henüz gün yok.' }}
            renderCell={(r, c) => {
              const n = rowNumbers(r);
              switch (c.id) {
                case 'day': return r.day;
                case 'state': return <DayState r={r} />;
                case 'spans': return n ? fmtNum(n.spans) : '—';
                case 'bytes': return n ? fmtBytes(n.bytes) : '—';
                case 'keep': return n ? `%${n.keepPct}` : '—';
                case 'saved': return n ? fmtBytes(n.saved) : '—';
                case 'imp': return r.est && !r.est.failed
                  ? `${fmtNum(r.est.byClass.error?.traces ?? 0)} / ${fmtNum(r.est.byClass.ref?.traces ?? 0)} / ${fmtNum(r.est.byClass.slow?.traces ?? 0)}` : '—';
                case 'note': return <DayNote r={r} />;
              }
              return null;
            }} />
          </div>
        </CollapsedSection>
      </div>
    </div>
  );
}

function DayState({ r }: { r: ThinRow }) {
  switch (r.run?.stage) {
    case 'done': return <>inceltildi (%{r.run.percent})</>;
    case 'keep': return <>hazırlanıyor</>;
    case 'delete': return <>siliniyor</>;
    case 'failed': return <span className="cell-err">yarın denenecek</span>;
  }
  return <span className="text-(--text3)">{r.est?.failed ? 'ölçülemedi' : 'tahmin'}</span>;
}

function DayNote({ r }: { r: ThinRow }) {
  if (r.run?.err) return <span className="cell-err" title={r.run.err}>{r.run.err}</span>;
  if (!r.est) return <>—</>;
  if (r.est.failed) return <span className="cell-err" title={r.est.note}>{r.est.note}</span>;
  return (
    <span className="text-(--text3)" title={r.est.note || undefined}>
      {`örnek ${fmtNum(r.est.sampledTraces)} trace · 1/${r.est.sampleDen} · ${r.est.elapsedMs} ms · bağlantılı ${r.est.refsInDay}${r.est.refsTruncated ? ' (sınırda)' : ''}`}{r.est.note ? ` · ${r.est.note}` : ''}
    </span>
  );
}
