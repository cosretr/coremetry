import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { ButtonGroup } from '@/components/shadcn/button-group';
import { Badge } from '@/components/shadcn/badge';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { useConfirm } from '@/components/coremetry/Confirm';
import { api } from '@/lib/api';
import type { ChannelHealthRow, NotificationChannel } from '@/lib/types';
import { FlashBox, humanize } from './shared';
import { ChannelModal } from './ChannelModal';
import { readState } from '@/lib/readState';
import { fmtAgoNs } from '@/lib/utils';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { kindsSummary } from '@/lib/notifyKinds'; // v0.10.747
import type { Status } from '@/lib/statusTone';

// v0.9.875 (tutarlılık denetimi BT16) — bildirim kanalları paylaşılan
// primitife. Severity sıralaması SEVİYEYE göre (rozet sırası), alfabetik
// değil: "en gürültülü kanal hangisi" sorusu böyle cevaplanıyor.
const SEVERITY_RANK: Record<string, number> = { critical: 4, error: 3, warning: 2, info: 1 };

// v0.9.1278 — sağlık kaydı (kind, name) ile eşleşiyor: notification_log
// kanal ID'si TAŞIMIYOR, dolayısıyla YENİDEN ADLANDIRILAN bir kanal
// geçmişini kaybeder ve bir sonraki gönderime kadar "hiç gönderim yok"
// görünür. Bilinçli kabul — log'a channel_id eklemek dağıtık-güvenli bir
// ALTER + backfill demek, okuma tarafına kazancı yok.
const healthKey = (kind: string, name: string) => JSON.stringify([kind, name]);

// Sıralama: en kötü kanal en üste çıksın (naturalDir 'desc'). Hiç
// gönderim görmemiş kanal ile SAĞLIKLI kanal ayrı basamaklarda — "hiç
// denenmemiş" bir kanal "çalıştığı kanıtlanmış"tan daha şüphelidir.
function healthRank(h: ChannelHealthRow | undefined): number {
  if (!h) return -1;              // kayıt yok
  if (h.lastOk) return 0;         // sağlıklı
  return Math.max(1, h.consecFails);
}

// v0.10.942 (tablo standardı dilim 3) — eylemler `kind: 'actions'` kolonu;
// `minWidth = width` onu eski sabit `trailing` genişliğinde kilitler.
const channelCols = (health: Map<string, ChannelHealthRow>): ColumnDef<NotificationChannel>[] => [
  { id: 'name',   label: 'Name',                 sortValue: c => c.name, naturalDir: 'asc', width: 190 },
  { id: 'type',   label: 'Type',                 sortValue: c => c.type, naturalDir: 'asc', width: 130, keepWidth: true, mono: true },
  { id: 'target', label: 'Recipients / target',  sortValue: c => summarizeChannel(c), naturalDir: 'asc', flex: true, mono: true },
  { id: 'sev',    label: 'Min severity',         sortValue: c => SEVERITY_RANK[String(c.minSeverity).toLowerCase()] ?? 0, width: 130, keepWidth: true },
  { id: 'kinds',  label: 'Türler',               sortValue: c => kindsSummary(c.matchRules?.kinds), naturalDir: 'asc', width: 150 }, // v0.10.747
  { id: 'status', label: 'Status',               sortValue: c => (c.enabled ? 1 : 0), width: 100, keepWidth: true },
  { id: 'health', label: 'Sağlık',               sortValue: c => healthRank(health.get(healthKey(c.type, c.name))), naturalDir: 'desc', width: 175, keepWidth: true },
  { id: 'actions', label: 'Eylemler',            kind: 'actions', width: 210, minWidth: 210 },
];

// ── Channels tab ────────────────────────────────────────────────────────────

