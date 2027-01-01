// ServerLogsCard — sunucu logları tablosunun anahtarı ve durumu
// (docs/plans/server-logs-table-spec.md §4). Yazma yalnız admin (audit:
// settings.server_logs.update); viewer / editor durumu salt okunur görür.
// Saklama burada GÖSTERİLİR, tek düzenleme yeri Data retention sekmesi.
// Yoklama yok: açılışta bir okuma + "Yenile". Çevrilmez (yalnız TR).
import { useState } from 'react';
import { Link } from 'react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { CheckboxField } from '@/components/coremetry/Field';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { useConfirm } from '@/components/coremetry/Confirm';
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { count } from '@/lib/format/number';
import { tsMinute } from '@/lib/format/time';
import { uiT } from '@/lib/i18n';
import type { ServerLogsStatus } from '@/lib/types';
import { FlashBox, SettingsLoadError, humanize } from './shared';
import { retentionText, serverLogsState, serverLogsWarnings } from './serverLogsText';

const KEY = ['settings', 'server-logs'];
const BODY = 'text-[length:var(--fs-sm)] leading-relaxed';

export function ServerLogsCard({ isAdmin }: { isAdmin: boolean }) {
  const qc = useQueryClient();
  const confirm = useConfirm();
  const q = useQuery({ queryKey: KEY, queryFn: () => api.serverLogsSettings(), retry: false });
  const [busy, setBusy] = useState(false);
  const [flash, setFlash] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const s = q.data;
  if (!s) return q.isError ? <SettingsLoadError error={humanize(q.error)} onRetry={() => { void q.refetch(); }} /> : <Spinner />;

  const toggle = async (enabled: boolean) => {
    if (!await confirm({
      title: enabled ? 'Sunucu logları ayrı tabloya yazılsın mı?' : 'Sunucu logları ayrı tabloya yazılmasın mı?',
      confirmLabel: enabled ? 'Aç' : 'Kapat',
      body: enabled ? <EnableBody s={s} /> : <DisableBody s={s} />,
    })) return;
    setBusy(true); setFlash(null);
    try {
      qc.setQueryData(KEY, await api.putServerLogsSettings(enabled));
      setFlash({ kind: 'ok', text: `${enabled ? 'Açıldı' : 'Kapatıldı'}. Bütün podlar en geç 30 saniye içinde uygular.` });
    } catch (e) {
      const missing = e instanceof Error && e.message.startsWith('HTTP 409');
      setFlash({ kind: 'err', text: missing
        ? 'Açılmadı: server_logs tablosu henüz bütün ClickHouse sunucularında yok. Hiçbir şey değişmedi.'
        : `Değişmedi: ${humanize(e)}` });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card-static flex max-w-[720px] flex-col gap-3" data-testid="server-logs-card">
      <CheckboxField label="Sunucu loglarını ayrı tabloda tut" checked={s.settings.enabled} disabled={!isAdmin || busy}
        onCheckedChange={v => { void toggle(v); }}
        hint="Windows ajanının gönderdiği olay günlükleri ve uygulama logları. Varsayılan açık." />
      <div className={BODY} data-testid="server-logs-state">{serverLogsState(s)}</div>
      {serverLogsWarnings(s).map(w => (
        <div key={w.text} className={`${BODY} ${w.lost ? 'text-(--err)' : 'text-(--warn)'}`}>{w.text}</div>
      ))}
      <KeyValue items={[
        { k: 'Saklama', v: <>{s.retention.failed ? uiT('ui.m.k8sEvKeepUnread') : <>{retentionText(s.retention.value)}{s.retention.isDefault && ' (varsayılan)'}</>}
          {isAdmin && <> · <Link to="/settings/retention" className="sec">Değiştir</Link></>}</> },
        ...(s.settings.enabled && s.settings.enabledSince
          ? [{ k: 'Açıldığı zaman', v: tsMinute(Date.parse(s.settings.enabledSince) * 1e6) }] : []),
      ]} />
      <div className={`${BODY} text-(--text2)`} data-testid="server-logs-prereq">
        <b>Logların gelmesi için</b> merkezi Collector sunucu loglarını Coremetry&apos;nin OTLP adresine de yollamalı. Güncel ajan önemli
        Windows olaylarını kendiliğinden gönderir; olay günlüklerinin tamamı ve uygulama logları için ajanın ayar dosyasında <code>logs: on</code> yazmalı. Örnek ve sıralı adımlar: <code>docs/operator/server-logs.md</code>
      </div>
      <details className={BODY}>
        <summary className="cursor-pointer text-(--text2)">Ayrıntı</summary>
        <div className="mt-2 flex flex-col gap-2">
          <KeyValue labelWidth="wide" items={[
            { k: 'Tablo', v: !s.table.checked ? 'okunamadı' : `${s.table.withTable}/${s.table.replicas} ClickHouse sunucusunda var` },
            { k: 'Bu pod', v: s.pod.host, mono: true },
            { k: 'Kuyruk', v: s.pod.ingestRole ? `${count(s.pod.queued, 'tr')} / ${count(s.pod.capacity, 'tr')}` : 'bu pod log almıyor' },
            ...s.pod.topHosts.map(h => ({ k: h.host || '(adsız sunucu)', v: `${count(h.records, 'tr')} kayıt` })),
          ]} />
          <div className="text-(--text3)">Sayılar yalnız bu podundur ve pod yeniden başlayınca sıfırlanır.</div>
          <div><Button variant="outline" size="sm" disabled={q.isFetching} onClick={() => { void q.refetch(); }}>Yenile</Button></div>
        </div>
      </details>
      {flash && <FlashBox kind={flash.kind}>{flash.text}</FlashBox>}
    </div>
  );
}

function EnableBody({ s }: { s: ServerLogsStatus }) {
  return (
    <>
      Bundan sonra gelen sunucu logları {!s.retention.failed && `${retentionText(s.retention.value)} saklanan `}ayrı tabloya yazılır ve sunucu sayfasında oradan okunur.
      Eski loglar taşınmaz.
      {s.logsBackend === 'clickhouse' && (
        <div className="mt-2"><b>Dikkat:</b> yeni sunucu logları Loglar sayfasında, trace&apos;in Loglar sekmesinde ve log desenlerinde artık görünmez.</div>
      )}
    </>
  );
}

function DisableBody({ s }: { s: ServerLogsStatus }) {
  return (
    <>
      Yeni sunucu logları yine öbür loglarla aynı yoldan gider. Tablodaki kayıtlar silinmez, ama sunucu sayfasında görünmez;
      saklama süresi {!s.retention.failed && `(${retentionText(s.retention.value)}) `}dolunca silinir.
    </>
  );
}
