// ServicesFilters — /services liste şablonu yuvaları (liste şablonu FAZ 2, coremetry/ListPage):
// arama, ön süzgeçler, Diğer filtreler, kayıtlı görünümler, Reset, Search ve önceki-pencere kıyası.
// Değerler URL'de (useServicesPage); burada yalnız çizim ve teknoloji menüsü. Sıra ve hiza ListPage'de.
import { useMemo, useState } from 'react';
import { cn } from 'cn';
import { ServicePicker } from '@/components/ServicePicker';
import { friendlyLanguageName } from '@/components/ServiceRuntimeBadge';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { Button } from '@/components/ui/Button';
import { Button as ShButton } from '@/components/shadcn/button';
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/coremetry/overlay';
import { ClearableField } from '@/components/coremetry/ClearableField';
import type { ListPageProps } from '@/components/coremetry/ListPage';
import { ColumnsMenu } from '@/components/coremetry/ColumnsMenu';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { FIELD_SM, FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Input } from '@/components/shadcn/input';
import { Checkbox } from '@/components/shadcn/checkbox';
import { teamOptionsCI } from '@/lib/teamOptions';
import { tf, useLang, useT } from '@/lib/i18n';
import type { useServicesPage } from './useServicesPage';

type FilterState = Pick<ReturnType<typeof useServicesPage>,
  'uf' | 'setUf' | 'serviceFilter' | 'setServiceFilter' | 'apply' | 'reset' | 'pickerMeta' | 'catalog' | 'runtimes'
  | 'clusterOptions' | 'namespaceOptions' | 'compare' | 'setCompare' | 'sortBy' | 'dt' | 'source' | 'setSource'>;

type ServicesSlots = Pick<ListPageProps,
  'search' | 'filters' | 'filtersActive' | 'moreFilters' | 'saved' | 'actions' | 'primaryAction' | 'viewOptions'>;

