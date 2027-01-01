import { isUnread } from '@/lib/unreadParts';
import { useMemo, useState } from 'react';
import { attrKeyWindowParams } from '@/lib/attrKeyWindow';
import { useUrlRange } from '@/lib/useUrlRange';
import { useQuery } from '@tanstack/react-query';
import { Combobox } from '@/components/Combobox';
import { Button, Chip } from '@/components/ui';
import { api } from '@/lib/api';
import { scopedKey } from '@/lib/useAttributeKeys';
import { MAX_SPLIT_KEYS } from '@/lib/splitKeys';
import { useDebouncedValue } from '@/lib/perf/useDebouncedValue';
import { useT } from '@/lib/i18n';
import { serviceContext } from './model';
import { SUGGESTED_GROUPBY } from './presets';

// SplitByPicker — group-by chips + a server-suggested key combobox
// (explore-v2 Phase 2). Suggestions merge the curated SUGGESTED_GROUPBY
// palette with the keys actually observed on recent spans
// (api.attributeKeys — plan ground-truth #8). The fetch is shared across
// every query row via one react-query key, 60s stale.

// useSplitKeyOptions — bölme anahtarı önerileri (sunucudan, 200 anahtar tavanı).
// Boyutlar görünümünün çubuğu da (DimensionBar) aynı listeyi okur. Servis
// belliyse yalnız o servisin anahtarları; servis adı yazılırken istek atılmaz.
export function useSplitKeyOptions(value: string[], metric?: string, service?: string): { options: string[]; failed: boolean } {
  const metricMode = !!metric?.trim();
  // v0.9.953 (F3/Ö14c) — keşif penceresi sayfanın aralığından, BASAMAKLI.
  // Basamak hem sunucu cache anahtarına hem react-query anahtarına aynen
  // giriyor: serbest bir pencere ikisini de her dokunuşta ıskalatırdı
  // (v0.8.270).
  // useMemo ŞART (v0.9.956, v0.5.184 sınıfı): attrKeySince içeride
  // timeRangeToNs çağırıyor ve o da preset aralıklarda now() okuyor.
  // Çıplak çağrı bugün zararsız görünüyor (snapSince beş basamağa
  // yuvarladığı için dize sabit kalıyor, yani sorgu anahtarı oynamıyor)
  // AMA yasak olan ŞEKLİN kendisi: basamak listesi bir gün incelirse
  // aynı satır sessizce sonsuz refetch'e döner.
  const [range] = useUrlRange();
  const attrWindow = useMemo(() => attrKeyWindowParams(range), [range]);
  // Sorgu anahtarı pencerenin İMZASI — nesnenin kendisi her render'da yeni
  // referans olurdu ve React Query onu her seferinde yeni bir sorgu sayardı.
  const winSig = JSON.stringify(attrWindow);
  const spanService = useDebouncedValue(metricMode ? '' : service ?? '', 400);
  const keysQ = useQuery({
    queryKey: ['attribute-keys', winSig, spanService],
    queryFn: () => api.attributeKeys(attrWindow, 200, spanService ? JSON.stringify(serviceContext(spanService)) : undefined),
    staleTime: 60_000,
    enabled: !metricMode,
  });
  const metricKeysQ = useQuery({
    queryKey: ['metric-attr-keys', metric ?? '', service ?? ''],
    queryFn: () => api.metricAttrKeys(metric!.trim(), service ?? ''),
    staleTime: 60_000,
    enabled: metricMode,
  });

  const options = useMemo(() => {
    const seen = new Set(value);
    const out: string[] = [];
    if (metricMode) {
      // Yalnız gerçek etiketler — span paleti burada tahmin olurdu.
      for (const k of metricKeysQ.data ?? []) {
        if (!seen.has(k)) { out.push(k); seen.add(k); }
      }
      return out;
    }
    for (const k of SUGGESTED_GROUPBY) {
      if (!seen.has(k)) { out.push(k); seen.add(k); }
    }
    for (const row of keysQ.data ?? []) {
      // Kaynak özniteliği `resource.` önekiyle: öneksiz ad span özniteliğinde
      // aranır ve tek boş grup döner (Y5). Süzgeç önerileriyle aynı ad.
      const k = scopedKey(row);
      if (!seen.has(k)) { out.push(k); seen.add(k); }
    }
    return out;
  }, [keysQ.data, metricKeysQ.data, metricMode, value]);
  return { options, failed: isUnread(metricMode ? metricKeysQ : keysQ) };
}

export function SplitByPicker({ value, onChange, metric, service }: {
  value: string[];
  onChange: (keys: string[]) => void;
  /**
   * v0.9.1200 — metrik-kaynak modu: split önerileri span taramasından değil
   * o metrikte GÖRÜLMÜŞ etiketlerden (metricAttrKeys — metricsource seam'i,
   * VM'de /api/v1/labels). Span paleti (http.route vb.) metrik etiketi
   * olmayabilir ve VM'de sessizce hiç eşleşmezdi.
   */
  metric?: string;
  /** Sorgunun servisi: öneriler ona göre gelir. */
  service?: string;
}) {
  const [draft, setDraft] = useState('');
  const metricMode = !!metric?.trim();
  const tn = useT();
  // Sınır yalnız EKLEMEYİ kapatır; 3'ten çok boyutlu eski sorgu olduğu gibi durur.
  const full = !metricMode && value.length >= MAX_SPLIT_KEYS;

  const { options, failed } = useSplitKeyOptions(value, metric, service);

  const add = (k: string) => {
    const t = k.trim();
    if (!t || value.includes(t) || full) return;
    onChange([...value, t]);
    setDraft('');
  };

  return (
    <>
      {/* v0.10.924 — buton bütünlüğü Faz 2: elle `.fb-chip` + ham ✕ yerine
          Chip onRemove — atomun ×'i (`.btn-chip-x`) `.fb-chip-x`le aynı kural. */}
      {value.map(k => (
        <Chip key={k} pill removeLabel={tn('fb.menu.remove')}
          onRemove={() => onChange(value.filter(x => x !== k))}>
          <b>{k}</b>
        </Chip>
      ))}
      {full
        ? <span style={{ color: 'var(--text3)', fontSize: 12 }}>{tn('exploreP.cfg.splitMax').replace('{n}', String(MAX_SPLIT_KEYS))}</span>
        : (
          <Combobox value={draft} onChange={setDraft}
            options={options} status={failed ? 'error' : undefined}
            placeholder={tn('exploreP.cfg.splitAdd')} width={140}
            onEnter={() => add(draft)} />
        )}
      {draft && !full && (
        <Button variant="secondary" onClick={() => add(draft)}>{tn('exploreP.dims.add')}</Button>
      )}
    </>
  );
}
