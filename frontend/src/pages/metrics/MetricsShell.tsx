// pages/metrics/MetricsShell — v0.10.1863 (Metrics Explorer Faz 2 dilim 2.3;
// audit §1 öneri 1, mockup görünüm 1).
//
// /metrics = Metrics Explorer: bağlam çubuğu (başlık → Cluster → yenile →
// zaman seçici en sağda; ikinci cluster seçici YOK) + iki sekme: Sorgu
// (varsayılan, S2) ve Keşif. Paylaşılabilir görünümün tamamı URL'de:
// `?mx=` (model), `?tab=discover`, `?range=`, `?cluster=`.
//
// Eski URL biçimleri (lib/metricsExplorer/legacy.ts) açılışta BİR KEZ içe
// okunur ve URL'den silinir (replace) — `?mq=`, `?tab=promql&promql=`
// (CoSRE kanıt çipi), `?metric=` (Overview kapısı; S3: artık burada açılır),
// `?editor=0` (Keşif).
import { useEffect, useMemo, useRef } from 'react';
import { useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { PageShell } from '@/components/coremetry/PageShell';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/shadcn/tabs';
import { useAuthRole } from '@/components/AuthProvider';
import { useContextParams } from '@/hooks/useContextParams';
import { api } from '@/lib/api';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { parseMetricSource } from '@/lib/metricSource';
import type { ContextDim } from '@/lib/contextParams';
import { decodeMx, defaultMxModel, encodeMx, MX_PARAM, type MxModel } from '@/lib/metricsExplorer/model';
import { applyMxImport, importLegacyMetricsUrl } from '@/lib/metricsExplorer/legacy';
import { QueryTab } from './QueryTab';
import { DiscoverTab } from './DiscoverTab';
import { useT, uiT } from '@/lib/i18n';

const CTX_DIMS: ContextDim[] = ['range', 'cluster'];
const CTX_HIDDEN: ContextDim[] = ['service', 'namespace', 'compare'];

/** Rol yazma yetkisi: admin / editor (auth kapalıysa rol yok → sunucu karar verir). */
function canEditRole(role: string | undefined): boolean {
  return role === undefined || role === 'admin' || role === 'editor';
}

export function MetricsShell() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [sp, setSearchParams] = useSearchParams();
  const ctx = useContextParams({ defaultPreset: DEFAULT_RANGE_PRESET, applies: CTX_DIMS });
  const canEdit = canEditRole(useAuthRole());

  // Eski biçim → tek model (bir kez; ardından URL temiz).
  useEffect(() => {
    const imp = importLegacyMetricsUrl(sp);
    if (imp) setSearchParams(prev => applyMxImport(prev, imp), { replace: true });
  }, [sp, setSearchParams]);

  const raw = sp.get(MX_PARAM);
  const model = useMemo<MxModel>(() => decodeMx(raw) ?? defaultMxModel(), [raw]);
  // Tek tıkla sorgu değişimi (`push`) yeni geçmiş adımıdır: tarayıcı Geri önceki
  // sorguyu getirir. Yazma ve süzgeç düzenlemesi aynı kaydı günceller.
  const setModel = (next: MxModel, opts?: { push?: boolean }) => {
    const push = !!opts?.push && encodeMx(next) !== encodeMx(model);
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      const enc = encodeMx(next);
      if (enc === '{}') p.delete(MX_PARAM); else p.set(MX_PARAM, enc);
      return p;
    }, { replace: !push });
  };
  const tab = sp.get('tab') === 'discover' ? 'discover' : 'query';
  // Sekme basışı ve odağı aynı seçimi iki kez bildirebilir: tek geçmiş adımı.
  const askedTab = useRef(tab); askedTab.current = tab;
  const setTab = (t: string) => {
    if (t === askedTab.current) return;
    askedTab.current = t;
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      if (t === 'discover') p.set('tab', 'discover'); else p.delete('tab');
      return p;
    });
  };

  const trial = parseMetricSource(sp.toString());
  const capsQ = useQuery({
    queryKey: ['metrics-capabilities', trial ?? ''],
    queryFn: () => api.metricsCapabilities(),
    staleTime: 30_000,
  });

  return (
    <>
      <Topbar title={tn('nav.metrics')} context={{ ctx, hidden: CTX_HIDDEN }} />
      <PageShell>
        <Tabs value={tab} onValueChange={setTab} className="gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <TabsList variant="line" aria-label={tn('mx.x.sections')}>
              <TabsTrigger value="query">{uiT('ui.m.query')}</TabsTrigger>
              <TabsTrigger value="discover">{uiT('ui.m.discover')}</TabsTrigger>
            </TabsList>
            <span className="flex-1" />
            <SavedViewsBar page="metrics" variant="compact" size="sm" />
          </div>
          <TabsContent value="query">
            <QueryTab model={model} onModel={setModel} from={ctx.windowNs.from} to={ctx.windowNs.to}
              cluster={ctx.params.cluster} caps={capsQ.data} canEdit={canEdit} />
          </TabsContent>
          <TabsContent value="discover">
            <DiscoverTab from={ctx.windowNs.from} to={ctx.windowNs.to} cluster={ctx.params.cluster} caps={capsQ.data} canEdit={canEdit} />
          </TabsContent>
        </Tabs>
      </PageShell>
    </>
  );
}
