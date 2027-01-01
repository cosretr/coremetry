import { useState } from 'react';
import { Combobox } from '@/components/Combobox';
import { usePickerSearch } from '@/components/usePickerSearch';
import { api } from '@/lib/api';
import { tf, useLang } from '@/lib/i18n';

// Alarm formunun sunucu aramalı küçük seçicileri (Endpoint, ortam, cluster).
// Katalog indirilmez; yazılan değer serbesttir: listede görünmeyen ad reddedilmez.

const STEP_NS = 300e9;
/** Son `hours` saat, 5 dakikaya yuvarlı: aynı pencere sunucu önbelleğini paylaşır. */
function recentWindow(hours: number): { from: number; to: number } {
  const to = Math.ceil(Date.now() * 1e6 / STEP_NS) * STEP_NS;
  return { from: to - hours * 3600e9, to };
}

interface RemoteProps {
  value: string;
  onChange: (v: string) => void;
  label: string;
  placeholder?: string;
}

function Remote({ value, onChange, label, placeholder, scope, run }: RemoteProps & {
  scope: string;
  run: (q: string) => Promise<{ items: string[]; total: number }>; // i18n-exempt: tip imzası
}) {
  const lang = useLang();
  // Seçilmiş değer arama metni değildir: kutu yeniden açılınca öteki seçenekler de görünür.
  const [q, setQ] = useState('');
  const s = usePickerSearch(q, scope, run);
  const change = (v: string) => { setQ(s.itemsRef.current.includes(v) ? '' : v); onChange(v); };
  return (
    <Combobox value={value} onChange={change} options={s.items} serverFiltered resultCount={s.total} status={s.status}
      recentKey={scope} ariaLabel={label} placeholder={placeholder ?? label} width="100%"
      footer={s.total > s.items.length ? tf('alertsP.more', lang, { n: s.total - s.items.length }) : undefined} />
  );
}

/** Servisin son 6 saatte çağrılan uç noktaları (http.route), en çok 50 satır. */
export function EndpointPicker({ service, ...p }: RemoteProps & { service: string }) {
  return (
    <Remote {...p} scope={`alert-endpoint:${service}`} run={async q => {
      if (!service) return { items: [], total: 0 };
      const r = await api.endpoints({ ...recentWindow(6), service, search: q.trim() || undefined, limit: 50 });
      const items = [...new Set((r?.rows ?? []).map(x => x.path).filter(Boolean))];
      return { items, total: items.length };
    }} />
  );
}

export function EnvValuePicker(p: RemoteProps) {
  return (
    <Remote {...p} scope="alert-env" run={async q => {
      const r = await api.environments(q.trim());
      return { items: r.environments ?? [], total: r.total ?? r.environments?.length ?? 0 };
    }} />
  );
}

export function ClusterValuePicker(p: RemoteProps) {
  return (
    <Remote {...p} scope="alert-cluster" run={async q => {
      const w = recentWindow(6);
      const all = (await api.clusters(w.from, w.to)).clusters ?? [];
      const needle = q.trim().toLowerCase();
      const items = needle ? all.filter(c => c.toLowerCase().includes(needle)) : all;
      return { items, total: items.length };
    }} />
  );
}

/** Kafka istemcisinin etiket değerleri (topic, client_id), VictoriaMetrics'ten; en çok 50 satır. */
export function KafkaLabelPicker({ labelKey, producer, ...p }: RemoteProps & { labelKey: 'topic' | 'client_id'; producer: boolean }) {
  return (
    <Remote {...p} scope={`alert-kafka-${labelKey}:${producer ? 'p' : 'c'}`} run={async q => {
      const items = (await api.metricLabels(producer ? 'kafka.producer.record_error_rate' : 'kafka.consumer.records_lag_max', labelKey, '24h', q.trim(), 50, 'vm')) ?? [];
      return { items, total: items.length };
    }} />
  );
}