export function ChannelsTab() {
  const confirm = useConfirm();
  const qc = useQueryClient();
  const [items, setItems] = useState<NotificationChannel[] | null | undefined>(undefined);
  const [editing, setEditing] = useState<NotificationChannel | 'new' | null>(null);
  const [msg, setMsg] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);

  // v0.9.1278 — sağlık AYRI bir sorgu: kanal listesinin yükleme/hata/boş
  // ayrımını (K6, v0.9.858) hiç etkilemiyor. Sağlık okunamazsa kolon
  // sessizce '—' gösterir; sekme kilitlenmez. staleTime sunucu TTL'i
  // (60s) ile eşit — ES/CH maliyet disiplini.
  const health = useQuery({
    queryKey: ['channel-health'],
    queryFn: () => api.channelHealth(),
    staleTime: 60_000,
  });
  const healthMap = useMemo(() => {
    const m = new Map<string, ChannelHealthRow>();
    for (const h of health.data ?? []) m.set(healthKey(h.channelKind, h.channelName), h);
    return m;
  }, [health.data]);
  const capped = (health.data ?? []).some(h => h.capped);

  const cols = useMemo(() => channelCols(healthMap), [healthMap]);

  const refresh = () => {
    setItems(undefined);
    api.listChannels().then(d => setItems(d ?? [])).catch(() => setItems(null));
  };
  useEffect(refresh, []);

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Tri-state aynı (v0.9.858: hata ≠ hiç kanal yok);
  // ↻ aynı `refresh`.
  const rs = readState(items);
  const tableState: DataTableStateInput<NotificationChannel> =
    rs === 'loading' ? { kind: 'loading' }
    : rs === 'error' ? {
      kind: 'error', onRetry: refresh,
      message: 'Kanallar okunamadı — bu bir hata, boş liste değil; mevcut kanallar hâlâ yapılandırılmış olabilir.',
    }
    : { kind: 'empty', message: 'Henüz kanal yok — alarm bildirimleri almaya başlamak için bir tane oluştur.' };

  // Sunucu 60s cache'liyor; test gönderiminden sonra ?refresh=1 ile
  // ATLAYARAK okuyoruz, yoksa operatör "Test" basıp rozetin bir dakika
  // boyunca kıpırdamadığını görürdü.
  const refreshHealth = async () => {
    try { qc.setQueryData(['channel-health'], await api.channelHealth(true)); }
    catch { /* sağlık tavsiye niteliğinde — testin sonucunu maskeleme */ }
  };

  const onDelete = async (c: NotificationChannel) => {
    if (!await confirm({
      title: 'Bildirim kanalı silinsin mi?',
      body: <><b>{c.name}</b> kanalı silinecek. Bu kanala yönlendirilmiş alert
        kuralları bildirimlerini SESSİZCE kaybeder.</>,
      confirmLabel: 'Kanalı sil',
      danger: true,
    })) return;
    try { await api.deleteChannel(c.id); refresh(); }
    catch (err) { setMsg({ kind: 'err', text: humanize(err) }); }
  };
  const onTest = async (c: NotificationChannel) => {
    setMsg(null);
    try {
      await api.testChannel(c.id);
      setMsg({ kind: 'ok', text: `Test sent through "${c.name}".` });
    } catch (err) {
      setMsg({ kind: 'err', text: humanize(err) });
    }
    // İKİ yolda da tazele: BAŞARISIZ test tam olarak rozeti kırmızıya
    // çeviren gönderimdir (notification_log başarıyı da hatayı da yazar),
    // dolayısıyla "Test" butonu canlı bir doğrulama aracına dönüşüyor.
    await refreshHealth();
  };

  // Hücreler — coremetry/DataTable `renderCell`; içerik/ipucu eski
  // DataTableCell'lerin aynısı (çocuk verilince değer ipucu basılmadığından
  // kırpılan dizgeler `title`'ı kendi span'inde taşır).
  const channelCell = (c: NotificationChannel, col: string): ReactNode => {
    switch (col) {
      case 'name': return <b>{c.name}</b>;
      case 'type': return <span title={c.type}>{c.type}</span>;
      case 'target': { const t = summarizeChannel(c); return <span title={t}>{t}</span>; }
      case 'sev': return <StatusBadge status={severityStatus(c.minSeverity)}>{c.minSeverity.toUpperCase()}</StatusBadge>;
      case 'kinds': return <span title="Kanalın aldığı olay türleri (boş = hepsi)">{kindsSummary(c.matchRules?.kinds)}</span>;
      // v0.10.929 (K5) — açık/kapalı bir ayar durumu: iki uç da nötr.
      case 'status': return <Badge variant="secondary">{c.enabled ? 'ON' : 'OFF'}</Badge>;
      case 'health': return (
        <HealthCell
          h={healthMap.get(healthKey(c.type, c.name))}
          state={health.isError ? 'error' : health.isPending ? 'loading' : 'ready'}
        />
      );
      case 'actions': return (
        // R9 (D5): satır eylemleri ghost `sm`, aynı üç eylem aynı sırada.
        <ButtonGroup aria-label={`${c.name} actions`} className="ml-auto">
          <Button variant="ghost" size="sm" onClick={() => onTest(c)}>Test</Button>
          <Button variant="ghost" size="sm" onClick={() => setEditing(c)}>Edit</Button>
          <Button variant="ghost-danger" size="sm" onClick={() => onDelete(c)}>Delete</Button>
        </ButtonGroup>
      );
      default: return null;
    }
  };

  return (
    <div>
      {/* Faz 2 dilim 1 R9 (D5): ham `.controls` araç çubuğu düz flex satırı;
          görünümün TEK birincil eylemi (+ New channel) sağda kalır. */}
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <p className="m-0 text-[length:var(--fs-md)] text-(--text2)">
          Channels receive Problem alerts whenever the evaluator or anomaly detector opens a new incident.
        </p>
        <Button className="ml-auto" onClick={() => setEditing('new')}>+ New channel</Button>
      </div>

      {msg && <FlashBox kind={msg.kind}>{msg.text}</FlashBox>}

      {/* v0.9.858 (UX denetimi K6) — hata "No channels yet" olarak
          sunuluyordu: operatör var olan kanalların üstüne yeni kanal
          kurmaya yönlendiriliyordu. v0.10.954 — durum satırı tablonun içinde. */}
      <div className="table-wrap">
        <DataTable<NotificationChannel> storageKey="settings-channels" columns={cols} rows={items ?? []}
          sort={{ initial: { id: 'name', dir: 'asc' } }} state={tableState} getRowKey={c => c.id}
          // Kapak-fetch tavanına çarpıldığında sayılar bir ALT sınır;
          // dürüstlük başlıkta da duruyor, yalnız satır tooltip'inde
          // değil (operatör kolonu okurken tavanı bilmeli).
          renderHeader={c => (c.id === 'health' && capped
            ? <span title="Son 5000 gönderim kaydıyla sınırlı — ardışık hata sayıları bir ALT sınırdır.">Sağlık ⚠</span>
            : c.label)}
          renderCell={(c, col) => channelCell(c, col.id)} />

      </div>

      {editing && (
        <ChannelModal
          initial={editing === 'new' ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={() => { setEditing(null); refresh(); }}
        />
      )}
    </div>
  );
}