// Hook sayfada hep bağlı: filtre satırı gizlenip geri gelirken (boş sonuçlu yeniden yükleme)
// teknoloji menüsünün açıklığı korunur.
export function useServicesFilters(p: FilterState): ServicesSlots {
  const tn = useT();
  const lang = useLang();
  const { uf, setUf, apply, reset } = p;
  // Takım seçenekleri katalogdan, büyük/küçük harf duyarsız tekil.
  const ownerTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(p.catalog).map(m => m.ownerTeam)), [p.catalog]);
  const sreTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(p.catalog).map(m => m.sreTeam)), [p.catalog]);
  // Teknoloji: rozet eşlemesindeki dillerden (yeni istek yok); URL'deki seçili değer listede yoksa da gösterilir.
  // Çoklu seçim (?tech=java,dotnet); boş = hepsi. Sayı = o dildeki servis sayısı.
  const techSel = useMemo(() => new Set(uf.tech ? uf.tech.split(',').filter(Boolean) : []), [uf.tech]);
  const techOptions = useMemo(() => {
    const n = new Map<string, number>();
    for (const rt of Object.values(p.runtimes ?? {})) {
      const l = (rt.language ?? '').trim().toLowerCase();
      if (l) n.set(l, (n.get(l) ?? 0) + 1);
    }
    for (const v of techSel) if (!n.has(v)) n.set(v, 0);
    return [...n].map(([value, count]) => ({ value, label: friendlyLanguageName(value) || value, count }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [p.runtimes, techSel]);
  const techAll = techSel.size === 0;
  const techText = techAll ? '' : techOptions.filter(o => techSel.has(o.value)).map(o => o.label).join(', ');
  const [techOpen, setTechOpen] = useState(false);
  const setTech = (v: string) => setUf({ tech: v });
  const locked = p.sortBy === 'p99Delta';
  const setTechSet = (s: Set<string>) => setTech(s.size === 0 || s.size === techOptions.length ? '' : [...s].sort().join(','));

  return {
    search: (
      <ServicePicker value={p.serviceFilter} onChange={p.setServiceFilter}
        onEnter={apply}
        placeholder="Filter services…" width={220} optionMeta={p.pickerMeta} />
    ),
    // Ön süzgeçler (list-page-audit §5.1): sahip ekip, teknoloji, yalnız hatalı.
    filtersActive: [uf.ownerTeam, !techAll, uf.err].filter(Boolean).length,
    filters: (
      <>
        {/* Takım seçimi sunucuda ad izin listesine çözülür: süzgeç tüm sayfalarda doğru. */}
        <ClearableField label={tn('services.f.ownerTeam')} value={uf.ownerTeam} onClear={() => setUf({ ownerTeam: '' })}>
          <NativeSelect size="sm" className={cn('svc-team-select', FIELD_SURFACE)} aria-label={tn('services.col.team')} value={uf.ownerTeam}
            onChange={e => setUf({ ownerTeam: e.target.value })}>
            <NativeSelectOption value="">All owner teams</NativeSelectOption>
            {ownerTeamOptions.map(t => (
              <NativeSelectOption key={t} value={t}>{t}</NativeSelectOption>
            ))}
          </NativeSelect>
        </ClearableField>
        {/* Seçenek yokken de görünür: runtime eşlemesi gecikince süzgeç kaybolmasın.
            Tetik bir süzgeç alanı: boyu satırdaki alanlarla aynı (FIELD_SM, 32 px; sm düğme 24 px'ti). */}
        <ClearableField label={tn('services.f.tech')} value={techText} onClear={() => setTech('')}>
          <DropdownMenu open={techOpen} onOpenChange={setTechOpen}>
            <DropdownMenuTrigger asChild>
              <Button variant="secondary" className={FIELD_SM} aria-label={tn('services.f.tech')}>
                {tn('services.f.tech')}: {techAll ? `${tn('services.f.techAll')} ▾` : techText}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              <DropdownMenuItem onSelect={() => setTech('')}>{tn('services.f.techAll')}</DropdownMenuItem>
              {techOptions.map(o => (
                <DropdownMenuCheckboxItem key={o.value} checked={!techAll && techSel.has(o.value)}
                  onSelect={e => e.preventDefault()}
                  onCheckedChange={() => {
                    const s = new Set(techSel);
                    if (s.has(o.value)) s.delete(o.value); else s.add(o.value);
                    setTechSet(s);
                  }}>
                  {o.label} <span className="cell-faint">{o.count}</span>
                </DropdownMenuCheckboxItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        </ClearableField>
        <label className="svc-check">
          <Checkbox checked={uf.err} onCheckedChange={v => setUf({ err: v === true })} />
          Errors only
        </label>
      </>
    ),
    // Diğer filtreler; biri seçiliyken bölüm kendiliğinden açık gelir.
    moreFilters: {
      activeCount: [uf.minSpans, uf.minP99, uf.sreTeam, uf.cluster, uf.namespace].filter(Boolean).length,
      content: (
        <>
          <ClearableField label={tn('services.f.minSpans')} value={uf.minSpans} onClear={() => setUf({ minSpans: '' })}>
            <span className="svc-num-field">
              <Input className={cn(FIELD_SM, FIELD_SURFACE)} placeholder="Min spans" aria-label="Minimum spans" value={uf.minSpans} type="number"
                onChange={e => setUf({ minSpans: e.target.value })}
                onKeyDown={e => { if (e.key === 'Enter') apply(); }} />
            </span>
          </ClearableField>
          <ClearableField label={tn('services.f.minP99')} value={uf.minP99} onClear={() => setUf({ minP99: '' })}>
            <span className="svc-num-field">
              <Input className={cn(FIELD_SM, FIELD_SURFACE)} placeholder="Min P99 (ms)" aria-label="Minimum P99 latency in milliseconds" value={uf.minP99} type="number"
                onChange={e => setUf({ minP99: e.target.value })}
                onKeyDown={e => { if (e.key === 'Enter') apply(); }} />
            </span>
          </ClearableField>
          <ClearableField label={tn('services.f.sreTeam')} value={uf.sreTeam} onClear={() => setUf({ sreTeam: '' })}>
            <NativeSelect size="sm" className={cn('svc-team-select', FIELD_SURFACE)} value={uf.sreTeam}
              onChange={e => setUf({ sreTeam: e.target.value })}>
              <NativeSelectOption value="">All SRE teams</NativeSelectOption>
              {sreTeamOptions.map(t => (
                <NativeSelectOption key={t} value={t}>{t}</NativeSelectOption>
              ))}
            </NativeSelect>
          </ClearableField>
          {/* Cluster seçimi ham span yoluna gider (MV'de cluster boyutu yok). */}
          <ClearableField label={'Cluster'} value={uf.cluster} onClear={() => setUf({ cluster: '' })}>
            <NativeSelect size="sm" className={cn('svc-scope-select', FIELD_SURFACE)} value={uf.cluster}
              onChange={e => setUf({ cluster: e.target.value })}
              title={uf.cluster ? undefined : p.clusterOptions.length === 0
                ? 'No clusters detected — set k8s.cluster.name / openshift.cluster.name on your OTel SDK resource attrs'
                : `${p.clusterOptions.length} cluster${p.clusterOptions.length === 1 ? '' : 's'} detected`}>
              <NativeSelectOption value="">All clusters{p.clusterOptions.length > 0 ? ` (${p.clusterOptions.length})` : ''}</NativeSelectOption>
              {p.clusterOptions.map(c => (
                <NativeSelectOption key={c} value={c}>{c}</NativeSelectOption>
              ))}
            </NativeSelect>
          </ClearableField>
          <ClearableField label={'Namespace'} value={uf.namespace} onClear={() => setUf({ namespace: '' })}>
            <NativeSelect size="sm" className={cn('svc-scope-select', FIELD_SURFACE)} value={uf.namespace}
              onChange={e => setUf({ namespace: e.target.value })}
              title={uf.namespace ? undefined : p.namespaceOptions.length === 0
                ? 'No namespaces detected — set service.namespace / k8s.namespace.name on your OTel SDK resource attrs'
                : `${p.namespaceOptions.length} namespace${p.namespaceOptions.length === 1 ? '' : 's'} detected`}>
              <NativeSelectOption value="">All namespaces{p.namespaceOptions.length > 0 ? ` (${p.namespaceOptions.length})` : ''}</NativeSelectOption>
              {p.namespaceOptions.map(ns => (
                <NativeSelectOption key={ns} value={ns}>{ns}</NativeSelectOption>
              ))}
            </NativeSelect>
          </ClearableField>
        </>
      ),
    },
    // Kayıtlı görünüm = URL sorgusu (saved_views page='services'; şema ve URL anahtarları aynı).
    saved: <SavedViewsBar page="services" variant="compact" />,
    // Reset cluster / namespace'i korur (useServicesPage.reset, değişmedi).
    actions: <Button variant="secondary" onClick={reset}>Reset</Button>,
    primaryAction: (
      <Button variant="primary" onClick={apply}
        title="Search server-side for matching services">Search</Button>
    ),
    // Tablo üstü sağ (liste şablonu FAZ 3, mockup K4/K10): "Δ Önceki dönem" kıyas anahtarı ve
    // "Kolonlar ▾". p99Delta sıralaması kıyası gerektirir: anahtar o sırada kilitli-açık
    // (aria-disabled: devre dışı düğme ipucunu göstermez).
    viewOptions: (
      <>
        {/* 2026-12-18 — liste kaynağı: Span (varsayılan, CH sırası ve değerleri) | Metrik (metrik RED). */}
        <span className="svc-source" title={tn('services.src.tip')}>
          <span className="cell-hint">{tn('services.src.label')}:</span>
          <SegmentedControl size="sm" aria-label={tn('services.src.label')}
            value={p.source} onChange={p.setSource}
            options={[
              { value: 'span', label: tn('services.src.span') },
              { value: 'metric', label: tn('services.src.metric') },
            ]} />
        </span>
        {/* shadcn düğmesi: Kolonlar tetiği DropdownMenuTrigger'dan data-slot alır ve evin
            `.sec` kuralı data-slot'lu düğmeye uygulanmaz; iki düğme aynı görünsün. */}
        <ShButton variant="secondary" size="xs" aria-pressed={p.compare}
          aria-disabled={locked || undefined}
          title={locked ? tn('services.f.compareLocked') : tn('services.f.compareTip')}
          onClick={() => { if (!locked) p.setCompare(!p.compare); }}>
          {tn('services.f.compare')}
        </ShButton>
        <ColumnsMenu source={p.dt}>
          {n => (
            <ShButton variant="secondary" size="xs" aria-haspopup="menu">
              {n > 0 ? tf('columnsMenu.triggerHidden', lang, { n }) : tn('columnsMenu.trigger')} ▾
            </ShButton>
          )}
        </ColumnsMenu>
      </>
    ),
  };
}
