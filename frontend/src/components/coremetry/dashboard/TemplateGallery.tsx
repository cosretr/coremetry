// coremetry/dashboard/TemplateGallery — v0.10.1997 (Dashboards Faz 3 dilim
// 3.3; audit §5.5, mockup görünüm 4 "Şablondan oluştur").
//
// Tek satır, dört MetricsQL şablonu; tablo birincil kalır (audit §5.2
// "Şablon şeridi"). Her kartta panel sayısı ve ön kontrol sonucu: gereken
// metriklerin hepsi var / eksik sayısı ve adları (tam liste ipucunda) / denetlenemedi. Eksik metrik
// kurulumu ENGELLEMEZ — operatör hangi panelin boş kalacağını bilerek alır.
// Yalnız editor+ çizer (kurulum yazma eylemi); liste açılınca bir kez
// okunur, polling yok (sunucu 5 dk önbellek).
import { apiErrorText } from '@/lib/apiErrorText';
import { useState } from 'react';
import { useNavigate } from 'react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Badge } from '@/components/shadcn/badge';
import { Button } from '@/components/shadcn/button';
import { api } from '@/lib/api';
import { toast } from '@/lib/toast';
import type { DashboardTemplate } from '@/lib/types';
import { currentLang, t, tf, useLang, type Lang } from '@/lib/i18n';
import { stdMsgView } from '@/lib/problemStandardView';

/** SAF: kartın ön kontrol satırı. */
export function templateStatus(tpl: DashboardTemplate, lang: Lang = currentLang()): { tone: 'ok' | 'warn' | 'muted'; text: string } {
  if (tpl.missing.length > 0) return { tone: 'warn', text: tf('ui.g.metricsMissing', lang, { n: tpl.missing.length }) };
  if (!tpl.checked) return { tone: 'muted', text: t('ui.g.theRequiredMetricsCouldNot', lang) };
  return { tone: 'ok', text: t('ui.g.requiredMetricsPresent', lang) };
}

// Şablon metni sunucudan Türkçe gelir; EN arayüz şablon kimliğiyle katalogdan
// çizer (std.m.tpl.*). Bilinmeyen kimlik / etiket sunucu metniyle kalır.
export const templateDescription = (tpl: DashboardTemplate, lang: Lang): string =>
  stdMsgView({ k: `tpl.${tpl.id}.desc` }, tpl.description, lang).text;
/** Kartın ipucu: açıklama, altında eksik metriklerin tam listesi (satır başına bir ad). */
export const templateTitle = (tpl: DashboardTemplate, lang: Lang): string => [
  templateDescription(tpl, lang),
  ...(tpl.missing.length > 0 ? [tf('ui.g.missing', lang, { a: tpl.missing.join('\n') })] : []),
].join('\n\n');
export const templateTags = (tpl: DashboardTemplate, lang: Lang): string[] =>
  tpl.tags.map(x => stdMsgView({ k: `tpl.tag.${x}` }, x, lang).text);

export function TemplateGallery() {
  const lang = useLang();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [busy, setBusy] = useState<string | null>(null);
  const q = useQuery({
    queryKey: ['dashboards', 'templates'],
    queryFn: ({ signal }) => api.dashboardTemplates(signal),
    staleTime: 5 * 60_000,
  });
  const create = async (t: DashboardTemplate) => {
    if (busy) return;
    setBusy(t.id);
    try {
      const d = await api.createDashboardFromTemplate(t.id);
      await qc.invalidateQueries({ queryKey: ['dashboards', 'list'] });
      toast.success(tf('ui.g.wasCreatedFromTheTemplate', lang, { a: d.name }));
      navigate(`/dashboard?id=${encodeURIComponent(d.id)}`);
    } catch (e) {
      toast.error(tf('ui.g.couldNotCreateFromThe', lang, { e: apiErrorText(e) }));
    } finally {
      setBusy(null);
    }
  };

  if (q.isError) return null; // galeri yardımcı; hata listeyi gölgelemez
  const items = q.data?.templates ?? [];
  return (
    <section aria-label={t('ui.t.createFromTemplate', lang)} className="mb-3 flex flex-col gap-1.5">
      <h2 className="text-sm font-semibold">
        {t('ui.t.createFromTemplate', lang)} <span className="font-normal text-muted-foreground">{t('ui.t.metricsqlPanelsRequiredMetrics', lang)}</span>
      </h2>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
        {q.isLoading
          ? <p className="text-xs text-muted-foreground">{t('ui.t.loadingTemplates', lang)}</p>
          : items.map(tpl => {
            const st = templateStatus(tpl, lang);
            return (
              <Button key={tpl.id} type="button" variant="outline" loading={busy === tpl.id}
                className="h-auto flex-col items-start gap-0.5 px-3 py-2 text-left whitespace-normal"
                title={templateTitle(tpl, lang)} onClick={() => void create(tpl)}>
                <span className="font-semibold">{tpl.name}</span>
                <span className="text-xs font-normal text-muted-foreground">{tpl.panelCount} panel · {templateTags(tpl, lang).join(', ')}</span>
                {st.tone === 'warn'
                  ? <>
                    <Badge variant="outline" className="max-w-full truncate text-status-warning">{st.text}</Badge>
                    <span className="max-w-full truncate text-xs font-normal text-muted-foreground">{tpl.missing.join(', ')}</span>
                  </>
                  : <span className="text-xs font-normal text-muted-foreground">{st.text}</span>}
              </Button>
            );
          })}
      </div>
    </section>
  );
}