function summarizeChannel(c: NotificationChannel): string {
  if (c.type === 'email') return (c.config.recipients ?? []).join(', ') || '(none)';
  if (c.type === 'slack' || c.type === 'mattermost') return c.config.webhookUrl ?? '(no webhook)';
  if (c.type === 'teams') return c.config.webhookUrl ?? '(no webhook)';
  if (c.type === 'zoomchat') {
    // New OAuth-shape channels read the chat channel JID; legacy
    // ones still carry the webhook URL — show whichever exists so
    // the operator can spot which channels still need migration.
    // Proxy hosts get appended in parens so the list view shows
    // a non-default routing target without expanding the row.
    const proxy = c.config.apiBaseUrl ? ` via ${c.config.apiBaseUrl}` : '';
    if (c.config.channelId) return `channel: ${c.config.channelId}${proxy}`;
    if (c.config.toContact) return `DM: ${c.config.toContact}${proxy}`;
    if (c.config.webhookUrl) return '⚠ legacy webhook — please reconfigure';
    return '(not configured)';
  }
  if (c.type === 'webhook') return c.config.url ?? '(no url)';
  if (c.type === 'whatsapp') return (c.config.to ?? []).join(', ') || '(no recipients)';
  return '';
}

// v0.9.1278 — kanalın SON gönderim sonucu. Üç durum, üç rozet:
// kayıt yok (gri) · son gönderim OK (yeşil + ne kadar önce) · son
// gönderim hatalı (kırmızı + ardışık hata sayısı, tooltip'te tam hata
// metni). Sağlık okunamadıysa sessizce '—' — kanal listesi okunabilmiş
// durumda ve sekmeyi ikinci bir hata kutusuyla boğmuyoruz.
function HealthCell({ h, state }: { h?: ChannelHealthRow; state: 'loading' | 'error' | 'ready' }) {
  if (state === 'error') return <span className="text-(--text2)" title="Kanal sağlığı okunamadı">—</span>;
  if (state === 'loading') return <span className="text-(--text2)">…</span>;
  if (!h) {
    return (
      <Badge variant="secondary" title="Son 30 günde bu kanal üzerinden hiç gönderim kaydı yok. “Test” ile doğrulayın.">
        hiç gönderim yok
      </Badge>
    );
  }
  const when = fmtAgoNs(h.lastAt);
  const cappedNote = h.capped ? '\nNot: son 5000 kayıtla sınırlı — sayı bir ALT sınırdır.' : '';
  if (h.lastOk) {
    // v0.10.929 (K5) — sağlıklı kanal nötr; renk yalnız HATA ×N'de.
    return (
      <span title={`Son başarılı gönderim: ${when}${cappedNote}`}>
        <Badge variant="secondary">OK</Badge>
        {' '}
        <span className={WHEN}>{when}</span>
      </span>
    );
  }
  return (
    <span title={`Son hata (${when}): ${h.lastError || '(hata metni yok)'}${cappedNote}`}>
      <StatusBadge status="critical">HATA ×{h.consecFails}</StatusBadge>
      {' '}
      <span className={WHEN}>{when}</span>
    </span>
  );
}

const WHEN = 'text-[length:var(--fs-sm)] text-(--text2)';

// Faz 2 dilim 1 R9 (D7): yerel `SeverityBadge` kopyası (denetim §4.3)
// silindi; rozet StatusBadge, eşleme aynı (critical → kırmızı, warning →
// sarı, geri kalan → bilgi).
function severityStatus(s: string): Status {
  return s === 'critical' ? 'critical' : s === 'warning' ? 'warn' : 'info';
}
